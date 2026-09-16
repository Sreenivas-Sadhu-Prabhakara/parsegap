# parsegap

Test a grok pattern set against a real log file before you ship it.

Point it at the patterns and at a log, and it tells you what share of the lines
each pattern matched, which patterns never fired, which ones would not compile at
all, which lines fell through — grouped into normalised shapes with counts and
real example lines — and which declared fields came back empty.

One binary. No server to install, no container, no key, no network.

```
parsegap fixtures/nginx.conf fixtures/access.log
```

```
nginx.conf:7: pattern  PGP-PAT-NEVER-FIRED  pattern 3 compiled and was tried against 3 lines, and won none of them
        | %{SYSLOGTIMESTAMP:timestamp} %{SYSLOGHOST:[host][hostname]} %{DATA:[process][name]}: %{GREEDYDATA:message}
        means:       The pattern compiled and was tried, and no line in this log reached it.
        leaves open: A pattern can be silent because the traffic that needs it is absent from this
                     sample, or because an earlier pattern in the list matched those lines first,
                     or because an attempt ran out of budget before this pattern was reached. This
                     report does not distinguish them, the count beside the finding is the number
                     of lines the pattern was actually answered on, and none of the three is a
                     reason to delete the pattern.

access.log:4: lines    PGP-LINE-FELL-THROUGH  2 lines of this shape reached the end of the set without matching: health-check ok
        | health-check ok
        means:       Lines of this shape reached the end of the list without matching anything.
        leaves open: Lines are grouped by a normalised shape, so two genuinely different messages
                     that normalise alike are counted together. The exemplar is one real line; the
                     count is of the shape.

  ... two more findings ...

access.log: 4 findings over 6 lines, from 18 active rules
  1 a pattern cannot do its job; 2 a line the set does not cover; 1 a field that is declared and not filled
  coverage: 50.00%
            = 3 ÷ 6  (lines a pattern matched ÷ lines the run answered)
  lines:    3 matched, 3 unmatched, 0 abandoned on budget, 0 never examined
  patterns: 3 in the set, 3 compiled, 2 fired, 0 did not compile
  library:  ecs-v1, 26 names reached out of 362 active patterns shipped
  fall-through shapes, most common first:
         2  health-check ok
            access.log:4: health-check ok
            access.log:5: health-check ok
         1  {"…":"…","…":"…","…":"…"}
            access.log:6: {"ts":"2026-09-16T10:00:09Z","level":"info","msg":"cache warmed"}
  Matched with github.com/dlclark/regexp2 v1.12.0, a backtracking engine in
  Go. Logstash matches with Joni (a Java port of Oniguruma). They are
  different engines and can disagree, so this report says what this engine
  did, not what your pipeline will do.
```

Exit status is `0` when nothing came back, `1` when something did, and `2` when
something went wrong, so it drops into a script you already have.

## Why it exists

`_grokparsefailure` tells you a line failed, after the fact, in production, one
line at a time. This tells you before the deploy, from a file of real lines you
already have.

## Which engine does the matching

A grok pattern is a regular expression, and regular-expression engines are not
interchangeable.

Go's standard library is RE2: no lookbehind, no lookahead, no atomic groups. The
shipped library uses all three — `%{BASE10NUM}` opens with `(?<![0-9.+-])(?>`
and `%{IPV4}` with `(?<![0-9])`, and `%{NUMBER}` and `%{TIMESTAMP_ISO8601}` are
built on those — so RE2 compiles 197 of the 362 ecs-v1 patterns and 187 of the
317 legacy ones. A tool built on it would fail on the first real configuration it
was pointed at.

So the matching here is done by **github.com/dlclark/regexp2**, a backtracking
engine in pure Go, which compiles 361 of 362 and 315 of 317. The three it does
not are named in the report and on the library screen, with the reason for each,
and a test runs the whole shipped library through the engine on every build so
that list cannot go stale.

**It is not the engine Logstash runs.** Logstash matches with Joni, a Java port
of Oniguruma. The two can disagree — over `\h`, over nested repetition, over
duplicate named capture groups — and either disagreement can flip a line between
matched and unmatched. Every report says which engine produced it, and none of
them claims to predict what your pipeline will do.

## What it reads

An **ordered pattern set**, evaluated first-match-wins, which is what a single
grok filter does because `break_on_match` defaults to true. Two forms:

* a Logstash `grok { match => { ... } }` block, in either the hash or the flat
  array form, with `pattern_definitions` read and applied;
* a plain list, one expression per line, with `#` comments.

If the configuration holds a conditional, a second grok filter, another filter
plugin, `break_on_match => false`, a `patterns_dir` it has not been given, or
more than one source field, the report says so, names why, and prints **no
coverage figure at all**. Ignoring a conditional would overstate coverage,
because patterns that would never be reached at runtime would be counted as live.

## Quickstart

```
go build -o parsegap ./backend/cmd/server

# check a pattern set against one or more logs
./parsegap patterns.conf access.log error.log

# use the older short-name library instead of the ECS one
./parsegap --library legacy patterns.conf access.log

# or serve, on localhost, with no files named
./parsegap                    # http://127.0.0.1:8080
./parsegap --seed=demo        # ... with three made-up runs to look at
```

With no files named it serves a JSON API under `/api/`. The browser interface is
built separately, by `scripts/build-web.sh`, which writes the published page into
`docs/`; the binary serves whatever has been copied into
`backend/cmd/server/webdist/`, and what is checked in there is a placeholder page
that says so. A fresh clone therefore serves the API and nothing else.

The database is one SQLite file. Point `--db` at a path and it is created,
migrated and seeded on first use; with no `--db` it goes under your own config
directory. There is nothing to install and nothing to start.

## The pattern library

The whole of Logstash's shipped grok library is in the binary: 362 ecs-v1
patterns and 317 legacy ones, copied byte for byte from
**logstash-patterns-core v4.3.4** (Apache License, Version 2.0). That project's
LICENSE and NOTICE are kept beside the files in `db/grok/`, and
`db/grok/PROVENANCE.md` says where each one came from. A test reads the files
back and fails if any shipped definition has drifted from the line it cites.

Every pattern is editable. Edit one and it becomes yours: a later version of this
program can correct a definition you never touched, and will never write over one
you changed. A pattern that is in the way is retired rather than deleted, so the
next start does not put it back.

## What a finding carries

Every finding names a place in your own input — the pattern set and the line
inside it, or the log and the line inside it — says what it means, and says what
it does **not** settle. That last part is a column in the database, not a
sentence in the code, so a reader who thinks it overstates or understates the
case can change it.

A pattern that did not compile is reported as its own kind of finding and is
never counted as a pattern that matched nothing. Neither is a pattern the run
never got an answer from, because every attempt on it — or on an earlier pattern
in the list — ran out of budget: zero hits is a measurement only when a
measurement was taken. A line whose matching ran past its budget is counted apart
from the unmatched lines, and a line the run never reached is counted apart
again. Both are left out of the coverage denominator entirely, which is why the
denominator is the lines the run answered rather than the lines it examined.

## Honest limits

<!-- limits:start -->
- This is a pre-flight check on a pattern set, not a replacement for watching _grokparsefailure in the pipeline you actually run.
- Matching is done by github.com/dlclark/regexp2, which is not the engine Logstash runs, so a line can match here and not there, or there and not here.
- It reads one grok filter as an ordered, first-match-wins list; a configuration with a conditional, a second grok filter, another filter plugin in the same filter section, no grok filter it can find at all, or break_on_match set to false is reported as not modelled and gets no coverage figure at all. Plugins in the input and output sections are not filters and are walked past.
- It reads a quoted string in a configuration exactly as a default Logstash does, which is to process no escape sequences at all, so a pipeline that turns config.support_escapes on compiles a different expression from the one tested here.
- A line whose matching ran past its budget was neither matched nor ruled out, so it is left out of the coverage figure rather than counted against the pattern set, and the figure says how many were left out.
- Three patterns in the shipped library do not compile on this engine; they are named on screen, never counted as a pattern that fired nothing.
- It does not convert captured values, so a value that would fail an int or float conversion at runtime is reported here as a value that arrived.
- Everything it says is about the lines in the file you gave it, and nothing about traffic that is not in that file.
- Your data is in one SQLite file on your own machine, nothing here copies it anywhere, and there is no backup, so copying that file is your job.
- It holds one person's library and runs, on one machine, with no account and no second person.
<!-- limits:end -->

Copying the database is a `cp` of that one file while the program is not running.
There is no export and no restore, so nothing here calls anything a backup.

## Trying it without typing anything

`fixtures/` holds four pairs of files, one per kind of answer: a set that comes
back with nothing at all, an ordinary run, a set with two patterns that cannot
be built, and a configuration with a branch in it that therefore carries no
coverage figure. `fixtures/README.md` says which is which.

## Building it

```
scripts/verify.sh          # the gate: everything below has to pass
scripts/test.sh            # go test only
scripts/build-web.sh       # the browser demonstration and the landing page
go run ./scripts/gendemo   # regenerate the sample runs and the parity fixture
python3 scripts/gen_reference_seed.py   # regenerate the seeded corpus from db/grok/
```

## Licence

MIT, in `LICENSE`. The pattern files under `db/grok/` are somebody else's work
and keep their own licence and notice.
