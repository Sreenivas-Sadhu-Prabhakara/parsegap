package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Expansion turns one grok expression into the regular expression an engine can
// compile, and says what it declares and what it could not resolve.
//
// Nothing here compiles anything. Expansion is pure string work over the
// corpus, which is why the browser demonstration can do exactly the same thing
// in Dart and be held to this by a parity test.
type Expansion struct {
	// Source is the expanded regular expression, with every %{NAME} replaced by
	// the definition it names.
	Source string
	// Fields is every capture the expression declares, in the order they appear.
	Fields []DeclaredField
	// UnknownNames are names the library does not carry, in the order they were
	// first met, deduplicated.
	UnknownNames []string
	// RetiredNames are names the library carries but which have been retired
	// here.
	RetiredNames []string
	// RecursiveNames are names that expand into themselves.
	RecursiveNames []string
	// UsedNames is every library name the expression reached, deduplicated and
	// sorted. It is what makes "this pattern set uses 41 of the 362 shipped
	// patterns" a countable statement.
	UsedNames []string
}

// Resolved reports whether the expansion produced a regular expression that is
// worth handing to an engine. It does not report whether that expression
// compiles: only an engine can say that.
func (e Expansion) Resolved() bool {
	return len(e.UnknownNames) == 0 && len(e.RetiredNames) == 0 && len(e.RecursiveNames) == 0
}

// DeclaredField is one capture a grok expression declares.
type DeclaredField struct {
	// Name is the field as the pattern set writes it, with ECS bracket paths
	// flattened: [source][ip] is reported as source.ip, because that is how the
	// same field is written everywhere else.
	Name string
	// Group is the name this app gave the capture group in the expression it
	// compiled. It is synthetic and sequential (g0, g1, ...) rather than derived
	// from Name, because two different field names can sanitise to the same
	// identifier and a shared group would silently attribute one field's value
	// to the other.
	Group string
	// Converter is the :int, :float, :long, :double or :boolean suffix, kept
	// because the pattern set said it and reported as such. This app never
	// applies it: it reports whether a value arrived, not what type it would
	// have become.
	Converter string
	// Ordinal is the 0-based order of appearance.
	Ordinal int
}

// knownConverters are the type suffixes Logstash's grok filter understands. A
// suffix that is not one of these is read as part of the field name rather than
// discarded, so nothing the pattern set wrote is thrown away silently.
var knownConverters = map[string]bool{
	"int": true, "long": true, "float": true, "double": true, "boolean": true,
}

// maxExpansionDepth bounds how deep a chain of names may go before the
// expansion gives up. The shipped library's deepest chain is a small fraction of
// this; the bound exists so that a corpus somebody has edited into a long chain
// ends in a finding rather than in a stack overflow.
const maxExpansionDepth = 60

// MaxExpressionChars is the longest single expression this app will expand. It
// is a round number, not a measurement.
const MaxExpressionChars = 20000

// Expand resolves every %{NAME} in expr against lib.
//
// Group renaming is not cosmetic. Grok field names carry dots and brackets,
// which no regular-expression engine accepts inside (?<...>), so every capture
// has to be renamed before anything can compile it. Renaming them to sequential
// synthetic names rather than to a sanitised form of the field name is what
// keeps two fields whose names sanitise alike -- a.b and a_b -- from being
// merged into one group.
func Expand(expr string, lib Library) Expansion {
	e := &expander{lib: lib}
	var b strings.Builder
	e.expandInto(&b, expr, map[string]bool{}, 0)

	out := Expansion{
		Source:         b.String(),
		Fields:         e.fields,
		UnknownNames:   e.unknown,
		RetiredNames:   e.retired,
		RecursiveNames: e.recursive,
	}
	out.UsedNames = make([]string, 0, len(e.used))
	for n := range e.used {
		out.UsedNames = append(out.UsedNames, n)
	}
	sort.Strings(out.UsedNames)
	return out
}

type expander struct {
	lib       Library
	fields    []DeclaredField
	unknown   []string
	retired   []string
	recursive []string
	used      map[string]bool
	seenU     map[string]bool
	seenR     map[string]bool
	seenC     map[string]bool
}

func (e *expander) note(list *[]string, seen *map[string]bool, name string) {
	if *seen == nil {
		*seen = map[string]bool{}
	}
	if (*seen)[name] {
		return
	}
	(*seen)[name] = true
	*list = append(*list, name)
}

// nextGroup allocates a synthetic group name for a field and records it.
func (e *expander) nextGroup(name, converter string) string {
	g := fmt.Sprintf("g%d", len(e.fields))
	e.fields = append(e.fields, DeclaredField{
		Name: name, Group: g, Converter: converter, Ordinal: len(e.fields),
	})
	return g
}

// expandInto walks one definition, writing the expanded form into b.
//
// Two things are rewritten as it goes: a %{NAME} reference, and a named group
// the definition wrote out itself. Everything else is copied through unchanged,
// including a lookbehind (?<= or (?<!, which begins with the same three
// characters as a named group and is not one.
func (e *expander) expandInto(b *strings.Builder, def string, stack map[string]bool, depth int) {
	if e.used == nil {
		e.used = map[string]bool{}
	}
	if depth > maxExpansionDepth {
		b.WriteString(def)
		return
	}
	for i := 0; i < len(def); {
		// An escaped character is copied out whole, so that a \% or a \( is
		// never read as the start of anything.
		if def[i] == '\\' && i+1 < len(def) {
			b.WriteString(def[i : i+2])
			i += 2
			continue
		}
		if strings.HasPrefix(def[i:], "%{") {
			end := strings.IndexByte(def[i+2:], '}')
			if end >= 0 {
				inner := def[i+2 : i+2+end]
				if name, field, converter, ok := splitReference(inner); ok {
					e.writeReference(b, name, field, converter, stack, depth)
					i += 2 + end + 1
					continue
				}
			}
			// Not a reference this app recognises: copy the two characters and
			// carry on, rather than swallowing them.
			b.WriteString("%{")
			i += 2
			continue
		}
		if name, width, ok := namedGroupAt(def, i); ok {
			b.WriteString("(?<")
			b.WriteString(e.nextGroup(flattenFieldName(name), ""))
			b.WriteString(">")
			i += width
			continue
		}
		b.WriteByte(def[i])
		i++
	}
}

func (e *expander) writeReference(b *strings.Builder, name, field, converter string, stack map[string]bool, depth int) {
	pattern, found := e.lib.Lookup(name)
	switch {
	case !found:
		e.note(&e.unknown, &e.seenU, name)
		// Nothing can stand in for a definition that is not there, so the
		// reference is written back as it was. The expression will not be run:
		// an unresolved name is a finding of its own, never a silent gap.
		b.WriteString("%{" + name + "}")
		return
	case !pattern.Active:
		e.note(&e.retired, &e.seenR, name)
		b.WriteString("%{" + name + "}")
		return
	case stack[name]:
		e.note(&e.recursive, &e.seenC, name)
		b.WriteString("%{" + name + "}")
		return
	}
	e.used[name] = true

	if field != "" {
		b.WriteString("(?<")
		b.WriteString(e.nextGroup(flattenFieldName(field), converter))
		b.WriteString(">")
	} else {
		b.WriteString("(?:")
	}
	stack[name] = true
	e.expandInto(b, pattern.Definition, stack, depth+1)
	delete(stack, name)
	b.WriteString(")")
}

// splitReference reads the inside of a %{ }.
//
// The accepted forms are NAME, NAME:field and NAME:field:converter. A third
// part that is not one of Logstash's converters is read as part of the field
// name, because dropping it would change which field the report is about.
func splitReference(inner string) (name, field, converter string, ok bool) {
	parts := strings.SplitN(inner, ":", 3)
	name = parts[0]
	if !ValidPatternName(name) {
		return "", "", "", false
	}
	if len(parts) == 1 {
		return name, "", "", true
	}
	field = parts[1]
	if len(parts) == 3 {
		if knownConverters[parts[2]] {
			converter = parts[2]
		} else {
			field = parts[1] + ":" + parts[2]
		}
	}
	if strings.TrimSpace(field) == "" {
		return name, "", "", true
	}
	return name, field, converter, true
}

// namedGroupAt reports whether a named capture group starts at def[i], and how
// wide its opening is.
//
// (?<name> is a group; (?<= and (?<! are lookbehind and are not. (?P<name> is
// the same group written the other way. Nothing else beginning with (? is
// touched, so an atomic group (?> and a non-capturing group (?: pass through
// exactly as written.
func namedGroupAt(def string, i int) (name string, width int, ok bool) {
	rest := def[i:]
	var open int
	switch {
	case strings.HasPrefix(rest, "(?P<"):
		open = 4
	case strings.HasPrefix(rest, "(?<"):
		open = 3
	default:
		return "", 0, false
	}
	if len(rest) <= open {
		return "", 0, false
	}
	if c := rest[open]; c == '=' || c == '!' {
		return "", 0, false
	}
	end := strings.IndexByte(rest[open:], '>')
	if end < 0 {
		return "", 0, false
	}
	return rest[open : open+end], open + end + 1, true
}

// flattenFieldName turns an ECS bracket path into the dotted form the rest of
// this app writes: [source][ip] becomes source.ip. A name that carries no
// brackets is returned unchanged, so process.name stays process.name.
func flattenFieldName(name string) string {
	if !strings.Contains(name, "[") {
		return name
	}
	parts := []string{}
	cur := strings.Builder{}
	for _, r := range name {
		switch r {
		case '[':
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		case ']':
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	if len(parts) == 0 {
		return name
	}
	return strings.Join(parts, ".")
}

// DuplicateFieldNames lists every field name a single expression declares more
// than once, sorted.
//
// It is reported because engines disagree about it. This app's engine accepts
// the duplicate and keeps every capture; others refuse the expression outright.
// A pattern set that relies on either behaviour is relying on something the
// pattern itself does not settle.
func DuplicateFieldNames(fields []DeclaredField) []string {
	counts := map[string]int{}
	for _, f := range fields {
		counts[f.Name]++
	}
	out := []string{}
	for name, n := range counts {
		if n > 1 {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
