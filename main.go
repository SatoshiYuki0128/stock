package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAddr     = ":8080"
	defaultYahooURL = "https://query1.finance.yahoo.com"
	defaultYears    = 5
)

var symbolPattern = regexp.MustCompile(`^[A-Za-z0-9.^=_-]+$`)

type Server struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
}

type DailyRange struct {
	Date              string   `json:"date"`
	High              *float64 `json:"high"`
	Low               *float64 `json:"low"`
	HighestTradePrice *float64 `json:"highestTradePrice"`
	LowToHighest      *float64 `json:"lowToHighest"`
}

type StockRangeResponse struct {
	Symbol             string       `json:"symbol"`
	From               string       `json:"from"`
	To                 string       `json:"to"`
	Count              int          `json:"count"`
	HighestTradePrice  *float64     `json:"highestTradePrice"`
	LowestLowToHighest *float64     `json:"lowestLowToHighest"`
	TargetPrices       []*float64   `json:"targetPrice"`
	Data               []DailyRange `json:"data"`
}

type apiError struct {
	Error string `json:"error"`
}

type yahooChartResponse struct {
	Chart struct {
		Result []struct {
			Timestamp  []int64 `json:"timestamp"`
			Indicators struct {
				Quote []struct {
					High []*float64 `json:"high"`
					Low  []*float64 `json:"low"`
				} `json:"quote"`
			} `json:"indicators"`
		} `json:"result"`
		Error *struct {
			Code        string `json:"code"`
			Description string `json:"description"`
		} `json:"error"`
	} `json:"chart"`
}

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = defaultAddr
	}

	server := &Server{
		client: &http.Client{
			Timeout: 15 * time.Second,
		},
		baseURL: defaultYahooURL,
		now:     time.Now,
	}

	log.Printf("stock API listening on %s", addr)
	if err := http.ListenAndServe(addr, server.routes()); err != nil {
		log.Fatal(err)
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /api/stocks/{symbol}/daily-range", s.handleDailyRange)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDailyRange(w http.ResponseWriter, r *http.Request) {
	symbol := strings.TrimSpace(r.PathValue("symbol"))
	if symbol == "" || !symbolPattern.MatchString(symbol) {
		writeError(w, http.StatusBadRequest, "invalid stock symbol")
		return
	}

	years, err := parseYears(r.URL.Query().Get("years"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	to := s.now().UTC()
	from := to.AddDate(-years, 0, 0)

	ranges, highestTradePrice, lowestLowToHighest, err := s.fetchDailyRanges(r.Context(), symbol, from, to)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	targetPrices := targetPrices(highestTradePrice, lowestLowToHighest)

	writeJSON(w, http.StatusOK, StockRangeResponse{
		Symbol:             strings.ToUpper(symbol),
		From:               from.Format(time.DateOnly),
		To:                 to.Format(time.DateOnly),
		Count:              len(ranges),
		HighestTradePrice:  roundFloatPtr(highestTradePrice),
		LowestLowToHighest: lowestLowToHighest,
		TargetPrices:       targetPrices,
		Data:               ranges,
	})
}

func parseYears(raw string) (int, error) {
	if raw == "" {
		return defaultYears, nil
	}

	years, err := strconv.Atoi(raw)
	if err != nil || years < 1 || years > 20 {
		return 0, errors.New("years must be an integer from 1 to 20")
	}
	return years, nil
}

func (s *Server) fetchDailyRanges(ctx context.Context, symbol string, from, to time.Time) ([]DailyRange, *float64, *float64, error) {
	endpoint, err := url.JoinPath(s.baseURL, "v8", "finance", "chart", symbol)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("build upstream URL: %w", err)
	}

	values := url.Values{}
	values.Set("period1", strconv.FormatInt(from.Unix(), 10))
	values.Set("period2", strconv.FormatInt(to.Unix(), 10))
	values.Set("interval", "1d")
	values.Set("events", "history")
	values.Set("includePrePost", "false")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+values.Encode(), nil)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create upstream request: %w", err)
	}
	req.Header.Set("User-Agent", "stock-api/1.0")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("fetch upstream data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, nil, fmt.Errorf("upstream returned status %d", resp.StatusCode)
	}

	var payload yahooChartResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, nil, nil, fmt.Errorf("decode upstream data: %w", err)
	}

	if payload.Chart.Error != nil {
		return nil, nil, nil, fmt.Errorf("upstream error %s: %s", payload.Chart.Error.Code, payload.Chart.Error.Description)
	}
	if len(payload.Chart.Result) == 0 {
		return nil, nil, nil, errors.New("upstream returned no chart data")
	}

	result := payload.Chart.Result[0]
	if len(result.Indicators.Quote) == 0 {
		return nil, nil, nil, errors.New("upstream returned no quote data")
	}

	quote := result.Indicators.Quote[0]
	count := min(len(result.Timestamp), len(quote.High), len(quote.Low))
	ranges := make([]DailyRange, 0, count)
	var highestTradePrice *float64
	var lowestLowToHighest *float64
	for i := range count {
		if quote.High[i] != nil && (highestTradePrice == nil || *quote.High[i] > *highestTradePrice) {
			highestTradePrice = quote.High[i]
		}

		lowToHighest := lowToHighest(quote.Low[i], highestTradePrice)
		if lowToHighest != nil && (lowestLowToHighest == nil || *lowToHighest < *lowestLowToHighest) {
			lowestLowToHighest = lowToHighest
		}

		ranges = append(ranges, DailyRange{
			Date:              time.Unix(result.Timestamp[i], 0).UTC().Format(time.DateOnly),
			High:              roundFloatPtr(quote.High[i]),
			Low:               roundFloatPtr(quote.Low[i]),
			HighestTradePrice: roundFloatPtr(highestTradePrice),
			LowToHighest:      lowToHighest,
		})
	}

	return ranges, highestTradePrice, lowestLowToHighest, nil
}

func lowToHighest(low, highest *float64) *float64 {
	if low == nil || highest == nil || *highest == 0 {
		return nil
	}

	value := *low / *highest * 100
	return roundFloatPtr(&value)
}

func roundFloatPtr(value *float64) *float64 {
	if value == nil {
		return nil
	}

	rounded := math.Round(*value*100) / 100
	return &rounded
}

func targetPrices(highestTradePrice, lowestLowToHighest *float64) []*float64 {
	if highestTradePrice == nil || lowestLowToHighest == nil {
		return nil
	}

	lowestPrice := *highestTradePrice * (*lowestLowToHighest / 100)
	interval := (*highestTradePrice - lowestPrice) / 4

	prices := make([]*float64, 0, 5)
	for i := 0; i <= 4; i++ {
		price := lowestPrice + interval*float64(i)
		prices = append(prices, roundFloatPtr(&price))
	}
	return prices
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, apiError{Error: message})
}
