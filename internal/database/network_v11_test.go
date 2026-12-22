package database

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/config"
)

func TestProjectV11MigrationAndDefaultVRF(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test_v11.ltopo")
	db, err := OpenAndMigrateProjectFile(dbPath)
	if err != nil {
		t.Fatalf("open/migrate failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	var ver int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil || ver != config.ProjectSchemaVersion {
		t.Fatalf("expected user_version=%d, got %d (err=%v)", config.ProjectSchemaVersion, ver, err)
	}

	requiredTables := []string{
		"project_vrfs",
		"device_vrfs",
		"project_vlans",
		"project_ip_prefixes",
		"device_lags",
		"device_port_l2l3_configs",
		"device_l3_interfaces",
		"project_gateway_groups",
		"gateway_group_members",
		"project_ip_addresses",
		"project_ha_domains",
	}
	for _, tbl := range requiredTables {
		ok, err := tableExists(db, tbl)
		if err != nil || !ok {
			t.Fatalf("expected table %s to exist (ok=%v err=%v)", tbl, ok, err)
		}
	}

	var name string
	var isDef int
	if err := db.QueryRow(`SELECT name, is_default FROM project_vrfs WHERE id = 'vrf_default'`).Scan(&name, &isDef); err != nil {
		t.Fatalf("default VRF missing: %v", err)
	}
	if name != "default" || isDef != 1 {
		t.Fatalf("unexpected default VRF: name=%s is_default=%d", name, isDef)
	}

	// Re-opening must be idempotent
	_ = db.Close()
	db2, err := OpenAndMigrateProjectFile(dbPath)
	if err != nil {
		t.Fatalf("second migrate failed: %v", err)
	}
	_ = db2.Close()
}
