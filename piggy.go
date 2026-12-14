package main

import (
	"database/sql"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The piggy bank is a plain log: positive amounts went in, negative came
// out. A deposit that confirms a planned (recurring) piggy item carries that
// item's id, which is what turns its calendar chip into "saved".
const piggySchema = `CREATE TABLE IF NOT EXISTS piggy(
 id INTEGER PRIMARY KEY,
 date TEXT NOT NULL,            -- YYYY-MM-DD
 amount INTEGER NOT NULL,       -- cents, negative = taken out
 note TEXT NOT NULL DEFAULT '',
 item_id INTEGER                -- planned item this deposit confirms, if any
)`

const piggyIndex = `CREATE UNIQUE INDEX IF NOT EXISTS piggy_item_date ON piggy(item_id, date) WHERE item_id IS NOT NULL`

const isoDate = "2006-01-02"

// migrate creates the tables and upgrades a ledger made before the piggy bank.
func migrate(db *sql.DB) error {
	for _, q := range []string{schema, paidSchema, piggySchema, piggyIndex} {
		if _, err := db.Exec(q); err != nil {
			return err
		}
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('items') WHERE name='piggy'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		_, err := db.Exec(`ALTER TABLE items ADD COLUMN piggy INTEGER NOT NULL DEFAULT 0`)
		return err
	}
	return nil
}

type pigEntry struct {
	ID, Amount, ItemID int64
	Date, Note         string
}

// pigEntries returns the log between two ISO dates, newest first.
func (a *App) pigEntries(from, to string) ([]pigEntry, error) {
	rows, err := a.db.Query(`SELECT id,date,amount,note,COALESCE(item_id,0) FROM piggy WHERE date BETWEEN ? AND ? ORDER BY date DESC, id DESC`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pigEntry
	for rows.Next() {
		var e pigEntry
		if err := rows.Scan(&e.ID, &e.Date, &e.Amount, &e.Note, &e.ItemID); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// pigTotals returns the balance and the first and last entry dates ("" if none).
func (a *App) pigTotals() (bal int64, first, last string, err error) {
	err = a.db.QueryRow(`SELECT COALESCE(SUM(amount),0), COALESCE(MIN(date),''), COALESCE(MAX(date),'') FROM piggy`).Scan(&bal, &first, &last)
	return
}

// pigAvg is the balance spread over the months since the first entry
// (that month and the current one both count).
func pigAvg(balance int64, first string, today time.Time) int64 {
	f, err := time.Parse(isoDate, first)
	if err != nil {
		return 0
	}
	months := (today.Year()-f.Year())*12 + int(today.Month()) - int(f.Month()) + 1
	if months < 1 {
		months = 1
	}
	return int64(math.Round(float64(balance) / float64(months)))
}

// parseCents reads "12", "12.5" or "12,50" as a positive number of cents.
func parseCents(s string) (int64, bool) {
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(math.Round(math.Abs(f) * 100)), true
}

type Planned struct {
	ItemID               int64
	Name, Date, ISO, Raw string
	Amount, Saved        string
	Due, Done            bool
}
type Entry struct {
	ID         int64
	Date, Note string
	Amount     string
	Pos        bool
}
type PiggyView struct {
	Base
	Balance, Last, Saved, Left, Avg, Today string
	Planned                                []Planned
	Entries                                []Entry
}

func (a *App) piggyPage(w http.ResponseWriter, r *http.Request) {
	today := dateOnly(time.Now())
	b, first, last := a.base(r, "piggy", "Piggy bank", "/piggy", true)
	p, err := a.plan(first, last, today, 0)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	bal, firstDate, lastDate, err := a.pigTotals()
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	ents, err := a.pigEntries(first.Format(isoDate), last.Format(isoDate))
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	v := PiggyView{Base: b, Balance: a.money(bal, false), Today: today.Format(isoDate), Planned: p.planned,
		Left: a.money(p.pigLeft, false), Avg: a.money(pigAvg(bal, firstDate, today), bal < 0)}
	if lastDate != "" {
		if t, err := time.Parse(isoDate, lastDate); err == nil {
			v.Last = t.Format("2 Jan 2006")
		}
	}
	var saved int64
	for _, e := range ents {
		saved += e.Amount
		d, _ := time.Parse(isoDate, e.Date)
		v.Entries = append(v.Entries, Entry{ID: e.ID, Date: d.Format("2 Jan 2006"), Note: e.Note, Amount: a.money(e.Amount, true), Pos: e.Amount > 0})
	}
	v.Saved = a.money(saved, saved < 0)
	a.render(w, "piggy", v)
}

func (a *App) pigAdd(w http.ResponseWriter, r *http.Request) {
	cents, ok := parseCents(r.FormValue("amount"))
	if !ok || cents == 0 {
		http.Error(w, "a positive amount is required", 400)
		return
	}
	date := r.FormValue("date")
	if date == "" {
		date = dateOnly(time.Now()).Format(isoDate)
	}
	if _, err := time.Parse(isoDate, date); err != nil {
		http.Error(w, "bad date", 400)
		return
	}
	note := strings.TrimSpace(r.FormValue("note"))
	if len(note) > 200 {
		note = note[:200]
	}
	var item any // NULL unless this confirms a planned piggy item
	amount := cents
	if r.FormValue("kind") == "out" {
		bal, _, _, err := a.pigTotals()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if cents > bal {
			http.Error(w, "there is not that much in the piggy bank", 400)
			return
		}
		amount = -cents
	} else if id, _ := strconv.ParseInt(r.FormValue("item"), 10, 64); id > 0 {
		var n int
		a.db.QueryRow(`SELECT COUNT(*) FROM items WHERE id=? AND piggy=1`, id).Scan(&n)
		if n == 1 {
			item = id
		}
	}
	// OR IGNORE: a double click on "Save" must not deposit the same day twice.
	if _, err := a.db.Exec(`INSERT OR IGNORE INTO piggy(date,amount,note,item_id) VALUES(?,?,?,?)`, date, amount, note, item); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	back(w, r, "/piggy")
}

func (a *App) pigDel(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if _, err := a.db.Exec(`DELETE FROM piggy WHERE id=?`, id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	back(w, r, "/piggy")
}

func sortPlanned(p []Planned) {
	sort.SliceStable(p, func(i, j int) bool {
		if p[i].ISO != p[j].ISO {
			return p[i].ISO < p[j].ISO
		}
		return p[i].Name < p[j].Name
	})
}
