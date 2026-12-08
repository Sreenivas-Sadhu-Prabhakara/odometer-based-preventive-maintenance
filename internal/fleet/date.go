package fleet

import (
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day in YYYY-MM-DD form. The empty string means "not set".
// Valid dates compare correctly as strings, which keeps sorting trivial.
type Date string

const layout = "2006-01-02"

// ParseDate accepts YYYY-MM-DD and nothing else. An empty input is the zero Date.
func ParseDate(s string) (Date, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return "", fmt.Errorf("%q is not a date in YYYY-MM-DD form", s)
	}
	return Date(t.Format(layout)), nil
}

// Today is the local calendar day.
func Today() Date { return Date(time.Now().Format(layout)) }

// IsZero reports whether the date is unset.
func (d Date) IsZero() bool { return d == "" }

func (d Date) t() time.Time {
	t, _ := time.Parse(layout, string(d))
	return t
}

// AddDays moves the date by n days (n may be negative).
func (d Date) AddDays(n int) Date { return Date(d.t().AddDate(0, 0, n).Format(layout)) }

// AddMonths moves the date by n calendar months, clamping to the last day of
// the target month: 31 January plus one month is 28 or 29 February, never
// 2 or 3 March as time.AddDate would give.
func (d Date) AddMonths(n int) Date {
	t := d.t()
	y, m, day := t.Date()
	last := time.Date(y, m+time.Month(n)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > last {
		day = last
	}
	return Date(time.Date(y, m+time.Month(n), day, 0, 0, 0, 0, time.UTC).Format(layout))
}

// DaysBetween is b minus a in whole days.
func DaysBetween(a, b Date) int {
	return int(b.t().Sub(a.t()).Hours() / 24)
}

func minDate(a, b Date) Date {
	switch {
	case a.IsZero():
		return b
	case b.IsZero():
		return a
	case b < a:
		return b
	}
	return a
}
