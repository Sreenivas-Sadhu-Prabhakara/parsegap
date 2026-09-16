package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Report.Text renders a report the way the command line prints it.
//
// It returns a string and opens nothing: the domain does no I/O, so the caller
// decides where the text goes, and the exact output a person reads in a
// terminal is covered by the tests in this package.
//
// The first line of every finding is deliberately in the shape editors and
// scripts already understand:
//
//	patterns.conf:7: pattern  PGP-PAT-NEVER-FIRED  pattern 3 compiled and won none of them
//
// so that a line can be clicked, grepped or cut on a colon without this app
// inventing a format of its own.
type TextOptions struct {
	// Verbose adds, under each finding, what the corpus says it means, what it
	// leaves open, and the text it points at.
	Verbose bool
	// ShowExpansion prints the expanded regular expression for every pattern,
	// which is long and is what somebody debugging a pattern actually wants.
	ShowExpansion bool
}

// Text renders the whole report.
func (r Report) Text(opts TextOptions) string {
	var b strings.Builder

	logName := orUnnamed(r.LogName)
	setName := orUnnamed(r.PatternSetName)

	if r.PatternSetTooLarge || r.LogTooLarge {
		fmt.Fprintf(&b, "%s: not read: %s\n", setName+" + "+logName, r.NeutralReason)
		b.WriteString("nothing was examined, so nothing here says the pattern set is any good\n")
		return b.String()
	}

	for _, f := range r.Findings {
		fmt.Fprintf(&b, "%s: %s  %s  %s\n", f.Where(), pad(f.Tier.Short(), 7), f.Code, f.Detail)
		if !opts.Verbose {
			continue
		}
		if f.Excerpt != "" {
			fmt.Fprintf(&b, "        | %s\n", f.Excerpt)
		}
		if f.Title != "" {
			fmt.Fprintf(&b, "        means:       %s\n", f.Title)
		}
		if f.LeavesOpen != "" {
			fmt.Fprintf(&b, "        leaves open: %s\n", f.LeavesOpen)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "%s: %s over %s, from %s\n",
		logName,
		plural(r.Count(), "finding", "findings"),
		plural(r.LineCount, "line", "lines"),
		plural(r.RulesConsidered, "active rule", "active rules"))

	if r.Count() > 0 {
		b.WriteString("  " + r.TierSummary() + "\n")
	}
	if r.Truncated {
		fmt.Fprintf(&b, "  the list stops at %d findings, which is where the setting is; there are more\n", r.TruncatedAt)
	}

	if !r.OK {
		fmt.Fprintf(&b, "  no coverage figure: %s\n", r.NeutralReason)
	} else if !r.Modelled {
		b.WriteString("  no coverage figure: this configuration is not an ordered, first-match-wins\n" +
			"  pattern set, so a percentage of it would not describe your pipeline\n")
	} else if r.CoverageBp == ShareUnknown {
		fmt.Fprintf(&b, "  no coverage figure: %s\n", r.CoverageUnknownReason())
	} else {
		fmt.Fprintf(&b, "  coverage: %s\n            = %d ÷ %d  (%s ÷ %s)\n",
			r.CoveragePercent(), r.Matched, r.Answered(), r.CoverageNumerator, r.CoverageDenominator)
		if r.PartialSet {
			fmt.Fprintf(&b, "            %d of the %d patterns did not compile, so this is not the\n"+
				"            coverage the whole set would give\n",
				len(r.Entries)-r.CompiledEntryCount, len(r.Entries))
		}
		if r.Abandoned > 0 {
			fmt.Fprintf(&b, "            %d of the %d lines examined ran past the match budget and are\n"+
				"            not in this figure: a stopped attempt says nothing about whether\n"+
				"            the line would have matched\n",
				r.Abandoned, r.Examined)
		}
	}

	fmt.Fprintf(&b, "  lines:    %d matched, %d unmatched, %d abandoned on budget, %d never examined\n",
		r.Matched, r.Unmatched, r.Abandoned, r.NotExamined)
	fmt.Fprintf(&b, "  patterns: %d in the set, %d compiled, %d fired, %d did not compile\n",
		len(r.Entries), r.CompiledEntryCount, r.FiredEntryCount, len(r.Entries)-r.CompiledEntryCount)
	fmt.Fprintf(&b, "  library:  %s, %s reached out of %s shipped\n",
		r.Library, plural(r.PatternsUsed, "name", "names"), plural(r.PatternsConsidered, "active pattern", "active patterns"))

	if len(r.Clusters) > 0 {
		b.WriteString("  fall-through shapes, most common first:\n")
		for _, c := range r.Clusters {
			fmt.Fprintf(&b, "    %6d  %s\n", c.Count, c.Shape)
			for _, e := range c.Exemplars {
				fmt.Fprintf(&b, "            %s:%d: %s\n", logName, e.Line, e.Text)
			}
		}
		if r.ClustersOmitted > 0 {
			fmt.Fprintf(&b, "    and %s more, covering %s, not listed because the setting stops here\n",
				plural(r.ClustersOmitted, "shape", "shapes"),
				plural(r.ClusterLinesOmitted, "line", "lines"))
		}
	}

	if opts.ShowExpansion {
		b.WriteString("  what each pattern expanded to:\n")
		for _, e := range r.Entries {
			fmt.Fprintf(&b, "    %d. %s:%d  %s\n", e.Index, setName, e.Line, string(e.Status))
			fmt.Fprintf(&b, "       %s\n", e.Expression)
			if e.RegexSource != "" {
				fmt.Fprintf(&b, "       -> %s\n", e.RegexSource)
			}
			if e.Reason != "" {
				fmt.Fprintf(&b, "       !  %s\n", e.Reason)
			}
		}
	}

	b.WriteString("  " + wrapNote(r.EngineNote, "  ") + "\n")
	return b.String()
}

// wrapNote breaks the engine note onto lines a terminal can hold, keeping words
// whole.
func wrapNote(note, indent string) string {
	const width = 76
	words := strings.Fields(note)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
			continue
		}
		if len(cur)+1+len(w) > width {
			lines = append(lines, cur)
			cur = w
			continue
		}
		cur += " " + w
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return strings.Join(lines, "\n"+indent)
}

// ByCode counts the findings per code, most first, then by code. It is what the
// interface's summary column shows.
func (r Report) ByCode() []CodeCount {
	counts := map[string]int{}
	for _, f := range r.Findings {
		counts[f.Code]++
	}
	out := make([]CodeCount, 0, len(counts))
	for code, n := range counts {
		out = append(out, CodeCount{Code: code, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// CodeCount is one row of Report.ByCode.
type CodeCount struct {
	Code  string
	Count int
}

func pad(s string, width int) string {
	for len(s) < width {
		s += " "
	}
	return s
}

func orUnnamed(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(unnamed)"
	}
	return s
}
