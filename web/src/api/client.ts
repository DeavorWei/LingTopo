import axios, { type AxiosRequestConfig, type AxiosResponse } from 'axios'
import { feLogger } from '@/utils/fe_logger'
import { requireAuthentication, sessionWriteHeaders, setAuthSession, type AuthStatus } from './auth_session'
import type {
  BackupItem,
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
const seg = (v: string) => encodeURIComponent(v)

export const http = axios.create({
  baseURL: '/api/v1',
  timeout: 30000,
  headers: { 'X-Client-ID': CLIENT_ID, 'X-LingTopo-Client': '1' }
})

// Reuse for native keepalive saves, which do not pass through axios interceptors.
export function getWriteHeaders(): Record<string, string> {
  return { 'Content-Type': 'application/json', 'X-Client-ID': CLIENT_ID, 'X-LingTopo-Client': '1', ...sessionWriteHeaders() }
}

http.interceptors.request.use((config) => {
  const base = new URL(config.baseURL || '/', window.location.href)
  const target = new URL(config.url || '', base.href.endsWith('/') ? base : new URL(base.href + '/'))
  if (target.origin === window.location.origin && !['get', 'head', 'options'].includes(config.method || 'get')) {
    for (const [name, value] of Object.entries(sessionWriteHeaders())) config.headers.set(name, value)
  }
  return config
})

export const auth = {
  async session() {
    const status = await http.get<any, AuthStatus>('/auth/session')
    setAuthSession(status)
    return status
  },
  async login(token: string) {
    const status = await http.post<any, AuthStatus>('/auth/login', { token })
    setAuthSession(status)
    return status
  },
  async logout() {
    await http.post('/auth/logout')
    setAuthSession({ enabled: true, authenticated: false })
  }
}

async function responseBody(data: unknown, contentType = '', force = false): Promise<any> {
  if (!(data instanceof Blob)) return data
  // Device-center packs are valid JSON files. Only an API envelope is an error.
  const prefix = await data.slice(0, 256).text()
  if (!force && !/json/i.test(contentType || data.type) && !prefix.trimStart().startsWith('{')) return data
  try { return JSON.parse(await data.text()) } catch { return data }
}

function reportMaintenanceWarnings(resp: AxiosResponse, body: any) {
  const warnings = new Set<string>()
  const rawWarning = String(resp.headers['x-lingtopo-warning'] || '')
  if (rawWarning) {
    let warning = rawWarning
    try { warning = decodeURIComponent(rawWarning) } catch { /* Keep malformed text visible. */ }
    warnings.add(warning)
  }
  if (Array.isArray(body?.data?.maintenance_warnings)) {
    for (const warning of body.data.maintenance_warnings) {
      if (typeof warning === 'string' && warning) warnings.add(warning)
    }
  }
  for (const warning of warnings) {
    window.dispatchEvent(new CustomEvent('lingtopo:download-warning', { detail: warning }))
  }
}

function apiError(message: string, status?: number, body?: any) {
  return Object.assign(new Error(message), { status, code: body?.code, data: body?.data })
}

http.interceptors.response.use(
  async (resp) => {
    const body = await responseBody(resp.data, String(resp.headers['content-type'] || ''))
    if (body && typeof body === 'object' && 'code' in body) {
      if (body.code !== 0 || resp.config.responseType === 'blob') {
        const msg = body.code !== 0 ? body.message || '操作失败' : '下载接口未返回文件'
        feLogger.warn('api_client', `Business error on ${resp.config.url}: ${msg}`)
        throw apiError(msg, resp.status, body)
      }
      reportMaintenanceWarnings(resp, body)
      return body.data
    }
    reportMaintenanceWarnings(resp, body)
    return resp.config.responseType === 'blob' ? resp : resp.data
  },
  async (err) => {
    if (axios.isCancel(err)) throw err
    const body = await responseBody(err?.response?.data, '', true)
    const msg = body?.message || err?.message || '网络请求异常'
    const isAuthRequest = /^\/auth\//.test(String(err?.config?.url || ''))
    if (err?.response?.status === 401 && err?.config?.url !== '/auth/login') requireAuthentication()
    if (!isAuthRequest) feLogger.error('api_client', `HTTP error on ${err?.config?.url}: ${msg}`)
    throw apiError(msg, err?.response?.status, body)
  }
)

export async function downloadFile(url: string, fallback: string, config: AxiosRequestConfig = {}) {
  const resp = await http.request<Blob, AxiosResponse<Blob>>({ ...config, url, responseType: 'blob' })
  triggerBlobDownload(resp.data, parseContentDispositionFilename(resp.headers['content-disposition'], fallback))

}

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
    http.get<any, ProjectRegistry>(`/projects/${seg(pid)}`, { params: { open: open ? '1' : '0' } }),
  createProject: (payload: Partial<ProjectRegistry>) => http.post<any, ProjectRegistry>('/projects', payload),
  updateProject: (pid: string, payload: Partial<ProjectRegistry>) =>
    http.put<any, ProjectRegistry>(`/projects/${seg(pid)}`, payload),
  getProjectSettings: (pid: string) => http.get<any, ProjectSettings>(`/projects/${seg(pid)}/settings`),
  updateProjectSettings: (pid: string, payload: UpdateProjectSettingsPayload) =>
    http.put<any, ProjectSettings>(`/projects/${seg(pid)}/settings`, payload),
  cloneProject: (pid: string, newName: string) =>
    http.post<any, ProjectRegistry>(`/projects/${seg(pid)}/clone`, { new_name: newName }),
  deleteProject: (pid: string) => http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}`),
  importProjectFile: (file: File, name: string, syncCustom: boolean) => {
    const fd = new FormData()
    fd.append('file', file)
    if (name) fd.append('name', name)
    fd.append('sync_custom', syncCustom ? 'true' : 'false')
    return http.post<any, { project: ProjectRegistry; synced_custom_templates: number }>('/projects/import-file', fd)
  },
  downloadProjectFile: (pid: string) => downloadFile(`/projects/${seg(pid)}/export-file`, 'LingTopo.ltopo'),

  // Global Device Center
  listInterfaceTypes: () => http.get<any, InterfaceTypeDict[]>('/device-center/interface-types'),
  reorderInterfaceTypes: (codes: string[]) =>
    http.put<any, InterfaceTypeDict[]>('/device-center/interface-types/reorder', { codes }),
  listTemplates: (params?: { category?: string; form_factor?: string; keyword?: string }) =>
    http.get<any, DeviceTemplate[]>('/device-center/templates', { params }),
  createTemplate: (payload: Partial<DeviceTemplate>) =>
    http.post<any, DeviceTemplate>('/device-center/templates', payload),
  updateTemplate: (tid: string, payload: Partial<DeviceTemplate>) =>
    http.put<any, DeviceTemplate>(`/device-center/templates/${seg(tid)}`, payload),
  cloneTemplate: (tid: string, newModel: string) =>
    http.post<any, DeviceTemplate>(`/device-center/templates/${seg(tid)}/clone`, { new_model: newModel }),
  deleteTemplate: (tid: string) => http.delete<any, { deleted: boolean }>(`/device-center/templates/${seg(tid)}`),
  previewPorts: (portGroups: PortGroupDef[], slotNo = '') =>
    http.post<any, { total: number; port_names: string[] }>('/device-center/preview-ports', {
      port_groups: portGroups,
      slot_no: slotNo
    }),
  listLinecards: () => http.get<any, LinecardTemplate[]>('/device-center/cards'),
  createLinecard: (payload: Partial<LinecardTemplate>) =>
    http.post<any, LinecardTemplate>('/device-center/cards', payload),
  deleteLinecard: (cid: string) => http.delete<any, { deleted: boolean }>(`/device-center/cards/${seg(cid)}`),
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
  exportDeviceCenterPack: (includeBuiltin = false) => downloadFile('/device-center/export-pack', 'LingTopo_DeviceCenter_Pack.json', {
    params: { include_builtin: includeBuiltin ? '1' : '0' }
  }),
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
  listDevices: (pid: string) => http.get<any, ProjectDevice[]>(`/projects/${seg(pid)}/devices`),
  renameProjectTag: (pid: string, oldTag: string, newTag: string) =>
    http.put<any, { updated_count: number }>(`/projects/${seg(pid)}/tags/rename`, { old_tag: oldTag, new_tag: newTag }),
  removeProjectTag: (pid: string, tag: string) =>
    http.delete<any, { updated_count: number }>(`/projects/${seg(pid)}/tags`, { params: { tag } }),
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
      rack_slot?: 'full' | 'left' | 'right' | string
      power_w?: number
      weight_kg?: number
      mgmt_ip?: string
      tags?: string[]
      on_canvas?: boolean
      canvas_x?: number
      canvas_y?: number
      canvas_color?: string
      remark?: string
    }
  ) => http.post<any, ProjectDevice>(`/projects/${seg(pid)}/devices`, payload),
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
      rack_slot?: 'full' | 'left' | 'right' | string
      power_w?: number
      weight_kg?: number
      mgmt_ip?: string
      tags?: string[]
      on_canvas?: boolean
      canvas_x?: number
      canvas_y?: number
      canvas_color?: string
      remark?: string
    }
  ) =>
    http.put<any, { device: ProjectDevice; media_warnings: string[] }>(`/projects/${seg(pid)}/devices/${seg(deviceId)}`, payload),
  deleteDevice: (pid: string, deviceId: string) =>
    http.delete<any, import('@/types/models').DeleteDeviceResult>(`/projects/${seg(pid)}/devices/${seg(deviceId)}`),
  previewBatchDeleteDevices: (pid: string, deviceIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteDevicesPreview>(`/projects/${seg(pid)}/devices/batch-delete/preview`, {
      device_ids: deviceIds
    }),
  batchDeleteDevices: (pid: string, deviceIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteDevicesResult>(`/projects/${seg(pid)}/devices/batch-delete`, {
      device_ids: deviceIds
    }),
  previewBatchCreateDevices: (pid: string, payload: import('@/types/models').BatchCreateDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCreateDevicesPreview>(`/projects/${seg(pid)}/devices/batch/preview`, payload),
  batchCreateDevices: (pid: string, payload: import('@/types/models').BatchCreateDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCreateDevicesResult>(`/projects/${seg(pid)}/devices/batch`, payload),
  batchUpdateDevices: (pid: string, payload: import('@/types/models').BatchUpdateDevicesRequest) =>
    http.patch<any, { updated_count: number; media_warnings: string[] }>(`/projects/${seg(pid)}/devices/batch-update`, payload),
  batchCloneDevices: (pid: string, payload: import('@/types/models').BatchCloneDevicesRequest) =>
    http.post<any, import('@/types/models').BatchCloneDevicesResult>(`/projects/${seg(pid)}/devices/batch-clone`, payload),
  batchConfigureChassisCards: (pid: string, payload: import('@/types/models').BatchChassisCardsRequest) =>
    http.post<any, import('@/types/models').BatchChassisCardsResult>(
      `/projects/${seg(pid)}/devices/batch-chassis-cards`,
      payload
    ),
  configureChassisCards: (pid: string, deviceId: string, slots: { slot_no: string; card_template_id: string }[]) =>
    http.put<any, ProjectDevice>(`/projects/${seg(pid)}/devices/${seg(deviceId)}/chassis-cards`, { slots }),
  patchPositions: (
    pid: string,
    positions: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[]
  ) => http.patch<any, { updated: number }>(`/projects/${seg(pid)}/devices/positions`, { positions }),
  batchUpdateDeviceColors: (pid: string, deviceIds: string[], canvasColor: string) =>
    http.patch<any, { updated: number }>(`/projects/${seg(pid)}/devices/colors`, {
      device_ids: deviceIds,
      canvas_color: canvasColor
    }),
  cloneDevice: (pid: string, deviceId: string, offsetX = 40, offsetY = 40) =>
    http.post<any, ProjectDevice>(`/projects/${seg(pid)}/devices/${seg(deviceId)}/clone`, {
      offset_x: offsetX,
      offset_y: offsetY
    }),
  listDeviceInterfaces: (pid: string, deviceId: string) =>
    http.get<any, DeviceInterface[]>(`/projects/${seg(pid)}/devices/${seg(deviceId)}/interfaces`),
  listAllDeviceInterfaces: (pid: string) =>
    http.get<any, Record<string, DeviceInterface[]>>(`/projects/${seg(pid)}/port-panels`),
  filterMatches: (pid: string, scope: import('@/types/models').FilterMatchScope, keyword: string, keywordMode: import('@/types/models').KeywordMode = 'text', signal?: AbortSignal, keywordField: import('@/utils/keyword_fields').KeywordField = 'all') =>
    http.get<any, import('@/types/models').FilterMatchesResult>(`/projects/${seg(pid)}/filter-matches`, {
      params: { scope, keyword, keyword_mode: keywordMode, ...(keywordField !== 'all' ? { keyword_field: keywordField } : {}) }, signal
    }),
  listProjectInterfaces: (pid: string, filter: import('@/types/models').ProjectInterfacesFilter, signal?: AbortSignal) =>
    http.get<any, import('@/types/models').ProjectInterfacesPage>(`/projects/${seg(pid)}/interfaces`, {
      params: {
        ...filter,
        ...(filter.tags ? { tags: JSON.stringify(filter.tags) } : {}),
        ...(filter.col_filters ? { col_filters: JSON.stringify(filter.col_filters) } : {})
      },
      signal
    }),
  listProjectInterfaceColumnValues: (
    pid: string,
    column: string,
    filter: import('@/types/models').ProjectInterfacesFilter,
    search = '',
    signal?: AbortSignal,
    limit = 500
  ) => {
    const { page: _page, page_size: _pageSize, sort_by: _sortBy, sort_order: _sortOrder, ...rest } = filter
    return http.get<any, import('@/types/models').ProjectInterfaceColumnValues>(`/projects/${seg(pid)}/interfaces/column-values`, {
      params: {
        ...rest,
        ...(rest.tags ? { tags: JSON.stringify(rest.tags) } : {}),
        ...(rest.col_filters ? { col_filters: JSON.stringify(rest.col_filters) } : {}),
        column,
        ...(search ? { search } : {}),
        limit
      },
      signal
    })
  },
  switchInterfaceRate: (pid: string, interfaceId: string, portRate: string, confirmLinked = false) =>
    http.patch<any, import('@/types/models').SwitchInterfaceRateResult>(`/projects/${seg(pid)}/interfaces/${seg(interfaceId)}`, {
      port_rate: portRate,
      confirm_linked: confirmLinked
    }),
  allocateMgmtIP: (pid: string, payload: import('@/types/models').AllocateMgmtIPRequest) =>
    http.post<any, import('@/types/models').AllocateMgmtIPResult>(`/projects/${seg(pid)}/devices/allocate-mgmt-ip`, payload),
  previewChangeDeviceTemplate: (pid: string, deviceId: string, newTemplateId: string) =>
    http.post<any, import('@/types/models').ChangeTemplatePreview>(
      `/projects/${seg(pid)}/devices/${seg(deviceId)}/change-template/preview`,
      { new_template_id: newTemplateId }
    ),
  changeDeviceTemplate: (
    pid: string,
    deviceId: string,
    payload: import('@/types/models').ChangeDeviceTemplateRequest
  ) =>
    http.post<any, import('@/types/models').ChangeTemplateResult>(
      `/projects/${seg(pid)}/devices/${seg(deviceId)}/change-template`,
      payload
    ),

  // Links & Batch Cable Length
  listLinks: (pid: string) => http.get<any, ProjectLink[]>(`/projects/${seg(pid)}/links`),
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
      tags?: string[]
      force_override?: boolean
    }[]
  ) => http.post<any, ProjectLink[]>(`/projects/${seg(pid)}/links`, { links }),
  updateLink: (pid: string, linkId: string, payload: Record<string, any>) =>
    http.put<any, ProjectLink>(`/projects/${seg(pid)}/links/${seg(linkId)}`, payload),
  deleteLink: (pid: string, linkId: string) =>
    http.delete<any, import('@/types/models').DeleteLinkResult>(`/projects/${seg(pid)}/links/${seg(linkId)}`),
  previewBatchDeleteLinks: (pid: string, linkIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteLinksPreview>(`/projects/${seg(pid)}/links/batch-delete/preview`, {
      link_ids: linkIds
    }),
  batchDeleteLinks: (pid: string, linkIds: string[]) =>
    http.post<any, import('@/types/models').BatchDeleteLinksResult>(`/projects/${seg(pid)}/links/batch-delete`, {
      link_ids: linkIds
    }),
  batchUpdateLinkAttributes: (pid: string, payload: import('@/types/models').BatchUpdateLinkAttributesRequest) =>
    http.patch<any, import('@/types/models').BatchUpdateLinkAttributesResult>(`/projects/${seg(pid)}/links/batch-attributes`, payload),

  // Racks & BOM
  listRacks: (pid: string) => http.get<any, ProjectCabinet[]>(`/projects/${seg(pid)}/racks`),
  createRack: (pid: string, payload: import('@/types/models').CreateCabinetRequest) =>
    http.post<any, ProjectCabinet>(`/projects/${seg(pid)}/racks`, payload),
  updateRack: (pid: string, rackId: string, payload: import('@/types/models').UpdateCabinetRequest) =>
    http.put<any, { updated: boolean; media_warnings?: string[] }>(`/projects/${seg(pid)}/racks/${seg(rackId)}`, payload),
  deleteRack: (pid: string, rackId: string, evictDevices = false) =>
    http.delete<any, import('@/types/models').DeleteCabinetResult>(`/projects/${seg(pid)}/racks/${seg(rackId)}`, {
      params: { evict_devices: evictDevices }
    }),
  batchUpdateRackU: (pid: string, totalU: number, onlyDefault = false) =>
    http.patch<any, { affected_count: number; total_u: number }>(`/projects/${seg(pid)}/racks/batch-u`, {
      total_u: totalU,
      only_default: onlyDefault
    }),
  getBOMSummary: (pid: string) => http.get<any, BOMSummaryResponse>(`/projects/${seg(pid)}/stats/bom`),

  // Excel & LLD / PDF Downloads
  downloadExcelTemplate: (pid: string) => downloadFile(`/projects/${seg(pid)}/excel/template`, 'LingTopo_设备导入模板.xlsx'),
  importDevicesExcel: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, ExcelImportReport>(`/projects/${seg(pid)}/excel/import`, fd)
  },
  previewDevicesExcel: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, import('@/types/models').ExcelImportPreviewResponse>(`/projects/${seg(pid)}/excel/preview`, fd)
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
          if (typeof v === 'object') {
            if (Array.isArray(v) || Object.keys(v).length > 0) {
              params[k] = JSON.stringify(v)
            }
          } else {
            params[k] = v
          }
        }
      }
    }
    await downloadFile(`/projects/${seg(pid)}/export/table`, `LingTopo_${tab}.xlsx`, { params })
  },
  downloadTopologyPlanTemplate: (pid: string) => downloadFile(`/projects/${seg(pid)}/topology-plan/template`, 'LingTopo_连线表还原拓扑模板.xlsx'),
  previewTopologyPlan: (pid: string, file: File, opts: TopologyRestoreOptions) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('layout_mode', opts.layout_mode)
    fd.append('replace_existing_links', opts.replace_existing_links ? 'true' : 'false')
    return http.post<any, TopologyPlanPreviewResponse>(`/projects/${seg(pid)}/topology-plan/preview`, fd)
  },
  restoreTopologyPlan: (pid: string, file: File, opts: TopologyRestoreOptions) => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('layout_mode', opts.layout_mode)
    fd.append('replace_existing_links', opts.replace_existing_links ? 'true' : 'false')
    return http.post<any, TopologyRestoreResult>(`/projects/${seg(pid)}/topology-plan/restore`, fd)
  },
  exportLLDWorkbook: (pid: string, opts: string | LLDExportOptions = '') => downloadFile(
    `/projects/${seg(pid)}/export/lld`, 'LingTopo_LLD台账.xlsx', {
      method: 'POST', data: typeof opts === 'string' ? { topology_png_data_url: opts } : opts
    }
  ),
  exportTopologyPDF: (pid: string, payload: { image_data_url: string; svg_markup: string; paper_size: string }) =>
    downloadFile(`/projects/${seg(pid)}/export/pdf`, 'LingTopo_物理拓扑图.pdf', { method: 'POST', data: payload }),

  // Health Check (A1) & Backups / Recycle Bin (F1)
  runHealthCheck: (pid: string) => http.get<any, HealthCheckSummary>(`/projects/${seg(pid)}/health-check`),
  listBackups: (pid: string) => http.get<any, BackupItem[]>(`/projects/${seg(pid)}/backups`),
  createBackup: (pid: string, reason = 'manual') =>
    http.post<any, BackupItem>(`/projects/${seg(pid)}/backups`, { reason }),
  restoreBackup: (pid: string, bid: string) =>
    http.post<any, { restored: boolean }>(`/projects/${seg(pid)}/backups/${seg(bid)}/restore`),
  deleteBackup: (pid: string, bid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/backups/${seg(bid)}`),
  listRecycleBin: (pid: string) => http.get<any, RecycleBinItem[]>(`/projects/${seg(pid)}/recycle-bin`),
  restoreRecycleBinItem: (pid: string, rid: string) =>
    http.post<any, RestoreRecycleResult>(`/projects/${seg(pid)}/recycle-bin/${seg(rid)}/restore`),
  purgeRecycleBinItem: (pid: string, rid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/recycle-bin/${seg(rid)}`),
  restoreRecycleBatch: (pid: string, batchId: string) =>
    http.post<any, RestoreRecycleResult>(`/projects/${seg(pid)}/recycle-bin/batches/${seg(batchId)}/restore`),
  purgeRecycleBatch: (pid: string, batchId: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/recycle-bin/batches/${seg(batchId)}`),
  emptyRecycleBin: (pid: string) => http.delete<any, { emptied: boolean }>(`/projects/${seg(pid)}/recycle-bin`),

  // Canvas Preferences, Saved Layouts & Annotations / External Schematic Nodes
  getCanvasState: (pid: string) => http.get<any, import('@/types/models').CanvasState>(`/projects/${seg(pid)}/canvas/state`),
  saveCanvasPrefs: (pid: string, prefs: Record<string, any>) =>
    http.put<any, { saved: boolean }>(`/projects/${seg(pid)}/canvas/prefs`, prefs),
  clearActiveCanvasLayout: (pid: string) =>
    http.delete<any, { cleared: boolean }>(`/projects/${seg(pid)}/canvas/active-layout`),
  listCanvasLayouts: (pid: string) =>
    http.get<any, { layouts: import('@/types/models').CanvasLayoutSummary[]; active_layout_id: string }>(
      `/projects/${seg(pid)}/canvas/layouts`
    ),
  getCanvasLayoutDetail: (pid: string, lid: string) =>
    http.get<any, import('@/types/models').CanvasLayoutDetail>(
      `/projects/${seg(pid)}/canvas/layouts/${seg(lid)}`
    ),
  saveCanvasLayout: (pid: string, payload: import('@/types/models').SaveCanvasLayoutRequest) =>
    http.post<any, import('@/types/models').CanvasLayoutSummary>(`/projects/${seg(pid)}/canvas/layouts`, payload),
  updateCanvasLayout: (pid: string, lid: string, payload: import('@/types/models').UpdateCanvasLayoutRequest) =>
    http.put<any, import('@/types/models').CanvasLayoutSummary>(
      `/projects/${seg(pid)}/canvas/layouts/${seg(lid)}`,
      payload
    ),
  reorderCanvasLayouts: (pid: string, ids: string[]) =>
    http.put<any, import('@/types/models').CanvasLayoutSummary[]>(
      `/projects/${seg(pid)}/canvas/layouts/reorder`,
      { ids }
    ),
  applyCanvasLayout: (pid: string, lid: string) =>
    http.post<any, import('@/types/models').ApplyCanvasLayoutResult>(
      `/projects/${seg(pid)}/canvas/layouts/${seg(lid)}/apply`
    ),
  deleteCanvasLayout: (pid: string, lid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/canvas/layouts/${seg(lid)}`),
  createAnnotation: (pid: string, payload: Partial<import('@/types/models').CanvasAnnotation>) =>
    http.post<any, import('@/types/models').CanvasAnnotation>(`/projects/${seg(pid)}/canvas/annotations`, payload),
  updateAnnotation: (pid: string, aid: string, payload: Partial<import('@/types/models').CanvasAnnotation>) =>
    http.put<any, import('@/types/models').CanvasAnnotation>(`/projects/${seg(pid)}/canvas/annotations/${seg(aid)}`, payload),
  deleteAnnotation: (pid: string, aid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/canvas/annotations/${seg(aid)}`),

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
    http.patch<any, ProjectDevice>(`/projects/${seg(pid)}/devices/${seg(deviceId)}/rack-slot`, payload),
  updateRackCapacities: (pid: string, rackId: string, payload: { max_power_w: number; max_weight_kg: number }) =>
    http.patch<any, { updated: boolean }>(`/projects/${seg(pid)}/racks/${seg(rackId)}/capacities`, payload),
  exportPortAllocationXLSX: (pid: string) => downloadFile(`/projects/${seg(pid)}/export/port-allocation`, 'LingTopo_全量端口分配表.xlsx'),
  exportCableLabelsXLSX: (pid: string) => downloadFile(`/projects/${seg(pid)}/export/cable-labels`, 'LingTopo_跳线标签打印表.xlsx'),
  exportRackElevationSVG: (pid: string, room = '') => downloadFile(`/projects/${seg(pid)}/export/racks/svg`, 'LingTopo_机柜立面布置图.svg', { params: room ? { room } : undefined }),
  exportRackElevationPDF: (pid: string, payload: { room_filter?: string; paper_size?: string }) =>
    downloadFile(`/projects/${seg(pid)}/export/racks/pdf`, 'LingTopo_机柜立面布置图.pdf', { method: 'POST', data: payload }),
  exportDeliveryPackage: (pid: string, payload: DeliveryPackageOptions) =>
    downloadFile(`/projects/${seg(pid)}/export/delivery-package`, 'LingTopo_完整交付包.zip', { method: 'POST', data: payload }),
  exportPortPanelsZip: (
    pid: string,
    payload: { zip_name?: string; files: { filename: string; content_base64: string }[] }
  ) =>
    downloadFile(`/projects/${seg(pid)}/export/port-panels/zip`, 'LingTopo_设备端口面板图.zip', {
      method: 'POST',
      data: payload,
      timeout: 180000
    }),
  exportPortPanelsZipFiles: (
    pid: string,
    files: { filename: string; blob: Blob }[],
    zipName?: string,
    signal?: AbortSignal
  ) => {
    const fd = new FormData()
    if (zipName?.trim()) fd.append('zip_name', zipName.trim())
    for (const item of files) {
      fd.append('files', item.blob, item.filename)
    }
    return downloadFile(`/projects/${seg(pid)}/export/port-panels/zip`, 'LingTopo_设备端口面板图.zip', {
      method: 'POST',
      data: fd,
      timeout: 180000,
      signal
    })
  },
  listExportHistory: (pid: string) => http.get<any, ExportHistoryItem[]>(`/projects/${seg(pid)}/exports/history`),
  downloadExportHistory: (pid: string, hid: string, fallbackName = 'export.bin') =>
    downloadFile(`/projects/${seg(pid)}/exports/history/${seg(hid)}/download`, fallbackName),
  deleteExportHistory: (pid: string, hid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/exports/history/${seg(hid)}`),

  // Phase 6: F4 Unified Snapshot & F2 Snapshot Diff
  getProjectSnapshot: (pid: string) => http.get<any, ProjectSnapshot>(`/projects/${seg(pid)}/snapshot`),
  compareProjectSnapshots: (pid: string, baseId: string, targetId: string) =>
    http.get<any, DesignDiffReport>(`/projects/${seg(pid)}/backups/diff`, {
      params: { base: baseId, target: targetId }
    }),
  exportDesignDiffXLSX: (pid: string, baseId: string, targetId: string) =>
    downloadFile(`/projects/${seg(pid)}/backups/diff/export`, 'LingTopo_设计变更说明表.xlsx', {
      params: { base: baseId, target: targetId }
    })
}
