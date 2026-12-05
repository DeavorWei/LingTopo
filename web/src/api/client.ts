import axios from 'axios'
import { feLogger } from '@/utils/fe_logger'
import type {
  BackupItem,
  BatchLengthFilter,
  BOMSummaryResponse,
  DeliveryPackageOptions,
  DeviceInterface,
  DeviceStatus,
  DeviceTemplate,
  ExcelImportReport,
  ExportHistoryItem,
  FiberTypeDict,
  HealthCheckSummary,
  InterfaceTypeDict,
  LinecardTemplate,
  LLDExportOptions,
  MoveDeviceRackSlotRequest,
  OpticModuleDict,
  PortGroupDef,
  ProjectCabinet,
  ProjectDevice,
  ProjectLink,
  ProjectRegistry,
  ProjectSettings,
  RecycleBinItem,
  RestoreRecycleResult,
  StarterTemplateInfo,
  SystemInfo,
  TitleBlockConfig,
  DesignDiffReport,
  ProjectSnapshot,
  TopologyPlanPreviewResponse,
  TopologyRestoreOptions,
  TopologyRestoreResult,
  UpdateProjectSettingsPayload
} from '@/types/models'

export const CLIENT_ID = 'tab_' + Math.random().toString(36).slice(2, 10)

const http = axios.create({
  baseURL: '/api/v1',
  timeout: 30000,
  headers: {
    'X-Client-ID': CLIENT_ID
  }
})

http.interceptors.response.use(
  (resp) => {
    const body = resp.data
    if (body && typeof body === 'object' && 'code' in body) {
      if (body.code !== 0) {
        const msg = body.message || '操作失败'
        feLogger.warn('api_client', `Business error on ${resp.config.url}: ${msg}`)
        return Promise.reject(new Error(msg))
      }
      return body.data
    }
    return resp.data
  },
  (err) => {
    const msg = err?.response?.data?.message || err?.message || '网络请求异常'
    feLogger.error('api_client', `HTTP error on ${err?.config?.url}: ${msg}`)
    const wrapped: any = new Error(msg)
    wrapped.status = err?.response?.status
    wrapped.data = err?.response?.data?.data
    return Promise.reject(wrapped)
  }
)

function parseContentDispositionFilename(disposition: string | undefined, fallback: string): string {
  if (!disposition) return fallback
  const utf8Match = disposition.match(/filename\*=UTF-8''([^;]+)/i)
  if (utf8Match && utf8Match[1]) {
    try {
      return decodeURIComponent(utf8Match[1])
    } catch {
      return utf8Match[1]
    }
  }
  const plainMatch = disposition.match(/filename="?([^";]+)"?/i)
  if (plainMatch && plainMatch[1]) {
    return plainMatch[1]
  }
  return fallback
}

function triggerBlobDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  setTimeout(() => URL.revokeObjectURL(url), 3000)
}

export const api = {
  // System
  getSystemInfo: () => http.get<any, SystemInfo>('/system/info'),
  shutdownSystem: () => http.post<any, { shutting_down: boolean }>('/system/shutdown'),

  // Projects
  listProjects: () => http.get<any, ProjectRegistry[]>('/projects'),
  getProject: (pid: string, open = true) =>
    http.get<any, ProjectRegistry>(`/projects/${pid}`, { params: { open: open ? '1' : '0' } }),
  createProject: (payload: Partial<ProjectRegistry>) => http.post<any, ProjectRegistry>('/projects', payload),
  updateProject: (pid: string, payload: Partial<ProjectRegistry>) =>
    http.put<any, ProjectRegistry>(`/projects/${pid}`, payload),
  getProjectSettings: (pid: string) => http.get<any, ProjectSettings>(`/projects/${pid}/settings`),
  updateProjectSettings: (pid: string, payload: UpdateProjectSettingsPayload) =>
    http.put<any, ProjectSettings>(`/projects/${pid}/settings`, payload),
  cloneProject: (pid: string, newName: string) =>
    http.post<any, ProjectRegistry>(`/projects/${pid}/clone`, { new_name: newName }),
  deleteProject: (pid: string) => http.delete<any, { deleted: boolean }>(`/projects/${pid}`),
  importProjectFile: (file: File, name: string, syncCustom: boolean) => {
    const fd = new FormData()
    fd.append('file', file)
    if (name) fd.append('name', name)
    fd.append('sync_custom', syncCustom ? 'true' : 'false')
    return http.post<any, { project: ProjectRegistry; synced_custom_templates: number }>('/projects/import-file', fd)
  },
  downloadProjectFile: (pid: string) => {
    window.open(`/api/v1/projects/${encodeURIComponent(pid)}/export-file`, '_blank')
  },

  // Global Device Center
  listInterfaceTypes: () => http.get<any, InterfaceTypeDict[]>('/device-center/interface-types'),
  reorderInterfaceTypes: (codes: string[]) =>
    http.put<any, InterfaceTypeDict[]>('/device-center/interface-types/reorder', { codes }),
  listTemplates: (params?: { category?: string; form_factor?: string; keyword?: string }) =>
    http.get<any, DeviceTemplate[]>('/device-center/templates', { params }),
  createTemplate: (payload: Partial<DeviceTemplate>) =>
    http.post<any, DeviceTemplate>('/device-center/templates', payload),
  updateTemplate: (tid: string, payload: Partial<DeviceTemplate>) =>
    http.put<any, DeviceTemplate>(`/device-center/templates/${tid}`, payload),
  cloneTemplate: (tid: string, newModel: string) =>
    http.post<any, DeviceTemplate>(`/device-center/templates/${tid}/clone`, { new_model: newModel }),
  deleteTemplate: (tid: string) => http.delete<any, { deleted: boolean }>(`/device-center/templates/${tid}`),
  previewPorts: (portGroups: PortGroupDef[], slotNo = '') =>
    http.post<any, { total: number; port_names: string[] }>('/device-center/preview-ports', {
      port_groups: portGroups,
      slot_no: slotNo
    }),
  listLinecards: () => http.get<any, LinecardTemplate[]>('/device-center/cards'),
  createLinecard: (payload: Partial<LinecardTemplate>) =>
    http.post<any, LinecardTemplate>('/device-center/cards', payload),
  deleteLinecard: (cid: string) => http.delete<any, { deleted: boolean }>(`/device-center/cards/${cid}`),
  listOpticModules: () => http.get<any, OpticModuleDict[]>('/device-center/optic-modules'),
  saveOpticModule: (payload: Partial<OpticModuleDict>) =>
    http.post<any, OpticModuleDict>('/device-center/optic-modules', payload),
  deleteOpticModule: (model: string) =>
    http.delete<any, { deleted: boolean }>('/device-center/optic-modules', { params: { model } }),
  listFiberTypes: () => http.get<any, FiberTypeDict[]>('/device-center/fiber-types'),
  saveFiberType: (payload: Partial<FiberTypeDict>) =>
    http.post<any, FiberTypeDict>('/device-center/fiber-types', payload),
  deleteFiberType: (name: string) =>
    http.delete<any, { deleted: boolean }>('/device-center/fiber-types', { params: { name } }),
  listPortAliases: () => http.get<any, import('@/types/models').PortAliasDict[]>('/device-center/port-aliases'),
  savePortAlias: (payload: Partial<import('@/types/models').PortAliasDict>) =>
    http.post<any, import('@/types/models').PortAliasDict>('/device-center/port-aliases', payload),
  deletePortAlias: (alias: string) =>
    http.delete<any, { deleted: boolean }>('/device-center/port-aliases', { params: { alias } }),
  exportDeviceCenterPack: async (includeBuiltin = false) => {
    const resp = await axios.get('/api/v1/device-center/export-pack', {
      params: { include_builtin: includeBuiltin ? '1' : '0' },
      responseType: 'blob'
    })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_DeviceCenter_Pack.json')
    triggerBlobDownload(resp.data, name)
  },
  importDeviceCenterPack: (file: File, overwrite = false) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('overwrite', overwrite ? 'true' : 'false')
    return http.post<any, import('@/types/models').ImportDevicePackResult>('/device-center/import-pack', fd)
  },
  parseSpecTextToPortGroups: (specText: string) =>
    http.post<any, { port_groups: PortGroupDef[]; warnings: string[] }>('/device-center/parse-spec-text', {
      spec_text: specText
    }),

  // Project Devices & Chassis Linecards
  listDevices: (pid: string) => http.get<any, ProjectDevice[]>(`/projects/${pid}/devices`),
  createDevice: (
    pid: string,
    payload: {
      hostname: string
      template_id: string
      role?: string
      tier?: string
      status?: DeviceStatus
      serial_no?: string
      region?: string
      room?: string
      cabinet?: string
      u_start?: number | null
      u_height?: number
      power_w?: number
      weight_kg?: number
      mgmt_ip?: string
      on_canvas?: boolean
      canvas_x?: number
      canvas_y?: number
      canvas_color?: string
      remark?: string
    }
  ) => http.post<any, ProjectDevice>(`/projects/${pid}/devices`, payload),
  updateDevice: (
    pid: string,
    deviceId: string,
    payload: {
      hostname: string
      role?: string
      tier?: string
      status?: DeviceStatus
      serial_no?: string
      region?: string
      room?: string
      cabinet?: string
      u_start?: number | null
      u_height?: number
      power_w?: number
      weight_kg?: number
      mgmt_ip?: string
      on_canvas?: boolean
      canvas_x?: number
      canvas_y?: number
      canvas_color?: string
      remark?: string
    }
  ) =>
    http.put<any, { device: ProjectDevice; media_warnings: string[] }>(`/projects/${pid}/devices/${deviceId}`, payload),
  deleteDevice: (pid: string, deviceId: string) =>
    http.delete<any, import('@/types/models').DeleteDeviceResult>(`/projects/${pid}/devices/${deviceId}`),
  previewBatchDeleteDevices: (pid: string, deviceIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteDevicesPreview>(`/projects/${pid}/devices/batch-delete/preview`, {
      device_ids: deviceIds
    }),
  batchDeleteDevices: (pid: string, deviceIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteDevicesResult>(`/projects/${pid}/devices/batch-delete`, {
      device_ids: deviceIds
    }),
  previewBatchCreateDevices: (pid: string, payload: import('@/types/models').BatchCreateDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCreateDevicesPreview>(`/projects/${pid}/devices/batch/preview`, payload),
  batchCreateDevices: (pid: string, payload: import('@/types/models').BatchCreateDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCreateDevicesResult>(`/projects/${pid}/devices/batch`, payload),
  batchUpdateDevices: (pid: string, payload: import('@/types/models').BatchUpdateDevicesRequest) =>
    http.patch<any, { updated_count: number; media_warnings: string[] }>(`/projects/${pid}/devices/batch-update`, payload),
  batchCloneDevices: (pid: string, payload: import('@/types/models').BatchCloneDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCloneDevicesResult>(`/projects/${pid}/devices/batch-clone`, payload),
  batchConfigureChassisCards: (pid: string, payload: import('@/types/models').BatchChassisCardsRequest) =>
    http.post<any, import('@/types/models').BatchChassisCardsResult>(
      `/projects/${pid}/devices/batch-chassis-cards`,
      payload
    ),
  configureChassisCards: (pid: string, deviceId: string, slots: { slot_no: string; card_template_id: string }[]) =>
    http.put<any, ProjectDevice>(`/projects/${pid}/devices/${deviceId}/chassis-cards`, { slots }),
  patchPositions: (
    pid: string,
    positions: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[]
  ) => http.patch<any, { updated: number }>(`/projects/${pid}/devices/positions`, { positions }),
  batchUpdateDeviceColors: (pid: string, deviceIds: string[], canvasColor: string) =>
    http.patch<any, { updated: number }>(`/projects/${pid}/devices/colors`, {
      device_ids: deviceIds,
      canvas_color: canvasColor
    }),
  cloneDevice: (pid: string, deviceId: string, offsetX = 40, offsetY = 40) =>
    http.post<any, ProjectDevice>(`/projects/${pid}/devices/${deviceId}/clone`, {
      offset_x: offsetX,
      offset_y: offsetY
    }),
  listDeviceInterfaces: (pid: string, deviceId: string) =>
    http.get<any, DeviceInterface[]>(`/projects/${pid}/devices/${deviceId}/interfaces`),
  listProjectInterfaces: (pid: string, filter: import('@/types/models').ProjectInterfacesFilter) =>
    http.get<any, import('@/types/models').ProjectInterfacesPage>(`/projects/${pid}/interfaces`, {
      params: filter
    }),
  switchInterfaceRate: (pid: string, interfaceId: string, portRate: string, confirmLinked = false) =>
    http.patch<any, import('@/types/models').SwitchInterfaceRateResult>(`/projects/${pid}/interfaces/${interfaceId}`, {
      port_rate: portRate,
      confirm_linked: confirmLinked
    }),
  allocateMgmtIP: (pid: string, payload: import('@/types/models').AllocateMgmtIPRequest) =>
    http.post<any, import('@/types/models').AllocateMgmtIPResult>(`/projects/${pid}/devices/allocate-mgmt-ip`, payload),
  previewChangeDeviceTemplate: (pid: string, deviceId: string, newTemplateId: string) =>
    http.post<any, import('@/types/models').ChangeTemplatePreview>(
      `/projects/${pid}/devices/${deviceId}/change-template/preview`,
      { new_template_id: newTemplateId }
    ),
  changeDeviceTemplate: (
    pid: string,
    deviceId: string,
    payload: import('@/types/models').ChangeDeviceTemplateRequest
  ) =>
    http.post<any, import('@/types/models').ChangeTemplateResult>(
      `/projects/${pid}/devices/${deviceId}/change-template`,
      payload
    ),

  // Links & Batch Cable Length
  listLinks: (pid: string) => http.get<any, ProjectLink[]>(`/projects/${pid}/links`),
  createLinks: (
    pid: string,
    links: {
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
      link_usage: string
      remark: string
      force_override?: boolean
    }[]
  ) => http.post<any, ProjectLink[]>(`/projects/${pid}/links`, { links }),
  updateLink: (pid: string, linkId: string, payload: Record<string, any>) =>
    http.put<any, ProjectLink>(`/projects/${pid}/links/${linkId}`, payload),
  deleteLink: (pid: string, linkId: string) =>
    http.delete<any, import('@/types/models').DeleteLinkResult>(`/projects/${pid}/links/${linkId}`),
  previewBatchDeleteLinks: (pid: string, linkIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteLinksPreview>(`/projects/${pid}/links/batch-delete/preview`, {
      link_ids: linkIds
    }),
  batchDeleteLinks: (pid: string, linkIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteLinksResult>(`/projects/${pid}/links/batch-delete`, {
      link_ids: linkIds
    }),
  previewBatchLength: (pid: string, filter: BatchLengthFilter) =>
    http.post<any, { count: number; links: ProjectLink[] }>(`/projects/${pid}/links/batch-length/preview`, filter),
  applyBatchLength: (pid: string, filter: BatchLengthFilter) =>
    http.patch<any, { affected_count: number }>(`/projects/${pid}/links/batch-length`, filter),
  previewBatchLinkUpdate: (pid: string, filter: BatchLengthFilter) =>
    http.post<any, { count: number; links: ProjectLink[] }>(`/projects/${pid}/links/batch-update/preview`, filter),
  applyBatchLinkUpdate: (pid: string, payload: import('@/types/models').BatchLinkUpdateRequest) =>
    http.patch<any, { affected_count: number; media_warnings: string[] }>(`/projects/${pid}/links/batch-update`, payload),

  // Racks & BOM
  listRacks: (pid: string) => http.get<any, ProjectCabinet[]>(`/projects/${pid}/racks`),
  createRack: (pid: string, payload: import('@/types/models').CreateCabinetRequest) =>
    http.post<any, ProjectCabinet>(`/projects/${pid}/racks`, payload),
  updateRack: (pid: string, rackId: string, payload: import('@/types/models').UpdateCabinetRequest) =>
    http.put<any, { updated: boolean; media_warnings?: string[] }>(`/projects/${pid}/racks/${rackId}`, payload),
  deleteRack: (pid: string, rackId: string, evictDevices = false) =>
    http.delete<any, import('@/types/models').DeleteCabinetResult>(`/projects/${pid}/racks/${rackId}`, {
      params: { evict_devices: evictDevices }
    }),
  batchUpdateRackU: (pid: string, totalU: number, onlyDefault = false) =>
    http.patch<any, { affected_count: number; total_u: number }>(`/projects/${pid}/racks/batch-u`, {
      total_u: totalU,
      only_default: onlyDefault
    }),
  getBOMSummary: (pid: string) => http.get<any, BOMSummaryResponse>(`/projects/${pid}/stats/bom`),

  // Excel & LLD / PDF Downloads
  downloadExcelTemplate: async (pid: string) => {
    const resp = await axios.get(`/api/v1/projects/${pid}/excel/template`, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_设备导入模板.xlsx')
    triggerBlobDownload(resp.data, name)
  },
  importDevicesExcel: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, ExcelImportReport>(`/projects/${pid}/excel/import`, fd)
  },
  previewDevicesExcel: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, import('@/types/models').ExcelImportPreviewResponse>(`/projects/${pid}/excel/preview`, fd)
  },
  exportTableXLSX: async (
    pid: string,
    tab: string,
    filters?: import('@/types/models').TableExportQuery
  ) => {
    const params: Record<string, string | boolean> = { tab }
    if (filters) {
      for (const [k, v] of Object.entries(filters)) {
        if (v !== undefined && v !== null && v !== '' && v !== false) {
          params[k] = v
        }
      }
    }
    const resp = await axios.get(`/api/v1/projects/${pid}/export/table`, {
      params,
      responseType: 'blob'
    })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], `LingTopo_${tab}.xlsx`)
    triggerBlobDownload(resp.data, name)
  },
  downloadTopologyPlanTemplate: async (pid: string) => {
    const resp = await axios.get(`/api/v1/projects/${pid}/topology-plan/template`, { responseType: 'blob' })
    const name = parseContentDispositionFilename(
      resp.headers['content-disposition'],
      'LingTopo_连线表还原拓扑模板.xlsx'
    )
    triggerBlobDownload(resp.data, name)
  },
  previewTopologyPlan: (pid: string, file: File, opts: TopologyRestoreOptions) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('layout_mode', opts.layout_mode)
    fd.append('replace_existing_links', opts.replace_existing_links ? 'true' : 'false')
    return http.post<any, TopologyPlanPreviewResponse>(`/projects/${pid}/topology-plan/preview`, fd)
  },
  restoreTopologyPlan: (pid: string, file: File, opts: TopologyRestoreOptions) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('layout_mode', opts.layout_mode)
    fd.append('replace_existing_links', opts.replace_existing_links ? 'true' : 'false')
    return http.post<any, TopologyRestoreResult>(`/projects/${pid}/topology-plan/restore`, fd)
  },
  exportLLDWorkbook: async (pid: string, opts: string | LLDExportOptions = '') => {
    const payload: LLDExportOptions =
      typeof opts === 'string' ? { topology_png_data_url: opts } : opts
    const resp = await axios.post(`/api/v1/projects/${pid}/export/lld`, payload, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_LLD台账.xlsx')
    triggerBlobDownload(resp.data, name)
  },
  exportTopologyPDF: async (pid: string, payload: { image_data_url: string; svg_markup: string; paper_size: string }) => {
    const resp = await axios.post(`/api/v1/projects/${pid}/export/pdf`, payload, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_物理拓扑图.pdf')
    triggerBlobDownload(resp.data, name)
  },

  // Health Check (A1) & Backups / Recycle Bin (F1)
  runHealthCheck: (pid: string) => http.get<any, HealthCheckSummary>(`/projects/${pid}/health-check`),
  listBackups: (pid: string) => http.get<any, BackupItem[]>(`/projects/${pid}/backups`),
  createBackup: (pid: string, reason = 'manual') =>
    http.post<any, BackupItem>(`/projects/${pid}/backups`, { reason }),
  restoreBackup: (pid: string, bid: string) =>
    http.post<any, { restored: boolean }>(`/projects/${pid}/backups/${encodeURIComponent(bid)}/restore`),
  deleteBackup: (pid: string, bid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/backups/${encodeURIComponent(bid)}`),
  listRecycleBin: (pid: string) => http.get<any, RecycleBinItem[]>(`/projects/${pid}/recycle-bin`),
  restoreRecycleBinItem: (pid: string, rid: string) =>
    http.post<any, RestoreRecycleResult>(`/projects/${pid}/recycle-bin/${encodeURIComponent(rid)}/restore`),
  purgeRecycleBinItem: (pid: string, rid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/recycle-bin/${encodeURIComponent(rid)}`),
  restoreRecycleBatch: (pid: string, batchId: string) =>
    http.post<any, RestoreRecycleResult>(`/projects/${pid}/recycle-bin/batches/${encodeURIComponent(batchId)}/restore`),
  purgeRecycleBatch: (pid: string, batchId: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/recycle-bin/batches/${encodeURIComponent(batchId)}`),
  emptyRecycleBin: (pid: string) => http.delete<any, { emptied: boolean }>(`/projects/${pid}/recycle-bin`),

  // Canvas Viewport, Preferences, Saved Layouts & Annotations / External Schematic Nodes
  getCanvasState: (pid: string) => http.get<any, import('@/types/models').CanvasState>(`/projects/${pid}/canvas/state`),
  saveCanvasViewport: (pid: string, vp: { tx: number; ty: number; zoom: number }) =>
    http.put<any, { saved: boolean }>(`/projects/${pid}/canvas/viewport`, vp),
  saveCanvasPrefs: (pid: string, prefs: Record<string, any>) =>
    http.put<any, { saved: boolean }>(`/projects/${pid}/canvas/prefs`, prefs),
  listCanvasLayouts: (pid: string) =>
    http.get<any, { layouts: import('@/types/models').CanvasLayoutSummary[]; active_layout_id: string }>(
      `/projects/${pid}/canvas/layouts`
    ),
  saveCanvasLayout: (pid: string, payload: import('@/types/models').SaveCanvasLayoutRequest) =>
    http.post<any, import('@/types/models').CanvasLayoutSummary>(`/projects/${pid}/canvas/layouts`, payload),
  updateCanvasLayout: (pid: string, lid: string, payload: import('@/types/models').UpdateCanvasLayoutRequest) =>
    http.put<any, import('@/types/models').CanvasLayoutSummary>(
      `/projects/${pid}/canvas/layouts/${encodeURIComponent(lid)}`,
      payload
    ),
  applyCanvasLayout: (pid: string, lid: string) =>
    http.post<any, import('@/types/models').ApplyCanvasLayoutResult>(
      `/projects/${pid}/canvas/layouts/${encodeURIComponent(lid)}/apply`
    ),
  deleteCanvasLayout: (pid: string, lid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/canvas/layouts/${encodeURIComponent(lid)}`),
  createAnnotation: (pid: string, payload: Partial<import('@/types/models').CanvasAnnotation>) =>
    http.post<any, import('@/types/models').CanvasAnnotation>(`/projects/${pid}/canvas/annotations`, payload),
  updateAnnotation: (pid: string, aid: string, payload: Partial<import('@/types/models').CanvasAnnotation>) =>
    http.put<any, import('@/types/models').CanvasAnnotation>(`/projects/${pid}/canvas/annotations/${aid}`, payload),
  deleteAnnotation: (pid: string, aid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/canvas/annotations/${aid}`),

  // Phase 5: A5, A6, A10, A11, A12, C7, E1, E3
  getGlobalTitleBlock: () => http.get<any, TitleBlockConfig>('/system/title-block'),
  saveGlobalTitleBlock: (payload: TitleBlockConfig) =>
    http.put<any, TitleBlockConfig>('/system/title-block', payload),
  listStarterTemplates: () => http.get<any, StarterTemplateInfo[]>('/starter-templates'),
  createProjectFromStarter: (payload: {
    starter_id: string
    name: string
    project_code?: string
    customer?: string
    author?: string
    version?: string
    description?: string
  }) => http.post<any, ProjectRegistry>('/projects/from-starter', payload),
  moveDeviceRackSlot: (pid: string, deviceId: string, payload: MoveDeviceRackSlotRequest) =>
    http.patch<any, ProjectDevice>(`/projects/${pid}/devices/${deviceId}/rack-slot`, payload),
  updateRackCapacities: (pid: string, rackId: string, payload: { max_power_w: number; max_weight_kg: number }) =>
    http.patch<any, { updated: boolean }>(`/projects/${pid}/racks/${rackId}/capacities`, payload),
  exportPortAllocationXLSX: async (pid: string) => {
    const resp = await axios.get(`/api/v1/projects/${pid}/export/port-allocation`, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_全量端口分配表.xlsx')
    triggerBlobDownload(resp.data, name)
  },
  exportCableLabelsXLSX: async (pid: string) => {
    const resp = await axios.get(`/api/v1/projects/${pid}/export/cable-labels`, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_跳线标签打印表.xlsx')
    triggerBlobDownload(resp.data, name)
  },
  exportRackElevationSVG: async (pid: string, room = '') => {
    const resp = await axios.get(`/api/v1/projects/${pid}/export/racks/svg`, {
      params: room ? { room } : undefined,
      responseType: 'blob'
    })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_机柜立面布置图.svg')
    triggerBlobDownload(resp.data, name)
  },
  exportRackElevationPDF: async (pid: string, payload: { room_filter?: string; paper_size?: string }) => {
    const resp = await axios.post(`/api/v1/projects/${pid}/export/racks/pdf`, payload, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_机柜立面布置图.pdf')
    triggerBlobDownload(resp.data, name)
  },
  exportDeliveryPackage: async (pid: string, payload: DeliveryPackageOptions) => {
    const resp = await axios.post(`/api/v1/projects/${pid}/export/delivery-package`, payload, { responseType: 'blob' })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_完整交付包.zip')
    triggerBlobDownload(resp.data, name)
  },
  listExportHistory: (pid: string) => http.get<any, ExportHistoryItem[]>(`/projects/${pid}/exports/history`),
  downloadExportHistory: async (pid: string, hid: string, fallbackName = 'export.bin') => {
    const resp = await axios.get(`/api/v1/projects/${pid}/exports/history/${encodeURIComponent(hid)}/download`, {
      responseType: 'blob'
    })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], fallbackName)
    triggerBlobDownload(resp.data, name)
  },
  deleteExportHistory: (pid: string, hid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/exports/history/${encodeURIComponent(hid)}`),

  // Phase 6: F4 Unified Snapshot & F2 Snapshot Diff
  getProjectSnapshot: (pid: string) => http.get<any, ProjectSnapshot>(`/projects/${pid}/snapshot`),
  compareProjectSnapshots: (pid: string, baseId: string, targetId: string) =>
    http.get<any, DesignDiffReport>(`/projects/${pid}/backups/diff`, {
      params: { base: baseId, target: targetId }
    }),
  exportDesignDiffXLSX: async (pid: string, baseId: string, targetId: string) => {
    const resp = await axios.get(`/api/v1/projects/${pid}/backups/diff/export`, {
      params: { base: baseId, target: targetId },
      responseType: 'blob'
    })
    const name = parseContentDispositionFilename(resp.headers['content-disposition'], 'LingTopo_设计变更说明表.xlsx')
    triggerBlobDownload(resp.data, name)
  }
}
