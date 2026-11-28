package model

// ProjectRegistry represents a project entry in global.db (projects_registry).
type ProjectRegistry struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	DBFilename   string `json:"db_filename"`
	ProjectCode  string `json:"project_code"`
	Customer     string `json:"customer"`
	Author       string `json:"author"`
	Version      string `json:"version"`
	Description  string `json:"description"`
	DeviceCount  int    `json:"device_count"`
	LinkCount    int    `json:"link_count"`
	LastOpenedAt string `json:"last_opened_at"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// AllowedPartOption defines a usable transceiver/cable option for an interface spec (modeled after Huawei S6730 Table 2).
type AllowedPartOption struct {
	PartCategory string   `json:"part_category"` // optic_fiber | copper_module | dac | aoc | stack_cable | rj45_cable | console_cable
	Label        string   `json:"label"`
	Rate         string   `json:"rate"`
	OpticModels  []string `json:"optic_models"`
	CableTypes   []string `json:"cable_types"`
}

// InterfaceTypeDict defines a standard physical interface type and its compatible parts.
type InterfaceTypeDict struct {
	Code           string              `json:"code"`
	Name           string              `json:"name"`
	Connector      string              `json:"connector"`
	DefaultRate    string              `json:"default_rate"`
	SupportedRates []string            `json:"supported_rates"`
	PortRole       string              `json:"port_role"` // service | uplink | mgmt | console | stack
	DefaultPrefix  string              `json:"default_prefix"`
	Description    string              `json:"description"`
	AllowedParts   []AllowedPartOption `json:"allowed_parts"`
	SortOrder      int                 `json:"sort_order"`
}

// PortGroupDef defines a batch port generation rule for a device or linecard template.
type PortGroupDef struct {
	GroupName         string   `json:"group_name"`
	InterfaceSpecCode string   `json:"interface_spec_code"`
	Connector         string   `json:"connector"`
	DefaultRate       string   `json:"default_rate"`
	SupportedRates    []string `json:"supported_rates"`
	Prefix            string   `json:"prefix"`
	StartIndex        int      `json:"start_index"`
	Count             int      `json:"count"`
	NoIndex           bool     `json:"no_index"` // true when Count==1 and port name is exact Prefix (e.g., "ETH", "Console")
	PortRole          string   `json:"port_role"`
}

// ChassisSlotsSpec defines slot layout for a modular chassis switch.
type ChassisSlotsSpec struct {
	LPUSlots []string `json:"lpu_slots"`
	MPUSlots []string `json:"mpu_slots"`
}

// DeviceTemplate represents a device template in global Device Center (global.db).
type DeviceTemplate struct {
	ID           string           `json:"id"`
	Vendor       string           `json:"vendor"`
	Category     string           `json:"category"`    // Switch | Firewall | Router | Server | Storage | Accessory | Other
	FormFactor   string           `json:"form_factor"` // fixed | chassis
	Model        string           `json:"model"`
	DisplayName  string           `json:"display_name"`
	UHeight      int              `json:"u_height"`
	PowerW       float64          `json:"power_w"`
	WeightKg     float64          `json:"weight_kg"`
	IconType     string           `json:"icon_type"`
	PortGroups   []PortGroupDef   `json:"port_groups"`
	ChassisSlots ChassisSlotsSpec `json:"chassis_slots"`
	TotalPorts   int              `json:"total_ports"`
	Remark       string           `json:"remark"`
	IsBuiltin    bool             `json:"is_builtin"`
	CreatedAt    string           `json:"created_at"`
	UpdatedAt    string           `json:"updated_at"`
}

// LinecardTemplate represents a modular linecard template in global Device Center.
type LinecardTemplate struct {
	ID         string         `json:"id"`
	Vendor     string         `json:"vendor"`
	CardModel  string         `json:"card_model"`
	CardDesc   string         `json:"card_desc"`
	PortGroups []PortGroupDef `json:"port_groups"`
	TotalPorts int            `json:"total_ports"`
	IsBuiltin  bool           `json:"is_builtin"`
	CreatedAt  string         `json:"created_at"`
}

// FrontendLogItem is the payload unit for POST /api/v1/logs.
type FrontendLogItem struct {
	Level      string `json:"level"`
	Module     string `json:"module"`
	Message    string `json:"message"`
	ClientTime string `json:"client_time"`
}

// OpticModuleDict defines optical/copper transceiver characteristics for media consistency validation.
type OpticModuleDict struct {
	Model            string `json:"model"`
	Rate             string `json:"rate"`
	Connector        string `json:"connector"`
	FiberMode        string `json:"fiber_mode"`        // MM | SM | BiDi | Copper
	FiberCores       int    `json:"fiber_cores"`       // 1 | 2 | 8 | 12 | 16
	OpticalInterface string `json:"optical_interface"` // LC | MPO-12 | MPO-16 | RJ45
	NominalDistance  string `json:"nominal_distance"`
	InteropGroup     string `json:"interop_group"`
	PairGroup        string `json:"pair_group"`
	IsBuiltin        bool   `json:"is_builtin"`
	Remark           string `json:"remark"`
}

// FiberTypeDict defines cable/fiber physical characteristics for media consistency validation.
type FiberTypeDict struct {
	Name             string `json:"name"`
	FiberMode        string `json:"fiber_mode"`        // MM | SM | Copper | DAC | AOC | Stack | Console
	FiberCores       int    `json:"fiber_cores"`       // 1 | 2 | 8 | 12 | 16
	OpticalInterface string `json:"optical_interface"` // LC | MPO-12 | MPO-16 | RJ45 | DAC | AOC | Stack | Console
	IsBuiltin        bool   `json:"is_builtin"`
	Remark           string `json:"remark"`
}

// PortAliasDict maps multi-vendor CLI interface prefixes to canonical LingTopo prefixes (B7).
type PortAliasDict struct {
	Alias     string `json:"alias"`
	Canonical string `json:"canonical"`
	Vendor    string `json:"vendor"`
	IsBuiltin bool   `json:"is_builtin"`
	Remark    string `json:"remark"`
}

// DeviceCenterPack is the JSON export/import bundle for custom device templates, linecards, media dicts, and port aliases (C4).
type DeviceCenterPack struct {
	FormatVersion string              `json:"format_version"`
	ExportedAt    string              `json:"exported_at"`
	AppVersion    string              `json:"app_version"`
	Templates     []DeviceTemplate    `json:"templates"`
	Linecards     []LinecardTemplate  `json:"linecards"`
	OpticModules  []OpticModuleDict   `json:"optic_modules"`
	FiberTypes    []FiberTypeDict     `json:"fiber_types"`
	PortAliases   []PortAliasDict     `json:"port_aliases"`
}

// ImportDevicePackResult summarizes a C4 JSON Device Center pack import.
type ImportDevicePackResult struct {
	ImportedTemplates int      `json:"imported_templates"`
	ImportedLinecards int      `json:"imported_linecards"`
	ImportedOptics    int      `json:"imported_optics"`
	ImportedFibers    int      `json:"imported_fibers"`
	ImportedAliases   int      `json:"imported_aliases"`
	SkippedCount      int      `json:"skipped_count"`
	Warnings          []string `json:"warnings"`
}

// TitleBlockConfig defines A6 configurable engineering drawing title block metadata.
type TitleBlockConfig struct {
	Company      string `json:"company"`
	Designer     string `json:"designer"`
	Reviewer     string `json:"reviewer"`
	Approver     string `json:"approver"`
	DrawingTitle string `json:"drawing_title"`
	DrawingNo    string `json:"drawing_no"`
	Date         string `json:"date,omitempty"`
	LogoDataURL  string `json:"logo_data_url"`
}

// StarterTemplateInfo describes a C7 built-in starter topology template for new projects.
type StarterTemplateInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	DeviceCount int      `json:"device_count"`
	LinkCount   int      `json:"link_count"`
	Tags        []string `json:"tags"`
}
