package server

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

var errAlreadyRunning = errors.New("program is already running")

// groupExitTimeout bounds how long a finished or cancelled script's remaining
// child processes get to clean up before they are killed.
const groupExitTimeout = 10 * time.Second

// runProc is a live script. done is closed once the process is gone and the
// run's final state is in the database.
type runProc struct {
	pid  int
	done chan struct{}
}

// scriptPath is where the rendered script for runID lives; its output goes to
// the same path plus ".log".
func (s *Server) scriptPath(runID string) string {
	return filepath.Join(s.scriptsDir, "smelt-"+runID+".sh")
}

func (s *Server) render(p workflow.Program) string {
	bin, _ := os.Executable()
	if s.binary != "" {
		bin = s.binary
	}
	return workflow.Render(p, workflow.Options{
		Binary:   bin,
		Now:      time.Now(),
		DBSet:    true,
		DBPath:   s.dbPath,
		Queue:    true,
		MaxFiles: s.MaxFiles,
	})
}

// invalidProgramError marks a stored program that must not be run.
type invalidProgramError struct{ err error }

func (e *invalidProgramError) Error() string { return e.err.Error() }
func (e *invalidProgramError) Unwrap() error { return e.err }

// startStored validates a stored program and starts it.
func (s *Server) startStored(rec db.ProgramRecord) (string, error) {
	rules, err := unmarshalRules(rec.RulesJSON)
	if err != nil {
		return "", fmt.Errorf("corrupt rules: %w", err)
	}
	p := workflow.Program{
		Name:     rec.Name,
		Schedule: rec.Schedule,
		Src:      rec.Src,
		Ext:      strings.Split(rec.Ext, ","),
		Rules:    rules,
		Workers:  rec.Workers,
	}
	// Validate again at run time: rows written before input validation existed
	// (or straight into the database) must not be rendered into a script.
	if err := workflow.ValidateProgramInput(p.Name, p.Schedule, p.Src, p.Ext, p.Rules); err != nil {
		return "", &invalidProgramError{err}
	}
	return s.startProgram(rec.ID, p)
}

// startProgram registers a run for a stored program and launches it. It returns
// errAlreadyRunning (with the active run's ID) if one is still in progress.
func (s *Server) startProgram(programID string, p workflow.Program) (string, error) {
	s.startMu.Lock()
	defer s.startMu.Unlock()

	active, err := s.db.ActiveRunForProgram(programID)
	if err != nil {
		return "", fmt.Errorf("look up active run: %w", err)
	}
	if active != "" {
		return active, errAlreadyRunning
	}

	runID := uuid.New().String()
	if err := s.db.CreateRun(runID, programID, p.Name); err != nil {
		return "", fmt.Errorf("register run: %w", err)
	}
	if err := s.triggerRun(runID, p); err != nil {
		if ferr := s.db.FailRun(runID, err.Error()); ferr != nil {
			log.Error().Err(ferr).Str("run_id", runID).Msg("could not close run")
		}
		s.notifyRun(runID)
		return "", err
	}
	return runID, nil
}

// triggerRun renders p to a script, writes it to scriptsDir, and starts it as
// a subprocess with SMELT_RUN_ID=runID. The process is tracked in s.procs so
// it can be cancelled via cancelRun. Returns immediately after the process
// starts; the script runs to completion in the background.
func (s *Server) triggerRun(runID string, p workflow.Program) error {
	script := s.render(p)

	scriptPath := s.scriptPath(runID)
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		return fmt.Errorf("write script: %w", err)
	}

	lf, err := os.OpenFile(scriptPath+".log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}

	cmd := exec.Command("sh", scriptPath)
	cmd.Env = append(withoutToken(os.Environ()), "SMELT_RUN_ID="+runID)
	cmd.Stdout = lf
	cmd.Stderr = lf
	setSysProcAttr(cmd)

	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		return fmt.Errorf("start script: %w", err)
	}

	if err := s.db.SetRunPID(runID, cmd.Process.Pid); err != nil {
		log.Warn().Err(err).Str("run_id", runID).Msg("could not record run process")
	}
	log.Info().Str("run_id", runID).Str("script", scriptPath).Msg("program run started")

	s.supervise(runID, cmd.Process.Pid, func() {
		_ = cmd.Wait()
		_ = lf.Close()
	})
	return nil
}

// supervise tracks a script process and settles its run once wait returns.
func (s *Server) supervise(runID string, pid int, wait func()) {
	rp := &runProc{pid: pid, done: make(chan struct{})}
	s.procs.Store(runID, rp)
	go func() {
		defer close(rp.done)
		wait()
		waitGroupExit(pid, groupExitTimeout)
		s.settleRun(runID)
		s.notifyRun(runID)
		s.procs.Delete(runID)
		log.Info().Str("run_id", runID).Msg("program run finished")
	}()
}

// settleRun closes a run whose script is gone. The script's own finish-run
// normally did that already; otherwise the script died early or was cancelled.
func (s *Server) settleRun(runID string) {
	rec, err := s.db.GetRun(runID)
	if err == nil && rec != nil {
		switch rec.Status {
		case "running":
			err = s.db.FailRun(runID, "the script exited before finishing the run; see the run log")
		case "cancelled":
			err = s.db.ReconcileAndFinishRun(runID)
		}
	}
	if err != nil {
		log.Warn().Err(err).Str("run_id", runID).Msg("could not settle run")
	}
}

// recoverRuns settles runs a previous server process left open. Scripts outlive
// the server, so one that is still going is tracked again; the rest are failed.
// Runs started outside the server (cron, the CLI) are not ours to judge.
func (s *Server) recoverRuns() error {
	runs, err := s.db.ActiveRuns()
	if err != nil {
		return err
	}
	for _, r := range runs {
		if r.ProgramID == "" {
			continue
		}
		if r.PID > 0 && scriptAlive(r.PID, r.RunID) {
			pid, runID := r.PID, r.RunID
			log.Info().Str("run_id", runID).Int("pid", pid).Msg("resuming tracking of a run from a previous server")
			s.supervise(runID, pid, func() {
				for scriptAlive(pid, runID) {
					time.Sleep(time.Second)
				}
			})
			continue
		}
		log.Warn().Str("run_id", r.RunID).Msg("closing a run interrupted by a server stop")
		if err := s.db.FailRun(r.RunID, "interrupted: the server stopped before the run finished"); err != nil {
			return err
		}
		s.notifyRun(r.RunID)
	}
	return nil
}

// cancelRun stops the script for runID and everything it started. Returns nil
// if no live process was found; otherwise the returned channel closes once the
// run's final state is recorded.
func (s *Server) cancelRun(runID string) <-chan struct{} {
	v, ok := s.procs.Load(runID)
	if !ok {
		return nil
	}
	rp := v.(*runProc)
	terminate(rp.pid)
	return rp.done
}
