package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

func newTestServer(t *testing.T) (http.Handler, *fakeStore) {
	t.Helper()
	store := newFakeStore()
	return NewServer(store), store
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("the body is not JSON: %v\n%s", err, w.Body.String())
	}
	return out
}

func wantStatus(t *testing.T, w *httptest.ResponseRecorder, code int) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("status %d, want %d; body: %s", w.Code, code, w.Body.String())
	}
}

// Every non-2xx answer is a JSON object keyed by the field that was wrong.
func wantFieldError(t *testing.T, w *httptest.ResponseRecorder, field string) {
	t.Helper()
	body := decode(t, w)
	errs, ok := body["errors"].(map[string]any)
	if !ok {
		t.Fatalf("the error body has no errors object: %s", w.Body.String())
	}
	if _, named := errs[field]; !named {
		t.Errorf("the rejection does not name %q: %s", field, w.Body.String())
	}
}

func TestHealthNamesTheEngine(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/health", "")
	wantStatus(t, w, http.StatusOK)
	if got := decode(t, w)["engine"]; got != domain.EngineName() {
		t.Errorf("health says engine %v", got)
	}
}

func TestEngineEndpointCarriesTheDivergences(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/engine", "")
	wantStatus(t, w, http.StatusOK)
	engine, ok := decode(t, w)["engine"].(map[string]any)
	if !ok {
		t.Fatalf("no engine object: %s", w.Body.String())
	}
	if engine["module"] != domain.EngineModule || engine["version"] != domain.EngineVersion {
		t.Errorf("engine = %v", engine)
	}
	if engine["targetEngine"] != domain.TargetEngine {
		t.Errorf("the endpoint does not name the engine it is being compared against: %v", engine)
	}
	divergences, ok := engine["divergences"].([]any)
	if !ok || len(divergences) != len(domain.KnownCompileDivergences) {
		t.Errorf("divergences = %v", engine["divergences"])
	}
}

func TestListPatternsPagesAndCounts(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/patterns?library=ecs-v1&limit=2", "")
	wantStatus(t, w, http.StatusOK)
	body := decode(t, w)
	patterns, _ := body["patterns"].([]any)
	if len(patterns) != 2 {
		t.Errorf("a page of 2 returned %d", len(patterns))
	}
	if body["total"].(float64) != 5 {
		t.Errorf("total = %v, want 5", body["total"])
	}
	first, _ := patterns[0].(map[string]any)
	if first["source"] != "seed" || first["isDefault"] != true {
		t.Errorf("a screen cannot tell a shipped definition from an edited one: %v", first)
	}
}

func TestListPatternsRejectsBadPaging(t *testing.T) {
	h, _ := newTestServer(t)
	for _, tc := range []struct{ query, field string }{
		{"limit=0", "limit"},
		{"limit=abc", "limit"},
		{"limit=1001", "limit"},
		{"offset=-1", "offset"},
		{"search=" + strings.Repeat("x", 65), "search"},
		{"library=" + strings.Repeat("x", 41), "library"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			w := do(t, h, http.MethodGet, "/api/patterns?"+tc.query, "")
			wantStatus(t, w, http.StatusBadRequest)
			wantFieldError(t, w, tc.field)
		})
	}
}

func TestUpdatePatternFlipsProvenance(t *testing.T) {
	h, store := newTestServer(t)
	w := do(t, h, http.MethodPut, "/api/patterns/ecs-v1/WORD",
		`{"definition":"[a-z]+","citation":"my own, written on Tuesday"}`)
	wantStatus(t, w, http.StatusOK)
	pattern := decode(t, w)["pattern"].(map[string]any)
	if pattern["source"] != "user" || pattern["isDefault"] != false {
		t.Errorf("a write did not flip provenance: %v", pattern)
	}
	got, err := store.GetPattern(t.Context(), domain.DefaultProfileID, "ecs-v1", "WORD")
	if err != nil || got.Definition != "[a-z]+" {
		t.Errorf("the store holds %q (%v)", got.Definition, err)
	}
}

func TestUpdatePatternRejectsBadInput(t *testing.T) {
	h, _ := newTestServer(t)
	tests := []struct{ name, path, body, field string }{
		{"no definition", "/api/patterns/ecs-v1/WORD", `{"citation":"x"}`, "definition"},
		{"no citation", "/api/patterns/ecs-v1/WORD", `{"definition":"x"}`, "citation"},
		{"an empty definition", "/api/patterns/ecs-v1/WORD", `{"definition":"","citation":"x"}`, "definition"},
		{"an impossible pattern name", "/api/patterns/ecs-v1/no%20space", `{"definition":"x","citation":"y"}`, "name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, h, http.MethodPut, tc.path, tc.body)
			wantStatus(t, w, http.StatusBadRequest)
			wantFieldError(t, w, tc.field)
		})
	}
}

// A client that misspells a field is told so rather than having it silently
// blanked.
func TestUnknownFieldsAreRejected(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodPut, "/api/patterns/ecs-v1/WORD",
		`{"definition":"x","citation":"y","source":"seed"}`)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "request")
}

func TestARowThatIsNotThereIsA404InJSON(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/patterns/ecs-v1/NOSUCHPATTERN", "")
	wantStatus(t, w, http.StatusNotFound)
	wantFieldError(t, w, "request")
}

func TestAnUnknownEndpointAndAWrongMethodAreJSONToo(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/nothing-here", "")
	wantStatus(t, w, http.StatusNotFound)
	wantFieldError(t, w, "request")

	w = do(t, h, http.MethodDelete, "/api/rules", "")
	wantStatus(t, w, http.StatusMethodNotAllowed)
	wantFieldError(t, w, "request")
}

func TestUpdateRuleValidatesTheTier(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodPut, "/api/rules/"+domain.CodeLineFellThrough,
		`{"title":"t","tier":9,"leavesOpen":"l"}`)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "tier")

	w = do(t, h, http.MethodPut, "/api/rules/"+domain.CodeLineFellThrough,
		`{"title":"a new wording","tier":3,"leavesOpen":"a new caveat"}`)
	wantStatus(t, w, http.StatusOK)
	rule := decode(t, w)["rule"].(map[string]any)
	if rule["source"] != "user" {
		t.Errorf("editing a rule did not flip its provenance: %v", rule)
	}
}

func TestRetiringARuleGoesThroughTheActiveEndpoint(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodPut, "/api/rules/"+domain.CodeLineFellThrough+"/active", `{}`)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "active")

	w = do(t, h, http.MethodPut, "/api/rules/"+domain.CodeLineFellThrough+"/active", `{"active":false}`)
	wantStatus(t, w, http.StatusOK)
	if decode(t, w)["rule"].(map[string]any)["active"] != false {
		t.Error("the rule was not retired")
	}
}

func TestUpdateSettingRefusesAValueTheAppCannotHonour(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodPut, "/api/settings/"+domain.SettingMatchBudgetMs, `{"valueInt":0}`)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "valueInt")

	w = do(t, h, http.MethodPut, "/api/settings/no_such_setting", `{"valueInt":5}`)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "key")

	w = do(t, h, http.MethodPut, "/api/settings/"+domain.SettingMatchBudgetMs, `{"valueInt":500}`)
	wantStatus(t, w, http.StatusOK)
	if decode(t, w)["setting"].(map[string]any)["source"] != "user" {
		t.Error("changing a setting did not flip its provenance")
	}
}

const testPatternSet = `%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}
`

const testLog = `10.0.0.7 GET 200
10.0.0.8 POST 201
health-check ok
`

func TestEvaluateReturnsAReportThatNamesItsEngine(t *testing.T) {
	h, _ := newTestServer(t)
	body := mustJSON(t, map[string]any{
		"patternSetText": testPatternSet,
		"patternSetName": "patterns.txt",
		"logText":        testLog,
		"logName":        "app.log",
		"library":        domain.LibraryECSv1,
	})
	w := do(t, h, http.MethodPost, "/api/reports", body)
	wantStatus(t, w, http.StatusOK)

	report := decode(t, w)["report"].(map[string]any)
	if report["engine"] != domain.EngineName() {
		t.Errorf("the report does not name the engine: %v", report["engine"])
	}
	if !strings.Contains(report["engineNote"].(string), domain.TargetEngine) {
		t.Errorf("the report does not say which engine it is NOT: %v", report["engineNote"])
	}
	if report["matched"].(float64) != 2 || report["unmatched"].(float64) != 1 {
		t.Errorf("matched %v, unmatched %v", report["matched"], report["unmatched"])
	}
	if report["coverageKnown"] != true || report["coverage"] != "66.66%" {
		t.Errorf("coverage = %v (known %v)", report["coverage"], report["coverageKnown"])
	}
	if report["coverageNumerator"] == "" || report["coverageDenominator"] == "" {
		t.Error("the ratio does not name its two sides")
	}
	clusters := report["clusters"].([]any)
	if len(clusters) != 1 {
		t.Fatalf("clusters = %v", clusters)
	}
	if clusters[0].(map[string]any)["shape"] != "health-check ok" {
		t.Errorf("shape = %v", clusters[0])
	}
}

// The case the whole app exists to get right: an unmodelled configuration
// carries no percentage, on the wire as well as on the page.
func TestEvaluateWithholdsCoverageForAnUnmodelledConfiguration(t *testing.T) {
	h, _ := newTestServer(t)
	conf := `filter {
  if [type] == "nginx" {
    grok { match => { "message" => "%{IPV4:client.ip} %{WORD:verb} %{NONNEGINT:status}" } }
  }
}`
	body := mustJSON(t, map[string]any{"patternSetText": conf, "logText": testLog})
	w := do(t, h, http.MethodPost, "/api/reports", body)
	wantStatus(t, w, http.StatusOK)

	report := decode(t, w)["report"].(map[string]any)
	if report["modelled"] != false {
		t.Error("a conditional was modelled as an ordered list")
	}
	if report["coverageKnown"] != false {
		t.Errorf("coverageKnown = %v", report["coverageKnown"])
	}
	if report["coverage"] != "—" {
		t.Errorf("coverage renders as %v", report["coverage"])
	}
	if report["coverageBp"].(float64) != float64(domain.ShareUnknown) {
		t.Errorf("coverageBp = %v", report["coverageBp"])
	}
	codes := findingCodes(report)
	if !contains(codes, domain.CodeConfigConditional) {
		t.Errorf("findings = %v", codes)
	}
}

func TestEvaluateReportsACompileFailureAsItsOwnThing(t *testing.T) {
	h, _ := newTestServer(t)
	body := mustJSON(t, map[string]any{
		"patternSetText": testPatternSet + `\h{32}` + "\n",
		"logText":        testLog,
	})
	w := do(t, h, http.MethodPost, "/api/reports", body)
	wantStatus(t, w, http.StatusOK)
	report := decode(t, w)["report"].(map[string]any)

	codes := findingCodes(report)
	if !contains(codes, domain.CodePatternCompileFailed) {
		t.Fatalf("findings = %v", codes)
	}
	if contains(codes, domain.CodePatternNeverFired) {
		t.Error("a pattern that never compiled was also reported as never fired")
	}
	if report["partialSet"] != true {
		t.Error("the report does not say its coverage is over part of the set")
	}
	entries := report["entries"].([]any)
	second := entries[1].(map[string]any)
	if second["compiled"] != false || second["status"] != "refused" {
		t.Errorf("entry 2 = %v", second)
	}
	if second["reason"] == "" {
		t.Error("the entry does not say why it would not build")
	}
}

func TestEvaluateRejectsBadInput(t *testing.T) {
	h, _ := newTestServer(t)
	tests := []struct{ name, body, field string }{
		{"no pattern set", `{"logText":"x"}`, "patternSetText"},
		{"no log", `{"patternSetText":"%{WORD:w}"}`, "logText"},
		{"an empty pattern set", `{"patternSetText":"   ","logText":"x"}`, "patternSetText"},
		{"an empty log", `{"patternSetText":"%{WORD:w}","logText":""}`, "logText"},
		{"a library name longer than the column", `{"patternSetText":"%{WORD:w}","logText":"x","library":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`, "library"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := do(t, h, http.MethodPost, "/api/reports", tc.body)
			wantStatus(t, w, http.StatusBadRequest)
			wantFieldError(t, w, tc.field)
		})
	}
}

func TestEvaluateRefusesALibraryThisInstallDoesNotHave(t *testing.T) {
	h, _ := newTestServer(t)
	body := mustJSON(t, map[string]any{
		"patternSetText": testPatternSet, "logText": testLog, "library": "no-such-library",
	})
	w := do(t, h, http.MethodPost, "/api/reports", body)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "library")
}

func TestCreateRunSavesAndRefusesTheSampleMarker(t *testing.T) {
	h, _ := newTestServer(t)
	body := mustJSON(t, map[string]any{
		"reference": "RUN-0001", "title": "Tuesday's set",
		"patternSetText": testPatternSet, "patternSetName": "patterns.txt",
		"logText": testLog, "logName": "app.log",
		"library": domain.LibraryECSv1, "runDate": "2026-09-16",
	})
	w := do(t, h, http.MethodPost, "/api/runs", body)
	wantStatus(t, w, http.StatusCreated)
	saved := decode(t, w)["run"].(map[string]any)
	if saved["isSample"] != false {
		t.Error("a real run was marked as a sample")
	}
	if saved["engine"] != domain.EngineName() {
		t.Errorf("the saved run does not record its engine: %v", saved["engine"])
	}

	// The same reference twice is a conflict, not a silent overwrite.
	w = do(t, h, http.MethodPost, "/api/runs", body)
	wantStatus(t, w, http.StatusConflict)

	// And the sample badge cannot be taken by real work.
	sample := mustJSON(t, map[string]any{
		"reference": domain.SampleReferencePrefix + "9999", "title": "not a sample really",
		"patternSetText": testPatternSet, "logText": testLog, "runDate": "2026-09-16",
	})
	w = do(t, h, http.MethodPost, "/api/runs", sample)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "reference")
}

func TestCreateRunValidatesTheDate(t *testing.T) {
	h, _ := newTestServer(t)
	body := mustJSON(t, map[string]any{
		"reference": "RUN-0002", "title": "t",
		"patternSetText": testPatternSet, "logText": testLog, "runDate": "2026-13-01",
	})
	w := do(t, h, http.MethodPost, "/api/runs", body)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "runDate")
}

func TestGetRunRejectsANonsenseID(t *testing.T) {
	h, _ := newTestServer(t)
	w := do(t, h, http.MethodGet, "/api/runs/abc", "")
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "id")
}

// A driver error never reaches a client.
func TestAStoreFailureIsA500WithNoDetail(t *testing.T) {
	h, store := newTestServer(t)
	store.failWith = errors.New("SQLITE_CORRUPT: the database disk image is malformed")
	w := do(t, h, http.MethodGet, "/api/rules", "")
	wantStatus(t, w, http.StatusInternalServerError)
	if strings.Contains(w.Body.String(), "SQLITE_CORRUPT") {
		t.Errorf("the driver error reached the client: %s", w.Body.String())
	}
}

func TestAnotherProfileSeesNothing(t *testing.T) {
	h, _ := newTestServer(t)
	r := httptest.NewRequest(http.MethodGet, "/api/patterns", nil)
	r.Header.Set("X-Profile-Id", "2")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	wantStatus(t, w, http.StatusOK)
	if got := decode(t, w)["total"].(float64); got != 0 {
		t.Errorf("profile 2 sees %v patterns", got)
	}

	r = httptest.NewRequest(http.MethodGet, "/api/patterns", nil)
	r.Header.Set("X-Profile-Id", "not-a-number")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	wantStatus(t, w, http.StatusBadRequest)
	wantFieldError(t, w, "profile")
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(v); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.String()
}

func findingCodes(report map[string]any) []string {
	out := []string{}
	for _, f := range report["findings"].([]any) {
		out = append(out, fmt.Sprint(f.(map[string]any)["code"]))
	}
	return out
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
