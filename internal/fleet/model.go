// Package fleet is the pure logic of the preventive maintenance planner: the
// fleet register, odometer readings, service schedules by kilometres and by
// time, the due board, the fitness-certificate tie-in and the cost roll-up.
// It does no I/O; the caller loads and saves the Fleet as JSON.
package fleet

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Market decides the currency and which compliance note applies.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// Currency is the currency the vehicle's costs are recorded in.
func (m Market) Currency() Currency {
	if m == Philippines {
		return PHP
	}
	return INR
}

// Vehicle is one vehicle in the fleet.
type Vehicle struct {
	ID     string `json:"id"`
	RegNo  string `json:"regNo"`
	Label  string `json:"label"` // make and model, or the fleet's own nickname
	Kind   string `json:"kind"`  // truck, bus, LCV, jeepney, tricycle...
	Market Market `json:"market"`
	// FitnessRequired marks an Indian transport vehicle that must carry a
	// certificate of fitness (Motor Vehicles Act 1988, s. 56).
	FitnessRequired bool   `json:"fitnessRequired"`
	FitnessExpiry   Date   `json:"fitnessExpiry,omitempty"`
	FirstRegistered Date   `json:"firstRegistered,omitempty"` // the age decides how long a renewal lasts
	ERickshaw       bool   `json:"eRickshaw,omitempty"`       // e-rickshaw or e-cart: its own period
	Notes           string `json:"notes,omitempty"`
}

// Reading is one odometer reading on one day.
type Reading struct {
	ID        string `json:"id"`
	VehicleID string `json:"vehicleId"`
	Date      Date   `json:"date"`
	Km        int64  `json:"km"`
	Note      string `json:"note,omitempty"`
}

// Schedule is a recurring service task on one vehicle, due every EveryKm
// kilometres or every EveryMonths months, whichever comes first. Either may be
// zero, not both.
type Schedule struct {
	ID          string `json:"id"`
	VehicleID   string `json:"vehicleId"`
	Task        string `json:"task"`
	Category    string `json:"category,omitempty"`
	EveryKm     int64  `json:"everyKm"`
	EveryMonths int    `json:"everyMonths"`
	LeadKm      int64  `json:"leadKm"`   // warn this many km before
	LeadDays    int    `json:"leadDays"` // warn this many days before
	// BaseDate/BaseKm say when the task was last done before this tool knew
	// about the vehicle. Unset means "count from the first odometer reading".
	BaseDate Date   `json:"baseDate,omitempty"`
	BaseKm   int64  `json:"baseKm,omitempty"`
	Notes    string `json:"notes,omitempty"`
}

// Service is one visit to the workshop: what was done, at what reading, and
// what it cost. Tasks keeps the task names as they were on the day, so the
// history still reads correctly after a schedule is renamed or deleted.
type Service struct {
	ID          string   `json:"id"`
	VehicleID   string   `json:"vehicleId"`
	Date        Date     `json:"date"`
	Km          int64    `json:"km"`
	ScheduleIDs []string `json:"scheduleIds"`
	Tasks       []string `json:"tasks"`
	Work        string   `json:"work,omitempty"` // free text: parts replaced, faults found
	Workshop    string   `json:"workshop,omitempty"`
	PartsMinor  int64    `json:"partsMinor"`
	LabourMinor int64    `json:"labourMinor"`
	// Breakdown marks an unplanned repair, so the cost roll-up can show how
	// much of the spend is still reactive.
	Breakdown bool   `json:"breakdown"`
	Notes     string `json:"notes,omitempty"`
}

// Total is parts plus labour in minor units.
func (s Service) Total() int64 { return s.PartsMinor + s.LabourMinor }

// Settings are the owner's own parameters.
type Settings struct {
	FitnessLeadDays int `json:"fitnessLeadDays"`
	// FitnessValidityMonths is one fixed period for every vehicle. Zero works it
	// out from each vehicle's age (FitnessMonths). Files saved before the
	// December 2026 law update hold 12, the old default; it is kept until the
	// owner drops it.
	FitnessValidityMonths int `json:"fitnessValidityMonths"`
	ForecastWindowDays    int `json:"forecastWindowDays"`
}

// DefaultSettings are starting points, all editable.
func DefaultSettings() Settings {
	return Settings{FitnessLeadDays: 30, ForecastWindowDays: 90}
}

// Fleet is everything the tool stores.
type Fleet struct {
	Vehicles  []Vehicle  `json:"vehicles"`
	Readings  []Reading  `json:"readings"`
	Schedules []Schedule `json:"schedules"`
	Services  []Service  `json:"services"`
	Settings  Settings   `json:"settings"`
	NextID    int        `json:"nextId"`
}

// New is an empty fleet with default settings.
func New() *Fleet {
	return &Fleet{Vehicles: []Vehicle{}, Readings: []Reading{}, Schedules: []Schedule{}, Services: []Service{}, Settings: DefaultSettings()}
}

// Normalise fills anything a hand-edited or older file left out.
func (f *Fleet) Normalise() {
	if f.Vehicles == nil {
		f.Vehicles = []Vehicle{}
	}
	if f.Readings == nil {
		f.Readings = []Reading{}
	}
	if f.Schedules == nil {
		f.Schedules = []Schedule{}
	}
	if f.Services == nil {
		f.Services = []Service{}
	}
	d := DefaultSettings()
	if f.Settings.FitnessLeadDays <= 0 {
		f.Settings.FitnessLeadDays = d.FitnessLeadDays
	}
	if f.Settings.ForecastWindowDays <= 0 {
		f.Settings.ForecastWindowDays = d.ForecastWindowDays
	}
}

func (f *Fleet) newID(prefix string) string {
	f.NextID++
	return prefix + strconv.Itoa(f.NextID)
}

// ErrNotFound is returned for an unknown id.
var ErrNotFound = errors.New("not found")

// Vehicle looks a vehicle up by id.
func (f *Fleet) Vehicle(id string) (Vehicle, bool) {
	i := slices.IndexFunc(f.Vehicles, func(v Vehicle) bool { return v.ID == id })
	if i < 0 {
		return Vehicle{}, false
	}
	return f.Vehicles[i], true
}

func normReg(s string) string {
	return strings.ToUpper(strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '-' }), ""))
}

// PutVehicle adds a vehicle (empty ID) or replaces one. It returns the stored copy.
func (f *Fleet) PutVehicle(v Vehicle) (Vehicle, error) {
	v.RegNo = strings.TrimSpace(v.RegNo)
	v.Label = strings.TrimSpace(v.Label)
	if v.RegNo == "" {
		return v, errors.New("a vehicle needs its registration number")
	}
	if v.Market != India && v.Market != Philippines {
		return v, errors.New("market must be IN or PH")
	}
	if v.FitnessRequired && v.Market != India {
		return v, errors.New("the fitness-certificate tie-in is for Indian transport vehicles")
	}
	if _, err := ParseDate(string(v.FitnessExpiry)); err != nil {
		return v, err
	}
	if _, err := ParseDate(string(v.FirstRegistered)); err != nil {
		return v, err
	}
	for _, other := range f.Vehicles {
		if other.ID != v.ID && normReg(other.RegNo) == normReg(v.RegNo) {
			return v, fmt.Errorf("%s is already in the fleet", other.RegNo)
		}
	}
	if v.ID == "" {
		v.ID = f.newID("v")
		f.Vehicles = append(f.Vehicles, v)
		return v, nil
	}
	i := slices.IndexFunc(f.Vehicles, func(x Vehicle) bool { return x.ID == v.ID })
	if i < 0 {
		return v, fmt.Errorf("vehicle %s: %w", v.ID, ErrNotFound)
	}
	f.Vehicles[i] = v
	return v, nil
}

// DeleteVehicle removes a vehicle together with its readings, schedules and history.
func (f *Fleet) DeleteVehicle(id string) error {
	if _, ok := f.Vehicle(id); !ok {
		return fmt.Errorf("vehicle %s: %w", id, ErrNotFound)
	}
	f.Vehicles = slices.DeleteFunc(f.Vehicles, func(v Vehicle) bool { return v.ID == id })
	f.Readings = slices.DeleteFunc(f.Readings, func(r Reading) bool { return r.VehicleID == id })
	f.Schedules = slices.DeleteFunc(f.Schedules, func(s Schedule) bool { return s.VehicleID == id })
	f.Services = slices.DeleteFunc(f.Services, func(s Service) bool { return s.VehicleID == id })
	return nil
}

// point is one known odometer value on one day, from a reading or a service.
type point struct {
	Date Date
	Km   int64
}

// points are every odometer value known for a vehicle on or before asOf
// (asOf zero = all), oldest first, skipping the record with id skip.
func (f *Fleet) points(vehicleID string, asOf Date, skip string) []point {
	var out []point
	for _, r := range f.Readings {
		if r.VehicleID == vehicleID && r.ID != skip && (asOf.IsZero() || r.Date <= asOf) {
			out = append(out, point{r.Date, r.Km})
		}
	}
	for _, s := range f.Services {
		if s.VehicleID == vehicleID && s.ID != skip && (asOf.IsZero() || s.Date <= asOf) {
			out = append(out, point{s.Date, s.Km})
		}
	}
	slices.SortStableFunc(out, func(a, b point) int {
		if c := strings.Compare(string(a.Date), string(b.Date)); c != 0 {
			return c
		}
		return int(a.Km - b.Km)
	})
	return out
}

// checkOdometer refuses a reading that would make the odometer run backwards:
// nothing earlier may be higher, nothing later may be lower.
func (f *Fleet) checkOdometer(vehicleID, skip string, p point) error {
	for _, q := range f.points(vehicleID, "", skip) {
		if q.Date < p.Date && q.Km > p.Km {
			return fmt.Errorf("odometer %d km on %s is lower than %d km already recorded on %s", p.Km, p.Date, q.Km, q.Date)
		}
		if q.Date > p.Date && q.Km < p.Km {
			return fmt.Errorf("odometer %d km on %s is higher than %d km already recorded later, on %s", p.Km, p.Date, q.Km, q.Date)
		}
	}
	return nil
}

func validDay(d Date, today Date, what string) (Date, error) {
	parsed, err := ParseDate(string(d))
	if err != nil {
		return "", err
	}
	if parsed.IsZero() {
		return "", fmt.Errorf("%s needs a date", what)
	}
	if parsed > today {
		return "", fmt.Errorf("%s is dated %s, which is in the future", what, parsed)
	}
	return parsed, nil
}

// AddReading records an odometer reading. today bounds the date.
func (f *Fleet) AddReading(r Reading, today Date) (Reading, error) {
	if _, ok := f.Vehicle(r.VehicleID); !ok {
		return r, fmt.Errorf("vehicle %s: %w", r.VehicleID, ErrNotFound)
	}
	d, err := validDay(r.Date, today, "an odometer reading")
	if err != nil {
		return r, err
	}
	r.Date = d
	if r.Km < 0 {
		return r, errors.New("an odometer reading cannot be negative")
	}
	if err := f.checkOdometer(r.VehicleID, "", point{r.Date, r.Km}); err != nil {
		return r, err
	}
	r.ID = f.newID("r")
	f.Readings = append(f.Readings, r)
	return r, nil
}

// DeleteReading removes one odometer reading.
func (f *Fleet) DeleteReading(id string) error {
	n := len(f.Readings)
	f.Readings = slices.DeleteFunc(f.Readings, func(r Reading) bool { return r.ID == id })
	if len(f.Readings) == n {
		return fmt.Errorf("reading %s: %w", id, ErrNotFound)
	}
	return nil
}

// Schedule looks a schedule up by id.
func (f *Fleet) Schedule(id string) (Schedule, bool) {
	i := slices.IndexFunc(f.Schedules, func(s Schedule) bool { return s.ID == id })
	if i < 0 {
		return Schedule{}, false
	}
	return f.Schedules[i], true
}

// PutSchedule adds (empty ID) or replaces a service schedule.
func (f *Fleet) PutSchedule(s Schedule) (Schedule, error) {
	if _, ok := f.Vehicle(s.VehicleID); !ok {
		return s, fmt.Errorf("vehicle %s: %w", s.VehicleID, ErrNotFound)
	}
	s.Task = strings.TrimSpace(s.Task)
	if s.Task == "" {
		return s, errors.New("a schedule needs a task name")
	}
	if s.EveryKm < 0 || s.EveryMonths < 0 || s.LeadKm < 0 || s.LeadDays < 0 {
		return s, errors.New("intervals and warning leads cannot be negative")
	}
	if s.EveryKm == 0 && s.EveryMonths == 0 {
		return s, errors.New("set an interval in kilometres, in months, or both")
	}
	if s.EveryMonths > 240 {
		return s, errors.New("an interval of more than 240 months is not a schedule")
	}
	base, err := ParseDate(string(s.BaseDate))
	if err != nil {
		return s, err
	}
	s.BaseDate = base
	if s.BaseKm < 0 {
		return s, errors.New("the last-done reading cannot be negative")
	}
	if base.IsZero() {
		s.BaseKm = 0
	}
	if s.ID == "" {
		s.ID = f.newID("s")
		f.Schedules = append(f.Schedules, s)
		return s, nil
	}
	i := slices.IndexFunc(f.Schedules, func(x Schedule) bool { return x.ID == s.ID })
	if i < 0 {
		return s, fmt.Errorf("schedule %s: %w", s.ID, ErrNotFound)
	}
	if f.Schedules[i].VehicleID != s.VehicleID {
		return s, errors.New("a schedule cannot be moved to another vehicle")
	}
	f.Schedules[i] = s
	return s, nil
}

// DeleteSchedule removes a schedule. Service history keeps the task name.
func (f *Fleet) DeleteSchedule(id string) error {
	n := len(f.Schedules)
	f.Schedules = slices.DeleteFunc(f.Schedules, func(s Schedule) bool { return s.ID == id })
	if len(f.Schedules) == n {
		return fmt.Errorf("schedule %s: %w", id, ErrNotFound)
	}
	return nil
}

// LogService records a workshop visit. The scheduled tasks it names are reset
// from this date and reading.
func (f *Fleet) LogService(s Service, today Date) (Service, error) {
	if _, ok := f.Vehicle(s.VehicleID); !ok {
		return s, fmt.Errorf("vehicle %s: %w", s.VehicleID, ErrNotFound)
	}
	d, err := validDay(s.Date, today, "a service")
	if err != nil {
		return s, err
	}
	s.Date = d
	if s.Km < 0 {
		return s, errors.New("the odometer reading cannot be negative")
	}
	if s.PartsMinor < 0 || s.LabourMinor < 0 || s.PartsMinor > maxMinor || s.LabourMinor > maxMinor {
		return s, errors.New("costs must be between zero and the maximum amount")
	}
	s.Work = strings.TrimSpace(s.Work)
	s.Tasks = []string{}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range s.ScheduleIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		sc, ok := f.Schedule(id)
		if !ok || sc.VehicleID != s.VehicleID {
			return s, fmt.Errorf("schedule %s does not belong to this vehicle", id)
		}
		ids = append(ids, id)
		s.Tasks = append(s.Tasks, sc.Task)
	}
	s.ScheduleIDs = ids
	if len(ids) == 0 && s.Work == "" {
		return s, errors.New("say what was done: tick a scheduled task or describe the work")
	}
	if err := f.checkOdometer(s.VehicleID, "", point{s.Date, s.Km}); err != nil {
		return s, err
	}
	s.ID = f.newID("j")
	f.Services = append(f.Services, s)
	return s, nil
}

// DeleteService removes one history entry.
func (f *Fleet) DeleteService(id string) error {
	n := len(f.Services)
	f.Services = slices.DeleteFunc(f.Services, func(s Service) bool { return s.ID == id })
	if len(f.Services) == n {
		return fmt.Errorf("service %s: %w", id, ErrNotFound)
	}
	return nil
}

// History is a vehicle's services (all vehicles if id is empty), newest first.
func (f *Fleet) History(vehicleID string) []Service {
	out := []Service{}
	for _, s := range f.Services {
		if vehicleID == "" || s.VehicleID == vehicleID {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b Service) int {
		if c := strings.Compare(string(b.Date), string(a.Date)); c != 0 {
			return c
		}
		return int(b.Km - a.Km)
	})
	return out
}

// PutSettings validates and stores the owner's parameters.
func (f *Fleet) PutSettings(s Settings) error {
	if s.FitnessLeadDays < 1 || s.FitnessLeadDays > 365 {
		return errors.New("fitness reminder lead must be 1 to 365 days")
	}
	if s.FitnessValidityMonths < 0 || s.FitnessValidityMonths > 120 {
		return errors.New("the fixed fitness validity must be 1 to 120 months, or 0 to work it out from each vehicle's age")
	}
	if s.ForecastWindowDays < 7 || s.ForecastWindowDays > 730 {
		return errors.New("the running-rate window must be 7 to 730 days")
	}
	f.Settings = s
	return nil
}
