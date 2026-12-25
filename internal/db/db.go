package db

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite connection.
type DB struct{ db *sql.DB }

// Record captures one completed (or failed) transcode operation.
type Record struct {
	SourcePath  string
	SourceMtime int64
	SourceSize  int64
	SourceCodec string
	OutputPath  string
	OutputSize  int64
	TargetCodec string
	Encoder     string
	Backend     string
	CRF         int
	Preset      string
	DurationMs  int64
	ElapsedMs   int64
	Status      string // "done" | "failed"
	ErrorMsg    string
	CompletedAt time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS transcodes (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    source_path  TEXT    NOT NULL,
    source_mtime INTEGER NOT NULL,
    source_size  INTEGER NOT NULL DEFAULT 0,
    source_codec TEXT    NOT NULL DEFAULT '',
    output_path  TEXT    NOT NULL,
    output_size  INTEGER NOT NULL DEFAULT 0,
    target_codec TEXT    NOT NULL,
    encoder      TEXT    NOT NULL,
    backend      TEXT    NOT NULL DEFAULT '',
    crf          INTEGER NOT NULL DEFAULT 0,
    preset       TEXT    NOT NULL DEFAULT '',
    duration_ms  INTEGER NOT NULL DEFAULT 0,
    elapsed_ms   INTEGER NOT NULL DEFAULT 0,
    status       TEXT    NOT NULL CHECK(status IN ('done','failed')),
    error_msg    TEXT    NOT NULL DEFAULT '',
    completed_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_source ON transcodes(source_path, source_mtime);
CREATE INDEX IF NOT EXISTS idx_completed ON transcodes(completed_at);

CREATE TABLE IF NOT EXISTS runs (
    run_id      TEXT    PRIMARY KEY,
    name        TEXT    NOT NULL DEFAULT '',
    started_at  INTEGER NOT NULL,
    finished_at INTEGER,
    status      TEXT    NOT NULL DEFAULT 'running'
                        CHECK(status IN ('running','done','failed','cancelled')),
    total       INTEGER NOT NULL DEFAULT 0,
    ok          INTEGER NOT NULL DEFAULT 0,
    failed      INTEGER NOT NULL DEFAULT 0,
    skipped     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_runs_status ON runs(status);

CREATE TABLE IF NOT EXISTS jobs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id      TEXT    NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
    source_path TEXT    NOT NULL,
    status      TEXT    NOT NULL DEFAULT 'queued'
                        CHECK(status IN ('queued','running','done','failed','skipped')),
    pct         REAL    NOT NULL DEFAULT 0,
    speed       TEXT    NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_run ON jobs(run_id, status);

CREATE TABLE IF NOT EXISTS programs (
    id         TEXT    PRIMARY KEY,
    name       TEXT    NOT NULL DEFAULT '',
    schedule   TEXT    NOT NULL DEFAULT '',
    src        TEXT    NOT NULL,
    ext        TEXT    NOT NULL DEFAULT 'mkv,mp4,avi',
    rules_json TEXT    NOT NULL DEFAULT '[]',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
`

// addedColumns lists columns introduced after a table first shipped. CREATE
// TABLE IF NOT EXISTS leaves existing databases alone, so Open adds these.
var addedColumns = []struct{ table, column, def string }{
	{"runs", "program_id", "TEXT NOT NULL DEFAULT ''"},
	{"runs", "pid", "INTEGER NOT NULL DEFAULT 0"},
	{"runs", "message", "TEXT NOT NULL DEFAULT ''"},
	{"jobs", "message", "TEXT NOT NULL DEFAULT ''"},
	{"jobs", "claimed_by", "TEXT NOT NULL DEFAULT ''"},
	{"programs", "workers", "INTEGER NOT NULL DEFAULT 1"},
}

func migrate(conn *sql.DB) error {
	for _, c := range addedColumns {
		var n int
		if err := conn.QueryRow(
			`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name=?`, c.table, c.column,
		).Scan(&n); err != nil {
			return fmt.Errorf("inspect %s.%s: %w", c.table, c.column, err)
		}
		if n > 0 {
			continue
		}
		_, err := conn.Exec("ALTER TABLE " + c.table + " ADD COLUMN " + c.column + " " + c.def)
		// Another smelt process may have added it between the check and here.
		if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return fmt.Errorf("add %s.%s: %w", c.table, c.column, err)
		}
	}
	return nil
}

// connPragmas are applied to every connection the pool opens, via the DSN.
// Running them once with Exec only configures whichever pooled connection
// happens to serve it: all others would have busy_timeout=0 and
// foreign_keys=OFF, so concurrent writers (worker goroutines, plus the server
// and CLI processes sharing the file) fail with SQLITE_BUSY and lose rows.
var connPragmas = []string{
	"journal_mode(WAL)",
	"synchronous(NORMAL)",
	"busy_timeout(5000)",
	"foreign_keys(1)",
}

// dsn builds a SQLite URI for path with connPragmas applied per connection.
// Going through url.URL escapes characters (spaces, '?', '#') that would
// otherwise be read as URI syntax.
func dsn(path string) string {
	q := url.Values{}
	for _, p := range connPragmas {
		q.Add("_pragma", p)
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // file:///C:/dir/h.db
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	return u.String()
}

// Open opens (or creates) the SQLite database at path. WAL mode is enabled for
// concurrent reads during writes, and every pooled connection gets a busy
// timeout so concurrent writers wait instead of failing.
func Open(path string) (*DB, error) {
	path, err := filepath.Abs(path) // in a file:// URI a relative path's first folder reads as a host
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	conn, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(schema); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := migrate(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &DB{db: conn}, nil
}

// Close closes the underlying connection.
func (d *DB) Close() error { return d.db.Close() }

// Insert records the outcome of a transcode operation.
func (d *DB) Insert(r Record) error {
	_, err := d.db.Exec(`
		INSERT INTO transcodes
			(source_path, source_mtime, source_size, source_codec,
			 output_path, output_size, target_codec, encoder, backend,
			 crf, preset, duration_ms, elapsed_ms,
			 status, error_msg, completed_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.SourcePath, r.SourceMtime, r.SourceSize, r.SourceCodec,
		r.OutputPath, r.OutputSize, r.TargetCodec, r.Encoder, r.Backend,
		r.CRF, r.Preset, r.DurationMs, r.ElapsedMs,
		r.Status, r.ErrorMsg, r.CompletedAt.Unix(),
	)
	return err
}

// KeptOriginal reports whether an earlier encode of this exact file to codec was
// discarded for not being smaller. Such a record names the source as its own
// output; one for a file written elsewhere (or since replaced) does not match.
func (d *DB) KeptOriginal(path string, mtime int64, codec string) bool {
	var n int
	err := d.db.QueryRow(
		`SELECT 1 FROM transcodes WHERE source_path=? AND source_mtime=? AND status='done'
		 AND output_path=source_path AND output_size=source_size AND target_codec=? LIMIT 1`,
		path, mtime, codec,
	).Scan(&n)
	return err == nil && n == 1
}

// Recent returns the most recent records. Pass failedOnly=true to restrict to
// failed transcodes. The result is ordered newest-first.
func (d *DB) Recent(limit int, failedOnly bool) ([]Record, error) {
	q := `SELECT source_path, source_mtime, source_size, source_codec,
		         output_path, output_size, target_codec, encoder, backend,
		         crf, preset, duration_ms, elapsed_ms,
		         status, error_msg, completed_at
		  FROM transcodes`
	if failedOnly {
		q += ` WHERE status='failed'`
	}
	q += ` ORDER BY completed_at DESC LIMIT ?`

	rows, err := d.db.Query(q, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Record
	for rows.Next() {
		var r Record
		var completedAt int64
		if err := rows.Scan(
			&r.SourcePath, &r.SourceMtime, &r.SourceSize, &r.SourceCodec,
			&r.OutputPath, &r.OutputSize, &r.TargetCodec, &r.Encoder, &r.Backend,
			&r.CRF, &r.Preset, &r.DurationMs, &r.ElapsedMs,
			&r.Status, &r.ErrorMsg, &completedAt,
		); err != nil {
			return nil, err
		}
		r.CompletedAt = time.Unix(completedAt, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}

// RunRecord is a row from the runs table.
type RunRecord struct {
	RunID      string
	Name       string
	StartedAt  time.Time
	FinishedAt *time.Time
	Status     string
	Total      int
	OK         int
	Failed     int
	Skipped    int
	ProgramID  string // stored program the server started this run for, or ""
	PID        int    // script process the server started, or 0
	Message    string // why the run ended abnormally, or ""
}

const runCols = `run_id, name, started_at, finished_at, status, total, ok, failed, skipped, program_id, pid, message`

// JobRecord is a row from the jobs table.
type JobRecord struct {
	ID         int64
	RunID      string
	SourcePath string
	Status     string
	Pct        float64
	Speed      string
	Message    string // why the job failed or was skipped, or ""
	UpdatedAt  time.Time
}

// StartRun registers a run with status='running'. Call before dispatching files.
// A row the server already created with CreateRun is filled in rather than
// duplicated; any other existing run with this ID is an error.
func (d *DB) StartRun(runID, name string, total int) error {
	res, err := d.db.Exec(
		`INSERT INTO runs (run_id, name, started_at, status, total) VALUES (?,?,?,'running',?)
		 ON CONFLICT(run_id) DO UPDATE SET total=excluded.total
		 WHERE runs.status='running' AND runs.program_id<>'' AND runs.total=0`,
		runID, name, time.Now().Unix(), total,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("run %s already exists", runID)
	}
	return nil
}

// CreateRun registers a run the server is about to start for a stored program,
// before the script has scanned anything.
func (d *DB) CreateRun(runID, programID, name string) error {
	_, err := d.db.Exec(
		`INSERT INTO runs (run_id, program_id, name, started_at, status) VALUES (?,?,?,?,'running')`,
		runID, programID, name, time.Now().Unix(),
	)
	return err
}

// ActiveRunForProgram returns the ID of the program's running run, or "".
func (d *DB) ActiveRunForProgram(programID string) (string, error) {
	var id string
	err := d.db.QueryRow(
		`SELECT run_id FROM runs WHERE program_id=? AND status='running' LIMIT 1`, programID,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// SetRunPID records the script process behind a run, so a restarted server can
// tell whether it is still alive.
func (d *DB) SetRunPID(runID string, pid int) error {
	_, err := d.db.Exec(`UPDATE runs SET pid=? WHERE run_id=?`, pid, runID)
	return err
}

// FailRun closes a run that ended without finish-run, recording why. Runs that
// are no longer 'running' are left alone.
func (d *DB) FailRun(runID, message string) error {
	res, err := d.db.Exec(
		`UPDATE runs SET status='failed', message=?, finished_at=? WHERE run_id=? AND status='running'`,
		message, time.Now().Unix(), runID,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	return d.ReconcileAndFinishRun(runID)
}

// FinishRun updates a run's counters and marks it done or failed.
func (d *DB) FinishRun(runID string, ok, failed, skipped int) error {
	status := "done"
	if failed > 0 {
		status = "failed"
	}
	_, err := d.db.Exec(
		`UPDATE runs SET status=?, ok=?, failed=?, skipped=?, finished_at=? WHERE run_id=?`,
		status, ok, failed, skipped, time.Now().Unix(), runID,
	)
	return err
}

// CancelRun marks a run as cancelled. A run that already finished is left alone.
func (d *DB) CancelRun(runID string) error {
	_, err := d.db.Exec(
		`UPDATE runs SET status='cancelled', finished_at=? WHERE run_id=? AND status='running'`,
		time.Now().Unix(), runID,
	)
	return err
}

// ReconcileAndFinishRun closes a run by deriving its counts from the jobs table.
// Jobs still 'queued' (no rule matched them) become 'skipped'; jobs left
// 'running' (a worker died mid-encode) become 'failed', or 'skipped' when the
// run was cancelled, since stopping them was intended. The run's ok/failed/
// skipped counters and final status are then set from the reconciled job rows.
// A run already closed as cancelled or failed keeps that status and only has
// its counters brought up to date.
func (d *DB) ReconcileAndFinishRun(runID string) error {
	const cancelled = `EXISTS(SELECT 1 FROM runs r WHERE r.run_id=jobs.run_id AND r.status='cancelled')`
	now := time.Now().Unix()
	if _, err := d.db.Exec(
		`UPDATE jobs SET status='skipped', message=CASE WHEN `+cancelled+` THEN 'cancelled' ELSE 'left alone by the rules' END, updated_at=?
		 WHERE run_id=? AND status='queued'`,
		now, runID,
	); err != nil {
		return fmt.Errorf("reconcile queued jobs: %w", err)
	}
	if _, err := d.db.Exec(
		`UPDATE jobs SET
			status=CASE WHEN `+cancelled+` THEN 'skipped' ELSE 'failed' END,
			message=CASE WHEN `+cancelled+` THEN 'cancelled' ELSE 'interrupted' END, updated_at=?
		 WHERE run_id=? AND status='running'`,
		now, runID,
	); err != nil {
		return fmt.Errorf("reconcile running jobs: %w", err)
	}

	countBy := func(status string) (int, error) {
		var n int
		err := d.db.QueryRow(
			`SELECT COUNT(*) FROM jobs WHERE run_id=? AND status=?`, runID, status,
		).Scan(&n)
		return n, err
	}
	ok, err := countBy("done")
	if err != nil {
		return fmt.Errorf("count done: %w", err)
	}
	failed, err := countBy("failed")
	if err != nil {
		return fmt.Errorf("count failed: %w", err)
	}
	skipped, err := countBy("skipped")
	if err != nil {
		return fmt.Errorf("count skipped: %w", err)
	}

	status := "done"
	if failed > 0 {
		status = "failed"
	}
	if _, err := d.db.Exec(
		`UPDATE runs SET
			status=CASE WHEN status IN ('cancelled','failed') THEN status ELSE ? END,
			ok=?, failed=?, skipped=?, finished_at=COALESCE(finished_at, ?)
		 WHERE run_id=?`,
		status, ok, failed, skipped, now, runID,
	); err != nil {
		return fmt.Errorf("finish run: %w", err)
	}
	return nil
}

// AddJobs inserts a 'queued' job row for each path in a single transaction.
func (d *DB) AddJobs(runID string, paths []string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, p := range paths {
		if _, err := tx.Exec(
			`INSERT INTO jobs (run_id, source_path, status, updated_at) VALUES (?,?,?,?)`,
			runID, p, "queued", now,
		); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// UpdateJob upserts progress for a file within a run.
func (d *DB) UpdateJob(runID, sourcePath, status string, pct float64, speed string) error {
	_, err := d.db.Exec(`
		UPDATE jobs SET status=?, pct=?, speed=?, updated_at=?
		WHERE run_id=? AND source_path=?`,
		status, pct, speed, time.Now().Unix(), runID, sourcePath,
	)
	return err
}

// ClaimJob hands the run's next unclaimed file to worker. An empty path means
// nothing could be claimed: left reports whether that is only because limit
// files are already in progress across all running runs (0 = no limit). The
// claim is a single statement, so concurrent workers never get the same file.
func (d *DB) ClaimJob(runID, worker string, limit int) (path string, left bool, err error) {
	err = d.db.QueryRow(`
		UPDATE jobs SET claimed_by=?, updated_at=?
		WHERE id=(SELECT id FROM jobs
		          WHERE run_id=? AND status='queued' AND claimed_by='' ORDER BY id LIMIT 1)
		  AND (? <= 0 OR ? > (
		      SELECT COUNT(*) FROM jobs j JOIN runs r ON r.run_id=j.run_id
		      WHERE r.status='running' AND j.claimed_by<>'' AND j.status IN ('queued','running')))
		RETURNING source_path`,
		worker, time.Now().Unix(), runID, limit, limit,
	).Scan(&path)
	if !errors.Is(err, sql.ErrNoRows) {
		return path, err == nil, err
	}
	err = d.db.QueryRow(
		`SELECT EXISTS(SELECT 1 FROM jobs WHERE run_id=? AND status='queued' AND claimed_by='')`, runID,
	).Scan(&left)
	return "", left, err
}

// ReleaseClaim marks a file worker claimed but never processed as skipped.
func (d *DB) ReleaseClaim(runID, worker string) error {
	_, err := d.db.Exec(
		`UPDATE jobs SET status='skipped', message='left alone by the rules', updated_at=?
		 WHERE run_id=? AND claimed_by=? AND status='queued'`,
		time.Now().Unix(), runID, worker,
	)
	return err
}

// maxMessage bounds stored job messages; ffmpeg errors can carry long output.
const maxMessage = 2000

// FinishJob records a job's final status. message says why it failed or was
// skipped; pct is only advanced for completed jobs, so a failed one still
// shows how far it got.
func (d *DB) FinishJob(runID, sourcePath, status, message string) error {
	if r := []rune(message); len(r) > maxMessage {
		message = "…" + string(r[len(r)-maxMessage:])
	}
	_, err := d.db.Exec(`
		UPDATE jobs SET status=?, message=?, speed='', updated_at=?,
			pct=CASE WHEN ?='done' THEN 1.0 ELSE pct END
		WHERE run_id=? AND source_path=?`,
		status, message, time.Now().Unix(), status, runID, sourcePath,
	)
	return err
}

// ActiveRuns returns all runs with status='running', newest first.
func (d *DB) ActiveRuns() ([]RunRecord, error) {
	rows, err := d.db.Query(
		`SELECT ` + runCols + `
		 FROM runs WHERE status='running' ORDER BY started_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRunRows(rows)
}

// LiveJobs returns all job rows for a run, ordered by source_path.
func (d *DB) LiveJobs(runID string) ([]JobRecord, error) {
	rows, err := d.db.Query(
		`SELECT id, run_id, source_path, status, pct, speed, message, updated_at
		 FROM jobs WHERE run_id=? ORDER BY source_path`,
		runID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []JobRecord
	for rows.Next() {
		var j JobRecord
		var updatedAt int64
		if err := rows.Scan(&j.ID, &j.RunID, &j.SourcePath, &j.Status, &j.Pct, &j.Speed, &j.Message, &updatedAt); err != nil {
			return nil, err
		}
		j.UpdatedAt = time.Unix(updatedAt, 0)
		out = append(out, j)
	}
	return out, rows.Err()
}

// TranscodeCounts returns how many transcodes ever completed and failed.
func (d *DB) TranscodeCounts() (done, failed int, err error) {
	err = d.db.QueryRow(
		`SELECT COALESCE(SUM(status='done'),0), COALESCE(SUM(status='failed'),0) FROM transcodes`,
	).Scan(&done, &failed)
	return done, failed, err
}

// SpaceSaved returns the aggregate bytes saved across all completed transcodes
// where the output is smaller than the source.
func (d *DB) SpaceSaved() (int64, error) {
	var n int64
	err := d.db.QueryRow(
		`SELECT COALESCE(SUM(source_size - output_size), 0)
		 FROM transcodes
		 WHERE status='done' AND output_size < source_size AND output_size > 0`,
	).Scan(&n)
	return n, err
}

func scanRunRows(rows *sql.Rows) ([]RunRecord, error) {
	var out []RunRecord
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func scanRun(row rowScanner) (*RunRecord, error) {
	var r RunRecord
	var startedAt int64
	var finishedAt *int64
	if err := row.Scan(
		&r.RunID, &r.Name, &startedAt, &finishedAt,
		&r.Status, &r.Total, &r.OK, &r.Failed, &r.Skipped,
		&r.ProgramID, &r.PID, &r.Message,
	); err != nil {
		return nil, err
	}
	r.StartedAt = time.Unix(startedAt, 0)
	if finishedAt != nil {
		t := time.Unix(*finishedAt, 0)
		r.FinishedAt = &t
	}
	return &r, nil
}

// DefaultPath returns the platform-appropriate default database path.
//
// XDG_DATA_HOME is respected on all platforms. Platform fallbacks:
//   - Linux/other: ~/.local/share/smelt/history.db
//   - macOS:       ~/Library/Application Support/smelt/history.db
//   - Windows:     %LocalAppData%\smelt\history.db
func DefaultPath() string {
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "smelt", "history.db")
	}
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "smelt", "history.db")
		}
	case "darwin":
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, "Library", "Application Support", "smelt", "history.db")
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "share", "smelt", "history.db")
	}
	return "smelt-history.db"
}

// ProgramRecord is a row from the programs table.
// RulesJSON holds the rules as a JSON-encoded []workflow.Rule — the server
// layer (internal/server) is responsible for marshal/unmarshal so this package
// stays free of the workflow dependency.
type ProgramRecord struct {
	ID        string
	Name      string
	Schedule  string
	Src       string
	Ext       string // comma-separated, e.g. "mkv,mp4,avi"
	RulesJSON string // raw JSON []Rule
	Workers   int    // files processed at once
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateProgram inserts a new program row.
func (d *DB) CreateProgram(id, name, schedule, src, ext, rulesJSON string, workers int) error {
	now := time.Now().Unix()
	_, err := d.db.Exec(
		`INSERT INTO programs (id, name, schedule, src, ext, rules_json, workers, created_at, updated_at)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		id, name, schedule, src, ext, rulesJSON, workers, now, now,
	)
	return err
}

// GetProgram returns a single program by ID, or nil if not found.
func (d *DB) GetProgram(id string) (*ProgramRecord, error) {
	row := d.db.QueryRow(
		`SELECT id, name, schedule, src, ext, rules_json, workers, created_at, updated_at
		 FROM programs WHERE id=?`, id,
	)
	return scanProgramRow(row)
}

// ListPrograms returns all programs ordered by name.
func (d *DB) ListPrograms() ([]ProgramRecord, error) {
	rows, err := d.db.Query(
		`SELECT id, name, schedule, src, ext, rules_json, workers, created_at, updated_at
		 FROM programs ORDER BY name`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ProgramRecord
	for rows.Next() {
		p, err := scanProgramRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// UpdateProgram replaces a program's mutable fields.
func (d *DB) UpdateProgram(id, name, schedule, src, ext, rulesJSON string, workers int) error {
	_, err := d.db.Exec(
		`UPDATE programs SET name=?, schedule=?, src=?, ext=?, rules_json=?, workers=?, updated_at=?
		 WHERE id=?`,
		name, schedule, src, ext, rulesJSON, workers, time.Now().Unix(), id,
	)
	return err
}

// DeleteProgram removes a program by ID.
func (d *DB) DeleteProgram(id string) error {
	_, err := d.db.Exec(`DELETE FROM programs WHERE id=?`, id)
	return err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProgramRow(r rowScanner) (*ProgramRecord, error) {
	var p ProgramRecord
	var createdAt, updatedAt int64
	if err := r.Scan(&p.ID, &p.Name, &p.Schedule, &p.Src, &p.Ext, &p.RulesJSON, &p.Workers, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	p.CreatedAt = time.Unix(createdAt, 0)
	p.UpdatedAt = time.Unix(updatedAt, 0)
	return &p, nil
}

// RecentRuns returns the most recent runs, optionally filtered to a status.
func (d *DB) RecentRuns(limit int, status string) ([]RunRecord, error) {
	q := `SELECT ` + runCols + `
	      FROM runs`
	args := []any{}
	if status != "" {
		q += " WHERE status=?"
		args = append(args, status)
	}
	q += " ORDER BY started_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := d.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRunRows(rows)
}

// GetRun returns a single run by ID, or nil if not found.
func (d *DB) GetRun(runID string) (*RunRecord, error) {
	row := d.db.QueryRow(
		`SELECT `+runCols+`
		 FROM runs WHERE run_id=?`, runID,
	)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}
