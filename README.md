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

## Docker

Build the image:

```powershell
docker build -t stock-api:latest .
```

Run the container:

```powershell
docker run --rm -p 8080:8080 stock-api:latest
```

Run on a different host port:

```powershell
docker run --rm -p 9090:8080 stock-api:latest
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
  "targetPrice": [
    {
      "index": 5,
      "price": 602.57,
      "differencePercent": -0.43
    },
    {
      "index": 4,
      "price": 599.21,
      "differencePercent": 0.13
    },
    {
      "index": 3,
      "price": 595.85,
      "differencePercent": 0.69
    },
    {
      "index": 2,
      "price": 592.48,
      "differencePercent": 1.25
    },
    {
      "index": 1,
      "price": 589.12,
      "differencePercent": 1.81
    }
  ]
}
```

Health check:

```http
GET /health
```

## Closest Target Price

```http
POST /api/stocks/closest-target-price
```

Request:

```json
{
  "symbols": ["2330.TW", "0050.TW"],
  "years": 5,
  "totalAsset": 100000
}
```

Response:

```json
{
  "from": "2021-05-10",
  "to": "2026-05-10",
  "count": 2,
  "results": [
    {
      "symbol": "2330.TW",
      "latestTradePrice": 607,
      "targetPrice": {
        "index": 3,
        "price": 605.63,
        "differencePercent": 0.23
      },
      "buyShares": 12.38,
      "buyTotalPrice": 7500
    }
  ]
}
```
