package service

import (
	"path/filepath"
	"strings"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
)

func loadTestMediaDicts(t *testing.T) (map[string]model.OpticModuleDict, map[string]model.FiberTypeDict) {
	t.Helper()
	gdb, err := database.OpenGlobalDB(filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatalf("OpenGlobalDB: %v", err)
	}
	defer gdb.Close()
	dc := NewDeviceCenterService(gdb)
	om, fm, err := dc.GetMediaDicts()
	if err != nil {
		t.Fatalf("GetMediaDicts: %v", err)
	}
	return om, fm
}

func TestValidateLinkMedia_TableDriven(t *testing.T) {
	opticMap, fiberMap := loadTestMediaDicts(t)

	cases := []struct {
		name        string
		ctx         LinkMediaContext
		wantErr     bool
		wantWarn    bool
		wantUnknown bool
	}{
		{
			name: "SR4_with_MPO_OM4_valid",
			ctx: LinkMediaContext{
				SrcConnector: "QSFP28", SrcPortRate: "100G", SrcSupportedRates: []string{"40G", "100G"},
				DstConnector: "QSFP28", DstPortRate: "100G", DstSupportedRates: []string{"40G", "100G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "100G-QSFP28-SR4 (MPO多模)",
				DstOpticType: "100G-QSFP28-SR4 (MPO多模)",
				FiberType:    "MPO-MPO OM4多模光纤(8/12芯)",
			},
		},
		{
			name: "SR4_with_LC_OS2_blocked",
			ctx: LinkMediaContext{
				SrcConnector: "QSFP28", SrcPortRate: "100G", SrcSupportedRates: []string{"40G", "100G"},
				DstConnector: "QSFP28", DstPortRate: "100G", DstSupportedRates: []string{"40G", "100G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "100G-QSFP28-SR4 (MPO多模)",
				DstOpticType: "100G-QSFP28-SR4 (MPO多模)",
				FiberType:    "LC-LC OS2单模双芯光纤",
			},
			wantErr: true,
		},
		{
			name: "LR4_with_OM3_blocked",
			ctx: LinkMediaContext{
				SrcConnector: "QSFP28", SrcPortRate: "100G", SrcSupportedRates: []string{"40G", "100G"},
				DstConnector: "QSFP28", DstPortRate: "100G", DstSupportedRates: []string{"40G", "100G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "100G-QSFP28-LR4 (LC单模10km)",
				DstOpticType: "100G-QSFP28-LR4 (LC单模10km)",
				FiberType:    "LC-LC OM3多模双芯光纤",
			},
			wantErr: true,
		},
		{
			name: "SR_vs_LR_interop_mismatch_blocked",
			ctx: LinkMediaContext{
				SrcConnector: "SFP+", SrcPortRate: "10G", SrcSupportedRates: []string{"1G", "10G"},
				DstConnector: "SFP+", DstPortRate: "10G", DstSupportedRates: []string{"1G", "10G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "10G-SFP+-SR (多模)",
				DstOpticType: "10G-SFP+-LR (单模10km)",
				FiberType:    "LC-LC OM3多模双芯光纤",
			},
			wantErr: true,
		},
		{
			name: "BiDi_paired_valid",
			ctx: LinkMediaContext{
				SrcConnector: "SFP+", SrcPortRate: "10G", SrcSupportedRates: []string{"1G", "10G"},
				DstConnector: "SFP+", DstPortRate: "10G", DstSupportedRates: []string{"1G", "10G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "10G-SFP+-BiDi-BX10-U (Tx1270/Rx1330)",
				DstOpticType: "10G-SFP+-BiDi-BX10-D (Tx1330/Rx1270)",
				FiberType:    "LC-LC OS2单模单芯光纤(BiDi)",
			},
		},
		{
			name: "BiDi_same_direction_blocked",
			ctx: LinkMediaContext{
				SrcConnector: "SFP+", SrcPortRate: "10G", SrcSupportedRates: []string{"1G", "10G"},
				DstConnector: "SFP+", DstPortRate: "10G", DstSupportedRates: []string{"1G", "10G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "10G-SFP+-BiDi-BX10-U (Tx1270/Rx1330)",
				DstOpticType: "10G-SFP+-BiDi-BX10-U (Tx1270/Rx1330)",
				FiberType:    "LC-LC OS2单模单芯光纤(BiDi)",
			},
			wantErr: true,
		},
		{
			name: "QSFP28_port_with_QSFP_plus_DAC_downgrade_warning_only",
			ctx: LinkMediaContext{
				SrcConnector: "QSFP28", SrcPortRate: "100G", SrcSupportedRates: []string{"40G", "100G"},
				DstConnector: "QSFP+", DstPortRate: "40G", DstSupportedRates: []string{"40G"},
				PartCategory: "dac",
				FiberType:    "QSFP+高速电缆(DAC)",
			},
			wantErr:  false,
			wantWarn: true,
		},
		{
			name: "SFP_plus_port_with_QSFP28_DAC_blocked",
			ctx: LinkMediaContext{
				SrcConnector: "SFP+", SrcPortRate: "10G", SrcSupportedRates: []string{"10G"},
				DstConnector: "QSFP28", DstPortRate: "100G", DstSupportedRates: []string{"40G", "100G"},
				PartCategory: "dac",
				FiberType:    "QSFP28高速电缆(DAC)",
			},
			wantErr: true,
		},
		{
			name: "Unknown_custom_optic_allowed_but_flagged",
			ctx: LinkMediaContext{
				SrcConnector: "SFP+", SrcPortRate: "10G", SrcSupportedRates: []string{"10G"},
				DstConnector: "SFP+", DstPortRate: "10G", DstSupportedRates: []string{"10G"},
				PartCategory: "optic_fiber",
				SrcOpticType: "Custom-Vendor-10G-X1",
				DstOpticType: "Custom-Vendor-10G-X1",
				FiberType:    "LC-LC OS2单模双芯光纤",
			},
			wantErr:     false,
			wantUnknown: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := ValidateLinkMedia(tc.ctx, opticMap, fiberMap)
			if tc.wantErr && len(res.Errors) == 0 {
				t.Fatalf("expected errors, got none")
			}
			if !tc.wantErr && len(res.Errors) > 0 {
				t.Fatalf("expected no errors, got: %v", res.Errors)
			}
			if tc.wantWarn && len(res.Warnings) == 0 {
				t.Fatalf("expected warnings, got none")
			}
			if tc.wantUnknown && len(res.UnknownOptics) == 0 {
				t.Fatalf("expected unknown optics flagged, got none")
			}
		})
	}
}

func TestNegotiatePortRates(t *testing.T) {
	// Compatible negotiation: 40G + 100G (both support 40G/100G) -> 100G
	e1, e2, t1, t2, warn, errMsg := NegotiatePortRates(
		"SW1", "100GE1/0/1", "40G", []string{"40G", "100G"},
		"SW2", "100GE1/0/1", "100G", []string{"40G", "100G"},
	)
	if errMsg != "" || e1 != "100G" || e2 != "100G" || t1 != "100G" || t2 != "" || warn == "" {
		t.Fatalf("unexpected negotiation result: e1=%s e2=%s t1=%s t2=%s warn=%s err=%s", e1, e2, t1, t2, warn, errMsg)
	}

	// Incompatible: 1G RJ45 vs 10G SFP+
	_, _, _, _, _, errMsg2 := NegotiatePortRates(
		"SW1", "GE1/0/1", "1G", []string{"1G"},
		"SW2", "10GE1/0/1", "10G", []string{"10G"},
	)
	if errMsg2 == "" || !strings.Contains(errMsg2, "无共同支持速率") {
		t.Fatalf("expected rate rejection error, got: %q", errMsg2)
	}
}
