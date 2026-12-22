import { describe, it, expect } from 'vitest'
import {
  DEFAULT_CANVAS_L2L3_PREFS,
  buildSubnetBubbles,
  computeEdgeL2L3Overlays,
  computeNodeL2L3Overlays,
  normalizeCanvasL2L3Prefs,
  shortHostOctet
} from '@/utils/canvas_l2l3_overlay'

describe('canvas_l2l3_overlay', () => {
  it('normalizes legacy and invalid view modes safely', () => {
    expect(normalizeCanvasL2L3Prefs(null).viewMode).toBe('physical')
    expect(normalizeCanvasL2L3Prefs({ viewMode: 'bogus', l3IpLabelMode: 'bad' }).viewMode).toBe('physical')
    expect(normalizeCanvasL2L3Prefs({ viewMode: 'l3_ip', l3IpLabelMode: 'full' }).l3IpLabelMode).toBe('full')
  })

  it('formats short host octet', () => {
    expect(shortHostOctet('10.10.0.1')).toBe('.1')
    expect(shortHostOctet('2001:db8::1')).toBe('2001:db8::1')
  })

  it('computes L2 VLAN trace fault styling and L3 P2P overlays', () => {
    const edgeL2 = computeEdgeL2L3Overlays({
      links: [{ id: 'l1', src_device_id: 'd1', src_interface_id: 'p1', dst_device_id: 'd2', dst_interface_id: 'p2', link_group: '' } as any],
      lags: [],
      portConfigs: [],
      l3Interfaces: [],
      vrfs: [{ id: 'vrf_default', name: 'default', color: '#2563eb' } as any],
      prefs: { ...DEFAULT_CANVAS_L2L3_PREFS, viewMode: 'l2_vlan', focusVlanId: 'v1' },
      vlanTrace: {
        vlan_ref_id: 'v1', vlan_domain: 'Global', vlan_id: 100, vlan_name: 'OA', vlan_color: '#10b981',
        device_ids: ['d1', 'd2'], carrying_links: [],
        fault_links: [{ link_id: 'l1', src_device_id: 'd1', dst_device_id: 'd2', src_mode: 'l2_trunk', dst_mode: 'l2_trunk', src_allows: true, dst_allows: false, status: 'fault_missing_dst', reason: 'missing' }],
        gateways: [], island_count: 2, islands: [['d1'], ['d2']]
      }
    })
    expect(edgeL2.get('l1')?.isFault).toBe(true)
    expect(edgeL2.get('l1')?.dashed).toBe(true)
    expect(edgeL2.get('l1')?.color).toBe('#ef4444')

    const nodes = computeNodeL2L3Overlays({
      devices: [{ id: 'd1', stp_role: 'root_primary' } as any],
      vrfs: [{ id: 'vrf_default', name: 'default', color: '#2563eb', device_ids: ['d1'] } as any],
      l3Interfaces: [],
      gatewayGroups: [],
      prefs: { ...DEFAULT_CANVAS_L2L3_PREFS, viewMode: 'l3_ip' }
    })
    expect(nodes.get('d1')?.stpBadge).toBe('主根桥')
    expect(nodes.get('d1')?.vrfPills.length).toBe(1)

    const bubbles = buildSubnetBubbles({
      pinned: [{ prefixId: 'px1', x: 10, y: 20 }],
      prefixes: [{ id: 'px1', vrf_id: 'vrf_default', cidr: '10.10.100.0/24', name: 'OA', vlan_id: null, vlan_number: 100, gateway_ip: '10.10.100.1' } as any],
      vrfs: [{ id: 'vrf_default', color: '#2563eb' } as any],
      gatewayGroups: [],
      l3Interfaces: []
    })
    expect(bubbles.length).toBe(1)
    expect(bubbles[0]?.label).toBe('10.10.100.0/24')
  })
})
