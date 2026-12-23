package model

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var portRatePattern = regexp.MustCompile(`^(?:[1-9][0-9]*(?:\.[0-9]+)?|0\.[0-9]*[1-9][0-9]*)[MGT]$`)

func validPortRate(rate string) bool {
	value := strings.ToUpper(strings.TrimSpace(rate))
	return value == "CONSOLE" || portRatePattern.MatchString(value)
}

// DecodeSupportedRatesJSON preserves an explicit empty capability list, but never
// turns corrupt or non-array storage into an unknown-capability port.
func DecodeSupportedRatesJSON(raw string) ([]string, error) {
	text := strings.TrimSpace(raw)
	if text == "" || !strings.HasPrefix(text, "[") {
		return nil, fmt.Errorf("支持速率必须为 JSON 数组")
	}
	var rates []string
	if err := json.Unmarshal([]byte(text), &rates); err != nil {
		return nil, fmt.Errorf("支持速率 JSON 损坏: %w", err)
	}
	seen := make(map[string]bool, len(rates))
	for _, rate := range rates {
		key := strings.ToUpper(strings.TrimSpace(rate))
		if !validPortRate(rate) || seen[key] {
			return nil, fmt.Errorf("支持速率包含无效或重复值 %q", rate)
		}
		seen[key] = true
	}
	return rates, nil
}

// ValidateStoredPortRates rejects contradictory active rates while allowing a
// genuinely unknown endpoint (empty current rate and explicit empty array).
func ValidateStoredPortRates(current string, supported []string) error {
	if strings.TrimSpace(current) != "" && !validPortRate(current) {
		return fmt.Errorf("当前速率 %q 无效", current)
	}
	if strings.TrimSpace(current) == "" || len(supported) == 0 {
		return nil
	}
	for _, rate := range supported {
		if strings.EqualFold(strings.TrimSpace(rate), strings.TrimSpace(current)) {
			return nil
		}
	}
	return fmt.Errorf("当前速率 %q 不在接口支持速率中", current)
}

// ValidateInterfaceTypeSpec checks the dictionary's own rate and part capabilities.
func ValidateInterfaceTypeSpec(sp InterfaceTypeDict) error {
	if strings.TrimSpace(sp.Code) == "" || strings.TrimSpace(sp.Connector) == "" {
		return fmt.Errorf("接口规格的编码和封装不能为空")
	}
	rates := make(map[string]bool, len(sp.SupportedRates))
	for _, rate := range sp.SupportedRates {
		key := strings.ToUpper(strings.TrimSpace(rate))
		if !validPortRate(rate) || rates[key] {
			return fmt.Errorf("接口规格 [%s] 包含无效或重复速率 %q", sp.Code, rate)
		}
		rates[key] = true
	}
	if !rates[strings.ToUpper(strings.TrimSpace(sp.DefaultRate))] {
		return fmt.Errorf("接口规格 [%s] 缺省速率 %q 不在支持速率中", sp.Code, sp.DefaultRate)
	}
	for _, part := range sp.AllowedParts {
		if strings.TrimSpace(part.PartCategory) == "" || !rates[strings.ToUpper(strings.TrimSpace(part.Rate))] {
			return fmt.Errorf("接口规格 [%s] 包含无效部件能力 %q (%q)", sp.Code, part.PartCategory, part.Rate)
		}
	}
	return nil
}

// NormalizePortGroupSpec resolves defaults and checks the group against its dictionary.
// A group may support a subset of dictionary rates, but may not invent capabilities.
func NormalizePortGroupSpec(g *PortGroupDef, specs map[string]InterfaceTypeDict) error {
	g.InterfaceSpecCode = strings.TrimSpace(g.InterfaceSpecCode)
	sp, ok := specs[g.InterfaceSpecCode]
	if !ok {
		return fmt.Errorf("接口组 [%s] 引用了未登记的接口规格 [%s]", g.GroupName, g.InterfaceSpecCode)
	}
	if err := ValidateInterfaceTypeSpec(sp); err != nil {
		return err
	}
	if strings.TrimSpace(g.Connector) == "" {
		g.Connector = sp.Connector
	}
	if !strings.EqualFold(strings.TrimSpace(g.Connector), strings.TrimSpace(sp.Connector)) {
		return fmt.Errorf("接口组 [%s] 封装 %s 不属于接口规格 %s（%s）", g.GroupName, g.Connector, sp.Code, sp.Connector)
	}
	g.Connector = sp.Connector
	allowed := make(map[string]string, len(sp.SupportedRates))
	for _, rate := range sp.SupportedRates {
		allowed[strings.ToUpper(strings.TrimSpace(rate))] = rate
	}
	if len(g.SupportedRates) == 0 {
		g.SupportedRates = sp.SupportedRates
	}
	g.SupportedRates = append([]string(nil), g.SupportedRates...)
	groupRates := make(map[string]bool, len(g.SupportedRates))
	for i, rate := range g.SupportedRates {
		key := strings.ToUpper(strings.TrimSpace(rate))
		canonical, exists := allowed[key]
		if !exists || key == "" || groupRates[key] {
			return fmt.Errorf("接口组 [%s] 速率 %q 不属于接口规格或重复", g.GroupName, rate)
		}
		g.SupportedRates[i] = canonical
		groupRates[key] = true
	}
	if strings.TrimSpace(g.DefaultRate) == "" {
		g.DefaultRate = sp.DefaultRate
	}
	key := strings.ToUpper(strings.TrimSpace(g.DefaultRate))
	canonical, exists := allowed[key]
	if !exists || !groupRates[key] {
		return fmt.Errorf("接口组 [%s] 缺省速率 %q 不在支持速率中", g.GroupName, g.DefaultRate)
	}
	g.DefaultRate = canonical
	g.PortRole = strings.TrimSpace(g.PortRole)
	if g.PortRole == "" {
		g.PortRole = sp.PortRole
	}
	if strings.TrimSpace(g.Prefix) == "" {
		g.Prefix = sp.DefaultPrefix
	}
	if strings.TrimSpace(g.GroupName) == "" {
		g.GroupName = sp.Name
	}
	return nil
}
