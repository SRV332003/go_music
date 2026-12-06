package main

import "testing"

func TestBannerVersion(t *testing.T) {
	for in, want := range map[string]string{
		"v1.4.0":                                "v1.4.0",
		"v1.4.0-1-gf82559b-dirty":               "v1.4.0",
		"v1.4.0-12-gf82559b":                    "v1.4.0",
		"v1.4.0+dirty":                          "v1.4.0",
		"v1.4.1-0.20261207001122-f82559b4c3d2":  "v1.4.1-dev",
		"v1.4.1-0.20261207001122-f82559b+dirty": "v1.4.1-dev",
	} {
		if got := bannerVersion(in); got != want {
			t.Errorf("bannerVersion(%q) = %q, want %q", in, got, want)
		}
	}
}
