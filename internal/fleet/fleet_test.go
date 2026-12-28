package fleet

import (
	"bytes"
	"strings"
	"testing"
)

func mustVehicle(t *testing.T, f *Fleet, v Vehicle) Vehicle {
	t.Helper()
	got, err := f.PutVehicle(v)
	if err != nil {
		t.Fatalf("PutVehicle: %v", err)
	}
	return got
}

func mustReading(t *testing.T, f *Fleet, vid string, d Date, km int64) {
	t.Helper()
	if _, err := f.AddReading(Reading{VehicleID: vid, Date: d, Km: km}, "2030-01-01"); err != nil {
		t.Fatalf("AddReading %s %d: %v", d, km, err)
	}
}

func mustSchedule(t *testing.T, f *Fleet, s Schedule) Schedule {
	t.Helper()
	got, err := f.PutSchedule(s)
	if err != nil {
		t.Fatalf("PutSchedule: %v", err)
	}
	return got
}

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := []struct {
		in   Date
		n    int
		want Date
	}{
		{"2026-01-31", 1, "2026-02-28"},
		{"2028-01-31", 1, "2028-02-29"},
		{"2026-03-31", -1, "2026-02-28"},
		{"2026-08-15", 6, "2027-02-15"},
		{"2026-12-31", 12, "2027-12-31"},
	}
	for _, c := range cases {
		if got := c.in.AddMonths(c.n); got != c.want {
			t.Errorf("%s + %d months = %s, want %s", c.in, c.n, got, c.want)
		}
	}
	if DaysBetween("2026-02-27", "2026-03-01") != 2 {
		t.Error("DaysBetween across February")
	}
	if _, err := ParseDate("2026-02-30"); err == nil {
		t.Error("30 February accepted")
	}
}

func TestMoneyParseAndFormat(t *testing.T) {
	ok := map[string]int64{"1250": 125000, "1,250.5": 125050, "0.05": 5, ".5": 50, "": 0, "₹ 2,40,000.00": 24000000}
	for in, want := range ok {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"-5", "1.234", "12a", "1.", "9999999999999"} {
		if _, err := ParseMoney(bad); err == nil {
			t.Errorf("ParseMoney(%q) accepted", bad)
		}
	}
	if got := FormatMoney(1234567805, INR); got != "₹1,23,45,678.05" {
		t.Errorf("INR format %s", got)
	}
	if got := FormatMoney(1234567805, PHP); got != "₱12,345,678.05" {
		t.Errorf("PHP format %s", got)
	}
	if got := FormatMoney(99, INR); got != "₹0.99" {
		t.Errorf("small format %s", got)
	}
}

func TestVehicleValidation(t *testing.T) {
	f := New()
	mustVehicle(t, f, Vehicle{RegNo: "KA 01 AB 1234", Market: India})
	if _, err := f.PutVehicle(Vehicle{RegNo: "ka01ab-1234", Market: India}); err == nil {
		t.Error("duplicate registration accepted")
	}
	if _, err := f.PutVehicle(Vehicle{RegNo: "ABC 123", Market: "US"}); err == nil {
		t.Error("unknown market accepted")
	}
	if _, err := f.PutVehicle(Vehicle{RegNo: "ABC 123", Market: Philippines, FitnessRequired: true}); err == nil {
		t.Error("fitness tie-in accepted for PH")
	}
}

func TestOdometerCannotRunBackwards(t *testing.T) {
	f := New()
	v := mustVehicle(t, f, Vehicle{RegNo: "T1", Market: India})
	mustReading(t, f, v.ID, "2026-01-10", 10000)
	mustReading(t, f, v.ID, "2026-03-10", 16000)
	if _, err := f.AddReading(Reading{VehicleID: v.ID, Date: "2026-02-01", Km: 17000}, "2030-01-01"); err == nil {
		t.Error("a reading higher than a later one was accepted")
	}
	if _, err := f.AddReading(Reading{VehicleID: v.ID, Date: "2026-04-01", Km: 15000}, "2030-01-01"); err == nil {
		t.Error("a reading lower than an earlier one was accepted")
	}
	mustReading(t, f, v.ID, "2026-02-01", 12000) // fits between
	if _, err := f.AddReading(Reading{VehicleID: v.ID, Date: "2026-12-09", Km: 20000}, "2026-12-08"); err == nil {
		t.Error("a future-dated reading was accepted")
	}
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-01", Km: 9000, Work: "x"}, "2030-01-01"); err == nil {
		t.Error("a service reading that runs the odometer backwards was accepted")
	}
	km, on, ok := f.Odometer(v.ID, "2026-02-15")
	if !ok || km != 12000 || on != "2026-02-01" {
		t.Errorf("Odometer as of 15 Feb = %d %s %v", km, on, ok)
	}
}

// A truck doing 200 km a day, oil every 15,000 km or 6 months.
func truck(t *testing.T) (*Fleet, Vehicle, Schedule) {
	f := New()
	v := mustVehicle(t, f, Vehicle{RegNo: "MH12AB1000", Market: India})
	mustReading(t, f, v.ID, "2026-01-01", 50000)
	mustReading(t, f, v.ID, "2026-03-02", 62000) // 12,000 km in 60 days
	s := mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Engine oil", EveryKm: 15000, EveryMonths: 6, LeadKm: 1000, LeadDays: 14,
		BaseDate: "2026-01-01", BaseKm: 50000})
	return f, v, s
}

func TestDueByKmWithProjection(t *testing.T) {
	f, _, s := truck(t)
	r := f.Due(s, "2026-03-02")
	if r.NextKm != 65000 || *r.KmLeft != 3000 {
		t.Fatalf("next %d left %v", r.NextKm, *r.KmLeft)
	}
	// 3000 km at 200 km/day = 15 days after the 2 March reading.
	if r.ProjectedDate != "2026-03-17" {
		t.Errorf("projected %s", r.ProjectedDate)
	}
	if r.NextDate != "2026-07-01" || r.DueBy != "2026-03-17" {
		t.Errorf("next date %s due by %s", r.NextDate, r.DueBy)
	}
	if r.Status != OK {
		t.Errorf("15 days out with a 14-day lead should be ok, got %s (%s)", r.Status, r.Reason)
	}
	// A day later, the projection falls inside the 14-day lead.
	if r := f.Due(s, "2026-03-03"); r.Status != DueSoon || !strings.Contains(r.Reason, "running rate") {
		t.Errorf("want due by projection, got %s (%s)", r.Status, r.Reason)
	}
}

func TestDueByKmLeadAndOverdue(t *testing.T) {
	f, v, s := truck(t)
	mustReading(t, f, v.ID, "2026-03-10", 64200)
	if r := f.Due(s, "2026-03-10"); r.Status != DueSoon || *r.KmLeft != 800 {
		t.Errorf("800 km left inside a 1000 km lead: %s %v", r.Status, *r.KmLeft)
	}
	mustReading(t, f, v.ID, "2026-03-20", 65400)
	r := f.Due(s, "2026-03-20")
	if r.Status != Overdue || *r.KmLeft != -400 || !strings.Contains(r.Reason, "400 km over") {
		t.Errorf("want overdue by 400 km, got %s %v %q", r.Status, *r.KmLeft, r.Reason)
	}
	if r.DueBy != "2026-03-20" {
		t.Errorf("an overdue row is due from the reading that crossed it, got %s", r.DueBy)
	}
}

func TestDueByTimeWhicheverFirst(t *testing.T) {
	f := New()
	v := mustVehicle(t, f, Vehicle{RegNo: "NCR 1234", Market: Philippines})
	mustReading(t, f, v.ID, "2026-01-05", 20000)
	mustReading(t, f, v.ID, "2026-06-01", 21000) // a vehicle that hardly moves
	s := mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Oil", EveryKm: 10000, EveryMonths: 6, LeadDays: 10})
	r := f.Due(s, "2026-07-06")
	if r.LastFrom != "tracking start" || r.NextDate != "2026-07-05" {
		t.Fatalf("from %s next %s", r.LastFrom, r.NextDate)
	}
	if r.Status != Overdue || *r.DaysLeft != -1 {
		t.Errorf("time limit passed first: %s %v", r.Status, *r.DaysLeft)
	}
	if r := f.Due(s, "2026-07-05"); r.Status != DueSoon {
		t.Errorf("due on the day itself, not yet overdue: %s", r.Status)
	}
}

func TestServiceResetsSchedule(t *testing.T) {
	f, v, s := truck(t)
	mustReading(t, f, v.ID, "2026-03-20", 65400)
	j, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-21", Km: 65500, ScheduleIDs: []string{s.ID, s.ID},
		PartsMinor: 850000, LabourMinor: 120000}, "2030-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(j.ScheduleIDs) != 1 || j.Tasks[0] != "Engine oil" {
		t.Errorf("tasks %v %v", j.ScheduleIDs, j.Tasks)
	}
	r := f.Due(s, "2026-03-21")
	if r.LastFrom != "service" || r.NextKm != 80500 || r.NextDate != "2026-09-21" || r.Status != OK {
		t.Errorf("after service: %+v", r)
	}
	// As of a day before the service, the old position still holds.
	if r := f.Due(s, "2026-03-20"); r.Status != Overdue {
		t.Errorf("as-of before the service should still be overdue, got %s", r.Status)
	}
	// Deleting the schedule leaves the history readable.
	if err := f.DeleteSchedule(s.ID); err != nil {
		t.Fatal(err)
	}
	if h := f.History(v.ID); len(h) != 1 || h[0].Tasks[0] != "Engine oil" {
		t.Errorf("history lost the task name: %+v", h)
	}
}

func TestLogServiceValidation(t *testing.T) {
	f, v, s := truck(t)
	other := mustVehicle(t, f, Vehicle{RegNo: "OTHER", Market: India})
	os := mustSchedule(t, f, Schedule{VehicleID: other.ID, Task: "x", EveryMonths: 1})
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-05", Km: 62500}, "2030-01-01"); err == nil {
		t.Error("empty service accepted")
	}
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-05", Km: 62500, ScheduleIDs: []string{os.ID}}, "2030-01-01"); err == nil {
		t.Error("another vehicle's schedule accepted")
	}
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-05", Km: 62500, ScheduleIDs: []string{s.ID}, PartsMinor: -1}, "2030-01-01"); err == nil {
		t.Error("negative cost accepted")
	}
}

func TestUnknownAndBadSchedules(t *testing.T) {
	f := New()
	v := mustVehicle(t, f, Vehicle{RegNo: "U1", Market: India})
	s := mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Tyres", EveryKm: 10000})
	if r := f.Due(s, "2026-05-01"); r.Status != Unknown {
		t.Errorf("no readings should be unknown, got %s", r.Status)
	}
	if _, err := f.PutSchedule(Schedule{VehicleID: v.ID, Task: "None"}); err == nil {
		t.Error("schedule with no interval accepted")
	}
	if _, err := f.PutSchedule(Schedule{VehicleID: v.ID, Task: "Neg", EveryKm: -1}); err == nil {
		t.Error("negative interval accepted")
	}
}

func TestBoardOrder(t *testing.T) {
	f, v, _ := truck(t)
	mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Brakes", EveryMonths: 1, BaseDate: "2026-01-01", BaseKm: 50000})
	mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Coolant", EveryMonths: 24})
	rows := f.Board("", "2026-03-02")
	if rows[0].Task != "Brakes" || rows[0].Status != Overdue {
		t.Errorf("worst first: %+v", rows[0])
	}
	c := Summarise(rows)
	if c.Overdue != 1 || c.OK != 2 {
		t.Errorf("counts %+v", c)
	}
	if rows[1].Task != "Engine oil" {
		t.Errorf("then soonest due: %s", rows[1].Task)
	}
}

func TestFitnessTieIn(t *testing.T) {
	f, v, _ := truck(t)
	v.FitnessRequired = true
	v.FitnessExpiry = "2026-03-20"
	if _, err := f.PutVehicle(v); err != nil {
		t.Fatal(err)
	}
	mustSchedule(t, f, Schedule{VehicleID: v.ID, Task: "Coolant", EveryMonths: 24})
	rows := f.Fitness("2026-03-02")
	if len(rows) != 1 || rows[0].Status != DueSoon || *rows[0].DaysLeft != 18 {
		t.Fatalf("fitness %+v", rows)
	}
	// Engine oil is projected for 17 March, before the 20 March expiry;
	// coolant is two years out.
	if len(rows[0].Before) != 1 || rows[0].Before[0].Task != "Engine oil" {
		t.Errorf("before-test list %+v", rows[0].Before)
	}
	if r := f.Fitness("2026-03-21"); r[0].Status != Overdue {
		t.Errorf("expired certificate: %s", r[0].Status)
	}
	if got := SuggestFitnessExpiry("2026-03-18", 12); got != "2027-03-17" {
		t.Errorf("suggested expiry %s", got)
	}
}

func TestFitnessMonths(t *testing.T) {
	for _, c := range []struct {
		registered, issued Date
		eRickshaw          bool
		want               int
	}{
		{"2018-06-10", "2026-06-10", false, 24}, // eight years old to the day
		{"2018-06-10", "2026-06-11", false, 12}, // the day after
		{"2020-02-29", "2028-02-29", false, 24},
		{"2026-01-05", "2026-01-05", false, 24}, // a new vehicle
		{"", "2026-06-10", false, 0},            // age unknown: no guess
		{"", "2026-06-10", true, 36},
		{"2010-01-01", "2026-06-10", true, 36},
		{"2018-06-10", "2022-04-04", false, 0}, // before the first day the sources agree on
		{"2018-06-10", "2022-04-05", false, 24},
	} {
		got, why, err := FitnessMonths(c.registered, c.issued, true, c.eRickshaw)
		if err != nil || got != c.want || why == "" {
			t.Errorf("%+v: got %d %q %v", c, got, why, err)
		}
	}
	// Clause (a): a new e-rickshaw gets two years like any new transport
	// vehicle; clause (ba)'s three years is for a renewal.
	if got, _, _ := FitnessMonths("2026-11-02", "2026-11-02", true, true); got != 24 {
		t.Errorf("new e-rickshaw: %d months, want 24", got)
	}
	// Clause (b) is for transport vehicles. A private car (clauses (e), (f))
	// or a Philippine vehicle must get no figure from it.
	for _, e := range []bool{false, true} {
		if got, why, _ := FitnessMonths("2010-05-01", "2026-05-01", false, e); got != 0 || !strings.Contains(why, "transport") {
			t.Errorf("not a transport vehicle: %d %q", got, why)
		}
	}
	if _, _, err := FitnessMonths("2026-06-10", "2026-06-09", true, false); err == nil {
		t.Error("a renewal before registration was accepted")
	}
}

func TestCostsPerVehicle(t *testing.T) {
	f, v, s := truck(t)
	ph := mustVehicle(t, f, Vehicle{RegNo: "ABC 1234", Market: Philippines})
	mustReading(t, f, ph.ID, "2026-01-01", 1000)
	mustReading(t, f, ph.ID, "2026-03-01", 4000)
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-02-01", Km: 56000, ScheduleIDs: []string{s.ID}, PartsMinor: 600000, LabourMinor: 100000}, "2030-01-01"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-02-20", Km: 59000, Work: "Clutch plate failed on route", PartsMinor: 1500000, LabourMinor: 300000, Breakdown: true}, "2030-01-01"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LogService(Service{VehicleID: ph.ID, Date: "2026-02-10", Km: 2500, Work: "Oil", PartsMinor: 150050}, "2030-01-01"); err != nil {
		t.Fatal(err)
	}
	rows, totals := f.Costs("", "")
	if len(rows) != 2 || len(totals) != 2 {
		t.Fatalf("rows %d totals %d", len(rows), len(totals))
	}
	in := rows[0]
	if in.RegNo != "MH12AB1000" || in.TotalMinor != 2500000 || in.BreakdownMinor != 1800000 || in.Breakdowns != 1 {
		t.Errorf("India row %+v", in)
	}
	// 25,000.00 over 12,000 km = 208.33 paise → 208 paise a km.
	if in.KmRun != 12000 || in.PerKmMinor != 208 || in.BreakdownPct != 72 {
		t.Errorf("per km %d over %d, breakdown %d%%", in.PerKmMinor, in.KmRun, in.BreakdownPct)
	}
	if rows[1].Currency != PHP || rows[1].TotalMinor != 150050 || rows[1].PerKmMinor != 50 {
		t.Errorf("PH row %+v", rows[1])
	}
	// A period that starts mid-way measures only the distance inside it.
	rows, _ = f.Costs("2026-02-10", "2026-03-02")
	if rows[0].KmRun != 6000 || rows[0].TotalMinor != 1800000 {
		t.Errorf("period row %+v", rows[0])
	}
}

func TestPresetsAndCSV(t *testing.T) {
	f := New()
	v := mustVehicle(t, f, Vehicle{RegNo: "=cmd", Market: India})
	n, err := f.ApplyPreset(v.ID, "lcv")
	if err != nil || n != 8 {
		t.Fatalf("applied %d, %v", n, err)
	}
	if n, _ := f.ApplyPreset(v.ID, "lcv"); n != 0 {
		t.Errorf("re-applying a preset duplicated %d tasks", n)
	}
	if _, err := f.ApplyPreset(v.ID, "nope"); err == nil {
		t.Error("unknown preset accepted")
	}
	mustReading(t, f, v.ID, "2026-01-01", 100)
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-01-02", Km: 150, Work: "Wiper blades", PartsMinor: 45005, Notes: "@sum"}, "2030-01-01"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.WriteHistoryCSV(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "'=cmd") || !strings.Contains(out, "'@sum") || !strings.Contains(out, ",450.05,0.00,450.05,") {
		t.Errorf("csv:\n%s", out)
	}
}

func TestDeleteVehicleCascades(t *testing.T) {
	f, v, s := truck(t)
	if _, err := f.LogService(Service{VehicleID: v.ID, Date: "2026-03-05", Km: 62500, ScheduleIDs: []string{s.ID}}, "2030-01-01"); err != nil {
		t.Fatal(err)
	}
	if err := f.DeleteVehicle(v.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.Readings)+len(f.Schedules)+len(f.Services) != 0 {
		t.Error("orphans left after delete")
	}
	if err := f.DeleteVehicle(v.ID); err == nil {
		t.Error("double delete succeeded")
	}
}

func TestSettingsValidation(t *testing.T) {
	f := New()
	if err := f.PutSettings(Settings{FitnessLeadDays: 0, FitnessValidityMonths: 12, ForecastWindowDays: 90}); err == nil {
		t.Error("zero lead accepted")
	}
	if err := f.PutSettings(Settings{FitnessLeadDays: 45, FitnessValidityMonths: 24, ForecastWindowDays: 60}); err != nil {
		t.Error(err)
	}
	if err := f.PutSettings(Settings{FitnessLeadDays: 45, ForecastWindowDays: 60}); err != nil || New().Settings.FitnessValidityMonths != 0 {
		t.Errorf("the age rule must be allowed and be the default: %v", err)
	}
}
