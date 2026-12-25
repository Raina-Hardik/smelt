package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestOpenUpgradesOldDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// schema is still the shape shipped before the added columns.
	if _, err := conn.Exec(schema + `INSERT INTO runs (run_id, started_at) VALUES ('old', 1);
		INSERT INTO jobs (run_id, source_path, updated_at) VALUES ('old', 'a', 1);`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	for range 2 { // the second open must be a no-op
		d, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.GetRun("old")
		if err != nil || r == nil || r.ProgramID != "" || r.Message != "" {
			t.Errorf("run = %+v, err = %v", r, err)
		}
		if jobs, err := d.LiveJobs("old"); err != nil || len(jobs) != 1 {
			t.Errorf("jobs = %v, err = %v", jobs, err)
		}
		_ = d.Close()
	}
}

func TestStartRunFillsServerCreatedRowOnce(t *testing.T) {
	d := openMemory(t)
	if err := d.CreateRun("r", "prog", "nightly"); err != nil {
		t.Fatal(err)
	}
	if err := d.StartRun("r", "nightly", 3); err != nil {
		t.Fatal(err)
	}
	r, _ := d.GetRun("r")
	if r.Total != 3 || r.ProgramID != "prog" {
		t.Errorf("run = %+v", r)
	}
	if err := d.StartRun("r", "", 5); err == nil {
		t.Error("reusing a run ID should fail")
	}
}
