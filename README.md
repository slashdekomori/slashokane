# slashokane

Small personal ledger. One Go binary, one HTML page, SQLite underneath.

## Build

    go build -o slashokane .

## Run

    ./slashokane

Environment:

- `ADDR` — listen address, default `:8080`
- `DB_PATH` — SQLite file, default `data/ledger.db`
- `CURRENCY` — currency label, default `RUB`

## Docker

    docker compose up -d --build

Database is kept in `./data` on the host.

## Tests

    go test ./...
