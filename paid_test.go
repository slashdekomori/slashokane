package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func testApp(t *testing.T) *App {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		t.Fatal(err)
	}
	return &App{db: db, cur: "RUB", sym: "₽"}
}

func TestSetPaidIsIdempotent(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec(`INSERT INTO items(id,name,amount,every_n,unit,anchor,piggy) VALUES(1,'Serena VPN',-30000,1,'month','2026-12-14',0)`); err != nil {
		t.Fatal(err)
	}
	post := func(paid string) *httptest.ResponseRecorder {
		form := url.Values{"id": {"1"}, "date": {"2026-12-14"}, "paid": {paid}, "back": {"/?m=2026-12"}}
		req := httptest.NewRequest("POST", "/paid", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		a.setPaid(rec, req)
		return rec
	}
	count := func() int {
		var n int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM paid WHERE item_id=1 AND date='2026-12-14'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	rec := post("1")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("mark paid: got status %d, want 303", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/?m=2026-12" {
		t.Fatalf("mark paid: got redirect %q", loc)
	}
	if n := count(); n != 1 {
		t.Fatalf("after mark paid: %d rows, want 1", n)
	}
	post("1")
	if n := count(); n != 1 {
		t.Fatalf("after repeated mark paid: %d rows, want 1", n)
	}
	post("0")
	if n := count(); n != 0 {
		t.Fatalf("after unmark paid: %d rows, want 0", n)
	}
}

func TestPlanPaidState(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec(`INSERT INTO items(id,name,amount,every_n,unit,anchor,piggy) VALUES
		(1,'Past',-100,1,'month','2026-12-13',0),
		(2,'Today',-30000,1,'month','2026-12-14',0),
		(3,'Future',-200,1,'month','2026-12-15',0),
		(4,'Piggy',250000,1,'month','2026-12-13',1)`); err != nil {
		t.Fatal(err)
	}
	find := func(p *plan, day int, name string) Chip {
		t.Helper()
		for _, c := range p.byDay[day] {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("chip %q on day %d not found", name, day)
		return Chip{}
	}
	planFor := func() *plan {
		t.Helper()
		p, err := a.plan(d(2026, 12, 1), d(2026, 12, 31), d(2026, 12, 14), 0)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := planFor()
	if past := find(p, 13, "Past"); !past.Done || past.Markable {
		t.Errorf("past chip: got Done=%v Markable=%v, want true false", past.Done, past.Markable)
	}
	if today := find(p, 14, "Today"); today.Done || !today.Markable {
		t.Errorf("today chip: got Done=%v Markable=%v, want false true", today.Done, today.Markable)
	}
	if future := find(p, 15, "Future"); future.Done || !future.Markable {
		t.Errorf("future chip: got Done=%v Markable=%v, want false true", future.Done, future.Markable)
	}
	if piggy := find(p, 13, "Piggy"); piggy.Done || !piggy.Markable || !piggy.Piggy {
		t.Errorf("piggy chip: got Done=%v Markable=%v Piggy=%v, want false true true", piggy.Done, piggy.Markable, piggy.Piggy)
	}

	if _, err := a.db.Exec(`INSERT INTO paid(item_id,date) VALUES(2,'2026-12-14')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.db.Exec(`INSERT INTO piggy(date,amount,note,item_id) VALUES('2026-12-13',250000,'Piggy',4)`); err != nil {
		t.Fatal(err)
	}
	p = planFor()
	if today := find(p, 14, "Today"); !today.Done || !today.Markable {
		t.Errorf("marked today chip: got Done=%v Markable=%v, want true true", today.Done, today.Markable)
	}
	if piggy := find(p, 13, "Piggy"); !piggy.Done || !piggy.Markable {
		t.Errorf("marked piggy chip: got Done=%v Markable=%v, want true true", piggy.Done, piggy.Markable)
	}
}

func TestSetPaidPiggy(t *testing.T) {
	a := testApp(t)
	if _, err := a.db.Exec(`INSERT INTO items(id,name,amount,every_n,unit,anchor,piggy) VALUES(2,'Pension save',2500000,1,'month','2026-12-20',1)`); err != nil {
		t.Fatal(err)
	}
	post := func(paid string) *httptest.ResponseRecorder {
		form := url.Values{"id": {"2"}, "date": {"2026-12-20"}, "paid": {paid}, "back": {"/?m=2026-12"}}
		req := httptest.NewRequest("POST", "/paid", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		a.setPaid(rec, req)
		return rec
	}
	count := func() int {
		var n int
		if err := a.db.QueryRow(`SELECT COUNT(*) FROM piggy WHERE item_id=2 AND date='2026-12-20'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	rec := post("1")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("mark piggy saved: got status %d, want 303", rec.Code)
	}
	if n := count(); n != 1 {
		t.Fatalf("after mark piggy saved: %d rows, want 1", n)
	}
	var amount int64
	var note string
	if err := a.db.QueryRow(`SELECT amount,note FROM piggy WHERE item_id=2 AND date='2026-12-20'`).Scan(&amount, &note); err != nil {
		t.Fatal(err)
	}
	if amount != 2500000 || note != "Pension save" {
		t.Fatalf("piggy row = %d %q, want 2500000 %q", amount, note, "Pension save")
	}
	post("1")
	if n := count(); n != 1 {
		t.Fatalf("after repeated mark piggy saved: %d rows, want 1", n)
	}
	post("0")
	if n := count(); n != 0 {
		t.Fatalf("after unmark piggy saved: %d rows, want 0", n)
	}
}
