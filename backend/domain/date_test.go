package domain

import "testing"

// TestParseDate_Rejects covers the reason dates are validated here and not left
// to the column: a shape check is not a semantic rule. "2026-13-01" has exactly
// the right shape and is not a date.
func TestParseDate_Rejects(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"too short", "2026-1-6"},
		{"too long", "2026-01-06T00:00:00Z"},
		{"slashes", "2026/01/06"},
		{"letters in the year", "20x6-01-06"},
		{"letters in the day", "2026-01-0a"},
		{"month zero", "2026-00-06"},
		{"month thirteen", "2026-13-01"},
		{"month ninety-nine", "2026-99-01"},
		{"day zero", "2026-01-00"},
		{"thirty-second of January", "2026-01-32"},
		{"thirty-first of April", "2026-04-31"},
		{"twenty-ninth of February in a common year", "2026-02-29"},
		{"thirtieth of February in a leap year", "2024-02-30"},
		{"year before 1900", "1899-01-01"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := ParseDate(tc.in); err == nil {
				t.Fatalf("ParseDate(%q) accepted it as %v", tc.in, got)
			}
		})
	}
}

func TestParseDate_Accepts(t *testing.T) {
	tests := []struct {
		in   string
		want Date
	}{
		{"2026-01-06", Date{2026, 1, 6}},
		{"2026-12-31", Date{2026, 12, 31}},
		{"2024-02-29", Date{2024, 2, 29}}, // leap year
		{"2000-02-29", Date{2000, 2, 29}}, // divisible by 400
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got, err := ParseDate(tc.in)
			if err != nil {
				t.Fatalf("ParseDate(%q): %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			if got.String() != tc.in {
				t.Fatalf("round trip: %q -> %q", tc.in, got.String())
			}
		})
	}
}

func TestParseDate_RejectsCenturyNonLeapYear(t *testing.T) {
	if _, err := ParseDate("1900-02-29"); err == nil {
		t.Fatal("1900 is not a leap year")
	}
}

func TestDateAddDays(t *testing.T) {
	tests := []struct {
		name string
		from string
		days int
		want string
	}{
		{"within a month", "2026-01-06", 10, "2026-01-16"},
		{"across a month end", "2026-01-06", 30, "2026-02-05"},
		{"across a year end", "2026-12-20", 30, "2027-01-19"},
		{"across February in a leap year", "2024-02-20", 10, "2024-03-01"},
		{"across February in a common year", "2026-02-20", 10, "2026-03-02"},
		{"zero days is the same day", "2026-01-06", 0, "2026-01-06"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			from, err := ParseDate(tc.from)
			if err != nil {
				t.Fatal(err)
			}
			if got := from.AddDays(tc.days).String(); got != tc.want {
				t.Fatalf("%s + %dd = %s, want %s", tc.from, tc.days, got, tc.want)
			}
		})
	}
}

func TestZeroDate(t *testing.T) {
	var d Date
	if !d.IsZero() {
		t.Fatal("the zero Date must report itself as zero")
	}
	if d.String() != "" {
		t.Fatalf("the zero Date renders as %q, want the empty string", d.String())
	}
	if !d.AddDays(30).IsZero() {
		t.Fatal("adding days to a date nobody set would invent one")
	}
}

func TestDateBefore(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"2026-01-06", "2026-01-07", true},
		{"2026-01-06", "2026-02-01", true},
		{"2026-01-06", "2027-01-01", true},
		{"2026-01-06", "2026-01-06", false},
		{"2026-01-07", "2026-01-06", false},
		{"2027-01-01", "2026-12-31", false},
	}
	for _, tc := range tests {
		a := mustDate(t, tc.a)
		b := mustDate(t, tc.b)
		if got := a.Before(b); got != tc.want {
			t.Errorf("%s before %s = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
