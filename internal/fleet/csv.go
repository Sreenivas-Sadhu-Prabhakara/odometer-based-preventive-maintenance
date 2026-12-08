package fleet

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// safeCell stops a spreadsheet from treating free text as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// minorPlain prints minor units as a plain decimal for a spreadsheet: 125050 → 1250.50.
func minorPlain(m int64) string {
	return strconv.FormatInt(m/100, 10) + "." + strconv.FormatInt(m%100/10, 10) + strconv.FormatInt(m%10, 10)
}

// WriteHistoryCSV writes the full service history, newest first.
func (f *Fleet) WriteHistoryCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"date", "registration", "odometer_km", "tasks", "work", "workshop", "currency", "parts", "labour", "total", "breakdown", "notes"}); err != nil {
		return err
	}
	for _, s := range f.History("") {
		v, _ := f.Vehicle(s.VehicleID)
		if err := out.Write([]string{
			string(s.Date), safeCell(v.RegNo), strconv.FormatInt(s.Km, 10),
			safeCell(strings.Join(s.Tasks, "; ")), safeCell(s.Work), safeCell(s.Workshop),
			string(v.Market.Currency()), minorPlain(s.PartsMinor), minorPlain(s.LabourMinor), minorPlain(s.Total()),
			strconv.FormatBool(s.Breakdown), safeCell(s.Notes),
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
