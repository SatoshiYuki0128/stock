# Stock API

Go API for fetching daily high and low prices for a stock symbol over the last five years.

The service uses Yahoo Finance chart data. Use Yahoo-style symbols, for example:

- `AAPL`
- `TSLA`
- `2330.TW`
- `0050.TW`

## Run

```powershell
go run .
```

The server listens on `:8080` by default. You can override it with `ADDR`:

```powershell
$env:ADDR=":9090"; go run .
```

## API

```http
GET /api/stocks/{symbol}/daily-range
```

Optional query parameter:

- `years`: integer from `1` to `20`, default `5`

Example:

```powershell
Invoke-RestMethod http://localhost:8080/api/stocks/2330.TW/daily-range
```

Response:

```json
{
  "symbol": "2330.TW",
  "from": "2021-05-10",
  "to": "2026-05-10",
  "count": 1234,
  "highestTradePrice": 602.57,
  "lowestLowToHighest": 97.77,
  "data": [
    {
      "date": "2021-05-10",
      "high": 602.57,
      "low": 589.12,
      "highestTradePrice": 602.57,
      "lowToHighest": 97.77
    }
  ]
}
```

Health check:

```http
GET /health
```
