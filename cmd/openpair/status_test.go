package main

import (
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{0, "0s"},
		{59 * time.Second, "59s"},
		{60 * time.Second, "1m0s"},
		{63 * time.Second, "1m3s"},
		{time.Hour, "1h0m"},
		{time.Hour + 2*time.Minute, "1h2m"},
		{24 * time.Hour, "1d0h"},
		{25*time.Hour + 3*time.Minute, "1d1h"},
		{-5 * time.Second, "0s"},
	}
	for _, tc := range cases {
		if got := formatDuration(tc.in); got != tc.want {
			t.Fatalf("formatDuration(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
