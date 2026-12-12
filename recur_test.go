package main

import (
	"testing"
	"time"
)

func d(y int, m time.Month, day int) time.Time { return time.Date(y, m, day, 0, 0, 0, 0, time.UTC) }

func check(t *testing.T, got, want []time.Time) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range got {
		if !got[i].Equal(want[i]) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestMonthEndClampNoDrift(t *testing.T) {
	it := Item{EveryN: 1, Unit: "month", Anchor: d(2026, 1, 31)}
	check(t, it.Occurrences(d(2026, 2, 1), d(2026, 4, 30)),
		[]time.Time{d(2026, 2, 28), d(2026, 3, 31), d(2026, 4, 30)})
}

func TestEveryTwoMonthsFromAnchor(t *testing.T) {
	it := Item{EveryN: 2, Unit: "month", Anchor: d(2026, 1, 15)}
	check(t, it.Occurrences(d(2026, 2, 1), d(2026, 7, 31)),
		[]time.Time{d(2026, 3, 15), d(2026, 5, 15), d(2026, 7, 15)})
}

func TestYearlyLeapDay(t *testing.T) {
	it := Item{EveryN: 1, Unit: "year", Anchor: d(2024, 2, 29)}
	check(t, it.Occurrences(d(2025, 1, 1), d(2028, 12, 31)),
		[]time.Time{d(2025, 2, 28), d(2026, 2, 28), d(2027, 2, 28), d(2028, 2, 29)})
}

func TestNothingBeforeAnchor(t *testing.T) {
	it := Item{EveryN: 1, Unit: "month", Anchor: d(2026, 6, 10)}
	check(t, it.Occurrences(d(2026, 1, 1), d(2026, 5, 31)), nil)
}

func TestEveryNDaysAndOnce(t *testing.T) {
	it := Item{EveryN: 10, Unit: "day", Anchor: d(2026, 12, 1)}
	check(t, it.Occurrences(d(2026, 12, 1), d(2026, 12, 31)),
		[]time.Time{d(2026, 12, 1), d(2026, 12, 11), d(2026, 12, 21), d(2026, 12, 31)})
	once := Item{EveryN: 0, Anchor: d(2026, 12, 5)}
	check(t, once.Occurrences(d(2026, 12, 1), d(2026, 12, 31)), []time.Time{d(2026, 12, 5)})
	check(t, once.Occurrences(d(2027, 1, 1), d(2027, 1, 31)), nil)
}
