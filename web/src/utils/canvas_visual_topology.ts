/** Pure view projection. The input devices, physical links and frame membership are never changed. */
export interface VisualTopologyNodeInput {
  id: string
  x: number
  y: number
  width: number
  height: number
  roomKey?: string
  regionKey?: string
  label?: string
  tier?: string
}

export interface VisualTopologyFrameInput {
  id: string
  key: string
  label?: string
  kind?: 'room' | 'region'
  parentKey?: string
  x: number
  y: number
  width: number
  height: number
  memberDeviceIds: readonly string[]
}

export interface VisualTopologyLinkInput {
  id: string
  src_device_id: string
  dst_device_id: string
  src_port_rate?: string
  dst_port_rate?: string
}

export interface VisualTopologyNode extends VisualTopologyNodeInput {
  kind: 'device' | 'collapsed' | 'junction'
  frameKey?: string
  memberDeviceIds?: string[]
  deviceCount?: number
  tierCounts?: Record<string, number>
  linkIds?: string[]
}

export interface VisualTopologyEdge {
  id: string
  source: string
  target: string
  kind: 'physical' | 'collapsed' | 'branch' | 'trunk'
  linkIds: string[]
  label: string
  strokeWidth: number
  sourceFrameKey?: string
  targetFrameKey?: string
}

export interface VisualTopologyInput {
  /** Only currently visible physical devices/links should be supplied. */
  nodes: readonly VisualTopologyNodeInput[]
  links: readonly VisualTopologyLinkInput[]
  frames: readonly VisualTopologyFrameInput[]
  collapsedFrameKeys?: readonly string[]
  crossRoomTrunkBundling?: boolean
  trunkMinLinkCount?: number
}

export interface VisualTopologyPlan {
  nodes: VisualTopologyNode[]
  edges: VisualTopologyEdge[]
  hiddenDeviceIds: string[]
  /** Original physical edges replaced by a visual edge, or hidden inside a collapsed frame. */
  hiddenLinkIds: string[]
  hiddenFrameKeys: string[]
  endpointByDeviceId: Record<string, string>
}

const ordered = (values: Iterable<string>): string[] => [...new Set(values)].sort()
const pair = (a: string, b: string): [string, string] => a < b ? [a, b] : [b, a]
const pairKey = (a: string, b: string): string => JSON.stringify(pair(a, b))
const token = (value: string): string => encodeURIComponent(value)
const collapsedId = (key: string): string => 'visual:collapsed:' + token(key)

function frameContainsFrame(outer: VisualTopologyFrameInput, inner: VisualTopologyFrameInput, byKey: Map<string, VisualTopologyFrameInput>): boolean {
  const visited = new Set<string>()
  let parent = inner.parentKey
  while (parent && !visited.has(parent)) {
    if (parent === outer.key) return true
    visited.add(parent)
    parent = byKey.get(parent)?.parentKey
  }
  const members = new Set(outer.memberDeviceIds)
  return outer.memberDeviceIds.length > inner.memberDeviceIds.length
    && inner.memberDeviceIds.length > 0 && inner.memberDeviceIds.every((id) => members.has(id))
}

type JunctionSide = 'left' | 'right' | 'top' | 'bottom'

interface PlacedJunction {
  node: VisualTopologyNode
  frame: VisualTopologyFrameInput
  other: VisualTopologyFrameInput
  side: JunctionSide
  otherCx: number
  otherCy: number
}

function junction(frame: VisualTopologyFrameInput, other: VisualTopologyFrameInput, id: string, linkIds: string[]): PlacedJunction {
  const cx = frame.x + frame.width / 2
  const cy = frame.y + frame.height / 2
  const otherCx = other.x + other.width / 2
  const otherCy = other.y + other.height / 2
  const dx = otherCx - cx
  const dy = otherCy - cy
  const horizontal = Math.abs(dx) >= Math.abs(dy)
  const side: JunctionSide = horizontal ? (dx >= 0 ? 'right' : 'left') : (dy >= 0 ? 'bottom' : 'top')
  const x = horizontal ? (dx >= 0 ? frame.x + frame.width - 8 : frame.x + 8) : cx
  const y = horizontal ? cy : (dy >= 0 ? frame.y + frame.height - 8 : frame.y + 8)
  return {
    node: { id, kind: 'junction', x: x - 4, y: y - 4, width: 8, height: 8,
      frameKey: frame.key, roomKey: frame.key, regionKey: frame.parentKey, linkIds: [...linkIds] },
    frame,
    other,
    side,
    otherCx,
    otherCy
  }
}

function spreadSiblingJunctions(placed: readonly PlacedJunction[]): void {
  const groups = new Map<string, PlacedJunction[]>()
  for (const item of placed) {
    const key = `${item.frame.key}::${item.side}`
    let list = groups.get(key)
    if (!list) { list = []; groups.set(key, list) }
    list.push(item)
  }
  for (const list of groups.values()) {
    if (list.length <= 1) continue
    const { frame, side } = list[0]!
    const isVerticalSide = side === 'left' || side === 'right'
    list.sort((a, b) =>
      (isVerticalSide ? a.otherCy - b.otherCy : a.otherCx - b.otherCx)
      || a.other.key.localeCompare(b.other.key)
      || a.node.id.localeCompare(b.node.id)
    )
    const borderLen = isVerticalSide ? frame.height : frame.width
    const margin = Math.min(36, Math.max(12, Math.floor((borderLen - 16) / 6)))
    const usable = Math.max(0, borderLen - margin * 2)
    const step = Math.min(48, usable / Math.max(1, list.length - 1))
    const totalSpan = step * (list.length - 1)
    const centerCoord = isVerticalSide ? frame.y + frame.height / 2 : frame.x + frame.width / 2
    const minCoord = (isVerticalSide ? frame.y : frame.x) + 10
    const maxCoord = (isVerticalSide ? frame.y + frame.height : frame.x + frame.width) - 10
    list.forEach((item, index) => {
      const raw = Math.round(centerCoord - totalSpan / 2 + index * step)
      const coord = minCoord <= maxCoord ? Math.min(maxCoord, Math.max(minCoord, raw)) : Math.round(centerCoord)
      if (isVerticalSide) item.node.y = coord - 4
      else item.node.x = coord - 4
    })
  }
}

/** Deterministic projection; collapse is performed before optional room trunk bundling. */
export function buildVisualTopology(input: VisualTopologyInput): VisualTopologyPlan {
  const nodeById = new Map(input.nodes.map((node) => [node.id, node]))
  const frames = [...new Map(input.frames.map((frame) => [frame.key, frame])).values()]
  const frameByKey = new Map(frames.map((frame) => [frame.key, frame]))
  const collapsedKeys = new Set(input.collapsedFrameKeys || [])
  const candidates = frames.filter((frame) => collapsedKeys.has(frame.key)
    && frame.memberDeviceIds.some((id) => nodeById.has(id)))
  // An outer collapsed region owns every member even when a nested room was collapsed earlier.
  const collapsed = candidates.filter((frame) => !candidates.some((outer) => outer !== frame
    && frameContainsFrame(outer, frame, frameByKey)))
    .sort((a, b) => b.memberDeviceIds.length - a.memberDeviceIds.length || a.key.localeCompare(b.key))
  const ownerById = new Map<string, VisualTopologyFrameInput>()
  for (const frame of collapsed) {
    for (const id of frame.memberDeviceIds) if (nodeById.has(id) && !ownerById.has(id)) ownerById.set(id, frame)
  }
  const endpointByDeviceId: Record<string, string> = Object.fromEntries(input.nodes.map((node) => [node.id,
    ownerById.has(node.id) ? collapsedId(ownerById.get(node.id)!.key) : node.id]))
  const roomFramesByDevId = new Map<string, VisualTopologyFrameInput[]>()
  for (const frame of frames) {
    if (frame.kind === 'region') continue
    for (const memberId of frame.memberDeviceIds) {
      let list = roomFramesByDevId.get(memberId)
      if (!list) { list = []; roomFramesByDevId.set(memberId, list) }
      list.push(frame)
    }
  }
  const roomById = new Map<string, string>()
  for (const node of input.nodes) {
    const room = node.roomKey || (roomFramesByDevId.get(node.id) || [])
      .slice()
      .sort((a, b) => a.memberDeviceIds.length - b.memberDeviceIds.length || a.key.localeCompare(b.key))[0]?.key
    if (room) roomById.set(node.id, room)
  }
  const nodes: VisualTopologyNode[] = input.nodes.filter((node) => !ownerById.has(node.id))
    .map((node) => ({ ...node, roomKey: roomById.get(node.id), kind: 'device' }))
  for (const frame of collapsed) {
    const members = input.nodes.filter((node) => ownerById.get(node.id) === frame)
    if (!members.length) continue
    const tierCounts: Record<string, number> = Object.create(null)
    for (const node of members) {
      const tier = node.tier || '未分层'
      tierCounts[tier] = (tierCounts[tier] || 0) + 1
    }
    nodes.push({ id: collapsedId(frame.key), kind: 'collapsed', frameKey: frame.key,
      label: frame.label || frame.key, x: frame.x, y: frame.y, width: 220, height: 84,
      roomKey: frame.kind === 'region' ? undefined : frame.key,
      regionKey: frame.kind === 'region' ? frame.key : frame.parentKey,
      memberDeviceIds: members.map((node) => node.id), deviceCount: members.length, tierCounts })
  }
  const hiddenLinks = new Set<string>()
  const physical: VisualTopologyEdge[] = []
  const groupedCollapsed = new Map<string, VisualTopologyEdge>()
  const linkById = new Map<string, VisualTopologyLinkInput>()
  for (const link of input.links) {
    if (linkById.has(link.id) || !nodeById.has(link.src_device_id) || !nodeById.has(link.dst_device_id)) continue
    linkById.set(link.id, link)
    const source = endpointByDeviceId[link.src_device_id]!
    const target = endpointByDeviceId[link.dst_device_id]!
    const remapped = source !== link.src_device_id || target !== link.dst_device_id
    if (remapped) {
      hiddenLinks.add(link.id)
      if (source === target) continue
      const key = pairKey(source, target)
      let edge = groupedCollapsed.get(key)
      if (!edge) {
        const [from, to] = pair(source, target)
        edge = { id: 'visual:aggregate:' + token(key), source: from, target: to,
          kind: 'collapsed', linkIds: [], label: '', strokeWidth: 2 }
        groupedCollapsed.set(key, edge)
      }
      edge.linkIds.push(link.id)
    } else physical.push({ id: link.id, source, target, kind: 'physical', linkIds: [link.id], label: '',
      strokeWidth: 1.5, sourceFrameKey: roomById.get(source), targetFrameKey: roomById.get(target) })
  }
  const visibleById = new Map(nodes.map((node) => [node.id, node]))
  for (const edge of groupedCollapsed.values()) {
    edge.linkIds.sort()
    edge.label = '×' + edge.linkIds.length
    edge.sourceFrameKey = visibleById.get(edge.source)?.frameKey || roomById.get(edge.source)
    edge.targetFrameKey = visibleById.get(edge.target)?.frameKey || roomById.get(edge.target)
  }
  const trunkGroups = new Map<string, VisualTopologyEdge[]>()
  if (input.crossRoomTrunkBundling) for (const edge of physical) {
    const a = edge.sourceFrameKey
    const b = edge.targetFrameKey
    if (!a || !b || a === b || !frameByKey.has(a) || !frameByKey.has(b)
      || frameByKey.get(a)!.kind === 'region' || frameByKey.get(b)!.kind === 'region') continue
    const key = pairKey(a, b)
    const group = trunkGroups.get(key) || []
    group.push(edge)
    trunkGroups.set(key, group)
  }
  const threshold = typeof input.trunkMinLinkCount === 'number' && Number.isFinite(input.trunkMinLinkCount)
    ? Math.min(50, Math.max(2, Math.round(input.trunkMinLinkCount))) : 3
  const bundledIds = new Set<string>()
  const bundledEdges: VisualTopologyEdge[] = []
  const placedJunctions: PlacedJunction[] = []
  for (const [key, group] of [...trunkGroups].sort(([a], [b]) => a.localeCompare(b))) {
    if (group.length < threshold) continue
    const [aKey, bKey] = pair(group[0]!.sourceFrameKey!, group[0]!.targetFrameKey!)
    const a = frameByKey.get(aKey)!
    const b = frameByKey.get(bKey)!
    const ids = ordered(group.flatMap((edge) => edge.linkIds))
    const prefix = 'visual:trunk:' + token(key)
    const aPlaced = junction(a, b, prefix + ':src', ids)
    const bPlaced = junction(b, a, prefix + ':dst', ids)
    placedJunctions.push(aPlaced, bPlaced)
    const aJunction = aPlaced.node
    const bJunction = bPlaced.node
    nodes.push(aJunction, bJunction)
    const branches = new Map<string, VisualTopologyEdge>()
    for (const edge of group) {
      bundledIds.add(edge.id)
      hiddenLinks.add(edge.id)
      for (const deviceId of [edge.source, edge.target]) {
        const roomKey = roomById.get(deviceId)!
        const junc = roomKey === aKey ? aJunction : bJunction
        let branch = branches.get(deviceId)
        if (!branch) {
          branch = { id: prefix + ':branch:' + token(deviceId), source: deviceId, target: junc.id,
            kind: 'branch', linkIds: [], label: '', strokeWidth: 1.5,
            sourceFrameKey: roomKey, targetFrameKey: roomKey }
          branches.set(deviceId, branch)
        }
        branch.linkIds.push(...edge.linkIds)
      }
    }
    const rates = ordered(ids.flatMap((id) => [linkById.get(id)?.src_port_rate || '', linkById.get(id)?.dst_port_rate || '']).filter(Boolean))
    bundledEdges.push(...[...branches.values()].map((edge) => ({ ...edge, linkIds: ordered(edge.linkIds) })),
      { id: prefix, source: aJunction.id, target: bJunction.id, kind: 'trunk', linkIds: ids,
        label: '跨机房光缆 ×' + ids.length + (rates.length ? ' · ' + rates.join('/') : ''), strokeWidth: 3.6,
        sourceFrameKey: aKey, targetFrameKey: bKey })
  }
  spreadSiblingJunctions(placedJunctions)
  const hiddenFrameKeys = frames.filter((frame) => {
    const members = frame.memberDeviceIds.filter((id) => nodeById.has(id))
    return members.length > 0 && members.every((id) => ownerById.has(id))
      && new Set(members.map((id) => ownerById.get(id)!.key)).size === 1
  }).map((frame) => frame.key)
  return { nodes, edges: [...physical.filter((edge) => !bundledIds.has(edge.id)), ...groupedCollapsed.values(), ...bundledEdges],
    hiddenDeviceIds: input.nodes.filter((node) => ownerById.has(node.id)).map((node) => node.id),
    hiddenLinkIds: ordered(hiddenLinks), hiddenFrameKeys: ordered(hiddenFrameKeys), endpointByDeviceId }
}
