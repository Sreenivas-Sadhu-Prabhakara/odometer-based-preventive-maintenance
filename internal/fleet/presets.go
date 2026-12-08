package fleet

import (
	"fmt"
	"strings"
)

// PresetTask is one line of a starting schedule.
type PresetTask struct {
	Task        string `json:"task"`
	Category    string `json:"category"`
	EveryKm     int64  `json:"everyKm"`
	EveryMonths int    `json:"everyMonths"`
}

// Preset is a named starting schedule for a class of vehicle.
//
// Every interval here is INDICATIVE: a round, conservative starting point so a
// new vehicle is not an empty screen. Service intervals are set by the
// manufacturer and change with engine, oil grade, load and road. The owner's
// manual wins, and every line is editable once added.
type Preset struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	LeadKm   int64        `json:"leadKm"`
	LeadDays int          `json:"leadDays"`
	Tasks    []PresetTask `json:"tasks"`
}

// Presets are the shipped starting schedules.
func Presets() []Preset {
	return []Preset{
		{Key: "hcv", Label: "Truck or bus (diesel, heavy)", LeadKm: 1000, LeadDays: 14, Tasks: []PresetTask{
			{"Engine oil and oil filter", "engine", 15000, 6},
			{"Fuel filter", "filters", 30000, 12},
			{"Air filter clean / replace", "filters", 15000, 6},
			{"Brake inspection (linings, drums, air system)", "brakes", 10000, 3},
			{"Tyre inspection, pressure and rotation", "tyres", 10000, 3},
			{"Chassis greasing", "general", 5000, 1},
			{"Wheel alignment", "tyres", 20000, 6},
			{"Coolant replacement", "engine", 0, 24},
			{"Battery and lights check", "electrical", 0, 3},
		}},
		{Key: "lcv", Label: "Pickup, LCV or van (diesel)", LeadKm: 500, LeadDays: 14, Tasks: []PresetTask{
			{"Engine oil and oil filter", "engine", 10000, 12},
			{"Fuel filter", "filters", 20000, 12},
			{"Air filter", "filters", 10000, 12},
			{"Brake inspection", "brakes", 10000, 6},
			{"Tyre rotation and pressure check", "tyres", 10000, 6},
			{"Wheel alignment and balancing", "tyres", 10000, 12},
			{"Coolant replacement", "engine", 40000, 24},
			{"Battery and lights check", "electrical", 0, 6},
		}},
		{Key: "2w3w", Label: "Two-wheeler or tricycle", LeadKm: 200, LeadDays: 7, Tasks: []PresetTask{
			{"Engine oil", "engine", 3000, 6},
			{"Air filter", "filters", 6000, 12},
			{"Brake check and adjustment", "brakes", 3000, 3},
			{"Drive chain clean, lube and adjust", "general", 1000, 1},
			{"Tyre condition and pressure", "tyres", 3000, 3},
			{"Spark plug", "engine", 10000, 12},
		}},
	}
}

// ApplyPreset adds a preset's tasks to a vehicle, skipping any task the
// vehicle already has by the same name. It returns how many were added.
func (f *Fleet) ApplyPreset(vehicleID, key string) (int, error) {
	if _, ok := f.Vehicle(vehicleID); !ok {
		return 0, fmt.Errorf("vehicle %s: %w", vehicleID, ErrNotFound)
	}
	var preset *Preset
	for _, p := range Presets() {
		if p.Key == key {
			preset = &p
			break
		}
	}
	if preset == nil {
		return 0, fmt.Errorf("no preset called %q", key)
	}
	have := map[string]bool{}
	for _, s := range f.Schedules {
		if s.VehicleID == vehicleID {
			have[strings.ToLower(s.Task)] = true
		}
	}
	added := 0
	for _, t := range preset.Tasks {
		if have[strings.ToLower(t.Task)] {
			continue
		}
		if _, err := f.PutSchedule(Schedule{VehicleID: vehicleID, Task: t.Task, Category: t.Category,
			EveryKm: t.EveryKm, EveryMonths: t.EveryMonths, LeadKm: preset.LeadKm, LeadDays: preset.LeadDays}); err != nil {
			return added, err
		}
		added++
	}
	return added, nil
}
