package database_test

import (
	"path/filepath"
	"testing"

	"lingtopo/internal/database"
	"lingtopo/internal/model"
	"lingtopo/internal/service"
)

func TestBuiltinCatalogCapabilities(t *testing.T) {
	db, err := database.OpenGlobalDB(filepath.Join(t.TempDir(), "global.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dc := service.NewDeviceCenterService(db)
	specs, err := dc.GetInterfaceTypeMap()
	if err != nil {
		t.Fatal(err)
	}
	templates, err := dc.ListTemplates("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cards, err := dc.ListLinecards()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("catalog: %d interfaces, %d templates, %d cards", len(specs), len(templates), len(cards))
	check := func(name string, groups []model.PortGroupDef) {
		for _, g := range groups {
			if err := model.NormalizePortGroupSpec(&g, specs); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	for _, tpl := range templates {
		check(tpl.Model, tpl.PortGroups)
	}
	for _, card := range cards {
		check(card.CardModel, card.PortGroups)
		if card.ID == "builtin_huawei_card_s7x08000" || card.ID == "builtin_huawei_card_hsic_x08s000" {
			ports, err := service.ExpandPortGroups(card.PortGroups, "1")
			if err != nil {
				t.Fatal(err)
			}
			want25G := 2
			if card.ID == "builtin_huawei_card_hsic_x08s000" {
				want25G = 4
			}
			count25G := 0
			for _, port := range ports {
				for _, rate := range port.SupportedRates {
					if rate == "25G" {
						count25G++
					}
				}
			}
			if len(ports) != 8 || count25G != want25G {
				t.Errorf("%s has %d ports, %d supporting 25G; want 8/%d", card.CardModel, len(ports), count25G, want25G)
			}
		}
	}
}
