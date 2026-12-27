package cmd

import (
	"bytes"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/spf13/viper"
)

func TestNextHandsOutFilesThenExitsOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	_ = d.StartRun("r", "", 1)
	_ = d.AddJobs("r", []string{"/m/a b.mkv"})
	t.Cleanup(viper.Reset)
	if err := bindFlags(nextCmd, nil); err != nil {
		t.Fatal(err)
	}
	viper.Set("smelt.db", path)
	viper.Set("smelt.run_id", "r")

	var out bytes.Buffer
	nextCmd.SetOut(&out)
	nextCmd.SetContext(t.Context())
	t.Cleanup(func() { nextCmd.SetOut(nil); nextCmd.SilenceErrors = false })
	if err := runNext(nextCmd, nil); err != nil || out.String() != "/m/a b.mkv\n" {
		t.Fatalf("out = %q, err = %v", out.String(), err)
	}
	var ee *ExitError
	if err := runNext(nextCmd, nil); !errors.As(err, &ee) || ee.Code != 1 {
		t.Errorf("empty queue: err = %v, want exit code 1", err)
	}
	viper.Set("smelt.run_id", "")
	if err := runNext(nextCmd, nil); !errors.As(err, &ee) || ee.Code != 2 {
		t.Errorf("no run id: err = %v, want exit code 2", err)
	}
}
