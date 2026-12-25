package server

import (
	"context"
	"errors"
	"time"

	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/rs/zerolog/log"
)

// runScheduler starts scheduled programs until ctx is cancelled. It behaves
// like cron: each minute is checked once, and minutes missed while the machine
// was asleep or the server was down are not made up for.
func (s *Server) runScheduler(ctx context.Context) {
	for {
		now := time.Now()
		next := now.Truncate(time.Minute).Add(time.Minute)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
			s.startDue(time.Now())
		}
	}
}

// startDue starts every program whose schedule fires in the minute of now.
func (s *Server) startDue(now time.Time) {
	recs, err := s.db.ListPrograms()
	if err != nil {
		log.Error().Err(err).Msg("scheduler: could not list programs")
		return
	}
	for _, rec := range recs {
		if rec.Schedule == "" {
			continue
		}
		l := log.With().Str("program", rec.Name).Str("program_id", rec.ID).Logger()
		sched, err := workflow.ParseSchedule(rec.Schedule)
		if err != nil {
			l.Warn().Err(err).Str("schedule", rec.Schedule).Msg("scheduler: ignoring invalid schedule")
			continue
		}
		if !sched.Matches(now) {
			continue
		}
		runID, err := s.startStored(rec)
		switch {
		case errors.Is(err, errAlreadyRunning):
			l.Info().Str("run_id", runID).Msg("scheduler: skipped, previous run is still going")
		case err != nil:
			l.Error().Err(err).Msg("scheduler: could not start program")
		default:
			l.Info().Str("run_id", runID).Msg("scheduler: started program")
		}
	}
}
