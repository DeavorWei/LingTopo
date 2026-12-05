package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const projectSchemaDDL = `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA foreign_keys = ON;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS project_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_cabinets (
    id         TEXT PRIMARY KEY,
    region     TEXT NOT NULL DEFAULT '默认区域',
    room       TEXT NOT NULL,
    cabinet    TEXT NOT NULL,
    total_u    INTEGER NOT NULL DEFAULT 42,
    sort_order INTEGER NOT NULL DEFAULT 0,
    remark     TEXT NOT NULL DEFAULT '',
    UNIQUE(region, room, cabinet)
);

CREATE TABLE IF NOT EXISTS project_devices (
    id                     TEXT PRIMARY KEY,
    hostname               TEXT NOT NULL UNIQUE,
    template_id            TEXT NOT NULL DEFAULT '',
    template_snapshot_json TEXT NOT NULL DEFAULT '{}',
    vendor                 TEXT NOT NULL DEFAULT '',
    category               TEXT NOT NULL,
    form_factor            TEXT NOT NULL DEFAULT 'fixed',
    model                  TEXT NOT NULL,
    role                   TEXT NOT NULL DEFAULT '',
    region                 TEXT NOT NULL DEFAULT '',
    room                   TEXT NOT NULL DEFAULT '',
    cabinet                TEXT NOT NULL DEFAULT '',
    u_start                INTEGER,
    u_height               INTEGER NOT NULL DEFAULT 1,
    mgmt_ip                TEXT NOT NULL DEFAULT '',
    chassis_ready          INTEGER NOT NULL DEFAULT 1,
    on_canvas              INTEGER NOT NULL DEFAULT 0,
    canvas_x               REAL NOT NULL DEFAULT 0,
    canvas_y               REAL NOT NULL DEFAULT 0,
    remark                 TEXT NOT NULL DEFAULT '',
    created_at             TEXT NOT NULL DEFAULT '',
    updated_at             TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS device_chassis_cards (
    id               TEXT PRIMARY KEY,
    device_id        TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    slot_no          TEXT NOT NULL,
    card_template_id TEXT NOT NULL DEFAULT '',
    card_model       TEXT NOT NULL,
    port_groups_json TEXT NOT NULL,
    UNIQUE(device_id, slot_no)
);

CREATE TABLE IF NOT EXISTS device_interfaces (
    id                   TEXT PRIMARY KEY,
    device_id            TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    slot_no              TEXT NOT NULL DEFAULT '',
    interface_spec_code  TEXT NOT NULL DEFAULT '',
    port_name            TEXT NOT NULL,
    port_index           INTEGER NOT NULL DEFAULT 0,
    connector            TEXT NOT NULL,
    port_rate            TEXT NOT NULL,
    supported_rates_json TEXT NOT NULL DEFAULT '[]',
    port_role            TEXT NOT NULL DEFAULT 'service',
    occupied_link_id     TEXT,
    UNIQUE(device_id, port_name)
);

CREATE TABLE IF NOT EXISTS project_links (
    id               TEXT PRIMARY KEY,
    src_device_id    TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    src_interface_id TEXT NOT NULL UNIQUE REFERENCES device_interfaces(id),
    dst_device_id    TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    dst_interface_id TEXT NOT NULL UNIQUE REFERENCES device_interfaces(id),
    part_category    TEXT NOT NULL DEFAULT 'optic_fiber',
    src_optic_type   TEXT NOT NULL DEFAULT '',
    dst_optic_type   TEXT NOT NULL DEFAULT '',
    fiber_type       TEXT NOT NULL DEFAULT '',
    cable_length     REAL,
    link_group       TEXT NOT NULL DEFAULT '',
    link_usage       TEXT NOT NULL DEFAULT 'normal',
    space_type       TEXT NOT NULL DEFAULT 'unknown',
    is_cross_room    TEXT NOT NULL DEFAULT '否',
    is_cross_cabinet TEXT NOT NULL DEFAULT '否',
    remark           TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL DEFAULT '',
    CHECK (src_device_id != dst_device_id OR src_interface_id != dst_interface_id)
);

CREATE INDEX IF NOT EXISTS idx_devices_location ON project_devices(region, room, cabinet);
CREATE INDEX IF NOT EXISTS idx_links_src_dev ON project_links(src_device_id);
CREATE INDEX IF NOT EXISTS idx_links_dst_dev ON project_links(dst_device_id);
CREATE INDEX IF NOT EXISTS idx_links_space ON project_links(space_type, fiber_type, cable_length);
`

const projectV2DDL = `
CREATE TABLE IF NOT EXISTS recycle_bin_items (
    id           TEXT PRIMARY KEY,
    item_type    TEXT NOT NULL,
    entity_id    TEXT NOT NULL,
    batch_id     TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL,
    summary      TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    deleted_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_recycle_bin_deleted_at ON recycle_bin_items(deleted_at DESC);
`

const projectV3DDL = `
CREATE TABLE IF NOT EXISTS canvas_annotations (
    id               TEXT PRIMARY KEY,
    kind             TEXT NOT NULL DEFAULT 'text',
    title            TEXT NOT NULL DEFAULT '',
    content          TEXT NOT NULL DEFAULT '',
    x                REAL NOT NULL DEFAULT 100,
    y                REAL NOT NULL DEFAULT 100,
    width            REAL NOT NULL DEFAULT 160,
    height           REAL NOT NULL DEFAULT 60,
    bg_color         TEXT NOT NULL DEFAULT '',
    border_color     TEXT NOT NULL DEFAULT '',
    text_color       TEXT NOT NULL DEFAULT '',
    linked_device_id TEXT NOT NULL DEFAULT '',
    link_label       TEXT NOT NULL DEFAULT '',
    z_index          INTEGER NOT NULL DEFAULT 12,
    created_at       TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL DEFAULT ''
);
`

const projectV6DDL = `
CREATE TABLE IF NOT EXISTS canvas_layouts (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL UNIQUE,
    description  TEXT NOT NULL DEFAULT '',
    device_count INTEGER NOT NULL DEFAULT 0,
    payload_json TEXT NOT NULL DEFAULT '{}',
    created_at   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_canvas_layouts_updated ON canvas_layouts(updated_at DESC);
`

// ProjectDBManager manages isolated per-project SQLite connections in ./lingTopoData/projects/*.ltopo.
type ProjectDBManager struct {
	mu          sync.Mutex
	globalDB    *sql.DB
	projectsDir string
	conns       map[string]*sql.DB
}

// NewProjectDBManager creates a manager for per-project isolated databases.
func NewProjectDBManager(globalDB *sql.DB, projectsDir string) *ProjectDBManager {
	return &ProjectDBManager{
		globalDB:    globalDB,
		projectsDir: projectsDir,
		conns:       make(map[string]*sql.DB),
	}
}

// GetProjectDB resolves projectId via global.db and returns an initialized *sql.DB for its .ltopo file.
func (m *ProjectDBManager) GetProjectDB(projectID string) (*sql.DB, error) {
	if projectID == "" {
		return nil, fmt.Errorf("project id is empty")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if db, ok := m.conns[projectID]; ok {
		return db, nil
	}

	var dbFilename string
	err := m.globalDB.QueryRow(`SELECT db_filename FROM projects_registry WHERE id = ?`, projectID).Scan(&dbFilename)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("项目不存在 (id=%s)", projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("查询项目注册表失败: %w", err)
	}

	fullPath := filepath.Join(m.projectsDir, filepath.Base(dbFilename))
	if _, statErr := os.Stat(fullPath); os.IsNotExist(statErr) {
		return nil, fmt.Errorf("项目数据库文件缺失: %s", dbFilename)
	}

	db, err := OpenAndMigrateProjectFile(fullPath)
	if err != nil {
		return nil, err
	}
	m.conns[projectID] = db
	return db, nil
}

// OpenAndMigrateProjectFile opens any .ltopo file and ensures the schema is applied.
func OpenAndMigrateProjectFile(filePath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", filePath)
	if err != nil {
		return nil, fmt.Errorf("open project db %s: %w", filePath, err)
	}
	db.SetMaxOpenConns(1)
	if err := MigrateProjectDB(db, filePath); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate project db %s: %w", filePath, err)
	}
	return db, nil
}

// GetOpenProjectIDs returns IDs of currently cached/open project DBs.
func (m *ProjectDBManager) GetOpenProjectIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.conns))
	for id := range m.conns {
		ids = append(ids, id)
	}
	return ids
}

// ResolveProjectDBPath looks up the absolute path to a project's .ltopo file.
func (m *ProjectDBManager) ResolveProjectDBPath(projectID string) (string, error) {
	var dbFilename string
	err := m.globalDB.QueryRow(`SELECT db_filename FROM projects_registry WHERE id = ?`, projectID).Scan(&dbFilename)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("项目不存在 (id=%s)", projectID)
	}
	if err != nil {
		return "", fmt.Errorf("查询项目注册表失败: %w", err)
	}
	return filepath.Join(m.projectsDir, filepath.Base(dbFilename)), nil
}

// CloseProject closes and evicts a single project's DB handle (used before deleting/exporting/overwriting a project).
func (m *ProjectDBManager) CloseProject(projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if db, ok := m.conns[projectID]; ok {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		err := db.Close()
		delete(m.conns, projectID)
		return err
	}
	return nil
}

// SwapProjectFile atomically closes the cached project handle and invokes swap() while holding
// the manager lock, so no other goroutine can re-open the .ltopo file between the close and
// the on-disk replacement (critical on Windows where an open handle makes os.Rename fail).
// The project stays evicted afterwards; callers re-open it via GetProjectDB.
// If swap() fails the project also remains evicted and the (old) file untouched.
func (m *ProjectDBManager) SwapProjectFile(projectID string, swap func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if db, ok := m.conns[projectID]; ok {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = db.Close()
		delete(m.conns, projectID)
	}
	return swap()
}

// CheckpointProject flushes WAL changes into the main .ltopo file so single-file download/copy is 100% consistent.
func (m *ProjectDBManager) CheckpointProject(projectID string) error {
	m.mu.Lock()
	db, ok := m.conns[projectID]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	_, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	return err
}

// CloseAll safely checkpoints and closes all open project DB connections.
func (m *ProjectDBManager) CloseAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, db := range m.conns {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = db.Close()
		delete(m.conns, id)
	}
}
