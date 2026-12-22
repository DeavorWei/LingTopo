package model

import (
	"encoding/json"
	"fmt"
)

// ProjectCabinet represents a physical rack definition inside a project's .ltopo DB.
type ProjectCabinet struct {
	ID            string           `json:"id"`
	Region        string           `json:"region"`
	Room          string           `json:"room"`
	Cabinet       string           `json:"cabinet"`
	TotalU        int              `json:"total_u"`
	SortOrder     int              `json:"sort_order"`
	Remark        string           `json:"remark"`
	MaxPowerW     float64          `json:"max_power_w"`
	MaxWeightKg   float64          `json:"max_weight_kg"`
	TotalPowerW   float64          `json:"total_power_w"`
	TotalWeightKg float64          `json:"total_weight_kg"`
	UsedU         int              `json:"used_u"`
	DeviceCount   int              `json:"device_count"`
	HasConflict   bool             `json:"has_conflict"`
	Conflicts     []string         `json:"conflicts"`
	Devices       []RackDeviceSlot `json:"devices"`
}

// CreateCabinetRequest explicitly registers an empty physical cabinet under a normalized (region, room, cabinet) triplet.
type CreateCabinetRequest struct {
	Region      string  `json:"region"`
	Room        string  `json:"room"`
	Cabinet     string  `json:"cabinet"`
	TotalU      int     `json:"total_u"`
	SortOrder   int     `json:"sort_order"`
	Remark      string  `json:"remark"`
	MaxPowerW   float64 `json:"max_power_w"`
	MaxWeightKg float64 `json:"max_weight_kg"`
}

// UpdateCabinetRequest updates cabinet triplet, U-height, capacity thresholds, or remark with shrink protection & cascading relocation.
type UpdateCabinetRequest struct {
	Region      string   `json:"region"`
	Room        string   `json:"room"`
	Cabinet     string   `json:"cabinet"`
	TotalU      int      `json:"total_u"`
	SortOrder   int      `json:"sort_order"`
	Remark      string   `json:"remark"`
	Force       bool     `json:"force"`
	MaxPowerW   *float64 `json:"max_power_w,omitempty"`
	MaxWeightKg *float64 `json:"max_weight_kg,omitempty"`
}

// DeleteCabinetResult reports the outcome of removing a cabinet (with optional device eviction).
type DeleteCabinetResult struct {
	Deleted        bool   `json:"deleted"`
	EvictedDevices int    `json:"evicted_devices"`
	CabinetLabel   string `json:"cabinet_label"`
}

// RackDeviceSlot represents a placed device in a rack elevation diagram.
type RackDeviceSlot struct {
	DeviceID    string  `json:"device_id"`
	Hostname    string  `json:"hostname"`
	Model       string  `json:"model"`
	Category    string  `json:"category"`
	FormFactor  string  `json:"form_factor"`
	Role        string  `json:"role"`
	UStart      int     `json:"u_start"`
	UEnd        int     `json:"u_end"`
	UHeight     int     `json:"u_height"`
	RackSlot    string  `json:"rack_slot"`
	PowerW      float64 `json:"power_w"`
	WeightKg    float64 `json:"weight_kg"`
	MgmtIP      string  `json:"mgmt_ip"`
	HasConflict bool    `json:"has_conflict"`
}

// DeviceChassisCard represents an installed linecard in a chassis switch slot.
type DeviceChassisCard struct {
	ID             string         `json:"id"`
	DeviceID       string         `json:"device_id"`
	SlotNo         string         `json:"slot_no"`
	CardTemplateID string         `json:"card_template_id"`
	CardModel      string         `json:"card_model"`
	PortGroups     []PortGroupDef `json:"port_groups"`
}

// ProjectDevice represents an instantiated device in a project's .ltopo DB.
type ProjectDevice struct {
	Tags                 []string            `json:"tags"`
	ID                   string              `json:"id"`
	Hostname             string              `json:"hostname"`
	TemplateID           string              `json:"template_id"`
	TemplateSnapshotJSON string              `json:"template_snapshot_json,omitempty"`
	Vendor               string              `json:"vendor"`
	Category             string              `json:"category"`
	FormFactor           string              `json:"form_factor"` // fixed | chassis
	Model                string              `json:"model"`
	Role                 string              `json:"role"`
	Tier                 string              `json:"tier"`
	Status               string              `json:"status"` // new | reused | relocated | retired
	SerialNo             string              `json:"serial_no"`
	Region               string              `json:"region"`
	Room                 string              `json:"room"`
	Cabinet              string              `json:"cabinet"`
	UStart               *int                `json:"u_start"`
	UHeight              int                 `json:"u_height"`
	RackSlot             string              `json:"rack_slot"`
	URangeText           string              `json:"u_range_text"`
	PowerW               float64             `json:"power_w"`
	WeightKg             float64             `json:"weight_kg"`
	MgmtIP               string              `json:"mgmt_ip"`
	STPMode              string              `json:"stp_mode"`
	STPRole              string              `json:"stp_role"`
	STPPriority          *int                `json:"stp_priority,omitempty"`
	ChassisReady         bool                `json:"chassis_ready"`
	OnCanvas             bool                `json:"on_canvas"`
	CanvasX              float64             `json:"canvas_x"`
	CanvasY              float64             `json:"canvas_y"`
	CanvasColor          string              `json:"canvas_color"`
	Remark               string              `json:"remark"`
	TotalPorts           int                 `json:"total_ports"`
	UsedPorts            int                 `json:"used_ports"`
	CardsSummary         string              `json:"cards_summary"`
	ChassisCards         []DeviceChassisCard `json:"chassis_cards"`
	LPUSlots             []string            `json:"lpu_slots"`
	UConflict            bool                `json:"u_conflict"`
	UConflictDetail      string              `json:"u_conflict_detail"`
	CreatedAt            string              `json:"created_at"`
	UpdatedAt            string              `json:"updated_at"`
}

// FormatURange formats u_start and u_height into "U40" or "U40-U41".
func FormatURange(uStart *int, uHeight int) string {
	if uStart == nil || *uStart <= 0 {
		return ""
	}
	if uHeight <= 1 {
		return fmt.Sprintf("U%d", *uStart)
	}
	return fmt.Sprintf("U%d-U%d", *uStart, *uStart+uHeight-1)
}

// DeviceInterface represents an expanded physical interface on a ProjectDevice.
type DeviceInterface struct {
	ID                string   `json:"id"`
	DeviceID          string   `json:"device_id"`
	SlotNo            string   `json:"slot_no"`
	InterfaceSpecCode string   `json:"interface_spec_code"`
	PortName          string   `json:"port_name"`
	PortIndex         int      `json:"port_index"`
	Connector         string   `json:"connector"`
	PortRate          string   `json:"port_rate"`
	SupportedRates    []string `json:"supported_rates"`
	PortRole          string   `json:"port_role"`
	OccupiedLinkID    *string  `json:"occupied_link_id"`
	PeerSummary       string   `json:"peer_summary"`
}

// LinkMediaConfirmation is server-created evidence for one complete validation
// snapshot. Request remarks and deserialized client fields never authorize it.
type LinkMediaConfirmation struct {
	Version     int      `json:"version"`
	Fingerprint string   `json:"fingerprint"`
	Errors      []string `json:"errors"`
	ConfirmedAt string   `json:"confirmed_at"`
}

// ProjectLink represents a point-to-point physical connection in project_links.
type ProjectLink struct {
	ID             string   `json:"id"`
	Tags           []string `json:"tags"`
	SrcDeviceID    string   `json:"src_device_id"`
	SrcInterfaceID string   `json:"src_interface_id"`
	DstDeviceID    string   `json:"dst_device_id"`
	DstInterfaceID string   `json:"dst_interface_id"`
	PartCategory   string   `json:"part_category"`
	SrcOpticType   string   `json:"src_optic_type"`
	DstOpticType   string   `json:"dst_optic_type"`
	FiberType      string   `json:"fiber_type"`
	CableLength    *float64 `json:"cable_length"` // Strictly nil by default, NEVER auto-populated!
	LinkGroup      string   `json:"link_group"`
	LinkUsage      string   `json:"link_usage"` // peer-link | dad | stack-link | normal | mgmt | console
	SpaceType      string   `json:"space_type"` // intra_cabinet | cross_cabinet | cross_room | unknown
	IsCrossRoom    string   `json:"is_cross_room"`
	IsCrossCabinet string   `json:"is_cross_cabinet"`
	Remark         string   `json:"remark"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`

	// Enriched real-time SSoT display fields
	SrcHostname       string   `json:"src_hostname"`
	SrcModel          string   `json:"src_model"`
	SrcRegion         string   `json:"src_region"`
	SrcRoom           string   `json:"src_room"`
	SrcCabinet        string   `json:"src_cabinet"`
	SrcUText          string   `json:"src_u_text"`
	SrcPortName       string   `json:"src_port_name"`
	SrcConnector      string   `json:"src_connector"`
	SrcPortRate       string   `json:"src_port_rate"`
	SrcSupportedRates []string `json:"src_supported_rates,omitempty"`

	DstHostname       string   `json:"dst_hostname"`
	DstModel          string   `json:"dst_model"`
	DstRegion         string   `json:"dst_region"`
	DstRoom           string   `json:"dst_room"`
	DstCabinet        string   `json:"dst_cabinet"`
	DstUText          string   `json:"dst_u_text"`
	DstPortName       string   `json:"dst_port_name"`
	DstConnector      string   `json:"dst_connector"`
	DstPortRate       string   `json:"dst_port_rate"`
	DstSupportedRates []string `json:"dst_supported_rates,omitempty"`

	SrcInterfaceSpecCode string                 `json:"src_interface_spec_code"`
	DstInterfaceSpecCode string                 `json:"dst_interface_spec_code"`
	SrcPortRole          string                 `json:"src_port_role"`
	DstPortRole          string                 `json:"dst_port_role"`
	MediaConfirmation    *LinkMediaConfirmation `json:"media_confirmation,omitempty"`
	MediaWarning         string                 `json:"media_warning"`
}

// DevicePositionPatch is used for debounced canvas coordinate persistence.
type DevicePositionPatch struct {
	ID       string  `json:"id"`
	OnCanvas bool    `json:"on_canvas"`
	CanvasX  float64 `json:"canvas_x"`
	CanvasY  float64 `json:"canvas_y"`
	present  map[string]json.RawMessage
}

// UnmarshalJSON preserves omitted visual fields in coordinate patches.
// Struct literals retain their original full-position semantics for Go callers.
func (p *DevicePositionPatch) UnmarshalJSON(data []byte) error {
	type plain DevicePositionPatch
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	*p = DevicePositionPatch(decoded)
	p.present = fields
	return nil
}

func (p DevicePositionPatch) HasField(name string) bool {
	if p.present == nil {
		return true
	}
	_, ok := p.present[name]
	return ok
}

// BatchLengthFilter defines multi-dimensional filter criteria for batch modifying cable_length.
type BatchLengthFilter struct {
	Dimension     string   `json:"dimension"`     // region_pair | room_pair | cabinet_pair | space_type | link_ids
	EndpointA     string   `json:"endpoint_a"`    // Region A, Room A, or "RoomA::CabinetA"
	EndpointB     string   `json:"endpoint_b"`    // Region B, Room B, or "RoomB::CabinetB"
	Bidirectional bool     `json:"bidirectional"` // True matches A<->B in both directions
	RoomScope     string   `json:"room_scope"`    // Optional room filter for cabinet_pair or space_type
	SpaceType     string   `json:"space_type"`    // Optional: intra_cabinet | cross_cabinet | cross_room
	FiberType     string   `json:"fiber_type"`    // Optional cable type filter
	UsageFilter   string   `json:"usage_filter"`  // Optional link_usage filter
	OnlyEmpty     bool     `json:"only_empty"`    // Only update links whose cable_length is currently NULL
	LinkIDs       []string `json:"link_ids"`      // Direct table selection IDs
	TargetLength  *float64 `json:"target_length"` // Target cable length in meters (nil to clear length)
	PreviewToken  string   `json:"preview_token"` // Content digest returned by the latest preview
}

// OpticsBOMItem is an aggregated transceiver item for Sheet 4.
type OpticsBOMItem struct {
	OpticType    string `json:"optic_type"`
	ModuleClass  string `json:"module_class"` // 光模块 | 光电模块
	Rate         string `json:"rate"`
	Connector    string `json:"connector"`
	TotalCount   int    `json:"total_count"`
	RoomsSummary string `json:"rooms_summary"`
}

// OpticsDeviceDetailItem is per-room/device transceiver breakdown for Sheet 4-3.
type OpticsDeviceDetailItem struct {
	Room      string `json:"room"`
	Hostname  string `json:"hostname"`
	Model     string `json:"model"`
	OpticType string `json:"optic_type"`
	Count     int    `json:"count"`
}

// OpticsRoomSummaryItem is per-room transceiver aggregation for Sheet 4-2.
type OpticsRoomSummaryItem struct {
	Room      string `json:"room"`
	OpticType string `json:"optic_type"`
	Count     int    `json:"count"`
}

// CableRoomSummaryItem is per-room cable type aggregation for Sheet 5-2 (cross-room links grouped under "跨机房").
type CableRoomSummaryItem struct {
	Room        string  `json:"room"`
	FiberType   string  `json:"fiber_type"`
	Count       int     `json:"count"`
	TotalMeters float64 `json:"total_meters"`
	HasLength   bool    `json:"has_length"`
}

// CablePurchaseBOMItem is Sheet 5-1 aggregated by cable_type + length + space_type.
type CablePurchaseBOMItem struct {
	FiberType     string   `json:"fiber_type"`
	LengthLabel   string   `json:"length_label"`
	LengthVal     *float64 `json:"length_val"`
	SpaceLabel    string   `json:"space_label"`
	Count         int      `json:"count"`
	TotalMeters   float64  `json:"total_meters"`
	PlannedMeters float64  `json:"planned_meters,omitempty"`
	Rounded       bool     `json:"rounded,omitempty"`
}

// CrossRoomRouteItem is Sheet 5-2 trunk cable summary per undirected room pair.
type CrossRoomRouteItem struct {
	EndpointA    string  `json:"endpoint_a"`
	EndpointB    string  `json:"endpoint_b"`
	FiberType    string  `json:"fiber_type"`
	LengthLabel  string  `json:"length_label"`
	Count        int     `json:"count"`
	TotalMeters  float64 `json:"total_meters"`
	UsageSummary string  `json:"usage_summary"`
}

// CrossCabinetRouteItem is Sheet 5-3 intra-room cross-cabinet summary.
type CrossCabinetRouteItem struct {
	Room        string  `json:"room"`
	CabinetPair string  `json:"cabinet_pair"`
	FiberType   string  `json:"fiber_type"`
	LengthLabel string  `json:"length_label"`
	Count       int     `json:"count"`
	TotalMeters float64 `json:"total_meters"`
}

// DevicePurchaseBOMItem aggregates non-accessory or accessory equipment counts split by deployment status (matches Sheet 7).
type DevicePurchaseBOMItem struct {
	Vendor         string `json:"vendor"`
	Category       string `json:"category"`
	FormFactor     string `json:"form_factor"`
	Model          string `json:"model"`
	UHeight        int    `json:"u_height"`
	TotalCount     int    `json:"total_count"`
	NewCount       int    `json:"new_count"`
	ReusedCount    int    `json:"reused_count"`
	RelocatedCount int    `json:"relocated_count"`
	RetiredCount   int    `json:"retired_count"`
	RoomsSummary   string `json:"rooms_summary"`
}

// LinecardPurchaseBOMItem aggregates modular chassis linecard requirements split by host chassis lifecycle status (matches Sheet 7-2).
type LinecardPurchaseBOMItem struct {
	CardModel         string `json:"card_model"`
	TotalCount        int    `json:"total_count"`
	NewCount          int    `json:"new_count"`
	OldCount          int    `json:"old_count"`
	RetiredCount      int    `json:"retired_count"`
	PlacementsSummary string `json:"placements_summary"`
}

// BOMSummaryResponse bundles all real-time BOM statistics for online BOM Center & LLD export.
type BOMSummaryResponse struct {
	OpticsTotals        []OpticsBOMItem           `json:"optics_totals"`
	OpticsByRoom        []OpticsRoomSummaryItem   `json:"optics_by_room"`
	OpticsByDevice      []OpticsDeviceDetailItem  `json:"optics_by_device"`
	CablePurchase       []CablePurchaseBOMItem    `json:"cable_purchase"`
	CableByRoom         []CableRoomSummaryItem    `json:"cable_by_room"`
	CrossRoomRoutes     []CrossRoomRouteItem      `json:"cross_room_routes"`
	CrossCabinetRoutes  []CrossCabinetRouteItem   `json:"cross_cabinet_routes"`
	DevicePurchase      []DevicePurchaseBOMItem   `json:"device_purchase"`
	AccessoryPurchase   []DevicePurchaseBOMItem   `json:"accessory_purchase"`
	LinecardPurchase    []LinecardPurchaseBOMItem `json:"linecard_purchase"`
	TotalDevicesCount   int                       `json:"total_devices_count"`
	TotalLinecardsCount int                       `json:"total_linecards_count"`
	TotalOpticsCount    int                       `json:"total_optics_count"`
	TotalCablesCount    int                       `json:"total_cables_count"`
	MissingLengthCount  int                       `json:"missing_length_count"`
	MediaWarningCount   int                       `json:"media_warning_count"`
}

// ProjectRoomItem represents a configured server room within a project, optionally bound to a region.
type ProjectRoomItem struct {
	Name   string `json:"name"`
	Region string `json:"region"`
	Remark string `json:"remark"`
}

// ProjectSettings stores project-level spatial planning (regions, rooms, default rack U) and initialization state in project_meta.
type ProjectSettings struct {
	TagColors      map[string]string    `json:"tag_colors,omitempty"`
	LinkColorRules LinkColorRulesConfig `json:"link_color_rules"`
	Regions        []string             `json:"regions"`
	Rooms          []ProjectRoomItem    `json:"rooms"`
	// Suggestions include observed locations for UI choices; they are not registration.
	SuggestedRegions        []string             `json:"suggested_regions"`
	SuggestedRooms          []ProjectRoomItem    `json:"suggested_rooms"`
	DefaultRegion           string               `json:"default_region"`
	DefaultRoom             string               `json:"default_room"`
	DefaultRackU            int                  `json:"default_rack_u"`
	SetupCompleted          bool                 `json:"setup_completed"`
	HealthDisabledRules     []string             `json:"health_disabled_rules"`
	HostnameRegex           string               `json:"hostname_regex"`
	MgmtSubnetCIDR          string               `json:"mgmt_subnet_cidr"`
	AutoRoundCableLength    bool                 `json:"auto_round_cable_length"`
	StandardCableLengths    map[string][]float64 `json:"standard_cable_lengths,omitempty"`
	TitleBlock              TitleBlockConfig     `json:"title_block"`
	AllowedTemplateIDs      []string             `json:"allowed_template_ids"`
	AllowedOpticModels      []string             `json:"allowed_optic_models"`
	TemplateScopeRestricted bool                 `json:"template_scope_restricted"`
	OpticScopeRestricted    bool                 `json:"optic_scope_restricted"`
	MediaWarnings           []string             `json:"media_warnings,omitempty"`
	DefaultGatewayPolicy    string               `json:"default_gateway_policy,omitempty"`
	EnableVLANDomains       bool                 `json:"enable_vlan_domains,omitempty"`
	VLANRanges              []VLANRangeRule      `json:"vlan_ranges,omitempty"`
}

// UpdateProjectSettingsRequest updates project-level regions/rooms/rack-U and cascades renames or batch rack U updates across devices, cabinets, and links.
type UpdateProjectSettingsRequest struct {
	TagColors            map[string]string `json:"tag_colors,omitempty"`
	present              map[string]json.RawMessage
	Regions              []string              `json:"regions"`
	Rooms                []ProjectRoomItem     `json:"rooms"`
	DefaultRegion        string                `json:"default_region"`
	DefaultRoom          string                `json:"default_room"`
	DefaultRackU         int                   `json:"default_rack_u"`
	ApplyRackUToAll      bool                  `json:"apply_rack_u_to_all,omitempty"`
	SetupCompleted       bool                  `json:"setup_completed"`
	RegionRenames        map[string]string     `json:"region_renames,omitempty"`
	RoomRenames          map[string]string     `json:"room_renames,omitempty"`
	HealthDisabledRules  []string              `json:"health_disabled_rules,omitempty"`
	HostnameRegex        string                `json:"hostname_regex,omitempty"`
	MgmtSubnetCIDR       string                `json:"mgmt_subnet_cidr,omitempty"`
	AutoRoundCableLength bool                  `json:"auto_round_cable_length"`
	StandardCableLengths map[string][]float64  `json:"standard_cable_lengths,omitempty"`
	TitleBlock           *TitleBlockConfig     `json:"title_block,omitempty"`
	AllowedTemplateIDs   *[]string             `json:"allowed_template_ids,omitempty"`
	AllowedOpticModels   *[]string             `json:"allowed_optic_models,omitempty"`
	ResetTemplateScope   bool                  `json:"reset_template_scope,omitempty"`
	ResetOpticScope      bool                  `json:"reset_optic_scope,omitempty"`
	LinkColorRules       *LinkColorRulesConfig `json:"link_color_rules,omitempty"`
	DefaultGatewayPolicy *string               `json:"default_gateway_policy,omitempty"`
	EnableVLANDomains    *bool                 `json:"enable_vlan_domains,omitempty"`
	VLANRanges           *[]VLANRangeRule      `json:"vlan_ranges,omitempty"`
}

// TopologyRestoreOptions configures how a link-matrix Excel restores links and canvas layout.
type TopologyRestoreOptions struct {
	LayoutMode           string `json:"layout_mode"`            // smart_hierarchy | preserve_existing
	ReplaceExistingLinks bool   `json:"replace_existing_links"` // true clears existing links before restoring
}

// MissingDeviceIssue aggregates an unentered device referenced in the uploaded link table.
type MissingDeviceIssue struct {
	Hostname        string   `json:"hostname"`
	OccurrenceCount int      `json:"occurrence_count"`
	RowNumbers      []int    `json:"row_numbers"`
	SamplePorts     []string `json:"sample_ports"`
}

// UnreadyChassisIssue reports a chassis device that exists in the project but has not configured linecards yet.
type UnreadyChassisIssue struct {
	DeviceID   string `json:"device_id"`
	Hostname   string `json:"hostname"`
	Model      string `json:"model"`
	RowNumbers []int  `json:"row_numbers"`
}

// LinkPlanRowIssue describes a port/row validation issue found during link-table preflight.
type LinkPlanRowIssue struct {
	RowNo        int    `json:"row_no"`
	IssueType    string `json:"issue_type"` // port_not_found | duplicate_port_in_sheet | port_occupied_in_project | invalid_row
	EndpointDesc string `json:"endpoint_desc"`
	Message      string `json:"message"`
}

// LinkPlanPreviewItem represents one validated link row ready to be created or updated.
type LinkPlanPreviewItem struct {
	RowNo          int      `json:"row_no"`
	Action         string   `json:"action"` // create | update
	ExistingLinkID string   `json:"existing_link_id,omitempty"`
	SrcDeviceID    string   `json:"src_device_id"`
	SrcHostname    string   `json:"src_hostname"`
	SrcInterfaceID string   `json:"src_interface_id"`
	SrcPortName    string   `json:"src_port_name"`
	SrcPortRate    string   `json:"src_port_rate"`
	TargetSrcRate  string   `json:"target_src_rate,omitempty"`
	DstDeviceID    string   `json:"dst_device_id"`
	DstHostname    string   `json:"dst_hostname"`
	DstInterfaceID string   `json:"dst_interface_id"`
	DstPortName    string   `json:"dst_port_name"`
	DstPortRate    string   `json:"dst_port_rate"`
	TargetDstRate  string   `json:"target_dst_rate,omitempty"`
	PartCategory   string   `json:"part_category"`
	SrcOpticType   string   `json:"src_optic_type"`
	DstOpticType   string   `json:"dst_optic_type"`
	FiberType      string   `json:"fiber_type"`
	CableLength    *float64 `json:"cable_length"`
	LinkGroup      string   `json:"link_group"`
	LinkUsage      string   `json:"link_usage"`
	SpaceType      string   `json:"space_type"`
	IsCrossRoom    string   `json:"is_cross_room"`
	IsCrossCabinet string   `json:"is_cross_cabinet"`
	Remark         string   `json:"remark"`
}

// TopologyPlanPreviewResponse is the preflight validation result before restoring topology from a link table.
type TopologyPlanPreviewResponse struct {
	CanRestore           bool                  `json:"can_restore"`
	SheetName            string                `json:"sheet_name"`
	TotalRowsParsed      int                   `json:"total_rows_parsed"`
	ValidLinkCount       int                   `json:"valid_link_count"`
	CreateCount          int                   `json:"create_count"`
	UpdateCount          int                   `json:"update_count"`
	InvolvedDeviceCount  int                   `json:"involved_device_count"`
	NewCanvasDeviceCount int                   `json:"new_canvas_device_count"`
	SummaryMessage       string                `json:"summary_message"`
	MissingDevices       []MissingDeviceIssue  `json:"missing_devices"`
	UnreadyChassis       []UnreadyChassisIssue `json:"unready_chassis"`
	RowIssues            []LinkPlanRowIssue    `json:"row_issues"`
	Warnings             []string              `json:"warnings"`
	Items                []LinkPlanPreviewItem `json:"items"`
}

// TopologyRestoreResult summarizes the committed topology restoration transaction.
type TopologyRestoreResult struct {
	Preview             TopologyPlanPreviewResponse `json:"preview"`
	CreatedLinks        int                         `json:"created_links"`
	UpdatedLinks        int                         `json:"updated_links"`
	PlacedDevices       int                         `json:"placed_devices"`
	LayoutDevices       int                         `json:"layout_devices"`
	RateAdjustedPorts   int                         `json:"rate_adjusted_ports"`
	SummaryMessage      string                      `json:"summary_message"`
	MaintenanceWarnings []string                    `json:"maintenance_warnings,omitempty"`
}

// BackupItem represents a stored .ltopo snapshot in backups/.
type BackupItem struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Filename  string `json:"filename"`
	Reason    string `json:"reason"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
}

// RecycleBinItem represents a soft-deleted device or link snapshot inside recycle_bin_items.
type RecycleBinItem struct {
	ID        string `json:"id"`
	ItemType  string `json:"item_type"` // device | link
	EntityID  string `json:"entity_id"`
	BatchID   string `json:"batch_id,omitempty"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
	DeletedAt string `json:"deleted_at"`
}

// RestoreRecycleResult describes the outcome of restoring an item or batch from the recycle bin.
type RestoreRecycleResult struct {
	ItemType        string   `json:"item_type"`
	EntityID        string   `json:"entity_id"`
	BatchID         string   `json:"batch_id,omitempty"`
	RestoredDevices int      `json:"restored_devices,omitempty"`
	RestoredLinks   int      `json:"restored_links"`
	SkippedLinks    []string `json:"skipped_links"`
	Message         string   `json:"message"`
}

// SlotCardConfigInput defines a single slot's assigned linecard template.
type SlotCardConfigInput struct {
	SlotNo         string `json:"slot_no"`
	CardTemplateID string `json:"card_template_id"`
}

// DeleteDeviceResult describes the soft-delete outcome of a single device.
type DeleteDeviceResult struct {
	Deleted          bool   `json:"deleted"`
	RecycleID        string `json:"recycle_id"`
	Hostname         string `json:"hostname"`
	DeletedLinkCount int    `json:"deleted_link_count"`
}

// BatchDeleteDevicesRequest specifies a set of devices to soft-delete together into a single recycle batch.
type BatchDeleteDevicesRequest struct {
	DeviceIDs []string `json:"device_ids"`
}

// BatchDeleteDevicesPreview summarizes the impact of deleting multiple devices before confirmation.
type BatchDeleteDevicesPreview struct {
	DeviceCount           int      `json:"device_count"`
	DevicesWithLinks      int      `json:"devices_with_links"`
	AffectedLinkCount     int      `json:"affected_link_count"`
	DeviceHostnamesSample []string `json:"device_hostnames_sample"`
}

// BatchDeleteDevicesResult describes the outcome of a batch device deletion.
type BatchDeleteDevicesResult struct {
	DeletedDeviceCount  int      `json:"deleted_device_count"`
	DeletedLinkCount    int      `json:"deleted_link_count"`
	BatchID             string   `json:"batch_id"`
	Summary             string   `json:"summary"`
	MaintenanceWarnings []string `json:"maintenance_warnings,omitempty"`
}

// BatchDeleteLinksRequest specifies a set of links to soft-delete together into a single recycle batch.
type BatchDeleteLinksRequest struct {
	LinkIDs []string `json:"link_ids"`
}

// BatchDeleteLinksPreview summarizes the impact of deleting multiple links before confirmation.
type BatchDeleteLinksPreview struct {
	LinkCount           int `json:"link_count"`
	FreedPortCount      int `json:"freed_port_count"`
	AffectedDeviceCount int `json:"affected_device_count"`
}

// BatchDeleteLinksResult describes the outcome of a batch link deletion.
type BatchDeleteLinksResult struct {
	DeletedLinkCount int    `json:"deleted_link_count"`
	BatchID          string `json:"batch_id"`
	Summary          string `json:"summary"`
}

// HealthCheckIssue describes a single design quality issue detected by HealthService.
type HealthCheckIssue struct {
	RuleID     string `json:"rule_id"`
	RuleName   string `json:"rule_name"`
	Severity   string `json:"severity"`    // error | warning | info
	ObjectType string `json:"object_type"` // device | link | rack | project
	ObjectID   string `json:"object_id"`
	ObjectName string `json:"object_name"`
	Message    string `json:"message"`
	FixAction  string `json:"fix_action"` // open_racks | config_chassis | edit_device | filter_missing_length | edit_link | place_canvas | project_settings | manual
	FixLabel   string `json:"fix_label"`
}

// HealthCheckSummary aggregates all design health check issues for a project.
type HealthCheckSummary struct {
	ErrorCount    int                `json:"error_count"`
	WarningCount  int                `json:"warning_count"`
	InfoCount     int                `json:"info_count"`
	Passed        bool               `json:"passed"`
	DisabledRules []string           `json:"disabled_rules"`
	Issues        []HealthCheckIssue `json:"issues"`
}

// CanvasAnnotation represents a D5 canvas text annotation, zone box, or external schematic node.
type CanvasAnnotation struct {
	ID             string  `json:"id"`
	Kind           string  `json:"kind"` // text | box | cloud | internet | isp | existing_net
	Title          string  `json:"title"`
	Content        string  `json:"content"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	BgColor        string  `json:"bg_color"`
	BorderColor    string  `json:"border_color"`
	TextColor      string  `json:"text_color"`
	LinkedDeviceID string  `json:"linked_device_id"`
	LinkLabel      string  `json:"link_label"`
	ZIndex         int     `json:"z_index"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// CanvasAnnotationPatch supports partial updates without resetting omitted X/Y coordinates or style fields.
type CanvasAnnotationPatch struct {
	Kind           *string  `json:"kind"`
	Title          *string  `json:"title"`
	Content        *string  `json:"content"`
	X              *float64 `json:"x"`
	Y              *float64 `json:"y"`
	Width          *float64 `json:"width"`
	Height         *float64 `json:"height"`
	BgColor        *string  `json:"bg_color"`
	BorderColor    *string  `json:"border_color"`
	TextColor      *string  `json:"text_color"`
	LinkedDeviceID *string  `json:"linked_device_id"`
	LinkLabel      *string  `json:"link_label"`
	ZIndex         *int     `json:"z_index"`
}

// CanvasState bundles canvas preferences, saved layout views, and canvas-only annotations/schematic nodes.
type CanvasState struct {
	Prefs          json.RawMessage       `json:"prefs,omitempty"`
	ActiveLayoutID string                `json:"active_layout_id"`
	Layouts        []CanvasLayoutSummary `json:"layouts"`
	Annotations    []CanvasAnnotation    `json:"annotations"`
}

// CanvasLayoutPosition captures a single device's canvas placement and color inside a saved topology layout view.
type CanvasLayoutPosition struct {
	DeviceID    string  `json:"device_id"`
	OnCanvas    bool    `json:"on_canvas"`
	CanvasX     float64 `json:"canvas_x"`
	CanvasY     float64 `json:"canvas_y"`
	CanvasColor string  `json:"canvas_color"`
}

// CanvasLayoutPayload stores a complete restorable topology layout snapshot (visual state only).
type CanvasLayoutPayload struct {
	Positions   []CanvasLayoutPosition `json:"positions"`
	Annotations []CanvasAnnotation     `json:"annotations"`
	Prefs       json.RawMessage        `json:"prefs,omitempty"`
}

// CanvasLayoutSummary represents metadata for a saved topology layout view in canvas_layouts.
type CanvasLayoutSummary struct {
	VisibleDeviceCount int    `json:"visible_device_count"`
	FilterSummary      string `json:"filter_summary"`
	ID                 string `json:"id"`
	Name               string `json:"name"`
	Description        string `json:"description"`
	DeviceCount        int    `json:"device_count"`
	SortOrder          int    `json:"sort_order"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

// CanvasLayoutDetail exposes a saved snapshot without applying it to the active canvas.
type CanvasLayoutDetail struct {
	Summary     CanvasLayoutSummary    `json:"summary"`
	Positions   []CanvasLayoutPosition `json:"positions"`
	Annotations []CanvasAnnotation     `json:"annotations"`
	Prefs       json.RawMessage        `json:"prefs"`
}

// SaveCanvasLayoutRequest creates or overwrites a named topology layout view from the current canvas.
type SaveCanvasLayoutRequest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Prefs       json.RawMessage `json:"prefs,omitempty"`
	OverwriteID string          `json:"overwrite_id,omitempty"`
}

// UpdateCanvasLayoutRequest renames, edits description, or refreshes the snapshot of a saved layout view.
type UpdateCanvasLayoutRequest struct {
	Name           *string         `json:"name,omitempty"`
	Description    *string         `json:"description,omitempty"`
	UpdateSnapshot bool            `json:"update_snapshot,omitempty"`
	Prefs          json.RawMessage `json:"prefs,omitempty"`
}

// ReorderCanvasLayoutsRequest defines the persisted display order for saved layout views.
type ReorderCanvasLayoutsRequest struct {
	IDs       []string `json:"ids"`
	LayoutIDs []string `json:"layout_ids,omitempty"`
}

// ApplyCanvasLayoutResult reports the outcome of switching to a saved topology layout view.
type ApplyCanvasLayoutResult struct {
	Layout         CanvasLayoutSummary `json:"layout"`
	AppliedDevices int                 `json:"applied_devices"`
	SkippedDevices int                 `json:"skipped_devices"`
	Prefs          json.RawMessage     `json:"prefs,omitempty"`
}

// BatchDeviceColorRequest updates custom canvas node background color for multiple devices.
type BatchDeviceColorRequest struct {
	DeviceIDs   []string `json:"device_ids"`
	CanvasColor string   `json:"canvas_color"`
}

// CloneDeviceRequest specifies canvas offset when duplicating a device on the canvas.
type CloneDeviceRequest struct {
	OffsetX float64 `json:"offset_x"`
	OffsetY float64 `json:"offset_y"`
}

// BatchCreateDeviceItem defines a single device entry inside C1 batch creation.
type BatchCreateDeviceItem struct {
	Tags     []string `json:"tags"`
	Hostname string   `json:"hostname"`
	Region   string   `json:"region"`
	Room     string   `json:"room"`
	Cabinet  string   `json:"cabinet"`
	UStart   *int     `json:"u_start"`
	UHeight  int      `json:"u_height"`
	RackSlot string   `json:"rack_slot"`
	MgmtIP   string   `json:"mgmt_ip"`
	SerialNo string   `json:"serial_no"`
	Remark   string   `json:"remark"`
}

// BatchCreateDevicesRequest creates up to 200 devices from a Device Center template atomically (C1).
type BatchCreateDevicesRequest struct {
	Tags       []string                `json:"tags"`
	TemplateID string                  `json:"template_id"`
	Role       string                  `json:"role"`
	Tier       string                  `json:"tier"`
	Status     string                  `json:"status"`
	OnCanvas   bool                    `json:"on_canvas"`
	Items      []BatchCreateDeviceItem `json:"items"`
}

// BatchCreateDevicesResult summarizes C1 batch device creation.
type BatchCreateDevicesResult struct {
	CreatedCount    int             `json:"created_count"`
	AutoPlacedCount int             `json:"auto_placed_count"`
	Devices         []ProjectDevice `json:"devices"`
}

// BatchCreatePreviewRow summarizes validation status for one row in batch rule creation.
type BatchCreatePreviewRow struct {
	Tags          []string `json:"tags"`
	Idx           int      `json:"idx"`
	Hostname      string   `json:"hostname"`
	Region        string   `json:"region"`
	Room          string   `json:"room"`
	Cabinet       string   `json:"cabinet"`
	UStart        *int     `json:"u_start"`
	UHeight       int      `json:"u_height"`
	RackSlot      string   `json:"rack_slot"`
	CabinetTotalU int      `json:"cabinet_total_u"`
	MgmtIP        string   `json:"mgmt_ip"`
	Conflict      bool     `json:"conflict"`
	Issue         string   `json:"issue"`
}

// BatchCreateDevicesPreview summarizes preflight validation across all rows before creating devices.
type BatchCreateDevicesPreview struct {
	CanCreate     bool                    `json:"can_create"`
	TotalCount    int                     `json:"total_count"`
	ConflictCount int                     `json:"conflict_count"`
	Rows          []BatchCreatePreviewRow `json:"rows"`
}

// BatchUpdateDevicesRequest updates shared attributes across selected devices.
type BatchUpdateDevicesRequest struct {
	TagOp             string   `json:"tag_op,omitempty"`
	Tags              []string `json:"tags"`
	DeviceIDs         []string `json:"device_ids"`
	Region            *string  `json:"region"`
	Room              *string  `json:"room"`
	Cabinet           *string  `json:"cabinet"`
	Role              *string  `json:"role"`
	Tier              *string  `json:"tier"`
	Status            *string  `json:"status"`
	ClearRack         bool     `json:"clear_rack"`
	ClearUStart       bool     `json:"clear_u_start"`
	ClearUStartOnMove bool     `json:"clear_u_start_on_move"`
	UHeight           *int     `json:"u_height"`
	RackSlot          *string  `json:"rack_slot"`
	PowerW            *float64 `json:"power_w"`
	WeightKg          *float64 `json:"weight_kg"`
	CanvasColor       *string  `json:"canvas_color"`
}

// BatchCloneDevicesRequest duplicates one or more selected devices.
type BatchCloneDevicesRequest struct {
	DeviceIDs      []string `json:"device_ids"`
	CountPerDevice int      `json:"count_per_device"`
	PlaceOnCanvas  bool     `json:"place_on_canvas"`
}

// BatchCloneDevicesResult summarizes batch device cloning.
type BatchCloneDevicesResult struct {
	ClonedCount int             `json:"cloned_count"`
	Devices     []ProjectDevice `json:"devices"`
}

// BatchChassisCardsRequest configures identical slot linecards across multiple same-template chassis devices.
type BatchChassisCardsRequest struct {
	DeviceIDs []string              `json:"device_ids"`
	Slots     []SlotCardConfigInput `json:"slots"`
}

// BatchChassisCardsResult summarizes batch chassis linecard configuration.
type BatchChassisCardsResult struct {
	UpdatedCount int             `json:"updated_count"`
	Devices      []ProjectDevice `json:"devices"`
}

// BatchUpdateDevicesResult returns C5 batch update count and cross-room media warnings.
type BatchUpdateDevicesResult struct {
	UpdatedCount  int      `json:"updated_count"`
	MediaWarnings []string `json:"media_warnings"`
}

// BatchLinkUpdateRequest filters links via BatchLengthFilter and applies multi-attribute updates (C3).
type BatchLinkUpdateRequest struct {
	BatchLengthFilter
	UpdateLength       bool     `json:"update_length"`
	UpdateUsage        bool     `json:"update_usage"`
	TargetUsage        string   `json:"target_usage"`
	UpdateGroup        bool     `json:"update_group"`
	TargetGroup        string   `json:"target_group"`
	UpdateRemark       bool     `json:"update_remark"`
	TargetRemark       string   `json:"target_remark"`
	UpdateMedia        bool     `json:"update_media"`
	TargetPartCategory string   `json:"target_part_category"`
	TargetSrcOptic     string   `json:"target_src_optic"`
	TargetDstOptic     string   `json:"target_dst_optic"`
	TargetFiberType    string   `json:"target_fiber_type"`
	ForceOverride      bool     `json:"force_override"`
	UpdateTags         bool     `json:"update_tags"`
	TagOp              string   `json:"tag_op"`
	Tags               []string `json:"tags"`
}

// BatchUpdateLinkAttributesRequest applies direct attribute edits to explicitly selected links
// (mirrors device batch attribute editing). Pointer fields distinguish "absent = keep" from
// "present = set", so empty link_group / remark clear the stored value. cable_length is never
// part of this contract.
type BatchUpdateLinkAttributesRequest struct {
	LinkIDs       []string `json:"link_ids"`
	LinkUsage     *string  `json:"link_usage"`
	LinkGroup     *string  `json:"link_group"`
	Remark        *string  `json:"remark"`
	TagOp         string   `json:"tag_op"`
	Tags          []string `json:"tags"`
	UpdateMedia   bool     `json:"update_media"`
	PartCategory  string   `json:"part_category"`
	SrcOpticType  string   `json:"src_optic_type"`
	DstOpticType  string   `json:"dst_optic_type"`
	FiberType     string   `json:"fiber_type"`
	ForceOverride bool     `json:"force_override"`
}

// ExcelImportPreviewRow describes preflight analysis of one row in device Excel import (C10).
type ExcelImportPreviewRow struct {
	Tags      []string `json:"tags"`
	RowNo     int      `json:"row_no"`
	Action    string   `json:"action"` // create | update | error
	Hostname  string   `json:"hostname"`
	Model     string   `json:"model"`
	Location  string   `json:"location"`
	Status    string   `json:"status"`
	UConflict bool     `json:"u_conflict"`
	Message   string   `json:"message"`
}

// ExcelImportPreviewResponse summarizes C10 Excel device import preflight without modifying DB.
type ExcelImportPreviewResponse struct {
	CanImport      bool                    `json:"can_import"`
	SheetName      string                  `json:"sheet_name"`
	CreateCount    int                     `json:"create_count"`
	UpdateCount    int                     `json:"update_count"`
	ErrorCount     int                     `json:"error_count"`
	UConflictCount int                     `json:"u_conflict_count"`
	ChassisPending int                     `json:"chassis_pending"`
	Rows           []ExcelImportPreviewRow `json:"rows"`
	RowErrors      []string                `json:"row_errors"`
}

// SwitchInterfaceRateResult returns the result of B3 rate switching on a port (including attached link warnings).
type SwitchInterfaceRateResult struct {
	Updated             bool     `json:"updated"`
	AffectedLinkID      string   `json:"affected_link_id,omitempty"`
	AffectedLinkSummary string   `json:"affected_link_summary,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
}

// AllocateMgmtIPRequest specifies sequential management IPv4 assignment parameters.
type AllocateMgmtIPRequest struct {
	CIDR      string   `json:"cidr"`
	StartIP   string   `json:"start_ip"`
	DeviceIDs []string `json:"device_ids"`
	Overwrite bool     `json:"overwrite"`
	DryRun    bool     `json:"dry_run"`
}

// AllocateMgmtIPItem describes one previewed or assigned management IP entry.
type AllocateMgmtIPItem struct {
	DeviceID  string `json:"device_id"`
	Hostname  string `json:"hostname"`
	MgmtIP    string `json:"mgmt_ip"`
	OldMgmtIP string `json:"old_mgmt_ip,omitempty"`
	Action    string `json:"action,omitempty"` // assign | skip
	Reason    string `json:"reason,omitempty"`
}

// AllocateMgmtIPResult summarizes management IP allocation or dry-run preview.
type AllocateMgmtIPResult struct {
	AssignedCount int                  `json:"assigned_count"`
	SkippedCount  int                  `json:"skipped_count"`
	DryRun        bool                 `json:"dry_run,omitempty"`
	Assignments   []AllocateMgmtIPItem `json:"assignments"`
	Items         []AllocateMgmtIPItem `json:"items,omitempty"`
}

// ChangeTemplatePortMapping represents one occupied port mapping candidate when changing device template (B9).
type ChangeTemplatePortMapping struct {
	LinkID         string `json:"link_id"`
	LinkSide       string `json:"link_side"` // src | dst
	PeerSummary    string `json:"peer_summary"`
	OldInterfaceID string `json:"old_interface_id"`
	OldPortName    string `json:"old_port_name"`
	OldPortRate    string `json:"old_port_rate"`
	OldConnector   string `json:"old_connector"`
	NewPortName    string `json:"new_port_name"`
	NewPortRate    string `json:"new_port_rate"`
	NewConnector   string `json:"new_connector"`
	MatchReason    string `json:"match_reason"` // exact | alias | role_index | manual
}

// ChangeTemplateUnmatchedLink describes an occupied link that has no automatic port match in the target template (B9).
type ChangeTemplateUnmatchedLink struct {
	LinkID         string `json:"link_id"`
	LinkSide       string `json:"link_side"`
	PeerSummary    string `json:"peer_summary"`
	OldInterfaceID string `json:"old_interface_id"`
	OldPortName    string `json:"old_port_name"`
	OldPortRate    string `json:"old_port_rate"`
	OldConnector   string `json:"old_connector"`
	Reason         string `json:"reason"`
}

// ChangeTemplateTargetPort lists selectable ports expanded from the target template for manual override in B9 UI.
type ChangeTemplateTargetPort struct {
	PortName       string   `json:"port_name"`
	Connector      string   `json:"connector"`
	PortRate       string   `json:"port_rate"`
	SupportedRates []string `json:"supported_rates"`
	PortRole       string   `json:"port_role"`
}

// ChangeTemplatePreview previews impact and port migration mapping before changing a device's template (B9).
type ChangeTemplatePreview struct {
	DeviceID             string                        `json:"device_id"`
	Hostname             string                        `json:"hostname"`
	OldModel             string                        `json:"old_model"`
	OldUHeight           int                           `json:"old_u_height"`
	NewTemplateID        string                        `json:"new_template_id"`
	NewModel             string                        `json:"new_model"`
	NewUHeight           int                           `json:"new_u_height"`
	TargetIsChassis      bool                          `json:"target_is_chassis"`
	CanMigrateSafely     bool                          `json:"can_migrate_safely"`
	MatchedMappings      []ChangeTemplatePortMapping   `json:"matched_mappings"`
	UnmatchedLinks       []ChangeTemplateUnmatchedLink `json:"unmatched_links"`
	AvailableTargetPorts []ChangeTemplateTargetPort    `json:"available_target_ports"`
	Warnings             []string                      `json:"warnings"`
}

// ChangeDeviceTemplateRequest commits a B9 device model/template change.
type ChangeDeviceTemplateRequest struct {
	NewTemplateID        string            `json:"new_template_id"`
	ManualMappings       map[string]string `json:"manual_mappings,omitempty"` // old_interface_id -> new_port_name
	UpdateUHeight        bool              `json:"update_u_height"`
	DeleteUnmatchedLinks bool              `json:"delete_unmatched_links"`
}

// ChangeTemplateResult returns the migrated device and summary counts (B9).
type ChangeTemplateResult struct {
	Device        *ProjectDevice `json:"device"`
	MigratedLinks int            `json:"migrated_links"`
	DeletedLinks  int            `json:"deleted_links"`
	Warnings      []string       `json:"warnings"`
}

// MoveDeviceRackSlotRequest moves a placed device's physical U-slot and/or rack during E1 drag-and-drop.
type MoveDeviceRackSlotRequest struct {
	Region   string `json:"region"`
	Room     string `json:"room"`
	Cabinet  string `json:"cabinet"`
	UStart   int    `json:"u_start"`
	RackSlot string `json:"rack_slot"`
}

// ExportHistoryItem records a generated deliverable archive in exports/history/ (A10).
type ExportHistoryItem struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id,omitempty"`
	Filename  string `json:"filename"`
	DiskName  string `json:"disk_name,omitempty"`
	Kind      string `json:"kind"` // delivery_zip | lld_xlsx | rack_pdf | rack_svg | topo_pdf | cable_labels | port_alloc
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
	Summary   string `json:"summary"`
}

// DeliveryPackageOptions configures one-click ZIP deliverable packaging (A10).
type DeliveryPackageOptions struct {
	TopologyPNGDataURL      string  `json:"topology_png_data_url"`
	TopologySVGMarkup       string  `json:"topology_svg_markup"`
	PaperSize               string  `json:"paper_size"`
	IncludePDF              bool    `json:"include_pdf"`
	IncludeHealthSheet      *bool   `json:"include_health_sheet,omitempty"`
	IncludePortAllocSheet   *bool   `json:"include_port_alloc_sheet,omitempty"`
	IncludeCableLabelsSheet *bool   `json:"include_cable_labels_sheet,omitempty"`
	OpticSpareRatio         float64 `json:"optic_spare_ratio"`
	CableSpareRatio         float64 `json:"cable_spare_ratio"`
}

// ProjectSnapshot bundles all project entities & computed BOM/Health state in a single response (F4).
type ProjectSnapshot struct {
	Project  *ProjectRegistry    `json:"project"`
	Devices  []ProjectDevice     `json:"devices"`
	Links    []ProjectLink       `json:"links"`
	Racks    []ProjectCabinet    `json:"racks"`
	BOM      *BOMSummaryResponse `json:"bom"`
	Settings *ProjectSettings    `json:"settings"`
	Health   *HealthCheckSummary `json:"health"`
	Canvas   *CanvasState        `json:"canvas"`
}

// FieldDiff represents a single changed field value between two snapshots (F2).
type FieldDiff struct {
	Field  string `json:"field"`
	Label  string `json:"label"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// DeviceDiffItem represents a device addition, removal, or modification between snapshots (F2).
type DeviceDiffItem struct {
	Action   string      `json:"action"` // added | removed | modified
	Hostname string      `json:"hostname"`
	Model    string      `json:"model"`
	Summary  string      `json:"summary"`
	Changes  []FieldDiff `json:"changes"`
}

// LinkDiffItem represents a physical link addition, removal, or modification between snapshots (F2).
type LinkDiffItem struct {
	Action  string      `json:"action"` // added | removed | modified
	Key     string      `json:"key"`
	Summary string      `json:"summary"`
	Changes []FieldDiff `json:"changes"`
}

// DesignDiffReport summarizes differences between a base and target project snapshot (F2).
type DesignDiffReport struct {
	BaseID          string           `json:"base_id"`
	TargetID        string           `json:"target_id"`
	BaseLabel       string           `json:"base_label"`
	TargetLabel     string           `json:"target_label"`
	AddedDevices    int              `json:"added_devices"`
	RemovedDevices  int              `json:"removed_devices"`
	ModifiedDevices int              `json:"modified_devices"`
	AddedLinks      int              `json:"added_links"`
	RemovedLinks    int              `json:"removed_links"`
	ModifiedLinks   int              `json:"modified_links"`
	DeviceDiffs     []DeviceDiffItem `json:"device_diffs"`
	LinkDiffs       []LinkDiffItem   `json:"link_diffs"`
}

// DeleteLinkResult describes the soft-delete outcome of a single physical link.
type DeleteLinkResult struct {
	Deleted   bool   `json:"deleted"`
	RecycleID string `json:"recycle_id"`
	Summary   string `json:"summary"`
}

// ProjectInterfaceRow represents a single physical port joined with device and link peer context.
type ProjectInterfaceRow struct {
	ID                string   `json:"id"`
	DeviceID          string   `json:"device_id"`
	Hostname          string   `json:"hostname"`
	DeviceModel       string   `json:"device_model"`
	DeviceRole        string   `json:"device_role"`
	Region            string   `json:"region"`
	Room              string   `json:"room"`
	Cabinet           string   `json:"cabinet"`
	SlotNo            string   `json:"slot_no"`
	InterfaceSpecCode string   `json:"interface_spec_code"`
	PortName          string   `json:"port_name"`
	PortIndex         int      `json:"port_index"`
	Connector         string   `json:"connector"`
	PortRate          string   `json:"port_rate"`
	SupportedRates    []string `json:"supported_rates"`
	PortRole          string   `json:"port_role"`
	OccupiedLinkID    *string  `json:"occupied_link_id"`
	PeerSummary       string   `json:"peer_summary"`
	PeerDeviceID      string   `json:"peer_device_id"`
	LinkUsage         string   `json:"link_usage"`
	FiberType         string   `json:"fiber_type"`
	CableLength       *float64 `json:"cable_length"`
}

// ProjectInterfacesFilter defines server-side query and pagination parameters for project-wide port lookup.
type ProjectInterfacesFilter struct {
	Tag          string              `json:"tag"`
	Tags         []string            `json:"tags"`
	TagMode      string              `json:"tag_mode"`
	Keyword      string              `json:"keyword"`
	KeywordMode  string              `json:"keyword_mode"`
	KeywordField string              `json:"keyword_field"`
	DeviceID     string              `json:"device_id"`
	Room         string              `json:"room"`
	Role         string              `json:"role"`
	PortRate     string              `json:"port_rate"`
	Connector    string              `json:"connector"`
	PortRole     string              `json:"port_role"`
	Occupied     string              `json:"occupied"` // "" | "free" | "used"
	ColFilters   map[string][]string `json:"col_filters,omitempty"`
	SortBy       string              `json:"sort_by,omitempty"`
	SortOrder    string              `json:"sort_order,omitempty"`
	Page         int                 `json:"page"`
	PageSize     int                 `json:"page_size"`
}

// ColumnValueOption represents one distinct filter option and its matching row count.
type ColumnValueOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// ProjectInterfaceColumnValues returns server-side distinct values for a port matrix column.
type ProjectInterfaceColumnValues struct {
	Column        string              `json:"column"`
	Items         []ColumnValueOption `json:"items"`
	TotalDistinct int                 `json:"total_distinct"`
	Truncated     bool                `json:"truncated"`
}

// ProjectInterfacesPage returns a paginated slice of project interfaces and available filter facets.
type ProjectInterfacesPage struct {
	Items               []ProjectInterfaceRow `json:"items"`
	Total               int                   `json:"total"`
	FreeCount           int                   `json:"free_count"`
	Page                int                   `json:"page"`
	PageSize            int                   `json:"page_size"`
	AvailableRates      []string              `json:"available_rates"`
	AvailableConnectors []string              `json:"available_connectors"`
}
