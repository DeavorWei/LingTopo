package service

import (
	"fmt"
	"strings"
	"testing"

	"lingtopo/internal/model"
)

func batchStrPtr(v string) *string { return &v }

func batchTestTags(prefix string, n int) []string {
	tags := make([]string, 0, n)
	for i := 0; i < n; i++ {
		tags = append(tags, fmt.Sprintf("%s-%02d", prefix, i))
	}
	return tags
}

func createLinkBatchProject(t *testing.T, projSvc *ProjectService, devSvc *DeviceService, name string) (string, *model.ProjectDevice, *model.ProjectDevice) {
	t.Helper()
	proj, err := projSvc.CreateProject(&model.ProjectRegistry{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	src, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "BA-SRC-01", TemplateID: "builtin_sw_24ge_4x", Room: "R1", Status: "new"})
	if err != nil {
		t.Fatal(err)
	}
	dst, err := devSvc.CreateDevice(proj.ID, CreateDeviceRequest{Hostname: "BA-DST-01", TemplateID: "builtin_sw_24ge_4x", Room: "R1", Status: "new"})
	if err != nil {
		t.Fatal(err)
	}
	return proj.ID, src, dst
}

// createBatchCopperLinks creates n RJ45 copper links on the first n service ports and returns
// them in port order (the same order batch updates process them in).
func createBatchCopperLinks(t *testing.T, linkSvc *LinkService, devSvc *DeviceService, pid string, src, dst *model.ProjectDevice, count int, customize func(i int, in *CreateLinkInput)) ([]model.ProjectLink, []model.DeviceInterface) {
	t.Helper()
	srcIfs, err := devSvc.ListDeviceInterfaces(pid, src.ID)
	if err != nil {
		t.Fatalf("list src interfaces: %v", err)
	}
	dstIfs, err := devSvc.ListDeviceInterfaces(pid, dst.ID)
	if err != nil {
		t.Fatalf("list dst interfaces: %v", err)
	}
	inputs := make([]CreateLinkInput, 0, count)
	for i := 0; i < count; i++ {
		if i >= len(srcIfs) || i >= len(dstIfs) {
			t.Fatalf("not enough interfaces: src=%d dst=%d need=%d", len(srcIfs), len(dstIfs), count)
		}
		in := CreateLinkInput{
			SrcDeviceID: src.ID, SrcInterfaceID: srcIfs[i].ID,
			DstDeviceID: dst.ID, DstInterfaceID: dstIfs[i].ID,
			PartCategory: "rj45_cable", FiberType: "Cat6非屏蔽网线", LinkUsage: "normal",
		}
		if customize != nil {
			customize(i, &in)
		}
		inputs = append(inputs, in)
	}
	created, err := linkSvc.CreateLinks(pid, inputs)
	if err != nil || len(created) != count {
		t.Fatalf("create links: err=%v count=%d", err, len(created))
	}
	bySrcIface := make(map[string]model.ProjectLink, len(created))
	for _, l := range created {
		bySrcIface[l.SrcInterfaceID] = l
	}
	ordered := make([]model.ProjectLink, count)
	for i := 0; i < count; i++ {
		l, ok := bySrcIface[srcIfs[i].ID]
		if !ok {
			t.Fatalf("created link for src interface %s not found", srcIfs[i].ID)
		}
		ordered[i] = l
	}
	return ordered, srcIfs
}

func TestBatchUpdateLinkAttributesSelectedFieldsAndPreservation(t *testing.T) {
	_, _, projSvc, devSvc, _, linkSvc, _, _ := setupPhase4Env(t)
	pid, src, dst := createLinkBatchProject(t, projSvc, devSvc, "BatchLinkAttrs")
	initialLengths := []float64{12, 7.5}
	created, _ := createBatchCopperLinks(t, linkSvc, devSvc, pid, src, dst, 3, func(i int, in *CreateLinkInput) {
		if i < len(initialLengths) {
			length := initialLengths[i]
			in.CableLength = &length
		}
		in.LinkGroup = fmt.Sprintf("G%d", i)
		in.LinkUsage = []string{"normal", "dad", "mgmt"}[i]
		in.Remark = fmt.Sprintf("初始备注%d", i)
		in.Tags = [][]string{{"Core", "Old"}, {"Core"}, {"Other"}}[i]
	})
	l0, l1, l2 := created[0], created[1], created[2]

	readAll := func() map[string]model.ProjectLink {
		t.Helper()
		rows, err := linkSvc.ListLinks(pid)
		if err != nil || len(rows) != 3 {
			t.Fatalf("list links: err=%v len=%d", err, len(rows))
		}
		out := make(map[string]model.ProjectLink, len(rows))
		for _, row := range rows {
			out[row.ID] = row
		}
		return out
	}
	links := readAll()
	if l := links[l0.ID]; l.CableLength == nil || *l.CableLength != 12 || l.LinkGroup != "G0" || l.LinkUsage != "normal" || l.Remark != "初始备注0" || strings.Join(l.Tags, ",") != "Core,Old" {
		t.Fatalf("unexpected initial link0: %+v", l)
	}
	if l := links[l1.ID]; l.CableLength == nil || *l.CableLength != 7.5 || l.LinkGroup != "G1" || strings.Join(l.Tags, ",") != "Core" {
		t.Fatalf("unexpected initial link1: %+v", l)
	}
	if l := links[l2.ID]; l.CableLength != nil || l.LinkGroup != "G2" || l.LinkUsage != "mgmt" || strings.Join(l.Tags, ",") != "Other" {
		t.Fatalf("unexpected initial link2: %+v", l)
	}

	// --- Validation: empty selection ---
	for _, ids := range [][]string{nil, {}, {"   ", ""}} {
		if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: ids, Remark: batchStrPtr("x")}); err == nil || !strings.Contains(err.Error(), "请选择要修改的连线") {
			t.Fatalf("empty selection %#v must be rejected, got %v", ids, err)
		}
	}
	// --- Validation: at least one attribute is required ---
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}}); err == nil || !strings.Contains(err.Error(), "请至少勾选一项要批量修改的属性") {
		t.Fatalf("attribute-less request must be rejected, got %v", err)
	}
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, Tags: []string{"x"}}); err == nil || !strings.Contains(err.Error(), "请至少勾选一项要批量修改的属性") {
		t.Fatalf("tags without tag_op must not count as an attribute, got %v", err)
	}
	// --- Validation: link_usage must be a known value (case-insensitive) ---
	for _, raw := range []string{"", "bogus", "peer_link", "normal2"} {
		if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, LinkUsage: batchStrPtr(raw)}); err == nil || !strings.Contains(err.Error(), "不支持的链路用途") {
			t.Fatalf("invalid link_usage %q must be rejected, got %v", raw, err)
		}
	}
	// --- Validation: tag_op and tags ---
	tagValidation := []struct {
		name    string
		op      string
		tags    []string
		wantErr string
	}{
		{"unknown op", "merge", []string{"x"}, "仅支持 append、remove 或 replace"},
		{"append without tags", "append", nil, "至少需要提供一个有效标签"},
		{"append blank tags", "append", []string{"  ", ""}, "至少需要提供一个有效标签"},
		{"remove without tags", "remove", nil, "至少需要提供一个有效标签"},
		{"append reserved sentinel", "append", []string{"__UNTAGGED__"}, "__untagged__"},
		{"replace control char", "replace", []string{"bad\nline"}, "控制字符"},
		{"replace too many tags", "replace", batchTestTags("t", 21), "最多允许 20 个标签"},
	}
	for _, tc := range tagValidation {
		t.Run("tag/"+tc.name, func(t *testing.T) {
			_, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, TagOp: tc.op, Tags: tc.tags})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
	if got := readAll(); !strings.EqualFold(strings.Join(got[l0.ID].Tags, ","), "Core,Old") {
		t.Fatalf("rejected requests modified tags: %+v", got[l0.ID])
	}

	// --- Selected links only; unknown IDs ignored; usage/group/remark applied, cable_length untouched ---
	usage := " PEER-LINK "
	emptyGroup := ""
	remark := "  新备注  "
	affected, warnings, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{
		LinkIDs:   []string{l0.ID, "  " + l1.ID + "  ", "lnk_missing", l0.ID},
		LinkUsage: &usage, LinkGroup: &emptyGroup, Remark: &remark,
	})
	if err != nil || affected != 2 {
		t.Fatalf("selected update affected=%d err=%v", affected, err)
	}
	if warnings == nil || len(warnings) != 0 {
		t.Fatalf("media warnings must be an empty non-nil slice, got %#v", warnings)
	}
	links = readAll()
	for _, id := range []string{l0.ID, l1.ID} {
		l := links[id]
		if l.LinkUsage != "peer-link" || l.LinkGroup != "" || l.Remark != "新备注" {
			t.Fatalf("selected link %s not updated: %+v", id, l)
		}
	}
	if l := links[l0.ID]; l.CableLength == nil || *l.CableLength != 12 || strings.Join(l.Tags, ",") != "Core,Old" {
		t.Fatalf("link0 cable_length/tags must be preserved: %+v", l)
	}
	if l := links[l1.ID]; l.CableLength == nil || *l.CableLength != 7.5 || strings.Join(l.Tags, ",") != "Core" {
		t.Fatalf("link1 cable_length/tags must be preserved: %+v", l)
	}
	if l := links[l2.ID]; l.LinkUsage != "mgmt" || l.LinkGroup != "G2" || l.Remark != "初始备注2" || l.CableLength != nil || strings.Join(l.Tags, ",") != "Other" {
		t.Fatalf("unselected link2 must be untouched: %+v", l)
	}

	// --- Omitted fields preserved: only remark changes ---
	onlyRemark := "仅改备注"
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, Remark: &onlyRemark}); err != nil || affected != 1 {
		t.Fatalf("remark-only update affected=%d err=%v", affected, err)
	}
	links = readAll()
	if l := links[l0.ID]; l.Remark != "仅改备注" || l.LinkUsage != "peer-link" || l.LinkGroup != "" || strings.Join(l.Tags, ",") != "Core,Old" || l.PartCategory != "rj45_cable" || l.FiberType != "Cat6非屏蔽网线" || l.CableLength == nil || *l.CableLength != 12 {
		t.Fatalf("omitted fields were not preserved: %+v", l)
	}
	if l := links[l1.ID]; l.Remark != "新备注" {
		t.Fatalf("unselected link1 changed: %+v", l)
	}

	// --- Tags: append (case-insensitive dedupe) ---
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, TagOp: "append", Tags: []string{"New", " core "}}); err != nil || affected != 1 {
		t.Fatalf("append tags affected=%d err=%v", affected, err)
	}
	links = readAll()
	if got := strings.Join(links[l0.ID].Tags, ","); got != "Core,Old,New" {
		t.Fatalf("append tags = %q, want Core,Old,New", got)
	}
	if got := strings.Join(links[l1.ID].Tags, ","); got != "Core" {
		t.Fatalf("unselected link1 tags changed: %q", got)
	}
	// --- Tags: remove (case-insensitive) ---
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, TagOp: "remove", Tags: []string{"OLD"}}); err != nil {
		t.Fatalf("remove tags: %v", err)
	}
	if got := strings.Join(readAll()[l0.ID].Tags, ","); got != "Core,New" {
		t.Fatalf("remove tags = %q, want Core,New", got)
	}
	// --- Tags: replace ---
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, TagOp: "replace", Tags: []string{"Final", "final", "WAN"}}); err != nil {
		t.Fatalf("replace tags: %v", err)
	}
	if got := strings.Join(readAll()[l0.ID].Tags, ","); got != "Final,WAN" {
		t.Fatalf("replace tags = %q, want Final,WAN", got)
	}
	// --- Tags: replace with [] clears ---
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{l0.ID}, TagOp: "replace", Tags: []string{}}); err != nil {
		t.Fatalf("clear tags: %v", err)
	}
	if got := readAll()[l0.ID].Tags; len(got) != 0 {
		t.Fatalf("clear tags left %#v", got)
	}

	// --- Group set (trimmed), remark cleared (present empty), usage canonicalized ---
	newGroup := "  NewGroup  "
	clearRemark := "   "
	dadUsage := "DAD"
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{
		LinkIDs:   []string{l0.ID},
		LinkUsage: &dadUsage, LinkGroup: &newGroup, Remark: &clearRemark,
	}); err != nil || affected != 1 {
		t.Fatalf("group/remark/usage update affected=%d err=%v", affected, err)
	}
	links = readAll()
	if l := links[l0.ID]; l.LinkUsage != "dad" || l.LinkGroup != "NewGroup" || l.Remark != "" || l.CableLength == nil || *l.CableLength != 12 {
		t.Fatalf("group/remark/usage update mismatch: %+v", l)
	}

	// --- update_media=false ignores media fields ---
	mgmtUsage := "mgmt"
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{
		LinkIDs:   []string{l0.ID},
		LinkUsage: &mgmtUsage,
		// UpdateMedia is false: these media fields must be ignored.
		PartCategory: "optic_fiber", SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)", FiberType: "LC-LC OS2单模双芯光纤",
	}); err != nil || affected != 1 {
		t.Fatalf("non-media update affected=%d err=%v", affected, err)
	}
	if l := readAll()[l0.ID]; l.LinkUsage != "mgmt" || l.PartCategory != "rj45_cable" || l.SrcOpticType != "" || l.DstOpticType != "" || l.FiberType != "Cat6非屏蔽网线" {
		t.Fatalf("media fields changed while update_media=false: %+v", l)
	}

	// --- Unknown IDs only: no-op with zero affected ---
	beforeNoop := readAll()
	noopUsage := "console"
	affected, warnings, err = linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{"lnk_does_not_exist", "   "}, LinkUsage: &noopUsage})
	if err != nil || affected != 0 {
		t.Fatalf("unknown IDs must be ignored: affected=%d err=%v", affected, err)
	}
	if warnings == nil || len(warnings) != 0 {
		t.Fatalf("unknown IDs warnings = %#v", warnings)
	}
	afterNoop := readAll()
	for _, id := range []string{l0.ID, l1.ID, l2.ID} {
		if beforeNoop[id].LinkUsage != afterNoop[id].LinkUsage || beforeNoop[id].LinkGroup != afterNoop[id].LinkGroup || beforeNoop[id].Remark != afterNoop[id].Remark || strings.Join(beforeNoop[id].Tags, ",") != strings.Join(afterNoop[id].Tags, ",") || afterNoop[id].UpdatedAt != beforeNoop[id].UpdatedAt {
			t.Fatalf("unknown-ID no-op changed link %s: %+v -> %+v", id, beforeNoop[id], afterNoop[id])
		}
	}

	// cable_length was never touched by any batch attribute call.
	finalLinks := readAll()
	if l := finalLinks[l0.ID]; l.CableLength == nil || *l.CableLength != 12 {
		t.Fatalf("link0 cable_length changed: %+v", l)
	}
	if l := finalLinks[l1.ID]; l.CableLength == nil || *l.CableLength != 7.5 {
		t.Fatalf("link1 cable_length changed: %+v", l)
	}
	if l := finalLinks[l2.ID]; l.CableLength != nil {
		t.Fatalf("link2 cable_length changed: %+v", l)
	}
}

func TestBatchUpdateLinkAttributesMediaValidationAndForceOverride(t *testing.T) {
	_, _, projSvc, devSvc, _, linkSvc, _, _ := setupPhase4Env(t)
	pid, src, dst := createLinkBatchProject(t, projSvc, devSvc, "BatchLinkAttrsMedia")
	srcIfs, err := devSvc.ListDeviceInterfaces(pid, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	dstIfs, err := devSvc.ListDeviceInterfaces(pid, dst.ID)
	if err != nil {
		t.Fatal(err)
	}
	pickSFP := func(ifs []model.DeviceInterface) model.DeviceInterface {
		t.Helper()
		for _, it := range ifs {
			if strings.EqualFold(strings.TrimSpace(it.Connector), "SFP+") {
				return it
			}
		}
		t.Fatal("no SFP+ interface found in fixture")
		return model.DeviceInterface{}
	}
	srcPort, dstPort := pickSFP(srcIfs), pickSFP(dstIfs)
	length15 := 15.0
	created, err := linkSvc.CreateLinks(pid, []CreateLinkInput{{
		SrcDeviceID: src.ID, SrcInterfaceID: srcPort.ID,
		DstDeviceID: dst.ID, DstInterfaceID: dstPort.ID,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)", DstOpticType: "10G-SFP+-SR (多模)",
		FiberType: "LC-LC OM3多模双芯光纤", CableLength: &length15,
		LinkGroup: "MEDIA", LinkUsage: "normal", Remark: "media remark", Tags: []string{"M"},
	}})
	if err != nil || len(created) != 1 {
		t.Fatalf("create optic link: err=%v count=%d", err, len(created))
	}
	linkID := created[0].ID
	readLink := func() model.ProjectLink {
		t.Helper()
		rows, err := linkSvc.ListLinks(pid)
		if err != nil || len(rows) != 1 {
			t.Fatalf("list links: err=%v len=%d", err, len(rows))
		}
		return rows[0]
	}
	requireUnchangedMedia := func(stage string, l model.ProjectLink) {
		t.Helper()
		if l.PartCategory != "optic_fiber" || l.SrcOpticType != "10G-SFP+-SR (多模)" || l.DstOpticType != "10G-SFP+-SR (多模)" || l.FiberType != "LC-LC OM3多模双芯光纤" || l.CableLength == nil || *l.CableLength != 15 || l.LinkGroup != "MEDIA" || l.LinkUsage != "normal" || l.Remark != "media remark" || strings.Join(l.Tags, ",") != "M" {
			t.Fatalf("%s changed link state: %+v", stage, l)
		}
	}

	// Incompatible SM optic + MM fiber is blocked without force_override and leaves the link untouched.
	mismatch := model.BatchUpdateLinkAttributesRequest{
		LinkIDs: []string{linkID}, UpdateMedia: true,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)",
		FiberType: "LC-LC OM3多模双芯光纤",
	}
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, mismatch); err == nil || !strings.Contains(err.Error(), "介质校验不通过") {
		t.Fatalf("blocked media update must report 介质校验不通过, got %v", err)
	}
	requireUnchangedMedia("blocked media update", readLink())

	// force_override confirms the mismatch and applies the media bundle; other attributes stay put.
	mismatch.ForceOverride = true
	affected, warnings, err := linkSvc.BatchUpdateLinkAttributes(pid, mismatch)
	if err != nil || affected != 1 {
		t.Fatalf("force_override media update affected=%d err=%v", affected, err)
	}
	if warnings == nil {
		t.Fatalf("media warnings must be an empty non-nil slice, got nil")
	}
	l := readLink()
	if l.SrcOpticType != "10G-SFP+-LR (单模10km)" || l.DstOpticType != "10G-SFP+-LR (单模10km)" || l.FiberType != "LC-LC OM3多模双芯光纤" || l.PartCategory != "optic_fiber" {
		t.Fatalf("force_override media not applied: %+v", l)
	}
	if l.CableLength == nil || *l.CableLength != 15 || l.LinkGroup != "MEDIA" || l.LinkUsage != "normal" || l.Remark != "media remark" || strings.Join(l.Tags, ",") != "M" {
		t.Fatalf("media update touched unrelated attributes: %+v", l)
	}

	// A valid matching media bundle applies without force_override.
	valid := model.BatchUpdateLinkAttributesRequest{
		LinkIDs: []string{linkID}, UpdateMedia: true,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-SR (多模)", DstOpticType: "10G-SFP+-SR (多模)",
		FiberType: "LC-LC OM3多模双芯光纤",
	}
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, valid); err != nil || affected != 1 {
		t.Fatalf("valid media update affected=%d err=%v", affected, err)
	}
	if l := readLink(); l.SrcOpticType != "10G-SFP+-SR (多模)" || l.DstOpticType != "10G-SFP+-SR (多模)" || l.FiberType != "LC-LC OM3多模双芯光纤" {
		t.Fatalf("valid media update not applied: %+v", l)
	}

	// Project catalog scope still wins over force_override.
	allowed := []string{"10G-SFP+-SR (多模)"}
	if _, err := projSvc.UpdateProjectSettings(pid, model.UpdateProjectSettingsRequest{AllowedOpticModels: &allowed}); err != nil {
		t.Fatalf("restrict allowed optics: %v", err)
	}
	scoped := model.BatchUpdateLinkAttributesRequest{
		LinkIDs: []string{linkID}, UpdateMedia: true, ForceOverride: true,
		PartCategory: "optic_fiber",
		SrcOpticType: "10G-SFP+-LR (单模10km)", DstOpticType: "10G-SFP+-LR (单模10km)",
		FiberType: "LC-LC OS2单模双芯光纤",
	}
	if _, _, err := linkSvc.BatchUpdateLinkAttributes(pid, scoped); err == nil || !strings.Contains(err.Error(), "受项目选型限制") {
		t.Fatalf("catalog scope must block even with force_override, got %v", err)
	}
	if l := readLink(); l.SrcOpticType != "10G-SFP+-SR (多模)" || l.FiberType != "LC-LC OM3多模双芯光纤" {
		t.Fatalf("scope-blocked media update changed the link: %+v", l)
	}

	// Non-media attribute edits remain allowed on a link whose media falls outside the catalog scope.
	mgmt := "mgmt"
	if affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{LinkIDs: []string{linkID}, LinkUsage: &mgmt}); err != nil || affected != 1 {
		t.Fatalf("non-media update on out-of-scope link affected=%d err=%v", affected, err)
	}
	if l := readLink(); l.LinkUsage != "mgmt" || l.CableLength == nil || *l.CableLength != 15 || l.PartCategory != "optic_fiber" {
		t.Fatalf("non-media update mismatch: %+v", l)
	}
}

func TestBatchUpdateLinkAttributesRollbackOnFailure(t *testing.T) {
	_, _, projSvc, devSvc, _, linkSvc, _, _ := setupPhase4Env(t)
	pid, src, dst := createLinkBatchProject(t, projSvc, devSvc, "BatchLinkAttrsRollback")
	// link0 is processed first and succeeds (19 + 1 tags = 20); link1 then overflows (20 + 1 > 20).
	created, _ := createBatchCopperLinks(t, linkSvc, devSvc, pid, src, dst, 2, func(i int, in *CreateLinkInput) {
		length := 5.0 + float64(i)
		in.CableLength = &length
		in.LinkGroup = fmt.Sprintf("G%d", i)
		in.LinkUsage = "normal"
		in.Remark = fmt.Sprintf("初始备注%d", i)
		if i == 0 {
			in.Tags = batchTestTags("a", 19)
		} else {
			in.Tags = batchTestTags("b", 20)
		}
	})
	before, err := linkSvc.ListLinks(pid)
	if err != nil || len(before) != 2 {
		t.Fatalf("list links: err=%v len=%d", err, len(before))
	}
	beforeByID := make(map[string]model.ProjectLink, 2)
	for _, l := range before {
		beforeByID[l.ID] = l
	}

	usage := "mgmt"
	group := "RollbackGroup"
	remark := "should-rollback"
	affected, _, err := linkSvc.BatchUpdateLinkAttributes(pid, model.BatchUpdateLinkAttributesRequest{
		LinkIDs:   []string{created[0].ID, created[1].ID},
		LinkUsage: &usage, LinkGroup: &group, Remark: &remark,
		TagOp: "append", Tags: []string{"overflow"},
	})
	if err == nil || !strings.Contains(err.Error(), "最多允许 20 个标签") {
		t.Fatalf("expected tag overflow failure, got %v", err)
	}
	if affected != 0 {
		t.Fatalf("failed batch must not report affected links, got %d", affected)
	}

	after, err := linkSvc.ListLinks(pid)
	if err != nil || len(after) != 2 {
		t.Fatalf("list links after rollback: err=%v len=%d", err, len(after))
	}
	for _, l := range after {
		prev := beforeByID[l.ID]
		if l.LinkUsage != "normal" || l.LinkGroup != prev.LinkGroup || l.Remark != prev.Remark || l.CableLength == nil || prev.CableLength == nil || *l.CableLength != *prev.CableLength {
			t.Fatalf("rollback failed for link %s: before=%+v after=%+v", l.ID, prev, l)
		}
		if strings.Join(l.Tags, ",") != strings.Join(prev.Tags, ",") {
			t.Fatalf("rollback failed for tags on link %s: before=%v after=%v", l.ID, prev.Tags, l.Tags)
		}
		if l.UpdatedAt != prev.UpdatedAt {
			t.Fatalf("rollback failed for updated_at on link %s: before=%q after=%q", l.ID, prev.UpdatedAt, l.UpdatedAt)
		}
	}
}
