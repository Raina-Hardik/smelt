package cmd

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var errQueueEmpty = errors.New("no files left in this run")

var nextCmd = &cobra.Command{
	Use:   "next",
	Short: "Claim the next queued file of a tracked run",
	Long: `Claim the next queued file of a tracked run and print its path. Several workers
can call this at once: each file is handed out exactly once.

A worker's previous file is settled first: if it is still 'queued', no rule
matched it and it becomes 'skipped'. With --limit, next waits while that many
files are already in progress across all runs that use next.

Emitted automatically in the scripts smelt serve generates; rarely run by hand.
Requires --run-id and a history database.`,
	Example: `  while f=$(smelt next --run-id "$RUN_ID" --worker 1); do
      smelt do "$f" transcode --codec h265 --run-id "$RUN_ID" -y
  done`,
	Args:         cobra.NoArgs,
	RunE:         runNext,
	SilenceUsage: true,
}

func init() {
	nextCmd.Flags().String("worker", "1", "name of the calling worker, unique within the run")
	nextCmd.Flags().Int("limit", 0, "wait while this many files are in progress across all runs; 0 = no limit")
	rootCmd.AddCommand(nextCmd)
}

func runNext(cmd *cobra.Command, _ []string) error {
	worker, _ := cmd.Flags().GetString("worker")
	limit, _ := cmd.Flags().GetInt("limit")
	runID := viper.GetString("smelt.run_id")
	if runID == "" || worker == "" {
		return exitErr(2, errors.New("next requires --run-id and a non-empty --worker"))
	}

	database, err := openDB()
	if err != nil {
		return exitErr(2, fmt.Errorf("open history db: %w", err))
	}
	if database == nil {
		return exitErr(2, errors.New("next requires a history database (--db must not be empty)"))
	}
	defer func() { _ = database.Close() }()

	if err := database.ReleaseClaim(runID, worker); err != nil {
		return exitErr(2, fmt.Errorf("settle previous file: %w", err))
	}
	for {
		path, left, err := database.ClaimJob(runID, worker, limit)
		if err != nil {
			return exitErr(2, fmt.Errorf("claim next file: %w", err))
		}
		if path != "" {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), path)
			return err
		}
		if !left {
			cmd.SilenceErrors = true // the normal end of a worker loop, not a failure
			return exitErr(1, errQueueEmpty)
		}
		select {
		case <-cmd.Context().Done():
			return cmd.Context().Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
