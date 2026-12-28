package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sreenivas-sadhu-prabhakara/odometer-based-preventive-maintenance/internal/fleet"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fleet-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>ui</title>")}}
	s := NewServer(store, ui)
	s.today = func() fleet.Date { return "2026-03-02" }
	return s, path
}

func call(t *testing.T, s *Server, method, url, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v\n%s", method, url, err, rec.Body.String())
		}
	}
	return rec.Code
}

func TestEndToEnd(t *testing.T) {
	s, path := newTestServer(t)

	var v fleet.Vehicle
	if code := call(t, s, "PUT", "/api/vehicle", `{"regNo":"MH 12 AB 1000","market":"IN","kind":"truck","fitnessRequired":true,"fitnessExpiry":"2026-03-20"}`, &v); code != 200 {
		t.Fatalf("put vehicle %d", code)
	}
	for _, body := range []string{
		`{"vehicleId":"` + v.ID + `","date":"2026-01-01","km":50000}`,
		`{"vehicleId":"` + v.ID + `","date":"2026-03-02","km":62000}`,
	} {
		if code := call(t, s, "POST", "/api/reading", body, nil); code != 200 {
			t.Fatalf("reading %d", code)
		}
	}
	var bad map[string]string
	if code := call(t, s, "POST", "/api/reading", `{"vehicleId":"`+v.ID+`","date":"2026-03-01","km":70000}`, &bad); code != 400 || !strings.Contains(bad["error"], "higher") {
		t.Errorf("backwards odometer: %d %v", code, bad)
	}
	if code := call(t, s, "POST", "/api/reading", `{"vehicleId":"`+v.ID+`","date":"2026-03-03","km":63000}`, &bad); code != 400 || !strings.Contains(bad["error"], "future") {
		t.Errorf("future reading: %d %v", code, bad)
	}

	var added map[string]int
	if code := call(t, s, "POST", "/api/preset", `{"vehicleId":"`+v.ID+`","preset":"hcv"}`, &added); code != 200 || added["added"] != 9 {
		t.Fatalf("preset %d %v", code, added)
	}

	var board struct {
		Rows   []fleet.DueRow `json:"rows"`
		Counts fleet.Counts   `json:"counts"`
	}
	call(t, s, "GET", "/api/board?asOf=2026-03-02", "", &board)
	if len(board.Rows) != 9 || board.Rows[0].Status != fleet.Overdue {
		t.Fatalf("board %+v", board.Counts)
	}
	var greasing fleet.DueRow
	for _, r := range board.Rows {
		if r.Task == "Chassis greasing" {
			greasing = r
		}
	}
	if greasing.Status != fleet.Overdue {
		t.Errorf("greasing every 5000 km, 12000 km run: %+v", greasing)
	}

	var svc fleet.Service
	body := `{"vehicleId":"` + v.ID + `","date":"2026-03-02","km":62000,"scheduleIds":["` + greasing.ScheduleID + `"],"parts":"450","labour":"1,200.50","workshop":"Highway garage"}`
	if code := call(t, s, "POST", "/api/service", body, &svc); code != 200 || svc.Total() != 165050 {
		t.Fatalf("service %d %+v", code, svc)
	}
	if code := call(t, s, "POST", "/api/service", strings.Replace(body, `"450"`, `"4.505"`, 1), &bad); code != 400 {
		t.Errorf("three-decimal amount accepted: %d", code)
	}

	var fit struct {
		Rows []fleet.FitnessRow `json:"rows"`
	}
	call(t, s, "GET", "/api/fitness", "", &fit)
	if len(fit.Rows) != 1 || fit.Rows[0].Status != fleet.DueSoon || len(fit.Rows[0].Before) == 0 {
		t.Errorf("fitness %+v", fit.Rows)
	}

	var costs struct {
		Rows []fleet.CostRow `json:"rows"`
	}
	call(t, s, "GET", "/api/costs", "", &costs)
	if costs.Rows[0].TotalMinor != 165050 || costs.Rows[0].KmRun != 12000 || costs.Rows[0].PerKmMinor != 14 {
		t.Errorf("costs %+v", costs.Rows[0])
	}
	if code := call(t, s, "GET", "/api/costs?from=2026-03-01&to=2026-01-01", "", nil); code != 400 {
		t.Errorf("inverted period %d", code)
	}

	var sug map[string]any
	for query, want := range map[string]string{
		"issued=2026-03-18&transport=true":                        "", // age unknown
		"issued=2026-03-18&transport=true&registered=2020-01-15":  "2028-03-17",
		"issued=2026-03-18&transport=true&registered=2015-01-15":  "2027-03-17",
		"issued=2026-03-18&transport=true&eRickshaw=true":         "2029-03-17",
		"issued=2026-03-18&transport=false&registered=2015-01-15": "", // private or Philippine vehicle
	} {
		if call(t, s, "GET", "/api/suggest-fitness?"+query, "", &sug); sug["expiry"] != want || sug["why"] == "" {
			t.Errorf("suggest %s: %v", query, sug)
		}
	}
	if code := call(t, s, "GET", "/api/suggest-fitness?issued=2026-03-18&registered=2026-03-19", "", nil); code != 400 {
		t.Errorf("renewal before registration %d", code)
	}

	req := httptest.NewRequest("GET", "/api/history.csv", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "Highway garage") || !strings.Contains(rec.Header().Get("Content-Type"), "text/csv") {
		t.Errorf("csv %s", rec.Body.String())
	}

	// Persisted, owner-only, and reloads to the same state.
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("data file %v %v", info, err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopened.Read(func(f *fleet.Fleet) {
		if len(f.Vehicles) != 1 || len(f.Services) != 1 || len(f.Schedules) != 9 || len(f.Readings) != 2 {
			t.Errorf("reloaded %d %d %d %d", len(f.Vehicles), len(f.Services), len(f.Schedules), len(f.Readings))
		}
	})

	if code := call(t, s, "DELETE", "/api/vehicle?id=nope", "", nil); code != 404 {
		t.Errorf("unknown delete %d", code)
	}
	if code := call(t, s, "DELETE", "/api/vehicle?id="+v.ID, "", nil); code != 200 {
		t.Errorf("delete %d", code)
	}
}

func TestRejectsUnknownFieldsAndBadDates(t *testing.T) {
	s, _ := newTestServer(t)
	if code := call(t, s, "PUT", "/api/vehicle", `{"regNo":"X","market":"IN","colour":"red"}`, nil); code != 400 {
		t.Errorf("unknown field %d", code)
	}
	if code := call(t, s, "GET", "/api/board?asOf=31-12-2026", "", nil); code != 400 {
		t.Errorf("bad date %d", code)
	}
	if code := call(t, s, "PUT", "/api/settings", `{"fitnessLeadDays":0,"fitnessValidityMonths":12,"forecastWindowDays":90}`, nil); code != 400 {
		t.Errorf("bad settings %d", code)
	}
}

func TestStaticAndHeaders(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("index %d %v", rec.Code, rec.Header())
	}
}

// A file saved by the first version holds its 12-month default. It must open
// unchanged, keep suggesting 12 and say so, until the owner drops the figure.
func TestOldFileKeepsItsTwelveMonths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.json")
	old := `{"vehicles":[{"id":"v1","regNo":"MH12AB1000","label":"","kind":"truck","market":"IN","fitnessRequired":true,"fitnessExpiry":"2026-03-20"}],
"readings":[],"schedules":[],"services":[],"settings":{"fitnessLeadDays":30,"fitnessValidityMonths":12,"forecastWindowDays":90},"nextId":1}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, fstest.MapFS{})
	const url = "/api/suggest-fitness?issued=2026-03-18&registered=2020-01-15&transport=true"
	var sug map[string]any
	call(t, s, "GET", url, "", &sug)
	if sug["expiry"] != "2027-03-17" || !strings.Contains(sug["why"].(string), "Rule 62 gives 2 years") {
		t.Errorf("old setting: %v", sug)
	}
	if code := call(t, s, "PUT", "/api/settings", `{"fitnessLeadDays":30,"fitnessValidityMonths":0,"forecastWindowDays":90}`, nil); code != 200 {
		t.Fatalf("drop the old figure: %d", code)
	}
	if store, err = OpenStore(path); err != nil {
		t.Fatal(err)
	}
	s = NewServer(store, fstest.MapFS{})
	if call(t, s, "GET", url, "", &sug); sug["expiry"] != "2028-03-17" {
		t.Errorf("age rule after reopening: %v", sug)
	}
	store.Read(func(f *fleet.Fleet) {
		if f.Vehicles[0].FitnessExpiry != "2026-03-20" {
			t.Errorf("a recorded expiry changed: %s", f.Vehicles[0].FitnessExpiry)
		}
	})
}

func TestOpenStoreRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Error("corrupt data file opened")
	}
}
