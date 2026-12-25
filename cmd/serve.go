package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	_ "time/tzdata" // schedules honour TZ even in images without zoneinfo

	"github.com/Raina-Hardik/smelt/internal/server"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the smelt HTTP API server",
	Long: `Start the smelt HTTP API server. Stores programs in the history database,
renders them to shell scripts on demand, and executes them as background
subprocesses with SMELT_RUN_ID set. The dashboard WebUI connects to this server
to manage programs, trigger runs, and watch live progress.

Programs with a schedule start on their own while the server is running. Cron
expressions use the server's local time (set TZ to change it). Times missed
while the server is down or the machine is asleep are skipped, and a program
that is still running is not started again.

API routes:
  GET    /api/health
  GET    /api/programs
  POST   /api/programs
  GET    /api/programs/{id}
  PUT    /api/programs/{id}
  DELETE /api/programs/{id}
  POST   /api/programs/{id}/run
  POST   /api/programs/preview   (render the script without storing it)
  GET    /api/runs               ?limit=N&status=running|done|failed|cancelled
  GET    /api/runs/{id}
  GET    /api/runs/{id}/log      ?offset=N (tail the run's output)
  DELETE /api/runs/{id}          (cancel: SIGTERM to subprocess)
  GET    /api/stats              (space saved, totals)
  GET    /openapi.yaml           the API contract (source of truth)
  GET    /docs                   interactive Scalar API reference`,
	Example: `  smelt serve
  smelt serve --addr 0.0.0.0:7700
  smelt serve --max-files 2
  smelt serve --addr 127.0.0.1:7700 --scripts-dir /var/lib/smelt/scripts`,
	RunE:         runServe,
	SilenceUsage: true,
}

func init() {
	// TODO(auth): the API has no authentication. Add JWT bearer-token auth and
	// make a non-loopback --addr require it; the full plan is in
	// internal/server/server.go (search "TODO(auth)").
	serveCmd.Flags().String("addr", "127.0.0.1:7700", "listen address")
	serveCmd.Flags().String("scripts-dir", "", "directory for rendered program scripts and run logs (default: scripts/ next to the history database)")
	serveCmd.Flags().Int("max-files", 0, "files processed at once across all programs; 0 = no limit beyond each program's own workers")
	rootCmd.AddCommand(serveCmd)
}

func runServe(cmd *cobra.Command, _ []string) error {
	addr, _ := cmd.Flags().GetString("addr")
	scriptsDir, _ := cmd.Flags().GetString("scripts-dir")

	dbPath := viper.GetString("smelt.db")
	database, err := openDB()
	if err != nil {
		return fmt.Errorf("open history db: %w", err)
	}
	if database == nil {
		return fmt.Errorf("history DB is required for serve (--db must not be empty)")
	}
	defer func() { _ = database.Close() }()

	if scriptsDir == "" {
		scriptsDir = filepath.Join(filepath.Dir(dbPath), "scripts")
	}
	if err := os.MkdirAll(scriptsDir, 0o755); err != nil {
		return fmt.Errorf("create scripts dir %s: %w", scriptsDir, err)
	}

	bin, err := os.Executable()
	if err != nil {
		bin = "smelt"
	}

	srv := server.New(database, scriptsDir, bin, dbPath)
	srv.MaxFiles, _ = cmd.Flags().GetInt("max-files")
	if srv.MaxFiles < 0 {
		return exitErr(2, fmt.Errorf("--max-files must not be negative"))
	}
	return srv.Start(cmd.Context(), addr)
}
