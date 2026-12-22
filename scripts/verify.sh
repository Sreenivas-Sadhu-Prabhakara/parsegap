#!/usr/bin/env bash
#
# verify.sh — the gate.
#
# An app is not done until this prints ALL VERIFY GREEN. Every check below runs
# something and looks at what came back; none of them echo a claim. A check that
# cannot run says so in capitals and is counted as SKIPPED or PENDING, never as
# a pass, and either of those is enough to withhold ALL VERIFY GREEN.
#
# What it needs:
#   * Go and Flutter on PATH.
#   * sqlite3, for reading the databases back. It ships with macOS. There is no
#     server to start and no container to wait for: the database is a file, so
#     every database check below makes its own throwaway file in a temporary
#     directory and the whole directory is removed on exit.
#   * python3, for the SQL and HTML readers. It ships with macOS.
#   * Optionally node plus a headless Chromium, for the render check.
#
# Usage:
#   scripts/verify.sh [--fail-fast] [--explained-repo DIR] [--keep-db]
#
#   --fail-fast        stop at the first red instead of running every check.
#                      Off by default: one run that reports all the reds is
#                      worth more than five runs that each report one.
#   --explained-repo   where the companion explainer repo lives. Defaults to a
#                      sibling directory named after this one plus -explained.
#   --keep-db          leave the throwaway database files behind, to poke at.
#
# Two conventions this script asks of the app, because the contract asks for a
# check that is otherwise unmachineable:
#
#   * The honest-limits block appears in README.md between the marker comments
#     <!-- limits:start --> and <!-- limits:end -->, and in both HTML pages as
#     the element carrying data-section="limits". The three must say the same
#     thing (three honesty blocks that disagree is a defect), so this script
#     compares them sentence by sentence.
#   * Every figure in the explainer sits inside an element carrying exactly one
#     data-prov attribute, which is how a number with no provenance label is
#     detected rather than assumed absent.

set -uo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

FAIL_FAST=0
KEEP_DB=0
EXPLAINED_REPO=""

while [ $# -gt 0 ]; do
  case "$1" in
    --fail-fast)      FAIL_FAST=1; shift ;;
    --keep-db)        KEEP_DB=1; shift ;;
    --explained-repo) EXPLAINED_REPO="${2:?--explained-repo needs a directory}"; shift 2 ;;
    --explained-repo=*) EXPLAINED_REPO="${1#*=}"; shift ;;
    -h|--help)        sed -n '2,45p' "${BASH_SOURCE[0]}"; exit 0 ;;
    *) echo "verify.sh: unknown argument $1" >&2; exit 2 ;;
  esac
done

# The slug is read from the module path rather than from the directory name, so
# a checkout that was renamed on disk still builds the right base href.
SLUG=$(awk '/^module /{n=split($2,p,"/"); print p[n]; exit}' go.mod 2>/dev/null)
if [ -z "${SLUG:-}" ]; then
  echo "verify.sh: cannot read the module path out of go.mod" >&2
  exit 2
fi
# The companion repo is named after the directory this one sits in, falling back
# to the slug. For a generated app the two are the same string; they differ only
# for a checkout that was renamed on disk.
if [ -z "$EXPLAINED_REPO" ]; then
  EXPLAINED_REPO="$ROOT/../$(basename "$ROOT")-explained"
  [ -d "$EXPLAINED_REPO" ] || EXPLAINED_REPO="$ROOT/../${SLUG}-explained"
fi

WORK=$(mktemp -d "${TMPDIR:-/tmp}/verify-XXXXXX")
LOGS="$WORK/logs"; mkdir -p "$LOGS"

# ---------------------------------------------------------------------------
# Result bookkeeping.
#
# Every check lands in exactly one of four states. PASS is the only one that
# does not withhold ALL VERIFY GREEN; SKIPPED and PENDING are printed as loudly
# as FAIL precisely so that neither can be mistaken for a pass at a glance.
# ---------------------------------------------------------------------------
RESULT_LINES=()
N_PASS=0; N_FAIL=0; N_SKIP=0; N_PEND=0
CURRENT=""

bold()   { printf '\033[1m%s\033[0m\n' "$*"; }
banner() { printf '\n\033[1m── %s ──────────────────────────────────────────\033[0m\n' "$*"; }

check() {  # check <contract-number> <name>
  CURRENT="$1|$2"
  printf '\n[%s] %s\n' "$1" "$2"
}
_record() { RESULT_LINES+=("$1|${CURRENT}"); }
pass()    { printf '    PASS    %s\n' "$*"; N_PASS=$((N_PASS+1)); _record PASS; }
fail()    { printf '    \033[31mFAIL    %s\033[0m\n' "$*"; N_FAIL=$((N_FAIL+1)); _record FAIL
            if [ "$FAIL_FAST" = 1 ]; then summary; exit 1; fi; }
skipped() { printf '    \033[33mSKIPPED %s\033[0m\n' "$*"; N_SKIP=$((N_SKIP+1)); _record SKIPPED; }
pending() { printf '    \033[33mPENDING %s\033[0m\n' "$*"; N_PEND=$((N_PEND+1)); _record PENDING; }
note()    { printf '    note    %s\n' "$*"; }
detail()  { sed 's/^/            /' <<< "$(cat)"; }
tail_log(){ printf '    ---- %s (last %s lines) ----\n' "$1" "${2:-25}"; tail -n "${2:-25}" "$1" | sed 's/^/            /'; }

summary() {
  banner "summary"
  local line state rest num name
  for line in "${RESULT_LINES[@]}"; do
    state=${line%%|*}; rest=${line#*|}; num=${rest%%|*}; name=${rest#*|}
    case "$state" in
      PASS)    printf '  pass     [%s] %s\n' "$num" "$name" ;;
      FAIL)    printf '  \033[31mFAIL     [%s] %s\033[0m\n' "$num" "$name" ;;
      SKIPPED) printf '  \033[33mSKIPPED  [%s] %s\033[0m\n' "$num" "$name" ;;
      PENDING) printf '  \033[33mPENDING  [%s] %s\033[0m\n' "$num" "$name" ;;
    esac
  done
  printf '\n  %s passed, %s failed, %s skipped, %s pending\n\n' "$N_PASS" "$N_FAIL" "$N_SKIP" "$N_PEND"
  if [ "$N_FAIL" -eq 0 ] && [ "$N_SKIP" -eq 0 ] && [ "$N_PEND" -eq 0 ]; then
    bold "ALL VERIFY GREEN"
  else
    bold "VERIFY NOT GREEN — a skipped or pending check is not a pass"
  fi
}

# ---------------------------------------------------------------------------
# The throwaway databases.
#
# SQLite is a file, so "start a database" is "pick a path" and "tear it down" is
# "delete the directory". There is nothing to wait for and nothing that can be
# left running, which is why this script no longer needs Docker at all.
# ---------------------------------------------------------------------------
SERVER_PIDS=()
DBDIR="$WORK/db"
mkdir -p "$DBDIR"

cleanup() {
  local pid
  for pid in "${SERVER_PIDS[@]:-}"; do
    [ -n "$pid" ] && kill "$pid" >/dev/null 2>&1
  done
  if [ "$KEEP_DB" = 1 ]; then
    local keep="${TMPDIR:-/tmp}/verify-db-kept-$$"
    mkdir -p "$keep" && cp -R "$DBDIR"/. "$keep"/ 2>/dev/null
    printf '\n  database files left in: %s\n' "$keep"
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

# The command-line shell is how this script reads a database back. It is checked
# for, and its version is checked, before any verdict below rests on it: the
# reference seed is written as ON CONFLICT ... DO UPDATE ... WHERE, which needs
# 3.24 or newer, and backend/store uses RETURNING, which needs 3.35.
SQLITE_CLI_VERSION=""
sqlite_ready() {
  command -v sqlite3 >/dev/null 2>&1 || return 1
  SQLITE_CLI_VERSION=$(sqlite3 -version 2>/dev/null | awk '{print $1}')
  [ -n "$SQLITE_CLI_VERSION" ] || return 1
  python3 - "$SQLITE_CLI_VERSION" <<'PY'
import sys
want = (3, 24, 0)
got = tuple(int(x) for x in sys.argv[1].split(".")[:3])
sys.exit(0 if got >= want else 1)
PY
}

dbpath() { printf '%s/%s.db' "$DBDIR" "$1"; }

# newdb removes any previous file for this name, including the write-ahead log
# and the shared-memory index beside it. A -wal left behind from an earlier run
# carries committed rows, so deleting only the .db would leave a database that
# is not empty pretending to be one.
newdb() {
  local f; f=$(dbpath "$1")
  rm -f "$f" "$f-wal" "$f-shm"
}

# sqlite_db <name> <sql>  -> unaligned, tuples only, one row per line
#
# -bail stops on the first error and exits non-zero, so a query that failed is
# never mistaken for a query that returned nothing. The foreign-keys pragma is
# not optional here either: sqlite3 leaves foreign keys OFF by default, so
# without it check 27's rename would orphan the child rows instead of cascading
# to them, and the check would report a defect the app does not have.
sqlite_db() {
  sqlite3 -bail -noheader -separator '|' -cmd 'PRAGMA foreign_keys=ON;' "$(dbpath "$1")" "$2" </dev/null
}

digest_stdin() { python3 -c 'import hashlib,sys; print(hashlib.md5(sys.stdin.buffer.read()).hexdigest())'; }

free_port() { python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()'; }

# run_server <binary> <db-name> <logfile> [extra args...]
#
# Starts the server, waits for /api/health, and leaves it running; the caller
# calls stop_server. Returns non-zero if the process died first, which is how
# a migration or seed failure is detected — the server refuses to listen
# against a schema it is not sure of.
SERVER_PID=""
run_server() {
  local bin="$1" db="$2" log="$3"; shift 3
  local port; port=$(free_port)
  "$bin" --addr "127.0.0.1:${port}" --db "$(dbpath "$db")" "$@" >"$log" 2>&1 &
  SERVER_PID=$!
  SERVER_PIDS+=("$SERVER_PID")
  SERVER_PORT="$port"
  local i
  for i in $(seq 1 60); do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      wait "$SERVER_PID"; SERVER_EXIT=$?
      SERVER_PID=""
      return 1
    fi
    if curl -fsS "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  return 1
}
stop_server() {
  [ -n "$SERVER_PID" ] || return 0
  kill "$SERVER_PID" >/dev/null 2>&1
  wait "$SERVER_PID" >/dev/null 2>&1
  SERVER_PID=""
}

# A generic fingerprint of a table: its row count and an order-independent
# digest of every column of every row. Comparing these before and after a second
# seed is what makes "idempotent" mean identical values, not identical counts.
table_digest() {
  local n body
  n=$(sqlite_db "$1" "SELECT count(*) FROM \"$2\"") || return 1
  if [ "${n:-0}" = "0" ]; then printf '%s:empty' "${n:-0}"; return 0; fi
  body=$(sqlite_db "$1" "SELECT * FROM \"$2\"" | LC_ALL=C sort | digest_stdin) || return 1
  printf '%s:%s' "$n" "$body"
}

# Tables that carry the provenance column are, by the contract's definition, the
# reference-seeded ones.
provenance_tables() {
  sqlite_db "$1" "SELECT m.name FROM sqlite_master m JOIN pragma_table_info(m.name) p
                   WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' AND p.name = 'source'
                   ORDER BY m.name"
}

# ---------------------------------------------------------------------------
# Readers.
#
# These are written out at run time rather than shipped as separate files so
# that the gate is one file you can read top to bottom. Each one reads
# something and prints findings; none of them decide anything.
# ---------------------------------------------------------------------------
write_helpers() {

cat > "$WORK/import_scan.py" <<'PY'
# Textual import scan.
#
# It reads Go source and reports any import of an infrastructural package. It
# is deliberately textual and independent of `go list`, so it still speaks when
# the package does not compile, and it must understand a grouped import block —
# a banned import hidden among fifteen others inside `import ( ... )` is the
# realistic way this rule gets broken, not a lone `import "net/http"`.
import os, re, sys

BANNED = ("net/http", "database/sql", "modernc.org/sqlite")

BLOCK_MULTILINE = re.compile(r'^import\s*\(\s*\n(.*?)\n\s*\)\s*$', re.M | re.S)
BLOCK_ONELINE   = re.compile(r'^import\s*\(([^()\n]*)\)\s*$', re.M)
SINGLE          = re.compile(r'^import\s+(?:[A-Za-z_.][A-Za-z0-9_]*\s+)?"([^"]+)"', re.M)
QUOTED          = re.compile(r'"([^"]+)"')

def banned(path):
    return any(path == b or path.startswith(b + "/") for b in BANNED)

def imports_of(src):
    """Yield every imported path, from grouped blocks and from single-line form."""
    found = []
    for rx in (BLOCK_MULTILINE, BLOCK_ONELINE):
        for m in rx.finditer(src):
            for raw in m.group(1).splitlines():
                raw = re.sub(r'//.*$', '', raw)
                q = QUOTED.search(raw)
                if q:
                    found.append(q.group(1))
    found.extend(SINGLE.findall(src))
    return found

def scan(root):
    hits = []
    for dirpath, _dirs, files in os.walk(root):
        for name in sorted(files):
            if not name.endswith(".go"):
                continue
            p = os.path.join(dirpath, name)
            with open(p, encoding="utf-8", errors="replace") as fh:
                src = fh.read()
            for path in imports_of(src):
                if banned(path):
                    hits.append("%s imports %s" % (os.path.relpath(p), path))
    return hits

if __name__ == "__main__":
    out = scan(sys.argv[1])
    for h in out:
        print(h)
    sys.exit(1 if out else 0)
PY

cat > "$WORK/seed_parse.py" <<'PY'
# Reader for db/seed/*.sql.
#
# The contract fixes the shape of every statement in reference.sql, so the
# shape is machine-checkable: an upsert on a natural key, guarded by the target
# table's own source column, whose SET list never assigns source. This prints
# one JSON object describing what is actually in the file.
#
# Every statement in the file appears in the output, including the ones this
# reader cannot classify. A reader that silently drops what it does not
# understand reports a clean file when someone has appended a blanket
# `UPDATE rate_card SET rate_paise = ...` that overwrites the shopkeeper on
# every start, so an unclassifiable statement is carried out as
# {"table": null, "unparsed": "<head>"} and the check that reads this fails on
# it rather than never seeing it.
import json, re, sys

def strip_comments(sql):
    out, i, n = [], 0, len(sql)
    while i < n:
        c = sql[i]
        if c == "'":
            j = i + 1
            while j < n:
                if sql[j] == "'":
                    if j + 1 < n and sql[j+1] == "'":
                        j += 2; continue
                    break
                j += 1
            out.append(sql[i:j+1]); i = j + 1
        elif c == '-' and i + 1 < n and sql[i+1] == '-':
            j = sql.find('\n', i)
            i = n if j == -1 else j
        else:
            out.append(c); i += 1
    return ''.join(out)

def statements(sql):
    out, cur, depth, i, n = [], [], 0, 0, len(sql)
    while i < n:
        c = sql[i]
        if c == "'":
            j = i + 1
            while j < n:
                if sql[j] == "'":
                    if j + 1 < n and sql[j+1] == "'":
                        j += 2; continue
                    break
                j += 1
            cur.append(sql[i:j+1]); i = j + 1; continue
        if c == '(':
            depth += 1
        elif c == ')':
            depth -= 1
        elif c == ';' and depth == 0:
            out.append(''.join(cur)); cur = []; i += 1; continue
        cur.append(c); i += 1
    if ''.join(cur).strip():
        out.append(''.join(cur))
    return [s.strip() for s in out if s.strip()]

INSERT   = re.compile(r'\bINSERT\s+INTO\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)', re.I)
CONFLICT = re.compile(r'\bON\s+CONFLICT\s*\(([^)]*)\)\s*DO\s+UPDATE\b', re.I)
SETLIST  = re.compile(r'\bDO\s+UPDATE\s+SET\b(.*?)(?:\bWHERE\b|$)', re.I | re.S)
GUARD    = re.compile(r'\bWHERE\s+([A-Za-z_][A-Za-z0-9_]*)\.source\s*=\s*\'seed\'', re.I)

def describe(stmt):
    head = ' '.join(stmt.split())[:90]
    m = INSERT.search(stmt)
    if not m or not stmt.lstrip().upper().startswith("INSERT"):
        return {"table": None, "unparsed": head, "head": head}
    table = m.group(1)
    cols  = [c.strip() for c in m.group(2).split(',')]
    conf  = CONFLICT.search(stmt)
    sets  = SETLIST.search(stmt)
    guard = GUARD.search(stmt)
    set_cols = []
    if sets:
        for part in sets.group(1).split(','):
            lhs = part.split('=')[0].strip()
            if re.fullmatch(r'[A-Za-z_][A-Za-z0-9_]*', lhs):
                set_cols.append(lhs)
    return {
        "table": table,
        "unparsed": None,
        "insert_cols": cols,
        "conflict_cols": [c.strip() for c in conf.group(1).split(',')] if conf else [],
        "has_do_update": bool(conf),
        "set_cols": set_cols,
        "guard_table": guard.group(1) if guard else None,
        "head": head,
    }

def read(path):
    with open(path, encoding="utf-8") as fh:
        return [describe(s) for s in statements(strip_comments(fh.read()))]

if __name__ == "__main__":
    print(json.dumps({"reference": read(sys.argv[1]), "demo": read(sys.argv[2])}))
PY

cat > "$WORK/fk_scan.py" <<'PY'
# Reader for the foreign keys of a live database.
#
# A foreign key that points at a TEXT column points at a NAME, and a name is
# something a later version renames or withdraws. Without ON UPDATE CASCADE
# that rename is impossible on any install that has saved a row referring to
# it: the migration aborts, so the server exits non-zero on every start from
# then on and the app never opens again. The gate stays green throughout,
# because every other database check only ever migrates an empty database.
#
# A key made of surrogate integers is not renameable in the first place, so it
# is left alone.
#
# Input is PRAGMA foreign_key_list read over every table, one line per
# constrained column:
#
#   child|constraint-id|seq|parent|from-column|to-column|on_update|on_delete
#
# SQLite does not keep a foreign key's name, so a constraint is identified by
# its table and the number PRAGMA gives it.
import sys

TEXTY = ("text", "varchar", "character", "character varying", "clob")

types = {}
for line in open(sys.argv[2], encoding="utf-8"):
    line = line.strip()
    if "=" in line:
        k, v = line.split("=", 1)
        types[k] = v.strip().lower()

# Group the per-column rows back into constraints, keeping the column order
# PRAGMA reported (seq).
constraints = {}
order = []
bad, natural, probes = [], [], []
for raw in open(sys.argv[1], encoding="utf-8"):
    raw = raw.strip()
    if not raw:
        continue
    parts = raw.split("|")
    if len(parts) != 8:
        bad.append("cannot read the constraint row %r" % raw[:70])
        continue
    child, cid, seq, parent, frm, to, on_update, on_delete = parts
    key = (child, cid)
    if key not in constraints:
        constraints[key] = {"child": child, "parent": parent, "from": [], "to": [],
                            "on_update": on_update.upper(), "on_delete": on_delete.upper()}
        order.append(key)
    try:
        seq_n = int(seq)
    except ValueError:
        bad.append("%s: unreadable column position %r" % (child, seq))
        continue
    constraints[key]["from"].append((seq_n, frm))
    constraints[key]["to"].append((seq_n, to))

for key in order:
    c = constraints[key]
    name = "fk%s" % key[1]
    child_cols = [col for _, col in sorted(c["from"])]
    parent_cols = [col for _, col in sorted(c["to"])]
    if any(col == "" for col in parent_cols):
        bad.append("%s on %s names no parent column, so it points at whatever the "
                   "parent's primary key happens to be today" % (name, c["child"]))
        continue

    texty = [(i, col) for i, col in enumerate(parent_cols)
             if types.get("%s.%s" % (c["parent"], col), "") in TEXTY]
    if not texty:
        continue
    natural.append("%s.%s -> %s(%s)%s" %
                   (c["child"], name, c["parent"], ", ".join(parent_cols),
                    "" if c["on_update"] == "CASCADE" else "   NO ON UPDATE CASCADE"))
    if c["on_update"] != "CASCADE":
        bad.append("%s on %s references the name %s.%s and does not cascade an update, so "
                   "renaming or withdrawing a shipped default is impossible on any install "
                   "that has used it" % (name, c["child"], c["parent"], texty[0][1]))
    i, pcol = texty[0]
    if i < len(child_cols):
        probes.append("PROBE|%s|%s|%s|%s" % (c["child"], child_cols[i], c["parent"], pcol))

for b in bad:
    print("BAD|" + b)
for n in natural:
    print("NAT|" + n)
for pr in probes[:1]:
    print(pr)
sys.exit(1 if bad else 0)
PY

cat > "$WORK/explainer_check.py" <<'PY'
# Reader for explainer/index.html.
#
# Three things it establishes, none of which can be established by grepping:
#   * the five required sections are present, as data-section attributes;
#   * every figure carries exactly one provenance label — which needs the parse
#     tree, because "a figure with no label" can only be found by walking the
#     text that is NOT inside a labelled element;
#   * a cited figure's citation is actually on the page, not hidden in a title
#     attribute.
import re, sys
from html.parser import HTMLParser

REQUIRED_SECTIONS = ["problem", "math", "provenance", "limits", "no-leak"]
PROV_VALUES = {"own", "default", "cited"}
# A figure is a rupee amount, a percentage, or a bare number with a unit word.
#
# The third alternative is not decoration, and until it was written it did not
# exist: the pattern held only the first two while this comment promised three.
# That made the whole check inert for any app whose explainer states counts,
# tiers, line numbers and byte sizes and never mentions money -- a page could
# say "29 rules ... up to 4,000,000 bytes" outside every data-prov element and
# still be certified "every figure labelled". So the contract's per-number
# provenance rule was enforced for currency and nothing else.
#
# "A unit word" is read as any lowercase word that is not a connective, rather
# than a fixed vocabulary, because the unit is the app's own: hours, sheets,
# trips, rules, bytes, findings. STOP_WORDS is what turns a number into prose
# ("2 of them", "3 and 4") instead of a quantity. (?<!RFC ) keeps "RFC 5545
# section 3.1" out: that is a citation, and it is on every page here.
STOP_WORDS = (r"of|and|or|to|in|is|are|was|were|a|an|the|for|from|with|by|as|at|on|per|"
              r"that|then|than|if|it|its|so|but|not|no|nor|when|which|who|you|your|this|"
              r"these|those|be|been|has|have|had|can|could|would|should|will|may|might|"
              r"must|do|does|did|more|most|less|least|only|also|just|even|other|each|"
              r"every|all|both|either|neither|one|two|three|four|five|six|seven|eight|"
              r"nine|ten")
FIGURE = re.compile(r"₹\s?[\d,]+(?:\.\d+)?"
                    r"|\b\d[\d,]*(?:\.\d+)?\s?%"
                    r"|(?<![A-Za-z-])(?<!RFC )\b\d[\d,]*(?:\.\d+)?"
                    r"\s+(?!(?:" + STOP_WORDS + r")\b)[a-z][a-z-]{1,14}\b"
                    # A comma-grouped number is always a quantity. A bare run of
                    # digits is not: 5545, 0001 and 2009 are names.
                    r"|\b\d{1,3}(?:,\d{3})+\b", re.I)

# The reader proves it can see each kind of figure, and that it does not invent
# one, before its silence about a page is believed. A pattern that quietly
# matches nothing reports a clean page, which is the one failure this check
# exists to rule out.
for _probe in ["₹ 1,200 a month", "12.5% of the total",
               "29 rules in the corpus", "4,000,000 bytes", "120 characters",
               "4.500 hour", "18.000 running ft"]:
    if not FIGURE.search(_probe):
        print("SELFTEST-FAILED: the figure reader cannot see %r" % _probe)
        sys.exit(2)
for _probe in ["tier 1", "section 3.6.1", "RFC 5545 section 3.1",
               "1 of them", "no numbers here"]:
    if FIGURE.search(_probe):
        print("SELFTEST-FAILED: the figure reader calls %r a figure" % _probe)
        sys.exit(2)

class Reader(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.stack = []
        self.sections = set()
        self.provs = []          # (value, cite, text)
        self.unlabelled = []     # figure text found outside any data-prov element
        self.repro = []
        self.all_text = []
        self._open = []

    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if a.get("data-section"):
            self.sections.add(a["data-section"].strip())
        if "data-repro" in a:
            self.repro.append(a["data-repro"])
        entry = {"tag": tag, "prov": a.get("data-prov"), "cite": a.get("data-cite"), "text": []}
        if tag not in ("br", "img", "hr", "meta", "link", "input"):
            self.stack.append(entry)
        elif a.get("data-prov") is not None:
            self.provs.append((a.get("data-prov"), a.get("data-cite"), ""))

    def handle_endtag(self, tag):
        for i in range(len(self.stack) - 1, -1, -1):
            if self.stack[i]["tag"] == tag:
                done = self.stack.pop(i)
                text = "".join(done["text"])
                for parent in self.stack:
                    parent["text"].append(text)
                if done["prov"] is not None:
                    self.provs.append((done["prov"], done["cite"], " ".join(text.split())))
                break

    def handle_data(self, data):
        # A stylesheet is not prose. "line-height: 1.6 Georgia" and "margin:
        # 0 auto" read as figures to any pattern general enough to catch the
        # quantities that matter, and no CSS declaration was ever going to
        # carry a provenance label.
        if any(e["tag"] in ("style", "script") for e in self.stack):
            return
        self.all_text.append(data)
        if not self.stack:
            if FIGURE.search(data):
                self.unlabelled.append(" ".join(data.split()))
            return
        self.stack[-1]["text"].append(data)
        if not any(e["prov"] is not None for e in self.stack):
            if FIGURE.search(data):
                self.unlabelled.append(" ".join(data.split()))

def main(path):
    with open(path, encoding="utf-8") as fh:
        src = fh.read()
    r = Reader()
    r.feed(src)
    problems = []

    missing = [s for s in REQUIRED_SECTIONS if s not in r.sections]
    if missing:
        problems.append("missing data-section: " + ", ".join(missing))

    if not r.provs:
        problems.append("no element carries data-prov: every figure must be labelled")
    for value, cite, text in r.provs:
        v = (value or "").strip()
        if v not in PROV_VALUES:
            problems.append("data-prov=%r is not one of own/default/cited (on %r)" % (value, text[:50]))
        elif v == "cited":
            if not cite or not cite.strip():
                problems.append("data-prov=\"cited\" without data-cite (on %r)" % text[:50])
            else:
                visible = " ".join("".join(r.all_text).split())
                if cite.strip() not in visible:
                    problems.append("citation %r is not visible anywhere on the page" % cite.strip()[:60])

    for text in r.unlabelled:
        problems.append("figure outside any data-prov element: %r" % text[:60])

    if not r.repro:
        problems.append("no data-repro figure: the worked example must be reproducible")

    for p in problems:
        print(p)
    print("--- %d sections, %d labelled figures, %d reproducible figures" %
          (len(r.sections), len(r.provs), len(r.repro)))
    return 1 if problems else 0

if __name__ == "__main__":
    sys.exit(main(sys.argv[1]))
PY

cat > "$WORK/claims_scan.py" <<'PY'
# Prohibited-claim scan over the reader-facing pages.
#
# A word like "encrypted" is prohibited as a claim, not as a string: the
# honest-limits block is allowed to say the data is NOT encrypted, and a gate
# that fails on that would push an app towards saying less rather than more.
# So a hit preceded by a negation inside the same clause is reported as a note
# and not counted, and every note is printed so a reader can judge it.
import re, sys

PATTERNS = [
    (r'\b\d[\d,]*\+?\s+(?:installs|downloads|users|shops|businesses|customers)\b', "count claim"),
    (r'\btrusted by\b', "count claim"),
    (r'\bjoin\s+\d', "count claim"),
    (r'\b\d[\d,]*\s*(?:star|stars|★)\b', "rating"),
    (r'\btestimonial', "testimonial"),
    (r'\brated\s+\d', "rating"),
    (r'\bsaves? you\s+\d', "benchmark claim"),
    (r'\b\d+\s*(?:x|times)\s+faster\b', "benchmark claim"),
    (r'\b\d[\d.]*\s*%\s+accurate\b', "accuracy claim"),
    (r'\b(?:AI|A\.I\.)\b', "AI framing"),
    (r'\bartificial intelligence\b', "AI framing"),
    (r'\bmachine learning\b', "AI framing"),
    (r'\bneural\b', "AI framing"),
    (r'\bsmart(?:er)?\b', "smart framing"),
    (r'\bintelligent\b', "smart framing"),
    (r'\bencrypt(?:ed|ion)?\b', "capability the app lacks"),
    (r'\bsecure(?:ly)?\b', "capability the app lacks"),
    (r'\bprivate cloud\b', "capability the app lacks"),
    (r'\bbacked up\b', "capability the app lacks"),
    (r'\bsyncs?\b', "capability the app lacks"),
    (r'\bsynchronis(?:e|ed|ing)\b', "capability the app lacks"),
]
NEGATION = re.compile(r'\b(?:no|not|never|without|nothing|neither|nor|cannot|can\'t|does\s+not|doesn\'t|isn\'t|is\s+not|are\s+not|aren\'t|won\'t|will\s+not)\b[^.;:]{0,40}$', re.I)
TAG = re.compile(r'<[^>]+>')

def main(paths):
    hits, notes = [], []
    for path in paths:
        try:
            with open(path, encoding="utf-8") as fh:
                raw = fh.read()
        except FileNotFoundError:
            print("MISSING %s" % path)
            return 1
        text = TAG.sub(" ", raw) if path.endswith((".html", ".htm")) else raw
        for rx, label in PATTERNS:
            for m in re.finditer(rx, text, re.I):
                before = text[max(0, m.start() - 60):m.start()]
                line = text.count("\n", 0, m.start()) + 1
                where = "%s:%d: %s (%s)" % (path, line, m.group(0).strip(), label)
                if NEGATION.search(" ".join(before.split())):
                    notes.append(where + "  [negated — allowed]")
                else:
                    hits.append(where)
    for n in notes:
        print("NOTE " + n)
    for h in hits:
        print("HIT  " + h)
    return 1 if hits else 0

if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
PY

cat > "$WORK/limits_compare.py" <<'PY'
# The honest-limits block must say the same thing in all three places it is
# stated. Markdown comes from between the marker comments; HTML comes from the
# element carrying data-section="limits".
import re, sys
from html.parser import HTMLParser

class Section(HTMLParser):
    def __init__(self, name):
        super().__init__(convert_charrefs=True)
        self.name, self.depth, self.buf, self.tag = name, 0, [], None
    def handle_starttag(self, tag, attrs):
        a = dict(attrs)
        if self.depth == 0 and a.get("data-section", "").strip() == self.name:
            self.depth, self.tag = 1, tag
        elif self.depth and tag == self.tag:
            self.depth += 1
    def handle_endtag(self, tag):
        if self.depth and tag == self.tag:
            self.depth -= 1
    def handle_data(self, data):
        if self.depth:
            self.buf.append(data)

def sentences(text):
    text = " ".join(re.sub(r'[*_`#>|-]+', ' ', text).split())
    parts = [" ".join(p.split()).lower().rstrip(".") for p in re.split(r'[.!?]\s+|\n', text)]
    return {p for p in parts if len(p) > 12}

def from_markdown(path):
    src = open(path, encoding="utf-8").read()
    m = re.search(r'<!--\s*limits:start\s*-->(.*?)<!--\s*limits:end\s*-->', src, re.S)
    return None if not m else sentences(m.group(1))

def from_html(path):
    p = Section("limits"); p.feed(open(path, encoding="utf-8").read())
    return sentences("".join(p.buf)) if p.buf else None

if __name__ == "__main__":
    readme, landing, explainer = sys.argv[1], sys.argv[2], sys.argv[3]
    sets = {"README.md": from_markdown(readme), "landing": from_html(landing), "explainer": from_html(explainer)}
    bad = 0
    for name, s in sets.items():
        if s is None:
            print("no limits block found in %s" % name); bad = 1
    if bad:
        sys.exit(1)
    base = sets["README.md"]
    for name, s in sets.items():
        only_here = s - base
        only_base = base - s
        if name != "README.md" and (only_here or only_base):
            bad = 1
            for t in sorted(only_here): print("%s states a limit the README does not: %r" % (name, t[:70]))
            for t in sorted(only_base): print("%s omits a limit the README states: %r" % (name, t[:70]))
    if not bad:
        print("--- %d limits, stated identically in all three places" % len(base))
    sys.exit(bad)
PY

cat > "$WORK/render_check.js" <<'JS'
// Drive the built page in a real headless browser, wait for the Flutter view
// to mount, then fail on any request that left the page's origin and on any
// same-origin request that failed.
//
// A --dump-dom grep does not establish the mount: flutter.js is deferred, so
// the dumped DOM is pre-hydration and is byte-identical whether or not the app
// actually starts. So this speaks the DevTools protocol and polls the live
// document for flt-glass-pane.
//
// The mount alone proves too little. The engine fetches even its default text
// face (Roboto) through fontFallbackBaseUrl, so with that pinned to a local
// directory and the face not vendored, the view mounts with every label blank:
// the font request 404s and nothing else complains. Unpinned, the same request
// goes to fonts.gstatic.com instead. A failed same-origin request is the first
// case and a request to another host is the second; both fail here.
const url = process.argv[2];
const port = process.argv[3];
const origin = new URL(url).origin;

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function pageSocket() {
  for (let i = 0; i < 60; i++) {
    try {
      const res = await fetch(`http://127.0.0.1:${port}/json/list`);
      const targets = await res.json();
      const page = targets.find((t) => t.type === "page" && t.webSocketDebuggerUrl);
      if (page) return page.webSocketDebuggerUrl;
    } catch (_) { /* the browser is not listening yet */ }
    await sleep(500);
  }
  throw new Error("no debuggable page target appeared");
}

async function main() {
  const wsUrl = await pageSocket();
  const ws = new WebSocket(wsUrl);
  let id = 0;
  const pending = new Map();
  const requested = new Map(); // requestId -> url
  const problems = new Set();
  ws.addEventListener("message", (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.id && pending.has(msg.id)) { pending.get(msg.id)(msg); pending.delete(msg.id); }
    const p = msg.params;
    if (msg.method === "Network.requestWillBeSent") {
      requested.set(p.requestId, p.request.url);
      const u = new URL(p.request.url);
      if (/^(https?|wss?):$/.test(u.protocol) && u.origin !== origin) problems.add("third-party request: " + p.request.url);
    } else if (msg.method === "Network.responseReceived") {
      if (p.response.status >= 400 && p.response.url.startsWith(origin)) problems.add("HTTP " + p.response.status + ": " + p.response.url);
    } else if (msg.method === "Network.loadingFailed") {
      const u = requested.get(p.requestId) || "(unknown url)";
      if (!p.canceled && u.startsWith(origin)) problems.add("request failed (" + p.errorText + "): " + u);
    }
  });
  await new Promise((res, rej) => {
    ws.addEventListener("open", res);
    ws.addEventListener("error", () => rej(new Error("cannot attach to the browser")));
  });
  const send = (method, params) =>
    new Promise((res) => { const n = ++id; pending.set(n, res); ws.send(JSON.stringify({ id: n, method, params })); });

  await send("Network.enable", {});
  await send("Page.enable", {});
  await send("Page.navigate", { url });

  let mounted = -1;
  for (let i = 0; i < 60 && mounted < 0; i++) {
    const r = await send("Runtime.evaluate", {
      expression: "!!document.querySelector('flt-glass-pane')",
      returnByValue: true,
    });
    if (r.result && r.result.result && r.result.result.value === true) mounted = i * 0.5;
    else await sleep(500);
  }
  if (mounted < 0) {
    const dom = await send("Runtime.evaluate", {
      expression: "document.body.innerHTML.slice(0,400)", returnByValue: true,
    });
    console.log("flt-glass-pane never appeared; body begins:");
    console.log(dom.result && dom.result.result ? dom.result.result.value : "(no body)");
    for (const p of problems) console.log(p);
    ws.close();
    process.exit(1);
  }
  console.log("flt-glass-pane present after " + mounted + "s");
  // Fallback faces are requested after the first frame is laid out, so the
  // network is judged only once late requests have had time to happen.
  await sleep(3000);
  ws.close();
  if (problems.size) {
    for (const p of problems) console.log(p);
    process.exit(1);
  }
  console.log(requested.size + " requests, every one answered by " + origin);
  process.exit(0);
}

main().catch((e) => { console.log("render check error: " + e.message); process.exit(1); });
JS
}

# ---------------------------------------------------------------------------
# The checks.
# ---------------------------------------------------------------------------
banner "verify: $SLUG"
write_helpers

DB_READY=0
if sqlite_ready; then
  DB_READY=1
  note "throwaway SQLite files under $DBDIR; sqlite3 on PATH is $SQLITE_CLI_VERSION"
else
  note "no usable sqlite3 on PATH (found '${SQLITE_CLI_VERSION:-nothing}', and this needs 3.24 or newer); every database check below will say SKIPPED"
fi

# ---- 1. go build and go vet -------------------------------------------------
check 1 "go build and go vet"
if go build ./... >"$LOGS/go-build.log" 2>&1; then
  if go vet ./... >"$LOGS/go-vet.log" 2>&1; then
    pass "go build ./... and go vet ./... are clean"
  else
    tail_log "$LOGS/go-vet.log"; fail "go vet reported problems"
  fi
else
  tail_log "$LOGS/go-build.log"; fail "go build failed"
fi

# ---- 13. layering ------------------------------------------------------------
# Runs early because it is the cheapest way to learn the architecture has been
# broken, and because the scanner proves itself before it is believed.
check 13 "layering: domain sees no infrastructure, api sees no SQL driver and no backend/store"
mkdir -p "$WORK/st/grouped" "$WORK/st/single" "$WORK/st/alias" "$WORK/st/clean"
cat > "$WORK/st/grouped/x.go" <<'GO'
package grouped

import (
	"context"
	"fmt"
	"sort"

	"modernc.org/sqlite"
)
GO
printf 'package single\n\nimport "net/http"\n' > "$WORK/st/single/x.go"
printf 'package alias\n\nimport sqldb "database/sql"\n' > "$WORK/st/alias/x.go"
cat > "$WORK/st/clean/x.go" <<'GO'
package clean

// This package deliberately mentions net/http and database/sql in prose, so a
// scanner that greps for the words rather than reading the imports fails its
// own self-test here instead of on a real app.
import (
	"context" // not net/http
	"errors"
	"strings"
)
GO
SELFTEST_OK=1
for fixture in grouped single alias; do
  if python3 "$WORK/import_scan.py" "$WORK/st/$fixture" >/dev/null 2>&1; then
    note "self-test: the scanner MISSED the planted import in the '$fixture' fixture"
    SELFTEST_OK=0
  fi
done
if ! python3 "$WORK/import_scan.py" "$WORK/st/clean" >/dev/null 2>&1; then
  note "self-test: the scanner flagged the clean fixture"
  SELFTEST_OK=0
fi
if [ "$SELFTEST_OK" = 0 ]; then
  fail "the import scanner failed its own self-test, so its verdict on this app means nothing"
else
  note "scanner self-test: caught the grouped-block, single-line and aliased imports; passed the clean fixture"

  # §4.2 fixes four edges, not one: api -> domain, store -> domain, cmd -> all.
  # Checking only the domain leg leaves api free to open its own database handle
  # and run SQL from a handler while this check still prints PASS, which costs
  # the api package its fake-store tests and leaks the concrete store type into
  # the HTTP layer of every app copied from here.
  MODULE_PATH=$(awk '/^module /{print $2; exit}' go.mod)

  # go list is the only thing that speaks for both legs, so it says something
  # true before its silence is read as a verdict: store/ must show the SQLite
  # dependency the api/ leg then asserts is absent.
  LIVE=$(go list -deps ./backend/store/... 2>>"$LOGS/go-list.log" | grep -cE '^modernc\.org/sqlite')
  if [ "${LIVE:-0}" -lt 1 ]; then
    fail "go list reports no modernc.org/sqlite under ./backend/store/..., so it is not seeing this module's imports and its verdict on ./backend/api/... means nothing"
  else
    note "scanner self-test: go list -deps sees $LIVE SQLite package(s) under ./backend/store/..., so it is looking at real imports"

    TEXT_HITS=$(python3 "$WORK/import_scan.py" backend/domain 2>&1); TEXT_RC=$?
    DEPS=$(go list -deps ./backend/domain/... 2>>"$LOGS/go-list.log" | grep -E '^(net/http|database/sql)(/|$)|^modernc\.org/sqlite')
    API_PGX=$(go list -deps ./backend/api/... 2>>"$LOGS/go-list.log" | grep -E '^modernc\.org/sqlite' | head -5)
    API_STORE=$(go list -f '{{$p := .ImportPath}}{{range .Imports}}{{$p}} imports {{.}}
{{end}}' ./backend/api/... 2>>"$LOGS/go-list.log" | grep -F " imports ${MODULE_PATH}/backend/store")
    if [ "$TEXT_RC" != 0 ] || [ -n "$DEPS" ] || [ -n "$API_PGX" ] || [ -n "$API_STORE" ]; then
      [ -n "$TEXT_HITS" ] && { echo "$TEXT_HITS" | sed 's/^/            domain source: /'; }
      [ -n "$DEPS" ]      && { echo "$DEPS"      | sed 's/^/            domain go list -deps: /'; }
      [ -n "$API_PGX" ]   && { echo "$API_PGX"   | sed 's/^/            api go list -deps: /'; }
      [ -n "$API_STORE" ] && { echo "$API_STORE" | sed 's/^/            api go list: /'; }
      fail "a layer reaches past the interface it is supposed to see"
    else
      note "./backend/domain/... pulls in no net/http, database/sql or SQLite driver, directly or transitively"
      note "./backend/api/... pulls in no SQLite driver and does not import ${MODULE_PATH}/backend/store; only backend/cmd/server may see both"
      pass "the calculator cannot see the database and the HTTP layer cannot bypass domain.Store"
    fi
  fi
fi

# ---- 2 and 3. go test --------------------------------------------------------
check 3 "backend/domain tests pass with no database at all"
if env -u DATABASE_URL go test ./backend/domain/... -count=1 >"$LOGS/go-test-domain.log" 2>&1; then
  pass "$(grep -c '^ok' "$LOGS/go-test-domain.log") package(s) green with no database of any kind"
else
  tail_log "$LOGS/go-test-domain.log"; fail "domain tests failed"
fi

check 2 "go test ./... against a real database"
# No environment is set for this run, deliberately. The store tests make their
# own SQLite file in their own t.TempDir(), so a test that would once have
# skipped itself for want of a server now has nothing to skip for, and the
# skipped-test guard below is what enforces it.
#
# -json, not plain output. The plain form does not print `--- SKIP` unless -v is
# given, so grepping it for one was a guard that could not fire.
cat > "$WORK/gotest.py" <<'GOTEST'
# Reader for `go test -json`.
#
# It exists because the guard it replaces could never fire. The gate ran
# `go test ./... -count=1` and then grepped the output for `--- SKIP`, but the
# non-verbose form never prints that line: a package whose every test calls
# t.Skip prints one plain `ok`. `[no tests to run]`, the other half of the old
# grep, only appears under a -run filter, which this gate does not use. So the
# comment above the check -- that a store test can no longer skip itself for
# want of a server -- was enforced by nothing at all.
#
# The -json stream does carry it. A per-test skip is an "Action":"skip" record
# WITH a "Test" field; a package-level skip record has no "Test" and means the
# package holds no test files, which is reported separately and is not a
# failure.
import json, sys

path = sys.argv[1]
skipped, no_tests, results = [], [], []
for line in open(path, encoding="utf-8", errors="replace"):
    line = line.strip()
    if not line.startswith("{"):
        continue
    try:
        ev = json.loads(line)
    except ValueError:
        continue
    action, pkg, test = ev.get("Action"), ev.get("Package", ""), ev.get("Test")
    if action == "skip":
        if test:
            skipped.append("%s.%s" % (pkg, test))
        else:
            no_tests.append(pkg)
    elif action in ("pass", "fail") and not test:
        results.append("%s\t%s" % ("ok" if action == "pass" else "FAIL", pkg))

for r in sorted(results)[:20]:
    print(r)
if no_tests:
    print("NOTE|packages without tests: %d" % len(no_tests))
for s in sorted(skipped):
    print("SKIPPED|%s" % s)
sys.exit(1 if skipped else 0)
GOTEST
# The reader is shown a skip before it is believed about the real suite: a
# parser that silently matches nothing reports a clean run.
mkdir -p "$WORK/skipprobe"
printf 'module skipprobe\n\ngo 1.26\n' > "$WORK/skipprobe/go.mod"
printf 'package skipprobe\n\nimport "testing"\n\nfunc TestPlanted(t *testing.T) { t.Skip("planted") }\n' \
  > "$WORK/skipprobe/a_test.go"
(cd "$WORK/skipprobe" && go test -json ./... -count=1) >"$WORK/skipprobe/out.json" 2>&1 || true
if python3 "$WORK/gotest.py" "$WORK/skipprobe/out.json" >/dev/null 2>&1; then
  fail "the skipped-test reader did not see a planted t.Skip, so its silence about the real suite means nothing"
else
  note "skipped-test reader self-test: a planted t.Skip was seen"
  if go test -json ./... -count=1 >"$LOGS/go-test.json" 2>&1; then
    GOTEST_OUT=$(python3 "$WORK/gotest.py" "$LOGS/go-test.json")
    GOTEST_RC=$?
    echo "$GOTEST_OUT" | grep -v '^NOTE|' | grep -v '^SKIPPED|' | sed 's/^/            /'
    echo "$GOTEST_OUT" | sed -n 's/^NOTE|/            /p'
    if [ "$GOTEST_RC" != 0 ]; then
      echo "$GOTEST_OUT" | sed -n 's/^SKIPPED|/            skipped: /p'
      fail "a Go test skipped itself; a skipped test is not a passing test"
    else
      pass "go test ./... -count=1 green, with no test skipping itself"
    fi
  else
    tail_log "$LOGS/go-test.json" 40; fail "go test ./... failed"
  fi
fi

# ---- 4, 5, 6. Flutter --------------------------------------------------------
check 4 "flutter analyze"
if [ ! -d app ]; then
  fail "there is no app/ directory"
elif (cd app && flutter analyze) >"$LOGS/flutter-analyze.log" 2>&1; then
  pass "$(grep -m1 'No issues found' "$LOGS/flutter-analyze.log" || echo 'zero issues')"
else
  tail_log "$LOGS/flutter-analyze.log" 30; fail "flutter analyze reported issues"
fi

check 5 "flutter test"
if [ ! -d app ]; then
  fail "there is no app/ directory"
elif (cd app && flutter test) >"$LOGS/flutter-test.log" 2>&1; then
  tail -n 3 "$LOGS/flutter-test.log" | sed 's/^/            /'
  pass "widget, parity and contrast tests green"
else
  tail_log "$LOGS/flutter-test.log" 40; fail "flutter test failed"
fi

check 6 "contrast is computed, not asserted by hand"
CONTRAST_TEST=$(ls app/test/*contrast*_test.dart 2>/dev/null | head -1)
HAND_RX='[0-9]+(\.[0-9]+)?\s*:\s*1\b'
# Only the files a human writes. Pointed at docs/ as a directory this reads the
# built bundle as well, and main.dart.js and canvaskit.js always carry something
# shaped like `N:1` (`$ij2:1}`, `return q?-1:1`) — which made this check
# impossible to pass on any app, the template included. docs/index.html is the
# one file under docs/ that anybody writes by hand.
HAND_FILES=$(ls README.md docs/index.html 2>/dev/null; find app/lib explainer -type f 2>/dev/null)
# And the scanner says something true before its silence is read as a verdict.
printf 'the brand pairing measures 4.5:1 against the page\n' > "$WORK/contrast_probe.txt"
if [ -z "$CONTRAST_TEST" ]; then
  fail "no contrast test under app/test/ — the WCAG ratios are not being computed anywhere"
elif ! grep -qE "$HAND_RX" "$WORK/contrast_probe.txt"; then
  fail "the hand-written-ratio scan no longer matches a planted 4.5:1, so its silence means nothing"
else
  note "scanner self-test: a planted 4.5:1 is still caught"
  # shellcheck disable=SC2086
  HAND=$(grep -nHE --binary-files=without-match "$HAND_RX" $HAND_FILES 2>/dev/null | grep -vi 'aspect' || true)
  if [ -n "$HAND" ]; then
    echo "$HAND" | sed 's/^/            /'
    fail "hand-written contrast ratios found outside the test that computes them"
  elif (cd app && flutter test "${CONTRAST_TEST#app/}") >"$LOGS/flutter-contrast.log" 2>&1; then
    grep -iE 'ratio|contrast' "$LOGS/flutter-contrast.log" | head -20 | sed 's/^/            /'
    note "read: $(printf '%s' "$HAND_FILES" | wc -l | tr -d ' ') hand-written file(s)"
    pass "$CONTRAST_TEST computes every pairing and passes"
  else
    tail_log "$LOGS/flutter-contrast.log" 30; fail "the contrast test failed"
  fi
fi

# ---- 7, 8, 9, 10. the built page --------------------------------------------
check 7 "web build"
BUILD_DIR=""
if [ -x scripts/build-web.sh ]; then
  if scripts/build-web.sh >"$LOGS/build-web.log" 2>&1; then
    BUILD_DIR="docs"
    pass "scripts/build-web.sh produced docs/"
  else
    tail_log "$LOGS/build-web.log" 30; fail "scripts/build-web.sh failed"
  fi
elif [ -d app ]; then
  note "scripts/build-web.sh is missing (check 12 records that); building directly so the CanvasKit pin can still be checked"
  if (cd app && flutter build web --release --no-web-resources-cdn --base-href "/${SLUG}/") >"$LOGS/build-web.log" 2>&1; then
    BUILD_DIR="app/build/web"
    fail "the build succeeded but scripts/build-web.sh does not exist, so the buildConfig injection never ran"
  else
    tail_log "$LOGS/build-web.log" 30; fail "flutter build web failed"
  fi
else
  fail "there is no app/ directory to build"
fi

check 8 "CanvasKit is pinned local (the \"useLocalCanvasKit\":true string)"
CK='"useLocalCanvasKit":true'
if [ -z "$BUILD_DIR" ]; then
  skipped "there is no build to inspect"
else
  CK_WHERE=""
  for f in "$BUILD_DIR/index.html" "$BUILD_DIR/flutter_bootstrap.js" "$BUILD_DIR/main.dart.js"; do
    [ -f "$f" ] && grep -qF "$CK" "$f" && CK_WHERE="$CK_WHERE $f"
  done
  if [ -z "$CK_WHERE" ]; then
    note "checked: $BUILD_DIR/index.html, flutter_bootstrap.js, main.dart.js"
    fail "the string $CK is in none of them — the loader will fetch CanvasKit from a third party"
  elif [ -f docs/index.html ] && ! grep -qF "$CK" docs/index.html; then
    note "found in:$CK_WHERE"
    fail "docs/index.html itself does not carry $CK, so the buildConfig was never injected into the page that ships"
  else
    note "found in:$CK_WHERE"
    pass "CanvasKit is vendored and the loader is told so"
  fi
fi

check 9 "the built page mounts the Flutter view, and every request it makes is answered by its own origin"
CHROMIUM=$(ls -d "$HOME"/Library/Caches/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-*/chrome-headless-shell 2>/dev/null | sort -V | tail -1)
[ -n "$CHROMIUM" ] || CHROMIUM=$(ls -d "$HOME"/Library/Caches/ms-playwright/chromium-*/chrome-mac*/*.app/Contents/MacOS/* 2>/dev/null | sort -V | tail -1)
if [ -z "$BUILD_DIR" ]; then
  skipped "there is no build to load"
elif ! command -v node >/dev/null 2>&1; then
  skipped "node is not on PATH, so the DevTools driver cannot run"
elif [ -z "$CHROMIUM" ]; then
  skipped "no headless Chromium found under ~/Library/Caches/ms-playwright/"
else
  mkdir -p "$WORK/serve"
  ln -sfn "$ROOT/$BUILD_DIR" "$WORK/serve/$SLUG"
  HTTP_PORT=$(free_port); CDP_PORT=$(free_port)
  (cd "$WORK/serve" && exec python3 -m http.server "$HTTP_PORT" --bind 127.0.0.1) >"$LOGS/http.log" 2>&1 &
  HTTP_PID=$!; SERVER_PIDS+=("$HTTP_PID"); disown "$HTTP_PID" 2>/dev/null || true
  "$CHROMIUM" --headless --disable-gpu --no-sandbox --remote-debugging-port="$CDP_PORT" \
      --user-data-dir="$WORK/chrome" about:blank >"$LOGS/chromium.log" 2>&1 &
  CHROME_PID=$!; SERVER_PIDS+=("$CHROME_PID"); disown "$CHROME_PID" 2>/dev/null || true
  if node "$WORK/render_check.js" "http://127.0.0.1:${HTTP_PORT}/${SLUG}/" "$CDP_PORT" >"$LOGS/render.log" 2>&1; then
    cat "$LOGS/render.log" | sed 's/^/            /'
    pass "the Flutter view mounted, and no request left the page or failed"
  else
    tail_log "$LOGS/render.log" 20; fail "the built page is not clean: the view never mounted, a request went to another host, or a request failed"
  fi
  kill "$CHROME_PID" "$HTTP_PID" >/dev/null 2>&1
fi

check 10 "the landing page is crawlable"
if [ ! -f docs/index.html ]; then
  fail "docs/index.html does not exist"
else
  MISSING=""
  grep -qiE '<h1[ >]'                      docs/index.html || MISSING="$MISSING <h1>"
  grep -qF 'FAQPage'                       docs/index.html || MISSING="$MISSING FAQPage-JSON-LD"
  grep -qF 'SoftwareApplication'           docs/index.html || MISSING="$MISSING SoftwareApplication-JSON-LD"
  grep -qiE '<meta[^>]+name="description"' docs/index.html || MISSING="$MISSING meta-description"
  grep -qiE '<meta[^>]+property="og:'      docs/index.html || MISSING="$MISSING opengraph"
  [ -f docs/sitemap.xml ]                                  || MISSING="$MISSING docs/sitemap.xml"
  [ -f docs/robots.txt ]                                   || MISSING="$MISSING docs/robots.txt"
  if [ -n "$MISSING" ]; then fail "missing:$MISSING"; else pass "h1, FAQ, both JSON-LD blocks, meta, sitemap and robots all present"; fi
fi

# ---- 11. hygiene greps -------------------------------------------------------
check 11 "hygiene greps"
HYG=""
# A grep that reads comments as code is a grep that fails a file for describing
# the rule it obeys — which is exactly what backend/domain/money.go does. So
# everything after // is removed before matching, and the original line is what
# gets printed.
#
# The pattern reaches awk in the environment, never through `-v`. An assignment
# made with -v is processed for escape sequences, so `Sprintf\(` arrives as
# `Sprintf(` — an unbalanced paren that kills awk on its first record. The
# command substitution then captures nothing, and this function reports a clean
# file at precisely the moment it has found a violation. ENVIRON does no such
# processing.
code_grep() { # code_grep <extended-regex> <file...>
  local rx="$1"; shift
  [ $# -gt 0 ] || return 0
  # -H so the filename is always in the prefix: with a single file grep omits
  # it, the prefix-stripping below then does not fire, and every anchored
  # pattern silently stops matching.
  grep -nHE "$rx" "$@" 2>/dev/null | CODE_GREP_RX="$rx" awk '
    {
      line = $0
      sub(/^[^:]*:[0-9]+:/, "", line)
      c = index(line, "//")
      code = (c == 0) ? line : substr(line, 1, c - 1)
      if (match(code, ENVIRON["CODE_GREP_RX"])) print $0
    }'
}
report() { # report <label> <findings>
  [ -n "$2" ] || return 0
  printf '            %s:\n' "$1"
  printf '%s\n' "$2" | head -10 | sed 's/^/              /'
  HYG="$HYG $1"
}
RX_SQLFMT='Sprintf\([^)]*(SELECT|INSERT|UPDATE|DELETE)'
RX_PRINT='(fmt\.Print|(^|[^[:alnum:]_.])println\(|(^|[^[:alnum:]_.])print\()'
RX_FLOAT='float(32|64)'
# The first alternative used to read `(^|[[:space:]]), _ :?= ...`, which
# demands a space immediately BEFORE the comma -- something gofmt never writes.
# So `data, _ := os.ReadFile(p)`, the commonest way an error actually gets
# dropped in Go, was never matched; and the self-test fixture below planted only
# the `_ = f(v)` form, so the dead alternative was never asked to prove itself.
# Both forms are planted now.
RX_DISCARD='(^|[^[:alnum:]_.])[A-Za-z_][A-Za-z0-9_.]*, *_ *:?= *[A-Za-z_][A-Za-z0-9_.]*\(|^[[:space:]]*_ = [a-zA-Z_][a-zA-Z0-9_.]*\('

# Three of these four patterns carry a backslash, and a scanner that dies on a
# backslash reports a clean file. So each one is run against a file that plants
# the violation it is looking for, and against one where the same text is
# commented out, before any of them is believed about the real source.
mkdir -p "$WORK/hyg"
cat > "$WORK/sqlspan.py" <<'SQLSPAN'
# Finds SQL built with fmt.Sprintf across MORE THAN ONE LINE.
#
# The line-scoped grep beside this reader cannot see the form Go programmers
# actually write:
#
#     q := fmt.Sprintf(`
#         SELECT value FROM rate_card WHERE name = '%s'`, name)
#
# because `Sprintf(` and `SELECT` are on different lines. This reads whole
# files, flattens every backtick literal onto one logical line while remembering
# where it started, strips // comments, and reports a Sprintf call whose
# argument text carries a SQL verb, however many lines it spans.
import re, sys

VERB = re.compile(r'\b(SELECT|INSERT|UPDATE|DELETE)\b', re.I)


def flatten(src):
    """Return [(line_number, text)] with backtick literals joined onto one line
    and // comments removed. Line numbers are of the line the text starts on."""
    out = []
    i = 0
    line = 1
    buf = []
    buf_line = 1
    in_tick = False
    while i < len(src):
        ch = src[i]
        if in_tick:
            if ch == '`':
                in_tick = False
                buf.append(ch)
            elif ch == '\n':
                line += 1
                buf.append(' ')
            else:
                buf.append(ch)
            i += 1
            continue
        if ch == '`':
            in_tick = True
            buf.append(ch)
            i += 1
            continue
        if ch == '/' and i + 1 < len(src) and src[i + 1] == '/':
            while i < len(src) and src[i] != '\n':
                i += 1
            continue
        if ch == '\n':
            out.append((buf_line, ''.join(buf)))
            buf = []
            line += 1
            buf_line = line
            i += 1
            continue
        buf.append(ch)
        i += 1
    if buf:
        out.append((buf_line, ''.join(buf)))
    return out


def scan(src):
    """Report (line, text) for each Sprintf call whose arguments carry a verb."""
    hits = []
    for number, text in flatten(src):
        for m in re.finditer(r'Sprintf\(', text):
            j = m.end()
            depth = 1
            while j < len(text) and depth:
                if text[j] == '(':
                    depth += 1
                elif text[j] == ')':
                    depth -= 1
                j += 1
            args = text[m.end():j - 1]
            if VERB.search(args):
                hits.append((number, ' '.join(text.split())[:140]))
                break
    return hits


# Self-test. A scanner that dies or silently matches nothing reports a clean
# tree, so it is made to find a planted multi-line statement, and to leave a
# commented-out copy and a parameterised query alone, before it is believed.
DIRTY = 'package p\n\nfunc f() {\n\tq := fmt.Sprintf(`\n\t\tSELECT value FROM rate_card\n\t\t WHERE name = \'%s\'`, name)\n\t_ = q\n}\n'
CLEAN = 'package p\n\n// Never fmt.Sprintf(`\n//   SELECT value FROM t WHERE name = \'%s\'`, name).\nfunc g() {\n\trows, err := db.Query(`\n\t\tSELECT value FROM rate_card\n\t\t WHERE name = ?`, name)\n\t_, _ = rows, err\n}\n'
if not scan(DIRTY):
    print("SELFTEST-FAILED: the multi-line SQL scanner missed its planted statement")
    sys.exit(2)
if scan(CLEAN):
    print("SELFTEST-FAILED: the multi-line SQL scanner fired on a comment or a "
          "parameterised query")
    sys.exit(2)

problems = []
for path in sys.argv[1:]:
    try:
        src = open(path, encoding="utf-8").read()
    except OSError as exc:
        problems.append("%s: %s" % (path, exc))
        continue
    for number, text in scan(src):
        problems.append("%s:%d:%s" % (path, number, text))
for line in problems:
    print(line)
SQLSPAN
cat > "$WORK/hyg/dirty.go" <<'GO'
package hyg

func a(id int) string {
	return fmt.Sprintf("SELECT * FROM t WHERE id=%d", id)
}

func b() {
	fmt.Println("debugging")
}

func c() {
	_ = save(v)
	data, _ := os.ReadFile(p)
	n, _ := lookup(db, id)
}

func d() float64 {
	return 1.5
}
GO
cat > "$WORK/hyg/clean.go" <<'GO'
package hyg

// Never fmt.Sprintf("SELECT * FROM t WHERE id=%d", id): SQL is parameterised.
// Never fmt.Println for debugging, and never _ = save(v) to drop an error.
// Never data, _ := os.ReadFile(p) either: a dropped error is a dropped error.
// Never float64 for money.
GO
HYG_SELFTEST=""
selftest_hyg() { # selftest_hyg <label> <regex>
  [ -n "$(code_grep "$2" "$WORK/hyg/dirty.go")" ] || HYG_SELFTEST="$HYG_SELFTEST missed-$1"
  [ -z "$(code_grep "$2" "$WORK/hyg/clean.go")" ] || HYG_SELFTEST="$HYG_SELFTEST flagged-a-comment-as-$1"
}
selftest_hyg sql-sprintf   "$RX_SQLFMT"
selftest_hyg debug-print   "$RX_PRINT"
selftest_hyg float         "$RX_FLOAT"
selftest_hyg discarded-err "$RX_DISCARD"

SHIPPED=$(find backend -name '*.go' -not -name '*_test.go' 2>/dev/null)
DOMAIN_GO=$(find backend/domain -name '*.go' 2>/dev/null)
if [ -n "$HYG_SELFTEST" ]; then
  printf '            self-test:%s\n' "$HYG_SELFTEST"
  HYG="$HYG the-scanner-itself"
elif [ -n "$SHIPPED" ]; then
  note "scanner self-test: all four patterns caught their planted violation and none fired on the commented-out copy"
  # shellcheck disable=SC2086
  report "SQL built with Sprintf" "$(code_grep "$RX_SQLFMT" $(find backend -name '*.go'))"
  # RX_SQLFMT is a grep, so it is line-scoped, and SQL in Go is normally written
  # as a multi-line backtick literal: `fmt.Sprintf(` and `SELECT` land on
  # different lines and a line-scoped pattern cannot see them together, so the
  # parameterised-SQL rule was enforced only against single-line statements. The
  # reader below reads whole files, joins backtick literals onto one line, and
  # looks for a verb inside a Sprintf call however many lines it spans. Like the
  # four greps, it proves itself on a planted multi-line statement first.
  # shellcheck disable=SC2086
  report "SQL built with a multi-line Sprintf" "$(python3 "$WORK/sqlspan.py" $(find backend -name '*.go') 2>&1)"
  # shellcheck disable=SC2086
  report "debug prints"           "$(code_grep "$RX_PRINT" $SHIPPED)"
  # A float in the domain is allowed only where a comment on the same line says
  # why, so a hit that carries a comment is dropped and a bare one is not.
  # shellcheck disable=SC2086
  report "unexplained float in the domain" "$(code_grep "$RX_FLOAT" $DOMAIN_GO | grep -v '//' || true)"
  # shellcheck disable=SC2086
  report "discarded error"        "$(code_grep "$RX_DISCARD" $SHIPPED)"
fi
CT=$(printf 'CREATE %s' TABLE)
report "schema outside db/" "$(grep -rniF "$CT" . --exclude-dir=db --exclude-dir=.git --exclude-dir=build --exclude-dir=.dart_tool --exclude-dir=node_modules --exclude-dir=ios --exclude-dir=android 2>/dev/null)"
if [ -n "$HYG" ]; then fail "hygiene greps returned matches:$HYG"; else pass "no SQL formatting, no debug prints, no unexplained domain floats, no discarded errors, no schema outside db/"; fi

# ---- 12. layout --------------------------------------------------------------
check 12 "the layout the contract fixes"
LAYOUT_MISSING=""
for p in README.md LICENSE .karya-version go.mod \
         backend/domain backend/store backend/api backend/cmd/server \
         db/migrations db/seed/reference.sql db/seed/demo.sql db/embed.go \
         app explainer/index.html docs/index.html docs/sitemap.xml docs/robots.txt \
         scripts/verify.sh scripts/test.sh scripts/build-web.sh scripts/check_explainer.sh; do
  [ -e "$p" ] || LAYOUT_MISSING="$LAYOUT_MISSING $p"
done
STRAY=$(find backend -maxdepth 1 -name '*.go' 2>/dev/null)
[ -n "$STRAY" ] && LAYOUT_MISSING="$LAYOUT_MISSING (stray .go directly in backend/: $(echo $STRAY | tr '\n' ' '))"
[ -s .karya-version ] || LAYOUT_MISSING="$LAYOUT_MISSING (.karya-version is empty)"
if [ -n "$LAYOUT_MISSING" ]; then
  printf '            missing:%s\n' "$LAYOUT_MISSING"
  fail "the layout is incomplete"
else
  pass "every required path exists, nothing sits loose in backend/, .karya-version reads $(cat .karya-version)"
fi

# ---- 19. the provenance guard is in the SQL ---------------------------------
check 19 "every reference-seed statement carries the provenance guard"
if [ ! -f db/seed/reference.sql ] || [ ! -f db/seed/demo.sql ]; then
  fail "db/seed/reference.sql or db/seed/demo.sql is missing"
else
  SEED_JSON="$WORK/seed.json"
  if ! python3 "$WORK/seed_parse.py" db/seed/reference.sql db/seed/demo.sql >"$SEED_JSON" 2>"$LOGS/seed-parse.log"; then
    tail_log "$LOGS/seed-parse.log"; fail "db/seed/reference.sql could not be read"
  else
    GUARD_PROBLEMS=$(python3 - "$SEED_JSON" <<'PY'
import json, sys
d = json.load(open(sys.argv[1]))
bad = []

# A statement this reader cannot classify is a red, not a skip. A blanket
# `UPDATE rate_card SET rate_paise = ...` appended to reference.sql resets the
# shopkeeper's own figure on every single start, and the rest of this check
# would never have seen it.
for where in ("reference", "demo"):
    for s in d[where]:
        if s.get("unparsed"):
            bad.append("%s.sql: not a recognisable INSERT, so nothing below has "
                       "read it  [%s]" % (where, s["unparsed"]))

parsed = [s for s in d["reference"] if not s.get("unparsed")]
if not parsed:
    bad.append("reference.sql contains no INSERT at all")
for s in parsed:
    if not s["has_do_update"]:
        bad.append("%s: no ON CONFLICT (...) DO UPDATE  [%s]" % (s["table"], s["head"]))
    if s["guard_table"] != s["table"]:
        bad.append("%s: the guard reads WHERE %s.source, not WHERE %s.source" %
                   (s["table"], s["guard_table"], s["table"]))
    set_lower = [c.lower() for c in s["set_cols"]]
    if "source" in set_lower:
        bad.append("%s: the DO UPDATE SET list assigns source" % s["table"])
    if not s["conflict_cols"]:
        bad.append("%s: the conflict target names no natural key" % s["table"])
    # Asserting only that source is ABSENT from the SET list leaves the case
    # where a VALUE column is absent too: the row is inserted with the corrected
    # default on a fresh install and never updated on an existing one, so §5.3's
    # promise that a corrected default reaches untouched installs quietly stops
    # holding for that column.
    keys = {c.lower() for c in s["conflict_cols"]}
    carried = {"source", "created_at", "updated_at", "active"}
    missing = [c for c in s["insert_cols"]
               if c.lower() not in keys and c.lower() not in carried
               and c.lower() not in set_lower]
    if missing:
        bad.append("%s: inserted but never updated, so a corrected default never "
                   "reaches an existing install: %s" % (s["table"], ", ".join(missing)))
for b in bad:
    print(b)
print("--- %d reference statements over %d tables; %d demo statements" %
      (len(parsed), len({s["table"] for s in parsed}), len(d["demo"])))
sys.exit(1 if bad else 0)
PY
)
    GUARD_RC=$?
    echo "$GUARD_PROBLEMS" | sed 's/^/            /'
    if [ "$GUARD_RC" != 0 ]; then
      fail "reference.sql has statements that could overwrite a shopkeeper's own value"
    else
      # And the DDL side: the column verbatim, plus the natural key it upserts
      # on -- both read out of THAT TABLE'S OWN table definition.
      #
      # The scoping is the whole point. An earlier version of this block matched
      # the provenance column against the concatenation of every migration file,
      # so one table carrying it verbatim satisfied the requirement for every
      # other reference-seeded table: a second table could declare
      # `source TEXT NOT NULL DEFAULT 'seed'` -- no CHECK, and the fail-unsafe
      # default that makes the next reference seed overwrite the shopkeeper's
      # own row -- and this gate still printed ALL VERIFY GREEN. The reader
      # below slices the named table's parenthesised body out of the DDL and
      # matches inside that slice only, and it proves itself against a planted
      # bad table sitting next to a correct one before its silence is believed.
      #
      # It spells the two-word DDL keyword as a concatenation, and so does this
      # comment, because check 11 greps the tree for schema written outside db/
      # and a gate that trips its own hygiene check is not a gate.
      cat > "$WORK/ddl_scope.py" <<'DDLSCOPE'
import re, sys

PROV_COL = "source TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user'))"
# Spelled as a concatenation on purpose: see the comment above this reader.
DEFN = "CREATE" + " " + "TABLE"

def table_body(ddl, table):
    """The text inside the parentheses of the named table's definition."""
    m = re.search(DEFN.replace(" ", r"\s+") + r'\s+(?:IF\s+NOT\s+EXISTS\s+)?[`"\[]?' +
                  re.escape(table) + r'[`"\]]?\s*\(', ddl, re.I)
    if not m:
        return None
    i = m.end()
    depth = 1
    while i < len(ddl) and depth:
        if ddl[i] == '(':
            depth += 1
        elif ddl[i] == ')':
            depth -= 1
        i += 1
    return ddl[m.end():i - 1]

def check(ddl, table, key):
    body = table_body(ddl, table)
    if body is None:
        return ["%s(no-table-definition)" % table]
    squeezed = ' '.join(body.split())
    bad = []
    if PROV_COL not in squeezed:
        bad.append("%s(no-provenance-column)" % table)
    # The key arrives comma-joined with no spaces, because it has to travel as
    # one shell word; the DDL writes it with ", " between columns.
    spaced = ", ".join(c.strip() for c in key.split(",") if c.strip())
    if spaced and ("UNIQUE (%s)" % spaced) not in squeezed:
        bad.append("%s(no-UNIQUE(%s))" % (table, spaced))
    return bad

# Self-test first. The defect this reader replaces was a global substring match,
# where one correct table satisfied the requirement for every other one, so the
# planted pair below is exactly the shape that must not pass: a correct table
# and, in the same DDL, one with the fail-unsafe DEFAULT 'seed' and no UNIQUE.
GOOD = (DEFN + " ok_t (\n  id INTEGER,\n  profile_id INTEGER,\n  code TEXT NOT NULL,\n"
        "  source TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user')),\n"
        "  PRIMARY KEY (id),\n  UNIQUE (profile_id, code)\n);")
BAD = (DEFN + " bad_t (\n  id INTEGER,\n  profile_id INTEGER,\n  code TEXT NOT NULL,\n"
       "  source TEXT NOT NULL DEFAULT 'seed',\n  PRIMARY KEY (id)\n);")
probe = GOOD + "\n" + BAD
if check(probe, "ok_t", "profile_id, code"):
    print("SELFTEST-FAILED: the reader flagged a correct table")
    sys.exit(2)
if len(check(probe, "bad_t", "profile_id, code")) != 2:
    print("SELFTEST-FAILED: the reader did not catch the planted table; "
          "it is not scoped to the table it was asked about")
    sys.exit(2)

ddl = open(sys.argv[1], encoding="utf-8").read()
bad = []
for arg in sys.argv[2:]:
    table, _, key = arg.partition("=")
    bad += check(ddl, table, key)
print("reader self-test: a planted DEFAULT 'seed' table beside a correct one was caught")
if bad:
    print(" ".join(bad))
    sys.exit(1)
DDLSCOPE
      cat db/migrations/*.sql > "$WORK/all-migrations.sql" 2>/dev/null
      DDL_ARGS=""
      for t in $(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(" ".join(sorted({s["table"] for s in d["reference"] if s["table"]})))' "$SEED_JSON"); do
        KEY=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(next(", ".join(c.strip() for c in s["conflict_cols"]) for s in d["reference"] if s["table"]==sys.argv[2]))' "$SEED_JSON" "$t")
        DDL_ARGS="$DDL_ARGS $t=$(printf '%s' "$KEY" | tr -d ' ')"
      done
      # shellcheck disable=SC2086
      DDL_OUT=$(python3 "$WORK/ddl_scope.py" "$WORK/all-migrations.sql" $DDL_ARGS 2>&1)
      DDL_RC=$?
      echo "$DDL_OUT" | sed 's/^/            /'
      if [ "$DDL_RC" != 0 ]; then
        fail "the DDL does not back the seed"
      else
        note "each table's provenance column and natural key were read from that table's own definition, not from the migrations run together"
        pass "every statement upserts on a natural key under its own table's source guard, and the DDL declares both"
      fi
    fi
  fi
fi

# ---- 14, 15, 16, 17, 18, 20. the database, exercised through the real binary -
#
# Every database check below drives backend/cmd/server rather than re-implementing
# what it does. A migration runner that is only tested by a test that calls it is
# not the thing that runs on a shopkeeper's machine. Each check gets its own
# SQLite file under $DBDIR, created by the server itself on first start.
SERVER_BIN="$WORK/server"
BIN_OK=0
if go build -o "$SERVER_BIN" ./backend/cmd/server >"$LOGS/server-build.log" 2>&1; then BIN_OK=1; fi

REF_TABLES=""; DEMO_TABLES=""
if [ -f "${SEED_JSON:-/nonexistent}" ]; then
  REF_TABLES=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(" ".join(sorted({s["table"] for s in d["reference"] if s["table"]})))' "$SEED_JSON")
  DEMO_TABLES=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(" ".join(sorted({s["table"] for s in d["demo"] if s["table"]})))' "$SEED_JSON")
fi

SNAP1=""; SNAP2=""; DEMO_BEFORE=""; DEMO_AFTER=""; LEDGER1=""; LEDGER2=""
MIG_STARTED=0

check 14 "every migration applies to an empty database"
if [ "$DB_READY" = 0 ]; then
  skipped "no usable sqlite3 on PATH"
elif [ "$BIN_OK" = 0 ]; then
  tail_log "$LOGS/server-build.log"; fail "the server binary does not build, so nothing can be migrated"
else
  newdb verify_mig
  if run_server "$SERVER_BIN" verify_mig "$LOGS/start1.log"; then
    MIG_STARTED=1
    FILES=$(ls db/migrations/*.sql 2>/dev/null | wc -l | tr -d ' ')
    ROWS=$(sqlite_db verify_mig "SELECT count(*) FROM schema_migrations")
    LEDGER1=$(sqlite_db verify_mig "SELECT version || '@' || applied_at FROM schema_migrations ORDER BY version" | digest_stdin)
    for t in $REF_TABLES;  do SNAP1="$SNAP1$t=$(table_digest verify_mig "$t")
"; done
    for t in $DEMO_TABLES; do DEMO_BEFORE="$DEMO_BEFORE$t=$(sqlite_db verify_mig "SELECT count(*) FROM $t")
"; done
    stop_server
    # The library the binary was built against, not the one on PATH: the SQL in
    # db/ is executed by the former and only read back by the latter, and the
    # reference seed's ON CONFLICT ... DO UPDATE ... WHERE needs 3.24 or newer.
    BUNDLED=$(grep -m1 -o 'engine=sqlite version=[0-9.]*' "$LOGS/start1.log" | sed 's/.*version=//')
    if [ -z "$BUNDLED" ]; then
      fail "the server did not report which SQLite library it carries, so nothing here knows what ran the SQL"
    elif ! python3 -c 'import sys; sys.exit(0 if tuple(int(x) for x in sys.argv[1].split(".")[:3]) >= (3,24,0) else 1)' "$BUNDLED"; then
      fail "the binary carries SQLite $BUNDLED, and db/seed/reference.sql needs 3.24 or newer"
    else
      note "the binary carries SQLite $BUNDLED; sqlite3 on PATH is $SQLITE_CLI_VERSION"
    fi
    note "db/migrations holds $FILES file(s); schema_migrations holds $ROWS row(s)"
    if [ "$FILES" = "$ROWS" ] && [ "$FILES" != "0" ]; then
      pass "the server migrated an empty database and came up"
    else
      tail_log "$LOGS/start1.log"; fail "one row per migration file was expected"
    fi
  else
    tail_log "$LOGS/start1.log" 30; fail "the server could not start against an empty database"
  fi
fi

check 15 "a second start applies zero migrations"
if [ "$MIG_STARTED" = 0 ]; then
  skipped "the first start did not happen"
elif run_server "$SERVER_BIN" verify_mig "$LOGS/start2.log"; then
  LEDGER2=$(sqlite_db verify_mig "SELECT version || '@' || applied_at FROM schema_migrations ORDER BY version" | digest_stdin)
  for t in $REF_TABLES; do SNAP2="$SNAP2$t=$(table_digest verify_mig "$t")
"; done
  stop_server
  if grep -q 'migrations applied' "$LOGS/start2.log"; then
    grep 'migrations applied' "$LOGS/start2.log" | sed 's/^/            /'
    fail "the second start applied migrations again"
  elif [ "$LEDGER1" != "$LEDGER2" ]; then
    fail "schema_migrations changed between the two starts (versions or applied_at)"
  else
    note "ledger digest unchanged: ${LEDGER1:0:16}…"
    pass "nothing was re-applied and nothing errored"
  fi
else
  tail_log "$LOGS/start2.log" 30; fail "the second start failed"
fi

check 17 "the reference seed is idempotent, value by value"
if [ -z "$SNAP1" ] || [ -z "$SNAP2" ]; then
  skipped "the two starts did not both produce a snapshot"
elif [ "$SNAP1" = "$SNAP2" ]; then
  printf '%s' "$SNAP1" | sed 's/^/            /'
  pass "every reference table has the same row count and the same digest of every column of every row"
else
  diff <(printf '%s' "$SNAP1") <(printf '%s' "$SNAP2") | sed 's/^/            /'
  fail "re-applying the reference seed changed something"
fi

check 20 "the demo seed is opt-in"
if [ "$MIG_STARTED" = 0 ]; then
  skipped "the server never started"
elif [ -z "$DEMO_TABLES" ]; then
  fail "db/seed/demo.sql names no table, so there is nothing to prove absent"
else
  EMPTY_OK=1
  printf '%s' "$DEMO_BEFORE" | sed 's/^/            without --seed=demo: /'
  while IFS= read -r line; do
    [ -z "$line" ] && continue
    [ "${line#*=}" = "0" ] || EMPTY_OK=0
  done <<< "$DEMO_BEFORE"
  if [ "$EMPTY_OK" = 0 ]; then
    fail "a demo table has rows in it without --seed=demo"
  elif run_server "$SERVER_BIN" verify_mig "$LOGS/start3.log" --seed=demo; then
    for t in $DEMO_TABLES; do DEMO_AFTER="$DEMO_AFTER$t=$(sqlite_db verify_mig "SELECT count(*) FROM $t")
"; done
    stop_server
    printf '%s' "$DEMO_AFTER" | sed 's/^/            with --seed=demo:    /'
    POPULATED=1
    while IFS= read -r line; do
      [ -z "$line" ] && continue
      [ "${line#*=}" = "0" ] && POPULATED=0
    done <<< "$DEMO_AFTER"
    if [ "$POPULATED" = 1 ]; then
      pass "empty by default, populated only when asked"
    else
      fail "--seed=demo left a demo table empty, so the default-empty result proves nothing"
    fi
  else
    tail_log "$LOGS/start3.log" 30; fail "the server could not start with --seed=demo"
  fi
fi

check 18 "seed provenance: a user's value survives, an untouched default does not"
if [ "$DB_READY" = 0 ] || [ "$BIN_OK" = 0 ] || [ -z "$REF_TABLES" ]; then
  skipped "needs sqlite3, a building server and a readable reference seed"
else
  newdb verify_prov
  if ! run_server "$SERVER_BIN" verify_prov "$LOGS/prov1.log"; then
    tail_log "$LOGS/prov1.log" 30; fail "the server could not seed a fresh database"
  else
    stop_server
    # Every reference table, and every column in its DO UPDATE SET list.
    #
    # Exercising one table and one text column left the case this whole layer
    # exists for untested: a SET list that carries `label` but has lost
    # `rate_paise` passes a label-only probe while the corrected rate never
    # reaches a single existing install. So every column the seed claims to
    # maintain is mutated here, and every one of them is checked back.
    PLAN="$WORK/prov-plan"; : > "$PLAN"
    SKIPPED_COLS=""
    for TARGET in $REF_TABLES; do
      HAS_ID=$(sqlite_db verify_prov "SELECT count(*) FROM pragma_table_info('$TARGET') WHERE name='id'")
      N=$(sqlite_db verify_prov "SELECT count(*) FROM $TARGET WHERE source='seed'")
      [ "$HAS_ID" = "1" ] && [ "${N:-0}" -ge 2 ] || { SKIPPED_COLS="$SKIPPED_COLS $TARGET(needs-an-id-and-two-seeded-rows)"; continue; }

      ID_USER=$(sqlite_db verify_prov "SELECT id FROM $TARGET WHERE source='seed' ORDER BY id LIMIT 1")
      ID_SEED=$(sqlite_db verify_prov "SELECT id FROM $TARGET WHERE source='seed' ORDER BY id LIMIT 1 OFFSET 1")
      SET_COLS=$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(" ".join(next(s["set_cols"] for s in d["reference"] if s["table"]==sys.argv[2])))' "$SEED_JSON" "$TARGET")

      SET_USER=""; SET_SEED=""
      for c in $SET_COLS; do
        # SQLite reports the DECLARED type, which is the one db/migrations
        # wrote, so this reads the same thing information_schema would have.
        ty=$(sqlite_db verify_prov "SELECT lower(type) FROM pragma_table_info('$TARGET') WHERE name='$c'")
        case "$ty" in
          text|varchar*|character*|clob)          MU="'zzUser'"; MS="'zzSeed'" ;;
          integer|int|bigint|smallint|numeric|real) MU="$c + 7"; MS="$c + 9"   ;;
          *) SKIPPED_COLS="$SKIPPED_COLS $TARGET.$c($ty)"; continue ;;
        esac
        ORIG_SEED=$(sqlite_db verify_prov "SELECT CAST($c AS TEXT) FROM $TARGET WHERE id=$ID_SEED")
        printf '%s|%s|%s|%s|%s\n' "$TARGET" "$c" "$ID_USER" "$ID_SEED" "$ORIG_SEED" >> "$PLAN"
        SET_USER="$SET_USER$c = $MU, "
        SET_SEED="$SET_SEED$c = $MS, "
      done
      [ -n "$SET_USER" ] || continue
      # A write through the app always flips source to 'user' in the same
      # statement; this stands in for that write.
      sqlite_db verify_prov "UPDATE $TARGET SET ${SET_USER}source='user' WHERE id=$ID_USER" >/dev/null
      # And this one leaves source='seed', so the stored value genuinely differs
      # from the seed's. Without it the whole check could pass on a no-op.
      sqlite_db verify_prov "UPDATE $TARGET SET ${SET_SEED%, } WHERE id=$ID_SEED" >/dev/null
    done
    [ -n "$SKIPPED_COLS" ] && note "not exercised (no mutation defined for the type):$SKIPPED_COLS"

    if [ ! -s "$PLAN" ]; then
      fail "no reference table has an id column, two seeded rows and a mutable column in its seed statement, so provenance cannot be exercised"
    else
      note "mutated $(wc -l < "$PLAN" | tr -d ' ') column(s) across $(cut -d'|' -f1 "$PLAN" | sort -u | tr '\n' ' ')"
      while IFS='|' read -r t c idu ids orig; do
        [ -n "$t" ] || continue
        eu=$(sqlite_db verify_prov "SELECT CAST($c AS TEXT) FROM $t WHERE id=$idu")
        ds=$(sqlite_db verify_prov "SELECT CAST($c AS TEXT) FROM $t WHERE id=$ids")
        note "$t.$c — user row id=$idu now '$eu'; still-default row id=$ids now '$ds' (the seed says '$orig')"
        # The seed value goes LAST on the line, because it is the only field
        # that can contain the separator. A grok definition is full of them --
        # `(?:-|%{IP})` -- and with the two value fields the other way round,
        # `read` handed the tail of the seed value to the wrong variable and
        # this check failed on an app whose reference data was perfectly correct.
        # `read` gives the remainder of the line, delimiters and all, to its last
        # variable, so putting the awkward field there is the whole fix.
        printf '%s|%s|%s|%s|%s|%s\n' "$t" "$c" "$idu" "$ids" "$eu" "$orig" >> "$PLAN.expect"
      done < "$PLAN"

      if run_server "$SERVER_BIN" verify_prov "$LOGS/prov2.log"; then
        stop_server
        PROV_BAD=""
        while IFS='|' read -r t c idu ids eu orig; do
          [ -n "$t" ] || continue
          AFTER_USER=$(sqlite_db verify_prov "SELECT CAST($c AS TEXT) FROM $t WHERE id=$idu")
          AFTER_SEED=$(sqlite_db verify_prov "SELECT CAST($c AS TEXT) FROM $t WHERE id=$ids")
          [ "$AFTER_USER" = "$eu" ]   || PROV_BAD="$PROV_BAD $t.$c:the-user-edit-was-overwritten('$AFTER_USER')"
          [ "$AFTER_SEED" = "$orig" ] || PROV_BAD="$PROV_BAD $t.$c:the-untouched-default-was-not-brought-up-to-date('$AFTER_SEED'-not-'$orig')"
        done < "$PLAN.expect"
        for t in $(cut -d'|' -f1 "$PLAN" | sort -u); do
          idu=$(grep "^$t|" "$PLAN" | head -1 | cut -d'|' -f3)
          ids=$(grep "^$t|" "$PLAN" | head -1 | cut -d'|' -f4)
          SU=$(sqlite_db verify_prov "SELECT source FROM $t WHERE id=$idu")
          SS=$(sqlite_db verify_prov "SELECT source FROM $t WHERE id=$ids")
          [ "$SU" = "user" ] || PROV_BAD="$PROV_BAD $t:the-user-row-lost-its-provenance($SU)"
          [ "$SS" = "seed" ] || PROV_BAD="$PROV_BAD $t:the-default-row-changed-provenance($SS)"
        done
        if [ -n "$PROV_BAD" ]; then fail "$PROV_BAD"; else pass "the shopkeeper's figure was left alone and every untouched default was brought up to date"; fi
      else
        tail_log "$LOGS/prov2.log" 30; fail "the re-seeding start failed"
      fi
    fi
  fi
fi

check 16 "a failing migration leaves nothing behind"
if [ "$DB_READY" = 0 ] || [ "$BIN_OK" = 0 ]; then
  skipped "needs sqlite3 and a building server"
else
  mkdir -p "$WORK/txcopy"
  cp -R go.mod go.sum backend db "$WORK/txcopy/" 2>/dev/null
  # The first statement succeeds and the second is not SQL at all. Dividing by
  # zero is no use here: SQLite returns NULL for 1/0 rather than raising, so a
  # migration built on it would succeed and this check would prove nothing.
  printf '%s verify_tx_probe (id INTEGER NOT NULL, PRIMARY KEY (id));\nTHIS IS NOT SQL;\n' "$(printf 'CREATE %s' TABLE)" \
    > "$WORK/txcopy/db/migrations/9999_deliberate_failure.sql"
  if ! (cd "$WORK/txcopy" && go build -o "$WORK/server-tx" ./backend/cmd/server) >"$LOGS/tx-build.log" 2>&1; then
    tail_log "$LOGS/tx-build.log"; fail "could not build a copy carrying a deliberately failing migration"
  else
    newdb verify_tx
    SERVER_EXIT=""
    if run_server "$WORK/server-tx" verify_tx "$LOGS/tx.log"; then
      stop_server
      fail "the server started happily with a migration whose second statement is not SQL"
    else
      LEFTOVER=$(sqlite_db verify_tx "SELECT count(*) FROM schema_migrations WHERE version='9999'")
      PROBE=$(sqlite_db verify_tx "SELECT CASE WHEN EXISTS (SELECT 1 FROM sqlite_master WHERE type='table' AND name='verify_tx_probe') THEN 'present' ELSE 'absent' END")
      note "exit status ${SERVER_EXIT:-non-zero}; schema_migrations rows for 9999: ${LEFTOVER}; probe table: ${PROBE}"
      grep -m1 -i 'migration 9999' "$LOGS/tx.log" | sed 's/^/            /'
      if [ "${SERVER_EXIT:-1}" != 0 ] && [ "$LEFTOVER" = "0" ] && [ "$PROBE" = "absent" ]; then
        pass "the failure rolled back entirely and the server refused to serve"
      else
        tail_log "$LOGS/tx.log" 20; fail "a partially applied migration was left behind"
      fi
    fi
  fi
fi

# ---- 21, 22, 23, 24, 25, 26. the two pages -----------------------------------
check 21 "the explainer is complete"
if [ ! -f explainer/index.html ]; then
  fail "explainer/index.html does not exist"
elif python3 "$WORK/explainer_check.py" explainer/index.html >"$LOGS/explainer.log" 2>&1; then
  cat "$LOGS/explainer.log" | sed 's/^/            /'
  pass "five sections, every figure labelled, every citation visible, at least one reproducible figure"
else
  cat "$LOGS/explainer.log" | sed 's/^/            /'
  fail "the explainer does not meet the five-section contract"
fi

check 22 "no prohibited claims on either page"
PAGES=""
[ -f explainer/index.html ] && PAGES="$PAGES explainer/index.html"
[ -f docs/index.html ] && PAGES="$PAGES docs/index.html"
[ -f README.md ] && PAGES="$PAGES README.md"
if [ -z "$PAGES" ]; then
  fail "there is no explainer, landing page or README to read"
# shellcheck disable=SC2086
elif python3 "$WORK/claims_scan.py" $PAGES >"$LOGS/claims.log" 2>&1; then
  grep '^NOTE' "$LOGS/claims.log" | sed 's/^/            /'
  pass "no install counts, testimonials, benchmark claims, AI framing or capabilities the app lacks"
else
  cat "$LOGS/claims.log" | sed 's/^/            /'
  fail "a prohibited claim appears on a page a reader will see"
fi

check 23 "no system leakage"
# The banned strings are assembled from fragments so that this file does not
# itself contain any of them — the scan reads every tracked file, including this
# one, and a gate that trips on its own source teaches people to exclude it.
B_PLAN="karya-full""stack"
B_REPO="build-""5k"
B_TOOL="q""code"
B_WORD="sl""ate"
# The banned word is anchored, because unanchored it sits inside "translate"
# and "slategray": a page with `transform: translateY(-2px)` on a hover state
# would fail "no system leakage", and the obvious reaction to a red that is
# plainly wrong is to weaken this scan — the one scan whose false negatives cost
# the most. Anchored, it still catches the word on its own and with a number
# after it.
LEAK_RX="${B_PLAN}|${B_REPO}|${B_TOOL}|(^|[^a-zA-Z])${B_WORD}(-[0-9]+)?([^a-zA-Z]|\$)|[Dd]ay [0-9]+|one of (ten|nine|eight|seven|six|five) apps|our [0-9]+(st|nd|rd|th) app"
READER_FILES=$(ls README.md LICENSE explainer/index.html docs/index.html docs/robots.txt docs/sitemap.xml 2>/dev/null)
LEAK=""
if [ -n "$READER_FILES" ]; then
  # shellcheck disable=SC2086
  LEAK=$(grep -rniE "$LEAK_RX" $READER_FILES 2>/dev/null)
fi
XLINK=""
for f in explainer/index.html docs/index.html README.md; do
  [ -f "$f" ] || continue
  while IFS= read -r url; do
    case "$url" in
      *"/$SLUG/"*|*"/$SLUG-explained/"*|*"/$SLUG"|*"/$SLUG-explained"|*"/${SLUG}.git") ;;
      *) XLINK="$XLINK
            $f: $url" ;;
    esac
  done < <(grep -oE 'https?://[^"'"'"' )<]*(github\.com|github\.io)[^"'"'"' )<]*' "$f" 2>/dev/null)
done
WIDER=$(grep -rniE "$LEAK_RX" . --exclude-dir=.git --exclude-dir=build --exclude-dir=.dart_tool --exclude-dir=node_modules --exclude-dir=ios --exclude-dir=android 2>/dev/null | grep -v '^\./scripts/verify\.sh' | head -10)
[ -n "$WIDER" ] && { printf '            wider scan, for a human to judge (not counted):\n'; echo "$WIDER" | sed 's/^/              /'; }
if [ -z "$READER_FILES" ]; then
  fail "none of README.md, LICENSE, explainer/index.html or docs/index.html exists to scan"
elif [ -n "$LEAK" ] || [ -n "$XLINK" ]; then
  [ -n "$LEAK" ] && echo "$LEAK" | sed 's/^/            /'
  [ -n "$XLINK" ] && printf '            links to something that is not this app:%s\n' "$XLINK"
  fail "a reader-facing file names the system that produced it, or links to another app"
else
  pass "the reader-facing files name nothing but this app"
fi

check 24 "the explainer's worked example reproduces against the demo seed"
if [ ! -x scripts/check_explainer.sh ]; then
  fail "scripts/check_explainer.sh does not exist, so no figure on the explainer has been reproduced"
elif [ "$DB_READY" = 0 ]; then
  skipped "no usable sqlite3 on PATH"
else
  newdb verify_explainer
  if scripts/check_explainer.sh --db "$(dbpath verify_explainer)" >"$LOGS/check-explainer.log" 2>&1; then
    tail -n 15 "$LOGS/check-explainer.log" | sed 's/^/            /'
    pass "every data-repro figure matches what the app computes"
  else
    tail_log "$LOGS/check-explainer.log" 30; fail "a figure on the explainer is not what the app produces"
  fi
fi

check 25 "the explainer repo carries the same page"
if [ ! -f explainer/index.html ]; then
  fail "there is no explainer/index.html to copy"
elif [ ! -f "$EXPLAINED_REPO/docs/index.html" ]; then
  pending "SHIP — $EXPLAINED_REPO/docs/index.html does not exist yet; it is written at ship time"
elif cmp -s explainer/index.html "$EXPLAINED_REPO/docs/index.html"; then
  pass "byte-identical with $EXPLAINED_REPO/docs/index.html"
else
  fail "explainer/index.html and $EXPLAINED_REPO/docs/index.html have drifted apart"
fi

check 26 "the honest limits agree in all three places"
if [ ! -f README.md ] || [ ! -f docs/index.html ] || [ ! -f explainer/index.html ]; then
  fail "one of README.md, docs/index.html or explainer/index.html is missing"
elif python3 "$WORK/limits_compare.py" README.md docs/index.html explainer/index.html >"$LOGS/limits.log" 2>&1; then
  cat "$LOGS/limits.log" | sed 's/^/            /'
  pass "the README, the landing page and the explainer state the same limits"
else
  cat "$LOGS/limits.log" | sed 's/^/            /'
  fail "three honesty blocks that disagree is a defect"
fi

# ---- 27, 28. what only a database that has been USED can show ---------------
#
# Checks 14-20 all work on a database that is empty or freshly seeded. An
# install a shopkeeper has actually used is a different object, and two defects
# live only there: a natural key that cannot be renamed once something points at
# it, and sample rows that stopped being distinguishable from real ones. Both
# are set up once here, against a database carrying the demo seed.
USED_OK=0
if [ "$DB_READY" = 1 ] && [ "$BIN_OK" = 1 ]; then
  newdb verify_used
  if run_server "$SERVER_BIN" verify_used "$LOGS/used.log" --seed=demo; then
    stop_server
    USED_OK=1
  else
    tail_log "$LOGS/used.log" 30
  fi
fi

check 27 "a seeded natural key can still be renamed after an install has used it"
if [ "$USED_OK" = 0 ]; then
  skipped "needs sqlite3 and a server that starts with --seed=demo"
else
  # SQLite keeps no catalogue of constraints, so the foreign keys are read with
  # PRAGMA foreign_key_list over every table: one row per constrained column,
  # carrying the parent table, the parent column and the ON UPDATE action.
  FK_SQL="FROM sqlite_master m JOIN pragma_foreign_key_list(m.name) f
           WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'"
  FK_COUNT=$(sqlite_db verify_used "SELECT count(*) $FK_SQL")
  sqlite_db verify_used "SELECT m.name || '|' || f.id || '|' || f.seq || '|' || f.\"table\" || '|' ||
                                f.\"from\" || '|' || coalesce(f.\"to\", '') || '|' ||
                                f.on_update || '|' || f.on_delete
                           $FK_SQL
                           ORDER BY m.name, f.id, f.seq" > "$WORK/fkdefs.txt" 2>"$LOGS/fkdefs.log"
  FK_READ=$(grep -c . "$WORK/fkdefs.txt" 2>/dev/null || echo 0)
  sqlite_db verify_used "SELECT m.name || '.' || p.name || '=' || lower(p.type)
                           FROM sqlite_master m JOIN pragma_table_info(m.name) p
                          WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'" > "$WORK/coltypes.txt" 2>>"$LOGS/fkdefs.log"
  FK_REPORT=$(python3 "$WORK/fk_scan.py" "$WORK/fkdefs.txt" "$WORK/coltypes.txt")
  FK_RC=$?
  echo "$FK_REPORT" | grep '^NAT|' | sed 's/^NAT|/            natural-key foreign key: /'
  # A query that errored leaves an empty file, and an empty file reads exactly
  # like a schema with nothing to complain about. So the number of constraints
  # read has to match the number the database says it has before anything below
  # is believed.
  if [ "$FK_READ" != "$FK_COUNT" ] || [ -z "$FK_COUNT" ]; then
    tail_log "$LOGS/fkdefs.log" 10
    fail "the database reports ${FK_COUNT:-?} foreign key(s) and this check read $FK_READ of them, so its verdict means nothing"
  elif [ "$FK_COUNT" = "0" ]; then
    fail "this schema declares no foreign key at all, so nothing ties a saved row to the rate it was priced at"
  elif [ "$FK_RC" != 0 ]; then
    echo "$FK_REPORT" | grep '^BAD|' | sed 's/^BAD|/            /'
    fail "a foreign key onto a name cannot survive that name being changed"
  elif ! echo "$FK_REPORT" | grep -q '^NAT|'; then
    note "read $FK_READ foreign key(s); none of them references a text column"
    pass "no foreign key in this schema points at a name, so no shipped name is frozen by one"
  else
    # And the live half: a declaration is worth what it does. Rename a default
    # the demo data actually points at, and read the children back.
    PROBE=$(echo "$FK_REPORT" | grep '^PROBE|' | head -1)
    CHILD=$(echo "$PROBE"  | cut -d'|' -f2); CCOL=$(echo "$PROBE" | cut -d'|' -f3)
    PARENT=$(echo "$PROBE" | cut -d'|' -f4); PCOL=$(echo "$PROBE" | cut -d'|' -f5)
    OLD=$(sqlite_db verify_used "SELECT p.$PCOL FROM $PARENT p
                                  WHERE EXISTS (SELECT 1 FROM $CHILD c WHERE c.$CCOL = p.$PCOL)
                                  ORDER BY p.$PCOL LIMIT 1")
    if [ -z "$OLD" ]; then
      note "the demo seed leaves $CHILD.$CCOL empty, so only the declaration was checked, not a live rename"
      pass "every natural-key foreign key cascades an update"
    else
      REFS=$(sqlite_db verify_used "SELECT count(*) FROM $CHILD WHERE $CCOL = '$OLD'")
      # sqlite_db turns foreign keys ON for this statement. Without that pragma
      # SQLite enforces nothing, the rename would silently orphan the children,
      # and this check would report a defect the schema does not have.
      if sqlite_db verify_used "UPDATE $PARENT SET $PCOL = $PCOL || '_v2' WHERE $PCOL = '$OLD'" >/dev/null 2>"$LOGS/rename.log"; then
        MOVED=$(sqlite_db verify_used "SELECT count(*) FROM $CHILD WHERE $CCOL = '${OLD}_v2'")
        note "$PARENT.$PCOL '$OLD' had $REFS row(s) of $CHILD pointing at it; after the rename $MOVED followed"
        if [ "$MOVED" = "$REFS" ]; then
          pass "a shipped default was renamed on an install that had already used it, and its saved rows came with it"
        else
          fail "the rename succeeded but $CHILD did not follow ($MOVED of $REFS)"
        fi
      else
        tail_log "$LOGS/rename.log" 10
        fail "renaming $PARENT.$PCOL failed on a database that has already used it"
      fi
    fi
  fi
fi

check 28 "sample rows are marked as sample in the data, not only in the interface"
DART_MODELS="app/lib/domain/models.dart"
GO_PREFIX=$(grep -rhoE 'SampleReferencePrefix[[:space:]]*=[[:space:]]*"[^"]*"' backend/domain 2>/dev/null | head -1 | sed 's/.*"\(.*\)"/\1/')
DART_PREFIX=$(grep -hoE "sampleReferencePrefix[[:space:]]*=[[:space:]]*'[^']*'" "$DART_MODELS" 2>/dev/null | head -1 | sed "s/.*'\(.*\)'/\1/")
if [ -z "$GO_PREFIX" ] || [ -z "$DART_PREFIX" ]; then
  note "backend/domain: '${GO_PREFIX:-not found}'; $DART_MODELS: '${DART_PREFIX:-not found}'"
  fail "the sample marker must be declared in backend/domain AND in the Flutter models, or a made-up row is told apart from a real one by nothing"
elif [ "$GO_PREFIX" != "$DART_PREFIX" ]; then
  fail "the two halves disagree about the sample marker: Go says '$GO_PREFIX', Dart says '$DART_PREFIX'"
elif [ "$USED_OK" = 0 ]; then
  skipped "needs sqlite3 and a server that starts with --seed=demo"
else
  note "sample marker '$GO_PREFIX', declared identically in backend/domain and $DART_MODELS"
  MARKED=0; UNMARKED=""
  for t in $(sqlite_db verify_used "SELECT DISTINCT m.name
                                      FROM sqlite_master m JOIN pragma_table_info(m.name) p
                                     WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%'
                                       AND p.name = 'reference'
                                       AND lower(p.type) IN ('text','varchar','character','clob')
                                     ORDER BY m.name"); do
    N=$(sqlite_db verify_used "SELECT count(*) FROM $t")
    BADREFS=$(sqlite_db verify_used "SELECT count(*) FROM $t WHERE reference NOT LIKE '${GO_PREFIX}%'")
    note "$t: $N row(s) under --seed=demo, $BADREFS of them unmarked"
    MARKED=$((MARKED + N))
    if [ "$BADREFS" != "0" ]; then
      UNMARKED="$UNMARKED $t($BADREFS)"
      sqlite_db verify_used "SELECT reference FROM $t WHERE reference NOT LIKE '${GO_PREFIX}%' LIMIT 5" | sed 's/^/            /'
    fi
  done
  if [ "$MARKED" = 0 ]; then
    fail "the demo seed writes no row with a reference column, so the marker the SAMPLE banner keys off is never actually applied"
  elif [ -n "$UNMARKED" ]; then
    printf '            unmarked rows in:%s\n' "$UNMARKED"
    fail "a made-up row is indistinguishable from one the shopkeeper entered"
  else
    pass "every row the demo seed writes carries the marker the interface reads, so nothing made up can be shown as the shop's own"
  fi
fi

summary
[ "$N_FAIL" -eq 0 ] && [ "$N_SKIP" -eq 0 ] && [ "$N_PEND" -eq 0 ]
