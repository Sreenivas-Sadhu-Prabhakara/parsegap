package domain

import "testing"

func TestNormaliseShape(t *testing.T) {
	tests := []struct {
		name string
		in   string
		max  int
		want string
	}{
		{
			name: "digits collapse, so an address and a timestamp group",
			in:   `10.0.0.7 - - [16/Sep/2026:10:00:01 +0000] "GET /a HTTP/1.1" 200 4096`,
			max:  160,
			want: `#.#.#.# - - [#/Sep/#:#:#:# +#] "…" # #`,
		},
		{
			name: "a different address of the same shape normalises the same way",
			in:   `192.168.44.201 - - [16/Sep/2026:11:31:59 +0000] "POST /b HTTP/1.1" 500 12`,
			max:  160,
			want: `#.#.#.# - - [#/Sep/#:#:#:# +#] "…" # #`,
		},
		{
			name: "runs of whitespace become one space and the ends are trimmed",
			in:   "  a\t\tb   c  ",
			max:  160,
			want: "a b c",
		},
		{
			name: "an unclosed quote says where it stopped rather than swallowing the line",
			in:   `abc "def`,
			max:  160,
			want: `abc "…`,
		},
		{
			name: "the shape is cut at the setting, and the cut is marked",
			in:   "abcdefghij",
			max:  4,
			want: "abcd…",
		},
		{
			name: "an empty line has an empty shape",
			in:   "",
			max:  160,
			want: "",
		},
		{
			name: "a zero setting falls back to the shipped default rather than erasing the line",
			in:   "abc",
			max:  0,
			want: "abc",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormaliseShape(tc.in, tc.max); got != tc.want {
				t.Errorf("NormaliseShape(%q, %d)\n got %q\nwant %q", tc.in, tc.max, got, tc.want)
			}
		})
	}
}

func TestClusterBuilderOrdersByCountThenShape(t *testing.T) {
	s := DefaultRunSettings()
	s.ClusterExemplars = 2
	b := newClusterBuilder(s)
	b.add(1, "alpha 1")
	b.add(2, "beta 2")
	b.add(3, "alpha 3")
	b.add(4, "alpha 4")
	b.add(5, "beta 5")
	b.add(6, "gamma 6")

	got, omitted, omittedLines := b.clusters(0)
	if omitted != 0 || omittedLines != 0 {
		t.Fatalf("nothing should have been omitted: %d shapes, %d lines", omitted, omittedLines)
	}
	if len(got) != 3 {
		t.Fatalf("clusters = %d, want 3: %+v", len(got), got)
	}
	if got[0].Shape != "alpha #" || got[0].Count != 3 {
		t.Errorf("first cluster = %q x%d, want \"alpha #\" x3", got[0].Shape, got[0].Count)
	}
	if got[1].Shape != "beta #" || got[1].Count != 2 {
		t.Errorf("second cluster = %q x%d", got[1].Shape, got[1].Count)
	}
	if got[2].Shape != "gamma #" {
		t.Errorf("third cluster = %q", got[2].Shape)
	}
	if len(got[0].Exemplars) != 2 {
		t.Fatalf("exemplars = %d, want the 2 the setting allows", len(got[0].Exemplars))
	}
	if got[0].Exemplars[0].Line != 1 || got[0].Exemplars[1].Line != 3 {
		t.Errorf("exemplar lines = %d, %d; want 1, 3", got[0].Exemplars[0].Line, got[0].Exemplars[1].Line)
	}
	if got[0].FirstLine != 1 {
		t.Errorf("FirstLine = %d, want 1", got[0].FirstLine)
	}
}

func TestClusterBuilderCapReportsWhatItLeftOut(t *testing.T) {
	s := DefaultRunSettings()
	b := newClusterBuilder(s)
	b.add(1, "alpha 1")
	b.add(2, "alpha 2")
	b.add(3, "beta 3")
	b.add(4, "gamma 4")

	got, omitted, omittedLines := b.clusters(1)
	if len(got) != 1 {
		t.Fatalf("clusters = %d, want 1", len(got))
	}
	if omitted != 2 {
		t.Errorf("omitted shapes = %d, want 2", omitted)
	}
	if omittedLines != 2 {
		t.Errorf("omitted lines = %d, want 2", omittedLines)
	}
}

func TestSplitLines(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{name: "empty is no lines at all", in: "", want: nil},
		{name: "a trailing newline does not make an empty last line", in: "a\nb\n", want: []string{"a", "b"}},
		{name: "no trailing newline still counts the last line", in: "a\nb", want: []string{"a", "b"}},
		{name: "CRLF is one break, not two", in: "a\r\nb\r\n", want: []string{"a", "b"}},
		{name: "a bare CR is a break too", in: "a\rb", want: []string{"a", "b"}},
		{name: "an empty line in the middle is a line", in: "a\n\nb\n", want: []string{"a", "", "b"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertStrings(t, "lines", SplitLines(tc.in), tc.want)
		})
	}
}

func TestShareOfTruncatesDownwardsAndRefusesAZeroDenominator(t *testing.T) {
	tests := []struct {
		n, d, want int
	}{
		{n: 1, d: 3, want: 3333},   // 33.333...% truncates to 33.33%, never up
		{n: 2, d: 3, want: 6666},   // 66.666...% truncates to 66.66%, never up
		{n: 33, d: 40, want: 8250}, // exact
		{n: 40, d: 40, want: 10000},
		{n: 0, d: 40, want: 0},
		{n: 0, d: 0, want: ShareUnknown},
		{n: 5, d: 0, want: ShareUnknown},
		{n: 5, d: -1, want: ShareUnknown},
	}
	for _, tc := range tests {
		if got := ShareOf(tc.n, tc.d); got != tc.want {
			t.Errorf("ShareOf(%d, %d) = %d, want %d", tc.n, tc.d, got, tc.want)
		}
	}
}

func TestFormatBasisPointsRendersAnAbsenceAsAnAbsence(t *testing.T) {
	tests := []struct {
		bp   int
		want string
	}{
		{bp: 10000, want: "100.00%"},
		{bp: 8250, want: "82.50%"},
		{bp: 3333, want: "33.33%"},
		{bp: 0, want: "0.00%"},
		{bp: 5, want: "0.05%"},
		{bp: ShareUnknown, want: "—"},
	}
	for _, tc := range tests {
		if got := FormatBasisPoints(tc.bp); got != tc.want {
			t.Errorf("FormatBasisPoints(%d) = %q, want %q", tc.bp, got, tc.want)
		}
	}
}
