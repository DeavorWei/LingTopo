package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"lingtopo/internal/config"
)

// MigrateGlobalDB applies idempotent versioned schema migrations to global.db using PRAGMA user_version.
func MigrateGlobalDB(db *sql.DB, dbPath string) error {
	curVer, err := readUserVersion(db)
	if err != nil {
		return fmt.Errorf("读取 global.db 版本号失败: %w", err)
	}
	if curVer > config.GlobalSchemaVersion {
		return fmt.Errorf("global.db 模式版本 (v%d) 高于当前 LingTopo 支持的版本 (v%d)，请升级软件", curVer, config.GlobalSchemaVersion)
	}

	hadTables, err := tableExists(db, "projects_registry")
	if err != nil {
		return err
	}
	builtins := builtinDeviceTemplates(time.Now().Format("2006-01-02 15:04:05"))
	needsModelRepair := false
	if hadTables && curVer == config.GlobalSchemaVersion {
		needsModelRepair, err = templateModelsNeedRepair(db, builtins)
		if err != nil {
			return fmt.Errorf("检查设备型号唯一约束失败: %w", err)
		}
	}
	if hadTables && (curVer < config.GlobalSchemaVersion || needsModelRepair) {
		if err := CheckpointDB(db); err != nil {
			return fmt.Errorf("迁移前 global.db WAL 落盘失败: %w", err)
		}
		if err := backupBeforeMigration(db, dbPath, curVer, config.GlobalSchemaVersion); err != nil {
			return fmt.Errorf("迁移前备份 global.db 失败: %w", err)
		}
	}

	// journal_mode cannot change inside a transaction. All schema and data changes,
	// including user_version, commit together below.
	if _, err := db.Exec(`PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		PRAGMA foreign_keys = ON;
		PRAGMA busy_timeout = 5000;`); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(globalSchemaDDL); err != nil {
		return fmt.Errorf("初始化 global.db 基础表失败: %w", err)
	}

	if curVer < 2 {
		if _, err := tx.Exec(globalV2DDL); err != nil {
			return fmt.Errorf("迁移 global.db 至 v2 失败: %w", err)
		}
	}

	if curVer < 3 {
		if _, err := tx.Exec(globalV3DDL); err != nil {
			return fmt.Errorf("迁移 global.db 至 v3 失败: %w", err)
		}
	}

	if curVer < 4 {
		if _, err := tx.Exec(globalV4DDL); err != nil {
			return fmt.Errorf("迁移 global.db 至 v4 失败: %w", err)
		}
		if err := addColumnIfMissing(tx, "device_templates", "power_w", "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "device_templates", "weight_kg", "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}

	// Enforce normalized model uniqueness for every open path, including databases already
	// marked v4 and fresh databases. OpenGlobalDB seeds after this; direct migration callers
	// must receive the same invariant even when they do not seed builtin rows.
	if err := ensureUniqueTemplateModels(tx, builtins); err != nil {
		return fmt.Errorf("建立设备型号唯一约束失败: %w", err)
	}
	if err := EnsureGlobalAliasInvariants(tx); err != nil {
		return fmt.Errorf("建立型号别名规范化约束失败: %w", err)
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d;`, config.GlobalSchemaVersion)); err != nil {
		return fmt.Errorf("更新 global.db user_version 失败: %w", err)
	}
	return tx.Commit()
}

// MigrateProjectDB applies idempotent versioned schema migrations to a .ltopo project DB using PRAGMA user_version.
func MigrateProjectDB(db *sql.DB, dbPath string) error {
	curVer, err := readUserVersion(db)
	if err != nil {
		return fmt.Errorf("读取工程数据库版本号失败: %w", err)
	}
	if curVer > config.ProjectSchemaVersion {
		return fmt.Errorf("工程文件模式版本 (v%d) 高于当前 LingTopo 支持的版本 (v%d)，请升级软件后再打开", curVer, config.ProjectSchemaVersion)
	}

	hadTables, err := tableExists(db, "project_devices")
	if err != nil {
		return err
	}
	needsRepair := false
	if hadTables && curVer == config.ProjectSchemaVersion {
		needsRepair, err = projectDataNeedsRepair(db)
		if err != nil {
			return fmt.Errorf("检查工程数据不变量失败: %w", err)
		}
	}
	if hadTables && (curVer < config.ProjectSchemaVersion || needsRepair) {
		if err := CheckpointDB(db); err != nil {
			return fmt.Errorf("迁移前工程 WAL 落盘失败: %w", err)
		}
		if err := backupBeforeMigration(db, dbPath, curVer, config.ProjectSchemaVersion); err != nil {
			return fmt.Errorf("迁移前备份工程文件失败: %w", err)
		}
	}

	if _, err := db.Exec(projectSchemaDDL); err != nil {
		return fmt.Errorf("初始化工程基础表失败: %w", err)
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if curVer < 2 {
		if err := addColumnIfMissing(tx, "project_devices", "status", "TEXT NOT NULL DEFAULT 'new'"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "project_devices", "serial_no", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "project_devices", "tier", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		if _, err := tx.Exec(projectV2DDL); err != nil {
			return fmt.Errorf("迁移工程表结构至 v2 失败: %w", err)
		}
	}

	if curVer < 3 {
		if err := addColumnIfMissing(tx, "project_devices", "canvas_color", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		if _, err := tx.Exec(projectV3DDL); err != nil {
			return fmt.Errorf("迁移工程表结构至 v3 失败: %w", err)
		}
	}

	if curVer < 4 {
		if err := addColumnIfMissing(tx, "project_devices", "power_w", "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "project_devices", "weight_kg", "REAL NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "project_cabinets", "max_power_w", "REAL NOT NULL DEFAULT 5000"); err != nil {
			return err
		}
		if err := addColumnIfMissing(tx, "project_cabinets", "max_weight_kg", "REAL NOT NULL DEFAULT 800"); err != nil {
			return err
		}
	}

	if curVer < 5 {
		if err := addColumnIfMissing(tx, "recycle_bin_items", "batch_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
		if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_recycle_bin_batch ON recycle_bin_items(batch_id);`); err != nil {
			return fmt.Errorf("迁移工程表结构至 v5 索引失败: %w", err)
		}
	}

	if curVer < 6 {
		if _, err := tx.Exec(projectV6DDL); err != nil {
			return fmt.Errorf("迁移工程表结构至 v6 失败: %w", err)
		}
	}

	// Also repair an interrupted/partial v7 schema idempotently.
	if err := addColumnIfMissing(tx, "project_devices", "tags_json", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}

	// v8: half-width side-by-side rack mounting slot (full | left | right).
	if err := addColumnIfMissing(tx, "project_devices", "rack_slot", "TEXT NOT NULL DEFAULT 'full'"); err != nil {
		return err
	}

	// v9: explicit persisted display order for saved canvas layout views.
	// Backfill legacy rows in their previous visible order (most recently updated first).
	if curVer < 9 {
		if err := addColumnIfMissing(tx, "canvas_layouts", "sort_order", "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT id FROM canvas_layouts ORDER BY updated_at DESC, created_at DESC, id ASC`)
		if err != nil {
			return err
		}
		var layoutIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return err
			}
			layoutIDs = append(layoutIDs, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for index, id := range layoutIDs {
			if _, err := tx.Exec(`UPDATE canvas_layouts SET sort_order = ? WHERE id = ?`, (index+1)*10, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_canvas_layouts_sort ON canvas_layouts(sort_order ASC, created_at ASC);`); err != nil {
			return fmt.Errorf("迁移工程表结构至 v9 索引失败: %w", err)
		}
	}

	// v10: independent link tags (not shared with the device tag dictionary).
	if err := addColumnIfMissing(tx, "project_links", "tags_json", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}

	// v11: L2/L3 planning tables (VRF, VLAN, IPAM, LAG, port configs, L3 interfaces, gateways, HA domains).
	if _, err := tx.Exec(projectV11DDL); err != nil {
		return fmt.Errorf("迁移工程表结构至 v11 失败: %w", err)
	}
	if err := addColumnIfMissing(tx, "project_devices", "stp_mode", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "project_devices", "stp_role", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := addColumnIfMissing(tx, "project_devices", "stp_priority", "INTEGER"); err != nil {
		return err
	}

	// Keep the same invariants on normal open, direct migration, import and
	// recovery paths, including databases already at the current schema version.
	if err := EnsureProjectDataInvariants(tx); err != nil {
		return fmt.Errorf("建立工程名称与媒体确认约束失败: %w", err)
	}

	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d;`, config.ProjectSchemaVersion)); err != nil {
		return fmt.Errorf("更新工程 user_version 失败: %w", err)
	}
	return tx.Commit()
}

func readUserVersion(db *sql.DB) (int, error) {
	var ver int
	if err := db.QueryRow(`PRAGMA user_version;`).Scan(&ver); err != nil {
		return 0, err
	}
	return ver, nil
}

func tableExists(db *sql.DB, tableName string) (bool, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tableName).Scan(&count)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func columnExists(tx *sql.Tx, tableName, colName string) (bool, error) {
	rows, err := tx.Query(fmt.Sprintf(`PRAGMA table_info(%s);`, tableName))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, colName) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func addColumnIfMissing(tx *sql.Tx, tableName, colName, colDef string) error {
	exists, err := columnExists(tx, tableName, colName)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = tx.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s;`, tableName, colName, colDef))
	if err != nil {
		return fmt.Errorf("向表 %s 添加列 %s 失败: %w", tableName, colName, err)
	}
	return nil
}

func backupBeforeMigration(db *sql.DB, dbPath string, fromVer, toVer int) error {
	clean := strings.TrimSpace(dbPath)
	if clean == "" || clean == ":memory:" || strings.Contains(clean, "mode=memory") {
		return nil
	}
	info, err := os.Stat(clean)
	if err != nil {
		return err
	}
	if info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("迁移源文件不是有效数据库: %s", clean)
	}

	parent := filepath.Dir(clean)
	rootCandidate := filepath.Dir(parent)
	backupsCandidate := filepath.Join(rootCandidate, "backups")
	var targetDir string
	if st, err := os.Stat(backupsCandidate); err == nil {
		if !st.IsDir() {
			return fmt.Errorf("迁移备份目录不是目录: %s", backupsCandidate)
		}
		targetDir = filepath.Join(backupsCandidate, "_migrations")
	} else if os.IsNotExist(err) {
		targetDir = filepath.Join(parent, "_migrations")
	} else {
		return fmt.Errorf("读取迁移备份目录失败: %w", err)
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return err
	}

	base := filepath.Base(clean)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	ts := time.Now().Format("20060102_150405.000000000")
	dst := filepath.Join(targetDir, fmt.Sprintf("%s_v%d_to_v%d_%s%s", stem, fromVer, toVer, ts, ext))

	return SnapshotSQLite(db, dst)
}
