import type { CanvasArrangePrefs } from '@/utils/canvas_theme'

/** Coordinates and dimensions describe the icon/card body, not its labels. */
export interface ArrangeNode {
  id: string
  x: number
  y: number
  width: number
  height: number
  sidePad?: number
  bottomExtra?: number
  hostname?: string
  cabinet?: string
  uStart?: number
  tier?: number
  haPeerIds?: string[]
  roomKey?: string
  uplinkPort?: string
}

export interface ArrangeLink {
  srcDeviceId: string
  dstDeviceId: string
  srcPortName?: string
  dstPortName?: string
  linkUsage?: string
}

export interface ArrangeUplinkCandidate {
  deviceId: string
  hostname: string
  linkKind: 'normal' | 'mgmt' | 'mixed'
  portByDeviceId: Record<string, string>
  minPortName: string
  maxPortName: string
}

export interface ArrangePosition {
  id: string
  x: number
  y: number
}

export interface ArrangeFrame {
  id: string
  x: number
  y: number
  width: number
  height: number
  memberDeviceIds: string[]
}

type Axis = 'h' | 'v'
type Bounds = { left: number; top: number; right: number; bottom: number }
type Extents = { before: number; after: number }
const MIN_GAP = 12
const ROW_TOLERANCE = 36
const IGNORED_UPLINK_LINK_USAGES = new Set(['console', 'peer-link', 'stack-link', 'dad'])
const naturalOrder = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' })

/** Compare port names naturally (e.g. GE1/0/1 < GE1/0/2 < GE1/0/10); empty names sort last. */
export function comparePortNames(a: string, b: string): number {
  const aTrim = (a || '').trim()
  const bTrim = (b || '').trim()
  if (!aTrim && !bTrim) return 0
  if (!aTrim) return 1
  if (!bTrim) return -1
  return naturalOrder.compare(aTrim, bTrim)
}

/**
 * Find visible external devices connected directly to every selected node.
 * Ignores console/peer-link/stack-link/dad; keeps normal and mgmt links.
 * Does not filter candidates by tier (e.g. an OOB MGMT switch may manage a Core switch).
 */
export function findCommonUplinkCandidates(
  selectedNodes: readonly ArrangeNode[],
  allVisibleNodes: readonly ArrangeNode[],
  visibleLinks: readonly ArrangeLink[]
): ArrangeUplinkCandidate[] {
  if (selectedNodes.length < 2) return []
  const selectedIds = new Set(selectedNodes.map((n) => n.id))
  const visibleById = new Map(allVisibleNodes.map((n) => [n.id, n]))
  const avgSelectedCenterY = selectedNodes.reduce((sum, n) => sum + bodyCenter(n, 'v'), 0) / selectedNodes.length

  interface CandidateAcc {
    portsBySelected: Map<string, string>
    hasNormal: boolean
    hasMgmt: boolean
  }
  const byUplink = new Map<string, CandidateAcc>()

  for (const link of visibleLinks) {
    const usage = (link.linkUsage || 'normal').trim().toLowerCase()
    if (IGNORED_UPLINK_LINK_USAGES.has(usage)) continue
    const srcIn = selectedIds.has(link.srcDeviceId)
    const dstIn = selectedIds.has(link.dstDeviceId)
    if (srcIn === dstIn) continue
    const uplinkId = srcIn ? link.dstDeviceId : link.srcDeviceId
    const selectedId = srcIn ? link.srcDeviceId : link.dstDeviceId
    if (!visibleById.has(uplinkId)) continue
    const uplinkPort = (srcIn ? link.dstPortName : link.srcPortName)?.trim() || ''

    let acc = byUplink.get(uplinkId)
    if (!acc) {
      acc = { portsBySelected: new Map(), hasNormal: false, hasMgmt: false }
      byUplink.set(uplinkId, acc)
    }
    if (usage === 'mgmt') acc.hasMgmt = true
    else acc.hasNormal = true

    const prev = acc.portsBySelected.get(selectedId)
    if (prev === undefined || comparePortNames(uplinkPort, prev) < 0) {
      acc.portsBySelected.set(selectedId, uplinkPort)
    }
  }

  const linkKindRank = (kind: ArrangeUplinkCandidate['linkKind']): number =>
    kind === 'normal' ? 0 : kind === 'mixed' ? 1 : 2

  const candidates: Array<{ candidate: ArrangeUplinkCandidate; node: ArrangeNode }> = []
  for (const [uplinkId, acc] of byUplink) {
    if (acc.portsBySelected.size !== selectedIds.size) continue
    const uplinkNode = visibleById.get(uplinkId)!
    const portByDeviceId: Record<string, string> = {}
    const nonEmptyPorts: string[] = []
    for (const [selId, port] of acc.portsBySelected) {
      portByDeviceId[selId] = port
      if (port) nonEmptyPorts.push(port)
    }
    nonEmptyPorts.sort(comparePortNames)
    const linkKind: ArrangeUplinkCandidate['linkKind'] =
      acc.hasNormal && acc.hasMgmt ? 'mixed' : acc.hasMgmt ? 'mgmt' : 'normal'
    candidates.push({
      node: uplinkNode,
      candidate: {
        deviceId: uplinkId,
        hostname: uplinkNode.hostname || uplinkId,
        linkKind,
        portByDeviceId,
        minPortName: nonEmptyPorts[0] || '',
        maxPortName: nonEmptyPorts[nonEmptyPorts.length - 1] || ''
      }
    })
  }

  candidates.sort((a, b) => {
    const aAbove = bodyCenter(a.node, 'v') < avgSelectedCenterY
    const bAbove = bodyCenter(b.node, 'v') < avgSelectedCenterY
    if (aAbove !== bAbove) return aAbove ? -1 : 1
    const kindDiff = linkKindRank(a.candidate.linkKind) - linkKindRank(b.candidate.linkKind)
    if (kindDiff !== 0) return kindDiff
    const tierDiff = tierOf(a.node) - tierOf(b.node)
    if (tierDiff !== 0) return tierDiff
    const cyDiff = bodyCenter(a.node, 'v') - bodyCenter(b.node, 'v')
    if (cyDiff !== 0) return cyDiff
    const cxDiff = bodyCenter(a.node, 'h') - bodyCenter(b.node, 'h')
    if (cxDiff !== 0) return cxDiff
    const hostDiff = naturalOrder.compare(a.candidate.hostname, b.candidate.hostname)
    if (hostDiff !== 0) return hostDiff
    return a.candidate.deviceId.localeCompare(b.candidate.deviceId)
  })

  return candidates.map((entry) => entry.candidate)
}

/** Return shallow copies of nodes annotated with uplink-side port names without mutating inputs. */
export function withUplinkPorts(
  nodes: readonly ArrangeNode[],
  candidate: ArrangeUplinkCandidate | null | undefined
): ArrangeNode[] {
  if (!candidate) return [...nodes]
  return nodes.map((node) => ({ ...node, uplinkPort: candidate.portByDeviceId[node.id] }))
}

function positive(value: number | undefined): number {
  return Number.isFinite(value) ? Math.max(0, value!) : 0
}

function bodyCenter(node: ArrangeNode, axis: Axis): number {
  return axis === 'h' ? node.x + node.width / 2 : node.y + node.height / 2
}

function extents(node: ArrangeNode, axis: Axis, includeLabels: boolean): Extents {
  if (axis === 'h') {
    const half = node.width / 2 + (includeLabels ? positive(node.sidePad) : 0)
    return { before: half, after: half }
  }
  return { before: node.height / 2, after: node.height / 2 + (includeLabels ? positive(node.bottomExtra) : 0) }
}

function boundsOf(nodes: readonly ArrangeNode[], includeLabels: boolean): Bounds {
  let left = Infinity
  let top = Infinity
  let right = -Infinity
  let bottom = -Infinity
  for (const node of nodes) {
    const pad = includeLabels ? positive(node.sidePad) : 0
    left = Math.min(left, node.x - pad)
    top = Math.min(top, node.y)
    right = Math.max(right, node.x + node.width + pad)
    bottom = Math.max(bottom, node.y + node.height + (includeLabels ? positive(node.bottomExtra) : 0))
  }
  return { left, top, right, bottom }
}

function anchorValue(bounds: Bounds, axis: Axis, anchor: CanvasArrangePrefs['anchor']): number {
  const start = axis === 'h' ? bounds.left : bounds.top
  const end = axis === 'h' ? bounds.right : bounds.bottom
  return anchor === 'start' ? start : anchor === 'end' ? end : (start + end) / 2
}

/** Invalid grid sizes leave the coordinate unchanged; decimals are otherwise preserved. */
export function snapArrangeCoordinate(value: number, enabled: boolean, size = 16): number {
  if (!enabled || !Number.isFinite(value) || !Number.isFinite(size) || size <= 0) return value
  return Math.round(value / size) * size
}

function anchorOffset(original: Bounds, arranged: Bounds, axis: Axis, prefs: CanvasArrangePrefs): number {
  return snapArrangeCoordinate(anchorValue(original, axis, prefs.anchor), prefs.snapToGrid)
    - anchorValue(arranged, axis, prefs.anchor)
}

function positions(nodes: readonly ArrangeNode[]): ArrangePosition[] {
  return nodes.map(({ id, x, y }) => ({ id, x, y }))
}

function sortedAlong(nodes: readonly ArrangeNode[], axis: Axis): ArrangeNode[] {
  // Array#sort is stable; exact ties retain caller order rather than sorting by id.
  return [...nodes].sort((a, b) => bodyCenter(a, axis) - bodyCenter(b, axis))
}

function median(values: number[]): number {
  const sorted = values.sort((a, b) => a - b)
  const middle = Math.floor(sorted.length / 2)
  return sorted.length % 2 ? sorted[middle]! : (sorted[middle - 1]! + sorted[middle]!) / 2
}

/**
 * Returns positions in input order. Pitch uses body centers even for asymmetric
 * bottom labels. Only the group anchor is snapped, so exact gaps survive snapping.
 */
export function arrangeNodesWithSpacing(
  nodes: readonly ArrangeNode[],
  axis: Axis,
  prefs: CanvasArrangePrefs
): ArrangePosition[] {
  if (nodes.length < 2) return positions(nodes)
  const ordered = sortedAlong(nodes, axis)
  const value = positive(axis === 'h' ? prefs.horizontalValue : prefs.verticalValue)
  const otherAxis: Axis = axis === 'h' ? 'v' : 'h'
  let orthogonal = 0
  if (prefs.orthogonalAlign === 'top') {
    orthogonal = Math.min(...nodes.map((node) => axis === 'h' ? node.y : node.x))
  } else if (prefs.orthogonalAlign === 'center') {
    orthogonal = median(nodes.map((node) => bodyCenter(node, otherAxis)))
  }
  orthogonal = snapArrangeCoordinate(orthogonal, prefs.snapToGrid)
  const nextById = new Map<string, ArrangeNode>()
  let center = bodyCenter(ordered[0]!, axis)
  ordered.forEach((node, index) => {
    if (index > 0) {
      const previous = ordered[index - 1]!
      const edgeDistance = extents(previous, axis, prefs.includeLabelBounds).after
        + extents(node, axis, prefs.includeLabelBounds).before
      center += prefs.spacingMode === 'gap' ? edgeDistance + value
        : prefs.preventOverlap ? Math.max(value, edgeDistance + MIN_GAP) : value
    }
    const next = { ...node }
    if (axis === 'h') next.x = center - node.width / 2
    else next.y = center - node.height / 2
    if (prefs.orthogonalAlign !== 'none') {
      const coordinate = prefs.orthogonalAlign === 'center'
        ? orthogonal - (axis === 'h' ? node.height : node.width) / 2 : orthogonal
      if (axis === 'h') next.y = coordinate
      else next.x = coordinate
    }
    nextById.set(node.id, next)
  })
  const arranged = nodes.map((node) => nextById.get(node.id)!)
  const offset = anchorOffset(boundsOf(nodes, prefs.includeLabelBounds), boundsOf(arranged, prefs.includeLabelBounds), axis, prefs)
  return arranged.map((node) => ({
    id: node.id,
    x: node.x + (axis === 'h' ? offset : 0),
    y: node.y + (axis === 'v' ? offset : 0)
  }))
}

/** The spacing eyedropper is defined for exactly two devices. */
export function measureNodeSpacing(
  nodes: readonly ArrangeNode[],
  axis: Axis,
  includeLabelBounds = true
): { pitch: number; gap: number } | null {
  if (nodes.length !== 2) return null
  const [first, second] = sortedAlong(nodes, axis)
  const pitch = bodyCenter(second!, axis) - bodyCenter(first!, axis)
  return {
    pitch,
    gap: pitch - extents(first!, axis, includeLabelBounds).after - extents(second!, axis, includeLabelBounds).before
  }
}

/** Group by a fixed first-row Y, avoiding non-transitive fuzzy sort comparisons. */
function readingRows(nodes: readonly ArrangeNode[], useBodyCenters = false): ArrangeNode[][] {
  const rowY = (node: ArrangeNode) => useBodyCenters ? bodyCenter(node, 'v') : node.y
  const byY = [...nodes].sort((a, b) => rowY(a) - rowY(b))
  const rows: ArrangeNode[][] = []
  let firstY = -Infinity
  for (const node of byY) {
    if (!rows.length || rowY(node) - firstY > ROW_TOLERANCE) {
      rows.push([])
      firstY = rowY(node)
    }
    rows[rows.length - 1]!.push(node)
  }
  return rows.map((row) => row.sort((a, b) => bodyCenter(a, 'h') - bodyCenter(b, 'h')))
}

function tierOf(node: ArrangeNode): number {
  return Number.isFinite(node.tier) ? node.tier! : Infinity
}

function gridOrder(nodes: readonly ArrangeNode[], order: CanvasArrangePrefs['gridOrderBy']): ArrangeNode[] {
  if (order === 'canvas_reading') return readingRows(nodes).flat()
  if (order === 'hostname_natural') {
    return [...nodes].sort((a, b) => naturalOrder.compare(a.hostname || a.id, b.hostname || b.id))
  }
  if (order === 'cabinet_u') {
    return [...nodes].sort((a, b) => naturalOrder.compare(a.cabinet || '', b.cabinet || '')
      || (Number.isFinite(a.uStart) ? a.uStart! : Infinity) - (Number.isFinite(b.uStart) ? b.uStart! : Infinity) || 0)
  }
  const ordered = readingRows(nodes).flat().sort((a, b) => tierOf(a) - tierOf(b) || 0)
  const byId = new Map(ordered.map((node) => [node.id, node]))
  const rank = new Map(ordered.map((node, index) => [node.id, index]))
  const neighbors = new Map(ordered.map((node) => [node.id, new Set<string>()]))
  for (const node of ordered) {
    for (const peerId of node.haPeerIds || []) {
      const peer = byId.get(peerId)
      if (!peer || tierOf(peer) !== tierOf(node) || peer.id === node.id) continue
      neighbors.get(node.id)!.add(peerId)
      neighbors.get(peerId)!.add(node.id)
    }
  }
  const result: ArrangeNode[] = []
  const visited = new Set<string>()
  for (const node of ordered) {
    if (visited.has(node.id)) continue
    const queue = [node.id]
    visited.add(node.id)
    for (let i = 0; i < queue.length; i++) {
      const id = queue[i]!
      result.push(byId.get(id)!)
      const peers = [...neighbors.get(id)!].sort((a, b) => rank.get(a)! - rank.get(b)!)
      for (const peerId of peers) {
        if (visited.has(peerId)) continue
        visited.add(peerId)
        queue.push(peerId)
      }
    }
  }
  return result
}

function trackCenters(tracks: Extents[], value: number, prefs: CanvasArrangePrefs): number[] {
  const centers = [0]
  for (let i = 1; i < tracks.length; i++) {
    const edges = tracks[i - 1]!.after + tracks[i]!.before
    centers.push(centers[i - 1]! + (prefs.spacingMode === 'gap' ? edges + value
      : prefs.preventOverlap ? Math.max(value, edges + MIN_GAP) : value))
  }
  return centers
}

/** Rows/columns share body centers; track extents include the widest/tallest labels. */
export function arrangeNodesInGrid(nodes: readonly ArrangeNode[], prefs: CanvasArrangePrefs): ArrangePosition[] {
  if (nodes.length < 2) return positions(nodes)
  const baseOrdered = gridOrder(nodes, prefs.gridOrderBy)
  const ordered = prefs.gridOrderByUplinkPort && baseOrdered.some((n) => Boolean(n.uplinkPort?.trim()))
    ? [...baseOrdered].sort((a, b) => comparePortNames(a.uplinkPort || '', b.uplinkPort || ''))
    : baseOrdered
  const columns = Math.min(nodes.length, Math.max(1, Math.floor(prefs.gridColumns) || 1))
  const rowCount = Math.ceil(nodes.length / columns)
  const remaining = nodes.length % columns
  const lastRowStart = nodes.length - remaining
  const centeredColumnShift =
    remaining && prefs.gridLastRowAlign === 'center' && (columns - remaining) % 2 === 0
      ? (columns - remaining) / 2
      : 0
  const columnOf = (index: number) => (index >= lastRowStart ? centeredColumnShift : 0) + (index % columns)
  const columnExtents: Extents[] = Array.from({ length: columns }, () => ({ before: 0, after: 0 }))
  const rowExtents: Extents[] = Array.from({ length: rowCount }, () => ({ before: 0, after: 0 }))
  ordered.forEach((node, index) => {
    for (const [target, extent] of [
      [columnExtents[columnOf(index)]!, extents(node, 'h', prefs.includeLabelBounds)],
      [rowExtents[Math.floor(index / columns)]!, extents(node, 'v', prefs.includeLabelBounds)]
    ] as const) {
      target.before = Math.max(target.before, extent.before)
      target.after = Math.max(target.after, extent.after)
    }
  })
  const xs = trackCenters(columnExtents, positive(prefs.horizontalValue), prefs)
  const ys = trackCenters(rowExtents, positive(prefs.verticalValue), prefs)
  const arranged = ordered.map((node, index) => ({
    ...node,
    x: xs[columnOf(index)]! - node.width / 2,
    y: ys[Math.floor(index / columns)]! - node.height / 2
  }))
  if (remaining && prefs.gridLastRowAlign === 'center' && centeredColumnShift === 0) {
    const lastRow = arranged.slice(-remaining)
    const lastBounds = boundsOf(lastRow, false)
    const fullBounds = boundsOf(arranged.slice(0, -remaining), false)
    const offset = (fullBounds.left + fullBounds.right - lastBounds.left - lastBounds.right) / 2
    for (const node of lastRow) node.x += offset
  }
  const originalBounds = boundsOf(nodes, prefs.includeLabelBounds)
  const newBounds = boundsOf(arranged, prefs.includeLabelBounds)
  const dx = anchorOffset(originalBounds, newBounds, 'h', prefs)
  const dy = anchorOffset(originalBounds, newBounds, 'v', prefs)
  const byId = new Map(arranged.map((node) => [node.id, node]))
  return nodes.map((node) => ({ id: node.id, x: byId.get(node.id)!.x + dx, y: byId.get(node.id)!.y + dy }))
}

/**
 * Returns member-device positions only; callers regenerate frame overlays.
 * Frames move as rigid bodies and always top/left align. A repeated member is
 * owned by its first frame in input order, so it is translated exactly once.
 */
export function arrangeGroupFrames(
  frames: readonly ArrangeFrame[],
  nodes: readonly ArrangeNode[],
  axis: Axis,
  prefs: CanvasArrangePrefs
): ArrangePosition[] {
  const uniqueFrames = [...new Map(frames.map((frame) => [frame.id, frame])).values()]
  const arranged = arrangeNodesWithSpacing(uniqueFrames, axis, {
    ...prefs,
    spacingMode: 'gap',
    includeLabelBounds: false,
    preventOverlap: false,
    orthogonalAlign: 'top',
    horizontalValue: prefs.roomGapX,
    verticalValue: prefs.roomGapY
  })
  const targets = new Map(arranged.map((position) => [position.id, position]))
  const members = new Map(nodes.map((node) => [node.id, node]))
  const moved = new Map<string, ArrangePosition>()
  for (const frame of uniqueFrames) {
    const target = targets.get(frame.id)!
    const dx = target.x - frame.x
    const dy = target.y - frame.y
    for (const id of frame.memberDeviceIds) {
      const node = members.get(id)
      if (!node || moved.has(id)) continue
      moved.set(id, { id, x: node.x + dx, y: node.y + dy })
    }
  }
  return [...moved.values()]
}

type Room = { key: string; nodes: ArrangeNode[]; bounds: Bounds }

function roomBounds(key: string, nodes: ArrangeNode[], frames: readonly ArrangeFrame[], includeLabels: boolean): Bounds {
  const exact = frames.find((frame) => frame.id === key)
  let frame = exact
  if (!frame) {
    const ids = new Set(nodes.map((node) => node.id))
    let bestCount = 0
    for (const candidate of frames) {
      const count = new Set(candidate.memberDeviceIds.filter((id) => ids.has(id))).size
      if (count <= bestCount) continue
      bestCount = count
      frame = candidate
    }
  }
  return frame ? { left: frame.x, top: frame.y, right: frame.x + frame.width, bottom: frame.y + frame.height }
    : boundsOf(nodes, includeLabels)
}

function roomBands(rooms: Room[]): Room[][] {
  const sorted = [...rooms].sort((a, b) => a.bounds.top - b.bounds.top)
  const bands: Room[][] = []
  let commonTop = Infinity
  let commonBottom = -Infinity
  for (const room of sorted) {
    // Require a common vertical intersection, rather than transitive overlap
    // that can accidentally join an upper and a lower row through a tall room.
    if (!bands.length || Math.min(commonBottom, room.bounds.bottom) <= Math.max(commonTop, room.bounds.top)) {
      bands.push([])
      commonTop = room.bounds.top
      commonBottom = room.bounds.bottom
    } else {
      commonTop = Math.max(commonTop, room.bounds.top)
      commonBottom = Math.min(commonBottom, room.bounds.bottom)
    }
    bands[bands.length - 1]!.push(room)
  }
  return bands
}

/**
 * Aligns body-center baselines only within the same horizontal room band.
 * Each tier keeps its subrow order; its maximum subrow extent gives a uniform
 * safe stride, and the last subrow pushes subsequent tiers down. Missing room
 * or numeric tier metadata is left untouched. Optional frames improve band
 * detection when two rooms' device-only bounds do not vertically overlap.
 */
export function alignCrossRoomTierBaselines(
  nodes: readonly ArrangeNode[],
  prefs: CanvasArrangePrefs,
  frames: readonly ArrangeFrame[] = []
): ArrangePosition[] {
  const grouped = new Map<string, ArrangeNode[]>()
  for (const node of nodes) {
    if (!node.roomKey) continue
    if (!grouped.has(node.roomKey)) grouped.set(node.roomKey, [])
    grouped.get(node.roomKey)!.push(node)
  }
  const rooms = [...grouped].map(([key, members]) => ({
    key,
    nodes: members,
    bounds: roomBounds(key, members, frames, prefs.includeLabelBounds)
  }))
  const result = new Map(nodes.map((node) => [node.id, { ...node }]))
  for (const band of roomBands(rooms)) {
    if (band.filter((room) => room.nodes.some((node) => Number.isFinite(node.tier))).length < 2) continue
    const tiers = [...new Set(band.flatMap((room) => room.nodes.filter((node) => Number.isFinite(node.tier)).map((node) => node.tier!)))].sort((a, b) => a - b)
    const affected: ArrangeNode[] = []
    let lastCenter: number | undefined
    let lastAfter = 0
    for (const tier of tiers) {
      const rowsByRoom = band.map((room) => readingRows(room.nodes.filter((node) => node.tier === tier), true))
      const tierNodes = rowsByRoom.flat(2)
      const before = Math.max(...tierNodes.map((node) => extents(node, 'v', prefs.includeLabelBounds).before))
      const after = Math.max(...tierNodes.map((node) => extents(node, 'v', prefs.includeLabelBounds).after))
      const value = positive(prefs.verticalValue)
      const step = prefs.spacingMode === 'gap' ? before + after + value
        : prefs.preventOverlap ? Math.max(value, before + after + MIN_GAP) : value
      let baseline = Math.min(...rowsByRoom.filter((rows) => rows.length).map((rows) => Math.min(...rows[0]!.map((node) => bodyCenter(node, 'v')))))
      if (lastCenter !== undefined) {
        const edges = lastAfter + before
        const distance = prefs.spacingMode === 'gap' ? edges + value
          : prefs.preventOverlap ? Math.max(value, edges + MIN_GAP) : value
        baseline = Math.max(baseline, lastCenter + distance)
      }
      const rowCount = Math.max(...rowsByRoom.map((rows) => rows.length))
      for (const rows of rowsByRoom) {
        rows.forEach((row, index) => {
          for (const node of row) {
            const target = result.get(node.id)!
            target.y = baseline + index * step - node.height / 2
            affected.push(node)
          }
        })
      }
      lastCenter = baseline + (rowCount - 1) * step
      lastAfter = after
    }
    if (!affected.length) continue
    const originalBounds = boundsOf(affected, prefs.includeLabelBounds)
    const newBounds = boundsOf(affected.map((node) => result.get(node.id)!), prefs.includeLabelBounds)
    const dy = anchorOffset(originalBounds, newBounds, 'v', prefs)
    for (const node of affected) result.get(node.id)!.y += dy
  }
  return nodes.map((node) => {
    const target = result.get(node.id)!
    return { id: node.id, x: target.x, y: target.y }
  })
}
