package workflow

import (
	"errors"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Schedule is a parsed cron expression, evaluated in local time.
type Schedule struct{ s cron.Schedule }

// ParseSchedule parses a standard five-field cron expression or one of the
// @hourly/@daily/@weekly/@monthly/@yearly shorthands. "@every" is refused: it
// has no fixed times to match, and crontab does not support it either.
func ParseSchedule(expr string) (Schedule, error) {
	if strings.HasPrefix(strings.TrimSpace(expr), "@every") {
		return Schedule{}, errors.New("@every is not supported; use a five-field cron expression")
	}
	s, err := cron.ParseStandard(expr)
	return Schedule{s: s}, err
}

// Matches reports whether the schedule fires in the minute containing t.
func (s Schedule) Matches(t time.Time) bool {
	m := t.Truncate(time.Minute)
	return s.s.Next(m.Add(-time.Second)).Equal(m)
}

// Next returns the first firing time after t, or the zero time if there is
// none (e.g. "0 0 31 2 *").
func (s Schedule) Next(t time.Time) time.Time { return s.s.Next(t) }
