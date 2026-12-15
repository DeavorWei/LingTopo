import { describe, expect, it } from 'vitest'
import { buildVisualTopology, type VisualTopologyInput, type VisualTopologyFrameInput,
  type VisualTopologyNodeInput, type VisualTopologyLinkInput } from '@/utils/canvas_visual_topology'

const node = (id: string, roomKey: string, patch: Partial<VisualTopologyNodeInput> = {}): VisualTopologyNodeInput =>
  ({ id, roomKey, x: 20, y: 60, width: 68, height: 50, ...patch })
const link = (id: string, src: string, dst: string, patch: Partial<VisualTopologyLinkInput> = {}): VisualTopologyLinkInput =>
  ({ id, src_device_id: src, dst_device_id: dst, ...patch })
function fixture(): VisualTopologyInput {
  return {
    nodes: [node('a1', 'room-a', { tier: '核心' }), node('a2', 'room-a', { y: 180, tier: '接入' }),
      node('a3', 'room-a', { y: 300, tier: '接入' }), node('b1', 'room-b', { x: 800 }), node('b2', 'room-b', { x: 800, y: 180 })],
    frames: [
      { id: 'frame-a', key: 'room-a', label: '机房 A', kind: 'room', parentKey: 'region-a', x: 0, y: 0, width: 300, height: 400, memberDeviceIds: ['a1', 'a2', 'a3'] },
      { id: 'frame-b', key: 'room-b', label: '机房 B', kind: 'room', parentKey: 'region-b', x: 750, y: 0, width: 300, height: 400, memberDeviceIds: ['b1', 'b2'] }
    ],
    links: [link('x1', 'a1', 'b1', { src_port_rate: '10G', dst_port_rate: '10G' }),
      link('x2', 'b1', 'a2', { src_port_rate: '40G' }), link('x3', 'a3', 'b2'), link('inside', 'a1', 'a2')]
  }
}
function freezeDeep<T>(value: T): T {
  if (value && typeof value === 'object') {
    Object.freeze(value)
    for (const nested of Object.values(value)) freezeDeep(nested)
  }
  return value
}

describe('pure visual topology projection', () => {
  it('leaves physical links, device properties, on_canvas and source geometry unchanged', () => {
    const input = fixture()
    const devices = input.nodes.map((entry) => ({ ...entry, on_canvas: true, bomPart: 'unchanged' }))
    const physical = input.links.map((entry) => ({ ...entry, cable_length: 180 }))
    const frozen = freezeDeep({ ...input, nodes: devices, links: physical, crossRoomTrunkBundling: true })
    const before = JSON.stringify(frozen)
    const plan = buildVisualTopology(frozen)
    expect(JSON.stringify(frozen)).toBe(before)
    expect(plan.nodes.filter((entry) => entry.kind === 'device')).toHaveLength(5)
    expect(devices.every((entry) => entry.on_canvas)).toBe(true)
    expect(physical.reduce((sum, entry) => sum + entry.cable_length, 0)).toBe(720)
  })
  it('keeps physical details in the default expanded view and accepts empty input', () => {
    const input = fixture()
    const plan = buildVisualTopology(input)
    expect(plan.nodes).toHaveLength(5)
    expect(plan.edges.map((edge) => edge.id)).toEqual(input.links.map((edge) => edge.id))
    expect(plan.edges.every((edge) => edge.kind === 'physical' && edge.linkIds.length === 1)).toBe(true)
    expect(plan.hiddenDeviceIds).toEqual([])
    expect(plan.hiddenLinkIds).toEqual([])
    expect(buildVisualTopology({ nodes: [], links: [], frames: [], collapsedFrameKeys: ['stale'] })).toEqual({
      nodes: [], edges: [], hiddenDeviceIds: [], hiddenLinkIds: [], hiddenFrameKeys: [], endpointByDeviceId: {} })
  })
  it('creates exactly one 3.6px trunk, two 8px junctions, and deduplicated internal 1.5px branches for three cross-room physical links', () => {
    const input = fixture()
    const plan = buildVisualTopology({ ...input, crossRoomTrunkBundling: true })
    const trunks = plan.edges.filter((edge) => edge.kind === 'trunk')
    expect(trunks).toHaveLength(1)
    expect(trunks[0]).toMatchObject({ strokeWidth: 3.6, linkIds: ['x1', 'x2', 'x3'], label: '跨机房光缆 ×3 · 10G/40G' })
    const junctions = plan.nodes.filter((entry) => entry.kind === 'junction')
    expect(junctions).toHaveLength(2)
    for (const junction of junctions) {
      expect(junction).toMatchObject({ width: 8, height: 8 })
      const frame = input.frames.find((entry) => entry.key === junction.frameKey)!
      expect(junction.x).toBeGreaterThan(frame.x)
      expect(junction.x + junction.width).toBeLessThan(frame.x + frame.width)
      expect(junction.y).toBeGreaterThan(frame.y)
      expect(junction.y + junction.height).toBeLessThan(frame.y + frame.height)
    }
    const branches = plan.edges.filter((edge) => edge.kind === 'branch')
    expect(branches).toHaveLength(5)
    expect(branches.every((edge) => edge.strokeWidth === 1.5 && edge.sourceFrameKey === edge.targetFrameKey)).toBe(true)
    expect(branches.find((edge) => edge.source === 'b1')!.linkIds).toEqual(['x1', 'x2'])
    expect(plan.edges.filter((edge) => edge.kind === 'physical').map((edge) => edge.id)).toEqual(['inside'])
    expect(plan.hiddenLinkIds).toEqual(['x1', 'x2', 'x3'])
  })
  it('does not bundle below threshold and counts unique physical IDs, including opposite directions', () => {
    const input = fixture()
    const two = { ...input, crossRoomTrunkBundling: true, links: [input.links[0]!, input.links[1]!, input.links[0]!] }
    expect(buildVisualTopology(two).edges.filter((edge) => edge.kind === 'trunk')).toHaveLength(0)
    const plan = buildVisualTopology({ ...two, trunkMinLinkCount: 2 })
    expect(plan.edges.filter((edge) => edge.kind === 'trunk')).toHaveLength(1)
    expect(plan.edges.find((edge) => edge.kind === 'trunk')!.linkIds).toEqual(['x1', 'x2'])
    expect(buildVisualTopology({ ...input, crossRoomTrunkBundling: true, trunkMinLinkCount: 4 }).edges.some((edge) => edge.kind === 'trunk')).toBe(false)
  })
  it('uses stable collision-safe room-pair IDs and chooses vertical junction sides when appropriate', () => {
    const input = fixture()
    const plan = buildVisualTopology({ ...input, crossRoomTrunkBundling: true })
    const reordered = buildVisualTopology({ ...input, links: [...input.links].reverse(), frames: [...input.frames].reverse(), crossRoomTrunkBundling: true })
    expect(plan.edges.find((edge) => edge.kind === 'trunk')!.id).toBe(reordered.edges.find((edge) => edge.kind === 'trunk')!.id)
    const stacked = { ...input, frames: input.frames.map((frame, i) => ({ ...frame, x: 0, y: i * 600 })), crossRoomTrunkBundling: true }
    const junctions = buildVisualTopology(stacked).nodes.filter((entry) => entry.kind === 'junction')
    expect(junctions[0]!.x).toBe(146)
    expect(junctions[0]!.y).toBe(388)
    expect(junctions[1]!.y).toBe(604)
  })
  it('replaces a collapsed room with a 220×84 summary, hides internal links and aggregates external links by visible peer', () => {
    const input = fixture()
    const plan = buildVisualTopology({ ...input, collapsedFrameKeys: ['room-a'] })
    const summary = plan.nodes.find((entry) => entry.kind === 'collapsed')!
    expect(summary).toMatchObject({ width: 220, height: 84, x: 0, y: 0, label: '机房 A', deviceCount: 3,
      memberDeviceIds: ['a1', 'a2', 'a3'], tierCounts: { 核心: 1, 接入: 2 } })
    expect(plan.nodes.filter((entry) => entry.kind === 'device').map((entry) => entry.id)).toEqual(['b1', 'b2'])
    expect(plan.hiddenDeviceIds).toEqual(['a1', 'a2', 'a3'])
    expect(plan.hiddenFrameKeys).toEqual(['room-a'])
    expect(plan.hiddenLinkIds).toEqual(['inside', 'x1', 'x2', 'x3'])
    expect(plan.endpointByDeviceId.a1).toBe(summary.id)
    expect(plan.endpointByDeviceId.b1).toBe('b1')
    expect(plan.edges).toHaveLength(2)
    expect(plan.edges.find((edge) => edge.linkIds.includes('x1'))).toMatchObject({ kind: 'collapsed', linkIds: ['x1', 'x2'], label: '×2' })
    expect(plan.edges.some((edge) => edge.linkIds.includes('inside'))).toBe(false)
  })
  it('aggregates both collapsed endpoint rooms into one edge and keeps physical detail IDs', () => {
    const input = fixture()
    const plan = buildVisualTopology({ ...input, collapsedFrameKeys: ['room-a', 'room-b'], crossRoomTrunkBundling: true })
    expect(plan.nodes.map((entry) => entry.kind)).toEqual(['collapsed', 'collapsed'])
    expect(plan.edges).toHaveLength(1)
    expect(plan.edges[0]).toMatchObject({ kind: 'collapsed', label: '×3', linkIds: ['x1', 'x2', 'x3'] })
    expect(new Set(plan.nodes.map((entry) => entry.id))).toEqual(new Set([plan.edges[0]!.source, plan.edges[0]!.target]))
  })
  it('lets an outer collapsed region own nested room members and restores the nested room when the region expands', () => {
    const input = fixture()
    const region: VisualTopologyFrameInput = { id: 'region', key: 'region-a', kind: 'region', label: '区域 A',
      x: -30, y: -30, width: 400, height: 500, memberDeviceIds: ['a1', 'a2', 'a3'] }
    const frames = [...input.frames, region]
    const outer = buildVisualTopology({ ...input, frames, collapsedFrameKeys: ['room-a', 'region-a'] })
    expect(outer.nodes.filter((entry) => entry.kind === 'collapsed')).toHaveLength(1)
    expect(outer.nodes.find((entry) => entry.kind === 'collapsed')!.frameKey).toBe('region-a')
    expect(outer.hiddenFrameKeys).toEqual(['region-a', 'room-a'])
    const room = buildVisualTopology({ ...input, frames, collapsedFrameKeys: ['room-a'] })
    expect(room.nodes.find((entry) => entry.kind === 'collapsed')!.frameKey).toBe('room-a')
    const expanded = buildVisualTopology({ ...input, frames, collapsedFrameKeys: [] })
    expect(expanded.nodes.filter((entry) => entry.kind === 'device')).toHaveLength(5)
    expect(expanded.edges.map((edge) => edge.id)).toEqual(input.links.map((edge) => edge.id))
  })
  it('only counts visible members and ignores stale frame keys and links to filtered endpoints', () => {
    const input = fixture()
    const filtered = buildVisualTopology({ ...input, nodes: input.nodes.filter((entry) => entry.id !== 'a3'),
      collapsedFrameKeys: ['room-a', 'does-not-exist'] })
    expect(filtered.nodes.find((entry) => entry.kind === 'collapsed')!.deviceCount).toBe(2)
    expect(filtered.edges.flatMap((edge) => edge.linkIds)).not.toContain('x3')
    expect(filtered.hiddenLinkIds).not.toContain('x3')
    expect(filtered.hiddenDeviceIds).not.toContain('a3')
  })
  it('infers missing room keys from frame membership and never treats region-only peers as rooms', () => {
    const input = fixture()
    const inferred = buildVisualTopology({ ...input, nodes: input.nodes.map(({ roomKey: _, ...entry }) => entry), crossRoomTrunkBundling: true })
    expect(inferred.edges.filter((edge) => edge.kind === 'trunk')).toHaveLength(1)
    const regions = buildVisualTopology({ ...input, nodes: input.nodes.map(({ roomKey: _, ...entry }) => entry),
      frames: input.frames.map((frame) => ({ ...frame, kind: 'region' })), crossRoomTrunkBundling: true })
    expect(regions.edges.some((edge) => edge.kind === 'trunk')).toBe(false)
  })
  it('spreads sibling trunk junctions evenly and deterministically along a shared room border', () => {
    const frames: VisualTopologyFrameInput[] = [
      { id: 'f-hub', key: 'hub', label: '核心机房', kind: 'room', x: 0, y: 0, width: 300, height: 600, memberDeviceIds: ['h1', 'h2', 'h3'] },
      { id: 'f-r1', key: 'r1', label: '机房 1', kind: 'room', x: 700, y: 0, width: 220, height: 140, memberDeviceIds: ['r1a'] },
      { id: 'f-r2', key: 'r2', label: '机房 2', kind: 'room', x: 700, y: 200, width: 220, height: 140, memberDeviceIds: ['r2a'] },
      { id: 'f-r3', key: 'r3', label: '机房 3', kind: 'room', x: 700, y: 400, width: 220, height: 140, memberDeviceIds: ['r3a'] },
      { id: 'f-r4', key: 'r4', label: '机房 4', kind: 'room', x: 700, y: 600, width: 220, height: 140, memberDeviceIds: ['r4a'] }
    ]
    const nodes: VisualTopologyNodeInput[] = [
      node('h1', 'hub', { x: 40, y: 80 }),
      node('h2', 'hub', { x: 40, y: 240 }),
      node('h3', 'hub', { x: 40, y: 400 }),
      node('r1a', 'r1', { x: 740, y: 40 }),
      node('r2a', 'r2', { x: 740, y: 240 }),
      node('r3a', 'r3', { x: 740, y: 440 }),
      node('r4a', 'r4', { x: 740, y: 640 })
    ]
    const links: VisualTopologyLinkInput[] = [
      ...['r1a', 'r2a', 'r3a', 'r4a'].flatMap((peer, pIdx) => [
        link(`l-${pIdx}-1`, 'h1', peer),
        link(`l-${pIdx}-2`, 'h2', peer),
        link(`l-${pIdx}-3`, 'h3', peer)
      ])
    ]
    const plan = buildVisualTopology({ nodes, frames, links, crossRoomTrunkBundling: true, trunkMinLinkCount: 3 })
    const reordered = buildVisualTopology({ nodes: [...nodes].reverse(), frames: [...frames].reverse(), links: [...links].reverse(), crossRoomTrunkBundling: true, trunkMinLinkCount: 3 })
    const hubJunctions = plan.nodes.filter((entry) => entry.kind === 'junction' && entry.frameKey === 'hub')
    expect(hubJunctions).toHaveLength(4)
    const coords = new Set(hubJunctions.map((j) => `${j.x},${j.y}`))
    expect(coords.size).toBe(4)
    for (const j of hubJunctions) {
      expect(j.x).toBeGreaterThan(0)
      expect(j.x + j.width).toBeLessThan(300)
      expect(j.y).toBeGreaterThan(0)
      expect(j.y + j.height).toBeLessThan(600)
    }
    const ysByPeer = ['r1', 'r2', 'r3', 'r4'].map((peerKey) => {
      const trunk = plan.edges.find((e) => e.kind === 'trunk' && (e.sourceFrameKey === peerKey || e.targetFrameKey === peerKey))!
      const jId = trunk.sourceFrameKey === 'hub' ? trunk.source : trunk.target
      return hubJunctions.find((j) => j.id === jId)!.y
    })
    for (let i = 1; i < ysByPeer.length; i++) {
      expect(ysByPeer[i]!).toBeGreaterThan(ysByPeer[i - 1]!)
    }
    expect(reordered.nodes.filter((entry) => entry.kind === 'junction')).toEqual(plan.nodes.filter((entry) => entry.kind === 'junction'))
  })
})
