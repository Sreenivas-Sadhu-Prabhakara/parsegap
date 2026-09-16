package api

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// fakeStore is an in-memory domain.Store.
//
// It exists so that the handlers can be exercised with no database at all,
// which is only possible because api depends on the interface the domain
// declared and never on the concrete type in backend/store. If that ever stops
// being true, this file stops compiling, which is the point.
type fakeStore struct {
	patterns []domain.GrokPattern
	rules    []domain.FindingRule
	settings []domain.RunSetting
	runs     []domain.Run
	nextID   int64

	failWith error
}

func newFakeStore() *fakeStore {
	f := &fakeStore{nextID: 1}
	defs := []struct{ name, def string }{
		{"WORD", `\b\w+\b`},
		{"NOTSPACE", `\S+`},
		{"GREEDYDATA", `.*`},
		{"NONNEGINT", `\b(?:[0-9]+)\b`},
		{"IPV4", `(?<![0-9])(?:(?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5])[.](?:[0-1]?[0-9]{1,2}|2[0-4][0-9]|25[0-5]))(?![0-9])`},
	}
	for i, d := range defs {
		f.patterns = append(f.patterns, domain.GrokPattern{
			ID: int64(i + 1), Library: domain.LibraryECSv1, Name: d.name, Definition: d.def,
			Citation: "a fixture", Active: true, Source: domain.SourceSeed,
			UpdatedAt: time.Unix(0, 0).UTC(),
		})
	}
	for i, code := range domain.AllFindingCodes {
		f.rules = append(f.rules, domain.FindingRule{
			ID: int64(i + 1), Code: code, Title: "what " + code + " means",
			Tier: domain.ShippedTierFor(code), LeavesOpen: "what " + code + " leaves open",
			Active: true, Source: domain.SourceSeed, UpdatedAt: time.Unix(0, 0).UTC(),
		})
	}
	f.settings = []domain.RunSetting{
		{ID: 1, Key: domain.SettingMatchBudgetMs, Label: "Budget for matching one line", Unit: "ms",
			ValueInt: domain.DefaultMatchBudgetMs, Source: domain.SourceSeed, UpdatedAt: time.Unix(0, 0).UTC()},
		{ID: 2, Key: domain.SettingMaxLines, Label: "Lines examined in one run", Unit: "lines",
			ValueInt: domain.DefaultMaxLines, Source: domain.SourceSeed, UpdatedAt: time.Unix(0, 0).UTC()},
	}
	return f
}

func (f *fakeStore) ListPatterns(_ context.Context, profileID int64, q domain.PatternQuery) ([]domain.GrokPattern, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	q = q.Normalised()
	out := []domain.GrokPattern{}
	for _, p := range f.matching(profileID, q) {
		out = append(out, p)
	}
	if q.Offset >= len(out) {
		return []domain.GrokPattern{}, nil
	}
	out = out[q.Offset:]
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func (f *fakeStore) matching(profileID int64, q domain.PatternQuery) []domain.GrokPattern {
	if profileID != domain.DefaultProfileID {
		return nil
	}
	out := []domain.GrokPattern{}
	for _, p := range f.patterns {
		if q.Library != "" && p.Library != q.Library {
			continue
		}
		if q.Search != "" && !strings.Contains(strings.ToLower(p.Name), strings.ToLower(q.Search)) {
			continue
		}
		if !p.Active && !q.IncludeRetired {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Library != out[j].Library {
			return out[i].Library < out[j].Library
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (f *fakeStore) CountPatterns(_ context.Context, profileID int64, q domain.PatternQuery) (int, error) {
	if f.failWith != nil {
		return 0, f.failWith
	}
	return len(f.matching(profileID, q)), nil
}

func (f *fakeStore) GetPattern(_ context.Context, profileID int64, library, name string) (domain.GrokPattern, error) {
	if f.failWith != nil {
		return domain.GrokPattern{}, f.failWith
	}
	for _, p := range f.patterns {
		if profileID == domain.DefaultProfileID && p.Library == library && p.Name == name {
			return p, nil
		}
	}
	return domain.GrokPattern{}, domain.ErrNotFound
}

func (f *fakeStore) UpdatePattern(_ context.Context, profileID int64, library, name string, in domain.GrokPatternUpdate) (domain.GrokPattern, error) {
	if f.failWith != nil {
		return domain.GrokPattern{}, f.failWith
	}
	for i := range f.patterns {
		p := &f.patterns[i]
		if profileID == domain.DefaultProfileID && p.Library == library && p.Name == name {
			p.Definition = in.Definition
			p.Citation = in.Citation
			p.Source = domain.SourceUser
			return *p, nil
		}
	}
	return domain.GrokPattern{}, domain.ErrNotFound
}

func (f *fakeStore) SetPatternActive(_ context.Context, profileID int64, library, name string, active bool) (domain.GrokPattern, error) {
	if f.failWith != nil {
		return domain.GrokPattern{}, f.failWith
	}
	for i := range f.patterns {
		p := &f.patterns[i]
		if profileID == domain.DefaultProfileID && p.Library == library && p.Name == name {
			p.Active = active
			p.Source = domain.SourceUser
			return *p, nil
		}
	}
	return domain.GrokPattern{}, domain.ErrNotFound
}

func (f *fakeStore) ListLibraryNames(_ context.Context, profileID int64) ([]domain.LibrarySummary, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	counts := map[string]*domain.LibrarySummary{}
	for _, p := range f.patterns {
		if profileID != domain.DefaultProfileID {
			continue
		}
		s, ok := counts[p.Library]
		if !ok {
			s = &domain.LibrarySummary{Name: p.Library}
			counts[p.Library] = s
		}
		s.Total++
		if p.Active {
			s.Active++
		}
		if p.Source == domain.SourceUser {
			s.EditedByYou++
		}
	}
	out := []domain.LibrarySummary{}
	for _, s := range counts {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (f *fakeStore) ListRules(_ context.Context, profileID int64, includeRetired bool) ([]domain.FindingRule, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	out := []domain.FindingRule{}
	for _, r := range f.rules {
		if profileID != domain.DefaultProfileID {
			continue
		}
		if !r.Active && !includeRetired {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}

func (f *fakeStore) GetRule(_ context.Context, profileID int64, code string) (domain.FindingRule, error) {
	if f.failWith != nil {
		return domain.FindingRule{}, f.failWith
	}
	for _, r := range f.rules {
		if profileID == domain.DefaultProfileID && r.Code == code {
			return r, nil
		}
	}
	return domain.FindingRule{}, domain.ErrNotFound
}

func (f *fakeStore) UpdateRule(_ context.Context, profileID int64, code string, in domain.FindingRuleUpdate) (domain.FindingRule, error) {
	if f.failWith != nil {
		return domain.FindingRule{}, f.failWith
	}
	for i := range f.rules {
		r := &f.rules[i]
		if profileID == domain.DefaultProfileID && r.Code == code {
			r.Title = in.Title
			r.Tier = in.Tier
			r.LeavesOpen = in.LeavesOpen
			r.Source = domain.SourceUser
			return *r, nil
		}
	}
	return domain.FindingRule{}, domain.ErrNotFound
}

func (f *fakeStore) SetRuleActive(_ context.Context, profileID int64, code string, active bool) (domain.FindingRule, error) {
	if f.failWith != nil {
		return domain.FindingRule{}, f.failWith
	}
	for i := range f.rules {
		r := &f.rules[i]
		if profileID == domain.DefaultProfileID && r.Code == code {
			r.Active = active
			r.Source = domain.SourceUser
			return *r, nil
		}
	}
	return domain.FindingRule{}, domain.ErrNotFound
}

func (f *fakeStore) ListSettings(_ context.Context, profileID int64) ([]domain.RunSetting, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	if profileID != domain.DefaultProfileID {
		return []domain.RunSetting{}, nil
	}
	out := append([]domain.RunSetting(nil), f.settings...)
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (f *fakeStore) UpdateSetting(_ context.Context, profileID int64, key string, valueInt int64) (domain.RunSetting, error) {
	if f.failWith != nil {
		return domain.RunSetting{}, f.failWith
	}
	for i := range f.settings {
		s := &f.settings[i]
		if profileID == domain.DefaultProfileID && s.Key == key {
			s.ValueInt = valueInt
			s.Source = domain.SourceUser
			return *s, nil
		}
	}
	return domain.RunSetting{}, domain.ErrNotFound
}

func (f *fakeStore) ListRuns(_ context.Context, profileID int64, limit int) ([]domain.Run, error) {
	if f.failWith != nil {
		return nil, f.failWith
	}
	out := []domain.Run{}
	for _, r := range f.runs {
		if profileID == domain.DefaultProfileID {
			out = append(out, r)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) GetRun(_ context.Context, profileID int64, id int64) (domain.Run, error) {
	if f.failWith != nil {
		return domain.Run{}, f.failWith
	}
	for _, r := range f.runs {
		if profileID == domain.DefaultProfileID && r.ID == id {
			return r, nil
		}
	}
	return domain.Run{}, domain.ErrNotFound
}

func (f *fakeStore) CreateRun(_ context.Context, profileID int64, in domain.RunInput, report domain.Report) (domain.Run, error) {
	if f.failWith != nil {
		return domain.Run{}, f.failWith
	}
	for _, r := range f.runs {
		if r.Reference == in.Reference {
			return domain.Run{}, domain.ErrDuplicate
		}
	}
	f.nextID++
	run := domain.Run{
		ID: f.nextID, Reference: in.Reference, Title: in.Title,
		PatternSetName: in.PatternSetName, LogName: in.LogName, RunDate: in.RunDate,
		Library: in.Library, Engine: report.Engine,
		PatternSetText: in.PatternSetText, LogText: in.LogText,
		Modelled: report.Modelled, LineCount: report.LineCount, Examined: report.Examined,
		Matched: report.Matched, Unmatched: report.Unmatched, Abandoned: report.Abandoned,
		NotExamined: report.NotExamined, EntryCount: len(report.Entries),
		Compiled: report.CompiledEntryCount, Fired: report.FiredEntryCount,
		FindingCount: len(report.Findings), Source: domain.SourceUser,
		Findings: report.Findings,
	}
	if report.CoverageBp != domain.ShareUnknown {
		bp := report.CoverageBp
		run.CoverageBp = &bp
	}
	_ = profileID
	f.runs = append(f.runs, run)
	return run, nil
}

// Compile-time proof that the fake satisfies the same interface the SQLite
// implementation does.
var _ domain.Store = (*fakeStore)(nil)
