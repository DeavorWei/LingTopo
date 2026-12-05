package database

import (
	"database/sql"
	"fmt"
	"io"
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
	if hadTables && curVer < config.GlobalSchemaVersion {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		if err := backupBeforeMigration(dbPath, curVer, config.GlobalSchemaVersion); err != nil {
			return fmt.Errorf("迁移前备份 global.db 失败: %w", err)
		}
	}

	if _, err := db.Exec(globalSchemaDDL); err != nil {
		return fmt.Errorf("初始化 global.db 基础表失败: %w", err)
	}

	if curVer < 2 {
		if _, err := db.Exec(globalV2DDL); err != nil {
			return fmt.Errorf("迁移 global.db 至 v2 失败: %w", err)
		}
	}

	if curVer < 3 {
		if _, err := db.Exec(globalV3DDL); err != nil {
			return fmt.Errorf("迁移 global.db 至 v3 失败: %w", err)
		}
	}

	if curVer < 4 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(globalV4DDL); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("迁移 global.db 至 v4 失败: %w", err)
		}
		if err := addColumnIfMissing(tx, "device_templates", "power_w", "REAL NOT NULL DEFAULT 0"); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := addColumnIfMissing(tx, "device_templates", "weight_kg", "REAL NOT NULL DEFAULT 0"); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}

	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d;`, config.GlobalSchemaVersion)); err != nil {
		return fmt.Errorf("更新 global.db user_version 失败: %w", err)
	}
	return nil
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
	if hadTables && curVer < config.ProjectSchemaVersion {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		if err := backupBeforeMigration(dbPath, curVer, config.ProjectSchemaVersion); err != nil {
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

	if err := tx.Commit(); err != nil {
		return err
	}

	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d;`, config.ProjectSchemaVersion)); err != nil {
		return fmt.Errorf("更新工程 user_version 失败: %w", err)
	}
	return nil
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

func backupBeforeMigration(dbPath string, fromVer, toVer int) error {
	clean := strings.TrimSpace(dbPath)
	if clean == "" || clean == ":memory:" || strings.Contains(clean, "mode=memory") {
		return nil
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil
	}

	parent := filepath.Dir(clean)
	rootCandidate := filepath.Dir(parent)
	backupsCandidate := filepath.Join(rootCandidate, "backups")
	var targetDir string
	if st, err := os.Stat(backupsCandidate); err == nil && st.IsDir() {
		targetDir = filepath.Join(backupsCandidate, "_migrations")
	} else {
		targetDir = filepath.Join(parent, "_migrations")
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return err
	}

	base := filepath.Base(clean)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	ts := time.Now().Format("20060102_150405")
	dst := filepath.Join(targetDir, fmt.Sprintf("%s_v%d_to_v%d_%s%s", stem, fromVer, toVer, ts, ext))

	in, err := os.Open(clean)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
