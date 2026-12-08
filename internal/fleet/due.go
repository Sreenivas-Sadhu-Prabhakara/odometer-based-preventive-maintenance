package fleet

import (
	"fmt"
	"slices"
	"strings"
)

// Status is the traffic light on a due row.
type Status string

const (
	Overdue Status = "overdue"
	DueSoon Status = "due"
	OK      Status = "ok"
	Unknown Status = "unknown"
)

func rank(s Status) int {
	switch s {
	case Overdue:
		return 0
	case DueSoon:
		return 1
	case Unknown:
		return 2
	}
	return 3
}

// Odometer is the latest known reading on or before asOf.
func (f *Fleet) Odometer(vehicleID string, asOf Date) (km int64, on Date, ok bool) {
	pts := f.points(vehicleID, asOf, "")
	if len(pts) == 0 {
		return 0, "", false
	}
	last := pts[len(pts)-1]
	return last.Km, last.Date, true
}

// Rate is how hard a vehicle is being run: Km kilometres over Days days.
// It is kept as a ratio of integers so projections stay exact.
type Rate struct {
	Km   int64 `json:"km"`
	Days int   `json:"days"`
	From Date  `json:"from"`
	To   Date  `json:"to"`
}

// PerDayTenths is the average km per day, in tenths of a km, rounded.
func (r Rate) PerDayTenths() int64 {
	if r.Days <= 0 {
		return 0
	}
	return (r.Km*10*2 + int64(r.Days)) / (int64(r.Days) * 2)
}

// Usable reports whether the rate can project anything.
func (r Rate) Usable() bool { return r.Days > 0 && r.Km > 0 }

// RunningRate measures km per day from the readings inside the trailing
// window ending at asOf. With fewer than two dated readings in the window it
// falls back to the whole history, because an old rate beats no projection.
func (f *Fleet) RunningRate(vehicleID string, asOf Date, windowDays int) Rate {
	all := f.points(vehicleID, asOf, "")
	if len(all) < 2 {
		return Rate{}
	}
	start := asOf.AddDays(-windowDays)
	var win []point
	for _, p := range all {
		if p.Date >= start {
			win = append(win, p)
		}
	}
	use := win
	if len(win) < 2 || win[0].Date == win[len(win)-1].Date {
		use = all
	}
	first, last := use[0], use[len(use)-1]
	return Rate{Km: last.Km - first.Km, Days: DaysBetween(first.Date, last.Date), From: first.Date, To: last.Date}
}

// DueRow is one schedule's position on one day.
type DueRow struct {
	VehicleID  string `json:"vehicleId"`
	RegNo      string `json:"regNo"`
	ScheduleID string `json:"scheduleId"`
	Task       string `json:"task"`
	Category   string `json:"category"`
	Status     Status `json:"status"`
	Reason     string `json:"reason"`

	LastDate Date   `json:"lastDate,omitempty"`
	LastKm   int64  `json:"lastKm"`
	LastFrom string `json:"lastFrom"` // service, baseline, tracking start, none

	NextKm   int64 `json:"nextKm,omitempty"`
	NextDate Date  `json:"nextDate,omitempty"`

	OdometerKm   int64 `json:"odometerKm"`
	OdometerDate Date  `json:"odometerDate,omitempty"`

	KmLeft   *int64 `json:"kmLeft,omitempty"`
	DaysLeft *int   `json:"daysLeft,omitempty"`

	// ProjectedDate is when the km limit is expected to be reached at the
	// vehicle's recent running rate. DueBy is the earlier of that and NextDate.
	ProjectedDate Date `json:"projectedDate,omitempty"`
	DueBy         Date `json:"dueBy,omitempty"`
}

// lastDone finds the most recent completion of a schedule on or before asOf.
func (f *Fleet) lastDone(s Schedule, asOf Date) (Date, int64, string, bool) {
	var best *Service
	for i := range f.Services {
		sv := &f.Services[i]
		if sv.VehicleID != s.VehicleID || sv.Date > asOf || !slices.Contains(sv.ScheduleIDs, s.ID) {
			continue
		}
		if best == nil || sv.Date > best.Date || (sv.Date == best.Date && sv.Km > best.Km) {
			best = sv
		}
	}
	if best != nil {
		return best.Date, best.Km, "service", true
	}
	if !s.BaseDate.IsZero() && s.BaseDate <= asOf {
		return s.BaseDate, s.BaseKm, "baseline", true
	}
	if pts := f.points(s.VehicleID, asOf, ""); len(pts) > 0 {
		return pts[0].Date, pts[0].Km, "tracking start", true
	}
	return "", 0, "none", false
}

// Due works out where one schedule stands on asOf: whichever of the km and
// the time limit comes first decides it.
func (f *Fleet) Due(s Schedule, asOf Date) DueRow {
	v, _ := f.Vehicle(s.VehicleID)
	row := DueRow{VehicleID: s.VehicleID, RegNo: v.RegNo, ScheduleID: s.ID, Task: s.Task, Category: s.Category}
	lastDate, lastKm, from, ok := f.lastDone(s, asOf)
	row.LastFrom = from
	if !ok {
		row.Status = Unknown
		row.Reason = "no odometer reading or last-done date yet"
		return row
	}
	row.LastDate, row.LastKm = lastDate, lastKm
	odo, odoDate, haveOdo := f.Odometer(s.VehicleID, asOf)
	row.OdometerKm, row.OdometerDate = odo, odoDate

	var reasons []string
	status := OK
	worse := func(st Status) {
		if rank(st) < rank(status) {
			status = st
		}
	}

	if s.EveryKm > 0 {
		row.NextKm = lastKm + s.EveryKm
		if haveOdo && odo >= lastKm {
			left := row.NextKm - odo
			row.KmLeft = &left
			switch {
			case left < 0:
				worse(Overdue)
				reasons = append(reasons, fmt.Sprintf("%d km over", -left))
			case left <= s.LeadKm:
				worse(DueSoon)
				reasons = append(reasons, fmt.Sprintf("%d km to go", left))
			}
			if rate := f.RunningRate(s.VehicleID, asOf, f.Settings.ForecastWindowDays); rate.Usable() && left > 0 {
				days := int((left*int64(rate.Days) + rate.Km - 1) / rate.Km) // ceil
				row.ProjectedDate = odoDate.AddDays(days)
				if d := DaysBetween(asOf, row.ProjectedDate); d <= s.LeadDays && status == OK {
					worse(DueSoon)
					reasons = append(reasons, fmt.Sprintf("at the current running rate, reaches %d km in about %d days", row.NextKm, max(d, 0)))
				}
			}
		} else if s.EveryMonths == 0 {
			status = Unknown
			if haveOdo {
				reasons = append(reasons, "the last-done reading is above the current odometer; check the baseline")
			} else {
				reasons = append(reasons, "no odometer reading to compare against")
			}
		}
	}
	if s.EveryMonths > 0 {
		row.NextDate = lastDate.AddMonths(s.EveryMonths)
		left := DaysBetween(asOf, row.NextDate)
		row.DaysLeft = &left
		switch {
		case left < 0:
			worse(Overdue)
			reasons = append(reasons, fmt.Sprintf("%d days past the %d-month interval", -left, s.EveryMonths))
		case left <= s.LeadDays:
			worse(DueSoon)
			reasons = append(reasons, fmt.Sprintf("%d days to the %d-month interval", left, s.EveryMonths))
		}
	}
	row.DueBy = minDate(row.NextDate, row.ProjectedDate)
	if row.KmLeft != nil && *row.KmLeft <= 0 && haveOdo {
		row.DueBy = minDate(row.DueBy, odoDate)
	}
	row.Status = status
	if len(reasons) == 0 {
		reasons = append(reasons, "within interval")
	}
	row.Reason = strings.Join(reasons, "; ")
	return row
}

// Board is every schedule in the fleet (or one vehicle if vehicleID is set),
// worst first: overdue, due soon, unknown, fine; then by the date it falls due.
func (f *Fleet) Board(vehicleID string, asOf Date) []DueRow {
	rows := []DueRow{}
	for _, s := range f.Schedules {
		if vehicleID == "" || s.VehicleID == vehicleID {
			rows = append(rows, f.Due(s, asOf))
		}
	}
	slices.SortStableFunc(rows, func(a, b DueRow) int {
		if c := rank(a.Status) - rank(b.Status); c != 0 {
			return c
		}
		if a.DueBy != b.DueBy {
			if a.DueBy.IsZero() {
				return 1
			}
			if b.DueBy.IsZero() {
				return -1
			}
			return strings.Compare(string(a.DueBy), string(b.DueBy))
		}
		if c := strings.Compare(a.RegNo, b.RegNo); c != 0 {
			return c
		}
		return strings.Compare(a.Task, b.Task)
	})
	return rows
}

// Counts summarises a board.
type Counts struct {
	Overdue int `json:"overdue"`
	Due     int `json:"due"`
	Unknown int `json:"unknown"`
	OK      int `json:"ok"`
}

// Summarise counts rows by status.
func Summarise(rows []DueRow) Counts {
	var c Counts
	for _, r := range rows {
		switch r.Status {
		case Overdue:
			c.Overdue++
		case DueSoon:
			c.Due++
		case Unknown:
			c.Unknown++
		default:
			c.OK++
		}
	}
	return c
}

// FitnessRow is the fitness-certificate position of one Indian transport
// vehicle, with the maintenance that falls due before the certificate does —
// the work to get done before taking the vehicle for its fitness test.
type FitnessRow struct {
	VehicleID string   `json:"vehicleId"`
	RegNo     string   `json:"regNo"`
	Expiry    Date     `json:"expiry,omitempty"`
	DaysLeft  *int     `json:"daysLeft,omitempty"`
	Status    Status   `json:"status"`
	Reason    string   `json:"reason"`
	Before    []DueRow `json:"before"`
}

// Fitness lists every vehicle marked as needing a fitness certificate.
func (f *Fleet) Fitness(asOf Date) []FitnessRow {
	out := []FitnessRow{}
	for _, v := range f.Vehicles {
		if !v.FitnessRequired {
			continue
		}
		row := FitnessRow{VehicleID: v.ID, RegNo: v.RegNo, Expiry: v.FitnessExpiry, Before: []DueRow{}}
		horizon := asOf.AddDays(f.Settings.FitnessLeadDays)
		if v.FitnessExpiry.IsZero() {
			row.Status, row.Reason = Unknown, "no fitness certificate expiry recorded"
		} else {
			left := DaysBetween(asOf, v.FitnessExpiry)
			row.DaysLeft = &left
			horizon = v.FitnessExpiry
			switch {
			case left < 0:
				row.Status, row.Reason = Overdue, fmt.Sprintf("certificate expired %d days ago", -left)
			case left <= f.Settings.FitnessLeadDays:
				row.Status, row.Reason = DueSoon, fmt.Sprintf("certificate expires in %d days", left)
			default:
				row.Status, row.Reason = OK, fmt.Sprintf("valid for %d more days", left)
			}
		}
		for _, d := range f.Board(v.ID, asOf) {
			if d.Status == Overdue || d.Status == DueSoon || (!d.DueBy.IsZero() && d.DueBy <= horizon) {
				row.Before = append(row.Before, d)
			}
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b FitnessRow) int {
		if c := rank(a.Status) - rank(b.Status); c != 0 {
			return c
		}
		return strings.Compare(string(a.Expiry), string(b.Expiry))
	})
	return out
}

// SuggestFitnessExpiry is the last day of a certificate of the given validity
// issued on issued: issued plus months, less one day. The date printed on the
// certificate always wins over this suggestion.
func SuggestFitnessExpiry(issued Date, months int) Date {
	return issued.AddMonths(months).AddDays(-1)
}
