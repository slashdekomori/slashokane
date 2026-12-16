# slashokane

Small personal ledger. One Go binary, server-rendered HTML, SQLite underneath.

Recurring income and spending on a month calendar, with monthly totals and one list of everything. Undated items are counted at their monthly equivalent.

### Calendar (`/`)

The month grid, with every recurring payment on its day, undated items counted at their monthly equivalent, and the month's totals: income, spending, piggy bank, free money and where the income goes. Dated payments before today show as done automatically; today's and future payments can be marked paid (or unpaid) with the check button on the chip.

![Calendar page with a December month grid and monthly totals](docs/calendar.png)

### Piggy bank (`/piggy`)

What is in the piggy bank now, what was saved this month, what is still planned, and the average per month. A planned deposit can be confirmed with its real amount, and money can be put in or taken out by hand.

![Piggy bank page with balance, planned deposits and monthly history](docs/piggy.png)

### Items (`/items`)

Every item in one list: name, repeat, next payment and amount, with add, edit and delete. One form covers income, spending, one-offs and piggy bank deposits.

![Items page with a table of all ledger items and the add form](docs/items.png)

## Piggy bank

A *Piggy bank deposit* is an item that moves money into savings: it is not counted as spending. When its day comes, press Save on the Piggy bank page. The amount is editable if you saved more or less than planned.

## Build

    go build -o slashokane .

## Run

    ./slashokane

Environment:

- `ADDR` — listen address, default `:8080`
- `DB_PATH` — SQLite file, default `data/ledger.db`
- `CURRENCY` — currency code, default `RUB` (shown as `₽`)

## Docker

Images are built by GitHub Actions and published to GitHub Container Registry on pushes to `main` and on tags:

    docker run -d --name slashokane -p 8080:8080 \
        -e CURRENCY=RUB -e TZ=Europe/Moscow \
        -v ./data:/data \
        ghcr.io/slashdekomori/slashokane:latest

Or with Compose:

    docker compose up -d

To build the image locally instead:

    docker build -t slashokane .

Then use `slashokane` in place of the image name in the `docker run` command above. The image defaults `ADDR` to `:8080` and `DB_PATH` to `/data/ledger.db`; `compose.yml` only sets `CURRENCY` and `TZ`, and keeps the database in `./data` on the host.

## Tests

    go test ./...
