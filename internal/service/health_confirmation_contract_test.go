package service

import (
	"testing"
)

// Exercise the real loading and health paths; JSON/remark text alone cannot
// supply the server-side evidence used to downgrade a current media issue.
func TestHealthMediaConfirmationUsesStoredCurrentEvidence(t *testing.T) {
	db, projectID, links, _, health := auditLinkEnv(t)
	length := 7.0
	input := CreateLinkInput{SrcInterfaceID: "pa", DstInterfaceID: "pb", PartCategory: "dac", FiberType: "100G DAC", CableLength: &length, ForceOverride: true}
	created, err := links.CreateLinks(projectID, []CreateLinkInput{input})
	if err != nil || len(created) != 1 {
		t.Fatalf("create confirmed media: %v %v", created, err)
	}
	linkID := created[0].ID
	expectMedia := func(confirmed bool) {
		t.Helper()
		summary, err := health.RunHealthCheck(projectID)
		if err != nil {
			t.Fatal(err)
		}
		errors, infos := 0, 0
		for _, issue := range summary.Issues {
			if issue.ObjectID != linkID || (issue.RuleID != "R-08" && issue.RuleID != "R-09") {
				continue
			}
			if issue.Severity == "error" {
				errors++
			}
			if issue.Severity == "info" {
				infos++
			}
		}
		if confirmed && (errors != 0 || infos == 0) {
			t.Fatalf("stored current confirmation not honored: errors=%d infos=%d issues=%+v", errors, infos, summary.Issues)
		}
		if !confirmed && (errors == 0 || infos != 0) {
			t.Fatalf("missing or stale evidence downgraded media: errors=%d infos=%d issues=%+v", errors, infos, summary.Issues)
		}
	}
	expectMedia(true)

	// Retain the exact explanatory remark while removing only its authorization.
	if _, err := db.Exec("DELETE FROM link_media_confirmations"); err != nil {
		t.Fatal(err)
	}
	expectMedia(false)

	input.Remark = created[0].Remark
	if _, err := links.UpdateLink(projectID, linkID, input); err != nil {
		t.Fatalf("explicit current confirmation: %v", err)
	}
	expectMedia(true)

	// Keep endpoints and media labels stable; changed endpoint capability still
	// invalidates the snapshot underlying the earlier explicit confirmation.
	if _, err := db.Exec(`UPDATE device_interfaces SET supported_rates_json='["1G","10G"]' WHERE id='pa'`); err != nil {
		t.Fatal(err)
	}
	expectMedia(false)
}
