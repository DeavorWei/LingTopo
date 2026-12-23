package service

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image/png"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func TestAuditFix_P2PPoolAllocationAndVLSMIntervalSkip(t *testing.T) {
	got, ok := findNextFreeSubnetV4(netip.MustParsePrefix("10.0.0.0/8"), 24,
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/12")})
	if !ok || got.String() != "10.16.0.0/24" {
		t.Fatalf("M-09: expected interval skip to 10.16.0.0/24, got %v (ok=%v)", got, ok)
	}

	f := newBackupSafetyFixture(t)
	ns := NewNetworkService(f.manager)
	pool, err := ns.CreatePrefix(f.project.ID, model.ProjectIPPrefix{
		VRFId: model.DefaultVRFId, CIDR: "10.20.0.0/24", NodeType: "p2p_pool", Name: "P2P pool",
	})
	if err != nil {
		t.Fatal(err)
	}
	allocation, err := ns.AllocateNextIP(f.project.ID, model.AllocateNextIPRequest{PrefixID: pool.ID, Mode: "p2p_30"})
	if err != nil {
		t.Fatalf("H-11: P2P allocation failed: %v", err)
	}
	if allocation == nil || allocation.AllocatedPrefix == nil {
		t.Fatalf("H-11: missing allocated prefix: %+v", allocation)
	}
	child := allocation.AllocatedPrefix
	if child.CIDR != "10.20.0.0/30" || child.ParentID == nil || *child.ParentID != pool.ID {
		t.Fatalf("H-11: expected first /30 under pool %s, got %+v", pool.ID, child)
	}
	addresses := make(map[string]bool)
	for _, ip := range allocation.Addresses {
		addresses[ip.IPAddr] = true
		if ip.PrefixID == nil || *ip.PrefixID != child.ID || ip.PrefixLen != 30 {
			t.Fatalf("H-11: address not attached to allocated /30: %+v", ip)
		}
	}
	if len(allocation.Addresses) != 2 || !addresses["10.20.0.1"] || !addresses["10.20.0.2"] {
		t.Fatalf("H-11: unexpected P2P addresses: %+v", allocation.Addresses)
	}
	snapshot, err := ns.GetProjectNetworkSnapshot(f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.HasL2L3Data || len(snapshot.Prefixes) != 2 {
		t.Fatalf("H-11: health snapshot must include pool and child: %+v", snapshot)
	}
	var summary model.HealthCheckSummary
	EvaluateNetworkHealth(&summary, nil, nil, nil, snapshot, nil)
	for _, issue := range summary.Issues {
		if issue.RuleID == "R-25" {
			t.Fatalf("H-11: pool and child incorrectly overlap: %+v", issue)
		}
	}
}

func TestAuditFix_P2PAllocationRejectsLeafSubnet(t *testing.T) {
	f := newBackupSafetyFixture(t)
	ns := NewNetworkService(f.manager)
	leaf, err := ns.CreatePrefix(f.project.ID, model.ProjectIPPrefix{
		VRFId: model.DefaultVRFId, CIDR: "10.30.0.0/24", NodeType: "subnet", Name: "leaf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := ns.AllocateNextIP(f.project.ID, model.AllocateNextIPRequest{PrefixID: leaf.ID, Mode: "p2p_30"}); err == nil || result != nil {
		t.Fatalf("R-H01: leaf subnet must reject P2P allocation: result=%+v, err=%v", result, err)
	}
	if count := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_ip_prefixes`); count != 1 {
		t.Fatalf("R-H01: rejected allocation created a child prefix: count=%d", count)
	}
	if count := safetyCount(t, f.db, `SELECT COUNT(*) FROM project_ip_addresses`); count != 0 {
		t.Fatalf("R-H01: rejected allocation created addresses: count=%d", count)
	}
}

func TestAuditFix_TraceVLANHAMultiHop(t *testing.T) {
	for _, ha := range []struct{ usage, mode string }{{"stack-link", "stack"}, {"peer-link", "peer_link"}} {
		t.Run(ha.usage, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			ns := NewNetworkService(f.manager)
			vlan, err := ns.CreateVLAN(f.project.ID, model.ProjectVLAN{
				VLANID: 100, Name: "target", VRFId: model.DefaultVRFId, Status: "active",
			})
			if err != nil {
				t.Fatal(err)
			}
			// Only A/C have business ports; B relays HA and D/E are disconnected.
			mustSafetyExec(t, f.db, `UPDATE project_links SET link_usage=? WHERE id='link'`, ha.usage)
			mustSafetyExec(t, f.db, `INSERT INTO project_devices (id, hostname, category, model)
				VALUES ('c','C','Switch','test'), ('d','D','Switch','test'), ('e','E','Switch','test');
				INSERT INTO device_interfaces (id, device_id, port_name, connector, port_rate)
				VALUES ('c1','c','1','RJ45','1G'), ('c2','c','2','RJ45','1G'),
				       ('d1','d','1','RJ45','1G'), ('e1','e','1','RJ45','1G');`)
			mustSafetyExec(t, f.db, `INSERT INTO project_links
				(id, src_device_id, src_interface_id, dst_device_id, dst_interface_id, part_category, link_usage)
				VALUES ('ha-bc','b','b2','c','c1','rj45_cable',?),
				       ('unrelated-ha','d','d1','e','e1','rj45_cable',?)`, ha.usage, ha.usage)
			configs := []model.DevicePortL2L3Config{
				{DeviceID: "a", TargetType: "interface", TargetID: "a2", PortMode: "l2_trunk", AllowedVLANsExpr: "100"},
				{DeviceID: "c", TargetType: "interface", TargetID: "c2", PortMode: "l2_trunk", AllowedVLANsExpr: "100"},
				{DeviceID: "b", TargetType: "interface", TargetID: "b2", PortMode: ha.mode},
			}
			for _, device := range []string{"a", "b", "c", "d", "e"} {
				configs = append(configs, model.DevicePortL2L3Config{
					DeviceID: device, TargetType: "interface", TargetID: device + "1", PortMode: ha.mode,
				})
			}
			if err := ns.UpsertPortConfigs(f.project.ID, configs); err != nil {
				t.Fatal(err)
			}
			trace, err := ns.TraceVLAN(f.project.ID, vlan.ID)
			if err != nil {
				t.Fatal(err)
			}
			if trace == nil || !reflect.DeepEqual(trace.DeviceIDs, []string{"a", "b", "c"}) || trace.IslandCount != 1 {
				t.Fatalf("R-M09: expected connected A-B-C without independent D-E: %+v", trace)
			}
			links := make(map[string]string)
			for _, link := range trace.CarryingLinks {
				links[link.LinkID] = link.Status
			}
			if len(trace.CarryingLinks) != 2 || !reflect.DeepEqual(links, map[string]string{"link": "ha_carry", "ha-bc": "ha_carry"}) || len(trace.FaultLinks) != 0 {
				t.Fatalf("R-M09: expected only the two relay HA links: %+v", trace)
			}
		})
	}
}

func TestAuditFix_TraceVLANIsolatesUnrelatedHA(t *testing.T) {
	for _, ha := range []struct{ usage, mode string }{{"stack-link", "stack"}, {"peer-link", "peer_link"}} {
		t.Run(ha.usage, func(t *testing.T) {
			f := newBackupSafetyFixture(t)
			ns := NewNetworkService(f.manager)
			vlan, err := ns.CreateVLAN(f.project.ID, model.ProjectVLAN{
				VLANID: 100, Name: "target", VRFId: model.DefaultVRFId, Status: "active",
			})
			if err != nil {
				t.Fatal(err)
			}
			// The fixture's a/b pair carries the VLAN on business ports a2/b2.
			// The independent c/d HA pair has no business participation.
			mustSafetyExec(t, f.db, `UPDATE project_links SET link_usage=? WHERE id='link'`, ha.usage)
			mustSafetyExec(t, f.db, `INSERT INTO project_devices (id, hostname, category, model)
				VALUES ('c','C','Switch','test'), ('d','D','Switch','test');
				INSERT INTO device_interfaces (id, device_id, port_name, connector, port_rate)
				VALUES ('c1','c','1','RJ45','1G'), ('d1','d','1','RJ45','1G');`)
			mustSafetyExec(t, f.db, `INSERT INTO project_links
				(id, src_device_id, src_interface_id, dst_device_id, dst_interface_id, part_category, link_usage)
				VALUES ('unrelated-ha','c','c1','d','d1','rj45_cable',?)`, ha.usage)
			configs := []model.DevicePortL2L3Config{
				{DeviceID: "a", TargetType: "interface", TargetID: "a2", PortMode: "l2_trunk", AllowedVLANsExpr: "100"},
				{DeviceID: "b", TargetType: "interface", TargetID: "b2", PortMode: "l2_trunk", AllowedVLANsExpr: "100"},
			}
			for _, device := range []string{"a", "b", "c", "d"} {
				configs = append(configs, model.DevicePortL2L3Config{
					DeviceID: device, TargetType: "interface", TargetID: device + "1", PortMode: ha.mode,
				})
			}
			if err := ns.UpsertPortConfigs(f.project.ID, configs); err != nil {
				t.Fatal(err)
			}
			check := func(t *testing.T, trace *model.VLANTraceResult) {
				t.Helper()
				if trace == nil {
					t.Fatal("H-12: missing VLAN trace")
				}
				if !reflect.DeepEqual(trace.DeviceIDs, []string{"a", "b"}) || trace.IslandCount != 1 {
					t.Fatalf("H-12: unrelated HA devices entered trace: %+v", trace)
				}
				if len(trace.CarryingLinks) != 1 || trace.CarryingLinks[0].LinkID != "link" || trace.CarryingLinks[0].Status != "ha_carry" || len(trace.FaultLinks) != 0 {
					t.Fatalf("H-12: expected only participating HA link: %+v", trace)
				}
			}
			trace, err := ns.TraceVLAN(f.project.ID, vlan.ID)
			if err != nil {
				t.Fatal(err)
			}
			check(t, trace)
			for _, ids := range [][]string{{vlan.ID}, nil} {
				batch, err := ns.TraceVLANsBatch(f.project.ID, ids)
				if err != nil {
					t.Fatal(err)
				}
				if len(batch) != 1 {
					t.Fatalf("H-12: unexpected batch results: %+v", batch)
				}
				check(t, batch[vlan.ID])
			}
		})
	}
}

func TestAuditFix_PNGBombAndFormulaNeutralization(t *testing.T) {
	// A valid IHDR and CRC let DecodeConfig read dimensions without allocating pixels.
	var header [33]byte
	copy(header[:8], "\x89PNG\r\n\x1a\n")
	binary.BigEndian.PutUint32(header[8:12], 13)
	copy(header[12:16], "IHDR")
	binary.BigEndian.PutUint32(header[16:20], 50000)
	binary.BigEndian.PutUint32(header[20:24], 50000)
	header[24], header[25] = 8, 2 // 8-bit RGB
	binary.BigEndian.PutUint32(header[29:33], crc32.ChecksumIEEE(header[12:29]))
	cfg, err := png.DecodeConfig(bytes.NewReader(header[:]))
	if err != nil || cfg.Width != 50000 || cfg.Height != 50000 {
		t.Fatalf("invalid oversized IHDR fixture: %+v, err=%v", cfg, err)
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(header[:])
	if data, err := decodeDataURLPNGChecked(dataURL); err == nil || len(data) != 0 || !strings.Contains(err.Error(), "尺寸") {
		t.Fatalf("H-03: oversized PNG must fail dimension validation: bytes=%d, err=%v", len(data), err)
	}
	for _, tc := range []struct{ input, want string }{
		{"=cmd|'/C calc'!A0", "'=cmd|'/C calc'!A0"},
		{"-", "-"},
	} {
		if got := neutralizeExcelFormula(tc.input); got != tc.want {
			t.Errorf("M-08: neutralizeExcelFormula(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestAuditFix_PNGRejectsMissingPixelData(t *testing.T) {
	// Valid signature and IHDR, deliberately truncated before any IDAT chunk.
	var header [33]byte
	copy(header[:8], "\x89PNG\r\n\x1a\n")
	binary.BigEndian.PutUint32(header[8:12], 13)
	copy(header[12:16], "IHDR")
	binary.BigEndian.PutUint32(header[16:20], 10)
	binary.BigEndian.PutUint32(header[20:24], 10)
	header[24], header[25] = 8, 2
	binary.BigEndian.PutUint32(header[29:33], crc32.ChecksumIEEE(header[12:29]))
	if cfg, err := png.DecodeConfig(bytes.NewReader(header[:])); err != nil || cfg.Width != 10 || cfg.Height != 10 {
		t.Fatalf("invalid truncated PNG fixture: %+v, err=%v", cfg, err)
	}
	if err := validatePNGImage(header[:]); err == nil {
		t.Fatal("R-M02: valid IHDR without pixel data must fail PNG validation")
	}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(header[:])
	if data, err := decodeDataURLPNGChecked(dataURL); err == nil || len(data) != 0 {
		t.Fatalf("R-M02: truncated PNG must not return image bytes: bytes=%d, err=%v", len(data), err)
	}
}

func TestAuditFix_RestoreBackupRejectsMaliciousTrigger(t *testing.T) {
	f := newBackupSafetyFixture(t)
	backup, err := f.backups.CreateBackup(f.project.ID, "trigger_regression")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.cfg.BackupsDir, f.project.ID, backup.Filename)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mustSafetyExec(t, db, `CREATE TRIGGER audit_malicious_trigger AFTER UPDATE ON project_devices
		BEGIN DELETE FROM project_links; END;`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.backups.RestoreBackup(f.project.ID, backup.ID); err == nil || !strings.Contains(err.Error(), "audit_malicious_trigger") {
		t.Fatalf("H-04: expected explicit trigger rejection, got %v", err)
	}
	live, err := f.manager.GetProjectDB(f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := safetyCount(t, live, `SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name='audit_malicious_trigger'`); got != 0 {
		t.Fatal("H-04: rejected trigger reached live project")
	}
	if got := safetyCount(t, live, `SELECT COUNT(*) FROM project_links WHERE id='link'`); got != 1 {
		t.Fatalf("H-04: rejected restore changed live links: count=%d", got)
	}
}
