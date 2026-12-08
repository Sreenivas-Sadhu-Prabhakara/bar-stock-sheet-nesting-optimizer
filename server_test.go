package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/bar-stock-sheet-nesting-optimizer/internal/nest"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, ui), path
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad JSON %q: %v", rec.Body.String(), err)
	}
	return out
}

func TestServesTheInterface(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, "GET", "/", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>Bar-Stock &amp; Sheet Nesting Optimizer") {
		t.Fatalf("index: %d", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
	for _, asset := range []string{"/assets/app.js", "/assets/style.css", "/assets/ui.js"} {
		if rec := do(t, srv, "GET", asset, ""); rec.Code != 200 {
			t.Errorf("%s: %d", asset, rec.Code)
		}
	}
}

func TestEmptyStateThenExample(t *testing.T) {
	srv, path := newTestServer(t)
	state := decode[stateResponse](t, do(t, srv, "GET", "/api/state", ""))
	if state.Job.Currency != "INR" || state.Job.Bars.Parts == nil || state.DataFile != path {
		t.Fatalf("state %+v", state)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("looking at the tool should not create the data file")
	}

	if rec := do(t, srv, "POST", "/api/example", ""); rec.Code != 200 {
		t.Fatalf("example: %d %s", rec.Code, rec.Body)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}

	bars := decode[nest.BarPlan](t, do(t, srv, "GET", "/api/bars/plan", ""))
	if bars.Summary.Bars == 0 || len(bars.Unplaced) != 0 {
		t.Fatalf("bar plan %+v", bars.Summary)
	}
	sheets := decode[nest.SheetPlan](t, do(t, srv, "GET", "/api/sheets/plan", ""))
	if sheets.Summary.Sheets == 0 || len(sheets.Unplaced) != 0 {
		t.Fatalf("sheet plan %+v", sheets.Summary)
	}

	rec := do(t, srv, "GET", "/api/bars/cutlist.csv", "")
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") || !strings.Contains(rec.Body.String(), "Gate stile") {
		t.Fatalf("bar cut list %d %s", rec.Code, rec.Body)
	}
	rec = do(t, srv, "GET", "/api/sheets/cutlist.csv", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Side panel") {
		t.Fatalf("sheet cut list %d", rec.Code)
	}

	// A fresh store reads the same job back from disk.
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Job(); len(got.Bars.Parts) != 4 || got.Sheets.Settings.Gap != 3 {
		t.Fatalf("reloaded %+v", got)
	}
}

func TestPutJobValidates(t *testing.T) {
	srv, path := newTestServer(t)
	good := `{"currency":"PHP","bars":{"stock":[{"name":"Rod","length":3000,"qty":0,"cost":90000}],"parts":[{"name":"Pin","length":500,"qty":6}],"settings":{"kerf":2,"trim":0,"minRemnant":0}},"sheets":{"stock":[],"parts":[],"settings":{"gap":0,"margin":0,"minRemnant":0}}}`
	rec := do(t, srv, "PUT", "/api/job", good)
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	plan := decode[nest.BarPlan](t, do(t, srv, "GET", "/api/bars/plan", ""))
	if plan.Summary.Bars != 2 {
		t.Fatalf("bars %d", plan.Summary.Bars)
	}
	before, _ := os.ReadFile(path)

	for _, bad := range []string{
		`{"bars":{"parts":[{"name":"Pin","length":-1,"qty":1}]}}`,
		`{"bars":{"parts":[{"name":"Pin","length":10,"qty":1}]},"surprise":1}`,
		`not json`,
	} {
		if rec := do(t, srv, "PUT", "/api/job", bad); rec.Code != 400 || !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("a rejected edit changed the data file")
	}
	if got := decode[stateResponse](t, do(t, srv, "GET", "/api/state", "")); got.Job.Currency != "PHP" || got.Job.Bars.Parts[0].Length != 500 {
		t.Errorf("a rejected edit changed memory: %+v", got.Job.Bars)
	}
}

func TestImportParts(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, "POST", "/api/bars/parts.csv", "name,length,qty\nLeg,725,8\nBad,x,1\n")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	res := decode[importResponse](t, rec)
	if res.Rows != 1 || len(res.Warnings) != 1 || res.Job.Bars.Parts[0].Qty != 8 {
		t.Fatalf("%+v", res)
	}
	res = decode[importResponse](t, do(t, srv, "POST", "/api/bars/parts.csv?mode=append", "Leg,725,2\nRail,1100,1\n"))
	if len(res.Job.Bars.Parts) != 2 || res.Job.Bars.Parts[0].Qty != 10 {
		t.Fatalf("append %+v", res.Job.Bars.Parts)
	}
	if rec := do(t, srv, "POST", "/api/bars/parts.csv?mode=append", "Leg,800,1\n"); rec.Code != 400 {
		t.Errorf("a clashing length was appended: %d", rec.Code)
	}
	if rec := do(t, srv, "POST", "/api/bars/parts.csv?mode=sideways", "Leg,800,1\n"); rec.Code != 400 {
		t.Errorf("bad mode: %d", rec.Code)
	}

	res = decode[importResponse](t, do(t, srv, "POST", "/api/sheets/parts.csv", "Gusset,150,150,20,no\n"))
	if len(res.Job.Sheets.Parts) != 1 || res.Job.Sheets.Parts[0].Rotate {
		t.Fatalf("%+v", res.Job.Sheets.Parts)
	}
	res = decode[importResponse](t, do(t, srv, "POST", "/api/sheets/parts.csv?mode=append", "Gusset,150,150,4,no\n"))
	if res.Job.Sheets.Parts[0].Qty != 24 {
		t.Fatalf("%+v", res.Job.Sheets.Parts)
	}
	if rec := do(t, srv, "POST", "/api/sheets/parts.csv", "nothing useful"); rec.Code != 400 {
		t.Errorf("empty import: %d", rec.Code)
	}
}

func TestCorruptDataFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "job.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt file was opened")
	}
	if err := os.WriteFile(path, []byte(`{"bars":{"parts":[{"name":"A","length":0,"qty":1}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("an invalid job was opened")
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err != nil {
		t.Fatalf("an empty file should open as an empty job: %v", err)
	}
}
