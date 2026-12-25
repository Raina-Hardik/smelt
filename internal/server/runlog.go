package server

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Raina-Hardik/smelt/api"
)

// maxLogChunk bounds one log response; clients follow next_offset for more.
const maxLogChunk = 256 << 10

func (s *Server) GetRunLog(w http.ResponseWriter, _ *http.Request, id string, params api.GetRunLogParams) {
	rec, err := s.db.GetRun(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec == nil {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	var offset int64
	if params.Offset != nil {
		offset = *params.Offset
	}
	if offset < 0 {
		writeError(w, http.StatusBadRequest, "offset must not be negative")
		return
	}
	// Run IDs can also come from the command line, so never let one name a path.
	if id != filepath.Base(id) || strings.ContainsAny(id, `/\`) {
		writeError(w, http.StatusNotFound, "no log for this run")
		return
	}

	out, err := readLogChunk(s.scriptPath(id)+".log", offset, rec.Status != "running")
	if errors.Is(err, fs.ErrNotExist) {
		writeError(w, http.StatusNotFound, "no log for this run")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read log: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// readLogChunk returns up to maxLogChunk bytes from offset, ending on a line
// boundary where possible so a line still being written is not split.
func readLogChunk(path string, offset int64, finished bool) (api.RunLog, error) {
	f, err := os.Open(path)
	if err != nil {
		return api.RunLog{}, err
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, maxLogChunk)
	n, err := f.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return api.RunLog{}, err
	}
	atEOF := errors.Is(err, io.EOF)
	buf = buf[:n]
	if !atEOF || !finished {
		if i := bytes.LastIndexByte(buf, '\n'); i >= 0 {
			buf = buf[:i+1]
		} else if atEOF {
			buf = nil
		}
	}
	return api.RunLog{
		Content:    strings.ToValidUTF8(string(buf), "\uFFFD"),
		NextOffset: offset + int64(len(buf)),
		Complete:   atEOF && finished,
	}, nil
}
