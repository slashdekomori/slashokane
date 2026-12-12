# slashokane

Small personal ledger. One Go binary, one HTML page, SQLite underneath.

Recurring top-ups and spending on a month calendar, with monthly totals and one list of everything. Undated items are counted at their monthly equivalent.

![slashokane showing a month calendar of recurring payments, monthly totals and the item list](docs/screenshot.png)

_Screenshot uses sample data._

## Build

    go build -o slashokane .

## Run

    ./slashokane

Environment:

- `ADDR` — listen address, default `:8080`
- `DB_PATH` — SQLite file, default `data/ledger.db`
- `CURRENCY` — currency code, default `RUB` (shown as `₽`)

## Docker

    docker compose up -d --build

Database is kept in `./data` on the host.

## Tests

    go test ./...
