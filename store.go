package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/sreenivas-sadhu-prabhakara/bar-stock-sheet-nesting-optimizer/internal/nest"
)

// Store keeps the job — the stock in the rack, the day's parts and the shop's
// settings — in memory and on disk in one plain JSON file.
//
// There is no database and no server. The file sits wherever -data points, so
// it can live in a folder that is already backed up. Writes go to a temporary
// file in the same directory and are then renamed over the old one, so a
// crash, a full disk or a closed laptop leaves the previous good file intact.
type Store struct {
	mu   sync.RWMutex
	path string
	job  nest.Job
}

// OpenStore loads the data file, or starts an empty job if there is not one
// yet. It does not create the file until something is saved.
func OpenStore(path string) (*Store, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("data file %s: %w", path, err)
	}
	s := &Store{path: absolute}
	s.job.Normalise()

	raw, err := os.ReadFile(absolute)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(raw) == 0) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("could not read the data file %s: %w", absolute, err)
	}
	var loaded nest.Job
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("the data file %s is not valid JSON: %w", absolute, err)
	}
	loaded.Normalise()
	if err := loaded.Validate(); err != nil {
		return nil, fmt.Errorf("the data file %s holds a job this tool will not solve: %w", absolute, err)
	}
	s.job = loaded
	return s, nil
}

// Path is where the data file lives, printed at startup and shown in the
// interface.
func (s *Store) Path() string { return s.path }

// Job returns a copy of the current job.
func (s *Store) Job() nest.Job {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.job)
}

// Write runs fn on a copy of the job, validates the result, and only then
// keeps it and saves the file. A failed edit changes nothing, in memory or on
// disk.
func (s *Store) Write(fn func(j *nest.Job) error) (nest.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := clone(s.job)
	if err := fn(&next); err != nil {
		return nest.Job{}, err
	}
	next.Normalise()
	if err := next.Validate(); err != nil {
		return nest.Job{}, err
	}
	if err := s.save(next); err != nil {
		return nest.Job{}, err
	}
	s.job = next
	return clone(next), nil
}

func clone(j nest.Job) nest.Job {
	out := j
	out.Bars.Stock = append([]nest.Bar{}, j.Bars.Stock...)
	out.Bars.Parts = append([]nest.Piece{}, j.Bars.Parts...)
	out.Sheets.Stock = append([]nest.Sheet{}, j.Sheets.Stock...)
	out.Sheets.Parts = append([]nest.Rect{}, j.Sheets.Parts...)
	return out
}

// save writes the data file atomically: a temporary file in the same
// directory, flushed to disk, then renamed over the target.
func (s *Store) save(job nest.Job) error {
	raw, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return fmt.Errorf("could not encode the job: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(s.path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("could not write beside %s: %w", s.path, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // harmless once the rename has happened

	// Prices and customers' part lists are the shop's business; the file is
	// readable by its owner only.
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("could not set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return fmt.Errorf("could not write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("could not flush %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("could not close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("could not replace %s: %w", s.path, err)
	}
	return nil
}
