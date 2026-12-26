package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

func execute(t *testing.T, args ...string) error {
	t.Helper()
	viper.Reset()
	rootCmd.SetArgs(args)
	rootCmd.SetContext(t.Context())
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		viper.Reset()
		if c, _, err := rootCmd.Find(args); err == nil {
			c.Flags().Visit(func(f *pflag.Flag) {
				_ = f.Value.Set(f.DefValue)
				f.Changed = false
			})
		}
	})
	return rootCmd.Execute()
}

func TestCleanAcceptsYes(t *testing.T) {
	for answer, removed := range map[string]bool{"yes\n": true, "Y\n": true, "\n": false, "": false, "no\n": false} {
		dir := t.TempDir()
		orphan := filepath.Join(dir, "a.transcoded.mkv")
		if err := os.WriteFile(orphan, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		cleanCmd.SetIn(strings.NewReader(answer))
		t.Cleanup(func() { cleanCmd.SetIn(nil) })
		if err := execute(t, "clean", "--src", dir); err != nil {
			t.Errorf("answer %q: %v", answer, err)
		}
		if _, err := os.Stat(orphan); os.IsNotExist(err) != removed {
			t.Errorf("answer %q: removed = %v, want %v", answer, os.IsNotExist(err), removed)
		}
	}
}

func TestWorkflowRejectsABadSchedule(t *testing.T) {
	out := filepath.Join(t.TempDir(), "job.sh")
	if err := execute(t, "workflow", "--src", ".", "-o", out, "--schedule", "nope"); err == nil {
		t.Error("--schedule nope was accepted")
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("the script was written anyway")
	}
}
