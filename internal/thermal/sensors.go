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

// newReader finds the sensors under root (/sys) once and returns a function
// that reads the hottest of them.
func newReader(root string, nvidia bool) func(context.Context) (reading, error) {
	var inputs []string
	names, _ := filepath.Glob(filepath.Join(root, "class/hwmon/hwmon*/name"))
	for _, n := range names {
		b, err := os.ReadFile(n)
		if err == nil && slices.Contains(chips, strings.TrimSpace(string(b))) {
			found, _ := filepath.Glob(filepath.Join(filepath.Dir(n), "temp*_input"))
			inputs = append(inputs, found...)
		}
	}
	if len(inputs) == 0 {
		types, _ := filepath.Glob(filepath.Join(root, "class/thermal/thermal_zone*/type"))
		for _, t := range types {
			b, err := os.ReadFile(t)
			kind := strings.ToLower(string(b))
			if err == nil && (strings.Contains(kind, "pkg") || strings.Contains(kind, "cpu") || strings.Contains(kind, "gpu") || strings.Contains(kind, "soc")) {
				inputs = append(inputs, filepath.Join(filepath.Dir(t), "temp"))
			}
		}
	}

	return func(ctx context.Context) (reading, error) {
		r := reading{critical: defaultCritical}
		for _, in := range inputs {
			t, ok := readMilli(in)
			if !ok {
				continue
			}
			r.temp = max(r.temp, t)
			if c, ok := readMilli(strings.TrimSuffix(in, "_input") + "_crit"); ok && c >= 60 {
				r.critical = min(r.critical, c)
			}
		}
		if nvidia {
			r.temp = max(r.temp, nvidiaTemp(ctx))
		}
		if r.temp == 0 {
			return reading{}, ErrNoSensor
		}
		return r, nil
	}
}

// readMilli reads a sysfs value in thousandths of a degree, ignoring the
// placeholders some drivers report for a missing sensor.
func readMilli(path string) (float64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if c := n / 1000; err == nil && c > 0 && c < 150 {
		return c, true
	}
	return 0, false
}

// nvidiaTemp is the hottest NVIDIA GPU, or 0 when it cannot be read.
func nvidiaTemp(ctx context.Context) float64 {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=temperature.gpu", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	var hottest float64
	for _, f := range strings.Fields(string(out)) {
		if t, err := strconv.ParseFloat(f, 64); err == nil {
			hottest = max(hottest, t)
		}
	}
	return hottest
}
