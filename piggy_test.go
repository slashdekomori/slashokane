package main

import "testing"

func TestParseCents(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"12", 1200, true},
		{"12.5", 1250, true},
		{" 12,50 ", 1250, true},
		{"-7.25", 725, true}, // sign comes from the form's type, not the number
		{"0.1", 10, true},
		{"abc", 0, false},
		{"", 0, false},
		{"NaN", 0, false},
		{"Inf", 0, false},
	}
	for _, c := range cases {
		got, ok := parseCents(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parseCents(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPigAvg(t *testing.T) {
	today := d(2026, 12, 12)
	cases := []struct {
		bal   int64
		first string
		want  int64
	}{
		{500000, "", 0},                // no entries yet
		{300000, "2026-12-04", 300000}, // first month counts as one
		{300000, "2026-11-30", 150000}, // Nov + Dec
		{100000, "2026-10-01", 33333},  // rounds
		{-5000, "2026-11-01", -2500},
		{100000, "2027-03-01", 100000}, // a future first entry never divides by < 1
	}
	for _, c := range cases {
		if got := pigAvg(c.bal, c.first, today); got != c.want {
			t.Errorf("pigAvg(%d, %q) = %d, want %d", c.bal, c.first, got, c.want)
		}
	}
}
