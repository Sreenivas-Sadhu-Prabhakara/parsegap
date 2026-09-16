-- Initial schema.
--
-- Shape rules this file obeys, and every later migration must too:
--   * all column definitions precede all table-level constraints (a table-level
--     constraint followed by a column definition is a parse error, which would
--     abort the rest of the script and make every later constraint test pass
--     vacuously);
--   * every table carries profile_id, and every tenant-scoped foreign key is
--     COMPOSITE. A single-column REFERENCES parent(id) does not enforce
--     tenancy;
--   * every reference-seeded table carries the provenance column verbatim and a
--     natural UNIQUE key that seed files can target;
--   * a foreign key whose parent column is a NAME declares ON UPDATE CASCADE,
--     so a shipped default can still be renamed on an install that has saved a
--     row pointing at it;
--   * no BEGIN/COMMIT: the runner owns the transaction.
--
-- Three things SQLite makes the author decide, which a server database decides
-- for you:
--
--   * There is no BIGSERIAL. Every id here is `id INTEGER NOT NULL` with
--     `PRIMARY KEY (id)`, which makes the column an alias for the table's
--     rowid: insert without it and SQLite assigns the next integer.
--     AUTOINCREMENT is deliberately not used; nothing in this app deletes a
--     row, so there is no reuse to prevent and no sqlite_sequence write to pay
--     for.
--   * There is no DATE and no TIMESTAMPTZ. A date is TEXT in strict YYYY-MM-DD
--     and a timestamp is TEXT in ISO-8601 UTC to the second. Both shapes are
--     checked with GLOB, never with LIKE: `_` is a LIKE wildcard but an
--     ordinary character to GLOB, so the familiar '____-__-__' form silently
--     matches nothing and the column ends up with no check at all. A GLOB check
--     is only a shape check either way, so the semantic rule (a month is 01 to
--     12, a day is inside that month) is backend/domain's, where it can be
--     answered with a 400 naming the field instead of a driver error.
--   * There is no BOOLEAN. A flag is INTEGER constrained to (0, 1), which is
--     what Go's database/sql binds a bool as and scans a bool back from.

CREATE TABLE IF NOT EXISTS profiles (
    id          INTEGER NOT NULL,
    name        TEXT    NOT NULL,
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (name),
    CHECK (length(name) BETWEEN 1 AND 60),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

-- The FK target for everything else must exist before anything else. This is
-- the only row any migration is allowed to insert; all other data comes from
-- db/seed/.
INSERT INTO profiles (id, name) VALUES (1, 'default')
ON CONFLICT (id) DO NOTHING;

-- The pattern library: the named pieces a grok expression is built out of.
--
-- Every row is one line of one file under db/grok/, copied verbatim. citation
-- names the file it came from, and a test in backend/store reads the file back
-- and fails if the two have drifted apart, so the quote in the column is the
-- quote in the source and not a paraphrase of it.
--
-- Two libraries ship, because Logstash ships two and a pattern set written for
-- one does not resolve against the other: 'ecs-v1', whose capture names are ECS
-- field paths, and 'legacy', whose capture names are the older short ones. The
-- library is part of the natural key, so the same name can exist in both.
--
-- Reference-seeded, so it carries source. A definition somebody has edited is
-- theirs: the next version's reference seed updates the rows that are still
-- 'seed' and never touches the rest. A pattern that is in the way is retired
-- with active = 0 rather than deleted, because deleting it would only invite
-- the next reference seed to put it back.
CREATE TABLE IF NOT EXISTS grok_pattern (
    id          INTEGER NOT NULL,
    profile_id  INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    library     TEXT    NOT NULL,
    name        TEXT    NOT NULL,
    definition  TEXT    NOT NULL,
    citation    TEXT    NOT NULL,
    active      INTEGER NOT NULL DEFAULT 1,
    source      TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user')),
    created_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at  TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (profile_id, id),
    UNIQUE (profile_id, library, name),
    CHECK (active IN (0, 1)),
    CHECK (length(library) BETWEEN 1 AND 40),
    CHECK (length(name) BETWEEN 1 AND 64),
    CHECK (length(definition) BETWEEN 1 AND 8000),
    CHECK (length(citation) BETWEEN 1 AND 300),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z'),
    CHECK (updated_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

-- What this app is allowed to say, and how loudly.
--
-- backend/domain can notice a dozen things about a pattern set and a log file,
-- but it reports only what this table carries a rule for: a raw observation
-- whose code is not here, or whose rule has been retired, is dropped. That is
-- what makes these rows the product rather than a table of documentation.
--
-- tier is the four-way axis this app defines:
--   1  the report cannot be read as a coverage figure at all
--   2  a pattern cannot do its job
--   3  a line the set does not cover
--   4  a field that is declared but arrives empty
--
-- The column is CHECKed only for tier >= 1, not for tier <= 4, on purpose. The
-- upper bound is a semantic rule about a scale this app defines, and a semantic
-- rule belongs in backend/domain where it can be answered with a message naming
-- the field.
--
-- leaves_open is the honest half of every finding: what the finding does NOT
-- settle. It is a column rather than a sentence in the code because a reader
-- who thinks it overstates or understates the case should be able to change it.
CREATE TABLE IF NOT EXISTS finding_rule (
    id           INTEGER NOT NULL,
    profile_id   INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    code         TEXT    NOT NULL,
    title        TEXT    NOT NULL,
    tier         INTEGER NOT NULL,
    leaves_open  TEXT    NOT NULL,
    active       INTEGER NOT NULL DEFAULT 1,
    source       TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user')),
    created_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (profile_id, id),
    UNIQUE (profile_id, code),
    CHECK (active IN (0, 1)),
    CHECK (length(code) BETWEEN 1 AND 64),
    CHECK (length(title) BETWEEN 1 AND 200),
    CHECK (tier >= 1),
    CHECK (length(leaves_open) BETWEEN 1 AND 600),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z'),
    CHECK (updated_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

-- The budgets and caps a run is carried out under.
--
-- None of these is drawn from anywhere and none is presented as if it were.
-- They are round numbers picked so a run finishes and a report stays readable,
-- and every screen labels them editable defaults with no source.
CREATE TABLE IF NOT EXISTS run_setting (
    id           INTEGER NOT NULL,
    profile_id   INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    setting_key  TEXT    NOT NULL,
    label        TEXT    NOT NULL,
    unit         TEXT    NOT NULL,
    value_int    INTEGER NOT NULL,
    source       TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user')),
    created_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at   TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (profile_id, id),
    UNIQUE (profile_id, setting_key),
    CHECK (length(setting_key) BETWEEN 1 AND 64),
    CHECK (length(label) BETWEEN 1 AND 120),
    CHECK (length(unit) BETWEEN 1 AND 24),
    CHECK (value_int >= 1),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z'),
    CHECK (updated_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

-- A saved run: the pattern set and the log that were put in, kept verbatim, and
-- the counts that came out.
--
-- Both texts are kept because a report without the bytes it was made from
-- cannot be re-derived, and a figure nobody can re-derive is a figure that has
-- to be taken on trust.
--
-- engine records which regular-expression library did the matching. It is
-- stored per report rather than assumed, because it is the one fact about a
-- coverage figure here that a reader most needs and that changes between
-- versions of this app: the engine is not the one Logstash runs, and a saved
-- report has to keep saying which one produced it.
--
-- modelled is 0 when the pattern set could not be read as an ordered,
-- first-match-wins list -- a conditional, a second grok filter, another filter
-- plugin, break_on_match => false. A report with modelled = 0 carries no
-- coverage figure at all, and coverage_bp is then NULL rather than zero.
CREATE TABLE IF NOT EXISTS run_report (
    id                 INTEGER NOT NULL,
    profile_id         INTEGER NOT NULL REFERENCES profiles (id) ON DELETE CASCADE,
    reference          TEXT    NOT NULL,
    title              TEXT    NOT NULL,
    pattern_set_name   TEXT    NOT NULL,
    log_name           TEXT    NOT NULL,
    run_date           TEXT    NOT NULL,
    library            TEXT    NOT NULL,
    engine             TEXT    NOT NULL,
    pattern_set_text   TEXT    NOT NULL,
    log_text           TEXT    NOT NULL,
    modelled           INTEGER NOT NULL,
    line_count         INTEGER NOT NULL,
    examined_count     INTEGER NOT NULL,
    matched_count      INTEGER NOT NULL,
    unmatched_count    INTEGER NOT NULL,
    timed_out_count    INTEGER NOT NULL,
    not_examined_count INTEGER NOT NULL,
    entry_count        INTEGER NOT NULL,
    compiled_count     INTEGER NOT NULL,
    fired_count        INTEGER NOT NULL,
    coverage_bp        INTEGER,
    finding_count      INTEGER NOT NULL,
    source             TEXT NOT NULL DEFAULT 'user' CHECK (source IN ('seed','user')),
    created_at         TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    updated_at         TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (profile_id, id),
    UNIQUE (profile_id, reference),
    CHECK (length(reference) BETWEEN 1 AND 40),
    CHECK (length(title) BETWEEN 1 AND 120),
    CHECK (length(pattern_set_name) BETWEEN 1 AND 200),
    CHECK (length(log_name) BETWEEN 1 AND 200),
    CHECK (length(library) BETWEEN 1 AND 40),
    CHECK (length(engine) BETWEEN 1 AND 120),
    CHECK (length(pattern_set_text) BETWEEN 1 AND 200000),
    CHECK (length(log_text) BETWEEN 1 AND 8000000),
    CHECK (modelled IN (0, 1)),
    CHECK (line_count >= 0),
    CHECK (examined_count >= 0),
    CHECK (matched_count >= 0),
    CHECK (unmatched_count >= 0),
    CHECK (timed_out_count >= 0),
    CHECK (not_examined_count >= 0),
    CHECK (entry_count >= 0),
    CHECK (compiled_count >= 0),
    CHECK (fired_count >= 0),
    CHECK (finding_count >= 0),
    -- Coverage is basis points, not a float and not a rounded percentage:
    -- 100.00% is 10000. It is NULL, never 0, when there is nothing to divide
    -- by or nothing the figure could honestly describe.
    CHECK (coverage_bp IS NULL OR (coverage_bp >= 0 AND coverage_bp <= 10000)),
    CHECK (run_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z'),
    CHECK (updated_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

-- One finding of one saved run.
--
-- The rule's wording and what it leaves open are copied in rather than joined
-- at read time, so a report keeps the words it was produced under: editing a
-- rule changes what the NEXT report says, never what an old one said.
-- rule_code still points at the corpus, because the report has to be able to
-- say which rule it is and to follow that rule if it is renamed.
--
-- A finding is anchored to a place in what the user put in. location_kind says
-- which of the two inputs, location_name is the file name as the user gave it,
-- and location_line is the line inside it -- 0 where the finding is about the
-- set as a whole rather than about one line of it.
CREATE TABLE IF NOT EXISTS run_finding (
    id             INTEGER NOT NULL,
    profile_id     INTEGER NOT NULL,
    run_id         INTEGER NOT NULL,
    finding_no     INTEGER NOT NULL,
    rule_code      TEXT    NOT NULL,
    tier           INTEGER NOT NULL,
    location_kind  TEXT    NOT NULL,
    location_name  TEXT    NOT NULL,
    location_line  INTEGER NOT NULL,
    entry_index    INTEGER NOT NULL,
    detail         TEXT    NOT NULL DEFAULT '',
    excerpt        TEXT    NOT NULL DEFAULT '',
    rule_title     TEXT    NOT NULL DEFAULT '',
    leaves_open    TEXT    NOT NULL DEFAULT '',
    created_at     TEXT    NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (id),
    UNIQUE (profile_id, id),
    UNIQUE (profile_id, run_id, finding_no),
    FOREIGN KEY (profile_id, run_id) REFERENCES run_report (profile_id, id) ON DELETE CASCADE,
    -- ON UPDATE CASCADE because rule_code points at a NAME, not at a surrogate
    -- id, and a name is the thing a later version renames. Without it, a
    -- version that renames a shipped code aborts its migration on every install
    -- that has saved a report mentioning it, and the server then refuses to
    -- start for good. ON DELETE stays RESTRICT: a rule a saved report was
    -- produced under is retired with active = 0, never removed underneath it.
    FOREIGN KEY (profile_id, rule_code) REFERENCES finding_rule (profile_id, code)
        ON DELETE RESTRICT ON UPDATE CASCADE,
    CHECK (finding_no >= 1),
    CHECK (tier >= 0),
    CHECK (length(rule_code) BETWEEN 1 AND 64),
    CHECK (location_kind IN ('pattern-set', 'log', 'run')),
    CHECK (length(location_name) <= 200),
    CHECK (location_line >= 0),
    CHECK (entry_index >= 0),
    CHECK (length(detail) <= 600),
    CHECK (length(excerpt) <= 2000),
    CHECK (length(rule_title) <= 200),
    CHECK (length(leaves_open) <= 600),
    CHECK (created_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);

CREATE INDEX IF NOT EXISTS grok_pattern_library_idx ON grok_pattern (profile_id, library, name);
CREATE INDEX IF NOT EXISTS run_report_profile_date_idx ON run_report (profile_id, run_date DESC, id DESC);
CREATE INDEX IF NOT EXISTS run_finding_rule_idx ON run_finding (profile_id, rule_code);
