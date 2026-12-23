package database

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"

	sqlite "github.com/glebarez/go-sqlite"
	"strings"

	"lingtopo/internal/model"
)

const builtinDataVersion = "2026-12-audit-2"

// NormalizeName is the single definition used by services, migrations and SQL
// expression indexes. SQLite's built-in TRIM/LOWER do not cover Unicode whitespace
// or case; using them here would allow writes that the Go services consider equal.
func NormalizeName(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("lingtopo_device_tag_key", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			value, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("设备标签必须为文本")
			}
			return model.DeviceTagKey(value), nil
		})
	sqlite.MustRegisterDeterministicScalarFunction("lingtopo_normalize_name", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			if args[0] == nil {
				return "", nil
			}
			value, ok := args[0].(string)
			if !ok {
				return nil, fmt.Errorf("名称必须为文本")
			}
			return NormalizeName(value), nil
		})
}

// EnsureProjectDataInvariants runs on every project open, even when user_version
// is already current. Only names/notes change; device IDs and all references stay.
func EnsureProjectDataInvariants(tx *sql.Tx) error {
	if err := ensureProjectDeviceTags(tx); err != nil {
		return err
	}
	if err := ensureProjectDeviceRackSlots(tx); err != nil {
		return err
	}
	if err := repairNormalizedNames(tx, "project_devices", "hostname", "id", "id ASC", "主机名"); err != nil {
		return err
	}
	if _, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_project_devices_normalized_hostname ON project_devices(lingtopo_normalize_name(hostname))"); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS link_media_confirmations (
		link_id TEXT PRIMARY KEY REFERENCES project_links(id) ON DELETE CASCADE,
		payload_json TEXT NOT NULL
	)`); err != nil {
		return err
	}
	return ensureProjectDefaultVRF(tx)
}

// projectDataNeedsRepair is read-only: take a safety snapshot only when the
// same-version open will actually repair persisted data or missing invariants.
func projectDataNeedsRepair(db *sql.DB) (bool, error) {
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, item := range []struct{ table, column string }{
		{"project_devices", "tags_json"}, {"project_devices", "rack_slot"},
		{"project_devices", "stp_mode"}, {"project_devices", "stp_role"},
		{"project_devices", "stp_priority"}, {"project_links", "tags_json"},
	} {
		exists, err := columnExists(tx, item.table, item.column)
		if err != nil || !exists {
			return !exists, err
		}
	}
	for _, item := range []struct{ kind, name string }{
		{"index", "idx_project_devices_normalized_hostname"},
		{"table", "link_media_confirmations"}, {"table", "project_vrfs"},
	} {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type=? AND name=?`, item.kind, item.name).Scan(&count); err != nil {
			return false, err
		}
		if count == 0 {
			return true, nil
		}
	}
	var defaults int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_vrfs WHERE id='vrf_default' AND is_default=1`).Scan(&defaults); err != nil {
		return false, err
	}
	if defaults == 0 {
		return true, nil
	}
	rows, err := tx.Query(`SELECT id, hostname, tags_json, rack_slot FROM project_devices ORDER BY id`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	seen := make(map[string]bool)
	for rows.Next() {
		var id, name, rawTags, slot string
		if err := rows.Scan(&id, &name, &rawTags, &slot); err != nil {
			return false, err
		}
		tags, err := model.DecodeDeviceTagsJSON(rawTags)
		if err != nil {
			return false, fmt.Errorf("设备 [%s] tags_json 无效: %w", id, err)
		}
		canonical, err := json.Marshal(tags)
		if err != nil {
			return false, err
		}
		key := NormalizeName(name)
		if key == "" || seen[key] || name != strings.TrimSpace(name) || rawTags != string(canonical) || slot != model.NormalizeRackSlot(slot) {
			return true, nil
		}
		seen[key] = true
	}
	return false, rows.Err()
}

func ensureProjectDefaultVRF(tx *sql.Tx) error {
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_vrfs'`).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return nil
	}
	_, err := tx.Exec(`
		INSERT INTO project_vrfs (id, name, display_name, color, is_default, remark, created_at, updated_at)
		VALUES ('vrf_default', 'default', '全局路由表', '#2563eb', 1, '系统内置全局默认 VRF', datetime('now','localtime'), datetime('now','localtime'))
		ON CONFLICT(id) DO UPDATE SET is_default = 1
	`)
	return err
}

// Validate every row before canonicalizing any. Invalid tags must fail the open
// transaction rather than silently erasing data or allowing json_each to fail.
func ensureProjectDeviceTags(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT id, tags_json FROM project_devices ORDER BY id")
	if err != nil {
		return err
	}
	type change struct{ id, raw string }
	var changes []change
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		tags, err := model.DecodeDeviceTagsJSON(raw)
		if err != nil {
			rows.Close()
			return fmt.Errorf("设备 [%s] tags_json 无效: %w", id, err)
		}
		canonical, err := json.Marshal(tags)
		if err != nil {
			rows.Close()
			return err
		}
		if raw != string(canonical) {
			changes = append(changes, change{id, string(canonical)})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range changes {
		if _, err := tx.Exec("UPDATE project_devices SET tags_json=? WHERE id=?", item.raw, item.id); err != nil {
			return err
		}
	}
	return nil
}

func ensureProjectDeviceRackSlots(tx *sql.Tx) error {
	rows, err := tx.Query("SELECT id, rack_slot FROM project_devices ORDER BY id")
	if err != nil {
		return err
	}
	type change struct{ id, slot string }
	var changes []change
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		norm := model.NormalizeRackSlot(raw)
		if raw != norm {
			changes = append(changes, change{id, norm})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range changes {
		if _, err := tx.Exec("UPDATE project_devices SET rack_slot=? WHERE id=?", item.slot, item.id); err != nil {
			return err
		}
	}
	return nil
}

// EnsureGlobalAliasInvariants preserves every ambiguous legacy alias under a
// deterministic recovered name and records its original spelling in the note.
func EnsureGlobalAliasInvariants(tx *sql.Tx) error {
	reserved := make(map[string]string)
	for _, alias := range builtinPortAliases() {
		reserved[NormalizeName(alias.Alias)] = alias.Alias
	}
	if err := repairNormalizedNamesWithReserved(tx, "port_alias_dict", "alias", "rowid", "is_builtin DESC, alias ASC", "别名", reserved); err != nil {
		return err
	}
	_, err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_port_alias_normalized_alias ON port_alias_dict(lingtopo_normalize_name(alias))")
	return err
}

func repairNormalizedNames(tx *sql.Tx, table, column, key, order, label string) error {
	return repairNormalizedNamesWithReserved(tx, table, column, key, order, label, nil)
}

func repairNormalizedNamesWithReserved(tx *sql.Tx, table, column, key, order, label string, reserved map[string]string) error {
	// All identifiers are constants chosen above, never user input.
	builtinExpr := "0"
	if table == "port_alias_dict" {
		builtinExpr = "is_builtin"
	}
	rows, err := tx.Query("SELECT " + key + ", " + column + ", " + builtinExpr + " FROM " + table + " ORDER BY " + order)
	if err != nil {
		return err
	}
	type entry struct {
		key                  any
		original, name, note string
		builtin              bool
	}
	var entries []entry
	used := make(map[string]bool)
	for name := range reserved {
		used[name] = true
	}
	for rows.Next() {
		var it entry
		if err := rows.Scan(&it.key, &it.original, &it.builtin); err != nil {
			rows.Close()
			return err
		}
		entries = append(entries, it)
		used[NormalizeName(it.original)] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	winners := make(map[string]bool)
	var changes []entry
	for _, it := range entries {
		it.name = strings.TrimSpace(it.original)
		normalized := NormalizeName(it.name)
		builtinName, isReserved := reserved[normalized]
		conflictsWithBuiltin := isReserved && (!it.builtin || it.original != builtinName)
		if normalized == "" || winners[normalized] || conflictsWithBuiltin {
			base := it.name
			if base == "" {
				base = "Recovered"
			}
			base = fmt.Sprintf("%s-Recovered-%v", base, it.key)
			it.name = base
			for n := 2; used[NormalizeName(it.name)]; n++ {
				it.name = fmt.Sprintf("%s-%d", base, n)
			}
			it.note = fmt.Sprintf("\n[%s消歧] 原%s: %q", label, label, it.original)
		} else if it.original != it.name {
			it.note = fmt.Sprintf("\n[%s规范化] 原%s: %q", label, label, it.original)
		}
		winners[NormalizeName(it.name)] = true
		used[NormalizeName(it.name)] = true
		if it.original != it.name {
			changes = append(changes, it)
		}
	}
	// Temporary names avoid conflicts with both the original UNIQUE column and
	// an existing expression index while applying a multi-record repair.
	for i, it := range changes {
		temp := fmt.Sprintf("__lingtopo_name_repair_%d__", i)
		for used[NormalizeName(temp)] {
			temp += "_"
		}
		used[NormalizeName(temp)] = true
		if _, err := tx.Exec("UPDATE "+table+" SET "+column+"=? WHERE "+key+"=?", temp, it.key); err != nil {
			return err
		}
	}
	for _, it := range changes {
		if _, err := tx.Exec("UPDATE "+table+" SET "+column+"=?, remark=COALESCE(remark,'') || ? WHERE "+key+"=?", it.name, it.note, it.key); err != nil {
			return err
		}
	}
	return nil
}

// templateModelsNeedRepair detects same-version repairs before migrations mutate rows.
// A missing index or a changed/reserved builtin name requires a rollback snapshot.
func templateModelsNeedRepair(db *sql.DB, builtins []model.DeviceTemplate) (bool, error) {
	var indexSQL string
	if err := db.QueryRow("SELECT COALESCE(sql,'') FROM sqlite_master WHERE type='index' AND name='idx_device_templates_normalized_model'").Scan(&indexSQL); err == sql.ErrNoRows {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if !strings.Contains(strings.ToLower(indexSQL), "lingtopo_normalize_name(model)") {
		return true, nil
	}
	names := make(map[string]string, len(builtins))
	owners := make(map[string]string, len(builtins))
	for _, tpl := range builtins {
		names[tpl.ID] = tpl.Model
		owners[NormalizeName(tpl.Model)] = tpl.ID
	}
	rows, err := db.Query("SELECT id, model FROM device_templates")
	if err != nil {
		return false, err
	}
	seen := make(map[string]bool)
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return false, err
		}
		if desired, builtin := names[id]; builtin && desired != name {
			rows.Close()
			return true, nil
		}
		key := NormalizeName(name)
		if seen[key] {
			rows.Close()
			return true, nil
		}
		seen[key] = true
		if owner, reserved := owners[key]; reserved && owner != id {
			rows.Close()
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	return aliasesNeedRepair(db)
}

func aliasesNeedRepair(db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_port_alias_normalized_alias'`).Scan(&count); err != nil {
		return false, err
	}
	if count == 0 {
		return true, nil
	}
	reserved := make(map[string]string)
	for _, alias := range builtinPortAliases() {
		reserved[NormalizeName(alias.Alias)] = alias.Alias
	}
	rows, err := db.Query(`SELECT alias, is_builtin FROM port_alias_dict`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	seen := make(map[string]bool)
	for rows.Next() {
		var name string
		var builtin bool
		if err := rows.Scan(&name, &builtin); err != nil {
			return false, err
		}
		key := NormalizeName(name)
		if key == "" || seen[key] || name != strings.TrimSpace(name) {
			return true, nil
		}
		if desired, exists := reserved[key]; exists && (!builtin || name != desired) {
			return true, nil
		}
		seen[key] = true
	}
	return false, rows.Err()
}

// ensureUniqueTemplateModels preserves legacy records and IDs while removing name
// ambiguity. Incoming builtin names are reserved before seeding so upgrades cannot
// accidentally turn a custom model into a builtin or fail on the unique index.
func ensureUniqueTemplateModels(tx *sql.Tx, builtins []model.DeviceTemplate) error {
	winners := make(map[string]string)
	builtinNames := make(map[string]string, len(builtins))
	for _, tpl := range builtins {
		key := NormalizeName(tpl.Model)
		if id, exists := winners[key]; exists && id != tpl.ID {
			return fmt.Errorf("内置机型重名: %s", tpl.Model)
		}
		winners[key] = tpl.ID
		builtinNames[tpl.ID] = tpl.Model
	}
	rows, err := tx.Query(`SELECT id, model FROM device_templates ORDER BY is_builtin DESC, id ASC`)
	if err != nil {
		return err
	}
	type item struct{ id, name string }
	var items []item
	used := make(map[string]bool, len(winners))
	for name := range winners {
		used[name] = true
	}
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.name); err != nil {
			_ = rows.Close()
			return err
		}
		items = append(items, it)
		used[NormalizeName(it.name)] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	// Plan names against the final builtin catalog. A builtin's former name is free
	// for legacy custom records once that builtin changes models in a newer release.
	type rename struct{ id, name, note string }
	var changes []rename
	for _, it := range items {
		if finalName, builtin := builtinNames[it.id]; builtin {
			if finalName != it.name {
				changes = append(changes, rename{id: it.id, name: finalName})
			}
			continue
		}
		key := NormalizeName(it.name)
		winner, exists := winners[key]
		if !exists {
			winners[key] = it.id
			continue
		}
		if winner == it.id {
			continue
		}
		base := strings.TrimSpace(it.name) + "-Recovered-" + it.id
		name := base
		for n := 2; used[NormalizeName(name)]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		changes = append(changes, rename{id: it.id, name: name, note: "\n[型号消歧] 原型号: " + it.name})
		used[NormalizeName(name)] = true
		winners[NormalizeName(name)] = it.id
	}
	var indexSQL string
	err = tx.QueryRow(`SELECT COALESCE(sql,'') FROM sqlite_master WHERE type='index' AND name='idx_device_templates_normalized_model'`).Scan(&indexSQL)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	// Rebuild old LOWER/TRIM indexes, but leave a healthy index untouched.
	if len(changes) > 0 || !strings.Contains(strings.ToLower(indexSQL), "lingtopo_normalize_name(model)") {
		if _, err := tx.Exec("DROP INDEX IF EXISTS idx_device_templates_normalized_model"); err != nil {
			return err
		}
	}
	if len(changes) > 0 {
		for _, change := range changes {
			if _, err := tx.Exec("UPDATE device_templates SET model=?, remark=remark || ? WHERE id=?", change.name, change.note, change.id); err != nil {
				return err
			}
		}
	}
	_, err = tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_device_templates_normalized_model ON device_templates(lingtopo_normalize_name(model))")
	return err
}
