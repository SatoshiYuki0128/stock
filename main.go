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
	"sort"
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
	Symbol       string        `json:"symbol"`
	From         string        `json:"from"`
	To           string        `json:"to"`
	Count        int           `json:"count"`
	TargetPrices []TargetPrice `json:"targetPrice"`
}

type ClosestTargetPriceRequest struct {
	Symbols    []string `json:"symbols"`
	Years      int      `json:"years,omitempty"`
	TotalAsset float64  `json:"totalAsset"`
}

type ClosestTargetPriceResponse struct {
	From    string                     `json:"from"`
	To      string                     `json:"to"`
	Count   int                        `json:"count"`
	Results []ClosestTargetPriceResult `json:"results"`
}

type ClosestTargetPriceResult struct {
	Symbol           string       `json:"symbol"`
	LatestTradePrice *float64     `json:"latestTradePrice"`
	TargetPrice      *TargetPrice `json:"targetPrice"`
	BuyShares        *float64     `json:"buyShares"`
	BuyTotalPrice    *float64     `json:"buyTotalPrice"`
}

type TargetPrice struct {
	Index             int      `json:"index"`
	Price             *float64 `json:"price"`
	DifferencePercent *float64 `json:"differencePercent"`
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
					High  []*float64 `json:"high"`
					Low   []*float64 `json:"low"`
					Close []*float64 `json:"close"`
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
	mux.HandleFunc("POST /api/stocks/closest-target-price", s.handleClosestTargetPrice)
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

	ranges, highestTradePrice, lowestLowToHighest, latestTradePrice, err := s.fetchDailyRanges(r.Context(), symbol, from, to)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	targetPrices := targetPrices(highestTradePrice, lowestLowToHighest, latestTradePrice)

	writeJSON(w, http.StatusOK, StockRangeResponse{
		Symbol:       strings.ToUpper(symbol),
		From:         from.Format(time.DateOnly),
		To:           to.Format(time.DateOnly),
		Count:        len(ranges),
		TargetPrices: targetPrices,
	})
}

func (s *Server) handleClosestTargetPrice(w http.ResponseWriter, r *http.Request) {
	var request ClosestTargetPriceRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if len(request.Symbols) == 0 {
		writeError(w, http.StatusBadRequest, "symbols must not be empty")
		return
	}
	if request.TotalAsset <= 0 {
		writeError(w, http.StatusBadRequest, "totalAsset must be greater than 0")
		return
	}

	years := defaultYears
	if request.Years != 0 {
		if request.Years < 1 || request.Years > 20 {
			writeError(w, http.StatusBadRequest, "years must be an integer from 1 to 20")
			return
		}
		years = request.Years
	}

	to := s.now().UTC()
	from := to.AddDate(-years, 0, 0)
	results := make([]ClosestTargetPriceResult, 0, len(request.Symbols))
	for _, rawSymbol := range request.Symbols {
		symbol := strings.TrimSpace(rawSymbol)
		if symbol == "" || !symbolPattern.MatchString(symbol) {
			writeError(w, http.StatusBadRequest, "invalid stock symbol")
			return
		}

		_, highestTradePrice, lowestLowToHighest, latestTradePrice, err := s.fetchDailyRanges(r.Context(), symbol, from, to)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}

		targetPrice := closestTargetPrice(targetPrices(highestTradePrice, lowestLowToHighest, latestTradePrice), latestTradePrice)
		results = append(results, ClosestTargetPriceResult{
			Symbol:           strings.ToUpper(symbol),
			LatestTradePrice: roundFloatPtr(latestTradePrice),
			TargetPrice:      targetPrice,
			BuyShares:        buyShares(request.TotalAsset, targetPrice),
			BuyTotalPrice:    buyTotalPrice(request.TotalAsset, targetPrice),
		})
	}
	sort.Slice(results, func(i, j int) bool {
		return closestTargetDifferenceLess(results[i].TargetPrice, results[j].TargetPrice)
	})

	writeJSON(w, http.StatusOK, ClosestTargetPriceResponse{
		From:    from.Format(time.DateOnly),
		To:      to.Format(time.DateOnly),
		Count:   len(results),
		Results: results,
	})
}

func closestTargetDifferenceLess(left, right *TargetPrice) bool {
	if left == nil || left.DifferencePercent == nil {
		return false
	}
	if right == nil || right.DifferencePercent == nil {
		return true
	}
	return *left.DifferencePercent < *right.DifferencePercent
}

func buyShares(totalAsset float64, targetPrice *TargetPrice) *float64 {
	if totalAsset <= 0 || targetPrice == nil || targetPrice.Price == nil || *targetPrice.Price == 0 {
		return nil
	}

	weight := targetIndexWeight(targetPrice.Index)
	shares := totalAsset / 4 * weight / *targetPrice.Price
	return roundFloatPtr(&shares)
}

func buyTotalPrice(totalAsset float64, targetPrice *TargetPrice) *float64 {
	if totalAsset <= 0 || targetPrice == nil {
		return nil
	}

	total := totalAsset / 4 * targetIndexWeight(targetPrice.Index)
	return roundFloatPtr(&total)
}

func targetIndexWeight(index int) float64 {
	switch index {
	case 1:
		return 1
	case 2:
		return 0.6
	case 3:
		return 0.3
	case 4:
		return 0.1
	default:
		return 0
	}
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

func (s *Server) fetchDailyRanges(ctx context.Context, symbol string, from, to time.Time) ([]DailyRange, *float64, *float64, *float64, error) {
	endpoint, err := url.JoinPath(s.baseURL, "v8", "finance", "chart", symbol)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("build upstream URL: %w", err)
	}

	values := url.Values{}
	values.Set("period1", strconv.FormatInt(from.Unix(), 10))
	values.Set("period2", strconv.FormatInt(to.Unix(), 10))
	values.Set("interval", "1d")
	values.Set("events", "history")
	values.Set("includePrePost", "false")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+values.Encode(), nil)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("create upstream request: %w", err)
	}
	req.Header.Set("User-Agent", "stock-api/1.0")

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("fetch upstream data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, nil, nil, fmt.Errorf("upstream returned status %d", resp.StatusCode)
	}

	var payload yahooChartResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("decode upstream data: %w", err)
	}

	if payload.Chart.Error != nil {
		return nil, nil, nil, nil, fmt.Errorf("upstream error %s: %s", payload.Chart.Error.Code, payload.Chart.Error.Description)
	}
	if len(payload.Chart.Result) == 0 {
		return nil, nil, nil, nil, errors.New("upstream returned no chart data")
	}

	result := payload.Chart.Result[0]
	if len(result.Indicators.Quote) == 0 {
		return nil, nil, nil, nil, errors.New("upstream returned no quote data")
	}

	quote := result.Indicators.Quote[0]
	count := min(len(result.Timestamp), len(quote.High), len(quote.Low))
	ranges := make([]DailyRange, 0, count)
	var highestTradePrice *float64
	var lowestLowToHighest *float64
	var latestTradePrice *float64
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
	for i := len(quote.Close) - 1; i >= 0; i-- {
		if quote.Close[i] != nil {
			latestTradePrice = quote.Close[i]
			break
		}
	}

	return ranges, highestTradePrice, lowestLowToHighest, latestTradePrice, nil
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

func targetPrices(highestTradePrice, lowestLowToHighest, latestTradePrice *float64) []TargetPrice {
	if highestTradePrice == nil || lowestLowToHighest == nil {
		return nil
	}

	lowestPrice := *highestTradePrice * (*lowestLowToHighest / 100)
	interval := (*highestTradePrice - lowestPrice) / 4

	prices := make([]TargetPrice, 0, 5)
	for i := 0; i <= 4; i++ {
		price := lowestPrice + interval*float64(i)
		prices = append(prices, TargetPrice{
			Index:             i + 1,
			Price:             roundFloatPtr(&price),
			DifferencePercent: differencePercent(latestTradePrice, &price),
		})
	}
	sort.Slice(prices, func(i, j int) bool {
		left := prices[i].DifferencePercent
		right := prices[j].DifferencePercent
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		return *left < *right
	})
	return prices
}

func differencePercent(latestTradePrice, targetPrice *float64) *float64 {
	if latestTradePrice == nil || targetPrice == nil || *latestTradePrice == 0 {
		return nil
	}

	value := (*latestTradePrice - *targetPrice) / *latestTradePrice * 100
	return roundFloatPtr(&value)
}

func closestTargetPrice(targetPrices []TargetPrice, latestTradePrice *float64) *TargetPrice {
	if latestTradePrice == nil {
		return nil
	}

	var closest *TargetPrice
	for i := range targetPrices {
		price := targetPrices[i].Price
		if price == nil || *price > *latestTradePrice {
			continue
		}
		if closest == nil || *price > *closest.Price {
			closest = &targetPrices[i]
		}
	}
	return closest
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
