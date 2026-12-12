package main

import (
	"bytes"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"log"
	"math"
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

type App struct {
	db    *sql.DB
	pages map[string]*template.Template
	cur   string
	sym   string
}

type Chip struct {
	ID     int64
	Name   string
	Amount string
	Pos    bool
}
type Cell struct {
	Day          int
	Today, Blank bool
	Chips        []Chip
}
type Row struct {
	ID                         int64
	Name, Amount, Repeat, Next string
	Pos                        bool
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
	NetPos             bool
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
	if _, err := db.Exec(schema); err != nil {
		log.Fatal(err)
	}
	cur := env("CURRENCY", "RUB")
	a := &App{db: db, pages: map[string]*template.Template{}, cur: cur, sym: currencySymbol(cur)}
	for _, p := range []string{"calendar", "items"} {
		a.pages[p] = template.Must(template.ParseFS(tplFS, "layout.html", p+".html"))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", a.calendar)
	mux.HandleFunc("GET /items", a.itemsPage)
	mux.HandleFunc("POST /save", a.save)
	mux.HandleFunc("POST /delete", a.del)
	addr := env("ADDR", ":8080")
	log.Println("listening on", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func (a *App) items() ([]Item, error) {
	rows, err := a.db.Query(`SELECT id,name,amount,every_n,unit,anchor FROM items ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		var s string
		if err := rows.Scan(&it.ID, &it.Name, &it.Amount, &it.EveryN, &it.Unit, &s); err != nil {
			return nil, err
		}
		if s != "" {
			it.Anchor, _ = time.Parse("2006-01-02", s)
		}
		out = append(out, it)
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
			b.WriteRune('\u00a0')
		}
		b.WriteByte(whole[i])
	}
	return sign + b.String() + "\u00a0" + a.sym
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
	income, spend int64
	edit          Form
}

func (a *App) plan(first, last, today time.Time, editID int64) (*plan, error) {
	items, err := a.items()
	if err != nil {
		return nil, err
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
		row := Row{ID: it.ID, Name: it.Name, Repeat: it.Repeat(), Pos: pos, Next: "—"}
		if it.Dated() {
			row.Amount = a.money(it.Amount, true)
			for _, d := range it.Occurrences(first, last) {
				p.byDay[d.Day()] = append(p.byDay[d.Day()], Chip{it.ID, it.Name, row.Amount, pos})
				add(it.Amount)
			}
			if occ := it.Occurrences(today, today.AddDate(2, 0, 0)); len(occ) > 0 {
				row.Next = occ[0].Format("2 Jan 2006")
			}
		} else {
			row.Amount = "≈ " + a.money(it.Amount, true)
			p.undated = append(p.undated, Chip{it.ID, it.Name, row.Amount + " " + it.Repeat(), pos})
			add(it.MonthlyCents())
		}
		p.rows = append(p.rows, row)
		if it.ID == editID {
			unit, n := it.Unit, strconv.Itoa(it.EveryN)
			if it.EveryN == 0 {
				unit, n = "once", "1"
			}
			sign := "out"
			if pos {
				sign = "in"
			}
			anchor := ""
			if it.Dated() {
				anchor = it.Anchor.Format("2006-01-02")
			}
			p.edit = Form{it.ID, it.Name, fmt.Sprintf("%.2f", math.Abs(float64(it.Amount))/100), sign, n, unit, anchor}
		}
	}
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
	v.Net, v.NetPos = a.money(p.income-p.spend, true), p.income-p.spend >= 0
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
	f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(r.FormValue("amount")), ",", "."), 64)
	if name == "" || err != nil {
		http.Error(w, "name and a numeric amount are required", 400)
		return
	}
	cents := int64(math.Round(math.Abs(f) * 100))
	if r.FormValue("sign") == "out" {
		cents = -cents
	}
	anchor := r.FormValue("anchor")
	if anchor != "" {
		if _, err := time.Parse("2006-01-02", anchor); err != nil {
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
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if id > 0 {
		_, err = a.db.Exec(`UPDATE items SET name=?,amount=?,every_n=?,unit=?,anchor=? WHERE id=?`, name, cents, n, unit, anchor, id)
	} else {
		_, err = a.db.Exec(`INSERT INTO items(name,amount,every_n,unit,anchor) VALUES(?,?,?,?,?)`, name, cents, n, unit, anchor)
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
	back(w, r, "/items")
}
