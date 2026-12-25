package workflow

import (
	"testing"
	"time"
)

func TestScheduleMatches(t *testing.T) {
	at := func(h, m, s int) time.Time { return time.Date(2026, 3, 4, h, m, s, 0, time.Local) }
	for _, tc := range []struct {
		expr string
		t    time.Time
		want bool
	}{
		{"0 3 * * *", at(3, 0, 0), true},
		{"0 3 * * *", at(3, 0, 42), true},
		{"0 3 * * *", at(3, 1, 0), false},
		{"*/15 * * * *", at(9, 45, 1), true},
		{"@daily", at(0, 0, 5), true},
		{"0 0 31 2 *", at(0, 0, 0), false},
	} {
		s, err := ParseSchedule(tc.expr)
		if err != nil {
			t.Fatalf("%s: %v", tc.expr, err)
		}
		if got := s.Matches(tc.t); got != tc.want {
			t.Errorf("%s at %s = %v, want %v", tc.expr, tc.t, got, tc.want)
		}
	}
	for _, bad := range []string{"", "nightly", "61 * * * *", "* * * *", "@every 5m"} {
		if _, err := ParseSchedule(bad); err == nil {
			t.Errorf("ParseSchedule(%q) should fail", bad)
		}
	}
}
