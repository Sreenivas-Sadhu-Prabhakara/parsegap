package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// Every handler in this file validates what arrived before anything else
// touches it: types, ranges, lengths and the cross-field rules, all at the
// boundary, all answered with a 400 whose body names the field. Nothing below
// trusts the client, and nothing below lets a driver error reach one.

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"engine": domain.EngineName(),
	})
}

// handleEngine says which regular-expression library did the matching, which
// one the pipeline it is being compared against runs, and which shipped
// patterns this engine is known not to build.
func (s *Server) handleEngine(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"engine": engineToDTO()})
}

// --- the pattern library ----------------------------------------------------

func (s *Server) handleListLibraries(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	rows, err := s.store.ListLibraryNames(r.Context(), profile)
	if err != nil {
		s.writeStoreError(w, r, "list libraries", err)
		return
	}
	out := make([]librarySummaryDTO, 0, len(rows))
	for _, l := range rows {
		out = append(out, librarySummaryDTO{Name: l.Name, Total: l.Total, Active: l.Active, EditedByYou: l.EditedByYou})
	}
	writeJSON(w, http.StatusOK, map[string]any{"libraries": out})
}

func (s *Server) handleListPatterns(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	q := r.URL.Query()
	query := domain.PatternQuery{
		Library:        q.Get("library"),
		Search:         q.Get("search"),
		IncludeRetired: q.Get("includeRetired") == "true",
	}
	errs := domain.FieldErrors{}
	if query.Library != "" && !domain.ValidLibraryName(query.Library) {
		errs.Add("library", "a library name is 1 to 40 characters with no leading or trailing space")
	}
	if len(query.Search) > domain.MaxPatternNameChars {
		errs.Add("search", "a search term cannot be longer than 64 characters")
	}
	if raw := q.Get("limit"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > domain.MaxPatternLimit {
			errs.Add("limit", "limit must be a whole number between 1 and 1000")
		} else {
			query.Limit = n
		}
	}
	if raw := q.Get("offset"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 0 {
			errs.Add("offset", "offset must be a whole number of zero or more")
		} else {
			query.Offset = n
		}
	}
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}

	rows, err := s.store.ListPatterns(r.Context(), profile, query)
	if err != nil {
		s.writeStoreError(w, r, "list patterns", err)
		return
	}
	total, err := s.store.CountPatterns(r.Context(), profile, query)
	if err != nil {
		s.writeStoreError(w, r, "count patterns", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"patterns": patternsToDTO(rows),
		"total":    total,
		"limit":    query.Normalised().Limit,
		"offset":   query.Normalised().Offset,
	})
}

// patternPath reads and checks the two path segments that identify a pattern.
func patternPath(r *http.Request) (library, name string, errs domain.FieldErrors) {
	errs = domain.FieldErrors{}
	library = r.PathValue("library")
	name = r.PathValue("name")
	if !domain.ValidLibraryName(library) {
		errs.Add("library", "a library name is 1 to 40 characters with no leading or trailing space")
	}
	if !domain.ValidPatternName(name) {
		errs.Add("name", "a pattern name is 1 to 64 letters, digits, underscores, hyphens or @")
	}
	return library, name, errs
}

func (s *Server) handleGetPattern(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	library, name, errs := patternPath(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	p, err := s.store.GetPattern(r.Context(), profile, library, name)
	if err != nil {
		s.writeStoreError(w, r, "get pattern", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pattern": patternToDTO(p)})
}

func (s *Server) handleUpdatePattern(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	library, name, errs := patternPath(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	var body patternUpdateRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	in, errs := body.toDomain()
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	if errs := in.Validate(); !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	p, err := s.store.UpdatePattern(r.Context(), profile, library, name, in)
	if err != nil {
		s.writeStoreError(w, r, "update pattern", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pattern": patternToDTO(p)})
}

func (s *Server) handleSetPatternActive(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	library, name, errs := patternPath(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	var body activeRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	if body.Active == nil {
		writeError(w, http.StatusBadRequest, "active", "this field is required")
		return
	}
	p, err := s.store.SetPatternActive(r.Context(), profile, library, name, *body.Active)
	if err != nil {
		s.writeStoreError(w, r, "set pattern active", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pattern": patternToDTO(p)})
}

// --- what the app is allowed to say -----------------------------------------

func (s *Server) handleListRules(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	rows, err := s.store.ListRules(r.Context(), profile, r.URL.Query().Get("includeRetired") == "true")
	if err != nil {
		s.writeStoreError(w, r, "list rules", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rulesToDTO(rows)})
}

func ruleCode(r *http.Request) (string, domain.FieldErrors) {
	errs := domain.FieldErrors{}
	code := r.PathValue("code")
	if code == "" || len(code) > 64 || strings.TrimSpace(code) != code {
		errs.Add("code", "a rule code is 1 to 64 characters with no leading or trailing space")
	}
	return code, errs
}

func (s *Server) handleGetRule(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	code, errs := ruleCode(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	rule, err := s.store.GetRule(r.Context(), profile, code)
	if err != nil {
		s.writeStoreError(w, r, "get rule", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rule": ruleToDTO(rule)})
}

func (s *Server) handleUpdateRule(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	code, errs := ruleCode(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	var body ruleUpdateRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	in, errs := body.toDomain()
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	if errs := in.Validate(); !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	rule, err := s.store.UpdateRule(r.Context(), profile, code, in)
	if err != nil {
		s.writeStoreError(w, r, "update rule", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rule": ruleToDTO(rule)})
}

func (s *Server) handleSetRuleActive(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	code, errs := ruleCode(r)
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	var body activeRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	if body.Active == nil {
		writeError(w, http.StatusBadRequest, "active", "this field is required")
		return
	}
	rule, err := s.store.SetRuleActive(r.Context(), profile, code, *body.Active)
	if err != nil {
		s.writeStoreError(w, r, "set rule active", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rule": ruleToDTO(rule)})
}

// --- the budgets and caps ---------------------------------------------------

func (s *Server) handleListSettings(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	rows, err := s.store.ListSettings(r.Context(), profile)
	if err != nil {
		s.writeStoreError(w, r, "list settings", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": settingsToDTO(rows)})
}

func (s *Server) handleUpdateSetting(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	key := r.PathValue("key")
	if key == "" || len(key) > 64 {
		writeError(w, http.StatusBadRequest, "key", "a setting key is 1 to 64 characters")
		return
	}
	var body settingUpdateRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	if body.ValueInt == nil {
		writeError(w, http.StatusBadRequest, "valueInt", "this field is required")
		return
	}
	if errs := domain.ValidateSettingValue(key, *body.ValueInt); !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	setting, err := s.store.UpdateSetting(r.Context(), profile, key, *body.ValueInt)
	if err != nil {
		s.writeStoreError(w, r, "update setting", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"setting": settingToDTO(setting)})
}

// --- running a pattern set --------------------------------------------------

// runContext is the three things a run needs out of the database: the library
// the names resolve against, the corpus that decides what may be said, and the
// budgets the run is carried out under.
type runContext struct {
	library  domain.Library
	corpus   domain.RuleSet
	settings domain.RunSettings
}

func (s *Server) loadRunContext(ctx context.Context, profile int64, library string) (runContext, error) {
	patterns, err := s.store.ListPatterns(ctx, profile, domain.PatternQuery{
		Library:        library,
		IncludeRetired: true,
		Limit:          domain.MaxPatternLimit,
	})
	if err != nil {
		return runContext{}, err
	}
	// The library can be larger than one page, so it is read a page at a time
	// until it stops. Reading only the first page would silently make every
	// name after it unknown.
	for len(patterns)%domain.MaxPatternLimit == 0 && len(patterns) > 0 {
		more, moreErr := s.store.ListPatterns(ctx, profile, domain.PatternQuery{
			Library:        library,
			IncludeRetired: true,
			Limit:          domain.MaxPatternLimit,
			Offset:         len(patterns),
		})
		if moreErr != nil {
			return runContext{}, moreErr
		}
		if len(more) == 0 {
			break
		}
		patterns = append(patterns, more...)
	}

	rules, err := s.store.ListRules(ctx, profile, true)
	if err != nil {
		return runContext{}, err
	}
	settings, err := s.store.ListSettings(ctx, profile)
	if err != nil {
		return runContext{}, err
	}
	return runContext{
		library:  domain.NewLibrary(library, patterns),
		corpus:   domain.NewRuleSet(rules),
		settings: domain.RunSettingsFrom(settings),
	}, nil
}

// validateTexts is the boundary check both run endpoints share.
func validateTexts(patternSetText, patternSetName, logText, logName, library string) domain.FieldErrors {
	errs := domain.FieldErrors{}
	if strings.TrimSpace(patternSetText) == "" {
		errs.Add("patternSetText", "there is no pattern set to run")
	} else if len(patternSetText) > domain.MaxPatternSetChars {
		errs.Add("patternSetText", "a pattern set cannot be longer than 200000 bytes")
	}
	if logText == "" {
		errs.Add("logText", "there is no log to run against")
	} else if len(logText) > domain.MaxLogChars {
		errs.Add("logText", "a log cannot be longer than 8000000 bytes")
	}
	if n := len(patternSetName); n < 1 || n > domain.MaxFileNameChars {
		errs.Add("patternSetName", "name the pattern set, in 1 to 200 characters")
	}
	if n := len(logName); n < 1 || n > domain.MaxFileNameChars {
		errs.Add("logName", "name the log, in 1 to 200 characters")
	}
	if !domain.ValidLibraryName(library) {
		errs.Add("library", "a library name is 1 to 40 characters with no leading or trailing space")
	}
	return errs
}

func (s *Server) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	var body evaluateRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	errs := domain.FieldErrors{}
	if body.PatternSetText == nil {
		errs.Add("patternSetText", "this field is required")
	}
	if body.LogText == nil {
		errs.Add("logText", "this field is required")
	}
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}
	patternSetName := valueOr(body.PatternSetName, "pattern-set")
	logName := valueOr(body.LogName, "log")
	library := valueOr(body.Library, domain.DefaultLibrary)

	if errs := validateTexts(*body.PatternSetText, patternSetName, *body.LogText, logName, library); !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}

	rc, err := s.loadRunContext(r.Context(), profile, library)
	if err != nil {
		s.writeStoreError(w, r, "load run context", err)
		return
	}
	if rc.library.Len() == 0 {
		writeError(w, http.StatusBadRequest, "library", "this install has no pattern library by that name")
		return
	}
	report := domain.Evaluate(domain.EvaluateInput{
		PatternSetText: *body.PatternSetText,
		PatternSetName: patternSetName,
		LogText:        *body.LogText,
		LogName:        logName,
		Library:        rc.library,
		Corpus:         rc.corpus,
		Settings:       rc.settings,
	})
	writeJSON(w, http.StatusOK, map[string]any{"report": reportToDTO(report)})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > 500 {
			writeError(w, http.StatusBadRequest, "limit", "limit must be a whole number between 1 and 500")
			return
		}
		limit = n
	}
	runs, err := s.store.ListRuns(r.Context(), profile, limit)
	if err != nil {
		s.writeStoreError(w, r, "list runs", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runsToDTO(runs)})
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	id, convErr := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if convErr != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "id", "the run id must be a positive whole number")
		return
	}
	run, err := s.store.GetRun(r.Context(), profile, id)
	if err != nil {
		s.writeStoreError(w, r, "get run", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": runToDTO(run)})
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	profile, err := profileID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "profile", err.Error())
		return
	}
	var body createRunRequest
	if decodeErr := decodeJSON(w, r, &body); decodeErr != nil {
		writeError(w, http.StatusBadRequest, "request", decodeErr.Error())
		return
	}
	errs := domain.FieldErrors{}
	required := map[string]bool{
		"reference":      body.Reference != nil,
		"title":          body.Title != nil,
		"patternSetText": body.PatternSetText != nil,
		"logText":        body.LogText != nil,
		"runDate":        body.RunDate != nil,
	}
	for field, present := range required {
		if !present {
			errs.Add(field, "this field is required")
		}
	}
	if !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}

	runDate, dateErr := domain.ParseDate(*body.RunDate)
	if dateErr != nil {
		writeError(w, http.StatusBadRequest, "runDate", dateErr.Error())
		return
	}
	in := domain.RunInput{
		Reference:      *body.Reference,
		Title:          *body.Title,
		PatternSetName: valueOr(body.PatternSetName, "pattern-set"),
		LogName:        valueOr(body.LogName, "log"),
		RunDate:        runDate,
		Library:        valueOr(body.Library, domain.DefaultLibrary),
		PatternSetText: *body.PatternSetText,
		LogText:        *body.LogText,
	}
	if errs := in.Validate(); !errs.OK() {
		writeFieldErrors(w, http.StatusBadRequest, errs)
		return
	}

	rc, err := s.loadRunContext(r.Context(), profile, in.Library)
	if err != nil {
		s.writeStoreError(w, r, "load run context", err)
		return
	}
	if rc.library.Len() == 0 {
		writeError(w, http.StatusBadRequest, "library", "this install has no pattern library by that name")
		return
	}
	report := domain.Evaluate(domain.EvaluateInput{
		PatternSetText: in.PatternSetText,
		PatternSetName: in.PatternSetName,
		LogText:        in.LogText,
		LogName:        in.LogName,
		Library:        rc.library,
		Corpus:         rc.corpus,
		Settings:       rc.settings,
	})
	saved, err := s.store.CreateRun(r.Context(), profile, in, report)
	if err != nil {
		s.writeStoreError(w, r, "create run", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"run":    runToDTO(saved),
		"report": reportToDTO(report),
	})
}

func valueOr(p *string, fallback string) string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return fallback
	}
	return *p
}
