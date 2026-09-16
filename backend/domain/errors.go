package domain

import (
	"errors"
	"sort"
	"strings"
)

// ErrNotFound is returned by a Store when the requested row does not exist for
// the given profile. A row belonging to another profile is not found, not
// forbidden: the caller must not be able to tell the two apart.
var ErrNotFound = errors.New("not found")

// ErrDuplicate is returned by a Store when a write would collide with an
// existing row on a natural key.
var ErrDuplicate = errors.New("already exists")

// FieldErrors maps an input field name to a human-readable reason it was
// rejected. It is the body of every 400 this app returns.
type FieldErrors map[string]string

// Add records a reason for a field. The first reason recorded for a field wins,
// so a later, vaguer check cannot mask a specific one.
func (e FieldErrors) Add(field, msg string) {
	if _, seen := e[field]; !seen {
		e[field] = msg
	}
}

// OK reports whether nothing was rejected.
func (e FieldErrors) OK() bool { return len(e) == 0 }

// Err returns e as an error, or nil when nothing was rejected. Returning the
// map directly would produce a non-nil error holding an empty map.
func (e FieldErrors) Err() error {
	if e.OK() {
		return nil
	}
	return e
}

// Error renders the rejections in a stable order.
func (e FieldErrors) Error() string {
	fields := make([]string, 0, len(e))
	for f := range e {
		fields = append(fields, f)
	}
	sort.Strings(fields)

	var b strings.Builder
	for i, f := range fields {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(f)
		b.WriteString(": ")
		b.WriteString(e[f])
	}
	return b.String()
}
