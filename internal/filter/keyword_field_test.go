package filter

import "testing"

func TestKeywordFieldScopeWhitelist(t *testing.T) {
	allowed := map[string][]string{
		"devices": {"all", "hostname", "mgmt_ip", "model", "serial_no", "region", "room", "cabinet", "role", "tier", "tags"},
		"links":   {"all", "src_hostname", "dst_hostname", "src_port_name", "dst_port_name", "src_room", "dst_room", "src_optic_type", "dst_optic_type", "link_usage", "link_group"},
		"ports":   {"all", "hostname", "device_model", "room", "port_name", "port_rate", "connector", "peer_hostname", "peer_port_name"},
		"oob":     {"all", "hostname", "mgmt_ip", "room"},
	}
	for scope, fields := range allowed {
		t.Run(scope, func(t *testing.T) {
			for _, field := range append([]string{""}, fields...) {
				got, err := NormalizeKeywordField(scope, field)
				want := field
				if want == "" {
					want = "all"
				}
				if err != nil || string(got) != want {
					t.Fatalf("field %q = %q, %v", field, got, err)
				}
			}
			for _, candidates := range allowed {
				for _, field := range append([]string{"unknown", "ALL", " all ", "d.hostname", "hostname OR 1=1"}, candidates...) {
					valid := false
					for _, current := range fields {
						valid = valid || current == field
					}
					if valid {
						continue
					}
					_, err := NormalizeKeywordField(scope, field)
					kind, argument, ok := ValidationKind(err)
					if !ok || kind != "invalid_keyword_field" || argument != "keyword_field" {
						t.Fatalf("invalid %q error=%v, kind=%s field=%s", field, err, kind, argument)
					}
				}
			}
		})
	}
	if _, err := NormalizeKeywordField("bad", "all"); err == nil {
		t.Fatal("unknown scope accepted")
	}
}
