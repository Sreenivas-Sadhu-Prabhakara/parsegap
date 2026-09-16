-- Bootstrap DDL for the migration ledger itself.
--
-- This is NOT a migration: it is executed by the runner before it can read the
-- ledger, so it can never be recorded in the ledger it creates. It lives here,
-- under db/, so that every CREATE TABLE in the codebase is in one place.
--
-- applied_at is TEXT because SQLite has no date or timestamp type. The shape is
-- fixed with a GLOB check -- not a LIKE pattern: in a GLOB pattern `_` is an
-- ordinary character, so the LIKE-style `'____-__-__'` form matches nothing at
-- all and a column checked that way is a column with no check on it.
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     TEXT NOT NULL,
    applied_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
    PRIMARY KEY (version),
    CHECK (applied_at GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]Z')
);
