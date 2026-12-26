package cmd

import (
	"bytes"
	"flag"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/spf13/cobra"
)

var updateDocs = flag.Bool("update-docs", false, "rewrite the --help blocks in docs/CLI.md")

const cliDoc = "../docs/CLI.md"

// helpText is what `<command> --help` prints, with the machine-specific
// database path replaced by the placeholder the docs use.
func helpText(t *testing.T, c *cobra.Command) string {
	t.Helper()
	var b bytes.Buffer
	c.SetOut(&b)
	defer c.SetOut(nil)
	c.InitDefaultHelpFlag()
	if err := c.Help(); err != nil {
		t.Fatal(err)
	}
	// pflag quotes string defaults with %q, which doubles a Windows path's backslashes.
	out := strings.ReplaceAll(b.String(), strconv.Quote(db.DefaultPath()), `"$XDG_DATA_HOME/smelt/history.db"`)
	out = strings.ReplaceAll(out, db.DefaultPath(), "$XDG_DATA_HOME/smelt/history.db")
	return strings.TrimSpace(out)
}

// TestCLIDocMatchesHelp keeps every --help block in docs/CLI.md identical to
// the real help screen. Run `just docs-help` to rewrite them after a change.
func TestCLIDocMatchesHelp(t *testing.T) {
	raw, err := os.ReadFile(cliDoc)
	if err != nil {
		t.Fatal(err)
	}
	rootCmd.InitDefaultHelpCmd()
	rootCmd.InitDefaultCompletionCmd()
	rootCmd.InitDefaultVersionFlag()
	doc := strings.ReplaceAll(string(raw), "\r\n", "\n") // Git for Windows may check out CRLF
	heading := regexp.MustCompile("(?m)^## `smelt( [a-z -]+)?`$")
	documented := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(doc, -1) {
		name := strings.TrimSpace(m[1])
		documented[name] = true
		c, _, err := rootCmd.Find(strings.Fields(name))
		if err != nil {
			t.Errorf("docs describe unknown command %q", name)
			continue
		}
		start := strings.Index(doc, m[0]+"\n")
		end := len(doc)
		if next := strings.Index(doc[start+len(m[0]):], "\n## `"); next >= 0 {
			end = start + len(m[0]) + next
		}
		section := doc[start:end]
		const marker = "### `--help` output\n\n```\n"
		i := strings.Index(section, marker)
		if i < 0 {
			t.Errorf("%s: no --help block", c.CommandPath())
			continue
		}
		body := section[i+len(marker):]
		j := strings.Index("\n"+body, "\n```")
		block := strings.TrimSpace(body[:j])
		want := helpText(t, c)
		if block == want {
			continue
		}
		if !*updateDocs {
			t.Errorf("%s: --help block in docs/CLI.md is out of date; run `just docs-help`", c.CommandPath())
			continue
		}
		at := start + i + len(marker)
		doc = doc[:at] + want + "\n" + doc[at+j:]
	}
	for _, c := range rootCmd.Commands() {
		if !documented[c.Name()] && !c.Hidden && c.Name() != "help" && c.Name() != "completion" {
			t.Errorf("%s: not documented in docs/CLI.md", c.Name())
		}
	}
	if *updateDocs {
		if err := os.WriteFile(cliDoc, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
