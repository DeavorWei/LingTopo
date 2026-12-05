package service

import (
	"testing"

	"lingtopo/internal/model"
)

func TestStarterGenericServersUseGigabitLANCopper(t *testing.T) {
	for _, tc := range []struct {
		starterID    string
		serverLinks  int
		srcPort      string
		srcConnector string
		partCategory string
		srcModule    string
	}{
		{"dc_spine_leaf", 2, "10GE1/0/1", "SFP+", "copper_module", "GE-SFP-Copper-RJ45 (千兆光电模块)"},
		{"smb_stack", 1, "GE1/0/1", "RJ45", "rj45_cable", ""},
	} {
		t.Run(tc.starterID, func(t *testing.T) {
			_, _, _, _, _, _, linkSvc, _, _, _, _, starterSvc := setupPhase5Env(t)
			project, err := starterSvc.CreateProjectFromStarter(tc.starterID, &model.ProjectRegistry{Name: "Gigabit LAN regression"})
			if err != nil {
				t.Fatal(err)
			}
			links, err := linkSvc.ListLinks(project.ID)
			if err != nil {
				t.Fatal(err)
			}
			serverLinks := 0
			for _, link := range links {
				if link.DstModel != "2U通用机架服务器 (port1-9)" {
					continue
				}
				serverLinks++
				if link.SrcPortName != tc.srcPort || link.SrcConnector != tc.srcConnector {
					t.Errorf("%s: unexpected switch port %s (%s)", link.DstHostname, link.SrcPortName, link.SrcConnector)
				}
				if link.DstPortName != "port1" || link.DstConnector != "RJ45" || link.DstPortRole != "service" {
					t.Errorf("%s: must use first RJ45 LAN service port, got %s (%s, %s)", link.DstHostname, link.DstPortName, link.DstConnector, link.DstPortRole)
				}
				if link.SrcPortRate != "1G" || link.DstPortRate != "1G" {
					t.Errorf("%s: want negotiated 1G on both endpoints, got %s/%s", link.DstHostname, link.SrcPortRate, link.DstPortRate)
				}
				if link.PartCategory != tc.partCategory || link.SrcOpticType != tc.srcModule || link.DstOpticType != "" || link.FiberType != "Cat6非屏蔽网线" {
					t.Errorf("%s: unexpected copper media: category=%s modules=%q/%q cable=%s", link.DstHostname, link.PartCategory, link.SrcOpticType, link.DstOpticType, link.FiberType)
				}
				if link.LinkUsage != "normal" {
					t.Errorf("%s: LAN link must retain normal service usage, got %s", link.DstHostname, link.LinkUsage)
				}
			}
			if serverLinks != tc.serverLinks {
				t.Errorf("want %d server links, got %d", tc.serverLinks, serverLinks)
			}
		})
	}
}
