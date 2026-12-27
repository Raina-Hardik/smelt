package cmd

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func allCommands(c *cobra.Command) []*cobra.Command {
	out := []*cobra.Command{c}
	for _, sub := range c.Commands() {
		out = append(out, allCommands(sub)...)
	}
	return out
}

// Every flag must be read through viper, under a key docs/CONFIG.md documents,
// so a flag can never be a setting that config.yaml and SMELT_* can't reach.
func TestEveryFlagHasADocumentedViperKey(t *testing.T) {
	raw, err := os.ReadFile("../docs/CONFIG.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, c := range allCommands(rootCmd) {
		if !bound(c) {
			continue
		}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			key, ok := flagKey(c, f.Name)
			if !ok {
				t.Errorf("%s --%s has no viper key in cmd/bind.go", c.CommandPath(), f.Name)
				return
			}
			if !strings.Contains(doc, "`"+key+"`") {
				t.Errorf("%s --%s: key %s is not documented in docs/CONFIG.md", c.CommandPath(), f.Name, key)
			}
		})
	}
	for key, env := range envVarBindings {
		if !strings.Contains(doc, "`"+env+"`") {
			t.Errorf("%s (for %s) is not documented in docs/CONFIG.md", env, key)
		}
	}
}

func TestCompletionStillRuns(t *testing.T) {
	rootCmd.SetOut(io.Discard)
	t.Cleanup(func() { rootCmd.SetOut(nil) })
	for _, args := range [][]string{
		{"completion", "bash", "--no-descriptions"},
		{cobra.ShellCompRequestCmd, "transcode", "--co"},
	} {
		if err := execute(t, args...); err != nil {
			t.Errorf("smelt %s: %v", strings.Join(args, " "), err)
		}
	}
}

func TestCommandSettingsComeFromConfig(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "job.sh")
	cfg := filepath.Join(dir, "config.yaml")
	yaml := "workflow:\n  out: " + out + "\n  name: from-config\n  rules:\n    - when audio-lang eq jpn do transcode --audio-lang eng,jpn\n"
	if err := os.WriteFile(cfg, []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cfgFile = "" })

	if err := execute(t, "workflow", "--src", dir, "--config", cfg); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("workflow.out from config was not used: %v", err)
	}
	for _, want := range []string{"from-config", "--audio-lang eng,jpn"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("script does not contain %q", want)
		}
	}
}

func TestCommandSettingsComeFromEnv(t *testing.T) {
	root := t.TempDir()
	partial := filepath.Join(root, "a.transcoded.mkv")
	if err := os.WriteFile(partial, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SMELT_CLEAN_DRY_RUN", "true")

	if err := execute(t, "clean", "--src", root, "-y"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(partial); err != nil {
		t.Errorf("SMELT_CLEAN_DRY_RUN=true was ignored: %s was deleted", partial)
	}
}
