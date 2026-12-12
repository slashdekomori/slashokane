package main

import "testing"

func TestPlainAmount(t *testing.T) {
	cases := map[int64]string{
		2500000: "25000",
		1250:    "12.5",
		1234:    "12.34",
		5:       "0.05",
		0:       "0",
		-1250:   "-12.5",
	}
	for in, want := range cases {
		if got := plainAmount(in); got != want {
			t.Errorf("plainAmount(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestSafeBack(t *testing.T) {
	cases := map[string]string{
		"/items?m=2026-12": "/items?m=2026-12",
		"/":                "/",
		"":                 "/items",
		"https://evil.com": "/items",
		"//evil.com":       "/items",
		"/\\evil.com":      "/items",
		"items":            "/items",
	}
	for in, want := range cases {
		if got := safeBack(in, "/items"); got != want {
			t.Errorf("safeBack(%q) = %q, want %q", in, got, want)
		}
	}
}
