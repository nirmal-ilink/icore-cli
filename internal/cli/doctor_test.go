package cli

import "testing"

func TestParseHTTPDate(t *testing.T) {
	for _, v := range []string{"Fri, 04 Dec 2026 14:09:54 GMT", "Fri, 4 Dec 2026 14:09:54 GMT", "Friday, 04-Dec-26 14:09:54 GMT"} {
		got := parseHTTPDate(v)
		if got.IsZero() || got.UTC().Hour() != 14 || got.Day() != 4 {
			t.Errorf("%q -> %v", v, got)
		}
	}
	if !parseHTTPDate("garbage").IsZero() {
		t.Error("garbage parsed")
	}
}
