package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sqlitedriver "modernc.org/sqlite"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// SQLite implements domain.Store on top of database/sql and modernc.org/sqlite.
//
// modernc.org/sqlite is a pure-Go translation of SQLite, so nothing here needs
// cgo and the shipped product is one static binary and one file. The database is
// that file: there is no server to install, no port to open and no password to
// keep.
//
// Four rules hold across every statement in this file:
//
//   - Every value is bound as a ? placeholder. No SQL is built by concatenating
//     or formatting a value in, and no identifier comes from input. (SQLite's
//     positional placeholder is ?, not $1; that is the only thing this file
//     borrows from the driver's dialect.)
//   - Every statement filters on profile_id, and every write to a
//     provenance-bearing table sets source = 'user' explicitly in the same
//     statement. The flip is permanent: nothing here ever writes 'seed'. That is
//     what makes the reference seed safe to re-apply on every start.
//   - A date crosses this boundary as the strict YYYY-MM-DD text the domain
//     already parses and prints. SQLite has no date type, so the column is TEXT
//     with a GLOB shape check, and the semantic rule (a month is 01 to 12) is
//     domain.NewDate's, where it can be answered with a 400 rather than a 500.
//   - A timestamp is TEXT in ISO-8601 UTC to the second, written by the Go side
//     or by the column default, and read back through time.Parse.
type SQLite struct {
	db *sql.DB
}

// timestampLayout is the one accepted form for a stored timestamp: ISO-8601,
// UTC, to the second. db/migrations spells the same shape as a GLOB check, and
// db/migrations' column defaults produce it with strftime.
const timestampLayout = "2006-01-02T15:04:05Z"

// nowTimestamp is what every write stores in an updated_at column.
func nowTimestamp() string { return time.Now().UTC().Format(timestampLayout) }

// parseTimestamp reads a stored timestamp back. A column that does not hold the
// shape is an error rather than a zero time: a silently zeroed timestamp is a
// wrong figure presented as a fact.
func parseTimestamp(s string) (time.Time, error) {
	t, err := time.Parse(timestampLayout, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("timestamp %q is not %s: %w", s, timestampLayout, err)
	}
	return t, nil
}

// DSN builds the connection string for a database file.
//
// The three pragmas are not optional, and each one is a defect this stack has
// already paid for somewhere:
//
//   - busy_timeout: a lock that is held is waited for rather than reported as a
//     failure straight away. It is set FIRST, before the other two, because the
//     pragmas are applied in the order they appear and setting journal_mode
//     itself takes a lock: with busy_timeout last, two processes opening the
//     same fresh file race on the WAL conversion and one of them fails its very
//     first ping with SQLITE_BUSY.
//   - foreign_keys(1): SQLite enforces no foreign key at all unless the
//     connection asks it to, and the default is OFF. Without this the composite
//     tenancy keys in db/migrations are decoration.
//   - journal_mode(WAL): a reader does not block the writer, so the interface
//     can read while a save is in flight. WAL is a property of the file, so it
//     survives the connection that set it.
//
// _txlock=immediate makes every explicit transaction begin as BEGIN IMMEDIATE,
// which takes the database's write lock at BEGIN rather than at the first
// write. That is what lets backend/store/migrate.go read the ledger and apply a
// migration as one atomic unit: a second process starting against the same
// fresh file waits for the first to commit and then reads a ledger that already
// names the migration, instead of deciding to apply it too and dying on the
// ledger's UNIQUE constraint. Every transaction this package opens is a write
// transaction, so nothing pays for the stricter lock.
func DSN(path string) string {
	return "file:" + path +
		"?_txlock=immediate" +
		"&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
}

// Open creates the database file's directory if it is missing, connects,
// verifies the connection and returns the store. It does not migrate or seed;
// the caller does that, in that order, so the sequence is visible at the call
// site.
func Open(ctx context.Context, path string) (*SQLite, error) {
	if path == "" {
		return nil, errors.New("no database path")
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	db, err := sql.Open("sqlite", DSN(path))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// One connection, deliberately.
	//
	// This is a single-user local app with one writer, and SQLite takes a
	// database-wide write lock. A pool of connections here does not buy
	// concurrency, it buys SQLITE_BUSY: two pooled connections that both want to
	// write race for the same lock and one of them loses. Serialising at the
	// pool is the cheap, correct answer, and it also means the per-connection
	// pragmas above are set once and stay set.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := pingWithRetry(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping %s: %w", path, err)
	}
	return &SQLite{db: db}, nil
}

// openBusyRetryFor is how long Open waits out a database another process is
// still setting up. It matches the busy_timeout in DSN, so the two ways of
// waiting for a lock give up after the same interval.
const openBusyRetryFor = 5 * time.Second

// pingWithRetry pings, and retries while the answer is SQLITE_BUSY.
//
// The retry is not belt-and-braces over the busy_timeout in DSN; it covers a
// case that pragma provably cannot. The first connection to a brand-new file
// runs PRAGMA journal_mode(WAL), which converts the file and needs the
// database's exclusive lock, and SQLite answers that one SQLITE_BUSY straight
// away instead of invoking the busy handler. So two processes started together
// against a path that does not exist yet -- `find . -name '*.ics' | xargs -P4
// -n1 <app>`, or a second instance starting while the first is coming up --
// could have one of them fail its very first ping in a couple of milliseconds
// with a driver error, on a database that was about to be perfectly usable.
// Measured before this retry: 5 first-run failures in 100 concurrent
// invocations against a fresh file.
//
// A ping that fails for any other reason is returned at once: a missing
// directory or a corrupt file is not something waiting fixes.
func pingWithRetry(ctx context.Context, db *sql.DB) error {
	deadline := time.Now().Add(openBusyRetryFor)
	delay := 2 * time.Millisecond
	for {
		err := db.PingContext(ctx)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		if delay < 100*time.Millisecond {
			delay *= 2
		}
	}
}

// isBusy reports whether err is SQLITE_BUSY in any of its extended forms. The
// extended codes are the primary code in the low byte plus a reason in the high
// bits, so the low byte is what identifies the family.
func isBusy(err error) bool {
	var sqlErr *sqlitedriver.Error
	if !errors.As(err, &sqlErr) {
		return false
	}
	return sqlErr.Code()&0xff == sqliteBusy
}

// sqliteBusy is SQLITE_BUSY, the primary result code for "the database file is
// locked by another connection".
const sqliteBusy = 5

// New wraps an existing handle. Tests use it; the server uses Open.
func New(db *sql.DB) *SQLite { return &SQLite{db: db} }

// DB exposes the handle for the migration and seed runners.
func (s *SQLite) DB() *sql.DB { return s.db }

// Close releases the handle.
func (s *SQLite) Close() error { return s.db.Close() }

// Version returns the SQLite library version the binary was built against.
//
// It is not decoration: the reference seed's merge rule is written as
// ON CONFLICT ... DO UPDATE ... WHERE, which arrived in SQLite 3.24.0, and the
// RETURNING clauses in this file arrived in 3.35.0. On a library older than that
// the seed would not parse, so the server prints what it actually got.
func (s *SQLite) Version(ctx context.Context) (string, error) {
	var v string
	if err := s.db.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&v); err != nil {
		return "", fmt.Errorf("read sqlite_version: %w", err)
	}
	return v, nil
}

// Compile-time proof that the SQLite implementation satisfies the interface the
// domain declared. This is the only place the two meet.
var _ domain.Store = (*SQLite)(nil)

// maxListLimit caps any list query, so a client cannot ask for the whole table.
const maxListLimit = 500

// --- the pattern library ----------------------------------------------------

const patternColumns = `id, library, name, definition, citation, active, source, updated_at`

// ListPatterns returns a page of the library, ordered by library then name.
//
// The search term is bound as a parameter and wrapped in per-cent signs on the
// Go side; no part of any statement in this file is built by formatting a value
// into it.
func (s *SQLite) ListPatterns(ctx context.Context, profileID int64, q domain.PatternQuery) ([]domain.GrokPattern, error) {
	q = q.Normalised()
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+patternColumns+`
		  FROM grok_pattern
		 WHERE profile_id = ?
		   AND (? = '' OR library = ?)
		   AND (? = '' OR name LIKE ? ESCAPE '\')
		   AND (active = 1 OR ? = 1)
		 ORDER BY library, name
		 LIMIT ? OFFSET ?`,
		profileID, q.Library, q.Library,
		q.Search, likeTerm(q.Search),
		q.IncludeRetired, q.Limit, q.Offset)
	if err != nil {
		return nil, fmt.Errorf("list patterns: %w", err)
	}
	defer rows.Close()

	out := []domain.GrokPattern{}
	for rows.Next() {
		p, err := scanPattern(rows)
		if err != nil {
			return nil, fmt.Errorf("list patterns: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list patterns: %w", err)
	}
	return out, nil
}

// CountPatterns is ListPatterns' WHERE clause without its page, so a screen can
// say what it is showing a page of.
func (s *SQLite) CountPatterns(ctx context.Context, profileID int64, q domain.PatternQuery) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT count(*)
		  FROM grok_pattern
		 WHERE profile_id = ?
		   AND (? = '' OR library = ?)
		   AND (? = '' OR name LIKE ? ESCAPE '\')
		   AND (active = 1 OR ? = 1)`,
		profileID, q.Library, q.Library,
		q.Search, likeTerm(q.Search), q.IncludeRetired).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count patterns: %w", err)
	}
	return n, nil
}

// likeTerm turns a search term into a LIKE pattern, escaping the three
// characters LIKE treats specially so that a search for "a_b" does not also
// match "axb".
func likeTerm(term string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(term) + "%"
}

// GetPattern returns one row of the library, retired or not.
func (s *SQLite) GetPattern(ctx context.Context, profileID int64, library, name string) (domain.GrokPattern, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+patternColumns+`
		  FROM grok_pattern
		 WHERE profile_id = ? AND library = ? AND name = ?`, profileID, library, name)
	p, err := scanPattern(row)
	if err != nil {
		return domain.GrokPattern{}, wrapNotFound("get pattern", err)
	}
	return p, nil
}

// UpdatePattern replaces a definition and marks the row as the user's,
// permanently. Nothing in this file ever writes source = 'seed'.
func (s *SQLite) UpdatePattern(ctx context.Context, profileID int64, library, name string, in domain.GrokPatternUpdate) (domain.GrokPattern, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE grok_pattern
		   SET definition = ?,
		       citation   = ?,
		       source     = 'user',
		       updated_at = ?
		 WHERE profile_id = ? AND library = ? AND name = ?
		RETURNING `+patternColumns,
		in.Definition, in.Citation, nowTimestamp(), profileID, library, name)
	p, err := scanPattern(row)
	if err != nil {
		return domain.GrokPattern{}, wrapNotFound("update pattern", err)
	}
	return p, nil
}

// SetPatternActive retires or restores one pattern.
//
// Retiring is how a pattern is taken out of use. Deleting the row would only
// invite the next reference seed to put it back, and would take the definition
// with it -- an expression that names a retired pattern is told that, which is a
// more useful answer than being told the name does not exist.
func (s *SQLite) SetPatternActive(ctx context.Context, profileID int64, library, name string, active bool) (domain.GrokPattern, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE grok_pattern
		   SET active     = ?,
		       source     = 'user',
		       updated_at = ?
		 WHERE profile_id = ? AND library = ? AND name = ?
		RETURNING `+patternColumns,
		active, nowTimestamp(), profileID, library, name)
	p, err := scanPattern(row)
	if err != nil {
		return domain.GrokPattern{}, wrapNotFound("set pattern active", err)
	}
	return p, nil
}

// ListLibraryNames says which libraries the corpus holds and how much of each
// one the reader has made their own.
func (s *SQLite) ListLibraryNames(ctx context.Context, profileID int64) ([]domain.LibrarySummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT library,
		       count(*),
		       sum(CASE WHEN active = 1 THEN 1 ELSE 0 END),
		       sum(CASE WHEN source = 'user' THEN 1 ELSE 0 END)
		  FROM grok_pattern
		 WHERE profile_id = ?
		 GROUP BY library
		 ORDER BY library`, profileID)
	if err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	defer rows.Close()

	out := []domain.LibrarySummary{}
	for rows.Next() {
		var l domain.LibrarySummary
		if err := rows.Scan(&l.Name, &l.Total, &l.Active, &l.EditedByYou); err != nil {
			return nil, fmt.Errorf("list libraries: %w", err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list libraries: %w", err)
	}
	return out, nil
}

// --- what the app is allowed to say -----------------------------------------

const ruleColumns = `id, code, title, tier, leaves_open, active, source, updated_at`

// ListRules returns the finding corpus, ordered by code.
func (s *SQLite) ListRules(ctx context.Context, profileID int64, includeRetired bool) ([]domain.FindingRule, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+ruleColumns+`
		  FROM finding_rule
		 WHERE profile_id = ?
		   AND (active = 1 OR ? = 1)
		 ORDER BY code`, profileID, includeRetired)
	if err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	defer rows.Close()

	out := []domain.FindingRule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, fmt.Errorf("list rules: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list rules: %w", err)
	}
	return out, nil
}

// GetRule returns one rule by code.
func (s *SQLite) GetRule(ctx context.Context, profileID int64, code string) (domain.FindingRule, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+ruleColumns+`
		  FROM finding_rule
		 WHERE profile_id = ? AND code = ?`, profileID, code)
	r, err := scanRule(row)
	if err != nil {
		return domain.FindingRule{}, wrapNotFound("get rule", err)
	}
	return r, nil
}

// UpdateRule replaces the editable fields of one rule.
func (s *SQLite) UpdateRule(ctx context.Context, profileID int64, code string, in domain.FindingRuleUpdate) (domain.FindingRule, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE finding_rule
		   SET title       = ?,
		       tier        = ?,
		       leaves_open = ?,
		       source      = 'user',
		       updated_at  = ?
		 WHERE profile_id = ? AND code = ?
		RETURNING `+ruleColumns,
		in.Title, int64(in.Tier), in.LeavesOpen, nowTimestamp(), profileID, code)
	r, err := scanRule(row)
	if err != nil {
		return domain.FindingRule{}, wrapNotFound("update rule", err)
	}
	return r, nil
}

// SetRuleActive retires or restores one rule.
func (s *SQLite) SetRuleActive(ctx context.Context, profileID int64, code string, active bool) (domain.FindingRule, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE finding_rule
		   SET active     = ?,
		       source     = 'user',
		       updated_at = ?
		 WHERE profile_id = ? AND code = ?
		RETURNING `+ruleColumns,
		active, nowTimestamp(), profileID, code)
	r, err := scanRule(row)
	if err != nil {
		return domain.FindingRule{}, wrapNotFound("set rule active", err)
	}
	return r, nil
}

// --- the budgets and caps ---------------------------------------------------

const settingColumns = `id, setting_key, label, unit, value_int, source, updated_at`

// ListSettings returns the run settings, ordered by key.
func (s *SQLite) ListSettings(ctx context.Context, profileID int64) ([]domain.RunSetting, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+settingColumns+`
		  FROM run_setting
		 WHERE profile_id = ?
		 ORDER BY setting_key`, profileID)
	if err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	defer rows.Close()

	out := []domain.RunSetting{}
	for rows.Next() {
		st, err := scanSetting(rows)
		if err != nil {
			return nil, fmt.Errorf("list settings: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	return out, nil
}

// UpdateSetting replaces one setting's value.
func (s *SQLite) UpdateSetting(ctx context.Context, profileID int64, key string, valueInt int64) (domain.RunSetting, error) {
	row := s.db.QueryRowContext(ctx, `
		UPDATE run_setting
		   SET value_int  = ?,
		       source     = 'user',
		       updated_at = ?
		 WHERE profile_id = ? AND setting_key = ?
		RETURNING `+settingColumns,
		valueInt, nowTimestamp(), profileID, key)
	st, err := scanSetting(row)
	if err != nil {
		return domain.RunSetting{}, wrapNotFound("update setting", err)
	}
	return st, nil
}

// --- saved runs -------------------------------------------------------------

const runColumns = `id, reference, title, pattern_set_name, log_name, run_date, library, engine,
	                pattern_set_text, log_text, modelled, line_count, examined_count, matched_count,
	                unmatched_count, timed_out_count, not_examined_count, entry_count, compiled_count,
	                fired_count, coverage_bp, finding_count, source, created_at`

// listRunColumns is runColumns with the two texts replaced by empty strings. A
// listing of fifty runs must not carry fifty log files with it.
const listRunColumns = `id, reference, title, pattern_set_name, log_name, run_date, library, engine,
	                    '', '', modelled, line_count, examined_count, matched_count,
	                    unmatched_count, timed_out_count, not_examined_count, entry_count, compiled_count,
	                    fired_count, coverage_bp, finding_count, source, created_at`

// ListRuns returns saved runs, newest first, without their inputs or findings.
func (s *SQLite) ListRuns(ctx context.Context, profileID int64, limit int) ([]domain.Run, error) {
	if limit <= 0 || limit > maxListLimit {
		limit = maxListLimit
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+listRunColumns+`
		  FROM run_report
		 WHERE profile_id = ?
		 ORDER BY run_date DESC, id DESC
		 LIMIT ?`, profileID, limit)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	out := []domain.Run{}
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, fmt.Errorf("list runs: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	return out, nil
}

// GetRun returns one saved run with both inputs and every finding.
func (s *SQLite) GetRun(ctx context.Context, profileID int64, id int64) (domain.Run, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+runColumns+`
		  FROM run_report
		 WHERE profile_id = ? AND id = ?`, profileID, id)
	r, err := scanRun(row)
	if err != nil {
		return domain.Run{}, wrapNotFound("get run", err)
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT rule_code, tier, location_kind, location_name, location_line, entry_index,
		       detail, excerpt, rule_title, leaves_open
		  FROM run_finding
		 WHERE profile_id = ? AND run_id = ?
		 ORDER BY finding_no`, profileID, id)
	if err != nil {
		return domain.Run{}, fmt.Errorf("get run findings: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var f domain.Finding
		var tier int64
		if err := rows.Scan(&f.Code, &tier, &f.LocationKind, &f.LocationName, &f.LocationLine,
			&f.EntryIndex, &f.Detail, &f.Excerpt, &f.Title, &f.LeavesOpen); err != nil {
			return domain.Run{}, fmt.Errorf("get run findings: %w", err)
		}
		f.Tier = domain.Tier(tier)
		r.Findings = append(r.Findings, f)
	}
	if err := rows.Err(); err != nil {
		return domain.Run{}, fmt.Errorf("get run findings: %w", err)
	}
	return r, nil
}

// CreateRun saves a report with the findings it was produced with.
//
// Two reports are refused rather than stored. One made from a file that was
// never read says nothing about that file, and one that stops at the findings
// cap is not the whole list; keeping either would put a figure in the history
// that nobody could re-derive from the bytes stored beside it.
func (s *SQLite) CreateRun(ctx context.Context, profileID int64, in domain.RunInput, report domain.Report) (domain.Run, error) {
	if report.LogTooLarge || report.PatternSetTooLarge {
		return domain.Run{}, errors.New("refusing to save a report of a file that was never read")
	}
	if report.Truncated {
		return domain.Run{}, fmt.Errorf("refusing to save a report that stops at %d findings: it is not the whole list", report.TruncatedAt)
	}

	var coverage any
	if report.CoverageBp != domain.ShareUnknown {
		coverage = int64(report.CoverageBp)
	}

	var saved domain.Run
	err := withTx(ctx, s.db, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `
			INSERT INTO run_report (profile_id, reference, title, pattern_set_name, log_name, run_date,
			                        library, engine, pattern_set_text, log_text, modelled,
			                        line_count, examined_count, matched_count, unmatched_count,
			                        timed_out_count, not_examined_count, entry_count, compiled_count,
			                        fired_count, coverage_bp, finding_count, source)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'user')
			RETURNING `+runColumns,
			profileID, in.Reference, in.Title, in.PatternSetName, in.LogName, in.RunDate.String(),
			in.Library, report.Engine, in.PatternSetText, in.LogText, report.Modelled,
			report.LineCount, report.Examined, report.Matched, report.Unmatched,
			report.Abandoned, report.NotExamined, len(report.Entries), report.CompiledEntryCount,
			report.FiredEntryCount, coverage, len(report.Findings))
		r, err := scanRun(row)
		if err != nil {
			return err
		}

		for i, f := range report.Findings {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO run_finding (profile_id, run_id, finding_no, rule_code, tier,
				                         location_kind, location_name, location_line, entry_index,
				                         detail, excerpt, rule_title, leaves_open)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				profileID, r.ID, i+1, f.Code, int64(f.Tier),
				f.LocationKind, f.LocationName, f.LocationLine, f.EntryIndex,
				f.Detail, f.Excerpt, f.Title, f.LeavesOpen); err != nil {
				return err
			}
			r.Findings = append(r.Findings, f)
		}

		saved = r
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Run{}, fmt.Errorf("save run %q: %w", in.Reference, domain.ErrDuplicate)
		}
		return domain.Run{}, fmt.Errorf("save run: %w", err)
	}
	return saved, nil
}

// --- scanning ---------------------------------------------------------------

func scanPattern(row rowScanner) (domain.GrokPattern, error) {
	var p domain.GrokPattern
	var source, updatedAt string
	if err := row.Scan(&p.ID, &p.Library, &p.Name, &p.Definition, &p.Citation,
		&p.Active, &source, &updatedAt); err != nil {
		return domain.GrokPattern{}, err
	}
	if err := setProvenance(&p.Source, &p.UpdatedAt, source, updatedAt); err != nil {
		return domain.GrokPattern{}, err
	}
	return p, nil
}

func scanRule(row rowScanner) (domain.FindingRule, error) {
	var r domain.FindingRule
	var tier int64
	var source, updatedAt string
	if err := row.Scan(&r.ID, &r.Code, &r.Title, &tier, &r.LeavesOpen,
		&r.Active, &source, &updatedAt); err != nil {
		return domain.FindingRule{}, err
	}
	r.Tier = domain.Tier(tier)
	if err := setProvenance(&r.Source, &r.UpdatedAt, source, updatedAt); err != nil {
		return domain.FindingRule{}, err
	}
	return r, nil
}

func scanSetting(row rowScanner) (domain.RunSetting, error) {
	var st domain.RunSetting
	var source, updatedAt string
	if err := row.Scan(&st.ID, &st.Key, &st.Label, &st.Unit, &st.ValueInt,
		&source, &updatedAt); err != nil {
		return domain.RunSetting{}, err
	}
	if err := setProvenance(&st.Source, &st.UpdatedAt, source, updatedAt); err != nil {
		return domain.RunSetting{}, err
	}
	return st, nil
}

func scanRun(row rowScanner) (domain.Run, error) {
	var r domain.Run
	var runDate, source, createdAt string
	var coverage sql.NullInt64
	if err := row.Scan(&r.ID, &r.Reference, &r.Title, &r.PatternSetName, &r.LogName, &runDate,
		&r.Library, &r.Engine, &r.PatternSetText, &r.LogText, &r.Modelled,
		&r.LineCount, &r.Examined, &r.Matched, &r.Unmatched, &r.Abandoned, &r.NotExamined,
		&r.EntryCount, &r.Compiled, &r.Fired, &coverage, &r.FindingCount,
		&source, &createdAt); err != nil {
		return domain.Run{}, err
	}
	d, err := domain.ParseDate(runDate)
	if err != nil {
		return domain.Run{}, fmt.Errorf("stored run date: %w", err)
	}
	r.RunDate = d
	if coverage.Valid {
		bp := int(coverage.Int64)
		r.CoverageBp = &bp
	}
	if err := setProvenance(&r.Source, &r.CreatedAt, source, createdAt); err != nil {
		return domain.Run{}, err
	}
	return r, nil
}

// setProvenance reads the two columns every row carries. A source column
// holding anything other than the two permitted values is an error rather than
// a silent default: a row whose provenance nobody can read is a row the
// reference seed might overwrite.
func setProvenance(dst *domain.Source, when *time.Time, source, timestamp string) error {
	s := domain.Source(source)
	if !s.Valid() {
		return fmt.Errorf("stored source %q is neither 'seed' nor 'user'", source)
	}
	*dst = s
	t, err := parseTimestamp(timestamp)
	if err != nil {
		return err
	}
	*when = t
	return nil
}

// withTx runs fn inside one transaction and rolls back on any error or panic.
//
// database/sql has no BeginFunc, so this is it: a few lines, in one place, so no
// call site has to remember the rollback.
func withTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
				err = fmt.Errorf("rollback after panic: %w", rbErr)
			}
			panic(p)
		}
	}()
	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func wrapNotFound(op string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", op, domain.ErrNotFound)
	}
	return fmt.Errorf("%s: %w", op, err)
}

func isUniqueViolation(err error) bool {
	var sqlErr *sqlitedriver.Error
	if !errors.As(err, &sqlErr) {
		return false
	}
	code := sqlErr.Code()
	return code == sqliteConstraintUnique || code == sqliteConstraintPrimaryKey
}

const (
	sqliteConstraintUnique     = 2067
	sqliteConstraintPrimaryKey = 1555
)
