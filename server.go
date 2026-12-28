package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/odometer-based-preventive-maintenance/internal/fleet"
)

// maxBodyBytes caps every request body; the interface never sends much.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin on the loopback address.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	today func() fleet.Date
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), today: fleet.Today}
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
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/fitness", s.handleFitness)
	s.mux.HandleFunc("GET /api/costs", s.handleCosts)
	s.mux.HandleFunc("GET /api/suggest-fitness", s.handleSuggestFitness)
	s.mux.HandleFunc("GET /api/history.csv", s.handleHistoryCSV)

	s.mux.HandleFunc("PUT /api/vehicle", s.handlePutVehicle)
	s.mux.HandleFunc("DELETE /api/vehicle", s.handleDelete(func(f *fleet.Fleet, id string) error { return f.DeleteVehicle(id) }))
	s.mux.HandleFunc("POST /api/reading", s.handleAddReading)
	s.mux.HandleFunc("DELETE /api/reading", s.handleDelete(func(f *fleet.Fleet, id string) error { return f.DeleteReading(id) }))
	s.mux.HandleFunc("PUT /api/schedule", s.handlePutSchedule)
	s.mux.HandleFunc("DELETE /api/schedule", s.handleDelete(func(f *fleet.Fleet, id string) error { return f.DeleteSchedule(id) }))
	s.mux.HandleFunc("POST /api/preset", s.handlePreset)
	s.mux.HandleFunc("POST /api/service", s.handleLogService)
	s.mux.HandleFunc("DELETE /api/service", s.handleDelete(func(f *fleet.Fleet, id string) error { return f.DeleteService(id) }))
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type vehicleView struct {
	fleet.Vehicle
	Currency     fleet.Currency `json:"currency"`
	OdometerKm   int64          `json:"odometerKm"`
	OdometerDate fleet.Date     `json:"odometerDate,omitempty"`
	KmPerDay10   int64          `json:"kmPerDayTenths"`
	Rate         fleet.Rate     `json:"rate"`
}

type stateResponse struct {
	Today     fleet.Date       `json:"today"`
	DataFile  string           `json:"dataFile"`
	Settings  fleet.Settings   `json:"settings"`
	Vehicles  []vehicleView    `json:"vehicles"`
	Readings  []fleet.Reading  `json:"readings"`
	Schedules []fleet.Schedule `json:"schedules"`
	History   []fleet.Service  `json:"history"`
	Presets   []fleet.Preset   `json:"presets"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	out := stateResponse{Today: today, DataFile: s.store.Path(), Presets: fleet.Presets(), Vehicles: []vehicleView{}}
	s.store.Read(func(f *fleet.Fleet) {
		out.Settings = f.Settings
		for _, v := range f.Vehicles {
			view := vehicleView{Vehicle: v, Currency: v.Market.Currency()}
			view.OdometerKm, view.OdometerDate, _ = f.Odometer(v.ID, today)
			view.Rate = f.RunningRate(v.ID, today, f.Settings.ForecastWindowDays)
			view.KmPerDay10 = view.Rate.PerDayTenths()
			out.Vehicles = append(out.Vehicles, view)
		}
		out.Readings = append([]fleet.Reading{}, f.Readings...)
		out.Schedules = append([]fleet.Schedule{}, f.Schedules...)
		out.History = f.History("")
	})
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	AsOf   fleet.Date     `json:"asOf"`
	Rows   []fleet.DueRow `json:"rows"`
	Counts fleet.Counts   `json:"counts"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.dateParam(r, "asOf", true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf}
	s.store.Read(func(f *fleet.Fleet) { out.Rows = f.Board(r.URL.Query().Get("vehicle"), asOf) })
	out.Counts = fleet.Summarise(out.Rows)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleFitness(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.dateParam(r, "asOf", true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var rows []fleet.FitnessRow
	s.store.Read(func(f *fleet.Fleet) { rows = f.Fitness(asOf) })
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "rows": rows})
}

func (s *Server) handleCosts(w http.ResponseWriter, r *http.Request) {
	from, err := s.dateParam(r, "from", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	to, err := s.dateParam(r, "to", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if !from.IsZero() && !to.IsZero() && to < from {
		writeError(w, http.StatusBadRequest, errors.New("the period ends before it starts"))
		return
	}
	var rows []fleet.CostRow
	var totals []fleet.CurrencyTotal
	s.store.Read(func(f *fleet.Fleet) { rows, totals = f.Costs(from, to) })
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "rows": rows, "totals": totals})
}

func (s *Server) handleSuggestFitness(w http.ResponseWriter, r *http.Request) {
	issued, err := s.dateParam(r, "issued", false)
	if err != nil || issued.IsZero() {
		writeError(w, http.StatusBadRequest, errors.New("give the date the certificate was issued or renewed"))
		return
	}
	registered, err := s.dateParam(r, "registered", false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	months, why, err := fleet.FitnessMonths(registered, issued, r.URL.Query().Get("transport") == "true", r.URL.Query().Get("eRickshaw") == "true")
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.store.Read(func(f *fleet.Fleet) {
		if fixed := f.Settings.FitnessValidityMonths; fixed > 0 && fixed != months {
			rule := "Rule 62 goes by the vehicle's age"
			if months > 0 {
				rule = "Rule 62 gives " + why
			}
			why = fmt.Sprintf("your own fixed setting of %d months. %s", fixed, rule)
			months = fixed
		}
	})
	var expiry fleet.Date
	if months > 0 {
		expiry = fleet.SuggestFitnessExpiry(issued, months)
	}
	writeJSON(w, http.StatusOK, map[string]any{"issued": issued, "months": months, "expiry": expiry, "why": why})
}

func (s *Server) handleHistoryCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="service-history.csv"`)
	var err error
	s.store.Read(func(f *fleet.Fleet) { err = f.WriteHistoryCSV(w) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
	}
}

// ---------- writes ----------

type vehicleBody struct {
	ID              string     `json:"id"`
	RegNo           string     `json:"regNo"`
	Label           string     `json:"label"`
	Kind            string     `json:"kind"`
	Market          string     `json:"market"`
	FitnessRequired bool       `json:"fitnessRequired"`
	FitnessExpiry   fleet.Date `json:"fitnessExpiry"`
	FirstRegistered fleet.Date `json:"firstRegistered"`
	ERickshaw       bool       `json:"eRickshaw"`
	Notes           string     `json:"notes"`
}

func (s *Server) handlePutVehicle(w http.ResponseWriter, r *http.Request) {
	var body vehicleBody
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	v := fleet.Vehicle{ID: body.ID, RegNo: body.RegNo, Label: strings.TrimSpace(body.Label), Kind: strings.TrimSpace(body.Kind),
		Market: fleet.Market(body.Market), FitnessRequired: body.FitnessRequired, FitnessExpiry: body.FitnessExpiry,
		FirstRegistered: body.FirstRegistered, ERickshaw: body.ERickshaw, Notes: strings.TrimSpace(body.Notes)}
	var saved fleet.Vehicle
	s.write(w, func(f *fleet.Fleet) (err error) { saved, err = f.PutVehicle(v); return }, func() any { return saved })
}

type readingBody struct {
	VehicleID string     `json:"vehicleId"`
	Date      fleet.Date `json:"date"`
	Km        int64      `json:"km"`
	Note      string     `json:"note"`
}

func (s *Server) handleAddReading(w http.ResponseWriter, r *http.Request) {
	var body readingBody
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := s.today()
	var saved fleet.Reading
	s.write(w, func(f *fleet.Fleet) (err error) {
		saved, err = f.AddReading(fleet.Reading{VehicleID: body.VehicleID, Date: body.Date, Km: body.Km, Note: strings.TrimSpace(body.Note)}, today)
		return
	}, func() any { return saved })
}

func (s *Server) handlePutSchedule(w http.ResponseWriter, r *http.Request) {
	var body fleet.Schedule
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fleet.Schedule
	s.write(w, func(f *fleet.Fleet) (err error) { saved, err = f.PutSchedule(body); return }, func() any { return saved })
}

func (s *Server) handlePreset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		VehicleID string `json:"vehicleId"`
		Preset    string `json:"preset"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var added int
	s.write(w, func(f *fleet.Fleet) (err error) { added, err = f.ApplyPreset(body.VehicleID, body.Preset); return },
		func() any { return map[string]int{"added": added} })
}

type serviceBody struct {
	VehicleID   string     `json:"vehicleId"`
	Date        fleet.Date `json:"date"`
	Km          int64      `json:"km"`
	ScheduleIDs []string   `json:"scheduleIds"`
	Work        string     `json:"work"`
	Workshop    string     `json:"workshop"`
	Parts       string     `json:"parts"`  // decimal text, e.g. "1250.50"
	Labour      string     `json:"labour"` // decimal text
	Breakdown   bool       `json:"breakdown"`
	Notes       string     `json:"notes"`
}

func (s *Server) handleLogService(w http.ResponseWriter, r *http.Request) {
	var body serviceBody
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	parts, err := fleet.ParseMoney(body.Parts)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("parts: %w", err))
		return
	}
	labour, err := fleet.ParseMoney(body.Labour)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("labour: %w", err))
		return
	}
	svc := fleet.Service{VehicleID: body.VehicleID, Date: body.Date, Km: body.Km, ScheduleIDs: body.ScheduleIDs, Work: body.Work,
		Workshop: strings.TrimSpace(body.Workshop), PartsMinor: parts, LabourMinor: labour, Breakdown: body.Breakdown, Notes: strings.TrimSpace(body.Notes)}
	today := s.today()
	var saved fleet.Service
	s.write(w, func(f *fleet.Fleet) (err error) { saved, err = f.LogService(svc, today); return }, func() any { return saved })
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var body fleet.Settings
	if err := decodeBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.write(w, func(f *fleet.Fleet) error { return f.PutSettings(body) }, func() any { return body })
}

func (s *Server) handleDelete(fn func(f *fleet.Fleet, id string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeError(w, http.StatusBadRequest, errors.New("which one? give ?id="))
			return
		}
		s.write(w, func(f *fleet.Fleet) error { return fn(f, id) }, func() any { return map[string]string{"deleted": id} })
	}
}

// write applies fn under the store lock and saves; a domain error is a 400 (or
// 404 for an unknown id) and nothing is saved.
func (s *Server) write(w http.ResponseWriter, fn func(f *fleet.Fleet) error, result func() any) {
	if err := s.store.Write(fn); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, fleet.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, result())
}

// ---------- helpers ----------

func (s *Server) dateParam(r *http.Request, name string, defaultToday bool) (fleet.Date, error) {
	d, err := fleet.ParseDate(r.URL.Query().Get(name))
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	if d.IsZero() && defaultToday {
		return s.today(), nil
	}
	return d, nil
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
