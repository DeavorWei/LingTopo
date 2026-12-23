package database

import (
	"database/sql"
	"fmt"

	_ "github.com/glebarez/go-sqlite"
)

const globalSchemaDDL = `
CREATE TABLE IF NOT EXISTS projects_registry (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    db_filename     TEXT NOT NULL UNIQUE,
    project_code    TEXT NOT NULL DEFAULT '',
    customer        TEXT NOT NULL DEFAULT '',
    author          TEXT NOT NULL DEFAULT '',
    version         TEXT NOT NULL DEFAULT 'v1.0',
    description     TEXT NOT NULL DEFAULT '',
    last_opened_at  TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS project_file_operations (
    id TEXT PRIMARY KEY, project_id TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK(kind IN ('register','replace','delete')),
    state TEXT NOT NULL CHECK(state IN ('prepared','committed')),
    live_path TEXT NOT NULL, evidence_dir TEXT NOT NULL,
    old_sha256 TEXT NOT NULL, new_sha256 TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS interface_type_dict (
    code                 TEXT PRIMARY KEY,
    name                 TEXT NOT NULL,
    connector            TEXT NOT NULL,
    default_rate         TEXT NOT NULL,
    supported_rates_json TEXT NOT NULL,
    port_role            TEXT NOT NULL DEFAULT 'service',
    default_prefix       TEXT NOT NULL,
    description          TEXT NOT NULL DEFAULT '',
    allowed_parts_json   TEXT NOT NULL,
    sort_order           INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS device_templates (
    id                 TEXT PRIMARY KEY,
    vendor             TEXT NOT NULL DEFAULT 'Generic',
    category           TEXT NOT NULL,
    form_factor        TEXT NOT NULL DEFAULT 'fixed',
    model              TEXT NOT NULL,
    display_name       TEXT NOT NULL DEFAULT '',
    u_height           INTEGER NOT NULL DEFAULT 1,
    icon_type          TEXT NOT NULL DEFAULT 'switch_fixed',
    port_groups_json   TEXT NOT NULL DEFAULT '[]',
    chassis_slots_json TEXT NOT NULL DEFAULT '{}',
    remark             TEXT NOT NULL DEFAULT '',
    is_builtin         INTEGER NOT NULL DEFAULT 0,
    created_at         TEXT NOT NULL DEFAULT '',
    updated_at         TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS linecard_templates (
    id               TEXT PRIMARY KEY,
    vendor           TEXT NOT NULL DEFAULT 'Generic',
    card_model       TEXT NOT NULL,
    card_desc        TEXT NOT NULL DEFAULT '',
    port_groups_json TEXT NOT NULL,
    is_builtin       INTEGER NOT NULL DEFAULT 0,
    created_at       TEXT NOT NULL DEFAULT ''
);
`

const globalV2DDL = `
CREATE TABLE IF NOT EXISTS optic_module_dict (
    model             TEXT PRIMARY KEY,
    rate              TEXT NOT NULL,
    connector         TEXT NOT NULL,
    fiber_mode        TEXT NOT NULL,
    fiber_cores       INTEGER NOT NULL DEFAULT 2,
    optical_interface TEXT NOT NULL,
    nominal_distance  TEXT NOT NULL DEFAULT '',
    interop_group     TEXT NOT NULL,
    pair_group        TEXT NOT NULL DEFAULT '',
    is_builtin        INTEGER NOT NULL DEFAULT 0,
    remark            TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS fiber_type_dict (
    name              TEXT PRIMARY KEY,
    fiber_mode        TEXT NOT NULL,
    fiber_cores       INTEGER NOT NULL DEFAULT 2,
    optical_interface TEXT NOT NULL,
    is_builtin        INTEGER NOT NULL DEFAULT 0,
    remark            TEXT NOT NULL DEFAULT ''
);
`

const globalV3DDL = `
CREATE TABLE IF NOT EXISTS port_alias_dict (
    alias      TEXT PRIMARY KEY,
    canonical  TEXT NOT NULL,
    vendor     TEXT NOT NULL DEFAULT 'Generic',
    is_builtin INTEGER NOT NULL DEFAULT 0,
    remark     TEXT NOT NULL DEFAULT ''
);
`

const globalV4DDL = `
CREATE TABLE IF NOT EXISTS global_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);
`

// OpenGlobalDB opens and migrates ./lingTopoData/db/global.db, seeding standard builtin data.
func OpenGlobalDB(dbPath string) (*sql.DB, error) {
	dsn, err := sqliteDSN(dbPath, "")
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open global.db: %w", err)
	}
	db.SetMaxOpenConns(1)

	if err := MigrateGlobalDB(db, dbPath); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate global.db schema: %w", err)
	}

	if err := SeedBuiltinData(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("seed builtin data: %w", err)
	}

	return db, nil
}
