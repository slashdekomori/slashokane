# slashokane

Small personal ledger. One Go binary, one HTML page, SQLite underneath.

Recurring top-ups and spending on a month calendar, with monthly totals and one list of everything. Undated items are counted at their monthly equivalent.

## Pages

- **Calendar** (`/`): the month grid, monthly totals and, for planned piggy bank deposits, a Save button on the day.
- **Piggy bank** (`/piggy`): what is in it now, saved and still planned this month, the average per month, a manual put in / take out form and the month's history.
- **Items** (`/items`): every item in one list, with the add / edit form.

A *Piggy bank deposit* is an item that moves money into savings: it is not counted as spending. When its day comes, press Save on the calendar or on the Piggy bank page. The amount is editable if you saved more or less than planned.

![slashokane showing a month calendar of recurring payments, monthly totals and the item list](docs/screenshot.png)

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
