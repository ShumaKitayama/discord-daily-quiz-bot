package util

import (
	"testing"
	"time"
)

func TestCycleDate(t *testing.T) {
	loc := JST()
	tests := []struct {
		name string
		t    time.Time
		want string
	}{
		{"before noon JST", time.Date(2026, 12, 13, 11, 59, 59, 0, loc), "2026-12-12"},
		{"exact noon JST", time.Date(2026, 12, 13, 12, 0, 0, 0, loc), "2026-12-13"},
		{"midnight JST", time.Date(2026, 12, 14, 0, 0, 0, 0, loc), "2026-12-13"},
		{"UTC equivalent of 12:00 JST (03:00 UTC)", time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC), "2026-12-13"},
		{"UTC equivalent of 11:59 JST (02:59 UTC)", time.Date(2026, 12, 13, 2, 59, 59, 0, time.UTC), "2026-12-12"},
		{"year rollover before noon Jan 1", time.Date(2027, 1, 1, 11, 0, 0, 0, loc), "2026-12-31"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CycleDate(tt.t); got != tt.want {
				t.Fatalf("CycleDate(%v) = %q, want %q", tt.t, got, tt.want)
			}
		})
	}
}
