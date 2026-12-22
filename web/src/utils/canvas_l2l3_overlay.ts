import type {
  CanvasViewMode,
  DeviceL3Interface,
  DeviceLAG,
  DevicePortL2L3Config,
  GatewayGroup,
  ProjectDevice,
  ProjectIPPrefix,
  ProjectLink,
  ProjectVLAN,
  ProjectVRF,
  VLANTraceResult
} from '@/types/models'

export interface PinnedSubnetItem {
  prefixId: string
  x: number
  y: number
}

export interface CanvasL2L3Prefs {
  viewMode: CanvasViewMode
  focusVlanId: string
  focusVrfId: string
  l2OnlyRelated: boolean
  l3HidePureL2: boolean
  l3IpLabelMode: 'short' | 'full'
  pinnedSubnets: PinnedSubnetItem[]
}

export const DEFAULT_CANVAS_L2L3_PREFS: CanvasL2L3Prefs = {
  viewMode: 'physical',
  focusVlanId: '',
  focusVrfId: '',
  l2OnlyRelated: false,
  l3HidePureL2: false,
  l3IpLabelMode: 'short',
  pinnedSubnets: []
}

export function normalizeCanvasL2L3Prefs(raw: unknown): CanvasL2L3Prefs {
  const obj = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const viewMode: CanvasViewMode =
    obj.viewMode === 'l2_vlan' || obj.viewMode === 'l3_ip' ? obj.viewMode : 'physical'
  const pinnedRaw = Array.isArray(obj.pinnedSubnets) ? obj.pinnedSubnets : []
  const pinnedSubnets: PinnedSubnetItem[] = []
  for (const it of pinnedRaw) {
    if (!it || typeof it !== 'object') continue
    const rec = it as Record<string, unknown>
    if (typeof rec.prefixId === 'string' && rec.prefixId.trim() && Number.isFinite(Number(rec.x)) && Number.isFinite(Number(rec.y))) {
      pinnedSubnets.push({ prefixId: rec.prefixId.trim(), x: Number(rec.x), y: Number(rec.y) })
    }
  }
  return {
    viewMode,
    focusVlanId: typeof obj.focusVlanId === 'string' ? obj.focusVlanId : '',
    focusVrfId: typeof obj.focusVrfId === 'string' ? obj.focusVrfId : '',
    l2OnlyRelated: obj.l2OnlyRelated === true,
    l3HidePureL2: obj.l3HidePureL2 === true,
    l3IpLabelMode: obj.l3IpLabelMode === 'full' ? 'full' : 'short',
    pinnedSubnets
  }
}

export interface NodeL2L3Overlay {
  stpBadge: string
  loopbackIp: string
  vrfPills: { id: string; name: string; color: string }[]
  extraVrfCount: number
  gatewaySummary: string
  activeVlanGwBadge: string
  dimmed: boolean
}

export interface EdgeL2L3Overlay {
  color: string
  dashed: boolean
  strokeWidth: number
  dimmed: boolean
  centerLabel: string
  srcLabel: string
  dstLabel: string
  isFault: boolean
  faultReason: string
}

export interface SubnetBubbleNode {
  id: string
  prefixId: string
  label: string
  subLabel: string
  color: string
  x: number
  y: number
  gatewayDeviceIds: string[]
}

export function shortHostOctet(ip: string): string {
  const parts = ip.split('.')
  if (parts.length === 4) return '.' + parts[3]
  return ip
}

export function computeNodeL2L3Overlays(params: {
  devices: readonly ProjectDevice[]
  vrfs: readonly ProjectVRF[]
  l3Interfaces: readonly DeviceL3Interface[]
  gatewayGroups: readonly GatewayGroup[]
  prefs: CanvasL2L3Prefs
  vlanTrace?: VLANTraceResult | null
}): Map<string, NodeL2L3Overlay> {
  const out = new Map<string, NodeL2L3Overlay>()
  const vrfById = new Map(params.vrfs.map((v) => [v.id, v]))
  const l3ByDev = new Map<string, DeviceL3Interface[]>()
  for (const l3 of params.l3Interfaces) {
    const arr = l3ByDev.get(l3.device_id) || []
    arr.push(l3)
    l3ByDev.set(l3.device_id, arr)
  }
  const traceDevSet = new Set(params.vlanTrace?.device_ids || [])
  const traceGwByDev = new Map<string, string>()
  for (const gw of params.vlanTrace?.gateways || []) {
    const role = gw.member_role === 'master' ? 'VRRP主' : gw.member_role === 'backup' ? 'VRRP备' : gw.gateway_mode === 'anycast' ? '双活GW' : 'GW'
    traceGwByDev.set(gw.device_id, `${role} ${gw.ip_addr || gw.virtual_ip || ''}`.trim())
  }
  const gwCountByDev = new Map<string, number>()
  for (const g of params.gatewayGroups) {
    for (const m of g.members || []) {
      gwCountByDev.set(m.device_id, (gwCountByDev.get(m.device_id) || 0) + 1)
    }
  }

  for (const d of params.devices) {
    const l3s = l3ByDev.get(d.id) || []
    const lo = l3s.find((i) => i.if_type === 'loopback' && i.ip_addresses?.length)
    const loopbackIp = lo ? lo.ip_addresses[0]!.ip_addr : ''

    const vrfIds = new Set<string>()
    for (const l3 of l3s) if (l3.vrf_id) vrfIds.add(l3.vrf_id)
    for (const v of params.vrfs) if ((v.device_ids || []).includes(d.id)) vrfIds.add(v.id)
    const vrfList = [...vrfIds].map((id) => vrfById.get(id)).filter((v): v is ProjectVRF => Boolean(v))
    const vrfPills = vrfList.slice(0, 3).map((v) => ({ id: v.id, name: v.name, color: v.color || '#2563eb' }))
    const extraVrfCount = Math.max(0, vrfList.length - 3)

    const sviCount = l3s.filter((i) => i.if_type === 'vlanif' || i.if_type === 'sub_interface').length
    const totalGw = Math.max(sviCount, gwCountByDev.get(d.id) || 0)
    const gatewaySummary = totalGw > 0 ? `GW: ${totalGw} 子网` : ''

    const stpBadge = d.stp_role === 'root_primary' ? '主根桥' : d.stp_role === 'root_secondary' ? '备根桥' : ''

    let dimmed = false
    if (params.prefs.viewMode === 'l2_vlan' && params.vlanTrace) {
      dimmed = !traceDevSet.has(d.id)
    } else if (params.prefs.viewMode === 'l3_ip' && params.prefs.focusVrfId) {
      dimmed = !vrfIds.has(params.prefs.focusVrfId)
    }

    out.set(d.id, {
      stpBadge,
      loopbackIp,
      vrfPills,
      extraVrfCount,
      gatewaySummary,
      activeVlanGwBadge: traceGwByDev.get(d.id) || '',
      dimmed
    })
  }
  return out
}

export function computeEdgeL2L3Overlays(params: {
  links: readonly ProjectLink[]
  lags: readonly DeviceLAG[]
  portConfigs: readonly DevicePortL2L3Config[]
  l3Interfaces: readonly DeviceL3Interface[]
  vrfs: readonly ProjectVRF[]
  prefs: CanvasL2L3Prefs
  vlanTrace?: VLANTraceResult | null
}): Map<string, EdgeL2L3Overlay> {
  const out = new Map<string, EdgeL2L3Overlay>()
  if (params.prefs.viewMode === 'physical') return out

  const lagByKey = new Map<string, string>()
  for (const g of params.lags) lagByKey.set(`${g.device_id}::${g.lag_name.trim().toLowerCase()}`, g.id)
  const cfgByTarget = new Map<string, DevicePortL2L3Config>()
  for (const c of params.portConfigs) cfgByTarget.set(`${c.target_type}::${c.target_id}`, c)
  const l3ByPhys = new Map<string, DeviceL3Interface>()
  const l3ByLag = new Map<string, DeviceL3Interface>()
  for (const l3 of params.l3Interfaces) {
    if (l3.physical_interface_id) l3ByPhys.set(l3.physical_interface_id, l3)
    if (l3.lag_id) l3ByLag.set(l3.lag_id, l3)
  }
  const vrfById = new Map(params.vrfs.map((v) => [v.id, v]))

  const traceCarry = new Map((params.vlanTrace?.carrying_links || []).map((t) => [t.link_id, t]))
  const traceFault = new Map((params.vlanTrace?.fault_links || []).map((t) => [t.link_id, t]))

  const resolveCfg = (did: string, ifid: string, grp: string) => {
    if (grp?.trim()) {
      const lagId = lagByKey.get(`${did}::${grp.trim().toLowerCase()}`)
      if (lagId && cfgByTarget.has(`lag::${lagId}`)) return cfgByTarget.get(`lag::${lagId}`)
    }
    return cfgByTarget.get(`interface::${ifid}`)
  }
  const resolveL3 = (did: string, ifid: string, grp: string) => {
    if (grp?.trim()) {
      const lagId = lagByKey.get(`${did}::${grp.trim().toLowerCase()}`)
      if (lagId && l3ByLag.has(lagId)) return l3ByLag.get(lagId)
    }
    return l3ByPhys.get(ifid)
  }

  for (const l of params.links) {
    const sc = resolveCfg(l.src_device_id, l.src_interface_id, l.link_group)
    const dc = resolveCfg(l.dst_device_id, l.dst_interface_id, l.link_group)

    if (params.prefs.viewMode === 'l2_vlan') {
      if (params.vlanTrace) {
        const fault = traceFault.get(l.id)
        const carry = traceCarry.get(l.id)
        if (fault) {
          out.set(l.id, {
            color: '#ef4444', dashed: true, strokeWidth: 3, dimmed: false,
            centerLabel: `✗ 断层 V${params.vlanTrace.vlan_id}`, srcLabel: fault.src_allows ? '✓' : '✗', dstLabel: fault.dst_allows ? '✓' : '✗',
            isFault: true, faultReason: fault.reason || '放行不对称'
          })
          continue
        }
        if (carry) {
          out.set(l.id, {
            color: params.vlanTrace.vlan_color || '#2563eb', dashed: false, strokeWidth: 3, dimmed: false,
            centerLabel: carry.status === 'ha_carry' ? `HA · V${params.vlanTrace.vlan_id}` : `✓ V${params.vlanTrace.vlan_id}`,
            srcLabel: '', dstLabel: '', isFault: false, faultReason: ''
          })
          continue
        }
        out.set(l.id, {
          color: '#94a3b8', dashed: false, strokeWidth: 1, dimmed: true,
          centerLabel: '', srcLabel: '', dstLabel: '', isFault: false, faultReason: ''
        })
        continue
      }
      // Overview L2 mode
      const mode = sc?.port_mode || dc?.port_mode || 'unconfigured'
      const colorMap: Record<string, string> = {
        l2_trunk: '#2563eb',
        l2_access: '#16a34a',
        l2_hybrid: '#0d9488',
        l3_routed: '#7c3aed',
        l3_subif_parent: '#9333ea',
        peer_link: '#f59e0b',
        stack: '#ea580c',
        dad: '#d97706',
        oob_mgmt: '#64748b',
        unconfigured: '#94a3b8'
      }
      const centerLabel =
        mode === 'l2_trunk' ? `Trunk (${sc?.allowed_vlans_expr || dc?.allowed_vlans_expr || '-'})`
          : mode === 'l2_access' ? `Access · V${sc?.pvid_vlan_id || dc?.pvid_vlan_id || '-'}`
            : mode === 'l3_routed' ? 'L3 路由口'
              : mode === 'l3_subif_parent' ? '子接口母口'
                : mode === 'peer_link' ? 'Peer-Link'
                  : mode === 'stack' ? 'Stack'
                    : mode === 'unconfigured' ? '待规划' : mode
      out.set(l.id, {
        color: colorMap[mode] || '#64748b',
        dashed: mode === 'unconfigured' || mode === 'dad',
        strokeWidth: mode === 'peer_link' || mode === 'stack' ? 2.8 : 2,
        dimmed: false,
        centerLabel,
        srcLabel: sc?.pvid_vlan_id ? `P${sc.pvid_vlan_id}` : '',
        dstLabel: dc?.pvid_vlan_id ? `P${dc.pvid_vlan_id}` : '',
        isFault: false,
        faultReason: ''
      })
      continue
    }

    // L3 IP & VRF mode
    const sl3 = resolveL3(l.src_device_id, l.src_interface_id, l.link_group)
    const dl3 = resolveL3(l.dst_device_id, l.dst_interface_id, l.link_group)
    const isL3 = Boolean(sl3 || dl3 || sc?.port_mode === 'l3_routed' || dc?.port_mode === 'l3_routed')
    if (!isL3) {
      out.set(l.id, {
        color: '#cbd5e1', dashed: true, strokeWidth: 1, dimmed: true,
        centerLabel: '', srcLabel: '', dstLabel: '', isFault: false, faultReason: ''
      })
      continue
    }
    const vrfId = sl3?.vrf_id || dl3?.vrf_id || 'vrf_default'
    const vrf = vrfById.get(vrfId)
    const dimmed = Boolean(params.prefs.focusVrfId && params.prefs.focusVrfId !== vrfId)
    const sIp = sl3?.ip_addresses?.[0]?.ip_addr || ''
    const dIp = dl3?.ip_addresses?.[0]?.ip_addr || ''
    const mask = sl3?.ip_addresses?.[0]?.prefix_len || dl3?.ip_addresses?.[0]?.prefix_len || 30
    const fmtIp = (ip: string) => !ip ? '' : params.prefs.l3IpLabelMode === 'full' ? `${ip}/${mask}` : shortHostOctet(ip)
    out.set(l.id, {
      color: vrf?.color || '#2563eb',
      dashed: false,
      strokeWidth: dimmed ? 1.2 : 2.5,
      dimmed,
      centerLabel: vrf ? `[${vrf.name}]` : '',
      srcLabel: fmtIp(sIp),
      dstLabel: fmtIp(dIp),
      isFault: false,
      faultReason: ''
    })
  }
  return out
}

export function buildSubnetBubbles(params: {
  pinned: readonly PinnedSubnetItem[]
  prefixes: readonly ProjectIPPrefix[]
  vrfs: readonly ProjectVRF[]
  gatewayGroups: readonly GatewayGroup[]
  l3Interfaces: readonly DeviceL3Interface[]
}): SubnetBubbleNode[] {
  const pfxById = new Map(params.prefixes.map((p) => [p.id, p]))
  const vrfById = new Map(params.vrfs.map((v) => [v.id, v]))
  const out: SubnetBubbleNode[] = []
  for (const pin of params.pinned) {
    const p = pfxById.get(pin.prefixId)
    if (!p) continue
    const vrf = vrfById.get(p.vrf_id)
    const gwDevs = new Set<string>()
    for (const g of params.gatewayGroups) {
      if (g.prefix_id === p.id || (p.vlan_id && g.vlan_ref_id === p.vlan_id)) {
        for (const m of g.members || []) gwDevs.add(m.device_id)
      }
    }
    if (gwDevs.size === 0 && p.vlan_id) {
      for (const l3 of params.l3Interfaces) {
        if (l3.vlan_ref_id === p.vlan_id) gwDevs.add(l3.device_id)
      }
    }
    out.push({
      id: `virtual:subnet:${p.id}`,
      prefixId: p.id,
      label: `${p.cidr}`,
      subLabel: [p.vlan_number ? `V${p.vlan_number}` : '', p.name, p.gateway_ip ? `GW ${p.gateway_ip}` : ''].filter(Boolean).join(' · '),
      color: vrf?.color || '#7c3aed',
      x: pin.x,
      y: pin.y,
      gatewayDeviceIds: [...gwDevs]
    })
  }
  return out
}
