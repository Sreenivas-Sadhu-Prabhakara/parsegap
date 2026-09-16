#!/usr/bin/env bash
#
# check_explainer.sh — prove that the figures printed in the explainer are the
# figures this program produces.
#
# A page that shows a worked example is only worth reading while the example is
# still true. So every figure in explainer/index.html that is meant to be
# reproducible carries a data-repro attribute naming what produces it, and this
# script starts the real server against the demo seed, asks the API for each of
# those things, and compares.
#
# Nothing here re-implements the checker: every expected value is read back out
# of the running service, so a change in the Go code shows up as a mismatch
# rather than being quietly mirrored.
#
# The data-repro key forms:
#
#   engine:name                     the regular-expression library that matched
#   engine:target                   the engine Logstash runs, which is not that one
#   engine:divergences              how many shipped patterns this engine refuses
#   corpus:rules:active             how many finding rules are in use
#   corpus:rules:total              how many the corpus carries in all
#   corpus:patterns:<library>       how many patterns that library carries
#   pattern:<library>:<name>:definition   one shipped definition, verbatim
#   pattern:<library>:<name>:citation     the file it was copied from
#   rule:<code>:tier                that rule's severity, as the number 1 to 4
#   setting:<key>:value             one budget or cap
#   run:<reference>:<field>         a saved run's count: lines, examined,
#                                   matched, unmatched, abandoned, notExamined,
#                                   entries, compiled, fired, findings,
#                                   coverage, coverageBp, modelled, engine
#   run:<reference>:f<N>:<field>    the Nth finding of that run: code, line,
#                                   detail, entryIndex, tier
#
# Usage:
#   scripts/check_explainer.sh [--db PATH]
#
# With no --db it makes a throwaway SQLite file in a temporary directory and
# removes it again, so this needs nothing installed and nothing running. The
# database is migrated, reference-seeded and demo-seeded by the server itself,
# so an empty file (or no file at all) is the expected input.

set -euo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

DB_PATH=""
while [ $# -gt 0 ]; do
  case "$1" in
    --db)   DB_PATH="${2:?--db needs a path}"; shift 2 ;;
    --db=*) DB_PATH="${1#*=}"; shift ;;
    *) echo "check_explainer.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done

PAGE="explainer/index.html"
[ -f "$PAGE" ] || { echo "check_explainer.sh: $PAGE does not exist" >&2; exit 1; }

WORK=$(mktemp -d "${TMPDIR:-/tmp}/check-explainer-XXXXXX")
[ -n "$DB_PATH" ] || DB_PATH="$WORK/explainer.db"
SERVER_PID=""
cleanup() {
  [ -n "$SERVER_PID" ] && kill "$SERVER_PID" >/dev/null 2>&1
  [ -n "$SERVER_PID" ] && wait "$SERVER_PID" >/dev/null 2>&1
  rm -rf "$WORK"
  return 0
}
trap cleanup EXIT

echo "==> building the server"
go build -o "$WORK/server" ./backend/cmd/server

PORT=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()')

echo "==> starting it against the demo seed on port $PORT, database $DB_PATH"
"$WORK/server" --addr "127.0.0.1:${PORT}" --db "$DB_PATH" --seed=demo >"$WORK/server.log" 2>&1 &
SERVER_PID=$!

UP=0
for _ in $(seq 1 60); do
  if ! kill -0 "$SERVER_PID" 2>/dev/null; then break; fi
  if curl -fsS "http://127.0.0.1:${PORT}/api/health" >/dev/null 2>&1; then UP=1; break; fi
  sleep 0.5
done
if [ "$UP" != 1 ]; then
  echo "check_explainer.sh: the server never came up" >&2
  sed 's/^/    /' "$WORK/server.log" >&2
  exit 1
fi

echo "==> comparing every data-repro figure on $PAGE"
python3 - "$PAGE" "http://127.0.0.1:${PORT}" <<'PY'
import json, re, sys, urllib.request
from html.parser import HTMLParser

page_path, base = sys.argv[1], sys.argv[2]


def get(path):
    with urllib.request.urlopen(base + path, timeout=30) as resp:
        return json.load(resp)


class ReproReader(HTMLParser):
    """Collects (key, text) for every element carrying data-repro."""

    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.found = []

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if tag in ("br", "img", "hr", "meta", "link", "input"):
            return
        self.stack.append({"tag": tag, "key": a.get("data-repro"), "text": []})

    def handle_endtag(self, tag):
        for i in range(len(self.stack) - 1, -1, -1):
            if self.stack[i]["tag"] == tag:
                done = self.stack.pop(i)
                text = "".join(done["text"])
                for parent in self.stack:
                    parent["text"].append(text)
                if done["key"]:
                    self.found.append((done["key"].strip(), " ".join(text.split())))
                break

    def handle_data(self, data):
        if self.stack:
            self.stack[-1]["text"].append(data)


def normalise(value):
    """Compare on the visible characters, ignoring the spacing around them."""
    return " ".join(str(value).split())


engine = get("/api/engine")["engine"]
rules = {r["code"]: r for r in get("/api/rules?includeRetired=true")["rules"]}
active_rules = [r for r in rules.values() if r["active"]]
settings = {s["key"]: s for s in get("/api/settings")["settings"]}
libraries = {l["name"]: l for l in get("/api/libraries")["libraries"]}

runs = {}
for summary in get("/api/runs?limit=500")["runs"]:
    runs[summary["reference"]] = get("/api/runs/%d" % summary["id"])["run"]

patterns = {}


def pattern(library, name):
    key = (library, name)
    if key not in patterns:
        patterns[key] = get("/api/patterns/%s/%s" % (library, name))["pattern"]
    return patterns[key]


RUN_FIELDS = {
    "lines": "lineCount",
    "examined": "examined",
    "matched": "matched",
    "unmatched": "unmatched",
    "abandoned": "abandoned",
    "notExamined": "notExamined",
    "entries": "entryCount",
    "compiled": "compiled",
    "fired": "fired",
    "findings": "findingCount",
    "coverage": "coverage",
    "coverageBp": "coverageBp",
    "modelled": "modelled",
    "engine": "engine",
    "title": "title",
    "library": "library",
}

FINDING_FIELDS = {
    "code": "code",
    "line": "locationLine",
    "detail": "detail",
    "entryIndex": "entryIndex",
    "tier": "tier",
    "excerpt": "excerpt",
    "where": "where",
}


def resolve(key):
    """The live figure for one data-repro key, or a reason it has none."""
    parts = key.split(":")

    if parts == ["engine", "name"]:
        return engine["name"], None
    if parts == ["engine", "target"]:
        return engine["targetEngine"], None
    if parts == ["engine", "divergences"]:
        return str(len(engine["divergences"])), None

    if parts == ["corpus", "rules", "active"]:
        return str(len(active_rules)), None
    if parts == ["corpus", "rules", "total"]:
        return str(len(rules)), None
    if parts[:2] == ["corpus", "patterns"] and len(parts) == 3:
        row = libraries.get(parts[2])
        if row is None:
            return None, "this install has no library called %r" % parts[2]
        return str(row["total"]), None

    if parts[0] == "pattern" and len(parts) == 4:
        try:
            row = pattern(parts[1], parts[2])
        except Exception as exc:  # noqa: BLE001 - the reason is reported
            return None, "cannot read %s/%s: %s" % (parts[1], parts[2], exc)
        field = {"definition": "definition", "citation": "citation"}.get(parts[3])
        if field is None:
            return None, "unknown pattern field %r" % parts[3]
        return row[field], None

    if parts[0] == "rule" and len(parts) == 3:
        row = rules.get(parts[1])
        if row is None:
            return None, "no rule with the code %r" % parts[1]
        field = {"tier": "tier", "title": "title", "leavesOpen": "leavesOpen"}.get(parts[2])
        if field is None:
            return None, "unknown rule field %r" % parts[2]
        return str(row[field]), None

    if parts[0] == "setting" and len(parts) == 3 and parts[2] == "value":
        row = settings.get(parts[1])
        if row is None:
            return None, "no setting with the key %r" % parts[1]
        return str(row["valueInt"]), None

    if parts[0] == "run" and len(parts) >= 3:
        run = runs.get(parts[1])
        if run is None:
            return None, "no saved run with the reference %r" % parts[1]
        if len(parts) == 3:
            field = RUN_FIELDS.get(parts[2])
            if field is None:
                return None, "unknown run field %r" % parts[2]
            value = run[field]
            if isinstance(value, bool):
                return "yes" if value else "no", None
            return str(value), None
        if len(parts) == 4 and re.fullmatch(r"f\d+", parts[2]):
            n = int(parts[2][1:])
            findings = run["findings"]
            if n < 1 or n > len(findings):
                return None, "run %s has no finding %d" % (parts[1], n)
            field = FINDING_FIELDS.get(parts[3])
            if field is None:
                return None, "unknown finding field %r" % parts[3]
            return str(findings[n - 1][field]), None

    return None, "the key names nothing this script knows how to look up"


with open(page_path, encoding="utf-8") as fh:
    reader = ReproReader()
    reader.feed(fh.read())

if not reader.found:
    print("no data-repro figure on the page: nothing has been reproduced")
    sys.exit(1)

bad = 0
for key, shown in reader.found:
    actual, why = resolve(key)
    if why is not None:
        print("FAIL  %-44s  %s" % (key, why))
        bad += 1
    elif normalise(shown) != normalise(actual):
        print("FAIL  %-44s  page says %r, the app produces %r" % (key, shown, actual))
        bad += 1
    else:
        print("ok    %-44s  %s" % (key, shown[:60]))

print("--- %d figure(s) checked, %d mismatched" % (len(reader.found), bad))
sys.exit(1 if bad else 0)
PY
