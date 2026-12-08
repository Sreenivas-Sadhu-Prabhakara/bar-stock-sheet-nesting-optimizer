package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/bar-stock-sheet-nesting-optimizer/internal/nest"
)

// maxBodyBytes caps every request body. A job of a few hundred rows is a few
// tens of kilobytes.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same loopback
// address; nothing else is contacted.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("PUT /api/job", s.handlePutJob)
	s.mux.HandleFunc("POST /api/example", s.handleExample)
	s.mux.HandleFunc("GET /api/bars/plan", s.handleBarPlan)
	s.mux.HandleFunc("GET /api/sheets/plan", s.handleSheetPlan)
	s.mux.HandleFunc("GET /api/bars/cutlist.csv", s.handleBarCutList)
	s.mux.HandleFunc("GET /api/sheets/cutlist.csv", s.handleSheetCutList)
	s.mux.HandleFunc("POST /api/bars/parts.csv", s.handleImportBarParts)
	s.mux.HandleFunc("POST /api/sheets/parts.csv", s.handleImportSheetParts)
}

type stateResponse struct {
	DataFile string   `json:"dataFile"`
	Job      nest.Job `json:"job"`
	Limits   limits   `json:"limits"`
}

type limits struct {
	MaxLength      int `json:"maxLength"`
	MaxKerf        int `json:"maxKerf"`
	MaxQty         int `json:"maxQty"`
	MaxBarPieces   int `json:"maxBarPieces"`
	MaxSheetPieces int `json:"maxSheetPieces"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, stateResponse{
		DataFile: s.store.Path(),
		Job:      s.store.Job(),
		Limits: limits{MaxLength: nest.MaxLength, MaxKerf: nest.MaxKerf, MaxQty: nest.MaxQty,
			MaxBarPieces: nest.MaxBarPieces, MaxSheetPieces: nest.MaxSheetPieces},
	})
}

func (s *Server) handlePutJob(w http.ResponseWriter, r *http.Request) {
	var in nest.Job
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.store.Write(func(j *nest.Job) error { *j = in; return nil })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleExample(w http.ResponseWriter, r *http.Request) {
	saved, err := s.store.Write(func(j *nest.Job) error { *j = nest.ExampleJob(); return nil })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleBarPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := nest.SolveBars(s.store.Job().Bars)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleSheetPlan(w http.ResponseWriter, r *http.Request) {
	plan, err := nest.SolveSheets(s.store.Job().Sheets)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleBarCutList(w http.ResponseWriter, r *http.Request) {
	plan, err := nest.SolveBars(s.store.Job().Bars)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bar-cut-list.csv"`)
	// The header has gone out with the first byte; a failed write can only
	// stop, and the owner downloads it again.
	_ = nest.WriteBarCutList(w, plan)
}

func (s *Server) handleSheetCutList(w http.ResponseWriter, r *http.Request) {
	plan, err := nest.SolveSheets(s.store.Job().Sheets)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sheet-cut-list.csv"`)
	_ = nest.WriteSheetCutList(w, plan)
}

type importResponse struct {
	Job      nest.Job `json:"job"`
	Rows     int      `json:"rows"`
	Warnings []string `json:"warnings"`
}

// importMode reads ?mode=replace|append. Append adds to the parts already
// listed, summing the quantity of a part whose name and size match.
func importMode(r *http.Request) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
	switch mode {
	case "":
		return "replace", nil
	case "replace", "append":
		return mode, nil
	}
	return "", fmt.Errorf("mode %q is not \"replace\" or \"append\"", mode)
}

func readCSVBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return "", false
	}
	return string(body), true
}

func (s *Server) handleImportBarParts(w http.ResponseWriter, r *http.Request) {
	mode, err := importMode(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	body, ok := readCSVBody(w, r)
	if !ok {
		return
	}
	parts, warnings, err := nest.ReadBarPartsCSV(strings.NewReader(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.store.Write(func(j *nest.Job) error {
		if mode == "replace" {
			j.Bars.Parts = parts
			return nil
		}
		for _, p := range parts {
			merged := false
			for i := range j.Bars.Parts {
				if j.Bars.Parts[i].Name == p.Name {
					if j.Bars.Parts[i].Length != p.Length {
						return fmt.Errorf("%q is already listed at %d mm, not %d mm", p.Name, j.Bars.Parts[i].Length, p.Length)
					}
					j.Bars.Parts[i].Qty += p.Qty
					merged = true
				}
			}
			if !merged {
				j.Bars.Parts = append(j.Bars.Parts, p)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, importResponse{Job: saved, Rows: len(parts), Warnings: nonNil(warnings)})
}

func (s *Server) handleImportSheetParts(w http.ResponseWriter, r *http.Request) {
	mode, err := importMode(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	body, ok := readCSVBody(w, r)
	if !ok {
		return
	}
	parts, warnings, err := nest.ReadSheetPartsCSV(strings.NewReader(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.store.Write(func(j *nest.Job) error {
		if mode == "replace" {
			j.Sheets.Parts = parts
			return nil
		}
		for _, p := range parts {
			merged := false
			for i := range j.Sheets.Parts {
				q := &j.Sheets.Parts[i]
				if q.Name == p.Name {
					if q.Width != p.Width || q.Height != p.Height {
						return fmt.Errorf("%q is already listed at %dx%d mm, not %dx%d mm", p.Name, q.Width, q.Height, p.Width, p.Height)
					}
					q.Qty += p.Qty
					merged = true
				}
			}
			if !merged {
				j.Sheets.Parts = append(j.Sheets.Parts, p)
			}
		}
		return nil
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, importResponse{Job: saved, Rows: len(parts), Warnings: nonNil(warnings)})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
