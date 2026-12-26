package thermal

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestParseLimit(t *testing.T) {
	for in, want := range map[string]int{"": Off, "off": Off, "0": Off, "AUTO": Auto, " 75 ": 75, "50": 50, "95": 95} {
		if got, err := ParseLimit(in); err != nil || got != want {
			t.Errorf("ParseLimit(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"49", "96", "-1", "warm", "75C"} {
		if _, err := ParseLimit(in); err == nil {
			t.Errorf("ParseLimit(%q) was accepted", in)
		}
	}
}

func fixed(temp, critical float64) func(context.Context) (reading, error) {
	return func(context.Context) (reading, error) { return reading{temp, critical}, nil }
}

func TestAutoLimitStaysBelowCritical(t *testing.T) {
	for critical, want := range map[float64]int{100: 75, 110: 75, 85: 65} {
		g, err := newGovernor(t.Context(), Auto, fixed(40, critical))
		if err != nil || g.Limit() != want {
			t.Errorf("critical %v: limit %d, %v; want %d", critical, g.Limit(), err, want)
		}
	}
}

// A chip that heats towards ambient+rise*load must settle at the limit, from
// below, without passing it by much.
func TestLoadSettlesAtTheLimit(t *testing.T) {
	const ambient, limit = 45.0, 75.0
	for _, rise := range []float64{40, 55, 80} {
		for _, lag := range []float64{4, 15, 60} { // seconds
			load, temp, peak, sum := startLoad, ambient, 0.0, 0.0
			for i := range 900 { // 30 minutes
				temp += (ambient + rise*load - temp) * (1 - math.Exp(-2/lag))
				load = nextLoad(load, temp, limit, 100)
				peak = max(peak, temp)
				if i >= 600 {
					sum += temp
				}
			}
			if avg := sum / 300; avg < limit-4 || avg > limit+1 {
				t.Errorf("rise %v lag %v: settled at %.1f", rise, lag, avg)
			}
			if peak > limit+6 {
				t.Errorf("rise %v lag %v: peaked at %.1f", rise, lag, peak)
			}
		}
	}
}

func TestNextLoad(t *testing.T) {
	if got := nextLoad(0.5, 40, 75, 100); got != 0.55 {
		t.Errorf("cool: %v, want a small step up", got)
	}
	if got := nextLoad(1, 40, 75, 100); got != 1 {
		t.Errorf("already full: %v", got)
	}
	if got := nextLoad(0.5, 84, 75, 100); got != minLoad {
		t.Errorf("far over: %v, want the minimum", got)
	}
	if got := nextLoad(0.5, 95, 75, 100); got != 0 {
		t.Errorf("near critical: %v, want stopped", got)
	}
	if got := nextLoad(0, 60, 75, 100); got < minLoad {
		t.Errorf("cooled down: %v, want running again", got)
	}
}

func TestSessionSuspendsAndAlwaysResumes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var temp atomic.Int64
		temp.Store(40)
		g, err := newGovernor(t.Context(), 75, func(context.Context) (reading, error) { return reading{float64(temp.Load()), 100}, nil })
		if err != nil {
			t.Fatal(err)
		}
		var stopped bool
		var stoppedFor time.Duration
		var at time.Time
		s := g.Session()
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			s.pace(ctx,
				func() error { stopped, at = true, time.Now(); return nil },
				func() error { stopped = false; stoppedFor += time.Since(at); return nil })
		}()

		time.Sleep(time.Minute)
		synctest.Wait()
		if before := stoppedFor; before == 0 {
			t.Error("did not start gently")
		} else if time.Sleep(time.Minute); stoppedFor != before {
			t.Error("still pausing with plenty of headroom")
		}

		temp.Store(97)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if !stopped {
			t.Error("still running near the critical temperature")
		}
		cancel()
		<-done
		if stopped {
			t.Error("left suspended")
		}
		if peak, load := s.Stats(); peak != 97 || load <= 0 || load >= 1 {
			t.Errorf("stats = %d, %v", peak, load)
		}
	})
}

func TestSensorFailureFallsBackToAGentleLoad(t *testing.T) {
	g, err := newGovernor(t.Context(), 75, fixed(40, 100))
	if err != nil {
		t.Fatal(err)
	}
	g.load = 1
	g.read = func(context.Context) (reading, error) { return reading{}, ErrNoSensor }
	if load, _ := g.next(t.Context(), time.Now()); load != startLoad {
		t.Errorf("load = %v, want %v", load, startLoad)
	}
}

func TestReader(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := newReader(root, false)(t.Context()); !errors.Is(err, ErrNoSensor) {
		t.Errorf("no sensors: err = %v", err)
	}

	write("class/thermal/thermal_zone0/type", "x86_pkg_temp")
	write("class/thermal/thermal_zone0/temp", "61000")
	if r, err := newReader(root, false)(t.Context()); err != nil || r != (reading{61, 100}) {
		t.Errorf("thermal zone: %v, %v", r, err)
	}

	write("class/hwmon/hwmon0/name", "nvme")
	write("class/hwmon/hwmon0/temp1_input", "99000")
	write("class/hwmon/hwmon1/name", "coretemp")
	write("class/hwmon/hwmon1/temp1_input", "70000")
	write("class/hwmon/hwmon1/temp1_crit", "95000")
	write("class/hwmon/hwmon1/temp2_input", "72000")
	write("class/hwmon/hwmon1/temp3_input", "-274000")
	if r, err := newReader(root, false)(t.Context()); err != nil || r != (reading{72, 95}) {
		t.Errorf("hwmon: %v, %v; the drive must not count", r, err)
	}
}
