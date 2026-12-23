import { downloadFile, http } from './client'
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

const seg = (v: string) => encodeURIComponent(v)

export const networkApi = {
  getSnapshot: (pid: string) =>
    http.get<any, ProjectNetworkSnapshot>(`/projects/${seg(pid)}/network/snapshot`),

  // VRFs
  listVRFs: (pid: string) => http.get<any, ProjectVRF[]>(`/projects/${seg(pid)}/network/vrfs`),
  createVRF: (pid: string, payload: Partial<ProjectVRF>) =>
    http.post<any, ProjectVRF>(`/projects/${seg(pid)}/network/vrfs`, payload),
  updateVRF: (pid: string, vid: string, payload: Partial<ProjectVRF>) =>
    http.put<any, ProjectVRF>(`/projects/${seg(pid)}/network/vrfs/${seg(vid)}`, payload),
  deleteVRF: (pid: string, vid: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/vrfs/${seg(vid)}`),
  setVRFDevices: (pid: string, vid: string, deviceIds: string[]) =>
    http.put<any, { ok: boolean }>(`/projects/${seg(pid)}/network/vrfs/${seg(vid)}/devices`, { device_ids: deviceIds }),

  // VLANs
  listVLANs: (pid: string, params?: { domain?: string; vrf_id?: string }) =>
    http.get<any, ProjectVLAN[]>(`/projects/${seg(pid)}/network/vlans`, { params }),
  createVLAN: (pid: string, payload: Partial<ProjectVLAN>) =>
    http.post<any, ProjectVLAN>(`/projects/${seg(pid)}/network/vlans`, payload),
  batchCreateVLANs: (pid: string, payload: BatchCreateVLANRequest) =>
    http.post<any, BatchCreateVLANResult>(`/projects/${seg(pid)}/network/vlans/batch`, payload),
  updateVLAN: (pid: string, id: string, payload: Partial<ProjectVLAN>) =>
    http.put<any, ProjectVLAN>(`/projects/${seg(pid)}/network/vlans/${seg(id)}`, payload),
  deleteVLAN: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/vlans/${seg(id)}`),
  traceVLAN: (pid: string, id: string) =>
    http.get<any, VLANTraceResult>(`/projects/${seg(pid)}/network/vlans/${seg(id)}/trace`),

  // IPAM Prefixes
  listPrefixes: (pid: string, params?: { vrf_id?: string; node_type?: string; tree?: boolean }) =>
    http.get<any, ProjectIPPrefix[]>(`/projects/${seg(pid)}/network/prefixes`, { params }),
  createPrefix: (pid: string, payload: Partial<ProjectIPPrefix>) =>
    http.post<any, ProjectIPPrefix>(`/projects/${seg(pid)}/network/prefixes`, payload),
  updatePrefix: (pid: string, id: string, payload: Partial<ProjectIPPrefix>) =>
    http.put<any, ProjectIPPrefix>(`/projects/${seg(pid)}/network/prefixes/${seg(id)}`, payload),
  deletePrefix: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/prefixes/${seg(id)}`),
  previewSplitPrefix: (pid: string, id: string, payload: PrefixSplitRequest) =>
    http.post<any, PrefixSplitPreview>(`/projects/${seg(pid)}/network/prefixes/${seg(id)}/split-preview`, payload),
  commitSplitPrefix: (pid: string, id: string, payload: PrefixSplitRequest) =>
    http.post<any, ProjectIPPrefix[]>(`/projects/${seg(pid)}/network/prefixes/${seg(id)}/split`, payload),
  mergePrefixes: (pid: string, payload: PrefixMergeRequest) =>
    http.post<any, ProjectIPPrefix>(`/projects/${seg(pid)}/network/prefixes/merge`, payload),

  // IP Addresses
  listIPs: (pid: string, params?: { vrf_id?: string; prefix_id?: string; device_id?: string }) =>
    http.get<any, ProjectIPAddress[]>(`/projects/${seg(pid)}/network/ips`, { params }),
  createIP: (pid: string, payload: Partial<ProjectIPAddress>) =>
    http.post<any, ProjectIPAddress>(`/projects/${seg(pid)}/network/ips`, payload),
  updateIP: (pid: string, id: string, payload: Partial<ProjectIPAddress>) =>
    http.put<any, ProjectIPAddress>(`/projects/${seg(pid)}/network/ips/${seg(id)}`, payload),
  deleteIP: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/ips/${seg(id)}`),
  allocateNextIP: (pid: string, payload: AllocateNextIPRequest) =>
    http.post<any, AllocateNextIPResult>(`/projects/${seg(pid)}/network/ips/allocate-next`, payload),

  // LAGs
  listLAGs: (pid: string, deviceId?: string) =>
    http.get<any, DeviceLAG[]>(`/projects/${seg(pid)}/network/lags`, { params: deviceId ? { device_id: deviceId } : undefined }),
  createLAG: (pid: string, payload: Partial<DeviceLAG>) =>
    http.post<any, DeviceLAG>(`/projects/${seg(pid)}/network/lags`, payload),
  updateLAG: (pid: string, id: string, payload: Partial<DeviceLAG>) =>
    http.put<any, DeviceLAG>(`/projects/${seg(pid)}/network/lags/${seg(id)}`, payload),
  deleteLAG: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/lags/${seg(id)}`),
  syncLAGsFromLinks: (pid: string) =>
    http.post<any, { created: number }>(`/projects/${seg(pid)}/network/lags/sync-from-links`),

  // Port L2/L3 Configs
  listPortConfigs: (pid: string, deviceId?: string) =>
    http.get<any, DevicePortL2L3Config[]>(`/projects/${seg(pid)}/network/ports/config`, { params: deviceId ? { device_id: deviceId } : undefined }),
  upsertPortConfigs: (pid: string, configs: DevicePortL2L3Config[]) =>
    http.put<any, { updated: number }>(`/projects/${seg(pid)}/network/ports/config`, { configs }),

  // Link Quick L2/L3 Config Wizard
  quickConfigLink: (pid: string, linkId: string, payload: QuickLinkL2L3ConfigRequest) =>
    http.post<any, QuickLinkL2L3ConfigResult>(`/projects/${seg(pid)}/network/links/${seg(linkId)}/quick-config`, payload),

  // L3 Interfaces
  listL3Interfaces: (pid: string, params?: { device_id?: string; vrf_id?: string }) =>
    http.get<any, DeviceL3Interface[]>(`/projects/${seg(pid)}/network/l3-interfaces`, { params }),
  createL3Interface: (pid: string, payload: Partial<DeviceL3Interface>) =>
    http.post<any, DeviceL3Interface>(`/projects/${seg(pid)}/network/l3-interfaces`, payload),
  batchCreateLoopbacks: (pid: string, payload: BatchLoopbackRequest) =>
    http.post<any, { created: number }>(`/projects/${seg(pid)}/network/l3-interfaces/batch-loopback`, payload),
  updateL3Interface: (pid: string, id: string, payload: Partial<DeviceL3Interface>) =>
    http.put<any, DeviceL3Interface>(`/projects/${seg(pid)}/network/l3-interfaces/${seg(id)}`, payload),
  deleteL3Interface: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/l3-interfaces/${seg(id)}`),

  // Gateway Groups
  listGatewayGroups: (pid: string) =>
    http.get<any, GatewayGroup[]>(`/projects/${seg(pid)}/network/gateway-groups`),
  saveGatewayGroup: (pid: string, payload: Partial<GatewayGroup>) =>
    payload.id
      ? http.put<any, GatewayGroup>(`/projects/${seg(pid)}/network/gateway-groups/${seg(payload.id)}`, payload)
      : http.post<any, GatewayGroup>(`/projects/${seg(pid)}/network/gateway-groups`, payload),
  deleteGatewayGroup: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/gateway-groups/${seg(id)}`),

  // HA Domains
  listHADomains: (pid: string) =>
    http.get<any, HADomain[]>(`/projects/${seg(pid)}/network/ha-domains`),
  saveHADomain: (pid: string, payload: Partial<HADomain>) =>
    payload.id
      ? http.put<any, HADomain>(`/projects/${seg(pid)}/network/ha-domains/${seg(payload.id)}`, payload)
      : http.post<any, HADomain>(`/projects/${seg(pid)}/network/ha-domains`, payload),
  deleteHADomain: (pid: string, id: string) =>
    http.delete<any, { deleted: boolean }>(`/projects/${seg(pid)}/network/ha-domains/${seg(id)}`),

  // Bootstrap from physical L1 topology
  bootstrapFromPhysical: (pid: string, payload: BootstrapNetworkRequest) =>
    http.post<any, BootstrapNetworkResult>(`/projects/${seg(pid)}/network/bootstrap-from-physical`, payload),

  // Excel import & template
  downloadTemplate: (pid: string) =>
    downloadFile(`/projects/${seg(pid)}/network/excel/template`, 'LingTopo_VLAN与IP网段导入模板.xlsx'),
  previewExcelImport: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, NetworkExcelImportPreview>(`/projects/${seg(pid)}/network/excel/preview`, fd)
  },
  commitExcelImport: (pid: string, file: File) => {
    const fd = new FormData()
    fd.append('file', file)
    return http.post<any, NetworkExcelImportResult>(`/projects/${seg(pid)}/network/excel/commit`, fd)
  }
}
