package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"lingtopo/internal/model"
)

// LinkMediaContext provides endpoint port and selected media attributes for unified media validation.
type LinkMediaContext struct {
	SrcInterfaceSpecCode string
	DstInterfaceSpecCode string
	SrcHostname          string
	SrcPortName          string
	SrcConnector         string
	SrcPortRate          string
	SrcSupportedRates    []string
	SrcPortRole          string

	DstHostname       string
	DstPortName       string
	DstConnector      string
	DstPortRate       string
	DstSupportedRates []string
	DstPortRole       string

	PartCategory string
	SrcOpticType string
	DstOpticType string
	FiberType    string
	SpaceType    string
}

// MediaValidationResult captures blocking errors, non-blocking warnings, and unknown user-entered optics.
type MediaValidationResult struct {
	Errors        []string
	Warnings      []string
	UnknownOptics []string
}

// LinkMediaContextFromProjectLink builds the validation context from enriched link data.
// Callers that restore or import links must populate these fields from fresh endpoint rows.
func LinkMediaContextFromProjectLink(link model.ProjectLink) LinkMediaContext {
	return LinkMediaContext{
		SrcInterfaceSpecCode: link.SrcInterfaceSpecCode, DstInterfaceSpecCode: link.DstInterfaceSpecCode,
		SrcHostname: link.SrcHostname, SrcPortName: link.SrcPortName, SrcConnector: link.SrcConnector,
		SrcPortRate: link.SrcPortRate, SrcSupportedRates: append([]string(nil), link.SrcSupportedRates...), SrcPortRole: link.SrcPortRole,
		DstHostname: link.DstHostname, DstPortName: link.DstPortName, DstConnector: link.DstConnector,
		DstPortRate: link.DstPortRate, DstSupportedRates: append([]string(nil), link.DstSupportedRates...), DstPortRole: link.DstPortRole,
		PartCategory: link.PartCategory, SrcOpticType: link.SrcOpticType, DstOpticType: link.DstOpticType,
		FiberType: link.FiberType, SpaceType: link.SpaceType,
	}
}

// NewLinkMediaConfirmation captures complete capabilities and resolved dictionary
// values, in addition to the full issue set. Equal message text alone is never proof.
func NewLinkMediaConfirmation(link model.ProjectLink, ctx LinkMediaContext, result MediaValidationResult, opticMap map[string]model.OpticModuleDict, fiberMap map[string]model.FiberTypeDict) (*model.LinkMediaConfirmation, error) {
	if len(result.Errors) == 0 {
		return nil, nil
	}
	srcOpt, hasSrcOpt := lookupOpticDict(opticMap, ctx.SrcOpticType)
	dstOpt, hasDstOpt := lookupOpticDict(opticMap, ctx.DstOpticType)
	fiber, hasFiber := lookupFiberDict(fiberMap, ctx.FiberType)
	payload := struct {
		Version                                                  int
		SrcDeviceID, SrcInterfaceID, DstDeviceID, DstInterfaceID string
		Context                                                  LinkMediaContext
		Result                                                   MediaValidationResult
		SrcOptic, DstOptic                                       model.OpticModuleDict
		Fiber                                                    model.FiberTypeDict
		HasSrcOptic, HasDstOptic, HasFiber                       bool
	}{1, link.SrcDeviceID, link.SrcInterfaceID, link.DstDeviceID, link.DstInterfaceID,
		ctx, result, srcOpt, dstOpt, fiber, hasSrcOpt, hasDstOpt, hasFiber}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("无法生成介质确认指纹: %w", err)
	}
	sum := sha256.Sum256(raw)
	return &model.LinkMediaConfirmation{Version: 1, Fingerprint: hex.EncodeToString(sum[:]),
		Errors: append([]string(nil), result.Errors...), ConfirmedAt: time.Now().UTC().Format(time.RFC3339Nano)}, nil
}

func MatchesLinkMediaConfirmation(confirmation *model.LinkMediaConfirmation, link model.ProjectLink, ctx LinkMediaContext, result MediaValidationResult, opticMap map[string]model.OpticModuleDict, fiberMap map[string]model.FiberTypeDict) (bool, error) {
	if confirmation == nil || confirmation.Version != 1 || len(result.Errors) == 0 {
		return false, nil
	}
	current, err := NewLinkMediaConfirmation(link, ctx, result, opticMap, fiberMap)
	if err != nil {
		return false, err
	}
	if current.Fingerprint != confirmation.Fingerprint || len(current.Errors) != len(confirmation.Errors) {
		return false, nil
	}
	for i := range current.Errors {
		if current.Errors[i] != confirmation.Errors[i] {
			return false, nil
		}
	}
	return true, nil
}

// LoadLinkMediaConfirmation does not infer authority from remarks. A missing table
// in an unmigrated historical snapshot means no authorization; other SQL/JSON
// failures are returned to the caller instead of silently accepting evidence.
func LoadLinkMediaConfirmation(q interface{ QueryRow(string, ...any) *sql.Row }, linkID string) (*model.LinkMediaConfirmation, error) {
	var raw string
	err := q.QueryRow("SELECT payload_json FROM link_media_confirmations WHERE link_id=?", linkID).Scan(&raw)
	if err == sql.ErrNoRows || (err != nil && strings.Contains(err.Error(), "no such table: link_media_confirmations")) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var confirmation model.LinkMediaConfirmation
	if err := json.Unmarshal([]byte(raw), &confirmation); err != nil {
		return nil, fmt.Errorf("连线 [%s] 人工确认证据损坏: %w", linkID, err)
	}
	if confirmation.Version != 1 || len(confirmation.Fingerprint) != 64 || len(confirmation.Errors) == 0 || confirmation.ConfirmedAt == "" {
		return nil, fmt.Errorf("连线 [%s] 人工确认证据结构无效", linkID)
	}
	return &confirmation, nil
}

// StoreLinkMediaConfirmationTx is also used by topology/recycle restoration; the
// caller must first produce fresh explicit evidence or verify an existing snapshot.
func StoreLinkMediaConfirmationTx(tx *sql.Tx, linkID string, confirmation *model.LinkMediaConfirmation) error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS link_media_confirmations (
		link_id TEXT PRIMARY KEY REFERENCES project_links(id) ON DELETE CASCADE,
		payload_json TEXT NOT NULL)`); err != nil {
		return err
	}
	if confirmation == nil {
		_, err := tx.Exec("DELETE FROM link_media_confirmations WHERE link_id=?", linkID)
		return err
	}
	if confirmation.Version != 1 || len(confirmation.Fingerprint) != 64 || len(confirmation.Errors) == 0 || confirmation.ConfirmedAt == "" {
		return fmt.Errorf("人工确认证据结构无效")
	}
	raw, err := json.Marshal(confirmation)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO link_media_confirmations(link_id,payload_json) VALUES(?,?) ON CONFLICT(link_id) DO UPDATE SET payload_json=excluded.payload_json", linkID, string(raw))
	return err
}

// NegotiatePortRates computes effective port rates across two endpoints using their supported_rates intersection.
// Returns an error string when the two ports share no compatible rate at all.
func NegotiatePortRates(
	srcHost, srcPort, srcRate string, srcSupported []string,
	dstHost, dstPort, dstRate string, dstSupported []string,
) (effSrcRate, effDstRate, targetSrcRate, targetDstRate, warn, errMsg string) {
	effSrcRate = strings.TrimSpace(srcRate)
	effDstRate = strings.TrimSpace(dstRate)
	srcSupported = nonemptyRates(srcSupported)
	dstSupported = nonemptyRates(dstSupported)
	if effSrcRate == "" && effDstRate == "" && len(srcSupported) == 0 && len(dstSupported) == 0 {
		return // Both endpoints have unknown rates; no incompatibility has been established.
	}

	if len(srcSupported) == 0 && effSrcRate != "" {
		srcSupported = []string{effSrcRate}
	}
	if len(dstSupported) == 0 && effDstRate != "" {
		dstSupported = []string{effDstRate}
	}

	if strings.EqualFold(effSrcRate, effDstRate) && effSrcRate != "" {
		return
	}

	dstSet := make(map[string]bool, len(dstSupported))
	for _, r := range dstSupported {
		dstSet[strings.ToUpper(strings.TrimSpace(r))] = true
	}
	var common []string
	for _, r := range srcSupported {
		if dstSet[strings.ToUpper(strings.TrimSpace(r))] {
			common = append(common, r)
		}
	}

	if len(common) > 0 {
		best := common[len(common)-1]
		bestRank := rateRank(best)
		for _, c := range common {
			if rk := rateRank(c); rk > bestRank {
				best = c
				bestRank = rk
			}
		}
		if !strings.EqualFold(effSrcRate, best) {
			targetSrcRate = best
			effSrcRate = best
		}
		if !strings.EqualFold(effDstRate, best) {
			targetDstRate = best
			effDstRate = best
		}
		warn = fmt.Sprintf("速率自动适配：[%s:%s] 与 [%s:%s] 速率不一致，已按共同支持速率协商为 %s",
			srcHost, srcPort, dstHost, dstPort, best)
		return
	}

	errMsg = fmt.Sprintf("两端接口速率不兼容且无共同支持速率：[%s:%s (%s)] 与 [%s:%s (%s)]",
		srcHost, srcPort, effSrcRate, dstHost, dstPort, effDstRate)
	return
}

// ValidateLinkMedia enforces B1/B2 optical transceiver, fiber mode, connector, and integrated cable consistency.
func ValidateLinkMedia(
	ctx LinkMediaContext,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
) MediaValidationResult {
	var res MediaValidationResult
	partCat := strings.TrimSpace(ctx.PartCategory)
	srcOptName := strings.TrimSpace(ctx.SrcOpticType)
	dstOptName := strings.TrimSpace(ctx.DstOpticType)
	fiberName := strings.TrimSpace(ctx.FiberType)

	srcOpt, hasSrcOpt := lookupOpticDict(opticMap, srcOptName)
	dstOpt, hasDstOpt := lookupOpticDict(opticMap, dstOptName)
	fiberSpec, hasFiber := lookupFiberDict(fiberMap, fiberName)

	if srcOptName != "" && !hasSrcOpt {
		res.UnknownOptics = append(res.UnknownOptics, srcOptName)
	}
	if dstOptName != "" && !hasDstOpt && dstOptName != srcOptName {
		res.UnknownOptics = append(res.UnknownOptics, dstOptName)
	}

	switch partCat {
	case "optic_fiber":
		if strings.EqualFold(ctx.SrcConnector, "RJ45") || strings.EqualFold(ctx.DstConnector, "RJ45") {
			res.Errors = append(res.Errors, "RJ45 电口不支持直接使用光模块+光纤方案，请改选电口网线或光电模块方案")
		}

		if hasSrcOpt {
			checkOpticAgainstPort("源端", ctx.SrcPortName, ctx.SrcConnector, ctx.SrcPortRate, ctx.SrcSupportedRates, srcOpt, &res)
		}
		if hasDstOpt {
			checkOpticAgainstPort("目的端", ctx.DstPortName, ctx.DstConnector, ctx.DstPortRate, ctx.DstSupportedRates, dstOpt, &res)
		}

		if hasSrcOpt && hasDstOpt {
			if srcOpt.FiberMode == "Copper" || dstOpt.FiberMode == "Copper" {
				res.Errors = append(res.Errors, "光电模块(RJ45)请选用「光电模块 + 网线」部件方案，不可与光纤方案混用")
			} else if srcOpt.FiberMode == "BiDi" || dstOpt.FiberMode == "BiDi" {
				if srcOpt.FiberMode != "BiDi" || dstOpt.FiberMode != "BiDi" {
					res.Errors = append(res.Errors, fmt.Sprintf("两端光模块不匹配：BiDi 单纤双向模块 [%s] 不能与双纤模块 [%s] 对接", srcOpt.Model, dstOpt.Model))
				} else if srcOpt.PairGroup == "" || srcOpt.PairGroup != dstOpt.PairGroup || srcOpt.InteropGroup == dstOpt.InteropGroup {
					res.Errors = append(res.Errors, fmt.Sprintf("两端 BiDi 光模块波长不互补或速率不匹配：[%s] 与 [%s] 无法互通", srcOpt.Model, dstOpt.Model))
				}
			} else if srcOpt.InteropGroup != dstOpt.InteropGroup {
				res.Errors = append(res.Errors, fmt.Sprintf("两端光模块互通组不一致：[%s (%s)] 与 [%s (%s)] 无法互通",
					srcOpt.Model, srcOpt.InteropGroup, dstOpt.Model, dstOpt.InteropGroup))
			}
		}

		if hasFiber {
			if fiberSpec.FiberMode != "MM" && fiberSpec.FiberMode != "SM" {
				res.Errors = append(res.Errors, fmt.Sprintf("光模块方案不可搭配非光纤介质 [%s]", fiberSpec.Name))
			} else {
				if hasSrcOpt {
					checkOpticFiberCompatibility("源端", srcOpt, fiberSpec, &res)
				}
				if hasDstOpt {
					checkOpticFiberCompatibility("目的端", dstOpt, fiberSpec, &res)
				}
			}
		}

	case "copper_module":
		if hasSrcOpt {
			checkOpticAgainstPort("源端", ctx.SrcPortName, ctx.SrcConnector, ctx.SrcPortRate, ctx.SrcSupportedRates, srcOpt, &res)
		}
		if hasDstOpt {
			checkOpticAgainstPort("目的端", ctx.DstPortName, ctx.DstConnector, ctx.DstPortRate, ctx.DstSupportedRates, dstOpt, &res)
		}
		if hasFiber && fiberSpec.FiberMode != "Copper" {
			res.Errors = append(res.Errors, fmt.Sprintf("光电模块方案需配合以太网网线，当前选择了 [%s]", fiberSpec.Name))
		}
		if hasSrcOpt && srcOpt.FiberMode != "Copper" {
			res.Errors = append(res.Errors, fmt.Sprintf("光电模块方案不可使用纯光模块 [%s]", srcOpt.Model))
		}
		if hasDstOpt && dstOpt.FiberMode != "Copper" {
			res.Errors = append(res.Errors, fmt.Sprintf("光电模块方案不可使用纯光模块 [%s]", dstOpt.Model))
		}

	case "dac", "aoc", "stack_cable":
		if strings.EqualFold(ctx.SrcConnector, "RJ45") || strings.EqualFold(ctx.DstConnector, "RJ45") {
			res.Errors = append(res.Errors, "RJ45 电口不支持插接 DAC/AOC/专用堆叠线缆")
		}
		cableForm := extractConnectorFormFromLabel(fiberName)
		cableRate := integratedCableRate(fiberName)
		if partCat == "stack_cable" && !cableRatePattern.MatchString(fiberName) {
			cableRate = "" // Dedicated stack protocols may exceed their connector's Ethernet rate.
		}
		if cableRate != "" {
			checkIntegratedCableRate("源端", ctx.SrcPortName, ctx.SrcPortRate, ctx.SrcSupportedRates, cableRate, &res)
			checkIntegratedCableRate("目的端", ctx.DstPortName, ctx.DstPortRate, ctx.DstSupportedRates, cableRate, &res)
		}
		if cableForm != "" {
			checkIntegratedCableConnector("源端", ctx.SrcPortName, ctx.SrcConnector, cableForm, &res)
			checkIntegratedCableConnector("目的端", ctx.DstPortName, ctx.DstConnector, cableForm, &res)
		}

	case "rj45_cable":
		if !supportsRJ45Connector(ctx.SrcConnector) || !supportsRJ45Connector(ctx.DstConnector) {
			res.Errors = append(res.Errors, fmt.Sprintf("内置电口网线方案要求两端均具备 RJ45 接口（当前: %s ↔ %s）", ctx.SrcConnector, ctx.DstConnector))
		}
		if hasFiber && fiberSpec.FiberMode != "Copper" {
			res.Errors = append(res.Errors, fmt.Sprintf("RJ45 电口不可配光纤介质 [%s]", fiberSpec.Name))
		}

	case "console_cable":
		if ctx.SrcPortRole != "console" && ctx.DstPortRole != "console" &&
			!supportsRJ45Connector(ctx.SrcConnector) && !supportsRJ45Connector(ctx.DstConnector) {
			res.Errors = append(res.Errors, "Console 线缆方案至少一端应为 Console/RJ45 接口")
		}
	}

	if mw := DetectMediaWarning(ctx.SpaceType, partCat, srcOptName, dstOptName, fiberName); mw != "" {
		res.Warnings = append(res.Warnings, mw)
	}
	return res
}

func checkOpticAgainstPort(sideLabel, portName, portConn, portRate string, supportedRates []string, om model.OpticModuleDict, res *MediaValidationResult) {
	if portConn != "" && om.Connector != "" && !isOpticFormCompatibleWithPort(portConn, om.Connector) {
		res.Errors = append(res.Errors, fmt.Sprintf("%s接口 [%s (%s)] 封装与光模块 [%s (%s)] 不兼容",
			sideLabel, portName, portConn, om.Model, om.Connector))
	}
	if om.Rate != "" && (portRate != "" || len(supportedRates) > 0) && !strings.EqualFold(om.Rate, portRate) {
		supported := false
		for _, r := range supportedRates {
			if strings.EqualFold(strings.TrimSpace(r), om.Rate) {
				supported = true
				break
			}
		}
		if !supported {
			res.Errors = append(res.Errors, fmt.Sprintf("%s接口 [%s (支持 %s)] 不支持 %s 速率模块 [%s]",
				sideLabel, portName, strings.Join(supportedRates, "/"), om.Rate, om.Model))
		}
	}
}

func checkOpticFiberCompatibility(sideLabel string, om model.OpticModuleDict, ft model.FiberTypeDict, res *MediaValidationResult) {
	switch om.FiberMode {
	case "MM":
		if ft.FiberMode != "MM" {
			res.Errors = append(res.Errors, fmt.Sprintf("%s多模光模块 [%s] 不可搭配单模/其他光纤 [%s]", sideLabel, om.Model, ft.Name))
			return
		}
	case "SM", "BiDi":
		if ft.FiberMode != "SM" {
			res.Errors = append(res.Errors, fmt.Sprintf("%s单模光模块 [%s] 不可搭配多模/其他光纤 [%s]", sideLabel, om.Model, ft.Name))
			return
		}
	}

	if om.OpticalInterface == "LC" && strings.HasPrefix(ft.OpticalInterface, "MPO") {
		res.Errors = append(res.Errors, fmt.Sprintf("%sLC光口模块 [%s] 不可搭配 MPO 光纤 [%s]", sideLabel, om.Model, ft.Name))
	} else if strings.HasPrefix(om.OpticalInterface, "MPO") && ft.OpticalInterface == "LC" {
		res.Errors = append(res.Errors, fmt.Sprintf("%sMPO光口模块 [%s] 不可搭配 LC 光纤 [%s]", sideLabel, om.Model, ft.Name))
	} else if om.OpticalInterface == "MPO-16" && ft.OpticalInterface == "MPO-12" && ft.FiberCores < 16 {
		res.Errors = append(res.Errors, fmt.Sprintf("%s16芯MPO模块 [%s] 需要 16 芯 MPO 光纤，当前 [%s] 芯数不足", sideLabel, om.Model, ft.Name))
	}
}

func nonemptyRates(rates []string) []string {
	var out []string
	for _, r := range rates {
		if r = strings.TrimSpace(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

var cableRatePattern = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?[GMT])(?:BPS)?`)

func integratedCableRate(label string) string {
	if rate := cableRatePattern.FindStringSubmatch(label); len(rate) > 1 {
		return strings.ToUpper(rate[1])
	}
	if _, rank := connectorFamilyAndRank(extractConnectorFormFromLabel(label)); rank > 0 {
		return fmt.Sprintf("%dG", rank)
	}
	return ""
}

func checkIntegratedCableRate(side, portName, portRate string, supported []string, cableRate string, res *MediaValidationResult) {
	rates := nonemptyRates(supported)
	if len(rates) == 0 && strings.TrimSpace(portRate) != "" {
		rates = []string{strings.TrimSpace(portRate)}
	}
	if len(rates) == 0 {
		return // Unknown port capability cannot prove a mismatch.
	}
	for _, rate := range rates {
		if strings.EqualFold(rate, cableRate) {
			return
		}
	}
	res.Errors = append(res.Errors, fmt.Sprintf("%s接口 [%s (支持 %s)] 不支持 %s 速率线缆", side, portName, strings.Join(rates, "/"), cableRate))
}

func checkIntegratedCableConnector(sideLabel, portName, portConn, cableForm string, res *MediaValidationResult) {
	if portConn == "" || cableForm == "" {
		return
	}
	pFam, pRank := connectorFamilyAndRank(portConn)
	cFam, cRank := connectorFamilyAndRank(cableForm)
	if pFam == "" || cFam == "" {
		return
	}
	if pFam != cFam {
		res.Errors = append(res.Errors, fmt.Sprintf("%s接口 [%s (%s)] 与线缆封装 [%s] 不兼容", sideLabel, portName, portConn, cableForm))
		return
	}
	if cRank > pRank {
		res.Errors = append(res.Errors, fmt.Sprintf("%s接口 [%s (%s)] 无法插入更高代封装线缆 [%s]", sideLabel, portName, portConn, cableForm))
		return
	}
	if cRank < pRank {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s接口 [%s (%s)] 使用向下兼容线缆 [%s]（合法降速）", sideLabel, portName, portConn, cableForm))
	}
}

func isOpticFormCompatibleWithPort(portConn, opticConn string) bool {
	if strings.EqualFold(portConn, opticConn) {
		return true
	}
	if strings.Contains(strings.ToUpper(portConn), "SFP") && strings.Contains(strings.ToUpper(opticConn), "SFP") {
		pFam, pRank := connectorFamilyAndRank(portConn)
		oFam, oRank := connectorFamilyAndRank(opticConn)
		return pFam != "" && pFam == oFam && oRank <= pRank
	}
	return false
}

func connectorFamilyAndRank(conn string) (string, int) {
	u := strings.ToUpper(strings.TrimSpace(conn))
	switch {
	case strings.Contains(u, "OSFP800"):
		return "OSFP", 800
	case strings.Contains(u, "QSFP-DD"):
		return "QSFP", 400
	case strings.Contains(u, "QSFP112"):
		return "QSFP", 400
	case strings.Contains(u, "QSFP56"):
		return "QSFP", 200
	case strings.Contains(u, "QSFP28"):
		return "QSFP", 100
	case strings.Contains(u, "QSFP+"):
		return "QSFP", 40
	case strings.Contains(u, "DSFP"):
		return "SFP", 100
	case strings.Contains(u, "SFP56"):
		return "SFP", 50
	case strings.Contains(u, "SFP28"):
		return "SFP", 25
	case strings.Contains(u, "SFP+"):
		return "SFP", 10
	case strings.Contains(u, "ESFP") || u == "SFP" || strings.Contains(u, "RJ45/SFP"):
		return "SFP", 1
	case strings.Contains(u, "CFP2"):
		return "CFP2", 160
	default:
		return "", 0
	}
}

func extractConnectorFormFromLabel(label string) string {
	u := strings.ToUpper(label)
	for _, token := range []string{"OSFP800", "QSFP-DD", "QSFP112", "QSFP56", "QSFP28", "QSFP+", "DSFP", "SFP56", "SFP28", "SFP+"} {
		if strings.Contains(u, token) {
			return token
		}
	}
	return ""
}

func supportsRJ45Connector(conn string) bool {
	u := strings.ToUpper(strings.TrimSpace(conn))
	return u == "RJ45" || strings.Contains(u, "RJ45")
}

func lookupOpticDict(m map[string]model.OpticModuleDict, raw string) (model.OpticModuleDict, bool) {
	if len(m) == 0 || strings.TrimSpace(raw) == "" {
		return model.OpticModuleDict{}, false
	}
	clean := strings.TrimSpace(raw)
	if v, ok := m[clean]; ok {
		return v, true
	}
	lower := strings.ToLower(clean)
	for k, v := range m {
		if strings.ToLower(k) == lower {
			return v, true
		}
	}
	// Match prefix before parenthetical notes, e.g. "100G-QSFP28-SR4" -> "100G-QSFP28-SR4 (MPO多模)".
	// Several dict entries may share the same base (e.g. "10G-SFP+-LR (单模10km)" vs
	// "10G-SFP+-LR (兼容10G单模)"): resolve deterministically (smallest full key) so the
	// same input always maps to the same entry across calls - otherwise validation errors
	// recorded in remarks can drift between creation and health-check time.
	baseIn := strings.ToLower(strings.TrimSpace(strings.Split(clean, "(")[0]))
	var bestKey string
	var bestVal model.OpticModuleDict
	found := false
	for k, v := range m {
		baseK := strings.ToLower(strings.TrimSpace(strings.Split(k, "(")[0]))
		if baseK == "" || baseK != baseIn {
			continue
		}
		if !found || strings.ToLower(k) < bestKey {
			bestKey, bestVal, found = strings.ToLower(k), v, true
		}
	}
	if found {
		return bestVal, true
	}
	return model.OpticModuleDict{}, false
}

func lookupFiberDict(m map[string]model.FiberTypeDict, raw string) (model.FiberTypeDict, bool) {
	if len(m) == 0 || strings.TrimSpace(raw) == "" {
		return model.FiberTypeDict{}, false
	}
	clean := strings.TrimSpace(raw)
	if v, ok := m[clean]; ok {
		return v, true
	}
	lower := strings.ToLower(clean)
	for k, v := range m {
		if strings.ToLower(k) == lower {
			return v, true
		}
	}
	return model.FiberTypeDict{}, false
}

// RecommendLinkMediaPair picks a compatible (srcOptic, dstOptic, fiberType) pair using the B1 dictionaries.
func RecommendLinkMediaPair(
	partCat, rate, srcConn, dstConn string,
	isCrossRoom bool,
	srcSpec, dstSpec model.InterfaceTypeDict,
	opticMap map[string]model.OpticModuleDict,
	fiberMap map[string]model.FiberTypeDict,
) (srcOptic, dstOptic, fiber string) {
	pickOpticsFromSpec := func(sp model.InterfaceTypeDict, desiredCat, r string) []string {
		var exact []string
		for _, opt := range sp.AllowedParts {
			if opt.PartCategory != desiredCat {
				continue
			}
			for _, m := range opt.OpticModels {
				if r == "" || opt.Rate == "" || strings.EqualFold(opt.Rate, r) {
					exact = append(exact, m)
				}
			}
		}
		return exact
	}

	pickCablesFromSpec := func(sp model.InterfaceTypeDict, desiredCat, r string) []string {
		var exact []string
		for _, opt := range sp.AllowedParts {
			if opt.PartCategory != desiredCat {
				continue
			}
			for _, c := range opt.CableTypes {
				if r == "" || opt.Rate == "" || strings.EqualFold(opt.Rate, r) {
					exact = append(exact, c)
				}
			}
		}
		return exact
	}

	switch partCat {
	case "optic_fiber":
		srcCands := pickOpticsFromSpec(srcSpec, "optic_fiber", rate)
		dstCands := pickOpticsFromSpec(dstSpec, "optic_fiber", rate)
		cableCands := pickCablesFromSpec(srcSpec, "optic_fiber", rate)
		cableCands = append(cableCands, pickCablesFromSpec(dstSpec, "optic_fiber", rate)...)

		if len(srcCands) == 0 {
			srcCands = []string{fallbackOpticByRate(rate, isCrossRoom)}
		}
		if len(dstCands) == 0 {
			dstCands = []string{fallbackOpticByRate(rate, isCrossRoom)}
		}
		if len(cableCands) == 0 {
			cableCands = []string{fallbackCableByCategory(partCat, rate, srcConn, isCrossRoom)}
		}

		// Score and select a valid compatible (optic, fiber) pair
		scoreOptic := func(om model.OpticModuleDict) int {
			sc := 0
			if isCrossRoom && om.FiberMode == "SM" {
				sc += 100
			} else if !isCrossRoom && om.FiberMode == "MM" {
				sc += 50
			}
			if rate != "" && strings.EqualFold(om.Rate, rate) {
				sc += 20
			}
			return sc
		}

		bestScore := -1
		for _, sName := range srcCands {
			sOm, okS := lookupOpticDict(opticMap, sName)
			for _, dName := range dstCands {
				dOm, okD := lookupOpticDict(opticMap, dName)
				if okS && okD && sOm.InteropGroup != dOm.InteropGroup {
					continue
				}
				// Prefer identical model names when possible
				sameModelBonus := 0
				if sName == dName {
					sameModelBonus = 10
				}
				for _, fName := range cableCands {
					validation := ValidateLinkMedia(LinkMediaContext{PartCategory: partCat, SrcOpticType: sName, DstOpticType: dName, FiberType: fName, SrcConnector: srcConn, DstConnector: dstConn, SrcPortRate: rate, DstPortRate: rate, SrcSupportedRates: nonemptyRates([]string{rate}), DstSupportedRates: nonemptyRates([]string{rate})}, opticMap, fiberMap)
					if len(validation.Errors) > 0 {
						continue
					}
					ft, okF := lookupFiberDict(fiberMap, fName)
					if okS && okF {
						var tmp MediaValidationResult
						checkOpticFiberCompatibility("", sOm, ft, &tmp)
						if len(tmp.Errors) > 0 {
							continue
						}
					}
					sc := sameModelBonus
					if okS {
						sc += scoreOptic(sOm)
					}
					if sc > bestScore {
						bestScore = sc
						srcOptic = sName
						dstOptic = dName
						fiber = fName
					}
				}
			}
		}
		if srcOptic == "" {
			srcOptic = fallbackOpticByRate(rate, isCrossRoom)
			dstOptic = srcOptic
		}
		if fiber == "" {
			if om, ok := lookupOpticDict(opticMap, srcOptic); ok {
				keys := make([]string, 0, len(fiberMap))
				for key := range fiberMap {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					ft := fiberMap[key]
					var tmp MediaValidationResult
					checkOpticFiberCompatibility("", om, ft, &tmp)
					if len(tmp.Errors) == 0 {
						fiber = ft.Name
						break
					}
				}
			}
			if fiber == "" {
				fiber = fallbackCableByCategory(partCat, rate, srcConn, isCrossRoom)
			}
		}

	case "copper_module":
		if isOpticalConnector(srcConn) {
			cands := pickOpticsFromSpec(srcSpec, "copper_module", rate)
			if len(cands) > 0 {
				srcOptic = cands[0]
			} else {
				srcOptic = "GE-SFP-Copper-RJ45 (千兆光电模块)"
			}
		}
		if isOpticalConnector(dstConn) {
			cands := pickOpticsFromSpec(dstSpec, "copper_module", rate)
			if len(cands) > 0 {
				dstOptic = cands[0]
			} else {
				dstOptic = "GE-SFP-Copper-RJ45 (千兆光电模块)"
			}
		}
		cables := pickCablesFromSpec(srcSpec, "copper_module", rate)
		if len(cables) == 0 {
			cables = pickCablesFromSpec(dstSpec, "copper_module", rate)
		}
		if len(cables) > 0 {
			fiber = cables[0]
		} else {
			fiber = fallbackCableByCategory(partCat, rate, srcConn, isCrossRoom)
		}

	default:
		cables := pickCablesFromSpec(srcSpec, partCat, rate)
		if len(cables) == 0 {
			cables = pickCablesFromSpec(dstSpec, partCat, rate)
		}
		// Pick cable compatible with BOTH endpoints
		for _, cName := range cables {
			cForm := extractConnectorFormFromLabel(cName)
			tmp := ValidateLinkMedia(LinkMediaContext{PartCategory: partCat, FiberType: cName, SrcConnector: srcConn, DstConnector: dstConn, SrcPortRate: rate, DstPortRate: rate, SrcSupportedRates: nonemptyRates([]string{rate}), DstSupportedRates: nonemptyRates([]string{rate})}, opticMap, fiberMap)
			if cForm != "" {
				checkIntegratedCableConnector("", "", srcConn, cForm, &tmp)
				checkIntegratedCableConnector("", "", dstConn, cForm, &tmp)
			}
			if len(tmp.Errors) == 0 {
				fiber = cName
				break
			}
		}
		if fiber == "" {
			fiber = fallbackCableByCategory(partCat, rate, srcConn, isCrossRoom)
		}
	}
	valid := func(src, dst, cable string) bool {
		res := ValidateLinkMedia(LinkMediaContext{PartCategory: partCat, SrcOpticType: src, DstOpticType: dst, FiberType: cable, SrcConnector: srcConn, DstConnector: dstConn, SrcPortRate: rate, DstPortRate: rate, SrcSupportedRates: nonemptyRates([]string{rate}), DstSupportedRates: nonemptyRates([]string{rate})}, opticMap, fiberMap)
		return len(res.Errors) == 0
	}
	if !valid(srcOptic, dstOptic, fiber) {
		// A generic fallback may assume a different connector generation/rate.
		// Prefer a known compatible finished cable instead of returning that mismatch.
		mode := map[string]string{"dac": "DAC", "aoc": "AOC", "stack_cable": "Stack"}[partCat]
		if mode != "" {
			var keys []string
			for key, spec := range fiberMap {
				if strings.EqualFold(spec.FiberMode, mode) {
					keys = append(keys, key)
				}
			}
			sort.Strings(keys)
			for _, key := range keys {
				if valid("", "", key) {
					return "", "", key
				}
			}
		}
		return "", "", ""
	}
	return
}
