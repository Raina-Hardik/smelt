// Package thermal keeps an encode below a temperature limit by pausing it for
// part of every second: it starts gently, raises the load while there is
// headroom, and backs off when the limit is reached.
package thermal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Off and Auto are the special values ParseLimit returns.
	Off  = 0
	Auto = -1

	minLimit, maxLimit = 50, 95

	defaultCritical = 100 // assumed when the sensor does not report one
	autoCeiling     = 75
	autoHeadroom    = 20 // auto stays at least this far below critical

	startLoad = 0.4
	minLoad   = 0.1

	period         = time.Second
	sampleInterval = 2 * time.Second
	window         = 5 // samples whose median drives the load
	maxMisses      = 5 // failed samples in a row before the encode is stopped
)

// ErrNoSensor means the limit cannot be enforced on this machine.
var ErrNoSensor = errors.New("no CPU or GPU temperature sensor found (only Linux is supported)")

// ParseLimit reads a --max-temp value: off, auto, or degrees Celsius.
func ParseLimit(s string) (int, error) {
	switch s = strings.ToLower(strings.TrimSpace(s)); s {
	case "", "off", "0":
		return Off, nil
	case "auto":
		return Auto, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < minLimit || n > maxLimit {
		return 0, fmt.Errorf("--max-temp %q must be off, auto, or %d-%d", s, minLimit, maxLimit)
	}
	return n, nil
}

// reading combines the relevant sensors. headroom is the smallest distance of
// any sensor to its own critical point, which need not be the hottest one.
type reading struct{ temp, critical, headroom float64 }

// Governor decides how much of the time encodes may run. One is shared by every
// encode in a process, so parallel files respond to the same temperature.
type Governor struct {
	limit float64
	read  func(context.Context) (reading, error)

	mu      sync.Mutex
	load    float64
	stopped bool      // the last sample was close to critical
	recent  []float64 // the last few temperatures, oldest first
	sampled time.Time
	misses  int
}

// New returns a Governor for limit (Auto or degrees). nvidia also watches the
// NVIDIA GPU, which the kernel does not expose.
func New(ctx context.Context, limit int, nvidia bool) (*Governor, error) {
	if !supported {
		return nil, ErrNoSensor
	}
	return newGovernor(ctx, limit, newReader("/sys", nvidia))
}

func newGovernor(ctx context.Context, limit int, read func(context.Context) (reading, error)) (*Governor, error) {
	r, err := read(ctx)
	if err != nil {
		return nil, err
	}
	g := &Governor{limit: float64(limit), read: read, load: startLoad, recent: []float64{r.temp}}
	if limit == Auto {
		g.limit = min(autoCeiling, r.critical-autoHeadroom)
	}
	return g, nil
}

// Limit is the temperature being enforced, with auto resolved.
func (g *Governor) Limit() int { return int(g.limit) }

// next returns the share of time to run (0-1) and the latest temperature,
// reading the sensors when the previous sample is old enough. It fails once the
// temperature has been unknown for several samples.
//
// A core that turbos for a moment, for any program, can read 20 degrees hotter
// for one sample. The load follows the median so that it ignores those, while
// any single sample close to critical still pauses the encode at once.
func (g *Governor) next(ctx context.Context, now time.Time) (load, temp float64, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if now.Sub(g.sampled) < sampleInterval {
		return g.current(), g.last(), nil
	}
	g.sampled = now
	r, err := g.read(ctx)
	if err != nil {
		if g.misses++; g.misses >= maxMisses && ctx.Err() == nil {
			return 0, g.last(), fmt.Errorf("--max-temp: lost the temperature sensors: %w", err)
		}
		// Blind for a moment: no faster than the gentle starting load.
		g.load = min(g.load, startLoad)
		return g.current(), g.last(), nil
	}
	g.misses = 0
	g.stopped = r.headroom <= 5
	g.recent = append(g.recent, r.temp)
	g.recent = g.recent[max(0, len(g.recent)-window):]
	g.load = nextLoad(g.load, median(g.recent), g.limit)
	return g.current(), g.last(), nil
}

func (g *Governor) last() float64 { return g.recent[len(g.recent)-1] }

func (g *Governor) current() float64 {
	if g.stopped {
		return 0
	}
	return g.load
}

func median(v []float64) float64 {
	v = slices.Sorted(slices.Values(v))
	return v[len(v)/2]
}

// nextLoad is the control step: climb slowly, retreat quickly.
func nextLoad(load, temp, limit float64) float64 {
	over := temp - limit
	switch {
	case over >= 8:
		return minLoad
	case over > 0:
		load -= 0.03 * over
	case over < -1:
		load += min(0.05, 0.01*-over)
	}
	return min(1, max(minLoad, load))
}

// Session paces the ffmpeg processes of one file and records how it went.
type Session struct {
	g *Governor

	mu            sync.Mutex
	peak, sum     float64
	samples       int
	ran, measured time.Duration
	err           error
}

// Session starts tracking one file.
func (g *Governor) Session() *Session { return &Session{g: g} }

// Stats reports the hottest and average temperature and the average load (0-1).
func (s *Session) Stats() (peak, avg int, load float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.measured == 0 {
		return int(s.peak), int(s.peak), 1
	}
	return int(s.peak), int(s.sum/float64(s.samples) + 0.5), s.ran.Seconds() / s.measured.Seconds()
}

// Err is set when an encode was stopped because its temperature was unknown.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Attach paces p until the returned stop function is called. stop never leaves
// p suspended, so it can be waited for. p is killed if the sensors are lost.
func (s *Session) Attach(ctx context.Context, p *os.Process) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.pace(ctx, func() error { return suspend(p) }, func() error { return resume(p) }); err != nil {
			s.mu.Lock()
			s.err = err
			s.mu.Unlock()
			_ = p.Kill()
		}
	}()
	return func() {
		cancel()
		<-done
	}
}

func (s *Session) pace(ctx context.Context, suspend, resume func() error) error {
	for ctx.Err() == nil {
		began := time.Now()
		load, temp, err := s.g.next(ctx, began)
		if err != nil {
			return err
		}
		// Reading the sensors took part of the running time.
		run := max(time.Duration(load*float64(period)), time.Since(began))
		s.note(temp, min(run, period))
		if !sleep(ctx, run-time.Since(began)) {
			return nil
		}
		if run >= period {
			continue
		}
		if suspend() != nil {
			return nil // the process is gone
		}
		ok := sleep(ctx, period-run)
		// A load of 0 keeps it suspended until the hardware has cooled.
		for ok && load == 0 && err == nil {
			if load, temp, err = s.g.next(ctx, time.Now()); load == 0 && err == nil {
				s.note(temp, 0)
				ok = sleep(ctx, period)
			}
		}
		if resumeErr := resume(); err != nil || resumeErr != nil || !ok {
			return err
		}
	}
	return nil
}

func (s *Session) note(temp float64, ran time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peak = max(s.peak, temp)
	s.sum += temp
	s.samples++
	s.ran += ran
	s.measured += period
}

// sleep waits for d and reports false if ctx ended first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
