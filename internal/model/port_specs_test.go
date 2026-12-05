package model

import (
	"reflect"
	"testing"
)

func TestNormalizePortGroupValidatesDictionaryAndSubset(t *testing.T) {
	base := InterfaceTypeDict{Code: "TEST", Connector: "SFP+", DefaultRate: "10G", SupportedRates: []string{"1G", "10G"}, AllowedParts: []AllowedPartOption{{PartCategory: "optic_fiber", Rate: "10G"}}}
	for _, tc := range []struct {
		name string
		edit func(*InterfaceTypeDict)
	}{
		{"missing_rates", func(s *InterfaceTypeDict) { s.SupportedRates = nil }},
		{"blank_rate", func(s *InterfaceTypeDict) { s.SupportedRates = []string{"", "10G"} }},
		{"duplicate_rate", func(s *InterfaceTypeDict) { s.SupportedRates = []string{"10G", " 10g "} }},
		{"default_outside_rates", func(s *InterfaceTypeDict) { s.DefaultRate = "25G" }},
		{"part_outside_rates", func(s *InterfaceTypeDict) {
			s.AllowedParts = []AllowedPartOption{{PartCategory: "optic_fiber", Rate: "25G"}}
		}},
		{"empty_part", func(s *InterfaceTypeDict) { s.AllowedParts = []AllowedPartOption{{}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sp := base
			tc.edit(&sp)
			group := PortGroupDef{InterfaceSpecCode: sp.Code, DefaultRate: "1G", SupportedRates: []string{"1G"}}
			if err := NormalizePortGroupSpec(&group, map[string]InterfaceTypeDict{sp.Code: sp}); err == nil {
				t.Fatal("inconsistent dictionary accepted even though group is a valid subset")
			}
		})
	}
	requestedRates := []string{" 1g "}
	group := PortGroupDef{InterfaceSpecCode: base.Code, DefaultRate: " 1g ", SupportedRates: requestedRates}
	if err := NormalizePortGroupSpec(&group, map[string]InterfaceTypeDict{base.Code: base}); err != nil {
		t.Fatal(err)
	}
	if group.Connector != "SFP+" || group.DefaultRate != "1G" || !reflect.DeepEqual(group.SupportedRates, []string{"1G"}) {
		t.Fatalf("subset normalization failed: %+v", group)
	}
	if requestedRates[0] != " 1g " || !reflect.DeepEqual(base.SupportedRates, []string{"1G", "10G"}) {
		t.Fatal("normalization changed caller-owned or dictionary rates")
	}
}
