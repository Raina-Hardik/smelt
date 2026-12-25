package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Raina-Hardik/smelt/api"
	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/google/uuid"
)

// --- JSON helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, api.Error{Error: msg})
}

// maxBodyBytes caps request bodies; program definitions are tiny.
const maxBodyBytes = 1 << 20

var errNotJSON = errors.New("Content-Type must be application/json")

// decodeJSON requires an explicit JSON content type — this rejects the
// text/plain bodies a cross-site form or fetch can send without a CORS
// preflight — and bounds the body size.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return errNotJSON
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(dst)
}

// Aliases to the generated wire types, named for what handlers_test.go
// already expects.
type (
	programResponse   = api.Program
	runResponse       = api.Run
	runDetailResponse = api.RunDetail
)

// --- Conversion helpers ---

func marshalRules(rules []workflow.Rule) (string, error) {
	b, err := json.Marshal(rules)
	return string(b), err
}

func unmarshalRules(s string) ([]workflow.Rule, error) {
	var rules []workflow.Rule
	if s == "" || s == "[]" {
		return rules, nil
	}
	err := json.Unmarshal([]byte(s), &rules)
	return rules, err
}

// normalizedInput is the decoded ProgramInput with its optional fields
// resolved to the same defaults the handlers have always applied.
type normalizedInput struct {
	name     string
	schedule string
	src      string
	ext      []string
	rules    []workflow.Rule
	workers  int
}

// maxProgramWorkers bounds the worker processes one program may ask for.
const maxProgramWorkers = 64

func (n normalizedInput) validate() error {
	if n.src == "" {
		return errors.New("src is required")
	}
	if n.workers < 1 || n.workers > maxProgramWorkers {
		return fmt.Errorf("workers must be between 1 and %d", maxProgramWorkers)
	}
	if n.schedule != "" {
		if _, err := workflow.ParseSchedule(n.schedule); err != nil {
			return fmt.Errorf("invalid schedule: %w", err)
		}
	}
	if err := workflow.ValidateProgramInput(n.name, n.schedule, n.src, n.ext, n.rules); err != nil {
		return fmt.Errorf("invalid program: %w", err)
	}
	return nil
}

// readProgramInput decodes and validates a program body, answering the request
// itself when it is unusable.
func readProgramInput(w http.ResponseWriter, r *http.Request) (normalizedInput, bool) {
	var body api.ProgramInput
	if err := decodeJSON(w, r, &body); err != nil {
		if errors.Is(err, errNotJSON) {
			writeError(w, http.StatusUnsupportedMediaType, err.Error())
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		}
		return normalizedInput{}, false
	}
	inp := normalizeInput(body)
	if err := inp.validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return normalizedInput{}, false
	}
	return inp, true
}

// programOut converts a stored program to its wire form.
func programOut(rec *db.ProgramRecord) api.Program {
	rules, _ := unmarshalRules(rec.RulesJSON)
	if rules == nil {
		rules = []workflow.Rule{}
	}
	p := api.Program{
		ID:        rec.ID,
		Name:      rec.Name,
		Schedule:  rec.Schedule,
		Src:       rec.Src,
		Ext:       strings.Split(rec.Ext, ","),
		Rules:     rules,
		Workers:   rec.Workers,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
	}
	if rec.Schedule != "" {
		if sched, err := workflow.ParseSchedule(rec.Schedule); err == nil {
			if next := sched.Next(time.Now()); !next.IsZero() {
				p.NextRun = &next
			}
		}
	}
	return p
}

func normalizeInput(inp api.ProgramInput) normalizedInput {
	n := normalizedInput{src: inp.Src, workers: 1}
	if inp.Name != nil {
		n.name = *inp.Name
	}
	if inp.Schedule != nil {
		n.schedule = *inp.Schedule
	}
	if inp.Ext != nil {
		n.ext = *inp.Ext
	}
	if len(n.ext) == 0 {
		n.ext = []string{"mkv", "mp4", "avi"}
	}
	if inp.Rules != nil {
		n.rules = *inp.Rules
	}
	if inp.Workers != nil {
		n.workers = *inp.Workers
	}
	return n
}

// --- Handlers (api.ServerInterface) ---

func (s *Server) GetHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, api.Health{Status: "ok"})
}

func (s *Server) ListPrograms(w http.ResponseWriter, _ *http.Request) {
	recs, err := s.db.ListPrograms()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]api.Program, 0, len(recs))
	for _, rec := range recs {
		out = append(out, programOut(&rec))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateProgram(w http.ResponseWriter, r *http.Request) {
	inp, ok := readProgramInput(w, r)
	if !ok {
		return
	}

	rulesJSON, err := marshalRules(inp.rules)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rules: "+err.Error())
		return
	}

	id := uuid.New().String()
	ext := strings.Join(inp.ext, ",")
	if err := s.db.CreateProgram(id, inp.name, inp.schedule, inp.src, ext, rulesJSON, inp.workers); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rec, err := s.db.GetProgram(id)
	if err != nil || rec == nil {
		writeError(w, http.StatusInternalServerError, "program could not be read back")
		return
	}
	writeJSON(w, http.StatusCreated, programOut(rec))
}

func (s *Server) GetProgram(w http.ResponseWriter, r *http.Request, id api.ProgramID) {
	rec, err := s.db.GetProgram(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "program not found")
		return
	}
	writeJSON(w, http.StatusOK, programOut(rec))
}

func (s *Server) UpdateProgram(w http.ResponseWriter, r *http.Request, id api.ProgramID) {
	rec, err := s.db.GetProgram(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "program not found")
		return
	}

	inp, ok := readProgramInput(w, r)
	if !ok {
		return
	}

	rulesJSON, err := marshalRules(inp.rules)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rules: "+err.Error())
		return
	}

	if err := s.db.UpdateProgram(id, inp.name, inp.schedule, inp.src, strings.Join(inp.ext, ","), rulesJSON, inp.workers); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	rec, err = s.db.GetProgram(id)
	if err != nil || rec == nil {
		writeError(w, http.StatusInternalServerError, "program could not be read back")
		return
	}
	writeJSON(w, http.StatusOK, programOut(rec))
}

func (s *Server) DeleteProgram(w http.ResponseWriter, r *http.Request, id api.ProgramID) {
	rec, err := s.db.GetProgram(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "program not found")
		return
	}
	if err := s.db.DeleteProgram(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) RunProgram(w http.ResponseWriter, r *http.Request, id api.ProgramID) {
	rec, err := s.db.GetProgram(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "program not found")
		return
	}

	runID, err := s.startStored(*rec)
	var invalid *invalidProgramError
	if errors.As(err, &invalid) {
		writeError(w, http.StatusUnprocessableEntity, "stored program failed validation and was not run (recreate it): "+err.Error())
		return
	}
	if errors.Is(err, errAlreadyRunning) {
		writeError(w, http.StatusConflict, "program is already running (run "+runID+")")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "start run: "+err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, api.RunAccepted{RunID: runID})
}

// PreviewProgram renders the script a program would run, without storing it.
func (s *Server) PreviewProgram(w http.ResponseWriter, r *http.Request) {
	inp, ok := readProgramInput(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, api.ProgramPreview{Script: s.render(workflow.Program{
		Name:     inp.name,
		Schedule: inp.schedule,
		Src:      inp.src,
		Ext:      inp.ext,
		Rules:    inp.rules,
		Workers:  inp.workers,
	})})
}

func (s *Server) GetStats(w http.ResponseWriter, _ *http.Request) {
	saved, err := s.db.SpaceSaved()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	done, failed, err := s.db.TranscodeCounts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, api.Stats{SpaceSavedBytes: saved, Transcoded: done, Failed: failed})
}

func (s *Server) ListRuns(w http.ResponseWriter, r *http.Request, params api.ListRunsParams) {
	limit := 50
	if params.Limit != nil {
		limit = *params.Limit
	}
	status := ""
	if params.Status != nil {
		if !params.Status.Valid() {
			writeError(w, http.StatusBadRequest, "invalid status "+strconv.Quote(string(*params.Status)))
			return
		}
		status = string(*params.Status)
	}

	recs, err := s.db.RecentRuns(limit, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]api.Run, 0, len(recs))
	for _, rec := range recs {
		out = append(out, api.Run{
			RunID:      rec.RunID,
			Name:       rec.Name,
			Status:     api.RunStatus(rec.Status),
			Total:      rec.Total,
			OK:         rec.OK,
			Failed:     rec.Failed,
			Skipped:    rec.Skipped,
			StartedAt:  rec.StartedAt,
			FinishedAt: rec.FinishedAt,
			ProgramID:  rec.ProgramID,
			Message:    rec.Message,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) GetRun(w http.ResponseWriter, r *http.Request, id string) {
	rec, err := s.db.GetRun(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}

	jobs, err := s.db.LiveJobs(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobsOut := make([]api.Job, 0, len(jobs))
	for _, j := range jobs {
		jobsOut = append(jobsOut, api.Job{
			ID:         j.ID,
			SourcePath: j.SourcePath,
			Status:     j.Status,
			Pct:        j.Pct,
			Speed:      j.Speed,
			Message:    j.Message,
			UpdatedAt:  j.UpdatedAt,
		})
	}

	writeJSON(w, http.StatusOK, api.RunDetail{
		RunID:      rec.RunID,
		Name:       rec.Name,
		Status:     api.RunDetailStatus(rec.Status),
		Total:      rec.Total,
		OK:         rec.OK,
		Failed:     rec.Failed,
		Skipped:    rec.Skipped,
		StartedAt:  rec.StartedAt,
		FinishedAt: rec.FinishedAt,
		ProgramID:  rec.ProgramID,
		Message:    rec.Message,
		Jobs:       jobsOut,
	})
}

func (s *Server) CancelRun(w http.ResponseWriter, r *http.Request, id string) {
	rec, err := s.db.GetRun(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}

	if _, live := s.procs.Load(id); !live {
		// Run exists in DB but no live process — already finished or not started by this server.
		writeError(w, http.StatusConflict, "no live process found for run; it may have already finished")
		return
	}

	// Mark the run first: once the process dies, the supervisor would otherwise
	// record it as failed.
	if err := s.db.CancelRun(id); err != nil {
		writeError(w, http.StatusInternalServerError, "cancel DB record: "+err.Error())
		return
	}
	if done := s.cancelRun(id); done != nil {
		// Wait for the final counts, so the next GET is accurate.
		select {
		case <-done:
		case <-r.Context().Done():
		case <-time.After(groupExitTimeout + time.Second):
		}
	}

	w.WriteHeader(http.StatusNoContent)
}
