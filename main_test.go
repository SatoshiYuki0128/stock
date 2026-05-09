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
							"high": [600.5, 611.0],
							"low": [590.0, 602.5]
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
		`"date":"2024-01-01"`,
		`"high":600.5`,
		`"low":602.5`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("response body missing %q: %s", want, body)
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
