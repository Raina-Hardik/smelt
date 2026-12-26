package thermal

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kernel drivers that report CPU or GPU temperature. Others (drives, wifi,
// batteries, chassis) say nothing about the encode.
var chips = []string{"coretemp", "k10temp", "zenpower", "amdgpu", "i915", "xe", "nouveau", "cpu_thermal"}

type sensor struct {
	input    string
	critical float64
}

// newReader finds the sensors under root (/sys) once and returns a function
// that combines them. The same chip may be listed twice, which is harmless.
func newReader(root string, nvidia bool) func(context.Context) (reading, error) {
	sensors := append(hwmonSensors(root), zoneSensors(root)...)

	return func(ctx context.Context) (reading, error) {
		r := reading{critical: defaultCritical, headroom: defaultCritical}
		add := func(temp, critical float64) {
			r.temp = max(r.temp, temp)
			r.critical = min(r.critical, critical)
			r.headroom = min(r.headroom, critical-temp)
		}
		for _, s := range sensors {
			if t, ok := readMilli(s.input); ok {
				add(t, s.critical)
			}
		}
		if t := nvidiaTemp(ctx, nvidia); t > 0 {
			add(t, defaultCritical)
		}
		if r.temp == 0 {
			return reading{}, ErrNoSensor
		}
		return r, nil
	}
}

func hwmonSensors(root string) (found []sensor) {
	names, _ := filepath.Glob(filepath.Join(root, "class/hwmon/hwmon*/name"))
	for _, n := range names {
		if !slices.Contains(chips, readText(n)) {
			continue
		}
		inputs, _ := filepath.Glob(filepath.Join(filepath.Dir(n), "temp*_input"))
		for _, in := range inputs {
			found = append(found, sensor{in, criticalFrom(strings.TrimSuffix(in, "_input") + "_crit")})
		}
	}
	return found
}

func zoneSensors(root string) (found []sensor) {
	types, _ := filepath.Glob(filepath.Join(root, "class/thermal/thermal_zone*/type"))
	for _, t := range types {
		kind := strings.ToLower(readText(t))
		if !slices.ContainsFunc([]string{"pkg", "cpu", "gpu", "soc"}, func(k string) bool { return strings.Contains(kind, k) }) {
			continue
		}
		dir, critical := filepath.Dir(t), float64(defaultCritical)
		trips, _ := filepath.Glob(filepath.Join(dir, "trip_point_*_type"))
		for _, trip := range trips {
			if readText(trip) == "critical" {
				critical = min(critical, criticalFrom(strings.TrimSuffix(trip, "_type")+"_temp"))
			}
		}
		found = append(found, sensor{filepath.Join(dir, "temp"), critical})
	}
	return found
}

// criticalFrom reads a critical temperature, or assumes one when the file is
// missing or implausible.
func criticalFrom(path string) float64 {
	if c, ok := readMilli(path); ok && c >= 60 {
		return c
	}
	return defaultCritical
}

func readText(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// readMilli reads a sysfs value in thousandths of a degree, ignoring the
// placeholders some drivers report for a missing sensor.
func readMilli(path string) (float64, bool) {
	n, err := strconv.ParseFloat(readText(path), 64)
	if c := n / 1000; err == nil && c > 0 && c < 150 {
		return c, true
	}
	return 0, false
}

// nvidiaTemp is the hottest NVIDIA GPU, or 0 when it is not wanted or cannot be
// read.
func nvidiaTemp(ctx context.Context, wanted bool) float64 {
	if !wanted {
		return 0
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=temperature.gpu", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	var hottest float64
	for f := range strings.FieldsSeq(string(out)) {
		if t, err := strconv.ParseFloat(f, 64); err == nil {
			hottest = max(hottest, t)
		}
	}
	return hottest
}
