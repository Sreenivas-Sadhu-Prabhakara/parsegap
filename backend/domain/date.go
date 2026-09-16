package domain

import (
	"fmt"
	"strconv"
	"time"
)

// Date is a calendar date with no time and no zone. Dates here are the day a
// job was quoted, not an instant, so a timestamp would invite a timezone bug
// with nothing to gain.
type Date struct {
	Year  int
	Month int
	Day   int
}

// dateLayout is the only accepted textual form.
const dateLayout = "2006-01-02"

// NewDate builds a Date after range-checking every component. The database
// column is DATE, which rejects 2026-13-01 on its own, but the domain must
// reject the value before it ever reaches the database: a shape check is never
// a semantic rule, and a value that only the column rejects is a 500 where a
// 400 belongs.
func NewDate(year, month, day int) (Date, error) {
	if year < 1900 || year > 2999 {
		return Date{}, fmt.Errorf("year must be between 1900 and 2999, got %d", year)
	}
	if month < 1 || month > 12 {
		return Date{}, fmt.Errorf("month must be between 01 and 12, got %02d", month)
	}
	max := daysInMonth(year, month)
	if day < 1 || day > max {
		return Date{}, fmt.Errorf("day must be between 01 and %02d for month %02d, got %02d", max, month, day)
	}
	return Date{Year: year, Month: month, Day: day}, nil
}

// ParseDate parses a strict YYYY-MM-DD string. It accepts nothing else: no
// single-digit months, no slashes, no trailing time.
func ParseDate(s string) (Date, error) {
	if len(s) != len(dateLayout) {
		return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
	}
	if s[4] != '-' || s[7] != '-' {
		return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
	}
	for i, c := range s {
		if i == 4 || i == 7 {
			continue
		}
		if c < '0' || c > '9' {
			return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
		}
	}
	year, err := strconv.Atoi(s[0:4])
	if err != nil {
		return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
	}
	month, err := strconv.Atoi(s[5:7])
	if err != nil {
		return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
	}
	day, err := strconv.Atoi(s[8:10])
	if err != nil {
		return Date{}, fmt.Errorf("date must be YYYY-MM-DD, got %q", s)
	}
	return NewDate(year, month, day)
}

// DateFromTime takes the calendar date of t in t's own location.
func DateFromTime(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Year: y, Month: int(m), Day: d}
}

// IsZero reports whether the Date was never set.
func (d Date) IsZero() bool { return d == Date{} }

// String renders YYYY-MM-DD. A zero Date renders as the empty string.
func (d Date) String() string {
	if d.IsZero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day)
}

// Time converts to a UTC midnight time.Time, for the database driver only.
func (d Date) Time() time.Time {
	return time.Date(d.Year, time.Month(d.Month), d.Day, 0, 0, 0, 0, time.UTC)
}

// AddDays returns the date n days later, normalising month and year ends.
// A zero Date stays zero: adding to a date nobody set would invent one.
func (d Date) AddDays(n int) Date {
	if d.IsZero() {
		return Date{}
	}
	return DateFromTime(d.Time().AddDate(0, 0, n))
}

// Before reports whether d falls earlier in the calendar than o.
func (d Date) Before(o Date) bool {
	if d.Year != o.Year {
		return d.Year < o.Year
	}
	if d.Month != o.Month {
		return d.Month < o.Month
	}
	return d.Day < o.Day
}

func daysInMonth(year, month int) int {
	switch month {
	case 1, 3, 5, 7, 8, 10, 12:
		return 31
	case 4, 6, 9, 11:
		return 30
	case 2:
		if isLeap(year) {
			return 29
		}
		return 28
	}
	return 0
}

func isLeap(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}
