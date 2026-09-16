package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dlclark/regexp2"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// Every test below makes its own database file in its own t.TempDir(), migrates
// it and seeds it with the real runners. There is nothing to install, nothing to
// start, and no test here can be skipped for want of a server.
func newStore(t *testing.T, mode SeedMode) *SQLite {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "parsegap.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})
	if _, err := Migrate(ctx, db.DB()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := Seed(ctx, db.DB(), mode); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return db
}

// --- the shipped corpus -----------------------------------------------------

// The measurement the engine choice rests on, re-taken on every run.
//
// A divergence list that is merely asserted rots the first time the engine or
// the library moves. This one cannot: every pattern in db/grok is expanded and
// handed to the engine, and the test fails if anything outside
// domain.KnownCompileDivergences stops compiling OR if anything inside it starts.
func TestTheWholeShippedLibraryCompilesExceptTheRecordedDivergences(t *testing.T) {
	all, _, err := ReadShippedLibraries()
	if err != nil {
		t.Fatalf("read the shipped libraries: %v", err)
	}
	if len(all) == 0 {
		t.Fatal("no patterns were read, so this test proves nothing")
	}

	libraries := map[string]domain.Library{}
	for _, name := range []string{domain.LibraryECSv1, domain.LibraryLegacy} {
		lib, libErr := ShippedLibrary(name)
		if libErr != nil {
			t.Fatalf("build %s: %v", name, libErr)
		}
		if lib.Len() == 0 {
			t.Fatalf("the %s library came back empty", name)
		}
		libraries[name] = lib
	}

	failed := map[string]string{}
	compiled := 0
	for _, p := range all {
		lib := libraries[p.Library]
		key := p.Library + "/" + p.Name
		exp := domain.Expand("%{"+p.Name+"}", lib)
		if !exp.Resolved() {
			failed[key] = fmt.Sprintf("unresolved: unknown=%v retired=%v recursive=%v",
				exp.UnknownNames, exp.RetiredNames, exp.RecursiveNames)
			continue
		}
		if _, compileErr := domain.CompileExpanded(exp.Source, exp.Fields, time.Second); compileErr != nil {
			failed[key] = compileErr.Error()
			continue
		}
		compiled++
	}

	expected := map[string]bool{}
	for _, d := range domain.KnownCompileDivergences {
		expected[d.Library+"/"+d.Name] = true
	}

	for key, why := range failed {
		if !expected[key] {
			t.Errorf("%s no longer compiles and is not in the recorded divergences: %s", key, why)
		}
	}
	for key := range expected {
		if _, stillFailing := failed[key]; !stillFailing {
			t.Errorf("%s is recorded as a divergence and now compiles; take it out of the list", key)
		}
	}
	t.Logf("%d of %d shipped patterns compile on %s; %d recorded divergences",
		compiled, len(all), domain.EngineName(), len(expected))
}

// The OTHER half of the engine choice, taken the same way.
//
// The README and the landing page both tell a reader why the matching is not
// done with Go's own regexp package, and both put a number on it. A number on a
// page that no test re-takes is a number that rots, and the direction it rots in
// here is an overstatement: it is tempting to write that the standard library
// cannot compile the library at all, and it compiles more than half of it. What
// it cannot compile is the core -- BASE10NUM, IPV4 and everything built on them
// -- which is what makes it unusable for this, and that is what the pages say.
func TestTheStandardLibraryMeasurementOnThePagesIsCurrent(t *testing.T) {
	want := map[string]struct{ total, refused int }{
		domain.LibraryECSv1:  {total: 362, refused: 165},
		domain.LibraryLegacy: {total: 317, refused: 130},
	}
	for name, figures := range want {
		lib, err := ShippedLibrary(name)
		if err != nil {
			t.Fatalf("build %s: %v", name, err)
		}
		refused, total := 0, 0
		for _, p := range lib.All() {
			total++
			exp := domain.Expand("%{"+p.Name+"}", lib)
			if !exp.Resolved() {
				refused++
				continue
			}
			if _, err := regexp.Compile(exp.Source); err != nil {
				refused++
			}
		}
		if total != figures.total || refused != figures.refused {
			t.Errorf("%s: regexp (RE2) refuses %d of %d patterns; the pages say %d of %d",
				name, refused, total, figures.refused, figures.total)
		}
	}
	// The two patterns the pages name by hand, because they are the reason the
	// standard library is not an option: everything the core is built on goes
	// with them.
	for _, name := range []string{"BASE10NUM", "IPV4"} {
		lib, err := ShippedLibrary(domain.LibraryECSv1)
		if err != nil {
			t.Fatalf("build the library: %v", err)
		}
		exp := domain.Expand("%{"+name+"}", lib)
		if !exp.Resolved() {
			t.Fatalf("%%{%s} does not resolve at all", name)
		}
		if _, err := regexp.Compile(exp.Source); err == nil {
			t.Errorf("the pages say RE2 refuses %%{%s} and it compiled", name)
		}
	}
}

// A definition in the corpus that is not the line it says it came from is a
// fabricated citation, which is the worst defect this can ship.
func TestShippedDefinitionsAreVerbatim(t *testing.T) {
	all, duplicates, err := ReadShippedLibraries()
	if err != nil {
		t.Fatalf("read the shipped libraries: %v", err)
	}
	byKey := map[string]ShippedPattern{}
	for _, p := range all {
		byKey[p.Library+"/"+p.Name] = p
	}

	// A name that appears twice in one library is seeded once. That is only
	// safe if the two definitions are identical, so it is checked rather than
	// assumed.
	for _, d := range duplicates {
		kept, ok := byKey[d.Library+"/"+d.Name]
		if !ok {
			t.Errorf("%s/%s was dropped as a duplicate and nothing was kept", d.Library, d.Name)
			continue
		}
		if kept.Definition != d.Definition {
			t.Errorf("%s/%s appears in %s and %s with DIFFERENT definitions; one of them was silently dropped",
				d.Library, d.Name, kept.File, d.File)
		}
	}

	db := newStore(t, SeedNone)
	ctx := context.Background()
	seeded := 0
	for _, library := range []string{domain.LibraryECSv1, domain.LibraryLegacy} {
		rows, listErr := allPatternsForTest(ctx, db, library)
		if listErr != nil {
			t.Fatalf("list %s: %v", library, listErr)
		}
		if len(rows) == 0 {
			t.Fatalf("the %s library seeded no rows", library)
		}
		for _, row := range rows {
			file, ok := byKey[row.Library+"/"+row.Name]
			if !ok {
				t.Errorf("%s/%s is seeded and is in no file under db/grok", row.Library, row.Name)
				continue
			}
			if row.Definition != file.Definition {
				t.Errorf("%s/%s differs from %s line %d\n seeded %q\n   file %q",
					row.Library, row.Name, file.File, file.Line, row.Definition, file.Definition)
			}
			if row.Citation != file.Citation {
				t.Errorf("%s/%s cites %q and came from %q", row.Library, row.Name, row.Citation, file.Citation)
			}
			seeded++
		}
	}
	if seeded != len(all) {
		t.Errorf("the files hold %d patterns and the seed holds %d", len(all), seeded)
	}
	t.Logf("%d seeded definitions are byte-identical with the files they cite", seeded)
}

// The version printed on every report is the version the binary was built
// against. A constant nobody checks is a constant that goes stale while still
// being printed as fact.
func TestTheEngineVersionMatchesGoMod(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	rx := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(domain.EngineModule) + `\s+(v[0-9][^\s]*)`)
	m := rx.FindStringSubmatch(string(body))
	if m == nil {
		t.Fatalf("go.mod does not require %s at all", domain.EngineModule)
	}
	if m[1] != domain.EngineVersion {
		t.Errorf("reports say %s and go.mod requires %s", domain.EngineVersion, m[1])
	}
}

// --- the two seeds ----------------------------------------------------------

// A corpus row with no producer is a promise nothing keeps; a producer with no
// corpus row makes a finding nobody can re-word or switch off.
func TestTheRuleCorpusAndTheCodeAgree(t *testing.T) {
	db := newStore(t, SeedNone)
	rules, err := db.ListRules(context.Background(), domain.DefaultProfileID, true)
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	seeded := map[string]domain.FindingRule{}
	for _, r := range rules {
		seeded[r.Code] = r
	}
	for _, code := range domain.AllFindingCodes {
		rule, ok := seeded[code]
		if !ok {
			t.Errorf("the code produces %s and the corpus carries no rule for it", code)
			continue
		}
		if rule.Tier != domain.ShippedTierFor(code) {
			t.Errorf("%s: the seed says tier %d and ShippedTierFor says %d",
				code, rule.Tier, domain.ShippedTierFor(code))
		}
		if !rule.Tier.Known() {
			t.Errorf("%s is seeded at tier %d, which is off the four-way scale", code, rule.Tier)
		}
		if strings.TrimSpace(rule.LeavesOpen) == "" {
			t.Errorf("%s says nothing about what it leaves open", code)
		}
		if rule.Source != domain.SourceSeed {
			t.Errorf("%s was seeded with source %q", code, rule.Source)
		}
	}
	for code := range seeded {
		found := false
		for _, known := range domain.AllFindingCodes {
			if known == code {
				found = true
			}
		}
		if !found {
			t.Errorf("the corpus carries %s and nothing in the code produces it", code)
		}
	}
	if len(seeded) != len(domain.AllFindingCodes) {
		t.Errorf("the corpus holds %d rules and the code names %d", len(seeded), len(domain.AllFindingCodes))
	}
}

func TestEverySettingKeyIsSeeded(t *testing.T) {
	db := newStore(t, SeedNone)
	rows, err := db.ListSettings(context.Background(), domain.DefaultProfileID)
	if err != nil {
		t.Fatalf("list settings: %v", err)
	}
	have := map[string]domain.RunSetting{}
	for _, s := range rows {
		have[s.Key] = s
	}
	for _, key := range []string{
		domain.SettingMatchBudgetMs, domain.SettingRunBudgetMs, domain.SettingMaxLines,
		domain.SettingMaxLogBytes, domain.SettingMaxPatternSetBytes, domain.SettingMaxClusters,
		domain.SettingClusterExemplars, domain.SettingShapeChars, domain.SettingMaxFindings,
		domain.SettingExcerptChars,
	} {
		row, ok := have[key]
		if !ok {
			t.Errorf("%s is not seeded, so the interface cannot show or change it", key)
			continue
		}
		if row.Source != domain.SourceSeed {
			t.Errorf("%s was seeded with source %q", key, row.Source)
		}
	}
	// And the shipped values are the fallbacks the code uses, so an unseeded
	// database and a seeded one behave the same way.
	resolved := domain.RunSettingsFrom(rows)
	if resolved != domain.DefaultRunSettings() {
		t.Errorf("the seeded settings resolve to %+v and the fallbacks are %+v",
			resolved, domain.DefaultRunSettings())
	}
}

// The demonstration seed is only worth having while it is still true. Every
// count and every finding in it is re-derived here from the two texts stored
// beside it, so a change to the evaluator that db/seed/demo.sql has not been
// regenerated for is a red test rather than a page that says something the
// product does not.
func TestDemoSeedIsWhatTheAppProduces(t *testing.T) {
	db := newStore(t, SeedDemo)
	ctx := context.Background()

	runs, err := db.ListRuns(ctx, domain.DefaultProfileID, 100)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != len(DemoSamples) {
		t.Fatalf("the demo seed holds %d runs and there are %d samples", len(runs), len(DemoSamples))
	}

	for _, summary := range runs {
		saved, getErr := db.GetRun(ctx, domain.DefaultProfileID, summary.ID)
		if getErr != nil {
			t.Fatalf("get run %d: %v", summary.ID, getErr)
		}
		if !saved.IsSample() {
			t.Errorf("%s is in the demo seed and does not carry the sample marker", saved.Reference)
		}
		if saved.Source != domain.SourceUser {
			t.Errorf("%s is seeded with source %q; a demo row stands for somebody's own run", saved.Reference, saved.Source)
		}

		rep := evaluateAgainstTheStore(t, db, saved)

		if rep.LineCount != saved.LineCount || rep.Matched != saved.Matched ||
			rep.Unmatched != saved.Unmatched || rep.Abandoned != saved.Abandoned ||
			rep.NotExamined != saved.NotExamined || rep.Examined != saved.Examined {
			t.Errorf("%s: stored lines=%d examined=%d matched=%d unmatched=%d abandoned=%d notExamined=%d; "+
				"the app now produces lines=%d examined=%d matched=%d unmatched=%d abandoned=%d notExamined=%d",
				saved.Reference, saved.LineCount, saved.Examined, saved.Matched, saved.Unmatched,
				saved.Abandoned, saved.NotExamined,
				rep.LineCount, rep.Examined, rep.Matched, rep.Unmatched, rep.Abandoned, rep.NotExamined)
		}
		if rep.Modelled != saved.Modelled {
			t.Errorf("%s: stored modelled=%v, now %v", saved.Reference, saved.Modelled, rep.Modelled)
		}
		storedCoverage := domain.ShareUnknown
		if saved.CoverageBp != nil {
			storedCoverage = *saved.CoverageBp
		}
		if rep.CoverageBp != storedCoverage {
			t.Errorf("%s: stored coverage %d bp, now %d bp", saved.Reference, storedCoverage, rep.CoverageBp)
		}
		if len(rep.Findings) != len(saved.Findings) {
			t.Fatalf("%s: stored %d findings, now %d", saved.Reference, len(saved.Findings), len(rep.Findings))
		}
		for i := range rep.Findings {
			got, want := rep.Findings[i], saved.Findings[i]
			if got.Code != want.Code || got.LocationKind != want.LocationKind ||
				got.LocationName != want.LocationName || got.LocationLine != want.LocationLine ||
				got.EntryIndex != want.EntryIndex || got.Detail != want.Detail {
				t.Errorf("%s finding %d\n stored %+v\n    now %+v", saved.Reference, i+1, want, got)
			}
			if want.Title == "" || want.LeavesOpen == "" {
				t.Errorf("%s finding %d was stored without its wording", saved.Reference, i+1)
			}
			if want.Tier != domain.ShippedTierFor(want.Code) {
				t.Errorf("%s finding %d stored tier %d, the corpus says %d",
					saved.Reference, i+1, want.Tier, domain.ShippedTierFor(want.Code))
			}
		}
		if saved.Engine != domain.EngineName() {
			t.Errorf("%s was stored against engine %q and this binary is %q",
				saved.Reference, saved.Engine, domain.EngineName())
		}
	}
}

// evaluateAgainstTheStore re-runs a saved run's own two texts through the real
// library and corpus in the database.
func evaluateAgainstTheStore(t *testing.T, db *SQLite, saved domain.Run) domain.Report {
	t.Helper()
	ctx := context.Background()
	patterns, err := allPatternsForTest(ctx, db, saved.Library)
	if err != nil {
		t.Fatalf("list patterns: %v", err)
	}
	rules, err := db.ListRules(ctx, domain.DefaultProfileID, true)
	if err != nil {
		t.Fatalf("list rules: %v", err)
	}
	settings, err := db.ListSettings(ctx, domain.DefaultProfileID)
	if err != nil {
		t.Fatalf("list settings: %v", err)
	}
	return domain.Evaluate(domain.EvaluateInput{
		PatternSetText: saved.PatternSetText,
		PatternSetName: saved.PatternSetName,
		LogText:        saved.LogText,
		LogName:        saved.LogName,
		Library:        domain.NewLibrary(saved.Library, patterns),
		Corpus:         domain.NewRuleSet(rules),
		Settings:       domain.RunSettingsFrom(settings),
	})
}

func allPatternsForTest(ctx context.Context, db *SQLite, library string) ([]domain.GrokPattern, error) {
	out := []domain.GrokPattern{}
	for {
		page, err := db.ListPatterns(ctx, domain.DefaultProfileID, domain.PatternQuery{
			Library: library, IncludeRetired: true,
			Limit: domain.MaxPatternLimit, Offset: len(out),
		})
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return out, nil
		}
		out = append(out, page...)
	}
}

func TestDemoSeedIsOptIn(t *testing.T) {
	ctx := context.Background()
	plain := newStore(t, SeedNone)
	runs, err := plain.ListRuns(ctx, domain.DefaultProfileID, 100)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	if len(runs) != 0 {
		t.Errorf("a database seeded with SeedNone holds %d runs", len(runs))
	}
	// And the reference seed was still applied, so "empty" is not "unseeded".
	patterns, err := plain.CountPatterns(ctx, domain.DefaultProfileID, domain.PatternQuery{IncludeRetired: true})
	if err != nil {
		t.Fatalf("count patterns: %v", err)
	}
	if patterns == 0 {
		t.Error("the reference seed did not run, so the demo count proves nothing")
	}
}

// --- provenance -------------------------------------------------------------

// The merge rule, exercised through the real seed runner: a row somebody edited
// is never touched again, and an untouched sibling IS brought up to date.
func TestReferenceSeedLeavesAnEditedRowAloneAndUpdatesAnUntouchedOne(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()

	edited, err := db.UpdatePattern(ctx, domain.DefaultProfileID, domain.LibraryECSv1, "WORD",
		domain.GrokPatternUpdate{Definition: `[a-z]+`, Citation: "my own, written on Tuesday"})
	if err != nil {
		t.Fatalf("update pattern: %v", err)
	}
	if edited.Source != domain.SourceUser {
		t.Fatalf("a write through the app left source %q", edited.Source)
	}

	// A sibling row whose value is deliberately put back to something the seed
	// will disagree with, WITHOUT flipping its provenance. Without this the
	// whole check could pass on a seed that is a no-op.
	if _, err := db.DB().ExecContext(ctx,
		`UPDATE grok_pattern SET definition = 'zzz' WHERE profile_id = ? AND library = ? AND name = ?`,
		domain.DefaultProfileID, domain.LibraryECSv1, "NOTSPACE"); err != nil {
		t.Fatalf("set up the untouched sibling: %v", err)
	}

	if err := Seed(ctx, db.DB(), SeedNone); err != nil {
		t.Fatalf("re-seed: %v", err)
	}

	after, err := db.GetPattern(ctx, domain.DefaultProfileID, domain.LibraryECSv1, "WORD")
	if err != nil {
		t.Fatalf("get pattern: %v", err)
	}
	if after.Definition != `[a-z]+` {
		t.Errorf("the reference seed overwrote an edited row: %q", after.Definition)
	}
	if after.Source != domain.SourceUser {
		t.Errorf("the edited row's provenance went back to %q", after.Source)
	}

	sibling, err := db.GetPattern(ctx, domain.DefaultProfileID, domain.LibraryECSv1, "NOTSPACE")
	if err != nil {
		t.Fatalf("get sibling: %v", err)
	}
	if sibling.Definition == "zzz" {
		t.Error("the reference seed did not bring an untouched default up to date")
	}
	if sibling.Source != domain.SourceSeed {
		t.Errorf("the untouched row's provenance changed to %q", sibling.Source)
	}
}

func TestReferenceSeedIsIdempotent(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	before := tableDigest(t, db, "grok_pattern")
	beforeRules := tableDigest(t, db, "finding_rule")
	beforeSettings := tableDigest(t, db, "run_setting")

	if err := Seed(ctx, db.DB(), SeedNone); err != nil {
		t.Fatalf("re-seed: %v", err)
	}

	if got := tableDigest(t, db, "grok_pattern"); got != before {
		t.Error("re-applying the reference seed changed grok_pattern")
	}
	if got := tableDigest(t, db, "finding_rule"); got != beforeRules {
		t.Error("re-applying the reference seed changed finding_rule")
	}
	if got := tableDigest(t, db, "run_setting"); got != beforeSettings {
		t.Error("re-applying the reference seed changed run_setting")
	}
}

// tableDigest is every column of every row, ordered, as one string.
func tableDigest(t *testing.T, db *SQLite, table string) string {
	t.Helper()
	// The table name is chosen by this test from a fixed list, never by input.
	rows, err := db.DB().Query(`SELECT * FROM ` + table + ` ORDER BY id`) //nolint:gosec
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns of %s: %v", table, err)
	}
	var b strings.Builder
	for rows.Next() {
		cells := make([]any, len(cols))
		for i := range cells {
			cells[i] = new(sql.NullString)
		}
		if err := rows.Scan(cells...); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		for _, c := range cells {
			b.WriteString(c.(*sql.NullString).String)
			b.WriteByte('\x1f')
		}
		b.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	return b.String()
}

func TestRetiringAPatternIsHonouredByTheNextSeed(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	if _, err := db.SetPatternActive(ctx, domain.DefaultProfileID, domain.LibraryECSv1, "WORD", false); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if err := Seed(ctx, db.DB(), SeedNone); err != nil {
		t.Fatalf("re-seed: %v", err)
	}
	after, err := db.GetPattern(ctx, domain.DefaultProfileID, domain.LibraryECSv1, "WORD")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if after.Active {
		t.Error("the reference seed switched a retired pattern back on")
	}
}

// --- tenancy ----------------------------------------------------------------

// A profile that does not own a row cannot read it, and cannot tell "not yours"
// from "not there".
func TestProfileIsolation(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO profiles (id, name) VALUES (2, 'other')`); err != nil {
		t.Fatalf("make a second profile: %v", err)
	}

	saved := saveARun(t, db, domain.DefaultProfileID, "RUN-0001")

	if _, err := db.GetRun(ctx, 2, saved.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("profile 2 read profile 1's run: %v", err)
	}
	runs, err := db.ListRuns(ctx, 2, 100)
	if err != nil {
		t.Fatalf("list runs for profile 2: %v", err)
	}
	if len(runs) != 0 {
		t.Errorf("profile 2 sees %d of profile 1's runs", len(runs))
	}
	if _, err := db.GetPattern(ctx, 2, domain.LibraryECSv1, "WORD"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("profile 2 read profile 1's pattern: %v", err)
	}
	if _, err := db.UpdateRule(ctx, 2, domain.CodeLineFellThrough,
		domain.FindingRuleUpdate{Title: "x", Tier: 3, LeavesOpen: "y"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("profile 2 edited profile 1's rule: %v", err)
	}
}

// A single-column REFERENCES parent(id) does not enforce tenancy. This is the
// must-fail case that proves the composite key does: the read-side isolation
// test above passes either way.
func TestACrossTenantInsertIsRefused(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	if _, err := db.DB().ExecContext(ctx, `INSERT INTO profiles (id, name) VALUES (2, 'other')`); err != nil {
		t.Fatalf("make a second profile: %v", err)
	}
	saved := saveARun(t, db, domain.DefaultProfileID, "RUN-0001")

	_, err := db.DB().ExecContext(ctx, `
		INSERT INTO run_finding (profile_id, run_id, finding_no, rule_code, tier,
		                         location_kind, location_name, location_line, entry_index,
		                         detail, excerpt, rule_title, leaves_open)
		VALUES (2, ?, 99, ?, 3, 'log', 'x.log', 1, 0, 'd', 'e', 't', 'l')`,
		saved.ID, domain.CodeLineFellThrough)
	if err == nil {
		t.Fatal("a finding belonging to profile 2 was attached to profile 1's run")
	}
	t.Logf("refused, as it must be: %v", err)
}

// A saved run keeps the wording it was produced under. Re-wording a rule changes
// what the NEXT report says, never what an old one said.
func TestASavedRunKeepsTheWordingItWasMadeUnder(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	saved := saveARun(t, db, domain.DefaultProfileID, "RUN-0001")
	if len(saved.Findings) == 0 {
		t.Fatal("the fixture run produced no findings, so this test proves nothing")
	}
	code := saved.Findings[0].Code
	before := saved.Findings[0].Title

	if _, err := db.UpdateRule(ctx, domain.DefaultProfileID, code, domain.FindingRuleUpdate{
		Title: "a completely different wording", Tier: 2, LeavesOpen: "and a different caveat",
	}); err != nil {
		t.Fatalf("update rule: %v", err)
	}

	after, err := db.GetRun(ctx, domain.DefaultProfileID, saved.ID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if after.Findings[0].Title != before {
		t.Errorf("editing a rule rewrote a saved report: %q became %q", before, after.Findings[0].Title)
	}
}

// A shipped code is a NAME, and a name is the thing a later version renames.
// Without ON UPDATE CASCADE that rename is impossible on any install that has
// saved a report mentioning it, and the server never starts again.
func TestARuleCodeCanStillBeRenamedAfterARunHasUsedIt(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	saved := saveARun(t, db, domain.DefaultProfileID, "RUN-0001")
	if len(saved.Findings) == 0 {
		t.Fatal("the fixture run produced no findings, so this test proves nothing")
	}
	code := saved.Findings[0].Code

	var before int
	if err := db.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM run_finding WHERE profile_id = ? AND rule_code = ?`,
		domain.DefaultProfileID, code).Scan(&before); err != nil {
		t.Fatalf("count findings: %v", err)
	}
	if before == 0 {
		t.Fatal("nothing points at the code, so the rename proves nothing")
	}

	if _, err := db.DB().ExecContext(ctx,
		`UPDATE finding_rule SET code = ? WHERE profile_id = ? AND code = ?`,
		code+"-V2", domain.DefaultProfileID, code); err != nil {
		t.Fatalf("rename a shipped code on an install that has used it: %v", err)
	}

	var after int
	if err := db.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM run_finding WHERE profile_id = ? AND rule_code = ?`,
		domain.DefaultProfileID, code+"-V2").Scan(&after); err != nil {
		t.Fatalf("count findings after the rename: %v", err)
	}
	if after != before {
		t.Errorf("%d findings pointed at %s and %d followed the rename", before, code, after)
	}
}

func TestASavedRunCannotTakeAReferenceThatIsAlreadyUsed(t *testing.T) {
	db := newStore(t, SeedNone)
	saveARun(t, db, domain.DefaultProfileID, "RUN-0001")
	_, err := createRun(context.Background(), db, domain.DefaultProfileID, "RUN-0001")
	if !errors.Is(err, domain.ErrDuplicate) {
		t.Errorf("a second run with the same reference gave %v", err)
	}
}

func TestATruncatedReportIsNotSaved(t *testing.T) {
	db := newStore(t, SeedNone)
	ctx := context.Background()
	_, err := db.CreateRun(ctx, domain.DefaultProfileID, domain.RunInput{
		Reference: "RUN-0002", Title: "t", PatternSetName: "p", LogName: "l",
		RunDate: mustDate(t, "2026-09-16"), Library: domain.LibraryECSv1,
		PatternSetText: "%{WORD:w}", LogText: "x\n",
	}, domain.Report{Truncated: true, TruncatedAt: 3})
	if err == nil {
		t.Fatal("a report that stops at its findings cap was saved as if it were the whole list")
	}
}

func saveARun(t *testing.T, db *SQLite, profile int64, reference string) domain.Run {
	t.Helper()
	saved, err := createRun(context.Background(), db, profile, reference)
	if err != nil {
		t.Fatalf("save a run: %v", err)
	}
	return saved
}

func createRun(ctx context.Context, db *SQLite, profile int64, reference string) (domain.Run, error) {
	sample := DemoSamples[0]
	in := domain.RunInput{
		Reference:      reference,
		Title:          "a run somebody did",
		PatternSetName: sample.PatternSetName,
		LogName:        sample.LogName,
		RunDate:        domain.Date{Year: 2026, Month: 9, Day: 16},
		Library:        sample.Library,
		PatternSetText: sample.PatternSetText,
		LogText:        sample.LogText,
	}
	patterns, err := allPatternsForTest(ctx, db, in.Library)
	if err != nil {
		return domain.Run{}, err
	}
	rules, err := db.ListRules(ctx, profile, true)
	if err != nil {
		return domain.Run{}, err
	}
	if len(rules) == 0 {
		rules, err = db.ListRules(ctx, domain.DefaultProfileID, true)
		if err != nil {
			return domain.Run{}, err
		}
	}
	report := domain.Evaluate(domain.EvaluateInput{
		PatternSetText: in.PatternSetText, PatternSetName: in.PatternSetName,
		LogText: in.LogText, LogName: in.LogName,
		Library:  domain.NewLibrary(in.Library, patterns),
		Corpus:   domain.NewRuleSet(rules),
		Settings: domain.DefaultRunSettings(),
	})
	return db.CreateRun(ctx, profile, in, report)
}

func mustDate(t *testing.T, s string) domain.Date {
	t.Helper()
	d, err := domain.ParseDate(s)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", s, err)
	}
	return d
}

// --- migrations -------------------------------------------------------------

func TestASecondMigrateAppliesNothing(t *testing.T) {
	db := newStore(t, SeedNone)
	applied, err := Migrate(context.Background(), db.DB())
	if err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if len(applied) != 0 {
		t.Errorf("a second migrate applied %v", applied)
	}
}

func TestAFailingMigrationLeavesNothingBehind(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "migrations"), 0o755); err != nil {
		t.Fatalf("make the migrations directory: %v", err)
	}
	// The first statement succeeds and the second is not SQL at all. Dividing by
	// zero would be no use here: SQLite returns NULL for 1/0 rather than raising,
	// so a migration built on it would succeed and this test would prove nothing.
	body := "CREATE " + "TABLE tx_probe (id INTEGER NOT NULL, PRIMARY KEY (id));\nTHIS IS NOT SQL;\n"
	if err := os.WriteFile(filepath.Join(dir, "migrations", "0001_probe.sql"), []byte(body), 0o644); err != nil {
		t.Fatalf("write the failing migration: %v", err)
	}

	path := filepath.Join(t.TempDir(), "tx.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	if _, err := MigrateFS(ctx, db.DB(), os.DirFS(dir), "migrations", schemaMigrationsDDLForTest); err == nil {
		t.Fatal("a migration whose second statement is not SQL was applied")
	}
	var ledger int
	if err := db.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version = '0001'`).Scan(&ledger); err != nil {
		t.Fatalf("read the ledger: %v", err)
	}
	if ledger != 0 {
		t.Error("the ledger recorded a migration that failed")
	}
	var probe int
	if err := db.DB().QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'tx_probe'`).Scan(&probe); err != nil {
		t.Fatalf("look for the probe table: %v", err)
	}
	if probe != 0 {
		t.Error("the first statement of a failed migration was left behind")
	}
}

const schemaMigrationsDDLForTest = `CREATE ` + `TABLE IF NOT EXISTS schema_migrations (
    version     TEXT NOT NULL,
    applied_at  TEXT NOT NULL,
    PRIMARY KEY (version)
);`

// The runner refuses a file it cannot place. A migration silently skipped is a
// schema change that never happened on somebody's machine.
func TestTheRunnerRefusesAMisnamedMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "migrations"), 0o755); err != nil {
		t.Fatalf("make the migrations directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "migrations", "one.sql"), []byte("SELECT 1;"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	db, err := Open(ctx, filepath.Join(t.TempDir(), "named.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := MigrateFS(ctx, db.DB(), os.DirFS(dir), "migrations", schemaMigrationsDDLForTest); err == nil {
		t.Error("a file that is not NNNN_snake_case_description.sql was accepted")
	}
}

func TestMigrationFilesAreNamedProperly(t *testing.T) {
	names, err := filepath.Glob(filepath.Join("..", "..", "db", "migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(names) == 0 {
		t.Fatal("no migrations were found, so this test proves nothing")
	}
	rx := regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)
	seen := map[string]string{}
	for _, name := range names {
		base := filepath.Base(name)
		if !rx.MatchString(base) {
			t.Errorf("%s is not NNNN_snake_case_description.sql", base)
			continue
		}
		version := base[:4]
		if first, dup := seen[version]; dup {
			t.Errorf("%s and %s share version %s", first, base, version)
		}
		seen[version] = base
	}
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	for i := range names {
		if names[i] != sorted[i] {
			t.Errorf("glob order and sorted order disagree at %d", i)
		}
	}
}

// --- the regular-expression engine, once more, from the outside -------------

// The divergence this app must never claim to predict: engines disagree about
// duplicate named groups. This one accepts them. Python's re rejects them. So a
// report about a pattern set that uses one is a report about THIS engine.
func TestThisEngineAcceptsADuplicateGroupName(t *testing.T) {
	re, err := regexp2.Compile(`(?<a>\d+) (?<a>\d+)`, regexp2.None)
	if err != nil {
		t.Fatalf("%s refused a duplicate group name: %v", domain.EngineName(), err)
	}
	m, err := re.FindStringMatch("12 34")
	if err != nil || m == nil {
		t.Fatalf("match: %v %v", m, err)
	}
	if got := len(m.GroupByName("a").Captures); got != 2 {
		t.Errorf("the duplicated group kept %d captures, not 2", got)
	}
}

func TestTheDivergenceListIsPrintable(t *testing.T) {
	names := domain.SortedDivergenceNames()
	if len(names) != len(domain.KnownCompileDivergences) {
		t.Fatalf("%d names for %d divergences", len(names), len(domain.KnownCompileDivergences))
	}
	for _, d := range domain.KnownCompileDivergences {
		if strings.TrimSpace(d.Reason) == "" {
			t.Errorf("%s/%s is recorded with no reason", d.Library, d.Name)
		}
		if domain.DivergenceReason(d.Library, d.Name) != d.Reason {
			t.Errorf("%s/%s cannot be looked up", d.Library, d.Name)
		}
		if !domain.IsKnownDivergence(d.Library, d.Name) {
			t.Errorf("%s/%s does not report itself known", d.Library, d.Name)
		}
	}
	if domain.IsKnownDivergence(domain.LibraryECSv1, "WORD") {
		t.Error("a pattern that compiles is listed as a divergence")
	}
}

// The parity fixture is the one place the answer is written down for the three
// pieces of backend/domain that are also written in Dart. If it has gone stale,
// the Dart tests are being held to an old answer, so this fails and says how to
// put it right.
func TestParityFixtureIsCurrent(t *testing.T) {
	want, err := ParityFixtureJSON()
	if err != nil {
		t.Fatalf("build the fixture: %v", err)
	}
	path := filepath.Join("..", "..", "app", "test", "fixtures", "domain_parity.json")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != string(want) {
		t.Errorf("%s is not what backend/domain produces any more; run: go run ./scripts/gendemo", path)
	}
}

// And the demonstration's Dart copy of the three runs is the same three runs.
// The SQL is checked against the evaluator above; this checks the Dart against
// the SQL, so the page and the product cannot say different things.
func TestTheDartDemoSeedMatchesTheSQL(t *testing.T) {
	dartPath := filepath.Join("..", "..", "app", "lib", "data", "demo_seed.dart")
	dart, err := os.ReadFile(dartPath)
	if err != nil {
		t.Fatalf("read %s: %v", dartPath, err)
	}
	sqlPath := filepath.Join("..", "..", "db", "seed", "demo.sql")
	sqlBody, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatalf("read %s: %v", sqlPath, err)
	}
	for _, s := range DemoSamples {
		if !strings.Contains(string(dart), "reference: '"+s.Reference+"'") {
			t.Errorf("%s is in the samples and not in %s", s.Reference, dartPath)
		}
		if !strings.Contains(string(sqlBody), "'"+s.Reference+"'") {
			t.Errorf("%s is in the samples and not in %s", s.Reference, sqlPath)
		}
		rep, evalErr := EvaluateDemoSample(s)
		if evalErr != nil {
			t.Fatalf("evaluate %s: %v", s.Reference, evalErr)
		}
		if !strings.Contains(string(dart), fmt.Sprintf("coverageBp: %d,", rep.CoverageBp)) {
			t.Errorf("%s: the Dart seed does not carry coverage %d bp; run: go run ./scripts/gendemo",
				s.Reference, rep.CoverageBp)
		}
	}
}
