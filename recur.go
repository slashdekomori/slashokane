package main

import (
	"fmt"
	"math"
	"time"
)

// Item is the only entity: positive Amount = income, negative = spending.
// Piggy items are transfers into the piggy bank (Amount stays positive): they
// are neither income nor spending, so the month summary counts them apart.
// Anchor zero = undated (approximate, counted as a monthly equivalent).
// EveryN 0 = one-off on Anchor.
type Item struct {
	ID     int64
	Name   string
	Amount int64 // cents
	EveryN int
	Unit   string // day | month | year
	Anchor time.Time
	Piggy  bool
}

func (it Item) Dated() bool { return !it.Anchor.IsZero() }

func daysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// nth returns the k-th occurrence, always computed from the anchor so the
// day-of-month never drifts (31 Jan -> 28 Feb -> 31 Mar).
func (it Item) nth(k int) time.Time {
	a, step := it.Anchor, it.EveryN*k
	if it.Unit == "day" {
		return a.AddDate(0, 0, step)
	}
	if it.Unit == "year" {
		step *= 12
	}
	total := a.Year()*12 + int(a.Month()) - 1 + step
	y, m := total/12, time.Month(total%12+1)
	d := a.Day()
	if dim := daysIn(y, m); d > dim {
		d = dim
	}
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Occurrences returns every payment date in [from, to], never before Anchor.
func (it Item) Occurrences(from, to time.Time) []time.Time {
	if !it.Dated() {
		return nil
	}
	if it.EveryN <= 0 {
		if !it.Anchor.Before(from) && !it.Anchor.After(to) {
			return []time.Time{it.Anchor}
		}
		return nil
	}
	var out []time.Time
	for k := 0; ; k++ {
		d := it.nth(k)
		if d.After(to) {
			break
		}
		if !d.Before(from) {
			out = append(out, d)
		}
	}
	return out
}

// MonthlyCents is the monthly equivalent, used for undated items.
func (it Item) MonthlyCents() int64 {
	n := float64(it.EveryN)
	if n < 1 {
		n = 1
	}
	f := 1 / n
	switch it.Unit {
	case "day":
		f = 30.4375 / n
	case "year":
		f = 1 / (12 * n)
	}
	return int64(math.Round(float64(it.Amount) * f))
}

func (it Item) Repeat() string {
	switch {
	case it.EveryN <= 0:
		return "once"
	case it.EveryN == 1:
		return "every " + it.Unit
	}
	return fmt.Sprintf("every %d %ss", it.EveryN, it.Unit)
}
