package model

// DefaultVRFId is the immutable built-in global routing table VRF ID.
const DefaultVRFId = "vrf_default"

// VLANRangeRule defines a project-level VLAN ID range convention.
type VLANRangeRule struct {
	Name    string `json:"name"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Purpose string `json:"purpose"`
	Color   string `json:"color,omitempty"`
}

// ProjectVRF represents an isolated L3 routing domain (default is global routing table).
type ProjectVRF struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	RD          string   `json:"rd"`
	RTImport    string   `json:"rt_import"`
	RTExport    string   `json:"rt_export"`
	Color       string   `json:"color"`
	IsDefault   bool     `json:"is_default"`
	Remark      string   `json:"remark"`
	DeviceIDs   []string `json:"device_ids"`
	DeviceCount int      `json:"device_count"`
	VLANCount   int      `json:"vlan_count"`
	PrefixCount int      `json:"prefix_count"`
	IPCount     int      `json:"ip_count"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
}

// ProjectVLAN represents a L2 broadcast domain entry.
type ProjectVLAN struct {
	ID            string   `json:"id"`
	VLANDomain    string   `json:"vlan_domain"`
	VLANID        int      `json:"vlan_id"`
	Name          string   `json:"name"`
	DisplayName   string   `json:"display_name"`
	Purpose       string   `json:"purpose"` // service | mgmt | interconnect | storage | dmz | voice_iot | native | reserved
	VRFId         string   `json:"vrf_id"`
	VRFName       string   `json:"vrf_name,omitempty"`
	VRFColor      string   `json:"vrf_color,omitempty"`
	IsL2Only      bool     `json:"is_l2_only"`
	Status        string   `json:"status"` // active | reserved | deprecated
	Color         string   `json:"color"`
	Tags          []string `json:"tags"`
	Remark        string   `json:"remark"`
	PrefixCount   int      `json:"prefix_count"`
	PrimaryCIDR   string   `json:"primary_cidr,omitempty"`
	GatewayIP     string   `json:"gateway_ip,omitempty"`
	GatewayMode   string   `json:"gateway_mode,omitempty"`
	DeviceCount   int      `json:"device_count"`
	LinkCount     int      `json:"link_count"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

// BatchCreateVLANRequest creates a sequence of VLANs, optionally allocating subnets and VLANIF gateways.
type BatchCreateVLANRequest struct {
	VLANDomain      string `json:"vlan_domain"`
	StartID         int    `json:"start_id"`
	EndID           int    `json:"end_id"`
	Step            int    `json:"step"`
	NameTemplate    string `json:"name_template"`    // e.g. "VLAN_{id}"
	DisplayTemplate string `json:"display_template"` // e.g. "业务VLAN {id}"
	Purpose         string `json:"purpose"`
	VRFId           string `json:"vrf_id"`
	IsL2Only        bool   `json:"is_l2_only"`
	Status          string `json:"status"`
	Remark          string `json:"remark"`
	// Optional auto-subnetting from an existing container prefix
	ParentPrefixID   string `json:"parent_prefix_id,omitempty"`
	SubnetPrefixLen  int    `json:"subnet_prefix_len,omitempty"` // default 24
	GatewayPolicy    string `json:"gateway_policy,omitempty"`    // first | last
}

// BatchCreateVLANResult summarizes batch VLAN creation.
type BatchCreateVLANResult struct {
	CreatedVLANs    int           `json:"created_vlans"`
	SkippedVLANs    int           `json:"skipped_vlans"`
	CreatedPrefixes int           `json:"created_prefixes"`
	VLANs           []ProjectVLAN `json:"vlans"`
}

// VLANTraceLink represents one link's status during L2 VLAN path tracing.
type VLANTraceLink struct {
	LinkID     string `json:"link_id"`
	SrcDevID   string `json:"src_device_id"`
	DstDevID   string `json:"dst_device_id"`
	SrcMode    string `json:"src_mode"`
	DstMode    string `json:"dst_mode"`
	SrcAllows  bool   `json:"src_allows"`
	DstAllows  bool   `json:"dst_allows"`
	Status     string `json:"status"` // carry | fault_mismatch | fault_missing_src | fault_missing_dst | ha_carry
	Reason     string `json:"reason,omitempty"`
}

// VLANTraceGateway represents a L3 gateway terminating a VLAN.
type VLANTraceGateway struct {
	DeviceID       string `json:"device_id"`
	Hostname       string `json:"hostname"`
	L3InterfaceID  string `json:"l3_interface_id"`
	IfName         string `json:"if_name"`
	IPAddr         string `json:"ip_addr"`
	PrefixLen      int    `json:"prefix_len"`
	GatewayMode    string `json:"gateway_mode"` // single | vrrp | hsrp | anycast
	MemberRole     string `json:"member_role,omitempty"`
	VirtualIP      string `json:"virtual_ip,omitempty"`
	VRFId          string `json:"vrf_id"`
}

// VLANTraceResult summarizes BFS connectivity & fault diagnosis for one VLAN.
type VLANTraceResult struct {
	VLANRefID       string             `json:"vlan_ref_id"`
	VLANDomain      string             `json:"vlan_domain"`
	VLANID          int                `json:"vlan_id"`
	VLANName        string             `json:"vlan_name"`
	VLANColor       string             `json:"vlan_color"`
	DeviceIDs       []string           `json:"device_ids"`
	CarryingLinks   []VLANTraceLink    `json:"carrying_links"`
	FaultLinks      []VLANTraceLink    `json:"fault_links"`
	Gateways        []VLANTraceGateway `json:"gateways"`
	IslandCount     int                `json:"island_count"`
	Islands         [][]string         `json:"islands"`
}

// FreePrefixGap represents an unallocated contiguous CIDR gap inside a container prefix.
type FreePrefixGap struct {
	CIDR      string `json:"cidr"`
	PrefixLen int    `json:"prefix_len"`
	Size      int64  `json:"size"`
	MaxSub24  int64  `json:"max_sub_24"`
}

// ProjectIPPrefix represents a CIDR node in the hierarchical IPAM tree.
type ProjectIPPrefix struct {
	ID             string            `json:"id"`
	VRFId          string            `json:"vrf_id"`
	VRFName        string            `json:"vrf_name,omitempty"`
	VRFColor       string            `json:"vrf_color,omitempty"`
	ParentID       *string           `json:"parent_id"`
	CIDR           string            `json:"cidr"`
	IPVersion      int               `json:"ip_version"`
	PrefixLen      int               `json:"prefix_len"`
	NodeType       string            `json:"node_type"` // container | subnet | p2p_pool | loopback_pool | mgmt_pool
	Status         string            `json:"status"`    // active | reserved | deprecated
	Name           string            `json:"name"`
	VLANRefID      *string           `json:"vlan_id"`
	VLANNumber     int               `json:"vlan_number,omitempty"`
	VLANName       string            `json:"vlan_name,omitempty"`
	GatewayIP      string            `json:"gateway_ip"`
	GatewayMode    string            `json:"gateway_mode"` // single | vrrp | anycast | none
	DHCPMode       string            `json:"dhcp_mode"`    // none | local_pool | relay
	DHCPRange      string            `json:"dhcp_range"`
	Region         string            `json:"region"`
	Room           string            `json:"room"`
	Remark         string            `json:"remark"`
	UsableHosts    int64             `json:"usable_hosts"`
	AllocatedCount int               `json:"allocated_count"`
	Utilization    float64           `json:"utilization"`
	ChildCount     int               `json:"child_count"`
	FreeGaps       []FreePrefixGap   `json:"free_gaps,omitempty"`
	Children       []ProjectIPPrefix `json:"children,omitempty"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

// PrefixSplitDemandItem defines one host-count demand block for VLSM splitting.
type PrefixSplitDemandItem struct {
	Name        string `json:"name"`
	NeededHosts int    `json:"needed_hosts"`
	NodeType    string `json:"node_type"` // subnet | p2p_pool | loopback_pool | mgmt_pool | container
}

// PrefixSplitRequest requests either equal-size splitting or VLSM host-demand splitting.
type PrefixSplitRequest struct {
	Mode            string                  `json:"mode"` // equal | vlsm
	TargetPrefixLen int                     `json:"target_prefix_len,omitempty"`
	Demands         []PrefixSplitDemandItem `json:"demands,omitempty"`
	NamePrefix      string                  `json:"name_prefix,omitempty"`
}

// PrefixSplitPlanItem is one planned child CIDR generated by PreviewSplitPrefix.
type PrefixSplitPlanItem struct {
	CIDR        string `json:"cidr"`
	PrefixLen   int    `json:"prefix_len"`
	Name        string `json:"name"`
	NodeType    string `json:"node_type"`
	UsableHosts int64  `json:"usable_hosts"`
	NeededHosts int    `json:"needed_hosts,omitempty"`
}

// PrefixSplitPreview previews VLSM split results before committing.
type PrefixSplitPreview struct {
	ParentID   string                `json:"parent_id"`
	ParentCIDR string                `json:"parent_cidr"`
	Items      []PrefixSplitPlanItem `json:"items"`
	Remaining  []FreePrefixGap       `json:"remaining"`
}

// PrefixMergeRequest merges contiguous empty leaf subnets into their exact parent CIDR.
type PrefixMergeRequest struct {
	PrefixIDs []string `json:"prefix_ids"`
}

// ProjectIPAddress represents an allocated or reserved IP entry inside a VRF.
type ProjectIPAddress struct {
	ID             string  `json:"id"`
	VRFId          string  `json:"vrf_id"`
	VRFName        string  `json:"vrf_name,omitempty"`
	PrefixID       *string `json:"prefix_id"`
	PrefixCIDR     string  `json:"prefix_cidr,omitempty"`
	IPAddr         string  `json:"ip_addr"`
	PrefixLen      int     `json:"prefix_len"`
	IPVersion      int     `json:"ip_version"`
	Role           string  `json:"role"`   // host | gateway | vip_vrrp | anycast_gw | loopback | mgmt | p2p | reserved
	Status         string  `json:"status"` // active | reserved | dhcp | deprecated
	DeviceID       *string `json:"device_id"`
	Hostname       string  `json:"hostname,omitempty"`
	L3InterfaceID  *string `json:"l3_interface_id"`
	L3IfName       string  `json:"l3_if_name,omitempty"`
	GatewayGroupID *string `json:"gateway_group_id"`
	OwnerLabel     string  `json:"owner_label"`
	IsSecondary    bool    `json:"is_secondary"`
	Remark         string  `json:"remark"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// AllocateNextIPRequest allocates the next free IP (or P2P pair) from a prefix pool.
type AllocateNextIPRequest struct {
	PrefixID    string `json:"prefix_id"`
	Mode        string `json:"mode"` // single | p2p_30 | p2p_31
	Role        string `json:"role"`
	Status      string `json:"status"`
	DeviceID    string `json:"device_id,omitempty"`
	OwnerLabel  string `json:"owner_label,omitempty"`
	Remark      string `json:"remark,omitempty"`
	GatewayPolicy string `json:"gateway_policy,omitempty"`
}

// AllocateNextIPResult returns newly allocated IP record(s) and optional P2P subnet.
type AllocateNextIPResult struct {
	AllocatedPrefix *ProjectIPPrefix   `json:"allocated_prefix,omitempty"`
	Addresses       []ProjectIPAddress `json:"addresses"`
}

// DeviceLAG represents a logical link aggregation group (Eth-Trunk / Bond / Port-Channel).
type DeviceLAG struct {
	ID            string   `json:"id"`
	DeviceID      string   `json:"device_id"`
	Hostname      string   `json:"hostname,omitempty"`
	LAGName       string   `json:"lag_name"`
	LAGMode       string   `json:"lag_mode"` // lacp_static | manual | lacp_dynamic
	MLAGID        *int     `json:"mlag_id"`
	Description   string   `json:"description"`
	Remark        string   `json:"remark"`
	MemberPorts   []string `json:"member_ports"`
	MemberCount   int      `json:"member_count"`
	Config        *DevicePortL2L3Config `json:"config,omitempty"`
}

// DevicePortL2L3Config represents L2/L3 configuration attached to a physical interface or LAG.
type DevicePortL2L3Config struct {
	ID                string `json:"id"`
	DeviceID          string `json:"device_id"`
	Hostname          string `json:"hostname,omitempty"`
	TargetType        string `json:"target_type"` // interface | lag
	TargetID          string `json:"target_id"`
	TargetName        string `json:"target_name,omitempty"`
	PortMode          string `json:"port_mode"` // unconfigured | l2_access | l2_trunk | l2_hybrid | l3_routed | l3_subif_parent | peer_link | dad | stack | oob_mgmt
	PVIDVLANID        *int   `json:"pvid_vlan_id"`
	VLANDomain        string `json:"vlan_domain"`
	AllowedVLANsExpr  string `json:"allowed_vlans_expr"`
	UntaggedVLANsExpr string `json:"untagged_vlans_expr"`
	TaggedVLANsExpr   string `json:"tagged_vlans_expr"`
	STPEdge           bool   `json:"stp_edge"`
	MTU               *int   `json:"mtu"`
	Description       string `json:"description"`
	UpdatedAt         string `json:"updated_at"`
}

// DeviceL3Interface represents a logical L3 interface (VLANIF, LoopBack, routed port/LAG, sub-interface, MEth).
type DeviceL3Interface struct {
	ID                  string             `json:"id"`
	DeviceID            string             `json:"device_id"`
	Hostname            string             `json:"hostname,omitempty"`
	IfType              string             `json:"if_type"` // vlanif | routed_port | routed_lag | sub_interface | loopback | mgmt
	IfName              string             `json:"if_name"`
	VRFId               string             `json:"vrf_id"`
	VRFName             string             `json:"vrf_name,omitempty"`
	VRFColor            string             `json:"vrf_color,omitempty"`
	VLANRefID           *string            `json:"vlan_ref_id"`
	VLANNumber          int                `json:"vlan_number,omitempty"`
	Dot1QVLANID         *int               `json:"dot1q_vlan_id"`
	PhysicalInterfaceID *string            `json:"physical_interface_id"`
	PhysicalPortName    string             `json:"physical_port_name,omitempty"`
	LAGID               *string            `json:"lag_id"`
	LAGName             string             `json:"lag_name,omitempty"`
	Purpose             string             `json:"purpose"`
	MTU                 *int               `json:"mtu"`
	Description         string             `json:"description"`
	IPAddresses         []ProjectIPAddress `json:"ip_addresses"`
	CreatedAt           string             `json:"created_at"`
	UpdatedAt           string             `json:"updated_at"`
}

// BatchLoopbackRequest creates LoopBack0 /32 interfaces for selected devices from a loopback pool.
type BatchLoopbackRequest struct {
	PrefixID  string   `json:"prefix_id"`
	DeviceIDs []string `json:"device_ids"`
	IfName    string   `json:"if_name"` // default "LoopBack0"
	Purpose   string   `json:"purpose"` // default "router_id"
}

// GatewayGroupMember represents a device interface participating in VRRP/HSRP/Anycast.
type GatewayGroupMember struct {
	GroupID       string `json:"group_id"`
	DeviceID      string `json:"device_id"`
	Hostname      string `json:"hostname,omitempty"`
	L3InterfaceID string `json:"l3_interface_id"`
	IfName        string `json:"if_name,omitempty"`
	MemberRole    string `json:"member_role"` // master | backup | active_active
	Priority      *int   `json:"priority"`
	Preempt       bool   `json:"preempt"`
	IPAddr        string `json:"ip_addr,omitempty"`
}

// GatewayGroup represents a VRRP / HSRP / M-LAG Anycast gateway group.
type GatewayGroup struct {
	ID         string               `json:"id"`
	VLANRefID  *string              `json:"vlan_ref_id"`
	VLANNumber int                  `json:"vlan_number,omitempty"`
	VLANName   string               `json:"vlan_name,omitempty"`
	PrefixID   *string              `json:"prefix_id"`
	PrefixCIDR string               `json:"prefix_cidr,omitempty"`
	VRFId      string               `json:"vrf_id"`
	VRFName    string               `json:"vrf_name,omitempty"`
	Mode       string               `json:"mode"` // vrrp | hsrp | anycast
	VRID       *int                 `json:"vrid"`
	VirtualIP  string               `json:"virtual_ip"`
	Remark     string               `json:"remark"`
	Members    []GatewayGroupMember `json:"members"`
	CreatedAt  string               `json:"created_at"`
	UpdatedAt  string               `json:"updated_at"`
}

// HADomainMember stores a device role inside an M-LAG or Stack domain.
type HADomainMember struct {
	DeviceID string `json:"device_id"`
	Hostname string `json:"hostname,omitempty"`
	Role     string `json:"role"` // primary | secondary | member
	Priority *int   `json:"priority,omitempty"`
}

// HADomain represents a structured M-LAG / Stack / VRRP-pair high-availability domain.
type HADomain struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	DomainType    string           `json:"domain_type"` // mlag | stack | vrrp_pair
	DomainIDNum   *int             `json:"domain_id_num"`
	Members       []HADomainMember `json:"members"`
	PeerLinkGroup string           `json:"peer_link_group"`
	DADIPInfo     string           `json:"dad_ip_info"`
	VirtualMAC    string           `json:"virtual_mac"`
	Remark        string           `json:"remark"`
}

// QuickLinkL2L3ConfigRequest applies one of 4 bidirectional templates to a physical link.
type QuickLinkL2L3ConfigRequest struct {
	Template         string `json:"template"` // l2_trunk | l2_access | l3_p2p | l3_subif_trunk
	VLANDomain       string `json:"vlan_domain"`
	AllowedVLANsExpr string `json:"allowed_vlans_expr,omitempty"`
	PVIDVLANID       *int   `json:"pvid_vlan_id,omitempty"`
	AccessVLANID     *int   `json:"access_vlan_id,omitempty"`
	AccessSide       string `json:"access_side,omitempty"` // src | dst | both
	AssignPeerIP     bool   `json:"assign_peer_ip,omitempty"`
	VRFId            string `json:"vrf_id,omitempty"`
	P2PPoolID        string `json:"p2p_pool_id,omitempty"`
	P2PCIDR          string `json:"p2p_cidr,omitempty"`
	P2PMaskLen       int    `json:"p2p_mask_len,omitempty"` // 30 or 31
	SrcIP            string `json:"src_ip,omitempty"`
	DstIP            string `json:"dst_ip,omitempty"`
	SubIfSide        string `json:"subif_side,omitempty"` // src | dst
	STPEdge          bool   `json:"stp_edge,omitempty"`
	MTU              *int   `json:"mtu,omitempty"`
}

// QuickLinkL2L3ConfigResult describes what was updated on both ends of the link.
type QuickLinkL2L3ConfigResult struct {
	LinkID         string `json:"link_id"`
	Template       string `json:"template"`
	SrcTarget      string `json:"src_target"`
	DstTarget      string `json:"dst_target"`
	AllocatedCIDR  string `json:"allocated_cidr,omitempty"`
	SrcIP          string `json:"src_ip,omitempty"`
	DstIP          string `json:"dst_ip,omitempty"`
	CreatedSubIfs  int    `json:"created_sub_ifs,omitempty"`
	SummaryMessage string `json:"summary_message"`
}

// BootstrapNetworkRequest controls one-click L2/L3 skeleton initialization from L1 physical topology.
type BootstrapNetworkRequest struct {
	SyncLAGs       bool   `json:"sync_lags"`
	SyncHADomains  bool   `json:"sync_ha_domains"`
	SyncMgmtIPs    bool   `json:"sync_mgmt_ips"`
	LoopbackPoolID string `json:"loopback_pool_id,omitempty"`
	LoopbackTiers  []string `json:"loopback_tiers,omitempty"`
}

// BootstrapNetworkResult summarizes what was initialized from physical topology.
type BootstrapNetworkResult struct {
	CreatedLAGs      int      `json:"created_lags"`
	CreatedHADomains int      `json:"created_ha_domains"`
	CreatedPrefixes  int      `json:"created_prefixes"`
	SyncedMgmtIPs    int      `json:"synced_mgmt_ips"`
	CreatedLoopbacks int      `json:"created_loopbacks"`
	Messages         []string `json:"messages"`
}

// NetworkExcelIssue describes a row-level validation error/warning during VLAN/IPAM Excel import.
type NetworkExcelIssue struct {
	Sheet   string `json:"sheet"`
	RowNo   int    `json:"row_no"`
	Level   string `json:"level"` // error | warning
	Message string `json:"message"`
}

// NetworkExcelImportPreview summarizes parsed VLAN and IP Prefix rows before commit.
type NetworkExcelImportPreview struct {
	CanImport      bool                `json:"can_import"`
	VLANRows       int                 `json:"vlan_rows"`
	PrefixRows     int                 `json:"prefix_rows"`
	Issues         []NetworkExcelIssue `json:"issues"`
	SummaryMessage string              `json:"summary_message"`
}

// NetworkExcelImportResult summarizes committed VLAN/IPAM import counts.
type NetworkExcelImportResult struct {
	CreatedVLANs    int `json:"created_vlans"`
	UpdatedVLANs    int `json:"updated_vlans"`
	CreatedPrefixes int `json:"created_prefixes"`
	UpdatedPrefixes int `json:"updated_prefixes"`
	CreatedVRFs     int `json:"created_vrfs"`
}

// ProjectNetworkSnapshot bundles all L2/L3 planning data for fast single-call workspace loading & export.
type ProjectNetworkSnapshot struct {
	VRFs          []ProjectVRF           `json:"vrfs"`
	VLANs         []ProjectVLAN          `json:"vlans"`
	Prefixes      []ProjectIPPrefix      `json:"prefixes"`
	IPAddresses   []ProjectIPAddress     `json:"ip_addresses"`
	LAGs          []DeviceLAG            `json:"lags"`
	PortConfigs   []DevicePortL2L3Config `json:"port_configs"`
	L3Interfaces  []DeviceL3Interface    `json:"l3_interfaces"`
	GatewayGroups []GatewayGroup         `json:"gateway_groups"`
	HADomains     []HADomain             `json:"ha_domains"`
	HasL2L3Data   bool                   `json:"has_l2l3_data"`
}
