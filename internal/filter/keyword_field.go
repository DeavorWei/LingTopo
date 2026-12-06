package filter

import "fmt"

// KeywordField identifies a raw field within a fixed search scope.
type KeywordField string

const KeywordFieldAll KeywordField = "all"

var keywordFieldsByScope = map[string][]KeywordField{
	"devices": {"all", "hostname", "mgmt_ip", "model", "serial_no", "region", "room", "cabinet", "role", "tier", "tags"},
	"links":   {"all", "src_hostname", "dst_hostname", "src_port_name", "dst_port_name", "src_room", "dst_room", "src_optic_type", "dst_optic_type", "link_usage", "link_group"},
	"ports":   {"all", "hostname", "device_model", "room", "port_name", "port_rate", "connector", "peer_hostname", "peer_port_name"},
	"oob":     {"all", "hostname", "mgmt_ip", "room"},
}

// NormalizeKeywordField validates even inactive searches; only an omitted or empty field defaults to all.
func NormalizeKeywordField(scope, field string) (KeywordField, error) {
	fields, ok := keywordFieldsByScope[scope]
	if !ok {
		return "", &ValidationError{Kind: "invalid_scope", Field: "scope", Err: fmt.Errorf("不支持的关键词筛选范围 %q", scope)}
	}
	if field == "" {
		field = string(KeywordFieldAll)
	}
	for _, allowed := range fields {
		if KeywordField(field) == allowed {
			return allowed, nil
		}
	}
	return "", &ValidationError{Kind: "invalid_keyword_field", Field: "keyword_field", Err: fmt.Errorf("%s 不支持匹配字段 %q", scope, field)}
}
