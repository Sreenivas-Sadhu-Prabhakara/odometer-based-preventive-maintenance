package fleet

import (
	"cmp"
	"slices"
	"strings"
)

// CostRow is one vehicle's maintenance spend over a period.
type CostRow struct {
	VehicleID      string   `json:"vehicleId"`
	RegNo          string   `json:"regNo"`
	Label          string   `json:"label"`
	Currency       Currency `json:"currency"`
	Services       int      `json:"services"`
	Breakdowns     int      `json:"breakdowns"`
	PartsMinor     int64    `json:"partsMinor"`
	LabourMinor    int64    `json:"labourMinor"`
	TotalMinor     int64    `json:"totalMinor"`
	BreakdownMinor int64    `json:"breakdownMinor"`
	// KmRun is the distance covered in the period by the odometer; zero when
	// it cannot be measured. PerKmMinor is TotalMinor/KmRun, rounded half up.
	KmRun      int64 `json:"kmRun"`
	PerKmMinor int64 `json:"perKmMinor"`
	// BreakdownPct is the reactive share of the spend in whole per cent.
	BreakdownPct int64 `json:"breakdownPct"`
}

// CurrencyTotal sums a fleet that runs in more than one market.
type CurrencyTotal struct {
	Currency       Currency `json:"currency"`
	TotalMinor     int64    `json:"totalMinor"`
	BreakdownMinor int64    `json:"breakdownMinor"`
	KmRun          int64    `json:"kmRun"`
	PerKmMinor     int64    `json:"perKmMinor"`
}

func divRound(num, den int64) int64 {
	if den <= 0 {
		return 0
	}
	return (num*2 + den) / (den * 2)
}

// KmRun is the distance a vehicle covered between from and to (either may be
// zero for open-ended): the last reading on or before to, less the last
// reading on or before from — or the first reading inside the period when the
// odometer was not read before it began.
func (f *Fleet) KmRun(vehicleID string, from, to Date) int64 {
	pts := f.points(vehicleID, to, "")
	if len(pts) < 2 {
		return 0
	}
	base := pts[0]
	if !from.IsZero() {
		found := false
		for _, p := range pts {
			if p.Date <= from {
				base, found = p, true
			}
		}
		if !found {
			for _, p := range pts {
				if p.Date >= from {
					base = p
					break
				}
			}
		}
	}
	end := pts[len(pts)-1]
	if end.Km < base.Km {
		return 0
	}
	return end.Km - base.Km
}

// Costs rolls up spend per vehicle for services dated in [from, to]; either
// bound may be zero. Totals are per currency, never mixed.
func (f *Fleet) Costs(from, to Date) ([]CostRow, []CurrencyTotal) {
	rows := []CostRow{}
	totals := map[Currency]*CurrencyTotal{}
	var order []Currency
	for _, v := range f.Vehicles {
		row := CostRow{VehicleID: v.ID, RegNo: v.RegNo, Label: v.Label, Currency: v.Market.Currency()}
		for _, s := range f.Services {
			if s.VehicleID != v.ID || (!from.IsZero() && s.Date < from) || (!to.IsZero() && s.Date > to) {
				continue
			}
			row.Services++
			row.PartsMinor += s.PartsMinor
			row.LabourMinor += s.LabourMinor
			if s.Breakdown {
				row.Breakdowns++
				row.BreakdownMinor += s.Total()
			}
		}
		row.TotalMinor = row.PartsMinor + row.LabourMinor
		row.KmRun = f.KmRun(v.ID, from, to)
		row.PerKmMinor = divRound(row.TotalMinor, row.KmRun)
		row.BreakdownPct = divRound(row.BreakdownMinor*100, row.TotalMinor)
		rows = append(rows, row)

		t, ok := totals[row.Currency]
		if !ok {
			t = &CurrencyTotal{Currency: row.Currency}
			totals[row.Currency] = t
			order = append(order, row.Currency)
		}
		t.TotalMinor += row.TotalMinor
		t.BreakdownMinor += row.BreakdownMinor
		if row.KmRun > 0 {
			t.KmRun += row.KmRun
		}
	}
	out := []CurrencyTotal{}
	for _, c := range order {
		t := totals[c]
		// Per-km across the fleet only counts vehicles whose distance is known.
		var spendWithKm int64
		for _, r := range rows {
			if r.Currency == c && r.KmRun > 0 {
				spendWithKm += r.TotalMinor
			}
		}
		t.PerKmMinor = divRound(spendWithKm, t.KmRun)
		out = append(out, *t)
	}
	// Highest spend first: the vehicle eating the budget is the one to look at.
	slices.SortStableFunc(rows, compareCost)
	return rows, out
}

func compareCost(a, b CostRow) int {
	if a.Currency != b.Currency {
		return strings.Compare(string(a.Currency), string(b.Currency))
	}
	if a.TotalMinor != b.TotalMinor {
		return cmp.Compare(b.TotalMinor, a.TotalMinor)
	}
	return strings.Compare(a.RegNo, b.RegNo)
}
