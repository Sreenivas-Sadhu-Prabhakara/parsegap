// Command parsegap tests a set of grok patterns against a real log file, before
// the pattern set goes anywhere near a pipeline, and reports what it finds.
//
// It runs two ways from the same binary and the same pattern library:
//
//	parsegap patterns.conf app.log [more.log ...]   run them and print the report
//	parsegap                                        serve the interface on localhost
//
// The first file named is the pattern set -- a Logstash grok filter block, or a
// plain list with one expression per line. Every file after it is a log to run
// the set against.
//
// What comes back, per run: what share of the lines each pattern matched, which
// patterns never fired, which patterns could not be built at all, which lines
// fell through (grouped into normalised shapes, with counts and real exemplars),
// which lines ran past their matching budget, and which declared fields arrived
// empty. Every finding names the place in your input it is about and says what
// it does NOT settle.
//
// WHICH ENGINE. The matching is done by github.com/dlclark/regexp2, a
// backtracking engine in Go. Logstash matches with Joni, a Java port of
// Oniguruma. They are different engines and can disagree, so nothing this
// program prints is a prediction of what your pipeline will do -- the engine is
// named on every report for that reason.
//
// On every start it applies any unapplied migrations, then applies the reference
// seed, and only then does anything else. A start that cannot migrate or seed
// exits non-zero rather than working against a schema it is not sure of.
//
// The database is one SQLite file. There is nothing to install and nothing to
// start: point --db at a path, and if it does not exist yet it is created,
// migrated and seeded on the first run.
//
// Nothing here opens a network connection to anything. The whole pattern library
// is in db/seed/reference.sql, inside the binary.
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/api"
	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/store"
)

// webAssets holds the compiled browser interface. The build script writes the
// web build into this directory before the binary is compiled; the file checked
// in is a placeholder that says so, so the server still builds and runs before
// the interface has ever been built.
//
//go:embed all:webdist
var webAssets embed.FS

const webAssetsDir = "webdist"

// minSQLiteVersion is the oldest library this app's SQL is valid against.
//
// It is not a guess. db/seed/reference.sql is written as
// ON CONFLICT ... DO UPDATE ... WHERE, which arrived in SQLite 3.24.0, and
// backend/store uses RETURNING, which arrived in 3.35.0. On anything older the
// seed would not parse, so the server says which library it actually has.
var minSQLiteVersion = [3]int{3, 35, 0}

// Exit codes. The command-line mode follows the convention every other checker
// a developer already runs follows: nothing found is 0, something found is 1,
// and something went wrong is 2.
const (
	exitClean    = 0
	exitFindings = 1
	exitError    = 2
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		addr     = flag.String("addr", "127.0.0.1:8080", "address to listen on; localhost by default")
		dbPath   = flag.String("db", defaultDBPath(), "path to the SQLite database file; it is created if it does not exist")
		seedMode = flag.String("seed", string(store.SeedNone), "which seeds to apply: none or demo")
		// The fourth flag exists because the library is not a preference, it is
		// part of what a run means: a pattern set written for ecs-v1 does not
		// resolve against legacy, and a report that silently used the wrong one
		// would be wrong about every name in it.
		library = flag.String("library", domain.DefaultLibrary, "which shipped pattern library to resolve %{NAME} against: ecs-v1 or legacy")
	)
	flag.Usage = usage
	flag.Parse()

	if strings.TrimSpace(*dbPath) == "" {
		slog.Error("no database: pass --db with a path to a SQLite file")
		return exitError
	}
	mode, err := store.ParseSeedMode(*seedMode)
	if err != nil {
		slog.Error("bad flag", "err", err)
		return exitError
	}
	if !domain.ValidLibraryName(*library) {
		slog.Error("bad flag", "err", "--library must be 1 to 40 characters with no leading or trailing space")
		return exitError
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	db, err := open(startCtx, *dbPath, mode)
	if err != nil {
		slog.Error("start", "err", err)
		return exitError
	}
	defer db.Close()

	// Files named on the command line put this in checking mode. No files, and
	// it serves.
	if files := flag.Args(); len(files) > 0 {
		code, err := checkFiles(ctx, db, os.Stdout, *library, files)
		if err != nil {
			slog.Error("run", "err", err)
			return exitError
		}
		return code
	}

	if err := serve(ctx, db, *addr); err != nil {
		slog.Error("server stopped", "err", err)
		return exitError
	}
	return exitClean
}

func usage() {
	out := flag.CommandLine.Output()
	fmt.Fprintf(out, `parsegap: test a grok pattern set against a real log before you ship it.

  parsegap PATTERNS LOG [LOG ...]   run the set against each log and print the report
  parsegap                          serve the interface on localhost

PATTERNS is a Logstash grok filter block or a plain list, one expression per
line. The set is evaluated as an ORDERED list, first match wins, which is what a
single grok filter does. If the configuration holds a conditional, a second grok
filter, another filter plugin or break_on_match => false, the report says so and
prints no coverage figure, because a percentage of it would not describe your
pipeline.

Matching is done by %s %s, a backtracking engine in Go.
Logstash matches with %s. They can disagree,
so this is a pre-flight check on a pattern set, not a prediction of what your
pipeline will do and not a replacement for watching _grokparsefailure.

Exit status: %%d when nothing was found, %%d when something was, %%d on a failure.

Flags:
`, domain.EngineModule, domain.EngineVersion, domain.TargetEngine)
	fmt.Fprintf(out, "")
	fmt.Fprintf(out, "")
	flag.PrintDefaults()
}

// checkFiles is the command-line mode.
//
// The first file named is the pattern set; every file after it is a log to run
// it against. Nothing is saved: a run from the command line is a question, not a
// record. The exit status is the answer to "did anything come back", which is
// what a script downstream of this wants to branch on.
func checkFiles(ctx context.Context, db *store.SQLite, out io.Writer, library string, files []string) (int, error) {
	if len(files) < 2 {
		return exitError, fmt.Errorf("name a pattern set and at least one log file: parsegap PATTERNS LOG [LOG ...]")
	}
	patternSetPath, logPaths := files[0], files[1:]

	patternSet, readErr := os.ReadFile(patternSetPath)
	if readErr != nil {
		return exitError, fmt.Errorf("read %s: %w", patternSetPath, readErr)
	}

	patterns, err := allPatterns(ctx, db, library)
	if err != nil {
		return exitError, err
	}
	lib := domain.NewLibrary(library, patterns)
	if lib.Len() == 0 {
		return exitError, fmt.Errorf("this install has no pattern library called %q", library)
	}
	rules, err := db.ListRules(ctx, domain.DefaultProfileID, true)
	if err != nil {
		return exitError, err
	}
	settings, err := db.ListSettings(ctx, domain.DefaultProfileID)
	if err != nil {
		return exitError, err
	}
	corpus := domain.NewRuleSet(rules)
	runSettings := domain.RunSettingsFrom(settings)

	found := 0
	for _, logPath := range logPaths {
		logText, readErr := os.ReadFile(logPath)
		if readErr != nil {
			return exitError, fmt.Errorf("read %s: %w", logPath, readErr)
		}
		report := domain.Evaluate(domain.EvaluateInput{
			PatternSetText: string(patternSet),
			PatternSetName: filepath.Base(patternSetPath),
			LogText:        string(logText),
			LogName:        filepath.Base(logPath),
			Library:        lib,
			Corpus:         corpus,
			Settings:       runSettings,
		})
		if _, err := io.WriteString(out, report.Text(domain.TextOptions{Verbose: true})); err != nil {
			return exitError, err
		}
		found += report.Count()
		if report.LogTooLarge || report.PatternSetTooLarge {
			// A file nothing read is not a clean file. Reporting it as one is
			// the worst answer available, so it is an error status even though
			// there are no findings to show.
			return exitError, fmt.Errorf("%s was not read: %s", logPath, report.NeutralReason)
		}
	}
	if found > 0 {
		return exitFindings, nil
	}
	return exitClean, nil
}

// allPatterns reads a whole library out of the store, a page at a time. Reading
// only the first page would silently turn every name after it into an unknown
// one, which is the kind of wrong this app exists not to be.
func allPatterns(ctx context.Context, db *store.SQLite, library string) ([]domain.GrokPattern, error) {
	out := []domain.GrokPattern{}
	for {
		page, err := db.ListPatterns(ctx, domain.DefaultProfileID, domain.PatternQuery{
			Library:        library,
			IncludeRetired: true,
			Limit:          domain.MaxPatternLimit,
			Offset:         len(out),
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

// serve runs the HTTP API and the browser interface until the context is
// cancelled.
func serve(ctx context.Context, db *store.SQLite, addr string) error {
	web, err := webHandler()
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           api.NewServer(db, api.WithLogger(slog.Default()), api.WithWebUI(web)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		WriteTimeout:      300 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		slog.Info("listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

// open connects, migrates and seeds, in that order, and says which SQLite
// library did it.
func open(ctx context.Context, dbPath string, mode store.SeedMode) (*store.SQLite, error) {
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	version, err := db.Version(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	slog.Info("database", "path", dbPath, "engine", "sqlite", "version", version)
	if err := checkSQLiteVersion(version); err != nil {
		db.Close()
		return nil, err
	}

	applied, err := store.Migrate(ctx, db.DB())
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if len(applied) > 0 {
		slog.Info("migrations applied", "versions", applied)
	}

	if err := store.Seed(ctx, db.DB(), mode); err != nil {
		db.Close()
		return nil, fmt.Errorf("seed: %w", err)
	}
	if mode == store.SeedDemo {
		slog.Warn("sample data was applied; every saved run whose reference begins with " +
			domain.SampleReferencePrefix + " is made up")
	}
	return db, nil
}

// checkSQLiteVersion refuses to run against a library whose SQL this app's files
// are not valid against. It is checked at start rather than assumed, because the
// failure it prevents would otherwise arrive as an unreadable parse error in the
// middle of a seed file.
func checkSQLiteVersion(version string) error {
	got, err := parseSQLiteVersion(version)
	if err != nil {
		return err
	}
	for i := range got {
		if got[i] > minSQLiteVersion[i] {
			return nil
		}
		if got[i] < minSQLiteVersion[i] {
			return fmt.Errorf("this build carries SQLite %s, and the SQL in db/ needs %d.%d.%d or newer",
				version, minSQLiteVersion[0], minSQLiteVersion[1], minSQLiteVersion[2])
		}
	}
	return nil
}

func parseSQLiteVersion(version string) ([3]int, error) {
	var out [3]int
	parts := strings.SplitN(strings.TrimSpace(version), ".", 3)
	if len(parts) != 3 {
		return out, fmt.Errorf("cannot read the SQLite version %q", version)
	}
	for i, p := range parts {
		var n int
		if _, err := fmt.Sscanf(p, "%d", &n); err != nil {
			return out, fmt.Errorf("cannot read the SQLite version %q: %w", version, err)
		}
		out[i] = n
	}
	return out, nil
}

// defaultDBPath is where the database lives when nobody says otherwise: a
// directory named after this program under the user's own config directory,
// which is ~/Library/Application Support on macOS and $XDG_CONFIG_HOME (or
// ~/.config) on Linux.
//
// The name comes from the main module's path rather than from a string typed in
// here, so a copy of this template carries its own name without anyone having to
// remember to change it.
func defaultDBPath() string {
	name := moduleName()
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		// No config directory to speak of: fall back to the working directory
		// rather than inventing an absolute path somewhere the user cannot see.
		return name + ".db"
	}
	return filepath.Join(dir, name, name+".db")
}

// moduleName is the last element of the main module's path, or "parsegap" if the
// binary carries no build information.
func moduleName() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Path == "" {
		return "parsegap"
	}
	parts := strings.Split(info.Main.Path, "/")
	last := parts[len(parts)-1]
	if last == "" {
		return "parsegap"
	}
	return last
}

// webHandler serves the embedded browser interface. A path that names no file
// falls back to index.html, so a deep link into the interface loads it rather
// than returning a 404.
func webHandler() (http.Handler, error) {
	assets, err := fs.Sub(webAssets, webAssetsDir)
	if err != nil {
		return nil, fmt.Errorf("read the embedded web build: %w", err)
	}
	files := http.FileServerFS(assets)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "." {
			name = "index.html"
		}
		if _, err := fs.Stat(assets, name); err != nil {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	}), nil
}
