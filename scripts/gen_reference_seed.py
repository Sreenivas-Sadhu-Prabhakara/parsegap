#!/usr/bin/env python3
"""Write db/seed/reference.sql and app/lib/data/reference_seed.dart.

The reference seed has three layers and only one of them is typed out by hand:

  * grok_pattern  -- one row per line of the pattern files under db/grok/,
                     copied byte for byte. Typing 679 regular expressions out
                     again would guarantee a transcription error, and a
                     transcription error in this corpus is a report that is
                     wrong about somebody's production pipeline.
  * finding_rule  -- what this app is allowed to say and what each finding
                     leaves open. Written below, because it is the app's own
                     words and nothing else can supply them.
  * run_setting   -- the budgets and caps. Written below too.

The Dart file is generated from exactly the same data, because the browser
demonstration has no binary behind it and has to carry the corpus itself.
test/data/seed_parity_test.dart then reads the SQL back and holds the Dart to
it, so a regeneration that ran for one and not the other is a red test rather
than a page that says something the product does not.

Usage: scripts/gen_reference_seed.py
"""

import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GROK = os.path.join(ROOT, "db", "grok")
UPSTREAM = "logstash-patterns-core v4.3.4"

LIBRARIES = ("ecs-v1", "legacy")

# ---------------------------------------------------------------------------
# finding_rule: every code backend/domain can produce, what it means and what
# it leaves open.
#
# tier 1  the report cannot be read as a coverage figure at all
# tier 2  a pattern cannot do its job
# tier 3  a line the set does not cover
# tier 4  a field that is declared but does not arrive
# ---------------------------------------------------------------------------
RULES = [
    ("PGP-CFG-CONDITIONAL", 1,
     "The configuration branches on a condition, so which patterns a line meets depends on the event.",
     "Which branch any given line would have taken is decided by fields this tool never sees, so every "
     "count below is over a pattern set that may never be reached as a whole. Nothing here says what "
     "share of your traffic the pipeline parses."),
    ("PGP-CFG-SECOND-GROK", 1,
     "The configuration holds more than one grok filter, so a line can be parsed in more than one place.",
     "A line that falls through the first filter may be caught by a later one. This report reads the "
     "first grok filter only, so its unmatched count is an upper bound on the pipeline's, not a "
     "measurement of it."),
    ("PGP-CFG-BREAK-ON-MATCH-OFF", 1,
     "The grok filter sets break_on_match to false, so every pattern is tried against every line.",
     "With break_on_match off, a pattern that fires second still contributes fields, so 'first match "
     "wins' is the wrong model and a per-pattern share of lines does not add up to the whole. This "
     "report is evaluated first-match-wins and does not describe that pipeline."),
    ("PGP-CFG-OTHER-FILTER", 1,
     "Another filter plugin sits in the same configuration and can change a line before grok sees it.",
     "Whether the bytes this report matched against are the bytes grok would receive at runtime "
     "depends on what that plugin does, which is not read here."),
    ("PGP-CFG-PATTERNS-DIR", 1,
     "The grok filter names a patterns_dir, so it resolves names this app has not been given.",
     "A %{NAME} defined in that directory is unknown here and may be the very pattern that carries "
     "the traffic. Nothing below can be read as a coverage figure until those definitions are "
     "supplied as well."),
    ("PGP-CFG-SECOND-FIELD", 1,
     "The grok filter matches against more than one source field.",
     "Each source field carries different bytes, and this report was run against one text. Which "
     "field the log lines supplied here correspond to is not something the configuration says."),
    ("PGP-CFG-UNREADABLE", 1,
     "Part of the pattern set could not be read as an ordered list of expressions.",
     "The text that could not be read may hold further patterns, so both the number of patterns and "
     "the share of lines they cover are figures about the part that was read and not about the file."),
    ("PGP-PAT-COMPILE-FAILED", 2,
     "The expression did not compile, so it was never tried against a single line.",
     "A pattern that this engine refuses may still work in your pipeline, which runs a different "
     "engine. This says the expression could not be built here; it does not say the expression is "
     "wrong."),
    ("PGP-PAT-UNKNOWN-NAME", 2,
     "The expression names a pattern that is not in the chosen library.",
     "The name may be defined in a patterns_dir, in another library, or by a plugin. Nothing here "
     "says the name does not exist -- only that this corpus does not carry it."),
    ("PGP-PAT-RECURSIVE-NAME", 2,
     "The expression expands into itself, so it has no finite form to compile.",
     "Which of the names in the loop was meant to be the base case is not something the corpus can "
     "say."),
    ("PGP-PAT-RETIRED-NAME", 2,
     "The expression names a pattern that is in the library but has been retired here.",
     "A retired row still holds its definition, so this is a statement about this install's corpus "
     "and not about the pattern."),
    ("PGP-PAT-NEVER-FIRED", 2,
     "The pattern compiled and was tried, and no line in this log reached it.",
     "A pattern can be silent because the traffic that needs it is absent from this sample, or "
     "because an earlier pattern in the list matched those lines first, or because an attempt ran "
     "out of budget before this pattern was reached. This report does not distinguish them, the "
     "count beside the finding is the number of lines the pattern was actually answered on, and "
     "none of the three is a reason to delete the pattern."),
    ("PGP-LINE-FELL-THROUGH", 3,
     "Lines of this shape reached the end of the list without matching anything.",
     "Lines are grouped by a normalised shape, so two genuinely different messages that normalise "
     "alike are counted together. The exemplar is one real line; the count is of the shape."),
    ("PGP-LINE-BUDGET-SPENT", 3,
     "Matching this line ran past its budget and was abandoned, so the line was neither matched nor "
     "ruled out.",
     "A line that ran out of budget might have matched had it been given longer. It is counted "
     "separately for that reason: it is not part of the unmatched total, and it is not in the "
     "coverage denominator either, because nothing was determined about it."),
    ("PGP-LINE-NOT-EXAMINED", 3,
     "The run stopped before these lines, so nothing was tried against them.",
     "Nothing at all is known about these lines. They are excluded from the coverage denominator "
     "rather than counted as unmatched."),
    ("PGP-FIELD-ALWAYS-EMPTY", 4,
     "The expression declares this field and no matched line produced a value for it.",
     "An optional group that never participates is indistinguishable here from one that participates "
     "and captures nothing, and neither is necessarily wrong."),
    ("PGP-FIELD-SOMETIMES-EMPTY", 4,
     "The expression declares this field and some matched lines produced no value for it.",
     "Whether a missing value is a gap in the log or a deliberate optional group is not something "
     "the pattern set says."),
    ("PGP-FIELD-DECLARED-TWICE", 4,
     "The expression declares the same field name more than once.",
     "Engines differ here: this one accepts the duplicate and keeps every capture, some reject the "
     "expression outright, and which capture a downstream consumer sees is not settled by the "
     "pattern."),
]

# ---------------------------------------------------------------------------
# run_setting: the budgets and caps. Round numbers, drawn from nothing.
# ---------------------------------------------------------------------------
SETTINGS = [
    ("match_budget_ms", "Budget for matching one line", "ms", 250),
    ("run_budget_ms", "Budget for a whole run", "ms", 60000),
    ("max_lines", "Lines examined in one run", "lines", 200000),
    ("max_log_bytes", "Largest log this app reads", "bytes", 8000000),
    ("max_pattern_set_bytes", "Largest pattern set this app reads", "bytes", 200000),
    ("max_clusters", "Fall-through shapes listed", "shapes", 20),
    ("cluster_exemplars", "Example lines shown per shape", "lines", 2),
    ("shape_chars", "Characters of a line kept in its shape", "characters", 160),
    ("max_findings", "Findings carried by one report", "findings", 500),
    ("excerpt_chars", "Characters of a line quoted back", "characters", 200),
]


def q(s):
    """A SQL single-quoted string literal."""
    return "'" + s.replace("'", "''") + "'"


def dartq(s):
    """A Dart single-quoted string literal, with no interpolation."""
    out = s.replace("\\", "\\\\").replace("'", "\\'").replace("$", "\\$")
    out = out.replace("\r", "\\r").replace("\n", "\\n")
    return "'" + out + "'"


def read_library(lib):
    """Every pattern in one library, as (name, definition, citation).

    A name that appears in two files of the same library is kept once, from the
    first file in sorted order, and the duplicate is returned separately so a
    test can assert the two definitions were identical and nothing was lost.
    """
    directory = os.path.join(GROK, lib)
    first = {}
    order = []
    dropped = []
    for filename in sorted(os.listdir(directory)):
        path = os.path.join(directory, filename)
        if not os.path.isfile(path):
            continue
        with open(path, encoding="utf-8") as fh:
            for line in fh:
                line = line.rstrip("\n").rstrip("\r")
                if not line.strip() or line.lstrip().startswith("#"):
                    continue
                if " " not in line:
                    sys.exit("%s/%s: %r is not NAME<space>DEFINITION" % (lib, filename, line[:60]))
                name, definition = line.split(" ", 1)
                citation = "%s, patterns/%s/%s" % (UPSTREAM, lib, filename)
                if name in first:
                    dropped.append((name, definition, citation))
                    continue
                first[name] = (definition, citation)
                order.append(name)
    rows = [(n, first[n][0], first[n][1]) for n in order]
    return rows, dropped


HEADER = """\
-- Reference seed: the pattern library this app ships, what it is allowed to
-- say, and the budgets it says it under.
--
-- GENERATED by scripts/gen_reference_seed.py. Do not hand-edit: change the
-- files under db/grok/ or the tables in that script and run it again.
--
-- Applied on EVERY start, inside its own transaction, after all migrations.
--
-- The provenance rule, which every statement below follows exactly:
--
--   INSERT ... VALUES (..., 'seed')
--   ON CONFLICT (<natural key>) DO UPDATE
--      SET <value columns>
--    WHERE <table>.source = 'seed';
--
-- The WHERE clause is on the TARGET TABLE's source, not EXCLUDED.source. That
-- is what makes a row somebody edited untouchable: any write through the app
-- sets source = 'user', and this statement then never reaches it again.
--
-- The DO UPDATE SET list never assigns source, updated_at or active:
--   * source, because a 'seed' row must stay 'seed' and a 'user' row is not
--     reached at all;
--   * updated_at, because it records somebody's edits, and re-applying an
--     unchanged seed must leave every value identical;
--   * active, because a pattern or a rule somebody retired must stay retired.
--
-- WHERE THE PATTERNS COME FROM.
--
-- Every grok_pattern row below is one line of one file under db/grok/, copied
-- byte for byte, and citation names that file. The files are
-- %(upstream)s, Apache License 2.0; db/grok/LICENSE.txt and
-- db/grok/NOTICE.TXT are that project's own, and db/grok/PROVENANCE.md says
-- where each one came from. TestShippedDefinitionsAreVerbatim in backend/store
-- reads the files back and fails if any definition here has drifted from the
-- line it was taken from.
--
-- The rules and the settings are this app's own words and its own round
-- numbers. The settings are drawn from nothing and every screen labels them
-- editable defaults with no source.
""" % {"upstream": UPSTREAM}


def main():
    sql = [HEADER]
    dart_patterns = []

    total = 0
    for lib in LIBRARIES:
        rows, dropped = read_library(lib)
        total += len(rows)
        sql.append("\n-- %s: %d patterns, from %s\n" % (lib, len(rows), UPSTREAM))
        if dropped:
            sql.append("-- %d name(s) appear twice in this library and are seeded once, from the\n"
                       "-- first file in sorted order: %s\n"
                       % (len(dropped), ", ".join(sorted({d[0] for d in dropped}))))
        for name, definition, citation in rows:
            sql.append(
                "INSERT INTO grok_pattern (profile_id, library, name, definition, citation, source)\n"
                "VALUES (1, %s, %s, %s, %s, 'seed')\n"
                "ON CONFLICT (profile_id, library, name) DO UPDATE\n"
                "   SET definition = EXCLUDED.definition,\n"
                "       citation   = EXCLUDED.citation\n"
                " WHERE grok_pattern.source = 'seed';\n"
                % (q(lib), q(name), q(definition), q(citation)))
            dart_patterns.append(
                "  GrokPattern(\n"
                "    library: %s,\n"
                "    name: %s,\n"
                "    definition: %s,\n"
                "    citation: %s,\n"
                "    active: true,\n"
                "    source: Source.seed,\n"
                "  ),\n" % (dartq(lib), dartq(name), dartq(definition), dartq(citation)))

    sql.append("\n-- What this app is allowed to say, and what each finding leaves open.\n")
    dart_rules = []
    for code, tier, title, leaves in RULES:
        sql.append(
            "INSERT INTO finding_rule (profile_id, code, title, tier, leaves_open, source)\n"
            "VALUES (1, %s, %s, %d, %s, 'seed')\n"
            "ON CONFLICT (profile_id, code) DO UPDATE\n"
            "   SET title       = EXCLUDED.title,\n"
            "       tier        = EXCLUDED.tier,\n"
            "       leaves_open = EXCLUDED.leaves_open\n"
            " WHERE finding_rule.source = 'seed';\n"
            % (q(code), q(title), tier, q(leaves)))
        dart_rules.append(
            "  FindingRule(\n"
            "    code: %s,\n"
            "    title: %s,\n"
            "    tier: Tier(%d),\n"
            "    leavesOpen: %s,\n"
            "    active: true,\n"
            "    source: Source.seed,\n"
            "  ),\n" % (dartq(code), dartq(title), tier, dartq(leaves)))

    sql.append("\n-- The budgets and caps a run is carried out under. Round numbers, uncited.\n")
    dart_settings = []
    for key, label, unit, value in SETTINGS:
        sql.append(
            "INSERT INTO run_setting (profile_id, setting_key, label, unit, value_int, source)\n"
            "VALUES (1, %s, %s, %s, %d, 'seed')\n"
            "ON CONFLICT (profile_id, setting_key) DO UPDATE\n"
            "   SET label     = EXCLUDED.label,\n"
            "       unit      = EXCLUDED.unit,\n"
            "       value_int = EXCLUDED.value_int\n"
            " WHERE run_setting.source = 'seed';\n"
            % (q(key), q(label), q(unit), value))
        dart_settings.append(
            "  RunSetting(\n"
            "    key: %s,\n"
            "    label: %s,\n"
            "    unit: %s,\n"
            "    valueInt: %d,\n"
            "    source: Source.seed,\n"
            "  ),\n" % (dartq(key), dartq(label), dartq(unit), value))

    out_sql = os.path.join(ROOT, "db", "seed", "reference.sql")
    with open(out_sql, "w", encoding="utf-8") as fh:
        fh.write("\n".join(sql) if False else "".join(sql))

    dart = [
        "// The corpus the browser demonstration carries.\n"
        "//\n"
        "// GENERATED by scripts/gen_reference_seed.py from the same data as\n"
        "// db/seed/reference.sql. The demonstration has no binary behind it, so without\n"
        "// this it would have nothing to expand a pattern set against.\n"
        "//\n"
        "// Do not hand-edit: regenerate, and test/data/seed_parity_test.dart will say so\n"
        "// if the two have drifted apart.\n"
        "library;\n\n"
        "import '../domain/models.dart';\n\n"
        "/// Every shipped pattern, in the order the reference seed writes them.\n"
        "const List<GrokPattern> referencePatterns = <GrokPattern>[\n",
    ]
    dart.extend(dart_patterns)
    dart.append("];\n\n/// Every shipped finding rule, in the order the reference seed writes them.\n"
                "const List<FindingRule> referenceRules = <FindingRule>[\n")
    dart.extend(dart_rules)
    dart.append("];\n\n/// Every shipped setting, in the order the reference seed writes them.\n"
                "const List<RunSetting> referenceSettings = <RunSetting>[\n")
    dart.extend(dart_settings)
    dart.append("];\n")

    out_dart = os.path.join(ROOT, "app", "lib", "data", "reference_seed.dart")
    os.makedirs(os.path.dirname(out_dart), exist_ok=True)
    with open(out_dart, "w", encoding="utf-8") as fh:
        fh.write("".join(dart))

    print("wrote %s: %d patterns, %d rules, %d settings"
          % (os.path.relpath(out_sql, ROOT), total, len(RULES), len(SETTINGS)))
    print("wrote %s" % os.path.relpath(out_dart, ROOT))


if __name__ == "__main__":
    main()
