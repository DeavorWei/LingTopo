package service

import (
	"strings"

	"lingtopo/internal/filter"
	"lingtopo/internal/model"
)

func deviceKeywordFields(d model.ProjectDevice, field filter.KeywordField) []string {
	switch field {
	case filter.KeywordFieldAll:
		return DeviceKeywordFields(d)
	case "hostname":
		return []string{d.Hostname}
	case "mgmt_ip":
		return []string{d.MgmtIP}
	case "model":
		return []string{d.Model}
	case "serial_no":
		return []string{d.SerialNo}
	case "region":
		return []string{d.Region}
	case "room":
		return []string{d.Room}
	case "cabinet":
		return []string{d.Cabinet}
	case "role":
		return []string{d.Role}
	case "tier":
		return []string{d.Tier}
	case "tags":
		return d.Tags
	}
	return nil
}

func linkKeywordFields(l model.ProjectLink, field filter.KeywordField) []string {
	switch field {
	case filter.KeywordFieldAll:
		return LinkKeywordFields(l)
	case "src_hostname":
		return []string{l.SrcHostname}
	case "dst_hostname":
		return []string{l.DstHostname}
	case "src_port_name":
		return []string{l.SrcPortName}
	case "dst_port_name":
		return []string{l.DstPortName}
	case "src_room":
		return []string{l.SrcRoom}
	case "dst_room":
		return []string{l.DstRoom}
	case "src_optic_type":
		return []string{l.SrcOpticType}
	case "dst_optic_type":
		return []string{l.DstOpticType}
	case "link_usage":
		return []string{l.LinkUsage}
	case "link_group":
		return []string{l.LinkGroup}
	}
	return nil
}

func oobKeywordFields(d model.ProjectDevice, field filter.KeywordField) []string {
	switch field {
	case filter.KeywordFieldAll:
		return OOBKeywordFields(d)
	case "hostname":
		return []string{d.Hostname}
	case "mgmt_ip":
		return []string{d.MgmtIP}
	case "room":
		return []string{d.Room}
	}
	return nil
}

// portKeywordEndpoint retains raw link identities so self-links and invalid occupied references
// have the same peer semantics as the SQL CASE expressions below.
type portKeywordEndpoint struct {
	interfaceID, deviceID, interfaceDeviceID string
	hostname, portName                       string
}

func portKeywordPeer(row model.ProjectInterfaceRow, src, dst portKeywordEndpoint) portKeywordEndpoint {
	valid := func(endpoint portKeywordEndpoint) bool {
		return endpoint.interfaceID != "" && endpoint.deviceID != "" && endpoint.interfaceDeviceID == endpoint.deviceID
	}
	if !valid(src) || !valid(dst) {
		return portKeywordEndpoint{}
	}
	if row.ID == src.interfaceID && row.DeviceID == src.deviceID {
		return dst
	}
	if row.ID == dst.interfaceID && row.DeviceID == dst.deviceID {
		return src
	}
	return portKeywordEndpoint{}
}

func portKeywordFields(row model.ProjectInterfaceRow, src, dst, peer portKeywordEndpoint, field filter.KeywordField) []string {
	switch field {
	case filter.KeywordFieldAll:
		return PortKeywordFields(row, src.hostname, dst.hostname, src.portName, dst.portName)
	case "hostname":
		return []string{row.Hostname}
	case "device_model":
		return []string{row.DeviceModel}
	case "room":
		return []string{row.Room}
	case "port_name":
		return []string{row.PortName}
	case "port_rate":
		return []string{row.PortRate}
	case "connector":
		return []string{row.Connector}
	case "peer_hostname":
		return []string{peer.hostname}
	case "peer_port_name":
		return []string{peer.portName}
	}
	return nil
}

const (
	portPeerFromSrcSQL  = "i.id = l.src_interface_id AND src_i.device_id = d.id AND src_d.id = d.id AND dst_i.device_id = dst_d.id"
	portPeerFromDstSQL  = "i.id = l.dst_interface_id AND dst_i.device_id = d.id AND dst_d.id = d.id AND src_i.device_id = src_d.id"
	portPeerHostnameSQL = "CASE WHEN " + portPeerFromSrcSQL + " THEN dst_d.hostname WHEN " + portPeerFromDstSQL + " THEN src_d.hostname ELSE '' END"
	portPeerPortNameSQL = "CASE WHEN " + portPeerFromSrcSQL + " THEN dst_i.port_name WHEN " + portPeerFromDstSQL + " THEN src_i.port_name ELSE '' END"
	portPeerDeviceIDSQL = "CASE WHEN " + portPeerFromSrcSQL + " THEN dst_d.id WHEN " + portPeerFromDstSQL + " THEN src_d.id ELSE '' END"
	portPeerSummarySQL  = "CASE WHEN " + portPeerFromSrcSQL + " THEN COALESCE(dst_d.hostname, '') || ' (' || COALESCE(dst_i.port_name, '') || ')' WHEN " + portPeerFromDstSQL + " THEN COALESCE(src_d.hostname, '') || ' (' || COALESCE(src_i.port_name, '') || ')' ELSE '' END"
)

// projectInterfaceKeywordSQL uses only fixed expressions, never a client-provided column name.
// The caller shares the resulting condition and bound values between COUNT and data queries.
func projectInterfaceKeywordSQL(flt model.ProjectInterfacesFilter) (string, []any, error) {
	field, err := filter.NormalizeKeywordField("ports", flt.KeywordField)
	if err != nil {
		return "", nil, err
	}
	kw := strings.ToLower(strings.TrimSpace(flt.Keyword))
	if kw == "" {
		return "", nil, nil
	}
	var columns []string
	switch field {
	case filter.KeywordFieldAll:
		columns = []string{"d.hostname", "d.model", "d.room", "i.port_name", "i.port_rate", "i.connector", "COALESCE(src_d.hostname, '')", "COALESCE(dst_d.hostname, '')", "COALESCE(src_i.port_name, '')", "COALESCE(dst_i.port_name, '')"}
	case "hostname":
		columns = []string{"d.hostname"}
	case "device_model":
		columns = []string{"d.model"}
	case "room":
		columns = []string{"d.room"}
	case "port_name":
		columns = []string{"i.port_name"}
	case "port_rate":
		columns = []string{"i.port_rate"}
	case "connector":
		columns = []string{"i.connector"}
	case "peer_hostname":
		columns = []string{portPeerHostnameSQL}
	case "peer_port_name":
		columns = []string{portPeerPortNameSQL}
	}
	conditions := make([]string, 0, len(columns))
	args := make([]any, 0, len(columns))
	// Text searches preserve the legacy SQL LIKE percent/underscore wildcards.
	for _, column := range columns {
		condition := "LOWER(" + column + ") LIKE ?"
		if field == "peer_hostname" || field == "peer_port_name" {
			// A LIKE wildcard must not make missing peers or empty peer values match.
			condition = "(" + column + ") != '' AND " + condition
		}
		conditions = append(conditions, "("+condition+")")
		args = append(args, "%"+kw+"%")
	}
	return "(" + strings.Join(conditions, " OR ") + ")", args, nil
}
