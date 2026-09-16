package domain

import (
	"sort"
	"strings"
)

// NormaliseShape reduces one log line to the shape it shares with the other
// lines like it.
//
// The whole value of a fall-through list is that forty thousand unmatched lines
// turn out to be six shapes. The reduction has to be explainable on paper,
// because a reader has to be able to look at a shape and know which lines
// produced it, so it is four rules and no more:
//
//  1. every run of decimal digits becomes #;
//  2. every double-quoted run becomes "…";
//  3. every run of whitespace becomes one space, and the ends are trimmed;
//  4. what is left is cut to maxChars characters, with … marking the cut.
//
// Nothing here tries to be clever about IP addresses, timestamps or paths. Rule
// 1 turns 10.0.0.7 into #.#.#.# and 2026-09-16T10:00:01 into #-#-#T#:#:# on its
// own, which is enough to group them and simple enough to predict.
//
// The cost is stated rather than hidden: two genuinely different messages that
// reduce to the same shape are counted together, and the finding says so.
func NormaliseShape(line string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = DefaultShapeChars
	}
	var b strings.Builder
	b.Grow(len(line))

	inQuote := false
	lastWasDigit := false
	lastWasSpace := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '"' {
				b.WriteString(`…"`)
				inQuote = false
			}
			continue
		}
		switch {
		case c == '"':
			b.WriteByte('"')
			inQuote = true
			lastWasDigit, lastWasSpace = false, false
		case c >= '0' && c <= '9':
			if !lastWasDigit {
				b.WriteByte('#')
			}
			lastWasDigit, lastWasSpace = true, false
		case c == ' ' || c == '\t' || c == '\v' || c == '\f' || c == '\r':
			if !lastWasSpace {
				b.WriteByte(' ')
			}
			lastWasDigit, lastWasSpace = false, true
		default:
			b.WriteByte(c)
			lastWasDigit, lastWasSpace = false, false
		}
	}
	if inQuote {
		// A quote that never closes: say so rather than swallow the rest of the
		// line, so the shape a reader sees still shows where it stopped.
		b.WriteString("…")
	}

	shape := strings.TrimSpace(b.String())
	return truncateRunes(shape, maxChars)
}

// truncateRunes cuts s to at most n runes, marking the cut. It counts runes
// rather than bytes so that a cut never lands in the middle of a character.
func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i] + "…"
		}
		count++
	}
	return s
}

// Cluster is one shape of unmatched line, with how many lines had it and a few
// of the real ones.
type Cluster struct {
	// Shape is the normalised form the lines share.
	Shape string
	// Count is how many unmatched lines reduced to it.
	Count int
	// Exemplars are real lines, with their real line numbers, so the reader can
	// go and look at one.
	Exemplars []Exemplar
	// FirstLine is the lowest line number in the cluster, and is what the
	// finding is anchored to.
	FirstLine int
}

// Exemplar is one real line of the user's log.
type Exemplar struct {
	Line int
	Text string
}

// clusterBuilder gathers unmatched lines into shapes as the run goes, keeping
// only as many exemplars per shape as the settings allow.
type clusterBuilder struct {
	maxExemplars int
	shapeChars   int
	excerptChars int
	byShape      map[string]*Cluster
	order        []string
}

func newClusterBuilder(s RunSettings) *clusterBuilder {
	return &clusterBuilder{
		maxExemplars: s.ClusterExemplars,
		shapeChars:   s.ShapeChars,
		excerptChars: s.ExcerptChars,
		byShape:      map[string]*Cluster{},
	}
}

func (c *clusterBuilder) add(lineNo int, text string) {
	shape := NormaliseShape(text, c.shapeChars)
	cl, ok := c.byShape[shape]
	if !ok {
		cl = &Cluster{Shape: shape, FirstLine: lineNo}
		c.byShape[shape] = cl
		c.order = append(c.order, shape)
	}
	cl.Count++
	if len(cl.Exemplars) < c.maxExemplars {
		cl.Exemplars = append(cl.Exemplars, Exemplar{
			Line: lineNo,
			Text: truncateRunes(text, c.excerptChars),
		})
	}
}

// clusters returns the shapes most-common first, then by shape so that two runs
// over the same log produce the same order, and how many shapes were left out
// by the cap.
func (c *clusterBuilder) clusters(max int) (out []Cluster, omitted int, omittedLines int) {
	all := make([]Cluster, 0, len(c.order))
	for _, shape := range c.order {
		all = append(all, *c.byShape[shape])
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Count != all[j].Count {
			return all[i].Count > all[j].Count
		}
		return all[i].Shape < all[j].Shape
	})
	if max > 0 && len(all) > max {
		for _, cl := range all[max:] {
			omittedLines += cl.Count
		}
		omitted = len(all) - max
		all = all[:max]
	}
	return all, omitted, omittedLines
}

// SplitLines breaks a log into its lines, keeping the line numbers a reader
// would count in an editor.
//
// Both terminators are accepted and neither is kept. A trailing terminator at
// the end of the file does not produce a final empty line, because no editor
// shows one.
func SplitLines(src string) []string {
	if src == "" {
		return nil
	}
	normalised := strings.ReplaceAll(src, "\r\n", "\n")
	normalised = strings.ReplaceAll(normalised, "\r", "\n")
	lines := strings.Split(normalised, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	return lines
}
