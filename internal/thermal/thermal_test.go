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
	return func(context.Context) (reading, error) { return reading{temp, critical, critical - temp}, nil }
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
				load = nextLoad(load, temp, limit)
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
	if got := nextLoad(0.5, 40, 75); got != 0.55 {
		t.Errorf("cool: %v, want a small step up", got)
	}
	if got := nextLoad(1, 40, 75); got != 1 {
		t.Errorf("already full: %v", got)
	}
	if got := nextLoad(0.5, 84, 75); got != minLoad {
		t.Errorf("far over: %v, want the minimum", got)
	}
	if got := nextLoad(0, 60, 75); got < minLoad {
		t.Errorf("cooled down: %v, want running again", got)
	}
}

func TestSessionSuspendsAndAlwaysResumes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var temp atomic.Int64
		temp.Store(40)
		g, err := newGovernor(t.Context(), 75, func(context.Context) (reading, error) {
			t := float64(temp.Load())
			return reading{t, 100, 100 - t}, nil
		})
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
			_ = s.pace(ctx,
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
		if peak, _, load := s.Stats(); peak != 97 || load <= 0 || load >= 1 {
			t.Errorf("stats = %d, %v", peak, load)
		}
	})
}

func TestLosingTheSensorsStopsTheEncode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lost atomic.Bool
		g, err := newGovernor(t.Context(), 75, func(context.Context) (reading, error) {
			if lost.Load() {
				return reading{}, ErrNoSensor
			}
			return reading{40, 100, 60}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		nop := func() error { return nil }
		go func() { done <- g.Session().pace(t.Context(), nop, nop) }()

		time.Sleep(time.Minute)
		lost.Store(true)
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if load, _, _ := g.next(t.Context(), time.Now()); load > startLoad {
			t.Errorf("load = %v while blind", load)
		}
		lost.Store(false)
		time.Sleep(time.Minute)
		if len(done) != 0 {
			t.Fatal("a short gap stopped the encode")
		}
		lost.Store(true)
		if err := <-done; !errors.Is(err, ErrNoSensor) {
			t.Errorf("err = %v", err)
		}
	})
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
	if r, err := newReader(root, false)(t.Context()); err != nil || r != (reading{61, 100, 39}) {
		t.Errorf("thermal zone: %v, %v", r, err)
	}

	write("class/hwmon/hwmon0/name", "nvme")
	write("class/hwmon/hwmon0/temp1_input", "99000")
	write("class/hwmon/hwmon1/name", "coretemp")
	write("class/hwmon/hwmon1/temp1_input", "70000")
	write("class/hwmon/hwmon1/temp1_crit", "95000")
	write("class/hwmon/hwmon1/temp2_input", "72000")
	write("class/hwmon/hwmon1/temp3_input", "-274000")
	if r, err := newReader(root, false)(t.Context()); err != nil || r != (reading{72, 95, 25}) {
		t.Errorf("hwmon: %v, %v; the drive must not count", r, err)
	}

	// A GPU chip must not hide a CPU that only has a thermal zone, and each
	// sensor counts against its own critical point.
	root = t.TempDir()
	write("class/hwmon/hwmon0/name", "amdgpu")
	write("class/hwmon/hwmon0/temp1_input", "86000")
	write("class/thermal/thermal_zone0/type", "x86_pkg_temp")
	write("class/thermal/thermal_zone0/temp", "40000")
	write("class/thermal/thermal_zone0/trip_point_0_type", "passive")
	write("class/thermal/thermal_zone0/trip_point_0_temp", "70000")
	write("class/thermal/thermal_zone0/trip_point_1_type", "critical")
	write("class/thermal/thermal_zone0/trip_point_1_temp", "90000")
	if r, err := newReader(root, false)(t.Context()); err != nil || r != (reading{86, 90, 14}) {
		t.Errorf("both kinds: %v, %v", r, err)
	}
}

func TestGovernorIgnoresShortSpikes(t *testing.T) {
	temps := []float64{60, 60, 60, 97, 60, 60, 60}
	g, err := newGovernor(t.Context(), 75, func(context.Context) (reading, error) {
		temp := temps[0]
		if len(temps) > 1 {
			temps = temps[1:]
		}
		return reading{temp, 100, 100 - temp}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var loads []float64
	for i := range 5 {
		load, _, err := g.next(t.Context(), time.Unix(int64(i*10), 0))
		if err != nil {
			t.Fatal(err)
		}
		loads = append(loads, load)
	}
	if loads[2] != 0 {
		t.Errorf("load at 97 of 100 = %v, want a pause", loads[2])
	}
	if loads[3] <= loads[1] {
		t.Errorf("loads = %v, want it to keep climbing after the spike", loads)
	}
}

func TestGovernorBacksOffFromSteadyHeat(t *testing.T) {
	g, err := newGovernor(t.Context(), 75, fixed(85, 105))
	if err != nil {
		t.Fatal(err)
	}
	if load, _, _ := g.next(t.Context(), time.Now()); load != minLoad {
		t.Errorf("load = %v, want %v", load, minLoad)
	}
}
