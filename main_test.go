package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDailyRangeEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/v8/finance/chart/2330.TW"; got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}
		if got, want := r.URL.Query().Get("interval"), "1d"; got != want {
			t.Fatalf("interval = %q, want %q", got, want)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"chart": {
				"result": [{
					"timestamp": [1704067200, 1704153600],
					"indicators": {
						"quote": [{
							"high": [600.567, 611.004],
							"low": [590.007, 602.567]
						}]
					}
				}],
				"error": null
			}
		}`))
	}))
	defer upstream.Close()

	server := &Server{
		client:  upstream.Client(),
		baseURL: upstream.URL,
		now: func() time.Time {
			return time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stocks/2330.TW/daily-range", nil)
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	for _, want := range []string{
		`"symbol":"2330.TW"`,
		`"from":"2021-05-10"`,
		`"to":"2026-05-10"`,
		`"count":2`,
		`"highestTradePrice":611`,
		`"lowestLowToHighest":98.24`,
		`"targetPrice":[600.25,602.94,605.63,608.32,611]`,
		`"date":"2024-01-01"`,
		`"high":600.57`,
		`"lowToHighest":98.62`,
		`"low":602.57`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("response body missing %q: %s", want, body)
		}
	}
}

func TestFetchDailyRangesIgnoresNullHighWhenFindingHighestTradePrice(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"chart": {
				"result": [{
					"timestamp": [1704067200, 1704153600, 1704240000],
					"indicators": {
						"quote": [{
							"high": [600.567, null, 599.0],
							"low": [590.0, null, 588.0]
						}]
					}
				}],
				"error": null
			}
		}`))
	}))
	defer upstream.Close()

	server := &Server{
		client:  upstream.Client(),
		baseURL: upstream.URL,
	}

	_, highestTradePrice, _, err := server.fetchDailyRanges(
		t.Context(),
		"2330.TW",
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("fetchDailyRanges returned error: %v", err)
	}
	if highestTradePrice == nil {
		t.Fatal("highestTradePrice is nil")
	}
	if got, want := *highestTradePrice, 600.567; got != want {
		t.Fatalf("highestTradePrice = %v, want %v", got, want)
	}
}

func TestFetchDailyRangesCalculatesLowToHighest(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"chart": {
				"result": [{
					"timestamp": [1704067200, 1704153600, 1704240000],
					"indicators": {
						"quote": [{
							"high": [100.0, 120.0, null],
							"low": [80.0, 90.555, null]
						}]
					}
				}],
				"error": null
			}
		}`))
	}))
	defer upstream.Close()

	server := &Server{
		client:  upstream.Client(),
		baseURL: upstream.URL,
	}

	ranges, _, lowestLowToHighest, err := server.fetchDailyRanges(
		t.Context(),
		"2330.TW",
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 4, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("fetchDailyRanges returned error: %v", err)
	}
	if got, want := len(ranges), 3; got != want {
		t.Fatalf("len(ranges) = %d, want %d", got, want)
	}
	if ranges[0].LowToHighest == nil {
		t.Fatal("ranges[0].LowToHighest is nil")
	}
	if got, want := *ranges[0].LowToHighest, 80.0; got != want {
		t.Fatalf("ranges[0].LowToHighest = %v, want %v", got, want)
	}
	if ranges[1].LowToHighest == nil {
		t.Fatal("ranges[1].LowToHighest is nil")
	}
	if got, want := *ranges[1].LowToHighest, 75.46; got != want {
		t.Fatalf("ranges[1].LowToHighest = %v, want %v", got, want)
	}
	if ranges[2].LowToHighest != nil {
		t.Fatalf("ranges[2].LowToHighest = %v, want nil", *ranges[2].LowToHighest)
	}
	if lowestLowToHighest == nil {
		t.Fatal("lowestLowToHighest is nil")
	}
	if got, want := *lowestLowToHighest, 75.46; got != want {
		t.Fatalf("lowestLowToHighest = %v, want %v", got, want)
	}
}

func TestFetchDailyRangesRoundsResponseFloatsToTwoDecimals(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"chart": {
				"result": [{
					"timestamp": [1704067200],
					"indicators": {
						"quote": [{
							"high": [100.567],
							"low": [33.337]
						}]
					}
				}],
				"error": null
			}
		}`))
	}))
	defer upstream.Close()

	server := &Server{
		client:  upstream.Client(),
		baseURL: upstream.URL,
	}

	ranges, highestTradePrice, lowestLowToHighest, err := server.fetchDailyRanges(
		t.Context(),
		"2330.TW",
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("fetchDailyRanges returned error: %v", err)
	}
	if got, want := *highestTradePrice, 100.567; got != want {
		t.Fatalf("highestTradePrice = %v, want raw %v", got, want)
	}
	if got, want := *ranges[0].High, 100.57; got != want {
		t.Fatalf("ranges[0].High = %v, want %v", got, want)
	}
	if got, want := *ranges[0].Low, 33.34; got != want {
		t.Fatalf("ranges[0].Low = %v, want %v", got, want)
	}
	if got, want := *ranges[0].HighestTradePrice, 100.57; got != want {
		t.Fatalf("ranges[0].HighestTradePrice = %v, want %v", got, want)
	}
	if got, want := *ranges[0].LowToHighest, 33.15; got != want {
		t.Fatalf("ranges[0].LowToHighest = %v, want %v", got, want)
	}
	if lowestLowToHighest == nil {
		t.Fatal("lowestLowToHighest is nil")
	}
	if got, want := *lowestLowToHighest, 33.15; got != want {
		t.Fatalf("lowestLowToHighest = %v, want %v", got, want)
	}
}

func TestTargetPrices(t *testing.T) {
	highestTradePrice := 100.0
	lowestLowToHighest := 80.0

	got := targetPrices(&highestTradePrice, &lowestLowToHighest)
	if len(got) != 5 {
		t.Fatalf("len(targetPrices) = %d, want 5", len(got))
	}

	wants := []float64{80, 85, 90, 95, 100}
	for i, want := range wants {
		if got[i] == nil {
			t.Fatalf("targetPrices[%d] is nil", i)
		}
		if *got[i] != want {
			t.Fatalf("targetPrices[%d] = %v, want %v", i, *got[i], want)
		}
	}
}

func TestDailyRangeRejectsInvalidSymbol(t *testing.T) {
	server := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/stocks/2330%2FTW/daily-range", nil)
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestParseYears(t *testing.T) {
	tests := map[string]int{
		"":   5,
		"1":  1,
		"20": 20,
	}

	for raw, want := range tests {
		got, err := parseYears(raw)
		if err != nil {
			t.Fatalf("parseYears(%q) returned error: %v", raw, err)
		}
		if got != want {
			t.Fatalf("parseYears(%q) = %d, want %d", raw, got, want)
		}
	}

	for _, raw := range []string{"0", "21", "abc"} {
		if _, err := parseYears(raw); err == nil {
			t.Fatalf("parseYears(%q) expected error", raw)
		}
	}
}
