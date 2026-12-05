package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func catalogInvariantDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "global.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := MigrateGlobalDB(db, path); err != nil {
		t.Fatal(err)
	}
	return db, path
}

func TestMigrateGlobalDBEnforcesModelUniquenessWithoutSeed(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "fresh"
		if existing {
			name = "existing_v4"
		}
		t.Run(name, func(t *testing.T) {
			db, path := catalogInvariantDB(t)
			if existing {
				if _, err := db.Exec("DROP INDEX idx_device_templates_normalized_model"); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("INSERT INTO device_templates(id,model,category,remark) VALUES('a','Migration-Model','Accessory','keep-a'),('b',' migration-MODEL ','Accessory','keep-b')"); err != nil {
					t.Fatal(err)
				}
				if err := MigrateGlobalDB(db, path); err != nil {
					t.Fatal(err)
				}
				var modelName, remark string
				if err := db.QueryRow("SELECT model,remark FROM device_templates WHERE id='b'").Scan(&modelName, &remark); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(modelName, "-Recovered-b") || !strings.Contains(remark, "keep-b") {
					t.Fatalf("legacy row not preserved: %q %q", modelName, remark)
				}
			} else {
				if _, err := db.Exec("INSERT INTO device_templates(id,model,category) VALUES('a','Migration-Model','Accessory')"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec("INSERT INTO device_templates(id,model,category) VALUES('dup',' MIGRATION-model ','Accessory')"); err == nil {
				t.Fatal("migration did not enforce normalized uniqueness without seeding")
			}
			if err := MigrateGlobalDB(db, path); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM device_templates WHERE is_builtin=1").Scan(&count); err != nil || count != 0 {
				t.Fatalf("migration seeded builtin rows: %d %v", count, err)
			}
		})
	}
}

func TestCatalogInvariantBuiltinRenamesUseFinalNames(t *testing.T) {
	for _, legacyDuplicate := range []bool{false, true} {
		name := "swap_with_index"
		if legacyDuplicate {
			name = "freed_legacy_name"
		}
		t.Run(name, func(t *testing.T) {
			db, _ := catalogInvariantDB(t)
			builtins := []model.DeviceTemplate{{ID: "builtin-a", Model: "Alpha"}, {ID: "builtin-b", Model: "Beta"}}
			if legacyDuplicate {
				if _, err := db.Exec("DROP INDEX idx_device_templates_normalized_model"); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec("INSERT INTO device_templates(id,model,category,is_builtin) VALUES('builtin-a','Former','Accessory',1),('custom','Former','Accessory',0),('builtin-b','Beta','Accessory',1)"); err != nil {
					t.Fatal(err)
				}
			} else if _, err := db.Exec("INSERT INTO device_templates(id,model,category,is_builtin) VALUES('builtin-a','Beta','Accessory',1),('builtin-b','Alpha','Accessory',1)"); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				tx, err := db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				if err := ensureUniqueTemplateModels(tx, builtins); err != nil {
					_ = tx.Rollback()
					t.Fatal(err)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			for _, builtin := range builtins {
				var got string
				if err := db.QueryRow("SELECT model FROM device_templates WHERE id=?", builtin.ID).Scan(&got); err != nil || got != builtin.Model {
					t.Fatalf("builtin name %s = %q, want %q (%v)", builtin.ID, got, builtin.Model, err)
				}
			}
			if legacyDuplicate {
				var got string
				if err := db.QueryRow("SELECT model FROM device_templates WHERE id='custom'").Scan(&got); err != nil || got != "Former" {
					t.Fatalf("released name was needlessly renamed: %q %v", got, err)
				}
			}
			if _, err := db.Exec("INSERT INTO device_templates(id,model,category) VALUES('dup',' alpha ','Accessory')"); err == nil {
				t.Fatal("unique index missing after builtin renames")
			}
		})
	}
}

func TestCatalogSameVersionRepairSnapshotsBeforeMutation(t *testing.T) {
	db, path := catalogInvariantDB(t)
	if _, err := db.Exec("DROP INDEX idx_device_templates_normalized_model"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO device_templates(id,model,category,remark) VALUES('a','Same-Version','Accessory','keep-a'),('b',' same-version ','Accessory','keep-b')"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateGlobalDB(db, path); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(path), "_migrations"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("same-version repair snapshot: %v %d", err, len(entries))
	}
	copyDB, err := sql.Open("sqlite", filepath.Join(filepath.Dir(path), "_migrations", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var oldName, remark string
	if err := copyDB.QueryRow("SELECT model,remark FROM device_templates WHERE id='b'").Scan(&oldName, &remark); err != nil || oldName != " same-version " || remark != "keep-b" {
		t.Fatalf("snapshot lost original row: %q %q %v", oldName, remark, err)
	}
	if err := MigrateGlobalDB(db, path); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(filepath.Join(filepath.Dir(path), "_migrations"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("idempotent migration made another snapshot: %v %d", err, len(entries))
	}
}

func TestCatalogSameVersionRepairSnapshotFailurePreservesRows(t *testing.T) {
	for _, missingIndex := range []bool{false, true} {
		name := "builtin_rename_with_existing_index"
		if missingIndex {
			name = "missing_index"
		}
		t.Run(name, func(t *testing.T) {
			db, path := catalogInvariantDB(t)
			builtin := builtinDeviceTemplates("now")[0]
			if _, err := db.Exec("INSERT INTO device_templates(id,model,category,is_builtin) VALUES(?,'Old-Model','Accessory',1)", builtin.ID); err != nil {
				t.Fatal(err)
			}
			if missingIndex {
				if _, err := db.Exec("DROP INDEX idx_device_templates_normalized_model"); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(filepath.Dir(path), "_migrations"), []byte("blocked"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := MigrateGlobalDB(db, path); err == nil || !strings.Contains(err.Error(), "备份") {
				t.Fatalf("repair ignored failed safety snapshot: %v", err)
			}
			var got string
			if err := db.QueryRow("SELECT model FROM device_templates WHERE id=?", builtin.ID).Scan(&got); err != nil || got != "Old-Model" {
				t.Fatalf("failed snapshot changed model: %q %v", got, err)
			}
		})
	}
}

func TestCatalogInvariantRenameFailureRollsBackIndexAndRows(t *testing.T) {
	db, path := catalogInvariantDB(t)
	builtin := builtinDeviceTemplates("now")[0]
	if _, err := db.Exec("INSERT INTO device_templates(id,model,category,is_builtin) VALUES(?, 'Old-Model', 'Accessory',1)", builtin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TRIGGER reject_model_update BEFORE UPDATE OF model ON device_templates BEGIN SELECT RAISE(ABORT,'forced model failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := MigrateGlobalDB(db, path); err == nil {
		t.Fatal("migration hid rename failure")
	}
	var got string
	if err := db.QueryRow("SELECT model FROM device_templates WHERE id=?", builtin.ID).Scan(&got); err != nil || got != "Old-Model" {
		t.Fatalf("failed migration changed builtin: %q %v", got, err)
	}
	if _, err := db.Exec("INSERT INTO device_templates(id,model,category) VALUES('dup',' old-model ','Accessory')"); err == nil {
		t.Fatal("failed migration dropped the existing unique index")
	}
}
