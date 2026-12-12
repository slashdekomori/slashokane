package main

import "testing"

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
