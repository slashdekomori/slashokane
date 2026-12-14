package main

import (
	"bytes"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	_ "modernc.org/sqlite"
)

//go:embed *.html
var tplFS embed.FS

const schema = `CREATE TABLE IF NOT EXISTS items(
 id INTEGER PRIMARY KEY,
 name TEXT NOT NULL,
 amount INTEGER NOT NULL,           -- cents, negative = spending
 every_n INTEGER NOT NULL DEFAULT 1, -- 0 = one-off
 unit TEXT NOT NULL DEFAULT 'month',
 anchor TEXT NOT NULL DEFAULT ''     -- YYYY-MM-DD, empty = undated
)`

// paid marks a dated payment occurrence as already paid by hand.
const paidSchema = `CREATE TABLE IF NOT EXISTS paid(
 item_id INTEGER NOT NULL,
 date TEXT NOT NULL,               -- YYYY-MM-DD occurrence date
 PRIMARY KEY(item_id, date)
)`

type App struct {
	db    *sql.DB
	pages map[string]*template.Template
	cur   string
	sym   string
}

type Chip struct {
	ID           int64
	Name, Amount string
	Pos          bool
	// Piggy chips: Date is ISO, Raw the amount as a plain number for the input,
	// Due means the day has come, Done that a deposit already confirms it.
	// Markable means a regular dated payment that can be ticked paid by hand.
	Piggy, Due, Done, Markable bool
	Date, Raw                  string
}
type Cell struct {
	Day          int
	Today, Blank bool
	Chips        []Chip
}
type Row struct {
	ID                         int64
	Name, Amount, Repeat, Next string
	Pos, Piggy                 bool
}
type Form struct {
	ID                                       int64
	Name, Amount, Sign, EveryN, Unit, Anchor string
}

// Base is shared by every page: the layout reads it for the nav, the
// month arrows and the hidden "back" field of forms.
type Base struct {
	Page, Heading, Path      string
	Month, Title, Prev, Next string // Title is the month name, e.g. "December 2026"
	Back                     string // where forms return to after a POST
	MonthNav                 bool
}
type CalendarView struct {
	Base
	Dows               []string
	Cells              []Cell
	Undated            []Chip
	Income, Spend, Net string
	PigPlan, Free      string
	NetPos, FreePos    bool
	HasAlloc           bool
	SpendShare         float64
	PigShare           float64
	FreeShare          float64
}
type ItemsView struct {
	Base
	Rows []Row
	Edit Form
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	path := env("DB_PATH", "data/ledger.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		log.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		log.Fatal(err)
	}
	cur := env("CURRENCY", "RUB")
	a := &App{db: db, pages: map[string]*template.Template{}, cur: cur, sym: currencySymbol(cur)}
	for _, p := range []string{"calendar", "piggy", "items"} {
		a.pages[p] = template.Must(template.ParseFS(tplFS, "layout.html", p+".html"))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.calendar)
	mux.HandleFunc("GET /piggy", a.piggyPage)
	mux.HandleFunc("GET /items", a.itemsPage)
	mux.HandleFunc("POST /save", a.save)
	mux.HandleFunc("POST /delete", a.del)
	mux.HandleFunc("POST /paid", a.setPaid)
	mux.HandleFunc("POST /piggy/add", a.pigAdd)
	mux.HandleFunc("POST /piggy/delete", a.pigDel)
	addr := env("ADDR", ":8080")
	log.Println("listening on", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func (a *App) items() ([]Item, error) {
	rows, err := a.db.Query(`SELECT id,name,amount,every_n,unit,anchor,piggy FROM items ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		var s string
		var pig int
		if err := rows.Scan(&it.ID, &it.Name, &it.Amount, &it.EveryN, &it.Unit, &s, &pig); err != nil {
			return nil, err
		}
		it.Piggy = pig != 0
		if s != "" {
			it.Anchor, _ = time.Parse("2006-01-02", s)
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// paidDates returns occurrences marked paid in a date range,
// keyed as "itemID|YYYY-MM-DD".
func (a *App) paidDates(from, to string) (map[string]bool, error) {
	rows, err := a.db.Query(`SELECT item_id, date FROM paid WHERE date BETWEEN ? AND ?`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id int64
		var date string
		if err := rows.Scan(&id, &date); err != nil {
			return nil, err
		}
		out[fmt.Sprintf("%d|%s", id, date)] = true
	}
	return out, rows.Err()
}

func currencySymbol(cur string) string {
	switch strings.ToUpper(cur) {
	case "RUB", "RUR", "₽":
		return "₽"
	case "USD":
		return "$"
	case "EUR":
		return "€"
	case "GBP":
		return "£"
	case "KZT":
		return "₸"
	case "UAH":
		return "₴"
	}
	return cur
}

func (a *App) money(c int64, signed bool) string {
	sign := ""
	if c < 0 {
		c = -c
		if signed {
			sign = "−"
		}
	} else if signed && c > 0 {
		sign = "+"
	}
	if c == 0 {
		sign = ""
	}
	whole := strconv.FormatInt(c/100, 10)
	var b strings.Builder
	for i := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteRune('\u2004')
		}
		b.WriteByte(whole[i])
	}
	return sign + b.String() + "\u00a0" + a.sym
}

// plainAmount formats cents for an input field without trailing zeros:
// 2500000 -> "25000", 1250 -> "12.5", 1234 -> "12.34".
func plainAmount(c int64) string {
	if c < 0 {
		return "-" + plainAmount(-c)
	}
	whole, frac := c/100, c%100
	switch {
	case frac == 0:
		return strconv.FormatInt(whole, 10)
	case frac%10 == 0:
		return fmt.Sprintf("%d.%d", whole, frac/10)
	}
	return fmt.Sprintf("%d.%02d", whole, frac)
}

func dateOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// base builds the shared page data. The month comes from ?m=YYYY-MM.
func (a *App) base(r *http.Request, page, heading, path string, monthNav bool) (Base, time.Time, time.Time) {
	first := dateOnly(time.Now())
	first = time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
	if t, err := time.Parse("2006-01", r.URL.Query().Get("m")); err == nil {
		first = t
	}
	last := first.AddDate(0, 1, -1)
	b := Base{
		Page: page, Heading: heading, Path: path, MonthNav: monthNav,
		Month: first.Format("2006-01"), Title: first.Format("January 2006"),
		Prev: first.AddDate(0, -1, 0).Format("2006-01"), Next: first.AddDate(0, 1, 0).Format("2006-01"),
	}
	b.Back = path + "?m=" + b.Month
	return b, first, last
}

func (a *App) render(w http.ResponseWriter, page string, v any) {
	var buf bytes.Buffer
	if err := a.pages[page].ExecuteTemplate(&buf, "layout.html", v); err != nil {
		log.Println(err)
		http.Error(w, "template error", 500)
		return
	}
	buf.WriteTo(w)
}

// plan is everything derived from the items for one month.
type plan struct {
	byDay         map[int][]Chip
	undated       []Chip
	rows          []Row
	planned       []Planned // dated piggy deposits this month
	income, spend int64
	pigPlan       int64 // planned for the piggy bank this month
	pigLeft       int64 // planned for the piggy bank, not yet confirmed
	edit          Form
}

func (a *App) plan(first, last, today time.Time, editID int64) (*plan, error) {
	items, err := a.items()
	if err != nil {
		return nil, err
	}
	ents, err := a.pigEntries(first.Format(isoDate), last.Format(isoDate))
	if err != nil {
		return nil, err
	}
	paid, err := a.paidDates(first.Format(isoDate), last.Format(isoDate))
	if err != nil {
		return nil, err
	}
	saved := map[string]pigEntry{} // "itemID|date" -> the deposit that confirms it
	for _, e := range ents {
		if e.ItemID > 0 {
			saved[fmt.Sprintf("%d|%s", e.ItemID, e.Date)] = e
		}
	}
	p := &plan{byDay: map[int][]Chip{}, edit: Form{Sign: "out", EveryN: "1", Unit: "month"}}
	add := func(c int64) {
		if c > 0 {
			p.income += c
		} else {
			p.spend -= c
		}
	}
	for _, it := range items {
		pos := it.Amount > 0
		row := Row{ID: it.ID, Name: it.Name, Repeat: it.Repeat(), Pos: pos, Piggy: it.Piggy, Next: "—"}
		if it.Dated() {
			row.Amount = a.money(it.Amount, true)
			for _, d := range it.Occurrences(first, last) {
				date := d.Format(isoDate)
				chip := Chip{ID: it.ID, Name: it.Name, Amount: row.Amount, Pos: pos, Date: date}
				if it.Piggy {
					e, done := saved[fmt.Sprintf("%d|%s", it.ID, date)]
					chip.Piggy, chip.Due, chip.Done, chip.Markable = true, !d.After(today), done, true
					chip.Raw = plainAmount(it.Amount)
					pl := Planned{ItemID: it.ID, Name: it.Name, Date: d.Format("Mon 2 Jan"), ISO: date, Raw: chip.Raw,
						Amount: a.money(it.Amount, false), Due: chip.Due, Done: done}
					p.pigPlan += it.Amount
					if done {
						chip.Amount = a.money(e.Amount, true)
						pl.Saved = a.money(e.Amount, false)
					} else {
						p.pigLeft += it.Amount
					}
					p.planned = append(p.planned, pl)
				} else {
					add(it.Amount)
					// A dated payment before today has already happened.
					// Today's and future ones can be marked paid by hand.
					chip.Done = d.Before(today) || paid[fmt.Sprintf("%d|%s", it.ID, date)]
					chip.Markable = !d.Before(today)
				}
				p.byDay[d.Day()] = append(p.byDay[d.Day()], chip)
			}
			if occ := it.Occurrences(today, today.AddDate(2, 0, 0)); len(occ) > 0 {
				row.Next = occ[0].Format("2 Jan 2006")
			}
		} else {
			row.Amount = "≈ " + a.money(it.Amount, true)
			p.undated = append(p.undated, Chip{ID: it.ID, Name: it.Name, Amount: row.Amount + " " + it.Repeat(), Pos: pos, Piggy: it.Piggy})
			if it.Piggy {
				p.pigPlan += it.MonthlyCents()
				p.pigLeft += it.MonthlyCents()
			} else {
				add(it.MonthlyCents())
			}
		}
		p.rows = append(p.rows, row)
		if it.ID == editID {
			unit, n := it.Unit, strconv.Itoa(it.EveryN)
			if it.EveryN == 0 {
				unit, n = "once", "1"
			}
			sign := "out"
			if it.Piggy {
				sign = "piggy"
			} else if pos {
				sign = "in"
			}
			anchor := ""
			if it.Dated() {
				anchor = it.Anchor.Format(isoDate)
			}
			amount := it.Amount
			if amount < 0 {
				amount = -amount
			}
			p.edit = Form{it.ID, it.Name, plainAmount(amount), sign, n, unit, anchor}
		}
	}
	sortPlanned(p.planned)
	return p, nil
}

func (a *App) calendar(w http.ResponseWriter, r *http.Request) {
	today := dateOnly(time.Now())
	b, first, last := a.base(r, "calendar", "", "/", true)
	b.Heading = b.Title
	p, err := a.plan(first, last, today, 0)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	v := CalendarView{Base: b, Dows: []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}, Undated: p.undated}
	off := (int(first.Weekday()) + 6) % 7
	for i := 0; i < off; i++ {
		v.Cells = append(v.Cells, Cell{Blank: true})
	}
	isThisMonth := first.Year() == today.Year() && first.Month() == today.Month()
	for d := 1; d <= last.Day(); d++ {
		chips := p.byDay[d]
		sort.Slice(chips, func(i, j int) bool { return chips[i].Name < chips[j].Name })
		v.Cells = append(v.Cells, Cell{Day: d, Today: isThisMonth && d == today.Day(), Chips: chips})
	}
	for len(v.Cells)%7 != 0 {
		v.Cells = append(v.Cells, Cell{Blank: true})
	}
	v.Income, v.Spend = a.money(p.income, false), a.money(p.spend, false)
	v.PigPlan = a.money(p.pigPlan, false)
	v.Net, v.NetPos = a.money(p.income-p.spend, true), p.income-p.spend >= 0
	free := p.income - p.spend - p.pigPlan
	v.Free, v.FreePos = a.money(free, true), free >= 0
	// Free money is a plain remainder, so it never carries a leading plus.
	v.Free = strings.TrimPrefix(v.Free, "+")
	// The allocation bar divides the month's income between spending, the
	// piggy bank and what is left. Spending plus planned savings can exceed
	// income when the month is short, so that sum sets the scale instead.
	denom := p.income
	if s := p.spend + p.pigPlan; s > denom {
		denom = s
	}
	if denom > 0 {
		v.HasAlloc = true
		v.SpendShare = float64(p.spend) / float64(denom) * 100
		v.PigShare = float64(p.pigPlan) / float64(denom) * 100
		if free > 0 {
			v.FreeShare = float64(free) / float64(denom) * 100
		}
	}
	a.render(w, "calendar", v)
}

func (a *App) itemsPage(w http.ResponseWriter, r *http.Request) {
	today := dateOnly(time.Now())
	b, first, last := a.base(r, "items", "Items", "/items", false)
	editID, _ := strconv.ParseInt(r.URL.Query().Get("edit"), 10, 64)
	p, err := a.plan(first, last, today, editID)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	a.render(w, "items", ItemsView{Base: b, Rows: p.rows, Edit: p.edit})
}

// back sends the browser to the page a form came from. Only local paths
// are accepted, anything else falls back to def.
func back(w http.ResponseWriter, r *http.Request, def string) {
	http.Redirect(w, r, safeBack(r.FormValue("back"), def), http.StatusSeeOther)
}

func safeBack(to, def string) string {
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.HasPrefix(to, "/\\") {
		return def
	}
	return to
}

func (a *App) save(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("name"))
	cents, ok := parseCents(r.FormValue("amount"))
	if name == "" || !ok {
		http.Error(w, "name and a numeric amount are required", 400)
		return
	}
	// "piggy" is a transfer into the piggy bank: stored positive, flagged.
	sign := r.FormValue("sign")
	piggy := 0
	switch sign {
	case "out":
		cents = -cents
	case "piggy":
		piggy = 1
	}
	anchor := r.FormValue("anchor")
	if anchor != "" {
		if _, err := time.Parse(isoDate, anchor); err != nil {
			http.Error(w, "bad date", 400)
			return
		}
	}
	unit := r.FormValue("unit")
	n, _ := strconv.Atoi(r.FormValue("every_n"))
	switch {
	case unit == "once":
		if anchor == "" {
			http.Error(w, "a one-off payment needs a date", 400)
			return
		}
		unit, n = "month", 0
	case unit != "day" && unit != "year":
		unit = "month"
		fallthrough
	default:
		if n < 1 {
			n = 1
		}
	}
	var err error
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if id > 0 {
		_, err = a.db.Exec(`UPDATE items SET name=?,amount=?,every_n=?,unit=?,anchor=?,piggy=? WHERE id=?`, name, cents, n, unit, anchor, piggy, id)
	} else {
		_, err = a.db.Exec(`INSERT INTO items(name,amount,every_n,unit,anchor,piggy) VALUES(?,?,?,?,?,?)`, name, cents, n, unit, anchor, piggy)
	}
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	back(w, r, "/items")
}

func (a *App) del(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if _, err := a.db.Exec(`DELETE FROM items WHERE id=?`, id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	// deposits already made stay in the piggy bank, they just stop pointing at the item
	if _, err := a.db.Exec(`UPDATE piggy SET item_id=NULL WHERE item_id=?`, id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if _, err := a.db.Exec(`DELETE FROM paid WHERE item_id=?`, id); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	back(w, r, "/items")
}

// setPaid ticks or unticks one dated occurrence. Regular payments use the
// paid marker; for piggy deposits the tick records the planned deposit in the
// piggy log so the balance and history stay truthful.
// It is an idempotent set, so a double click cannot undo the first click.
func (a *App) setPaid(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	date := r.FormValue("date")
	if id <= 0 {
		http.Error(w, "bad item", 400)
		return
	}
	if _, err := time.Parse(isoDate, date); err != nil {
		http.Error(w, "bad date", 400)
		return
	}
	var name string
	var amount int64
	var piggy int
	err := a.db.QueryRow(`SELECT name,amount,piggy FROM items WHERE id=?`, id).Scan(&name, &amount, &piggy)
	if err == sql.ErrNoRows {
		http.Error(w, "item not found", 404)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	switch r.FormValue("paid") {
	case "1":
		if piggy != 0 {
			if amount < 0 {
				amount = -amount
			}
			_, err = a.db.Exec(`INSERT OR IGNORE INTO piggy(date,amount,note,item_id) VALUES(?,?,?,?)`, date, amount, name, id)
		} else {
			_, err = a.db.Exec(`INSERT OR IGNORE INTO paid(item_id,date) VALUES(?,?)`, id, date)
		}
	case "0":
		if piggy != 0 {
			_, err = a.db.Exec(`DELETE FROM piggy WHERE item_id=? AND date=?`, id, date)
		} else {
			_, err = a.db.Exec(`DELETE FROM paid WHERE item_id=? AND date=?`, id, date)
		}
	default:
		http.Error(w, "paid must be 0 or 1", 400)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	back(w, r, "/")
}
