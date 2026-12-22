import { http } from './client'
import type {
  AllocateNextIPRequest,
  AllocateNextIPResult,
  BatchCreateVLANRequest,
  BatchCreateVLANResult,
  BatchLoopbackRequest,
  BootstrapNetworkRequest,
  BootstrapNetworkResult,
  DeviceL3Interface,
  DeviceLAG,
  DevicePortL2L3Config,
  GatewayGroup,
  HADomain,
  NetworkExcelImportPreview,
  NetworkExcelImportResult,
  PrefixMergeRequest,
  PrefixSplitPreview,
  PrefixSplitRequest,
  ProjectIPAddress,
  ProjectIPPrefix,
  ProjectNetworkSnapshot,
  ProjectVLAN,
  ProjectVRF,
  QuickLinkL2L3ConfigRequest,
  QuickLinkL2L3ConfigResult,
  VLANTraceResult
} from '@/types/models'

export const networkApi = {
  getSnapshot: (pid: string) =>
    http.get<any, ProjectNetworkSnapshot>(`/projects/${pid}/network/snapshot`),

  // VRFs
  listVRFs: (pid: string) => http.get<any, ProjectVRF[]>(`/projects/${pid}/network/vrfs`),
  createVRF: (pid: string, payload: Partial<ProjectVRF>) =>
    http.post<any, ProjectVRF>(`/projects/${pid}/network/vrfs`, payload),
  updateVRF: (pid: string, vid: string, payload: Partial<ProjectVRF>) =>
    http.put<any, ProjectVRF>(`/projects/${pid}/network/vrfs/${vid}`, payload),
  deleteVRF: (pid: string, vid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/vrfs/${vid}`),
  setVRFDevices: (pid: string, vid: string, deviceIds: string[]) =>
    http.put<any, { ok: boolean }>(`/projects/${pid}/network/vrfs/${vid}/devices`, { device_ids: deviceIds }),

  // VLANs
  listVLANs: (pid: string, params?: { domain?: string; vrf_id?: string }) =>
    http.get<any, ProjectVLAN[]>(`/projects/${pid}/network/vlans`, { params }),
  createVLAN: (pid: string, payload: Partial<ProjectVLAN>) =>
    http.post<any, ProjectVLAN>(`/projects/${pid}/network/vlans`, payload),
  batchCreateVLANs: (pid: string, payload: BatchCreateVLANRequest) =>
    http.post<any, BatchCreateVLANResult>(`/projects/${pid}/network/vlans/batch`, payload),
  updateVLAN: (pid: string, id: string, payload: Partial<ProjectVLAN>) =>
    http.put<any, ProjectVLAN>(`/projects/${pid}/network/vlans/${id}`, payload),
  deleteVLAN: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/vlans/${id}`),
  traceVLAN: (pid: string, id: string) =>
    http.get<any, VLANTraceResult>(`/projects/${pid}/network/vlans/${id}/trace`),

  // IPAM Prefixes
  listPrefixes: (pid: string, params?: { vrf_id?: string; node_type?: string; tree?: boolean }) =>
    http.get<any, ProjectIPPrefix[]>(`/projects/${pid}/network/prefixes`, { params }),
  createPrefix: (pid: string, payload: Partial<ProjectIPPrefix>) =>
    http.post<any, ProjectIPPrefix>(`/projects/${pid}/network/prefixes`, payload),
  updatePrefix: (pid: string, id: string, payload: Partial<ProjectIPPrefix>) =>
    http.put<any, ProjectIPPrefix>(`/projects/${pid}/network/prefixes/${id}`, payload),
  deletePrefix: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/prefixes/${id}`),
  previewSplitPrefix: (pid: string, id: string, payload: PrefixSplitRequest) =>
    http.post<any, PrefixSplitPreview>(`/projects/${pid}/network/prefixes/${id}/split-preview`, payload),
  commitSplitPrefix: (pid: string, id: string, payload: PrefixSplitRequest) =>
    http.post<any, ProjectIPPrefix[]>(`/projects/${pid}/network/prefixes/${id}/split`, payload),
  mergePrefixes: (pid: string, payload: PrefixMergeRequest) =>
    http.post<any, ProjectIPPrefix>(`/projects/${pid}/network/prefixes/merge`, payload),

  // IP Addresses
  listIPs: (pid: string, params?: { vrf_id?: string; prefix_id?: string; device_id?: string }) =>
    http.get<any, ProjectIPAddress[]>(`/projects/${pid}/network/ips`, { params }),
  createIP: (pid: string, payload: Partial<ProjectIPAddress>) =>
    http.post<any, ProjectIPAddress>(`/projects/${pid}/network/ips`, payload),
  updateIP: (pid: string, id: string, payload: Partial<ProjectIPAddress>) =>
    http.put<any, ProjectIPAddress>(`/projects/${pid}/network/ips/${id}`, payload),
  deleteIP: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/ips/${id}`),
  allocateNextIP: (pid: string, payload: AllocateNextIPRequest) =>
    http.post<any, AllocateNextIPResult>(`/projects/${pid}/network/ips/allocate-next`, payload),

  // LAGs
  listLAGs: (pid: string, deviceId?: string) =>
    http.get<any, DeviceLAG[]>(`/projects/${pid}/network/lags`, { params: deviceId ? { device_id: deviceId } : undefined }),
  createLAG: (pid: string, payload: Partial<DeviceLAG>) =>
    http.post<any, DeviceLAG>(`/projects/${pid}/network/lags`, payload),
  updateLAG: (pid: string, id: string, payload: Partial<DeviceLAG>) =>
    http.put<any, DeviceLAG>(`/projects/${pid}/network/lags/${id}`, payload),
  deleteLAG: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/lags/${id}`),
  syncLAGsFromLinks: (pid: string) =>
    http.post<any, { created: number }>(`/projects/${pid}/network/lags/sync-from-links`),

  // Port L2/L3 Configs
  listPortConfigs: (pid: string, deviceId?: string) =>
    http.get<any, DevicePortL2L3Config[]>(`/projects/${pid}/network/ports/config`, { params: deviceId ? { device_id: deviceId } : undefined }),
  upsertPortConfigs: (pid: string, configs: DevicePortL2L3Config[]) =>
    http.put<any, { updated: number }>(`/projects/${pid}/network/ports/config`, { configs }),

  // Link Quick L2/L3 Config Wizard
  quickConfigLink: (pid: string, linkId: string, payload: QuickLinkL2L3ConfigRequest) =>
    http.post<any, QuickLinkL2L3ConfigResult>(`/projects/${pid}/network/links/${linkId}/quick-config`, payload),

  // L3 Interfaces
  listL3Interfaces: (pid: string, params?: { device_id?: string; vrf_id?: string }) =>
    http.get<any, DeviceL3Interface[]>(`/projects/${pid}/network/l3-interfaces`, { params }),
  createL3Interface: (pid: string, payload: Partial<DeviceL3Interface>) =>
    http.post<any, DeviceL3Interface>(`/projects/${pid}/network/l3-interfaces`, payload),
  batchCreateLoopbacks: (pid: string, payload: BatchLoopbackRequest) =>
    http.post<any, { created: number }>(`/projects/${pid}/network/l3-interfaces/batch-loopback`, payload),
  updateL3Interface: (pid: string, id: string, payload: Partial<DeviceL3Interface>) =>
    http.put<any, DeviceL3Interface>(`/projects/${pid}/network/l3-interfaces/${id}`, payload),
  deleteL3Interface: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/l3-interfaces/${id}`),

  // Gateway Groups
  listGatewayGroups: (pid: string) =>
    http.get<any, GatewayGroup[]>(`/projects/${pid}/network/gateway-groups`),
  saveGatewayGroup: (pid: string, payload: Partial<GatewayGroup>) =>
    payload.id
      ? http.put<any, GatewayGroup>(`/projects/${pid}/network/gateway-groups/${payload.id}`, payload)
      : http.post<any, GatewayGroup>(`/projects/${pid}/network/gateway-groups`, payload),
  deleteGatewayGroup: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/gateway-groups/${id}`),

  // HA Domains
  listHADomains: (pid: string) =>
    http.get<any, HADomain[]>(`/projects/${pid}/network/ha-domains`),
  saveHADomain: (pid: string, payload: Partial<HADomain>) =>
    payload.id
      ? http.put<any, HADomain>(`/projects/${pid}/network/ha-domains/${payload.id}`, payload)
      : http.post<any, HADomain>(`/projects/${pid}/network/ha-domains`, payload),
  deleteHADomain: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${pid}/network/ha-domains/${id}`),

  // Bootstrap from physical L1 topology
  bootstrapFromPhysical: (pid: string, payload: BootstrapNetworkRequest) =>
    http.post<any, BootstrapNetworkResult>(`/projects/${pid}/network/bootstrap-from-physical`, payload),

  // Excel import & template
  downloadTemplate: async (pid: string) => {
    const resp = await http.get<Blob>(`/projects/${pid}/network/excel/template`, { responseType: 'blob' })
    const blob = (resp as any).data instanceof Blob ? (resp as any).data : resp
    const url = URL.createObjectURL(blob as Blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'LingTopo_VLAN与IP网段导入模板.xlsx'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    setTimeout(() => URL.revokeObjectURL(url), 3000)
  },
  previewExcelImport: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, NetworkExcelImportPreview>(`/projects/${pid}/network/excel/preview`, fd)
  },
  commitExcelImport: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, NetworkExcelImportResult>(`/projects/${pid}/network/excel/commit`, fd)
  }
}
