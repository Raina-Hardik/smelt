package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
subprocesses with SMELT_RUN_ID set. Open the listen
address in a browser for the dashboard: live progress, programs, run history
and logs.

Programs with a schedule start on their own while the server is running. Cron
expressions use the server's local time (set TZ to change it). Times missed
while the server is down or the machine is asleep are skipped, and a program
that is still running is not started again.

Set SMELT_API_TOKEN (or --token-file) to require "Authorization: Bearer <token>"
on every /api/ route except the health check. Listening beyond loopback needs a
token. The connection itself is plain HTTP: use a TLS proxy or a VPN on networks
you don't trust.

Set SMELT_NOTIFY_URL to a webhook address to hear about failed program runs:
an ntfy topic, a Discord webhook, or any address that accepts a JSON POST. Use
--notify-on always to hear about successful runs too.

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
  GET    /docs                   interactive Scalar API reference
  GET    /                       the dashboard`,
	Example: `  smelt serve
  SMELT_API_TOKEN=$(openssl rand -hex 32) smelt serve --addr 0.0.0.0:7700
  smelt serve --addr 0.0.0.0:7700 --token-file /run/secrets/smelt-token
  SMELT_NOTIFY_URL=https://ntfy.sh/my-topic smelt serve
  smelt serve --max-files 2
  smelt serve --addr 127.0.0.1:7700 --scripts-dir /var/lib/smelt/scripts`,
	RunE:         runServe,
	SilenceUsage: true,
}

func init() {
	serveCmd.Flags().String("addr", "127.0.0.1:7700", "listen address")
	serveCmd.Flags().String("scripts-dir", "", "directory for rendered program scripts and run logs (default: scripts/ next to the history database)")
	serveCmd.Flags().Int("max-files", 0, "files processed at once across all programs; 0 = no limit beyond each program's own workers")
	serveCmd.Flags().String("token-file", "", "read the API token from this file instead of SMELT_API_TOKEN")
	serveCmd.Flags().Bool("no-auth", false, "allow listening beyond loopback without a token; only for use behind an authenticating proxy")
	serveCmd.Flags().String("notify-on", "failure", "which program runs to report to SMELT_NOTIFY_URL: failure|always (cancelled runs are never reported)")
	serveCmd.Flags().String("notify-format", "auto", "message format for SMELT_NOTIFY_URL: auto|ntfy|discord|json; auto recognises discord.com and hosts starting with ntfy, and otherwise sends JSON")
	rootCmd.AddCommand(serveCmd)
}

func runServe(cmd *cobra.Command, _ []string) error {
	addr, _ := cmd.Flags().GetString("addr")
	scriptsDir, _ := cmd.Flags().GetString("scripts-dir")

	token, err := apiToken(cmd)
	if err != nil {
		return exitErr(2, err)
	}
	noAuth, _ := cmd.Flags().GetBool("no-auth")
	if err := server.CheckExposure(addr, token, noAuth); err != nil {
		return exitErr(2, err)
	}

	notifyOn, _ := cmd.Flags().GetString("notify-on")
	notifyFormat, _ := cmd.Flags().GetString("notify-format")
	notifier, err := server.NewNotifier(os.Getenv(server.NotifyEnv), notifyFormat, notifyOn)
	if err != nil {
		return exitErr(2, err)
	}

	dbPath, err := filepath.Abs(viper.GetString("smelt.db")) // scripts may run from another directory
	if err != nil {
		return err
	}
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
	srv.Token = token
	srv.Notifier = notifier
	srv.MaxFiles, _ = cmd.Flags().GetInt("max-files")
	if srv.MaxFiles < 0 {
		return exitErr(2, fmt.Errorf("--max-files must not be negative"))
	}
	return srv.Start(cmd.Context(), addr)
}

// apiToken reads the token from --token-file, else from the environment. It is
// deliberately not a flag value: those are visible to every user in ps.
func apiToken(cmd *cobra.Command) (string, error) {
	path, _ := cmd.Flags().GetString("token-file")
	if path == "" {
		return os.Getenv(server.TokenEnv), nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read --token-file: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", fmt.Errorf("--token-file %s is empty", path)
	}
	return token, nil
}
