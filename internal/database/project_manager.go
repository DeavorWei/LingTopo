package database

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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
    rack_slot              TEXT NOT NULL DEFAULT 'full',
    mgmt_ip                TEXT NOT NULL DEFAULT '',
    chassis_ready          INTEGER NOT NULL DEFAULT 1,
    on_canvas              INTEGER NOT NULL DEFAULT 0,
    canvas_x               REAL NOT NULL DEFAULT 0,
    canvas_y               REAL NOT NULL DEFAULT 0,
    remark                 TEXT NOT NULL DEFAULT '',
    tags_json              TEXT NOT NULL DEFAULT '[]',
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
    tags_json        TEXT NOT NULL DEFAULT '[]',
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

const projectV11DDL = `
CREATE TABLE IF NOT EXISTS project_vrfs (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL,
    display_name TEXT NOT NULL DEFAULT '',
    rd           TEXT NOT NULL DEFAULT '',
    rt_import    TEXT NOT NULL DEFAULT '',
    rt_export    TEXT NOT NULL DEFAULT '',
    color        TEXT NOT NULL DEFAULT '#2563eb',
    is_default   INTEGER NOT NULL DEFAULT 0,
    remark       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_vrfs_norm_name ON project_vrfs(lingtopo_normalize_name(name));

CREATE TABLE IF NOT EXISTS device_vrfs (
    device_id    TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    vrf_id       TEXT NOT NULL REFERENCES project_vrfs(id) ON DELETE CASCADE,
    rd_override  TEXT NOT NULL DEFAULT '',
    remark       TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (device_id, vrf_id)
);

CREATE TABLE IF NOT EXISTS project_vlans (
    id           TEXT PRIMARY KEY,
    vlan_domain  TEXT NOT NULL DEFAULT 'Global',
    vlan_id      INTEGER NOT NULL CHECK (vlan_id >= 1 AND vlan_id <= 4094),
    name         TEXT NOT NULL DEFAULT '',
    display_name TEXT NOT NULL DEFAULT '',
    purpose      TEXT NOT NULL DEFAULT 'service',
    vrf_id       TEXT REFERENCES project_vrfs(id) ON DELETE SET NULL,
    is_l2_only   INTEGER NOT NULL DEFAULT 0,
    status       TEXT NOT NULL DEFAULT 'active',
    color        TEXT NOT NULL DEFAULT '',
    tags_json    TEXT NOT NULL DEFAULT '[]',
    remark       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT '',
    UNIQUE(vlan_domain, vlan_id)
);
CREATE INDEX IF NOT EXISTS idx_project_vlans_vrf ON project_vlans(vrf_id);

CREATE TABLE IF NOT EXISTS project_ip_prefixes (
    id           TEXT PRIMARY KEY,
    vrf_id       TEXT NOT NULL DEFAULT 'vrf_default' REFERENCES project_vrfs(id),
    parent_id    TEXT REFERENCES project_ip_prefixes(id) ON DELETE SET NULL,
    cidr         TEXT NOT NULL,
    ip_version   INTEGER NOT NULL DEFAULT 4,
    prefix_len   INTEGER NOT NULL,
    node_type    TEXT NOT NULL DEFAULT 'subnet',
    status       TEXT NOT NULL DEFAULT 'active',
    name         TEXT NOT NULL DEFAULT '',
    vlan_id      TEXT REFERENCES project_vlans(id) ON DELETE SET NULL,
    gateway_ip   TEXT NOT NULL DEFAULT '',
    gateway_mode TEXT NOT NULL DEFAULT 'single',
    dhcp_mode    TEXT NOT NULL DEFAULT 'none',
    dhcp_range   TEXT NOT NULL DEFAULT '',
    region       TEXT NOT NULL DEFAULT '',
    room         TEXT NOT NULL DEFAULT '',
    remark       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT '',
    updated_at   TEXT NOT NULL DEFAULT '',
    UNIQUE(vrf_id, cidr)
);
CREATE INDEX IF NOT EXISTS idx_ip_prefixes_vrf_ver ON project_ip_prefixes(vrf_id, ip_version, prefix_len);
CREATE INDEX IF NOT EXISTS idx_ip_prefixes_vlan ON project_ip_prefixes(vlan_id);

CREATE TABLE IF NOT EXISTS device_lags (
    id          TEXT PRIMARY KEY,
    device_id   TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    lag_name    TEXT NOT NULL,
    lag_mode    TEXT NOT NULL DEFAULT 'lacp_static',
    mlag_id     INTEGER,
    description TEXT NOT NULL DEFAULT '',
    remark      TEXT NOT NULL DEFAULT '',
    UNIQUE(device_id, lag_name)
);

CREATE TABLE IF NOT EXISTS device_port_l2l3_configs (
    id                  TEXT PRIMARY KEY,
    device_id           TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    target_type         TEXT NOT NULL CHECK (target_type IN ('interface', 'lag')),
    target_id           TEXT NOT NULL,
    port_mode           TEXT NOT NULL DEFAULT 'unconfigured',
    pvid_vlan_id        INTEGER,
    vlan_domain         TEXT NOT NULL DEFAULT 'Global',
    allowed_vlans_expr  TEXT NOT NULL DEFAULT '',
    untagged_vlans_expr TEXT NOT NULL DEFAULT '',
    tagged_vlans_expr   TEXT NOT NULL DEFAULT '',
    stp_edge            INTEGER NOT NULL DEFAULT 0,
    mtu                 INTEGER,
    description         TEXT NOT NULL DEFAULT '',
    updated_at          TEXT NOT NULL DEFAULT '',
    UNIQUE(target_type, target_id)
);
CREATE INDEX IF NOT EXISTS idx_port_l2l3_dev ON device_port_l2l3_configs(device_id);

CREATE TABLE IF NOT EXISTS device_l3_interfaces (
    id                    TEXT PRIMARY KEY,
    device_id             TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    if_type               TEXT NOT NULL,
    if_name               TEXT NOT NULL,
    vrf_id                TEXT NOT NULL DEFAULT 'vrf_default' REFERENCES project_vrfs(id),
    vlan_ref_id           TEXT REFERENCES project_vlans(id) ON DELETE SET NULL,
    dot1q_vlan_id         INTEGER,
    physical_interface_id TEXT REFERENCES device_interfaces(id) ON DELETE SET NULL,
    lag_id                TEXT REFERENCES device_lags(id) ON DELETE SET NULL,
    purpose               TEXT NOT NULL DEFAULT '',
    mtu                   INTEGER,
    description           TEXT NOT NULL DEFAULT '',
    created_at            TEXT NOT NULL DEFAULT '',
    updated_at            TEXT NOT NULL DEFAULT '',
    UNIQUE(device_id, if_name)
);
CREATE INDEX IF NOT EXISTS idx_l3_if_dev_vrf ON device_l3_interfaces(device_id, vrf_id);
CREATE INDEX IF NOT EXISTS idx_l3_if_vlan ON device_l3_interfaces(vlan_ref_id);

CREATE TABLE IF NOT EXISTS project_gateway_groups (
    id          TEXT PRIMARY KEY,
    vlan_ref_id TEXT REFERENCES project_vlans(id) ON DELETE CASCADE,
    prefix_id   TEXT REFERENCES project_ip_prefixes(id) ON DELETE SET NULL,
    vrf_id      TEXT NOT NULL DEFAULT 'vrf_default' REFERENCES project_vrfs(id),
    mode        TEXT NOT NULL DEFAULT 'vrrp',
    vrid        INTEGER,
    virtual_ip  TEXT NOT NULL,
    remark      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT '',
    updated_at  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS gateway_group_members (
    group_id        TEXT NOT NULL REFERENCES project_gateway_groups(id) ON DELETE CASCADE,
    device_id       TEXT NOT NULL REFERENCES project_devices(id) ON DELETE CASCADE,
    l3_interface_id TEXT NOT NULL REFERENCES device_l3_interfaces(id) ON DELETE CASCADE,
    member_role     TEXT NOT NULL DEFAULT 'master',
    priority        INTEGER,
    preempt         INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (group_id, l3_interface_id)
);

CREATE TABLE IF NOT EXISTS project_ip_addresses (
    id               TEXT PRIMARY KEY,
    vrf_id           TEXT NOT NULL DEFAULT 'vrf_default' REFERENCES project_vrfs(id),
    prefix_id        TEXT REFERENCES project_ip_prefixes(id) ON DELETE SET NULL,
    ip_addr          TEXT NOT NULL,
    prefix_len       INTEGER NOT NULL DEFAULT 32,
    ip_version       INTEGER NOT NULL DEFAULT 4,
    role             TEXT NOT NULL DEFAULT 'host',
    status           TEXT NOT NULL DEFAULT 'active',
    device_id        TEXT REFERENCES project_devices(id) ON DELETE SET NULL,
    l3_interface_id  TEXT REFERENCES device_l3_interfaces(id) ON DELETE CASCADE,
    gateway_group_id TEXT REFERENCES project_gateway_groups(id) ON DELETE SET NULL,
    owner_label      TEXT NOT NULL DEFAULT '',
    is_secondary     INTEGER NOT NULL DEFAULT 0,
    remark           TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL DEFAULT '',
    updated_at       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_ip_addr_vrf_ip ON project_ip_addresses(vrf_id, ip_addr);
CREATE INDEX IF NOT EXISTS idx_ip_addr_prefix ON project_ip_addresses(prefix_id);
CREATE INDEX IF NOT EXISTS idx_ip_addr_device ON project_ip_addresses(device_id);

CREATE TABLE IF NOT EXISTS project_ha_domains (
    id                  TEXT PRIMARY KEY,
    name                TEXT NOT NULL UNIQUE,
    domain_type         TEXT NOT NULL,
    domain_id_num       INTEGER,
    member_devices_json TEXT NOT NULL DEFAULT '[]',
    peer_link_group     TEXT NOT NULL DEFAULT '',
    dad_ip_info         TEXT NOT NULL DEFAULT '',
    virtual_mac         TEXT NOT NULL DEFAULT '',
    remark              TEXT NOT NULL DEFAULT ''
);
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

	if err := m.ensureProjectFileReady(projectID); err != nil {
		return nil, err
	}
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
	// mode=rw makes the existence check part of SQLite open: a concurrent
	// deletion must never recreate a registered project as an empty database.
	db, err := OpenExistingSQLite(fullPath, false)
	if err == nil {
		err = MigrateProjectDB(db, fullPath)
		if err != nil {
			_ = db.Close()
		}
	}
	if err != nil {
		return nil, err
	}
	m.conns[projectID] = db
	return db, nil
}

// OpenAndMigrateProjectFile opens any .ltopo file and ensures the schema is applied.
func OpenAndMigrateProjectFile(filePath string) (*sql.DB, error) {
	dsn, err := sqliteDSN(filePath, "")
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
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
	if err := m.ensureProjectFileReady(projectID); err != nil {
		return "", err
	}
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

// ensureProjectFileReady refuses new consumers while a previous operation still
// needs recovery, including cached opens. The caller holds the manager lock when
// opening or swapping; startup recovery bypasses this guard under that lock.
func (m *ProjectDBManager) ensureProjectFileReady(projectID string) error {
	var live, evidence string
	err := m.globalDB.QueryRow("SELECT live_path,evidence_dir FROM project_file_operations WHERE project_id=?", projectID).Scan(&live, &evidence)
	// Legacy/minimal global databases without the journal table cannot contain
	// pending recovery records. Other query errors must still fail closed.
	if err == sql.ErrNoRows || (err != nil && strings.Contains(err.Error(), "no such table: project_file_operations")) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("检查工程文件待恢复日志失败: %w", err)
	}
	return fmt.Errorf("工程文件操作尚待恢复，禁止访问 live=%s、证据=%s", live, evidence)
}

// WithProjectDBFile keeps restore/delete from replacing a registered file while
// apply uses its path. The callback must not call back into this manager.
func (m *ProjectDBManager) WithProjectDBFile(projectID string, apply func(string) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	path, err := m.ResolveProjectDBPath(projectID)
	if err != nil {
		return err
	}
	return apply(path)
}

// CloseProject checkpoints and closes a project, including files not cached by this manager.
func (m *ProjectDBManager) CloseProject(projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closeProjectLocked(projectID)
}

func (m *ProjectDBManager) closeProjectLocked(projectID string) error {
	if db, ok := m.conns[projectID]; ok {
		if err := CheckpointDB(db); err != nil {
			return err
		}
		err := db.Close()
		delete(m.conns, projectID)
		return err
	}
	path, err := m.ResolveProjectDBPath(projectID)
	if err != nil {
		return err
	}
	db, err := OpenExistingSQLite(path, false)
	if err != nil {
		return err
	}
	return errors.Join(CheckpointDB(db), db.Close())
}

// WithFileOperations serializes registration and startup recovery with project file swaps.
// The callback must not call this manager. Recovery runs before serving requests.
func (m *ProjectDBManager) WithFileOperations(apply func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return apply()
}

// SwapProjectFile flushes and evicts the project while holding the manager lock.
// Failed checkpoints or closes abort before swap; callers must roll back their own
// file changes if the callback fails after it has started replacing files.
func (m *ProjectDBManager) SwapProjectFile(projectID string, swap func() error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureProjectFileReady(projectID); err != nil {
		return err
	}
	if err := m.closeProjectLocked(projectID); err != nil {
		return err
	}
	return swap()
}

// CheckpointProject flushes WAL even when the project has no cached connection.
func (m *ProjectDBManager) CheckpointProject(projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureProjectFileReady(projectID); err != nil {
		return err
	}
	if db, ok := m.conns[projectID]; ok {
		return CheckpointDB(db)
	}
	path, err := m.ResolveProjectDBPath(projectID)
	if err != nil {
		return err
	}
	db, err := OpenExistingSQLite(path, false)
	if err != nil {
		return err
	}
	return errors.Join(CheckpointDB(db), db.Close())
}

// CheckpointDB checks SQLite's result row; Exec alone silently accepts SQLITE_BUSY.
func CheckpointDB(db *sql.DB) error {
	var busy, logFrames, checkpointed int
	if err := db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE);`).Scan(&busy, &logFrames, &checkpointed); err != nil {
		return fmt.Errorf("WAL checkpoint 失败: %w", err)
	}
	if busy != 0 || (logFrames >= 0 && checkpointed < logFrames) {
		return fmt.Errorf("WAL checkpoint 未完成 (busy=%d, log=%d, checkpointed=%d)，请稍后重试", busy, logFrames, checkpointed)
	}
	return nil
}

// OpenExistingSQLite opens a file without CREATE, preventing stat/open races.
// Read-only consumers cannot modify the source or create a missing database.
func OpenExistingSQLite(filePath string, readOnly bool) (*sql.DB, error) {
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	dsn, err := sqliteDSN(filePath, mode)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("打开已有 SQLite 文件 %s 失败: %w", filePath, err)
	}
	return db, nil
}

// sqliteDSN applies connection-local settings to every replacement connection.
// URL encoding keeps path characters such as #, ? and % out of URI parameters.
func sqliteDSN(filePath, mode string) (string, error) {
	var uri url.URL
	if strings.HasPrefix(filePath, "file:") {
		parsed, err := url.Parse(filePath)
		if err != nil {
			return "", err
		}
		uri = *parsed
	} else if filePath == ":memory:" {
		uri = url.URL{Scheme: "file", Opaque: ":memory:"}
	} else {
		abs, err := filepath.Abs(filePath)
		if err != nil {
			return "", err
		}
		path := filepath.ToSlash(abs)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		uri = url.URL{Scheme: "file", Path: path}
	}
	q, err := url.ParseQuery(uri.RawQuery)
	if err != nil {
		return "", err
	}
	if mode != "" {
		q.Set("mode", mode)
	}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(NORMAL)")
	uri.RawQuery = q.Encode()
	return uri.String(), nil
}

// ReadProjectSummary uses a short-lived read-only connection, never the cache.
func (m *ProjectDBManager) ReadProjectSummary(projectID string) (deviceCount, linkCount int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path, err := m.ResolveProjectDBPath(projectID)
	if err != nil {
		return 0, 0, err
	}
	db, err := OpenExistingSQLite(path, true)
	if err != nil {
		return 0, 0, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	err = db.QueryRow(`SELECT (SELECT COUNT(*) FROM project_devices), (SELECT COUNT(*) FROM project_links)`).Scan(&deviceCount, &linkCount)
	return
}

// SnapshotSQLite produces a consistent, synced single-file snapshot, even if
// another connection writes after a checkpoint. An interrupted snapshot never
// replaces dstPath with a partial database.
func SnapshotSQLite(db *sql.DB, dstPath string) error {
	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".snapshot-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Close(); err != nil {
		return err
	}
	if _, err := db.Exec(`VACUUM main INTO ?`, tmpPath); err != nil {
		return fmt.Errorf("创建 SQLite 一致性快照失败: %w", err)
	}
	out, err := os.OpenFile(tmpPath, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

// SnapshotSQLiteFile never creates or migrates the source database.
func SnapshotSQLiteFile(srcPath, dstPath string) error {
	db, err := OpenExistingSQLite(srcPath, true)
	if err != nil {
		return err
	}
	return errors.Join(SnapshotSQLite(db, dstPath), db.Close())
}

// SnapshotProject holds the manager lock through checkpoint and SQLite snapshot
// creation so a restore/delete cannot replace the file between these operations.
func (m *ProjectDBManager) SnapshotProject(projectID, dstPath string) (err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ensureProjectFileReady(projectID); err != nil {
		return err
	}
	db, cached := m.conns[projectID]
	if !cached {
		path, err := m.ResolveProjectDBPath(projectID)
		if err != nil {
			return err
		}
		db, err = OpenExistingSQLite(path, false)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, db.Close()) }()
	}
	if err := CheckpointDB(db); err != nil {
		return err
	}
	return SnapshotSQLite(db, dstPath)
}

// CloseAll attempts every close and reports checkpoint and close failures.
func (m *ProjectDBManager) CloseAll() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	for id, db := range m.conns {
		if err := errors.Join(CheckpointDB(db), db.Close()); err != nil {
			errs = append(errs, fmt.Errorf("关闭工程 %s 失败: %w", id, err))
		}
		delete(m.conns, id)
	}
	return errors.Join(errs...)
}
