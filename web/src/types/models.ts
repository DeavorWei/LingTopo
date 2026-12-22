export interface SystemInfo {
  version: string
  data_root: string
  logs_dir: string
  projects_dir: string
  backups_dir?: string
  headless_pdf: boolean
  headless_browser: string
  listen_host?: string
  is_non_loopback?: boolean
}

export interface ProjectRegistry {
  id: string
  name: string
  db_filename: string
  project_code: string
  customer: string
  author: string
  version: string
  description: string
  device_count: number
  link_count: number
  last_opened_at: string
  created_at: string
  updated_at: string
}

export interface AllowedPartOption {
  part_category: 'optic_fiber' | 'copper_module' | 'dac' | 'aoc' | 'stack_cable' | 'rj45_cable' | 'console_cable' | string
  label: string
  rate: string
  optic_models: string[] | null
  cable_types: string[] | null
}

export interface InterfaceTypeDict {
  code: string
  name: string
  connector: string
  default_rate: string
  supported_rates: string[]
  port_role: string
  default_prefix: string
  description: string
  allowed_parts: AllowedPartOption[]
  sort_order: number
}

export interface PortGroupDef {
  group_name: string
  interface_spec_code: string
  connector: string
  default_rate: string
  supported_rates: string[]
  prefix: string
  start_index: number
  count: number
  no_index: boolean
  port_role: string
}

export interface ChassisSlotsSpec {
  lpu_slots: string[]
  mpu_slots: string[]
}

export interface DeviceTemplate {
  id: string
  vendor: string
  category: string
  form_factor: 'fixed' | 'chassis'
  model: string
  display_name: string
  u_height: number
  power_w?: number
  weight_kg?: number
  icon_type: string
  port_groups: PortGroupDef[]
  chassis_slots: ChassisSlotsSpec
  total_ports: number
  remark: string
  is_builtin: boolean
  created_at: string
  updated_at: string
}

export interface LinecardTemplate {
  id: string
  vendor: string
  card_model: string
  card_desc: string
  port_groups: PortGroupDef[]
  total_ports: number
  is_builtin: boolean
  created_at: string
}

export interface DeviceChassisCard {
  id: string
  device_id: string
  slot_no: string
  card_template_id: string
  card_model: string
  port_groups: PortGroupDef[]
}

export type DeviceStatus = 'new' | 'reused' | 'relocated' | 'retired'

export type TagFilterMode = 'any' | 'all' | 'exclude'

export interface CanvasFilterState {
  enabled: boolean
  tagMode: TagFilterMode
  tags: string[]
  includeUntagged: boolean
  /** Link-owned tag filters are independent from device tags and only hide links. */
  linkTags: string[]
  linkTagMode: TagFilterMode
  regions: string[]
  rooms: string[]
  tiers: string[]
  categories: string[]
  formFactors: ('fixed' | 'chassis')[]
  statuses: DeviceStatus[]
  roles: string[]
  keyword: string
  pinnedVisibleIds: string[]
  pinnedHiddenIds: string[]
}

export interface ProjectDevice {
  id: string
  hostname: string
  template_id: string
  vendor: string
  category: string
  form_factor: 'fixed' | 'chassis'
  model: string
  role: string
  tier?: string
  /** Older project mocks may omit tags; normal API responses always contain an array. */
  tags?: string[]
  status: DeviceStatus
  serial_no: string
  region: string
  room: string
  cabinet: string
  u_start: number | null
  u_height: number
  rack_slot?: 'full' | 'left' | 'right' | string
  u_range_text: string
  power_w?: number
  weight_kg?: number
  mgmt_ip: string
  stp_mode?: string
  stp_role?: string
  stp_priority?: number | null
  chassis_ready: boolean
  on_canvas: boolean
  canvas_x: number
  canvas_y: number
  canvas_color?: string
  remark: string
  total_ports: number
  used_ports: number
  cards_summary: string
  chassis_cards: DeviceChassisCard[]
  lpu_slots: string[] | null
  u_conflict: boolean
  u_conflict_detail: string
  created_at: string
  updated_at: string
}

export interface DeviceInterface {
  id: string
  device_id: string
  slot_no: string
  interface_spec_code: string
  port_name: string
  port_index: number
  connector: string
  port_rate: string
  supported_rates: string[]
  port_role: string
  occupied_link_id: string | null
  peer_summary: string
}

export type LinkUsageType = 'peer-link' | 'dad' | 'stack-link' | 'normal' | 'mgmt' | 'console'

export type LinkTagMatchMode = 'any' | 'all'

/** Link coloring is tag-only: one link_tag condition per rule, combining tags with OR (any) or AND (all). */
export interface LinkColorCondition {
  type: 'link_tag'
  mode: LinkTagMatchMode
  tags: string[]
}

export interface LinkColorRule {
  id: string
  name: string
  enabled: boolean
  color: string
  legend_label: string
  conditions: LinkColorCondition[]
}

export interface LinkColorRulesConfig {
  schema_version: number
  rules: LinkColorRule[]
  legend: { only_matched: boolean }
}

// Server-issued evidence; remark text never grants confirmation.
export interface LinkMediaConfirmation {
  version: number
  fingerprint: string
  errors: string[]
  confirmed_at: string
}

export interface ProjectLink {
  id: string
  /** Link-owned tags. Older mocks may omit this field; API responses always return an array. */
  tags?: string[]
  src_device_id: string
  src_interface_id: string
  dst_device_id: string
  dst_interface_id: string
  part_category: string
  src_optic_type: string
  dst_optic_type: string
  fiber_type: string
  cable_length: number | null
  link_group: string
  link_usage: LinkUsageType
  space_type: 'intra_cabinet' | 'cross_cabinet' | 'cross_room' | 'unknown'
  is_cross_room: string
  is_cross_cabinet: string
  remark: string
  created_at: string
  updated_at: string

  src_hostname: string
  src_model: string
  src_region: string
  src_room: string
  src_cabinet: string
  src_u_text: string
  src_port_name: string
  src_connector: string
  src_port_rate: string
  src_supported_rates: string[]
  src_interface_spec_code?: string
  src_port_role?: string

  dst_hostname: string
  dst_model: string
  dst_region: string
  dst_room: string
  dst_cabinet: string
  dst_u_text: string
  dst_port_name: string
  dst_connector: string
  dst_port_rate: string
  dst_supported_rates: string[]
  dst_interface_spec_code?: string
  dst_port_role?: string

  media_warning: string
  media_confirmation?: LinkMediaConfirmation | null
}

export interface RackDeviceSlot {
  device_id: string
  hostname: string
  model: string
  category: string
  form_factor: string
  role: string
  u_start: number
  u_end: number
  u_height: number
  rack_slot?: 'full' | 'left' | 'right' | string
  power_w?: number
  weight_kg?: number
  mgmt_ip: string
  has_conflict: boolean
}

export interface ProjectCabinet {
  id: string
  region: string
  room: string
  cabinet: string
  total_u: number
  sort_order: number
  remark: string
  max_power_w?: number
  max_weight_kg?: number
  total_power_w?: number
  total_weight_kg?: number
  used_u: number
  device_count: number
  has_conflict: boolean
  conflicts: string[]
  devices: RackDeviceSlot[]
}

export interface CreateCabinetRequest {
  region?: string
  room: string
  cabinet: string
  total_u?: number
  sort_order?: number
  remark?: string
  max_power_w?: number
  max_weight_kg?: number
}

export interface UpdateCabinetRequest {
  region?: string
  room?: string
  cabinet?: string
  total_u: number
  sort_order: number
  remark: string
  force?: boolean
  max_power_w?: number
  max_weight_kg?: number
}

export interface DeleteCabinetResult {
  deleted: boolean
  evicted_devices: number
  cabinet_label: string
}

/** Direct batch edit for selected links (mirrors device batch attribute editing); never changes cable_length. */
export interface BatchUpdateLinkAttributesRequest {
  link_ids: string[]
  /** Present = set usage; absent = keep. */
  link_usage?: LinkUsageType
  /** Present = set group ('' clears); absent = keep. */
  link_group?: string
  /** Present = set remark ('' clears); absent = keep. */
  remark?: string
  tag_op?: 'append' | 'remove' | 'replace'
  tags?: string[]
  /** When true, replace part category / optics / fiber type as one media bundle. */
  update_media?: boolean
  part_category?: string
  src_optic_type?: string
  dst_optic_type?: string
  fiber_type?: string
  force_override?: boolean
}

export interface BatchUpdateLinkAttributesResult {
  affected_count: number
  media_warnings: string[]
}

export interface OpticsBOMItem {
  optic_type: string
  module_class: string
  rate: string
  connector: string
  total_count: number
  rooms_summary: string
}

export interface OpticsDeviceDetailItem {
  room: string
  hostname: string
  model: string
  optic_type: string
  count: number
}

export interface OpticsRoomSummaryItem {
  room: string
  optic_type: string
  count: number
}

export interface CableRoomSummaryItem {
  room: string
  fiber_type: string
  count: number
  total_meters: number
  has_length: boolean
}

export interface CablePurchaseBOMItem {
  fiber_type: string
  length_label: string
  length_val: number | null
  space_label: string
  count: number
  total_meters: number
  planned_meters?: number
  rounded?: boolean
}

export interface CrossRoomRouteItem {
  endpoint_a: string
  endpoint_b: string
  fiber_type: string
  length_label: string
  count: number
  total_meters: number
  usage_summary: string
}

export interface CrossCabinetRouteItem {
  room: string
  cabinet_pair: string
  fiber_type: string
  length_label: string
  count: number
  total_meters: number
}

export interface DevicePurchaseBOMItem {
  vendor: string
  category: string
  form_factor: string
  model: string
  u_height: number
  total_count: number
  new_count: number
  reused_count: number
  relocated_count: number
  retired_count: number
  rooms_summary: string
}

export interface LinecardPurchaseBOMItem {
  card_model: string
  total_count: number
  new_count: number
  old_count: number
  retired_count: number
  placements_summary: string
}

export interface BOMSummaryResponse {
  optics_totals: OpticsBOMItem[]
  optics_by_room?: OpticsRoomSummaryItem[]
  optics_by_device: OpticsDeviceDetailItem[]
  cable_purchase: CablePurchaseBOMItem[]
  cable_by_room?: CableRoomSummaryItem[]
  cross_room_routes: CrossRoomRouteItem[]
  cross_cabinet_routes: CrossCabinetRouteItem[]
  device_purchase?: DevicePurchaseBOMItem[]
  accessory_purchase?: DevicePurchaseBOMItem[]
  linecard_purchase?: LinecardPurchaseBOMItem[]
  total_devices_count?: number
  total_linecards_count?: number
  total_optics_count: number
  total_cables_count: number
  missing_length_count: number
  media_warning_count: number
}

export interface ExcelImportReport {
  created_count: number
  updated_count: number
  auto_placed_count?: number
  u_conflict_count: number
  chassis_pending: number
  media_warnings: string[]
  row_errors: string[]
}

export interface ProjectRoomItem {
  name: string
  region: string
  remark: string
}

export interface TitleBlockConfig {
  company: string
  designer: string
  reviewer: string
  approver: string
  drawing_title: string
  drawing_no: string
  date?: string
  logo_data_url: string
}

export interface ProjectSettings {
  regions: string[]
  rooms: ProjectRoomItem[]
  suggested_regions?: string[]
  suggested_rooms?: ProjectRoomItem[]
  default_region: string
  default_room: string
  default_rack_u: number
  setup_completed: boolean
  health_disabled_rules?: string[]
  hostname_regex?: string
  mgmt_subnet_cidr?: string
  default_gateway_policy?: 'first' | 'last'
  enable_vlan_domains?: boolean
  vlan_ranges?: VLANRangeRule[]
  auto_round_cable_length?: boolean
  standard_cable_lengths?: Record<string, number[]>
  title_block?: TitleBlockConfig
  tag_colors?: Record<string, string>
  link_color_rules?: LinkColorRulesConfig
  allowed_template_ids?: string[]
  allowed_optic_models?: string[]
  template_scope_restricted?: boolean
  optic_scope_restricted?: boolean
  media_warnings?: string[]
}

export interface UpdateProjectSettingsPayload extends Partial<ProjectSettings> {
  apply_rack_u_to_all?: boolean
  region_renames?: Record<string, string>
  room_renames?: Record<string, string>
  reset_template_scope?: boolean
  reset_optic_scope?: boolean
}

export interface TopologyRestoreOptions {
  layout_mode: 'smart_hierarchy' | 'preserve_existing'
  replace_existing_links: boolean
}

export interface MissingDeviceIssue {
  hostname: string
  occurrence_count: number
  row_numbers: number[]
  sample_ports: string[]
}

export interface UnreadyChassisIssue {
  device_id: string
  hostname: string
  model: string
  row_numbers: number[]
}

export interface LinkPlanRowIssue {
  row_no: number
  issue_type: 'port_not_found' | 'duplicate_port_in_sheet' | 'port_occupied_in_project' | 'invalid_row' | string
  endpoint_desc: string
  message: string
}

export interface LinkPlanPreviewItem {
  row_no: number
  action: 'create' | 'update' | string
  existing_link_id?: string
  src_device_id: string
  src_hostname: string
  src_interface_id: string
  src_port_name: string
  src_port_rate: string
  target_src_rate?: string
  dst_device_id: string
  dst_hostname: string
  dst_interface_id: string
  dst_port_name: string
  dst_port_rate: string
  target_dst_rate?: string
  part_category: string
  src_optic_type: string
  dst_optic_type: string
  fiber_type: string
  cable_length: number | null
  link_group: string
  link_usage: LinkUsageType
  space_type: 'intra_cabinet' | 'cross_cabinet' | 'cross_room' | 'unknown'
  is_cross_room: string
  is_cross_cabinet: string
  remark: string
}

export interface TopologyPlanPreviewResponse {
  can_restore: boolean
  sheet_name: string
  total_rows_parsed: number
  valid_link_count: number
  create_count: number
  update_count: number
  involved_device_count: number
  new_canvas_device_count: number
  summary_message: string
  missing_devices: MissingDeviceIssue[]
  unready_chassis: UnreadyChassisIssue[]
  row_issues: LinkPlanRowIssue[]
  warnings: string[]
  items: LinkPlanPreviewItem[]
}

export interface TopologyRestoreResult {
  preview: TopologyPlanPreviewResponse
  created_links: number
  updated_links: number
  placed_devices: number
  layout_devices: number
  rate_adjusted_ports: number
  summary_message: string
  maintenance_warnings?: string[]
}

export interface OpticModuleDict {
  model: string
  rate: string
  connector: string
  fiber_mode: 'MM' | 'SM' | 'BiDi' | 'Copper' | string
  fiber_cores: number
  optical_interface: 'LC' | 'MPO-12' | 'MPO-16' | 'RJ45' | string
  nominal_distance: string
  interop_group: string
  pair_group: string
  is_builtin: boolean
  remark: string
}

export interface FiberTypeDict {
  name: string
  fiber_mode: string
  fiber_cores: number
  optical_interface: string
  is_builtin: boolean
  remark: string
}

export interface BackupItem {
  id: string
  project_id: string
  filename: string
  reason: string
  size_bytes: number
  created_at: string
}

export interface RecycleBinItem {
  id: string
  item_type: 'device' | 'link' | string
  entity_id: string
  batch_id?: string
  title: string
  summary: string
  deleted_at: string
}

export interface RestoreRecycleResult {
  item_type: string
  entity_id: string
  batch_id?: string
  restored_devices?: number
  restored_links: number
  skipped_links: string[]
  message: string
}

export interface DeleteDeviceResult {
  deleted: boolean
  recycle_id: string
  hostname: string
  deleted_link_count: number
}

export interface DeleteLinkResult {
  deleted: boolean
  recycle_id: string
  summary: string
}

export interface ProjectInterfaceRow {
  id: string
  device_id: string
  hostname: string
  device_model: string
  device_role: string
  region: string
  room: string
  cabinet: string
  slot_no: string
  interface_spec_code: string
  port_name: string
  port_index: number
  connector: string
  port_rate: string
  supported_rates: string[]
  port_role: string
  occupied_link_id: string | null
  peer_summary: string
  peer_device_id: string
  link_usage: string
  fiber_type: string
  cable_length: number | null
}

export type KeywordMode = 'text' | 'regex'
export type FilterMatchScope = 'devices' | 'links' | 'oob'
export interface FilterMatchesResult {
  scope: FilterMatchScope
  keyword_mode: KeywordMode
  ids: string[]
}

export interface ProjectInterfacesFilter {
  keyword_field?: import('@/utils/keyword_fields').PortKeywordField
  keyword_mode?: KeywordMode
  tags?: string[]
  tag?: string
  tag_mode?: TagFilterMode
  keyword?: string
  device_id?: string
  room?: string
  role?: string
  port_rate?: string
  connector?: string
  port_role?: string
  occupied?: '' | 'free' | 'used'
  col_filters?: Record<string, string[]>
  sort_by?: string
  sort_order?: 'asc' | 'desc'
  page?: number
  page_size?: number
}

export interface PortColumnValueOption {
  value: string
  label: string
  count: number
}

export interface ProjectInterfaceColumnValues {
  column: string
  items: PortColumnValueOption[]
  total_distinct: number
  truncated: boolean
}

export interface ProjectInterfacesPage {
  items: ProjectInterfaceRow[]
  total: number
  free_count: number
  page: number
  page_size: number
  available_rates: string[]
  available_connectors: string[]
}

export interface BatchDeleteDevicesPreview {
  device_count: number
  devices_with_links: number
  affected_link_count: number
  device_hostnames_sample: string[]
}

export interface BatchDeleteDevicesResult {
  deleted_device_count: number
  deleted_link_count: number
  batch_id: string
  summary: string
  maintenance_warnings?: string[]
}

export interface BatchDeleteLinksPreview {
  link_count: number
  freed_port_count: number
  affected_device_count: number
}

export interface BatchDeleteLinksResult {
  deleted_link_count: number
  batch_id: string
  summary: string
}

export interface HealthCheckIssue {
  rule_id: string
  rule_name: string
  severity: 'error' | 'warning' | 'info'
  object_type: 'device' | 'link' | 'rack' | 'project'
  object_id: string
  object_name: string
  message: string
  fix_action: string
  fix_label: string
}

export interface HealthCheckSummary {
  error_count: number
  warning_count: number
  info_count: number
  passed: boolean
  disabled_rules: string[]
  issues: HealthCheckIssue[]
}

export interface LLDExportOptions {
  topology_png_data_url?: string
  include_health_sheet?: boolean
  include_port_alloc_sheet?: boolean
  include_cable_labels_sheet?: boolean
  include_network_sheets?: boolean
  optic_spare_ratio?: number
  cable_spare_ratio?: number
}

export interface DeliveryPackageOptions extends LLDExportOptions {
  topology_svg_markup?: string
  paper_size?: string
  include_pdf?: boolean
}

export interface MoveDeviceRackSlotRequest {
  region: string
  room: string
  cabinet: string
  u_start: number
  rack_slot?: 'full' | 'left' | 'right' | string
}

export interface ProjectSnapshot {
  project: ProjectRegistry
  devices: ProjectDevice[]
  links: ProjectLink[]
  racks: ProjectCabinet[]
  bom: BOMSummaryResponse
  settings: ProjectSettings
  health: HealthCheckSummary | null
  canvas: CanvasState | null
}

export interface FieldDiff {
  field: string
  label: string
  before: string
  after: string
}

export interface DeviceDiffItem {
  action: 'added' | 'removed' | 'modified' | string
  hostname: string
  model: string
  summary: string
  changes?: FieldDiff[]
}

export interface LinkDiffItem {
  action: 'added' | 'removed' | 'modified' | string
  key: string
  summary: string
  changes?: FieldDiff[]
}

export interface DesignDiffReport {
  base_id: string
  target_id: string
  base_label: string
  target_label: string
  added_devices: number
  removed_devices: number
  modified_devices: number
  added_links: number
  removed_links: number
  modified_links: number
  device_diffs: DeviceDiffItem[]
  link_diffs: LinkDiffItem[]
}

export interface ExportHistoryItem {
  id: string
  filename: string
  kind: string
  size_bytes: number
  created_at: string
  summary: string
}

export interface StarterTemplateInfo {
  id: string
  name: string
  description: string
  device_count: number
  link_count: number
  tags: string[]
}

export type CanvasAnnotationKind = 'text' | 'box' | 'cloud' | 'internet' | 'isp' | 'existing_net'

export interface CanvasAnnotation {
  id: string
  kind: CanvasAnnotationKind
  title: string
  content: string
  x: number
  y: number
  width: number
  height: number
  bg_color: string
  border_color: string
  text_color: string
  linked_device_id: string
  link_label: string
  z_index: number
  created_at: string
  updated_at: string
}

export interface CanvasLayoutSummary {
  id: string
  name: string
  description: string
  device_count: number
  visible_device_count?: number
  filter_summary?: string
  sort_order?: number
  created_at: string
  updated_at: string
}

export interface CanvasLayoutPosition {
  device_id: string
  on_canvas: boolean
  canvas_x: number
  canvas_y: number
  canvas_color: string
}

export interface CanvasLayoutDetail {
  summary: CanvasLayoutSummary
  positions: CanvasLayoutPosition[]
  annotations: CanvasAnnotation[]
  prefs: Record<string, any> | null
}

export interface SaveCanvasLayoutRequest {
  name: string
  description?: string
  prefs?: Record<string, any> | null
  overwrite_id?: string
}

export interface UpdateCanvasLayoutRequest {
  name?: string
  description?: string
  update_snapshot?: boolean
  prefs?: Record<string, any> | null
}

export interface ApplyCanvasLayoutResult {
  layout: CanvasLayoutSummary
  applied_devices: number
  skipped_devices: number
  prefs?: Record<string, any> | null
}

export interface CanvasState {
  prefs?: Record<string, any> | null
  active_layout_id?: string
  layouts?: CanvasLayoutSummary[]
  annotations: CanvasAnnotation[]
}

export interface BatchCreateDeviceItem {
  tags?: string[]
  hostname: string
  region: string
  room: string
  cabinet: string
  u_start: number | null
  u_height: number
  rack_slot?: 'full' | 'left' | 'right' | string
  mgmt_ip: string
  serial_no: string
  remark: string
}

export interface BatchCreateDevicesRequest {
  tags?: string[]
  template_id: string
  role: string
  tier: string
  status: DeviceStatus
  on_canvas: boolean
  items: BatchCreateDeviceItem[]
}

export interface BatchCreateDevicesResult {
  created_count: number
  auto_placed_count: number
  devices: ProjectDevice[]
}

export interface BatchCreatePreviewRow {
  idx: number
  hostname: string
  region: string
  room: string
  cabinet: string
  u_start: number | null
  u_height: number
  rack_slot?: 'full' | 'left' | 'right' | string
  cabinet_total_u: number
  mgmt_ip: string
  conflict: boolean
  issue: string
}

export interface BatchCreateDevicesPreview {
  can_create: boolean
  total_count: number
  conflict_count: number
  rows: BatchCreatePreviewRow[]
}

export interface BatchUpdateDevicesRequest {
  device_ids: string[]
  tags?: string[]
  tag_op?: 'append' | 'remove' | 'replace'
  region?: string
  room?: string
  cabinet?: string
  role?: string
  tier?: string
  status?: DeviceStatus
  clear_rack?: boolean
  clear_u_start?: boolean
  clear_u_start_on_move?: boolean
  u_height?: number
  rack_slot?: 'full' | 'left' | 'right' | string
  power_w?: number
  weight_kg?: number
  canvas_color?: string
}

export interface BatchCloneDevicesRequest {
  device_ids: string[]
  count_per_device: number
  place_on_canvas: boolean
}

export interface BatchCloneDevicesResult {
  cloned_count: number
  devices: ProjectDevice[]
}

export interface SlotCardConfigInput {
  slot_no: string
  card_template_id: string
}

export interface BatchChassisCardsRequest {
  device_ids: string[]
  slots: SlotCardConfigInput[]
}

export interface BatchChassisCardsResult {
  updated_count: number
  devices: ProjectDevice[]
}

export interface ExcelImportPreviewRow {
  tags?: string[]
  row_no: number
  action: 'create' | 'update' | 'error'
  hostname: string
  model: string
  location: string
  status: string
  u_conflict: boolean
  message: string
}

export interface ExcelImportPreviewResponse {
  can_import: boolean
  sheet_name: string
  create_count: number
  update_count: number
  error_count: number
  u_conflict_count: number
  chassis_pending: number
  rows: ExcelImportPreviewRow[]
  row_errors: string[]
}

export interface PortAliasDict {
  alias: string
  canonical: string
  vendor: string
  is_builtin: boolean
  remark: string
}

export interface DeviceCenterPack {
  format_version: string
  exported_at: string
  app_version: string
  templates: DeviceTemplate[]
  linecards: LinecardTemplate[]
  optic_modules: OpticModuleDict[]
  fiber_types: FiberTypeDict[]
  port_aliases: PortAliasDict[]
}

export interface ImportDevicePackResult {
  imported_templates: number
  imported_linecards: number
  imported_optics: number
  imported_fibers: number
  imported_aliases: number
  skipped_count: number
  warnings: string[]
}

export interface SwitchInterfaceRateResult {
  updated: boolean
  affected_link_id?: string
  affected_link_summary?: string
  warnings?: string[]
}

export interface AllocateMgmtIPRequest {
  cidr: string
  start_ip?: string
  device_ids?: string[]
  overwrite?: boolean
  dry_run?: boolean
}

export interface AllocateMgmtIPItem {
  device_id: string
  hostname: string
  mgmt_ip: string
  old_mgmt_ip?: string
  action?: 'assign' | 'skip'
  reason?: string
}

export interface AllocateMgmtIPResult {
  assigned_count: number
  skipped_count: number
  dry_run?: boolean
  assignments: AllocateMgmtIPItem[]
  items?: AllocateMgmtIPItem[]
}

export interface TableExportQuery {
  keyword_field?: import('@/utils/keyword_fields').KeywordField
  keyword_mode?: KeywordMode
  device_id?: string
  port_rate?: string
  connector?: string
  occupied?: '' | 'free' | 'used'
  role?: string
  port_role?: string
  tags?: string[]
  tag_mode?: TagFilterMode
  link_tag_scope?: 'either' | 'both'
  keyword?: string
  usage?: string
  oob_only_missing?: boolean
  oob_only_missing_ip?: boolean
  region?: string
  room?: string
  cabinet?: string
  category?: string
  form_factor?: string
  tier?: string
  status?: string
  on_canvas?: string
  kpi_preset?: string
  space_type?: string
  fiber_type?: string
  only_missing_length?: boolean
  only_media_warning?: boolean
  col_filters?: Record<string, string[]>
  sort_by?: string
  sort_order?: 'asc' | 'desc'
}

export interface ChangeTemplatePortMapping {
  link_id: string
  link_side: 'src' | 'dst'
  peer_summary: string
  old_interface_id: string
  old_port_name: string
  old_port_rate: string
  old_connector: string
  new_port_name: string
  new_port_rate: string
  new_connector: string
  match_reason: string
}

export interface ChangeTemplateUnmatchedLink {
  link_id: string
  link_side: 'src' | 'dst'
  peer_summary: string
  old_interface_id: string
  old_port_name: string
  old_port_rate: string
  old_connector: string
  reason: string
}

export interface ChangeTemplateTargetPort {
  port_name: string
  connector: string
  port_rate: string
  supported_rates: string[]
  port_role: string
}

export interface ChangeTemplatePreview {
  device_id: string
  hostname: string
  old_model: string
  old_u_height: number
  new_template_id: string
  new_model: string
  new_u_height: number
  target_is_chassis: boolean
  can_migrate_safely: boolean
  matched_mappings: ChangeTemplatePortMapping[]
  unmatched_links: ChangeTemplateUnmatchedLink[]
  available_target_ports: ChangeTemplateTargetPort[]
  warnings: string[]
}

export interface ChangeDeviceTemplateRequest {
  new_template_id: string
  manual_mappings?: Record<string, string>
  update_u_height: boolean
  delete_unmatched_links: boolean
}

export interface ChangeTemplateResult {
  device: ProjectDevice
  migrated_links: number
  deleted_links: number
  warnings: string[]
}

// ---------- L2 / L3 Network Planning (Schema v11) ----------

export interface VLANRangeRule {
  name: string
  start: number
  end: number
  purpose: string
  color?: string
}

export interface ProjectVRF {
  id: string
  name: string
  display_name: string
  rd: string
  rt_import: string
  rt_export: string
  color: string
  is_default: boolean
  remark: string
  device_ids: string[]
  device_count: number
  vlan_count: number
  prefix_count: number
  ip_count: number
  created_at?: string
  updated_at?: string
}

export interface ProjectVLAN {
  id: string
  vlan_domain: string
  vlan_id: number
  name: string
  display_name: string
  purpose: string
  vrf_id: string
  vrf_name?: string
  vrf_color?: string
  is_l2_only: boolean
  status: string
  color: string
  tags: string[]
  remark: string
  prefix_count: number
  primary_cidr?: string
  gateway_ip?: string
  gateway_mode?: string
  device_count: number
  link_count: number
  created_at?: string
  updated_at?: string
}

export interface BatchCreateVLANRequest {
  vlan_domain?: string
  start_id: number
  end_id: number
  step?: number
  name_template?: string
  display_template?: string
  purpose?: string
  vrf_id?: string
  is_l2_only?: boolean
  status?: string
  remark?: string
  parent_prefix_id?: string
  subnet_prefix_len?: number
  gateway_policy?: 'first' | 'last'
}

export interface BatchCreateVLANResult {
  created_vlans: number
  skipped_vlans: number
  created_prefixes: number
  vlans: ProjectVLAN[]
}

export interface VLANTraceLink {
  link_id: string
  src_device_id: string
  dst_device_id: string
  src_mode: string
  dst_mode: string
  src_allows: boolean
  dst_allows: boolean
  status: string
  reason?: string
}

export interface VLANTraceGateway {
  device_id: string
  hostname: string
  l3_interface_id: string
  if_name: string
  ip_addr: string
  prefix_len: number
  gateway_mode: string
  member_role?: string
  virtual_ip?: string
  vrf_id: string
}

export interface VLANTraceResult {
  vlan_ref_id: string
  vlan_domain: string
  vlan_id: number
  vlan_name: string
  vlan_color: string
  device_ids: string[]
  carrying_links: VLANTraceLink[]
  fault_links: VLANTraceLink[]
  gateways: VLANTraceGateway[]
  island_count: number
  islands: string[][]
}

export interface FreePrefixGap {
  cidr: string
  prefix_len: number
  size: number
  max_sub_24: number
}

export interface ProjectIPPrefix {
  id: string
  vrf_id: string
  vrf_name?: string
  vrf_color?: string
  parent_id: string | null
  cidr: string
  ip_version: number
  prefix_len: number
  node_type: 'container' | 'subnet' | 'p2p_pool' | 'loopback_pool' | 'mgmt_pool'
  status: 'active' | 'reserved' | 'deprecated'
  name: string
  vlan_id: string | null
  vlan_number?: number
  vlan_name?: string
  gateway_ip: string
  gateway_mode: 'single' | 'vrrp' | 'anycast' | 'none'
  dhcp_mode: 'none' | 'local_pool' | 'relay'
  dhcp_range: string
  region: string
  room: string
  remark: string
  usable_hosts: number
  allocated_count: number
  utilization: number
  child_count: number
  free_gaps?: FreePrefixGap[]
  children?: ProjectIPPrefix[]
  created_at?: string
  updated_at?: string
}

export interface PrefixSplitDemandItem {
  name: string
  needed_hosts: number
  node_type: string
}

export interface PrefixSplitRequest {
  mode: 'equal' | 'vlsm'
  target_prefix_len?: number
  demands?: PrefixSplitDemandItem[]
  name_prefix?: string
}

export interface PrefixSplitPlanItem {
  cidr: string
  prefix_len: number
  name: string
  node_type: string
  usable_hosts: number
  needed_hosts?: number
}

export interface PrefixSplitPreview {
  parent_id: string
  parent_cidr: string
  items: PrefixSplitPlanItem[]
  remaining: FreePrefixGap[]
}

export interface PrefixMergeRequest {
  prefix_ids: string[]
}

export interface ProjectIPAddress {
  id: string
  vrf_id: string
  vrf_name?: string
  prefix_id: string | null
  prefix_cidr?: string
  ip_addr: string
  prefix_len: number
  ip_version: number
  role: 'host' | 'gateway' | 'vip_vrrp' | 'anycast_gw' | 'loopback' | 'mgmt' | 'p2p' | 'reserved'
  status: 'active' | 'reserved' | 'dhcp' | 'deprecated'
  device_id: string | null
  hostname?: string
  l3_interface_id: string | null
  l3_if_name?: string
  gateway_group_id: string | null
  owner_label: string
  is_secondary: boolean
  remark: string
  created_at?: string
  updated_at?: string
}

export interface AllocateNextIPRequest {
  prefix_id: string
  mode: 'single' | 'p2p_30' | 'p2p_31'
  role?: string
  status?: string
  device_id?: string
  owner_label?: string
  remark?: string
  gateway_policy?: 'first' | 'last'
}

export interface AllocateNextIPResult {
  allocated_prefix?: ProjectIPPrefix
  addresses: ProjectIPAddress[]
}

export interface DevicePortL2L3Config {
  id?: string
  device_id: string
  hostname?: string
  target_type: 'interface' | 'lag'
  target_id: string
  target_name?: string
  port_mode: 'unconfigured' | 'l2_access' | 'l2_trunk' | 'l2_hybrid' | 'l3_routed' | 'l3_subif_parent' | 'peer_link' | 'dad' | 'stack' | 'oob_mgmt'
  pvid_vlan_id?: number | null
  vlan_domain: string
  allowed_vlans_expr: string
  untagged_vlans_expr: string
  tagged_vlans_expr: string
  stp_edge: boolean
  mtu?: number | null
  description: string
  updated_at?: string
}

export interface DeviceLAG {
  id: string
  device_id: string
  hostname?: string
  lag_name: string
  lag_mode: 'lacp_static' | 'manual' | 'lacp_dynamic'
  mlag_id?: number | null
  description: string
  remark: string
  member_ports: string[]
  member_count: number
  config?: DevicePortL2L3Config
}

export interface DeviceL3Interface {
  id: string
  device_id: string
  hostname?: string
  if_type: 'vlanif' | 'routed_port' | 'routed_lag' | 'sub_interface' | 'loopback' | 'mgmt'
  if_name: string
  vrf_id: string
  vrf_name?: string
  vrf_color?: string
  vlan_ref_id: string | null
  vlan_number?: number
  dot1q_vlan_id?: number | null
  physical_interface_id: string | null
  physical_port_name?: string
  lag_id: string | null
  lag_name?: string
  purpose: string
  mtu?: number | null
  description: string
  ip_addresses: ProjectIPAddress[]
  created_at?: string
  updated_at?: string
}

export interface BatchLoopbackRequest {
  prefix_id: string
  device_ids: string[]
  if_name?: string
  purpose?: string
}

export interface GatewayGroupMember {
  group_id?: string
  device_id: string
  hostname?: string
  l3_interface_id: string
  if_name?: string
  member_role: 'master' | 'backup' | 'active_active'
  priority?: number | null
  preempt: boolean
  ip_addr?: string
}

export interface GatewayGroup {
  id: string
  vlan_ref_id: string | null
  vlan_number?: number
  vlan_name?: string
  prefix_id: string | null
  prefix_cidr?: string
  vrf_id: string
  vrf_name?: string
  mode: 'vrrp' | 'hsrp' | 'anycast'
  vrid?: number | null
  virtual_ip: string
  remark: string
  members: GatewayGroupMember[]
  created_at?: string
  updated_at?: string
}

export interface HADomainMember {
  device_id: string
  hostname?: string
  role: 'primary' | 'secondary' | 'member'
  priority?: number | null
}

export interface HADomain {
  id: string
  name: string
  domain_type: 'mlag' | 'stack' | 'vrrp_pair'
  domain_id_num?: number | null
  members: HADomainMember[]
  peer_link_group: string
  dad_ip_info: string
  virtual_mac: string
  remark: string
}

export interface QuickLinkL2L3ConfigRequest {
  template: 'l2_trunk' | 'l2_access' | 'l3_p2p' | 'l3_subif_trunk'
  vlan_domain?: string
  allowed_vlans_expr?: string
  pvid_vlan_id?: number | null
  access_vlan_id?: number | null
  access_side?: 'src' | 'dst' | 'both'
  assign_peer_ip?: boolean
  vrf_id?: string
  p2p_pool_id?: string
  p2p_cidr?: string
  p2p_mask_len?: number
  src_ip?: string
  dst_ip?: string
  subif_side?: 'src' | 'dst'
  stp_edge?: boolean
  mtu?: number | null
}

export interface QuickLinkL2L3ConfigResult {
  link_id: string
  template: string
  src_target: string
  dst_target: string
  allocated_cidr?: string
  src_ip?: string
  dst_ip?: string
  created_sub_ifs?: number
  summary_message: string
}

export interface BootstrapNetworkRequest {
  sync_lags: boolean
  sync_ha_domains: boolean
  sync_mgmt_ips: boolean
  loopback_pool_id?: string
  loopback_tiers?: string[]
}

export interface BootstrapNetworkResult {
  created_lags: number
  created_ha_domains: number
  created_prefixes: number
  synced_mgmt_ips: number
  created_loopbacks: number
  messages: string[]
}

export interface NetworkExcelIssue {
  sheet: string
  row_no: number
  level: 'error' | 'warning'
  message: string
}

export interface NetworkExcelImportPreview {
  can_import: boolean
  vlan_rows: number
  prefix_rows: number
  issues: NetworkExcelIssue[]
  summary_message: string
}

export interface NetworkExcelImportResult {
  created_vlans: number
  updated_vlans: number
  created_prefixes: number
  updated_prefixes: number
  created_vrfs: number
}

export interface ProjectNetworkSnapshot {
  vrfs: ProjectVRF[]
  vlans: ProjectVLAN[]
  prefixes: ProjectIPPrefix[]
  ip_addresses: ProjectIPAddress[]
  lags: DeviceLAG[]
  port_configs: DevicePortL2L3Config[]
  l3_interfaces: DeviceL3Interface[]
  gateway_groups: GatewayGroup[]
  ha_domains: HADomain[]
  has_l2l3_data: boolean
}

export type CanvasViewMode = 'physical' | 'l2_vlan' | 'l3_ip'
