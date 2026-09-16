package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// maxRequestBytes caps a request body. A client that sends more gets a 400
// rather than a server that reads until it runs out of memory. It is larger
// than the per-field cap in handlers.go because a request carrying a whole log
// file also carries its JSON escaping.
const maxRequestBytes = 32 << 20

// Server holds the HTTP handlers. It knows the store only through the interface
// the domain declared.
type Server struct {
	store  domain.Store
	logger *slog.Logger
	web    http.Handler
}

// Option configures a Server.
type Option func(*Server)

// WithLogger sets the logger used for server-side failures. Logging happens
// here, at the boundary; the domain is silent.
func WithLogger(l *slog.Logger) Option {
	return func(s *Server) {
		if l != nil {
			s.logger = l
		}
	}
}

// WithWebUI serves h for every path outside /api/. The web build is passed in
// rather than imported, so this package has nothing to say about how the UI is
// packaged.
func WithWebUI(h http.Handler) Option {
	return func(s *Server) { s.web = h }
}

// NewServer wires the routes.
func NewServer(store domain.Store, opts ...Option) http.Handler {
	s := &Server{store: store, logger: slog.Default()}
	for _, opt := range opts {
		opt(s)
	}

	api := http.NewServeMux()
	api.HandleFunc("GET /api/health", s.handleHealth)
	api.HandleFunc("GET /api/engine", s.handleEngine)
	api.HandleFunc("GET /api/libraries", s.handleListLibraries)
	api.HandleFunc("GET /api/patterns", s.handleListPatterns)
	api.HandleFunc("GET /api/patterns/{library}/{name}", s.handleGetPattern)
	api.HandleFunc("PUT /api/patterns/{library}/{name}", s.handleUpdatePattern)
	api.HandleFunc("PUT /api/patterns/{library}/{name}/active", s.handleSetPatternActive)
	api.HandleFunc("GET /api/rules", s.handleListRules)
	api.HandleFunc("GET /api/rules/{code}", s.handleGetRule)
	api.HandleFunc("PUT /api/rules/{code}", s.handleUpdateRule)
	api.HandleFunc("PUT /api/rules/{code}/active", s.handleSetRuleActive)
	api.HandleFunc("GET /api/settings", s.handleListSettings)
	api.HandleFunc("PUT /api/settings/{key}", s.handleUpdateSetting)
	api.HandleFunc("POST /api/reports", s.handleEvaluate)
	api.HandleFunc("GET /api/runs", s.handleListRuns)
	api.HandleFunc("POST /api/runs", s.handleCreateRun)
	api.HandleFunc("GET /api/runs/{id}", s.handleGetRun)

	// Everything under /api/ is answered in JSON, including the two failures
	// net/http answers in plain text: an unknown path and a method that is not
	// allowed on a known one. A client that parses every response as JSON must
	// not be handed "404 page not found" by the router.
	mux := http.NewServeMux()
	mux.Handle("/api/", jsonAPIErrors(api))

	// The web build, if there is one, gets everything else. It is mounted after
	// /api/, and a more specific pattern wins, so it can never shadow the API.
	if s.web != nil {
		mux.Handle("/", s.web)
	}
	return mux
}

// JSON bodies for the two router-level failures, in the same envelope every
// other error uses.
const (
	notFoundBody         = `{"errors":{"request":"no such endpoint"}}`
	methodNotAllowedBody = `{"errors":{"request":"that method is not allowed on this endpoint"}}`
)

// jsonAPIErrors rewrites net/http's plain-text 404 and 405 responses as JSON.
//
// The router produces those itself, before any handler in this package runs, so
// they cannot be written by the handlers. The Allow header the 405 carries is
// set before the status is written and is left alone.
func jsonAPIErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&jsonErrorWriter{ResponseWriter: w}, r)
	})
}

type jsonErrorWriter struct {
	http.ResponseWriter
	replaced bool
}

func (w *jsonErrorWriter) WriteHeader(code int) {
	var body string
	switch code {
	case http.StatusNotFound:
		body = notFoundBody
	case http.StatusMethodNotAllowed:
		body = methodNotAllowedBody
	default:
		w.ResponseWriter.WriteHeader(code)
		return
	}

	w.replaced = true
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.ResponseWriter.WriteHeader(code)
	if _, err := io.WriteString(w.ResponseWriter, body); err != nil {
		return
	}
}

// Write drops the plain-text body the router would have written after a status
// this wrapper has already answered in JSON.
func (w *jsonErrorWriter) Write(b []byte) (int, error) {
	if w.replaced {
		return len(b), nil
	}
	return w.ResponseWriter.Write(b)
}

// --- responses -------------------------------------------------------------

// errorBody is the shape of every non-2xx response: a map from the field that
// was wrong to what was wrong with it. Errors that belong to no field are keyed
// "request".
type errorBody struct {
	Errors domain.FieldErrors `json:"errors"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		// Marshalling a response we built ourselves should not fail. If it
		// does, say so plainly rather than send a half-written body.
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		if _, writeErr := w.Write([]byte(`{"errors":{"request":"could not encode the response"}}`)); writeErr != nil {
			return
		}
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	if _, err := w.Write(body); err != nil {
		return
	}
}

func writeFieldErrors(w http.ResponseWriter, code int, errs domain.FieldErrors) {
	writeJSON(w, code, errorBody{Errors: errs})
}

func writeError(w http.ResponseWriter, code int, field, msg string) {
	writeFieldErrors(w, code, domain.FieldErrors{field: msg})
}

// writeStoreError maps a store failure to a status code. A driver error is
// never passed to the client: it is logged here and reported as a plain 500.
func (s *Server) writeStoreError(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "request", "not found")
	case errors.Is(err, domain.ErrDuplicate):
		writeError(w, http.StatusConflict, "reference", "a saved run with this reference already exists")
	default:
		s.logger.Error("store call failed", "op", op, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "request", "the request could not be completed")
	}
}

// --- request parsing -------------------------------------------------------

// decodeJSON reads exactly one JSON object into dst.
//
// Unknown fields are rejected rather than ignored: a client sending "patternSet"
// as "patterns" should be told it was misspelled, not have the pattern set
// silently blanked.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("the request body is not valid JSON for this endpoint: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("the request body must hold exactly one JSON object")
	}
	return nil
}

// profileID reads the profile from the X-Profile-Id header, defaulting to the
// single profile a one-machine install uses. Every store call takes it, and
// every query filters on it.
func profileID(r *http.Request) (int64, error) {
	raw := r.Header.Get("X-Profile-Id")
	if raw == "" {
		return domain.DefaultProfileID, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("X-Profile-Id must be a positive whole number, got %q", raw)
	}
	return id, nil
}
