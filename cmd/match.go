package cmd

import (
	"os"

	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/spf13/cobra"
)

var matchCmd = &cobra.Command{
	Use:   "match <file>",
	Short: "Test per-file conditions; exits 0 if all match, 1 if not",
	Long: `Test one or more conditions against a media file.
Exits 0 if ALL specified conditions are true, 1 otherwise, and 2 if a value is
not valid. With no flags, always exits 0.

Intended for use in generated program scripts:

    smelt each --src /mnt/media | while IFS= read -r f; do
        if smelt match "$f" --codec-ne hevc --height-gt 1080; then
            smelt do "$f" transcode --codec h265 --crf 24 -y
        fi
    done

Conditions are AND-combined, and a flag given more than once must hold for
every value: --codec-ne hevc --codec-ne av1 matches files that are neither.
Each condition is one of the flags below. The command is silent on a mismatch,
so it is safe to use in shell if/elif chains.`,
	Example: `  smelt match movie.mkv --codec-ne hevc
  smelt match movie.mkv --codec-ne hevc --height-gt 1080
  smelt match movie.mkv --audio-ne aac
  smelt match clip.mp4 --duration-lt 60`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runMatch,
}

var matchConds []workflow.Cond

func init() {
	registerMatchFlags(matchCmd, &matchConds)
	matchCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return exitErr(2, err) })
	rootCmd.AddCommand(matchCmd)
}

// registerMatchFlags adds a flag for every condition a rule can use. Each time
// one is given, its condition is appended to conds.
func registerMatchFlags(cmd *cobra.Command, conds *[]workflow.Cond) {
	for _, f := range workflow.Fields {
		for _, op := range f.Ops {
			cmd.Flags().Var(&condFlag{conds, f.Type, workflow.Cond{Field: f.Name, Op: op.Name}}, f.Name+"-"+op.Name, op.Usage)
		}
	}
}

type condFlag struct {
	conds *[]workflow.Cond
	typ   string
	cond  workflow.Cond
}

func (f *condFlag) Type() string   { return f.typ }
func (f *condFlag) String() string { return "" }

func (f *condFlag) Set(v string) error {
	c := f.cond
	c.Value = v
	if err := c.Validate(); err != nil {
		return err
	}
	*f.conds = append(*f.conds, c)
	return nil
}

func runMatch(cmd *cobra.Command, args []string) error {
	f := workflow.NewFile(cmd.Context(), args[0])
	for _, c := range matchConds {
		// A file that can't be probed is a mismatch, and stays silent.
		if ok, err := c.Match(f); err != nil || !ok {
			os.Exit(1)
		}
	}
	return nil
}
