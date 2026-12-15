import { Registry, type Edge, type EdgeView, type Graph, type Node } from '@antv/x6'
import { normalizeCanvasEdgeRoutingPrefs, type CanvasEdgeRoutingPrefs } from './canvas_theme'

export interface RoutingPoint { x: number; y: number }
export interface RoutingObstacle { id?: string; x: number; y: number; width: number; height: number }
export interface RoutingFrame extends RoutingObstacle { id: string }
export interface RoutingNode extends RoutingFrame { frameId?: string; bottomExtra?: number }
export interface RoutingEdge {
  id: string
  sourceId: string
  targetId: string
  sourcePortName?: string
  targetPortName?: string
  linkUsage?: string
}
export type PortDirection = 'top' | 'right' | 'bottom' | 'left'
export interface DirectionalPort extends RoutingPoint {
  portId: string
  direction: PortDirection
  edgeId: string
  terminal: 'source' | 'target'
}
export interface AllocatedEdgePorts { source: DirectionalPort; target: DirectionalPort }
export interface DirectionalPortAllocation {
  edges: Map<string, AllocatedEdgePorts>
  portsByNode: Map<string, DirectionalPort[]>
}

const center = (rect: RoutingObstacle): RoutingPoint => ({ x: rect.x + rect.width / 2, y: rect.y + rect.height / 2 })
const opposite: Record<PortDirection, PortDirection> = { top: 'bottom', bottom: 'top', left: 'right', right: 'left' }
const SIDES: PortDirection[] = ['top', 'right', 'bottom', 'left']
const PORT_PREFIX = 'auto_route_'
const EPSILON = 1e-6
const copyPoints = (points: readonly RoutingPoint[]): RoutingPoint[] => points.map(({ x, y }) => ({ x, y }))
const finitePoint = (p: RoutingPoint): boolean => Number.isFinite(p.x) && Number.isFinite(p.y)
const distance = (a: RoutingPoint, b: RoutingPoint): number => Math.hypot(b.x - a.x, b.y - a.y)
const same = (a: RoutingPoint, b: RoutingPoint): boolean => Math.abs(a.x - b.x) < EPSILON && Math.abs(a.y - b.y) < EPSILON
const horizontal = (a: RoutingPoint, b: RoutingPoint): boolean => Math.abs(a.y - b.y) < EPSILON

/** Four-side ports use room axes across rooms and peer order for comb fan-out. */
export function allocateDirectionalPorts(
  nodes: readonly RoutingNode[], edges: readonly RoutingEdge[], frames: readonly RoutingFrame[] = []
): DirectionalPortAllocation {
  const byNode = new Map(nodes.map((node) => [node.id, node]))
  const byFrame = new Map(frames.map((frame) => [frame.id, frame]))
  const result: DirectionalPortAllocation = { edges: new Map(), portsByNode: new Map() }
  type Candidate = { node: RoutingNode; peer: RoutingNode; portName: string; port: DirectionalPort }
  const candidates = new Map<string, Map<PortDirection, Candidate[]>>()
  const add = (node: RoutingNode, peer: RoutingNode, portName: string, port: DirectionalPort) => {
    let sides = candidates.get(node.id)
    if (!sides) { sides = new Map(); candidates.set(node.id, sides) }
    const group = sides.get(port.direction) || []
    group.push({ node, peer, portName, port }); sides.set(port.direction, group)
  }
  for (const edge of edges) {
    const source = byNode.get(edge.sourceId), target = byNode.get(edge.targetId)
    if (!source || !target) continue
    const a = center(source), b = center(target)
    let direction: PortDirection
    const usage = (edge.linkUsage || '').toLowerCase().replace(/_/g, '-')
    if (['peer-link', 'dad', 'stack-link'].includes(usage) && Math.abs(a.y - b.y) < 60) {
      direction = b.x >= a.x ? 'right' : 'left'
    } else if (source.frameId && target.frameId && source.frameId !== target.frameId) {
      const fa = center(byFrame.get(source.frameId) || source), fb = center(byFrame.get(target.frameId) || target)
      direction = Math.abs(fb.x - fa.x) >= Math.abs(fb.y - fa.y) * 0.85
        ? (fb.x >= fa.x ? 'right' : 'left') : (fb.y >= fa.y ? 'bottom' : 'top')
    } else {
      direction = Math.abs(b.y - a.y) >= 48 ? (b.y >= a.y ? 'bottom' : 'top') : (b.x >= a.x ? 'right' : 'left')
    }
    const sourcePort: DirectionalPort = { portId: PORT_PREFIX + encodeURIComponent(edge.id) + '_s', edgeId: edge.id, terminal: 'source', direction, x: 0, y: 0 }
    const targetPort: DirectionalPort = { portId: PORT_PREFIX + encodeURIComponent(edge.id) + '_t', edgeId: edge.id, terminal: 'target', direction: opposite[direction], x: 0, y: 0 }
    result.edges.set(edge.id, { source: sourcePort, target: targetPort })
    add(source, target, edge.sourcePortName || '', sourcePort)
    add(target, source, edge.targetPortName || '', targetPort)
  }
  for (const [nodeId, sides] of candidates) {
    const ports: DirectionalPort[] = []
    for (const side of SIDES) {
      const group = sides.get(side) || []
      const verticalSide = side === 'left' || side === 'right'
      group.sort((a, b) => {
        const pa = center(a.peer), pb = center(b.peer)
        return (verticalSide ? pa.y - pb.y || pa.x - pb.x : pa.x - pb.x || pa.y - pb.y)
          || a.portName.localeCompare(b.portName, undefined, { numeric: true }) || a.port.edgeId.localeCompare(b.port.edgeId)
      })
      group.forEach(({ node, port }, index) => {
        const t = group.length === 1 ? 0.5 : 0.18 + 0.64 * index / (group.length - 1)
        port.x = side === 'left' ? 0 : side === 'right' ? node.width : node.width * t
        port.y = side === 'top' ? 0 : side === 'bottom' ? node.height + Math.max(0, node.bottomExtra || 0) + 6 : node.height * t
        ports.push(port)
      })
    }
    result.portsByNode.set(nodeId, ports)
  }
  return result
}

/** Install absolute invisible magnets, retaining the canvas's four manual editing ports. */
export function installDirectionalPorts(
  node: Node,
  ports: readonly DirectionalPort[],
  options: { async?: boolean; updated?: boolean } = {}
): boolean {
  const current = node.getPropByPath<{ groups?: Record<string, any>; items?: ReturnType<Node['getPorts']> }>('ports') || {}
  const currentItems = current.items || node.getPorts()
  if (ports.length === 0 && !currentItems.some((port) => port.id?.startsWith(PORT_PREFIX))) {
    return false
  }
  const existingGroups = current.groups || {}
  const hasAllSmartGroups = SIDES.every((side) => {
    const g = existingGroups['smart-' + side]
    return g?.position?.name === 'absolute' && g?.attrs?.circle?.r === 0 && g?.attrs?.circle?.magnet === true
  })
  const groups = hasAllSmartGroups ? existingGroups : { ...existingGroups }
  if (!hasAllSmartGroups) {
    for (const side of SIDES) {
      groups['smart-' + side] = {
        position: { name: 'absolute' }, attrs: { circle: { r: 0, magnet: true, stroke: 'none', fill: 'none' } }
      }
    }
  }
  const existing = currentItems.filter((port) => !port.id?.startsWith(PORT_PREFIX))
  const items = [...existing, ...ports.map((port) => ({
    id: port.portId, group: 'smart-' + port.direction, args: { x: port.x, y: port.y }
  }))]
  if (hasAllSmartGroups && currentItems.length === items.length) {
    let allSame = true
    for (let i = 0; i < items.length; i++) {
      const a = currentItems[i] as any, b = items[i] as any
      if (a.id !== b.id || a.group !== b.group || a.args?.x !== b.args?.x || a.args?.y !== b.args?.y) {
        allSame = false
        break
      }
    }
    if (allSame) return false
  }
  // X6 deletes edges that still reference a removed port, including hidden edges.
  // Detach only obsolete smart-port references before changing ports; a later visible
  // routing pass assigns their new ports without recreating the physical edge.
  const retained = new Set(items.map((port) => port.id))
  const removed = new Set(currentItems.filter((port) => port.id?.startsWith(PORT_PREFIX) && !retained.has(port.id)).map((port) => port.id))
  if (removed.size) for (const edge of node.model?.getConnectedEdges(node) || []) {
    for (const side of ['source', 'target'] as const) {
      const terminal = edge.getTerminal(side)
      if ('cell' in terminal && terminal.cell === node.id && terminal.port && removed.has(terminal.port)) {
        delete terminal.port
        edge.setTerminal(side, terminal, {}, options)
      }
    }
  }
  // Apply groups and items atomically; unchanged ports already returned above.
  node.setPropByPath(['ports'], { ...current, groups, items }, { ...options, rewrite: true })
  return true
}

export interface RoutingConfigContext {
  source?: RoutingNode
  target?: RoutingNode
  nodes?: readonly RoutingNode[]
  frames?: readonly RoutingFrame[]
  sourceDirection?: PortDirection
  targetDirection?: PortDirection
}
export type EdgeRoutingConfig = Pick<Edge.Metadata, 'router' | 'connector'>

/** X6 2.x expects a callable fallbackRouter, NOT the string 'orth'. */
export function buildX6EdgeRoutingConfig(prefs: unknown, context: RoutingConfigContext = {}): EdgeRoutingConfig {
  const normalized = normalizeCanvasEdgeRoutingPrefs(prefs)
  const connector = normalized.connectorMode === 'rounded' ? { name: 'rounded', args: { radius: 8 } }
    : normalized.connectorMode === 'jumpover' ? { name: 'jumpover', args: { type: 'arc', size: 6, radius: 4 } }
      : { name: 'normal' }
  if (normalized.routerMode === 'direct') return { router: { name: 'normal' }, connector }
  if (normalized.routerMode === 'orth') return { router: { name: 'orth', args: { padding: 16 } }, connector }
  // ELK is explicit: until its worker supplies vertices, preserve a safe orthogonal route.
  if (normalized.routerMode === 'elk_orth') return { router: { name: 'orth', args: { padding: 16 } }, connector }
  const terminalFrames = [context.source?.frameId, context.target?.frameId].filter((id): id is string => !!id)
  const excludeNodes = normalized.avoidThirdPartyRooms ? terminalFrames : (context.frames || []).map((frame) => frame.id)
  const maxBottom = Math.max(0, ...(context.nodes || [context.source, context.target]).map((node) => node?.bottomExtra || 0))
  return {
    router: {
      name: 'manhattan',
      args: {
        step: 16, maxLoopCount: 800,
        // Final grid snapping can turn off-grid comb-port terminal segments diagonal.
        snapToGrid: false, precision: 8,
        padding: { top: 16, right: 16, bottom: Math.max(16, maxBottom + 10), left: 16 },
        excludeShapes: ['lingtopo-domain-frame', 'lingtopo-annotation', 'lingtopo-junction'],
        excludeNodes: [...new Set(excludeNodes)], excludeTerminals: ['source', 'target'],
        ...(context.sourceDirection ? { startDirections: [context.sourceDirection] } : {}),
        ...(context.targetDirection ? { endDirections: [context.targetDirection] } : {}),
        fallbackRouter: Registry.Router.presets.orth
      }
    }, connector
  }
}

/** Remove duplicates/straight intermediate points without snapping off-grid port coordinates. */
export function simplifyRoutePoints(raw: readonly RoutingPoint[]): RoutingPoint[] {
  const result: RoutingPoint[] = []
  for (const p of raw) {
    if (!finitePoint(p)) return []
    if (result.length && same(result[result.length - 1]!, p)) continue
    while (result.length >= 2) {
      const a = result[result.length - 2]!, b = result[result.length - 1]!
      if ((Math.abs(a.x - b.x) < EPSILON && Math.abs(b.x - p.x) < EPSILON && (b.y - a.y) * (p.y - b.y) >= 0)
        || (horizontal(a, b) && horizontal(b, p) && (b.x - a.x) * (p.x - b.x) >= 0)) result.pop()
      else break
    }
    result.push({ x: p.x, y: p.y })
  }
  return result
}

export function isOrthogonalRoute(points: readonly RoutingPoint[]): boolean {
  return points.length >= 2 && points.every(finitePoint) && points.every((p, i) => i === 0 || horizontal(points[i - 1]!, p) || Math.abs(points[i - 1]!.x - p.x) < EPSILON)
}

/** Test complete segments, including any doglegs introduced near endpoints. */
export function routeAvoidsObstacles(points: readonly RoutingPoint[], obstacles: readonly RoutingObstacle[], clearance = 0): boolean {
  if (!isOrthogonalRoute(points)) return false
  let routeMinX = Infinity, routeMaxX = -Infinity, routeMinY = Infinity, routeMaxY = -Infinity
  for (const p of points) {
    if (p.x < routeMinX) routeMinX = p.x
    if (p.x > routeMaxX) routeMaxX = p.x
    if (p.y < routeMinY) routeMinY = p.y
    if (p.y > routeMaxY) routeMaxY = p.y
  }
  for (const box of obstacles) {
    const left = box.x - clearance, right = box.x + box.width + clearance
    const top = box.y - clearance, bottom = box.y + box.height + clearance
    if (routeMaxX <= left + EPSILON || routeMinX >= right - EPSILON || routeMaxY <= top + EPSILON || routeMinY >= bottom - EPSILON) continue
    for (let i = 1; i < points.length; i++) {
      const a = points[i - 1]!, b = points[i]!
      if (horizontal(a, b)) {
        if (a.y > top + EPSILON && a.y < bottom - EPSILON && Math.max(a.x, b.x) > left + EPSILON && Math.min(a.x, b.x) < right - EPSILON) return false
      } else if (a.x > left + EPSILON && a.x < right - EPSILON && Math.max(a.y, b.y) > top + EPSILON && Math.min(a.y, b.y) < bottom - EPSILON) return false
    }
  }
  return true
}

export interface RoutingPadding { top: number; right: number; bottom: number; left: number }
export interface FastOrthogonalRouteOptions {
  source: RoutingPoint
  target: RoutingPoint
  sourceDirection: PortDirection
  targetDirection: PortDirection
  /** Exclude source/target devices and every containing terminal frame before calling. */
  obstacles?: readonly RoutingObstacle[]
  padding?: number | RoutingPadding
}

/** Bounded, obstacle-validated corridor candidates; undefined requests native Manhattan. */
export function buildFastOrthogonalRoute(options: FastOrthogonalRouteOptions): RoutingPoint[] | undefined {
  const { source, target, sourceDirection, targetDirection } = options
  if (!finitePoint(source) || !finitePoint(target) || same(source, target)) return undefined
  const vectors: Record<PortDirection, RoutingPoint> = { top: { x: 0, y: -1 }, right: { x: 1, y: 0 }, bottom: { x: 0, y: 1 }, left: { x: -1, y: 0 } }
  const sv = vectors[sourceDirection], tv = vectors[targetDirection]
  if (!sv || !tv) return undefined
  const rawPadding = options.padding ?? 16
  const pad = (side: keyof RoutingPadding) => {
    const value = typeof rawPadding === 'number' ? rawPadding : rawPadding[side]
    return Number.isFinite(value) ? Math.max(0, value) : 16
  }
  const top = pad('top'), right = pad('right'), bottom = pad('bottom'), left = pad('left')
  const obstacles: RoutingObstacle[] = []
  for (const box of options.obstacles || []) {
    if (![box.x, box.y, box.width, box.height].every(Number.isFinite) || box.width < 0 || box.height < 0) return undefined
    obstacles.push({ x: box.x - left, y: box.y - top, width: box.width + left + right, height: box.height + top + bottom })
  }
  const a = { x: source.x + sv.x * 20, y: source.y + sv.y * 20 }
  const b = { x: target.x + tv.x * 20, y: target.y + tv.y * 20 }
  const midX = (a.x + b.x) / 2, midY = (a.y + b.y) / 2
  const baseline = Math.abs(source.x - target.x) + Math.abs(source.y - target.y)
  let best: RoutingPoint[] | undefined, bestScore = Infinity
  const seen = new Set<string>()
  const offer = (raw: readonly RoutingPoint[]) => {
    const points = simplifyRoutePoints(raw)
    if (!isOrthogonalRoute(points)) return
    let key = ''
    for (let i = 0; i < points.length; i++) {
      if (i > 0) key += '|'
      key += points[i]!.x + ',' + points[i]!.y
    }
    if (seen.has(key)) return
    seen.add(key)
    const first = points[1]!, last = points[points.length - 2]!
    if ((first.x - source.x) * sv.x + (first.y - source.y) * sv.y < 20 - EPSILON
      || (last.x - target.x) * tv.x + (last.y - target.y) * tv.y < 20 - EPSILON) return
    let length = 0
    for (let i = 1; i < points.length; i++) length += distance(points[i - 1]!, points[i]!)
    if (length > baseline * 3 + 160) return
    const score = length + (points.length - 2) * 12
    if (score >= bestScore || !routeAvoidsObstacles(points, obstacles)) return
    best = points; bestScore = score
  }
  offer([source, target])
  offer([source, a, { x: a.x, y: b.y }, b, target])
  offer([source, a, { x: b.x, y: a.y }, b, target])
  offer([source, a, { x: midX, y: a.y }, { x: midX, y: b.y }, b, target])
  offer([source, a, { x: a.x, y: midY }, { x: b.x, y: midY }, b, target])
  if (best) return best
  const envMinX = Math.min(a.x, b.x) - 2, envMaxX = Math.max(a.x, b.x) + 2
  const envMinY = Math.min(a.y, b.y) - 2, envMaxY = Math.max(a.y, b.y) + 2
  const blockingXs = new Set<number>([a.x, b.x]), blockingYs = new Set<number>([a.y, b.y])
  const otherXs = new Set<number>(), otherYs = new Set<number>()
  let blockMinX = Infinity, blockMaxX = -Infinity, blockMinY = Infinity, blockMaxY = -Infinity
  for (const box of obstacles) {
    const bx0 = box.x - 1, bx1 = box.x + box.width + 1
    const by0 = box.y - 1, by1 = box.y + box.height + 1
    const intersects = bx1 > envMinX && bx0 < envMaxX && by1 > envMinY && by0 < envMaxY
    if (intersects) {
      if (bx0 < blockMinX) blockMinX = bx0
      if (bx1 > blockMaxX) blockMaxX = bx1
      if (by0 < blockMinY) blockMinY = by0
      if (by1 > blockMaxY) blockMaxY = by1
      blockingXs.add(bx0); blockingXs.add(bx1)
      blockingYs.add(by0); blockingYs.add(by1)
    } else {
      otherXs.add(bx0); otherXs.add(bx1)
      otherYs.add(by0); otherYs.add(by1)
    }
  }
  if (Number.isFinite(blockMinX)) {
    blockingXs.add(blockMinX); blockingXs.add(blockMaxX)
    blockingYs.add(blockMinY); blockingYs.add(blockMaxY)
  }
  const channels = (primary: Set<number>, fallback: Set<number>, mid: number) => {
    const pList = [...primary].sort((x, y) => Math.abs(x - mid) - Math.abs(y - mid) || x - y)
    if (pList.length >= 16) return pList.slice(0, 16)
    const fList = [...fallback].filter((v) => !primary.has(v)).sort((x, y) => Math.abs(x - mid) - Math.abs(y - mid) || x - y)
    return [...pList, ...fList].slice(0, 16)
  }
  for (const x of channels(blockingXs, otherXs, midX)) offer([source, a, { x, y: a.y }, { x, y: b.y }, b, target])
  for (const y of channels(blockingYs, otherYs, midY)) offer([source, a, { x: a.x, y }, { x: b.x, y }, b, target])
  return best
}

export interface RoutePath { id: string; points: readonly RoutingPoint[]; excludeObstacleIds?: readonly string[] }
export interface SeparatedRoutePath extends Omit<RoutePath, 'points'> { points: RoutingPoint[] }
export interface CorridorSeparationOptions { laneSpacing?: number; clearance?: number; maxLaneAttempts?: number }
interface RouteSegment { route: number; index: number; horizontal: boolean; coordinate: number; min: number; max: number }

function shiftedPath(points: readonly RoutingPoint[], offsets: readonly number[]): RoutingPoint[] {
  const count = points.length - 1
  if (count < 1) return copyPoints(points)
  const lines = offsets.map((offset, i) => ({ horizontal: horizontal(points[i]!, points[i + 1]!), coordinate: (horizontal(points[i]!, points[i + 1]!) ? points[i]!.y : points[i]!.x) + offset }))
  const first = points[0]!, last = points[count]!
  const result: RoutingPoint[] = [{ ...first }]
  const firstLine = lines[0]!, lastLine = lines[count - 1]!
  if (offsets[0]) {
    const next = points[1]!, stem = Math.min(20, distance(first, next) / 3)
    const tip = firstLine.horizontal ? { x: first.x + Math.sign(next.x - first.x) * stem, y: first.y } : { x: first.x, y: first.y + Math.sign(next.y - first.y) * stem }
    result.push(tip, firstLine.horizontal ? { x: tip.x, y: firstLine.coordinate } : { x: firstLine.coordinate, y: tip.y })
  }
  for (let i = 1; i < count; i++) {
    const previous = lines[i - 1]!, current = lines[i]!
    // Consecutive collinear segments are removed before calling this helper.
    result.push(previous.horizontal ? { x: current.coordinate, y: previous.coordinate } : { x: previous.coordinate, y: current.coordinate })
  }
  if (offsets[count - 1]) {
    const previous = points[count - 1]!, stem = Math.min(20, distance(previous, last) / 3)
    const tip = lastLine.horizontal ? { x: last.x - Math.sign(last.x - previous.x) * stem, y: last.y } : { x: last.x, y: last.y - Math.sign(last.y - previous.y) * stem }
    result.push(lastLine.horizontal ? { x: tip.x, y: lastLine.coordinate } : { x: lastLine.coordinate, y: tip.y }, tip)
  }
  result.push({ ...last })
  return simplifyRoutePoints(result)
}

/**
 * Group collinear segments with an O(M log M) interval sweep, then try 7px lanes.
 * Geometry validation is deliberately conservative: no safe lane means no movement.
 * Pass device total bounds + retained third-party frames, excluding each route's own
 * terminal devices/frames via excludeObstacleIds. Only vertices (slice(1,-1)) go to X6.
 */
export function separateCorridorTracks(
  paths: readonly RoutePath[], obstacles: readonly RoutingObstacle[] = [], options: CorridorSeparationOptions = {}
): SeparatedRoutePath[] {
  const spacing = Number.isFinite(options.laneSpacing) && (options.laneSpacing || 0) > 0 ? options.laneSpacing! : 7
  const clearance = Number.isFinite(options.clearance) ? Math.max(0, options.clearance!) : 2
  const attempts = Math.max(1, Math.min(64, Math.round(options.maxLaneAttempts || 16)))
  const originals = paths.map((route) => simplifyRoutePoints(route.points))
  const result = paths.map((route, i) => ({ ...route, points: copyPoints(originals[i]!) }))
  const offsets = originals.map((points) => Array.from({ length: Math.max(0, points.length - 1) }, () => 0))
  const groups = new Map<string, RouteSegment[]>()
  originals.forEach((points, route) => {
    if (!isOrthogonalRoute(points)) return
    for (let index = 0; index < points.length - 1; index++) {
      const a = points[index]!, b = points[index + 1]!, h = horizontal(a, b)
      const coordinate = h ? a.y : a.x, min = Math.min(h ? a.x : a.y, h ? b.x : b.y), max = Math.max(h ? a.x : a.y, h ? b.x : b.y)
      if (max - min < spacing * 2) continue
      const key = (h ? 'h:' : 'v:') + Math.round(coordinate / EPSILON)
      const segments = groups.get(key) || []
      segments.push({ route, index, horizontal: h, coordinate, min, max }); groups.set(key, segments)
    }
  })
  const process = (component: RouteSegment[]) => {
    if (new Set(component.map((s) => s.route)).size < 2) return
    const axis = component[0]!.horizontal ? 'x' : 'y', cross = axis === 'x' ? 'y' : 'x'
    const first = originals[component[0]!.route]!, last = first[first.length - 1]!
    const flow = first.length === 4 ? Math.sign(first[2]![axis] - first[1]![axis]) : 0, direction = Math.sign(last[cross] - first[0]![cross])
    const laneDirection = (Math.abs(component[0]!.coordinate - first[0]![cross]) < Math.abs(last[cross] - component[0]!.coordinate) ? -1 : 1) * direction
    const order = flow * laneDirection * direction
    // Ordered Z-shaped combs need monotone lanes; alternating +/- lanes cross peers.
    let comb = !!direction && component.every(({ route, index }) => {
      const p = originals[route]!
      return index === 1 && p.length === 4 && Math.abs(p[0]![cross] - first[0]![cross]) < EPSILON && Math.abs(p[3]![cross] - last[cross]) < EPSILON && Math.sign(p[2]![axis] - p[1]![axis]) === flow
    })
    if (comb) {
      component.sort((a, b) => (originals[a.route]![0]![axis] - originals[b.route]![0]![axis]) * order)
      comb = component.every((s, i) => !i || (originals[s.route]![3]![axis] - originals[component[i - 1]!.route]![3]![axis]) * order >= -EPSILON)
    }
    if (!comb) component.sort((a, b) => paths[a.route]!.id.localeCompare(paths[b.route]!.id) || a.index - b.index)
    const placed: { offset: number; min: number; max: number; route: number }[] = []
    for (const segment of component) {
      const currentOffsets = offsets[segment.route]!, original = originals[segment.route]!
      const excluded = new Set(paths[segment.route]!.excludeObstacleIds || [])
      const blockers = obstacles.filter((obstacle) => !obstacle.id || !excluded.has(obstacle.id))
      let accepted = false
      for (let attempt = 0; attempt <= attempts; attempt++) {
        const offset = comb ? (placed.length ? placed[placed.length - 1]!.offset - laneDirection * spacing : 0) - laneDirection * spacing * attempt
          : attempt === 0 ? 0 : Math.ceil(attempt / 2) * spacing * (attempt % 2 ? 1 : -1)
        if (comb && ((segment.coordinate + offset - first[0]![cross]) * direction < 20 - EPSILON || (last[cross] - segment.coordinate - offset) * direction < 20 - EPSILON)) continue
        if (placed.some((p) => p.route !== segment.route && Math.min(p.max, segment.max) - Math.max(p.min, segment.min) > EPSILON && Math.abs(p.offset - offset) < spacing - EPSILON)) continue
        const trial = currentOffsets.slice(); trial[segment.index] = offset
        const candidate = shiftedPath(original, trial)
        if (!routeAvoidsObstacles(candidate, blockers, clearance)) continue
        currentOffsets[segment.index] = offset; result[segment.route]!.points = candidate
        placed.push({ offset, min: segment.min, max: segment.max, route: segment.route }); accepted = true; break
      }
      if (!accepted) placed.push({ offset: currentOffsets[segment.index]!, min: segment.min, max: segment.max, route: segment.route })
    }
  }
  for (const segments of groups.values()) {
    segments.sort((a, b) => a.min - b.min || a.max - b.max)
    let component: RouteSegment[] = [], end = -Infinity
    for (const segment of segments) {
      if (segment.min >= end - EPSILON) { process(component); component = []; end = -Infinity }
      component.push(segment); end = Math.max(end, segment.max)
    }
    process(component)
  }
  return result
}

export type RouteLabelTextAnchor = 'start' | 'middle' | 'end'
export interface RouteLabelPositions {
  source: Edge.LabelPositionObject
  target: Edge.LabelPositionObject
  aggregate: Edge.LabelPositionObject
  sourceTextAnchor: RouteLabelTextAnchor
  targetTextAnchor: RouteLabelTextAnchor
}
export interface RouteLabelPositionOptions {
  sourceLabel?: string
  targetLabel?: string
  sourceBottomClearance?: number
  targetBottomClearance?: number
}

function estimatePortLabelHalfWidth(text?: string): number {
  const trimmed = (text || '').trim()
  if (!trimmed) return 24
  let units = 0
  for (const ch of trimmed) {
    units += (ch.codePointAt(0) || 0) > 0x2e7f ? 1.7 : 1
  }
  // 10.5px bold Consolas + 3.5px stroke halo on both sides.
  return Math.min(46, Math.max(16, Math.ceil((units * 6.2 + 4) / 2)))
}

/** Label distances are normalized along the complete polyline; text never rotates. */
export function buildRouteLabelPositions(raw: readonly RoutingPoint[], options: RouteLabelPositionOptions = {}): RouteLabelPositions {
  const points = simplifyRoutePoints(raw)
  const lengths = points.slice(1).map((point, index) => distance(points[index]!, point))
  const total = lengths.reduce((sum, length) => sum + length, 0)
  const position = (absolute: number): Edge.LabelPositionObject => ({
    distance: total > 0 ? Math.min(1, Math.max(0, absolute / total)) : 0.5,
    offset: { x: 0, y: 0 },
    angle: 0,
    options: { keepGradient: false, ensureLegibility: true }
  })
  if (!lengths.length || total <= EPSILON) {
    return {
      source: position(0),
      target: position(0),
      aggregate: position(0),
      sourceTextAnchor: 'middle',
      targetTextAnchor: 'middle'
    }
  }
  const last = lengths.length - 1
  const resolveTerminal = (
    from: RoutingPoint,
    to: RoutingPoint,
    segLen: number,
    labelText?: string,
    bottomClearance = 0
  ): { distance: number; textAnchor: RouteLabelTextAnchor } => {
    if (segLen <= EPSILON) return { distance: 0, textAnchor: 'middle' }
    const ux = (to.x - from.x) / segLen
    const uy = (to.y - from.y) / segLen
    const ay = Math.abs(uy)
    const halfW = estimatePortLabelHalfWidth(labelText)
    const halfH = 6.5
    const edgeGap = 14
    const horizDesired = halfW + edgeGap
    const vertDesired = halfH + edgeGap
    const blend = ay <= 0.5 ? 0 : ay >= 0.85 ? 1 : (ay - 0.5) / 0.35
    let desired = horizDesired * (1 - blend) + vertDesired * blend
    if (bottomClearance > 0 && uy > 0.65) {
      desired = Math.max(desired, (bottomClearance + halfH + 8) / uy)
    }
    const maxByTotal = total * 0.35
    if (lengths.length === 1) {
      return { distance: Math.min(desired, maxByTotal), textAnchor: 'middle' }
    }
    const safeSegMax = segLen > 16 ? segLen - 8 : segLen / 2
    if (horizontal(from, to) && segLen < desired + 8 && segLen >= 12) {
      return {
        distance: Math.min(14, safeSegMax, maxByTotal),
        textAnchor: ux >= 0 ? 'start' : 'end'
      }
    }
    return { distance: Math.min(desired, safeSegMax, maxByTotal), textAnchor: 'middle' }
  }

  const src = resolveTerminal(points[0]!, points[1]!, lengths[0]!, options.sourceLabel, options.sourceBottomClearance)
  const tgt = resolveTerminal(points[points.length - 1]!, points[points.length - 2]!, lengths[last]!, options.targetLabel, options.targetBottomClearance)
  let longest = lengths.length > 2 ? 1 : 0
  const end = lengths.length > 2 ? last : lengths.length
  for (let index = longest + 1; index < end; index++) if (lengths[index]! > lengths[longest]!) longest = index
  const aggregateDistance = lengths.slice(0, longest).reduce((sum, length) => sum + length, 0) + lengths[longest]! / 2
  return {
    source: position(src.distance),
    target: position(total - tgt.distance),
    aggregate: position(aggregateDistance),
    sourceTextAnchor: src.textAnchor,
    targetTextAnchor: tgt.textAnchor
  }
}

export type LabelObstacleRect = RoutingObstacle
export interface PortLabelLayoutItem {
  edgeId: string
  points: readonly RoutingPoint[]
  isIndividual: boolean
  sourceLabel?: string
  targetLabel?: string
  aggregateLabel?: string
  sourceBottomClearance?: number
  targetBottomClearance?: number
}
export interface PortLabelLayoutOptions {
  slideStep?: number
  maxSlide?: number
  labelHeight?: number
  labelPadX?: number
}

function rectOverlapArea(a: RoutingObstacle, b: RoutingObstacle): number {
  const overlapW = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x)
  const overlapH = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y)
  if (overlapW <= EPSILON || overlapH <= EPSILON) return 0
  return overlapW * overlapH
}

function samplePolylineAtDistance(
  points: readonly RoutingPoint[],
  lengths: readonly number[],
  dist: number
): { point: RoutingPoint; segmentIndex: number; offsetInSegment: number } {
  if (!lengths.length) return { point: points[0] || { x: 0, y: 0 }, segmentIndex: 0, offsetInSegment: 0 }
  let remaining = Math.max(0, dist)
  for (let i = 0; i < lengths.length; i++) {
    const len = lengths[i]!
    if (remaining <= len + EPSILON || i === lengths.length - 1) {
      const clamped = len > EPSILON ? Math.min(len, Math.max(0, remaining)) : 0
      const t = len > EPSILON ? clamped / len : 0
      const a = points[i]!, b = points[i + 1]!
      return {
        point: { x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t },
        segmentIndex: i,
        offsetInSegment: clamped
      }
    }
    remaining -= len
  }
  const last = points[points.length - 1]!
  return { point: { x: last.x, y: last.y }, segmentIndex: lengths.length - 1, offsetInSegment: lengths[lengths.length - 1]! }
}

function labelRectAt(
  point: RoutingPoint,
  width: number,
  height: number,
  textAnchor: RouteLabelTextAnchor
): RoutingObstacle {
  const x = textAnchor === 'start' ? point.x : textAnchor === 'end' ? point.x - width : point.x - width / 2
  return { x, y: point.y - height / 2, width, height }
}

function cornerSafeDistance(
  absDist: number,
  vertexDists: readonly number[],
  directionSign: 1 | -1,
  minAbs: number,
  maxAbs: number
): number | null {
  if (vertexDists.length <= 2) return absDist
  let candidate = absDist
  const interior = vertexDists.slice(1, -1)
  for (const v of interior) {
    if (Math.abs(candidate - v) < 8 - EPSILON) {
      const nudged = v + directionSign * 8
      if (nudged < minAbs - EPSILON || nudged > maxAbs + EPSILON) return null
      candidate = Math.min(maxAbs, Math.max(minAbs, nudged))
      if (interior.some((other) => Math.abs(candidate - other) < 8 - EPSILON)) return null
    }
  }
  return candidate
}

/**
 * Deterministic 1D along-cable collision solver: keeps every label centered on its
 * own cable polyline while sliding along the path to avoid fixed obstacles and
 * neighboring labels.
 */
export function resolvePortLabelLayouts(
  items: readonly PortLabelLayoutItem[],
  obstacles: readonly LabelObstacleRect[] = [],
  options: PortLabelLayoutOptions = {}
): Map<string, RouteLabelPositions> {
  const step = Number.isFinite(options.slideStep) && (options.slideStep || 0) > 0 ? options.slideStep! : 14
  const maxSlide = Number.isFinite(options.maxSlide) && (options.maxSlide || 0) > 0 ? options.maxSlide! : 240
  const labelHeight = Number.isFinite(options.labelHeight) && (options.labelHeight || 0) > 0 ? options.labelHeight! : 15
  const labelPadX = Number.isFinite(options.labelPadX) && (options.labelPadX || 0) >= 0 ? options.labelPadX! : 4

  const fixedObstacles: RoutingObstacle[] = obstacles
    .filter((o) => Number.isFinite(o.x) && Number.isFinite(o.y) && Number.isFinite(o.width) && Number.isFinite(o.height) && o.width > 0 && o.height > 0)
    .map((o) => ({ x: o.x, y: o.y, width: o.width, height: o.height }))

  const CELL_SIZE = 128
  const fixedGrid = new Map<string, number[]>()
  const placedGrid = new Map<string, number[]>()
  const insertRect = (grid: Map<string, number[]>, id: number, rect: RoutingObstacle) => {
    const x0 = Math.floor(rect.x / CELL_SIZE)
    const x1 = Math.floor((rect.x + rect.width) / CELL_SIZE)
    const y0 = Math.floor(rect.y / CELL_SIZE)
    const y1 = Math.floor((rect.y + rect.height) / CELL_SIZE)
    for (let cx = x0; cx <= x1; cx++) {
      for (let cy = y0; cy <= y1; cy++) {
        const key = cx + ',' + cy
        let bucket = grid.get(key)
        if (!bucket) { bucket = []; grid.set(key, bucket) }
        bucket.push(id)
      }
    }
  }
  fixedObstacles.forEach((obs, idx) => insertRect(fixedGrid, idx, obs))
  const fixedStamps = new Int32Array(fixedObstacles.length)
  const placedStamps: number[] = []
  let queryStamp = 0
  const queryOverlapArea = (grid: Map<string, number[]>, rects: readonly RoutingObstacle[], stamps: Int32Array | number[], rect: RoutingObstacle): number => {
    const stamp = ++queryStamp
    let area = 0
    const x0 = Math.floor(rect.x / CELL_SIZE)
    const x1 = Math.floor((rect.x + rect.width) / CELL_SIZE)
    const y0 = Math.floor(rect.y / CELL_SIZE)
    const y1 = Math.floor((rect.y + rect.height) / CELL_SIZE)
    for (let cx = x0; cx <= x1; cx++) {
      for (let cy = y0; cy <= y1; cy++) {
        const bucket = grid.get(cx + ',' + cy)
        if (!bucket) continue
        for (let i = 0; i < bucket.length; i++) {
          const idx = bucket[i]!
          if (stamps[idx] === stamp) continue
          stamps[idx] = stamp
          area += rectOverlapArea(rect, rects[idx]!)
        }
      }
    }
    return area
  }

  const results = new Map<string, RouteLabelPositions>()
  interface PreparedItem {
    item: PortLabelLayoutItem
    points: RoutingPoint[]
    lengths: number[]
    total: number
    vertexDists: number[]
    base: RouteLabelPositions
  }
  const prepared: PreparedItem[] = []
  for (const item of items) {
    const points = simplifyRoutePoints(item.points)
    const lengths = points.slice(1).map((p, i) => distance(points[i]!, p))
    const total = lengths.reduce((sum, len) => sum + len, 0)
    const vertexDists: number[] = [0]
    let acc = 0
    for (const len of lengths) {
      acc += len
      vertexDists.push(acc)
    }
    const base = buildRouteLabelPositions(points, {
      sourceLabel: item.sourceLabel,
      targetLabel: item.targetLabel,
      sourceBottomClearance: item.sourceBottomClearance,
      targetBottomClearance: item.targetBottomClearance
    })
    results.set(item.edgeId, base)
    prepared.push({ item, points, lengths, total, vertexDists, base })
  }

  const placedLabels: RoutingObstacle[] = []
  interface TerminalTask {
    prepared: PreparedItem
    terminal: 'source' | 'target'
    baseDist: number
    baseAnchor: RouteLabelTextAnchor
    width: number
    height: number
    endpoint: RoutingPoint
    outAngle: number
  }
  const tasks: TerminalTask[] = []
  for (const entry of prepared) {
    if (!entry.item.isIndividual || !entry.lengths.length || entry.total <= EPSILON) continue
    const { item, points, total, base } = entry
    const srcPt = points[0]!
    const srcNext = points[1]!
    const dstPt = points[points.length - 1]!
    const dstPrev = points[points.length - 2]!
    tasks.push({
      prepared: entry,
      terminal: 'source',
      baseDist: base.source.distance * total,
      baseAnchor: base.sourceTextAnchor,
      width: estimatePortLabelHalfWidth(item.sourceLabel) * 2 + labelPadX,
      height: labelHeight,
      endpoint: srcPt,
      outAngle: Math.atan2(srcNext.y - srcPt.y, srcNext.x - srcPt.x)
    })
    tasks.push({
      prepared: entry,
      terminal: 'target',
      baseDist: (1 - base.target.distance) * total,
      baseAnchor: base.targetTextAnchor,
      width: estimatePortLabelHalfWidth(item.targetLabel) * 2 + labelPadX,
      height: labelHeight,
      endpoint: dstPt,
      outAngle: Math.atan2(dstPrev.y - dstPt.y, dstPrev.x - dstPt.x)
    })
  }

  tasks.sort((a, b) => {
    const aTight = a.prepared.total < 180 ? 0 : 1
    const bTight = b.prepared.total < 180 ? 0 : 1
    if (aTight !== bTight) return aTight - bTight
    if (aTight === 0 && Math.abs(a.prepared.total - b.prepared.total) > EPSILON) {
      return a.prepared.total - b.prepared.total
    }
    const ay = Math.round(a.endpoint.y / 4) - Math.round(b.endpoint.y / 4)
    if (ay !== 0) return ay
    const ax = Math.round(a.endpoint.x / 4) - Math.round(b.endpoint.x / 4)
    if (ax !== 0) return ax
    if (Math.abs(a.outAngle - b.outAngle) > 1e-4) return a.outAngle - b.outAngle
    return a.prepared.item.edgeId.localeCompare(b.prepared.item.edgeId) || a.terminal.localeCompare(b.terminal)
  })

  for (const task of tasks) {
    const { points, lengths, total, vertexDists } = task.prepared
    const isSource = task.terminal === 'source'
    const d0 = task.baseDist
    const dMax = Math.max(d0, Math.min(total * 0.44, d0 + maxSlide))
    const minAbs = isSource ? d0 : total - dMax
    const maxAbs = isSource ? dMax : total - d0
    const dirSign: 1 | -1 = isSource ? 1 : -1

    const candidates: { d: number; anchor: RouteLabelTextAnchor }[] = [{ d: d0, anchor: task.baseAnchor }]
    for (let d = d0 + step; d <= dMax + EPSILON; d += step) {
      const clampedD = Math.min(dMax, d)
      const rawAbs = isSource ? clampedD : total - clampedD
      const safeAbs = lengths.length > 1 ? cornerSafeDistance(rawAbs, vertexDists, dirSign, minAbs, maxAbs) : rawAbs
      if (safeAbs === null) continue
      const safeD = isSource ? safeAbs : total - safeAbs
      if (candidates.some((c) => Math.abs(c.d - safeD) < 0.5)) continue
      candidates.push({ d: safeD, anchor: 'middle' })
    }
    if (dMax > d0 + 1 && !candidates.some((c) => Math.abs(c.d - dMax) < 1)) {
      const rawAbs = isSource ? dMax : total - dMax
      const safeAbs = lengths.length > 1 ? cornerSafeDistance(rawAbs, vertexDists, dirSign, minAbs, maxAbs) : rawAbs
      if (safeAbs !== null) {
        const safeD = isSource ? safeAbs : total - safeAbs
        if (!candidates.some((c) => Math.abs(c.d - safeD) < 0.5)) {
          candidates.push({ d: safeD, anchor: 'middle' })
        }
      }
    }

    let bestDist = d0
    let bestAnchor: RouteLabelTextAnchor = task.baseAnchor
    let bestRect: RoutingObstacle = labelRectAt(
      samplePolylineAtDistance(points, lengths, isSource ? d0 : total - d0).point,
      task.width,
      task.height,
      task.baseAnchor
    )
    let bestPenalty = Infinity

    for (const candidate of candidates) {
      const abs = isSource ? candidate.d : total - candidate.d
      const sampled = samplePolylineAtDistance(points, lengths, abs)
      const rect = labelRectAt(sampled.point, task.width, task.height, candidate.anchor)
      const obstacleOverlap = queryOverlapArea(fixedGrid, fixedObstacles, fixedStamps, rect)
      const labelOverlap = queryOverlapArea(placedGrid, placedLabels, placedStamps, rect)
      if (obstacleOverlap === 0 && labelOverlap === 0) {
        bestDist = candidate.d
        bestAnchor = candidate.anchor
        bestRect = rect
        break
      }
      const penalty = obstacleOverlap * 4 + labelOverlap + (candidate.d - d0) * 0.001
      if (penalty < bestPenalty) {
        bestPenalty = penalty
        bestDist = candidate.d
        bestAnchor = candidate.anchor
        bestRect = rect
      }
    }

    const placedIdx = placedLabels.length
    placedLabels.push(bestRect)
    placedStamps.push(0)
    insertRect(placedGrid, placedIdx, bestRect)
    const entry = results.get(task.prepared.item.edgeId)!
    const normalized = Math.min(1, Math.max(0, (isSource ? bestDist : total - bestDist) / total))
    const nextPos: Edge.LabelPositionObject = {
      distance: normalized,
      offset: { x: 0, y: 0 },
      angle: 0,
      options: { keepGradient: false, ensureLegibility: true }
    }
    if (isSource) {
      entry.source = nextPos
      entry.sourceTextAnchor = bestAnchor
    } else {
      entry.target = nextPos
      entry.targetTextAnchor = bestAnchor
    }
  }

  for (const entry of prepared) {
    const { item, points, lengths, total, base } = entry
    if (item.isIndividual || !lengths.length || total <= EPSILON) continue
    const aggText = (item.aggregateLabel || '').trim()
    if (!aggText) continue
    const last = lengths.length - 1
    let longest = lengths.length > 2 ? 1 : 0
    const end = lengths.length > 2 ? last : lengths.length
    for (let index = longest + 1; index < end; index++) if (lengths[index]! > lengths[longest]!) longest = index
    const segStart = lengths.slice(0, longest).reduce((sum, len) => sum + len, 0)
    const segEnd = segStart + lengths[longest]!
    const minAbs = lengths.length > 1 && segStart > EPSILON ? Math.min(segEnd, segStart + 8) : segStart
    const maxAbs = lengths.length > 1 && segEnd < total - EPSILON ? Math.max(minAbs, segEnd - 8) : segEnd
    const midAbs = base.aggregate.distance * total
    const aggWidth = estimatePortLabelHalfWidth(aggText) * 2 + 12
    const aggHeight = 20

    const offsets = [0, step, -step, step * 2, -step * 2, step * 3, -step * 3]
    let bestAbs = Math.min(maxAbs, Math.max(minAbs, midAbs))
    let bestRect = labelRectAt(samplePolylineAtDistance(points, lengths, bestAbs).point, aggWidth, aggHeight, 'middle')
    let bestPenalty = Infinity

    for (const off of offsets) {
      const abs = midAbs + off
      if (abs < minAbs - EPSILON || abs > maxAbs + EPSILON) continue
      const clamped = Math.min(maxAbs, Math.max(minAbs, abs))
      const rect = labelRectAt(samplePolylineAtDistance(points, lengths, clamped).point, aggWidth, aggHeight, 'middle')
      const obstacleOverlap = queryOverlapArea(fixedGrid, fixedObstacles, fixedStamps, rect)
      const labelOverlap = queryOverlapArea(placedGrid, placedLabels, placedStamps, rect)
      if (obstacleOverlap === 0 && labelOverlap === 0) {
        bestAbs = clamped
        bestRect = rect
        break
      }
      const penalty = obstacleOverlap * 4 + labelOverlap + Math.abs(off) * 0.001
      if (penalty < bestPenalty) {
        bestPenalty = penalty
        bestAbs = clamped
        bestRect = rect
      }
    }

    const placedIdx = placedLabels.length
    placedLabels.push(bestRect)
    placedStamps.push(0)
    insertRect(placedGrid, placedIdx, bestRect)
    const res = results.get(item.edgeId)!
    res.aggregate = {
      distance: Math.min(1, Math.max(0, bestAbs / total)),
      offset: { x: 0, y: 0 },
      angle: 0,
      options: { keepGradient: false, ensureLegibility: true }
    }
  }

  return results
}

/** Read the rendered polyline after X6 has calculated the edge view. */
export function captureX6RoutePath(view: EdgeView): RoutingPoint[] {
  const source = view.sourcePoint || view.sourceAnchor, target = view.targetPoint || view.targetAnchor
  if (!source || !target) return []
  return simplifyRoutePoints([source, ...(view.routePoints || []), target])
}

export function collectAffectedRouteEdgeIds(edges: readonly RoutingEdge[], movedNodeIds: Iterable<string>): string[] {
  const ids = new Set(movedNodeIds)
  return edges.filter((edge) => ids.has(edge.sourceId) || ids.has(edge.targetId)).map((edge) => edge.id)
}

export function buildDragRoutingConfig(affectedEdgeCount: number, prefs?: CanvasEdgeRoutingPrefs | unknown): EdgeRoutingConfig {
  const routerMode = prefs ? normalizeCanvasEdgeRoutingPrefs(prefs).routerMode : 'manhattan'
  if (routerMode === 'direct') {
    return { router: { name: 'normal' }, connector: { name: 'normal' } }
  }
  return { router: affectedEdgeCount > 60 ? { name: 'normal' } : { name: 'orth', args: { padding: 12 } }, connector: { name: 'normal' } }
}

/** Degrade affected edges once per gesture. Restore callback recomputes/caches routes. */
export function withDragRoutingDegradation(
  graph: Graph,
  affectedEdgeIds: Iterable<string>,
  recompute?: () => void,
  prefs?: CanvasEdgeRoutingPrefs | unknown
): (options?: { preserveVertices?: boolean }) => void {
  const edges = [...new Set(affectedEdgeIds)].map((id) => graph.getCellById(id)).filter((cell): cell is Edge => !!cell?.isEdge())
  const saved = edges.map((edge) => ({
    edge,
    router: edge.getRouter(),
    connector: edge.getConnector(),
    vertices: edge.getVertices().map((p) => ({ x: p.x, y: p.y }))
  }))
  const config = buildDragRoutingConfig(edges.length, prefs)
  const renderer = (graph as any).renderer
  const canFlushView = typeof graph.findViewByCell === 'function' && typeof renderer?.requestViewUpdate === 'function'
  const applyEdgeOpts = (edge: Edge, vertices: { x: number; y: number }[], router: Edge.RouterData | undefined, connector: Edge.ConnectorData | undefined) => {
    if (!canFlushView) {
      edge.setVertices(vertices)
      if (router) edge.setRouter(router); else edge.removeRouter()
      if (connector) edge.setConnector(connector); else edge.removeConnector()
      return
    }
    const opts = { updated: true }
    edge.setVertices(vertices, opts)
    if (router) edge.setRouter(router, opts); else edge.removeRouter(opts)
    if (connector) edge.setConnector(connector, opts); else edge.removeConnector(opts)
    const view = graph.findViewByCell(edge)
    if (view) renderer.requestViewUpdate(view, view.getFlag('update'), { async: false })
  }
  graph.batchUpdate('degrade-smart-routes', () => {
    for (const edge of edges) applyEdgeOpts(edge, [], config.router as any, config.connector as any)
  })
  let restored = false
  return (options?: { preserveVertices?: boolean }) => {
    if (restored) return
    restored = true
    const preserveVertices = Boolean(options?.preserveVertices)
    graph.batchUpdate('restore-smart-routes', () => {
      for (const { edge, router, connector, vertices } of saved) {
        if (graph.getCellById(edge.id) !== edge) continue
        applyEdgeOpts(edge, preserveVertices ? vertices : [], router, connector)
      }
      if (!preserveVertices) recompute?.()
    })
  }
}

export interface RouteCacheKeyInput {
  nodes: readonly RoutingNode[]
  edges?: readonly RoutingEdge[]
  frames?: readonly RoutingFrame[]
  prefs?: CanvasEdgeRoutingPrefs | unknown
}
/** Geometry and routing prefs only: viewport pan/zoom never invalidates paths. */
export function createRouteCacheKey(input: RouteCacheKeyInput): string {
  const sorted = <T extends { id: string }>(items: readonly T[]): T[] => [...items].sort((a, b) => a.id.localeCompare(b.id))
  return JSON.stringify({
    nodes: sorted(input.nodes).map((n) => [n.id, n.x, n.y, n.width, n.height, n.frameId || '', n.bottomExtra || 0]),
    edges: sorted(input.edges || []).map((e) => [e.id, e.sourceId, e.targetId, e.sourcePortName || '', e.targetPortName || '', e.linkUsage || '']),
    frames: sorted(input.frames || []).map((f) => [f.id, f.x, f.y, f.width, f.height]),
    prefs: normalizeCanvasEdgeRoutingPrefs(input.prefs)
  })
}

/** Bounded per-edge cache. No live X6 objects and no mutable references escape. */
export class EdgeRouteCache {
  private readonly entries = new Map<string, { key: string; points: RoutingPoint[] }>()
  constructor(private readonly maxEntries = 2000) {}
  get size(): number { return this.entries.size }
  get(edgeId: string, key: string): RoutingPoint[] | undefined {
    const entry = this.entries.get(edgeId)
    return entry?.key === key ? copyPoints(entry.points) : undefined
  }
  set(edgeId: string, key: string, points: readonly RoutingPoint[]): void {
    if (this.maxEntries <= 0 || !points.every(finitePoint)) return
    this.entries.delete(edgeId)
    this.entries.set(edgeId, { key, points: copyPoints(points) })
    while (this.entries.size > this.maxEntries) this.entries.delete(this.entries.keys().next().value!)
  }
  invalidate(edgeIds?: Iterable<string>): void {
    if (!edgeIds) this.entries.clear()
    else for (const id of edgeIds) this.entries.delete(id)
  }
  clear(): void { this.entries.clear() }
}
