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
							"low": [590.007, 602.567],
							"close": [595.0, 609.0]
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
		`"targetPrice":[{"index":5,"price":611,"differencePercent":-0.33},{"index":4,"price":608.32,"differencePercent":0.11},{"index":3,"price":605.63,"differencePercent":0.55},{"index":2,"price":602.94,"differencePercent":1},{"index":1,"price":600.25,"differencePercent":1.44}]`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("response body missing %q: %s", want, body)
		}
	}

	for _, unexpected := range []string{
		`"highestTradePrice"`,
		`"lowestLowToHighest"`,
		`"data"`,
		`"date":"2024-01-01"`,
		`"lowToHighest"`,
	} {
		if strings.Contains(body, unexpected) {
			t.Fatalf("response body should not contain %q: %s", unexpected, body)
		}
	}
}

func TestClosestTargetPriceEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v8/finance/chart/2330.TW":
			_, _ = w.Write([]byte(`{
				"chart": {
					"result": [{
						"timestamp": [1704067200, 1704153600],
						"indicators": {
							"quote": [{
								"high": [600.567, 611.004],
								"low": [590.007, 602.567],
								"close": [595.0, 607.0]
							}]
						}
					}],
					"error": null
				}
			}`))
		case "/v8/finance/chart/0050.TW":
			_, _ = w.Write([]byte(`{
				"chart": {
					"result": [{
						"timestamp": [1704067200, 1704153600],
						"indicators": {
							"quote": [{
								"high": [100.0, 120.0],
								"low": [80.0, 90.0],
								"close": [92.0, 93.0]
							}]
						}
					}],
					"error": null
				}
			}`))
		default:
			t.Fatalf("unexpected path: %q", r.URL.Path)
		}
	}))
	defer upstream.Close()

	server := &Server{
		client:  upstream.Client(),
		baseURL: upstream.URL,
		now: func() time.Time {
			return time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/stocks/closest-target-price", strings.NewReader(`{"symbols":["0050.TW","2330.TW"],"totalAsset":100000}`))
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	for _, want := range []string{
		`"from":"2021-05-10"`,
		`"to":"2026-05-10"`,
		`"count":2`,
		`"symbol":"2330.TW"`,
		`"latestTradePrice":607`,
		`"targetPrice":{"index":3,"price":605.63,"differencePercent":0.23}`,
		`"buyShares":12.38`,
		`"buyTotalPrice":7500`,
		`"symbol":"0050.TW"`,
		`"latestTradePrice":93`,
		`"targetPrice":{"index":1,"price":90,"differencePercent":3.23}`,
		`"buyShares":277.78`,
		`"buyTotalPrice":25000`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("response body missing %q: %s", want, body)
		}
	}

	first := strings.Index(body, `"symbol":"2330.TW"`)
	second := strings.Index(body, `"symbol":"0050.TW"`)
	if first == -1 || second == -1 {
		t.Fatalf("response body missing expected symbols: %s", body)
	}
	if first > second {
		t.Fatalf("results were not sorted by targetPrice.differencePercent ascending: %s", body)
	}
}

func TestClosestTargetPriceEndpointRejectsInvalidBody(t *testing.T) {
	server := &Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/stocks/closest-target-price", strings.NewReader(`{`))
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestClosestTargetPriceEndpointWithSingleSymbol(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Path, "/v8/finance/chart/2330.TW"; got != want {
			t.Fatalf("path = %q, want %q", got, want)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"chart": {
				"result": [{
					"timestamp": [1704067200, 1704153600],
					"indicators": {
						"quote": [{
							"high": [600.567, 611.004],
							"low": [590.007, 602.567],
							"close": [595.0, 607.0]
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

	req := httptest.NewRequest(http.MethodPost, "/api/stocks/closest-target-price", strings.NewReader(`{"symbols":["2330.TW"],"totalAsset":100000}`))
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	body := rec.Body.String()
	for _, want := range []string{
		`"from":"2021-05-10"`,
		`"to":"2026-05-10"`,
		`"count":1`,
		`"symbol":"2330.TW"`,
		`"latestTradePrice":607`,
		`"targetPrice":{"index":3,"price":605.63,"differencePercent":0.23}`,
		`"buyShares":12.38`,
		`"buyTotalPrice":7500`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("response body missing %q: %s", want, body)
		}
	}
}

func TestClosestTargetPriceEndpointRejectsMissingTotalAsset(t *testing.T) {
	server := &Server{}
	req := httptest.NewRequest(http.MethodPost, "/api/stocks/closest-target-price", strings.NewReader(`{"symbols":["2330.TW"]}`))
	rec := httptest.NewRecorder()

	server.routes().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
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
							"low": [590.0, null, 588.0],
							"close": [595.0, null, 598.0]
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

	_, highestTradePrice, _, latestTradePrice, err := server.fetchDailyRanges(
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
	if latestTradePrice == nil {
		t.Fatal("latestTradePrice is nil")
	}
	if got, want := *latestTradePrice, 598.0; got != want {
		t.Fatalf("latestTradePrice = %v, want %v", got, want)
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
							"low": [80.0, 90.555, null],
							"close": [82.0, 100.0, null]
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

	ranges, _, lowestLowToHighest, _, err := server.fetchDailyRanges(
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
							"low": [33.337],
							"close": [99.999]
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

	ranges, highestTradePrice, lowestLowToHighest, latestTradePrice, err := server.fetchDailyRanges(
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
	if latestTradePrice == nil {
		t.Fatal("latestTradePrice is nil")
	}
	if got, want := *latestTradePrice, 99.999; got != want {
		t.Fatalf("latestTradePrice = %v, want %v", got, want)
	}
}

func TestTargetPrices(t *testing.T) {
	highestTradePrice := 100.0
	lowestLowToHighest := 80.0
	latestTradePrice := 90.0

	got := targetPrices(&highestTradePrice, &lowestLowToHighest, &latestTradePrice)
	if len(got) != 5 {
		t.Fatalf("len(targetPrices) = %d, want 5", len(got))
	}

	indexWants := []int{5, 4, 3, 2, 1}
	priceWants := []float64{100, 95, 90, 85, 80}
	for i, want := range priceWants {
		if got[i].Index != indexWants[i] {
			t.Fatalf("targetPrices[%d].Index = %d, want %d", i, got[i].Index, indexWants[i])
		}
		if got[i].Price == nil {
			t.Fatalf("targetPrices[%d].Price is nil", i)
		}
		if *got[i].Price != want {
			t.Fatalf("targetPrices[%d].Price = %v, want %v", i, *got[i].Price, want)
		}
	}

	percentWants := []float64{-11.11, -5.56, 0, 5.56, 11.11}
	for i, want := range percentWants {
		if got[i].DifferencePercent == nil {
			t.Fatalf("targetPrices[%d].DifferencePercent is nil", i)
		}
		if *got[i].DifferencePercent != want {
			t.Fatalf("targetPrices[%d].DifferencePercent = %v, want %v", i, *got[i].DifferencePercent, want)
		}
	}
}

func TestBuyShares(t *testing.T) {
	totalAsset := 100000.0
	tests := []struct {
		name  string
		index int
		price float64
		want  float64
	}{
		{name: "index 4", index: 4, price: 100, want: 25},
		{name: "index 3", index: 3, price: 100, want: 75},
		{name: "index 2", index: 2, price: 100, want: 150},
		{name: "index 1", index: 1, price: 100, want: 250},
		{name: "index 5", index: 5, price: 100, want: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := buyShares(totalAsset, &TargetPrice{
				Index: test.index,
				Price: &test.price,
			})
			if got == nil {
				t.Fatal("buyShares returned nil")
			}
			if *got != test.want {
				t.Fatalf("buyShares = %v, want %v", *got, test.want)
			}
		})
	}
}

func TestBuyTotalPrice(t *testing.T) {
	totalAsset := 100000.0
	tests := []struct {
		name  string
		index int
		want  float64
	}{
		{name: "index 4", index: 4, want: 2500},
		{name: "index 3", index: 3, want: 7500},
		{name: "index 2", index: 2, want: 15000},
		{name: "index 1", index: 1, want: 25000},
		{name: "index 5", index: 5, want: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := buyTotalPrice(totalAsset, &TargetPrice{Index: test.index})
			if got == nil {
				t.Fatal("buyTotalPrice returned nil")
			}
			if *got != test.want {
				t.Fatalf("buyTotalPrice = %v, want %v", *got, test.want)
			}
		})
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
