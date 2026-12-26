package thermal

import (
	"context"
	"errors"
	"os/exec"
	"testing"
)

func TestAttachKillsTheProcessWhenBlind(t *testing.T) {
	g, err := newGovernor(t.Context(), 75, fixed(40, 100))
	if err != nil {
		t.Fatal(err)
	}
	g.misses = maxMisses - 1
	g.read = func(context.Context) (reading, error) { return reading{}, ErrNoSensor }

	cmd := exec.CommandContext(t.Context(), "sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := g.Session()
	stop := s.Attach(t.Context(), cmd.Process)
	if err := cmd.Wait(); err == nil {
		t.Error("the process was not killed")
	}
	stop()
	if !errors.Is(s.Err(), ErrNoSensor) {
		t.Errorf("Err() = %v", s.Err())
	}
}
