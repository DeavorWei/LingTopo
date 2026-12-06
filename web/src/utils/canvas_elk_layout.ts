import type { ElkEdgeSection, ElkExtendedEdge, ElkNode, ElkPoint } from 'elkjs/lib/elk-api'
import type { VisualTopologyFrameInput } from './canvas_visual_topology'

export type ElkPortSide = 'NORTH' | 'SOUTH' | 'EAST' | 'WEST'
export interface ElkLayoutNodeInput {
  id: string
  width: number
  /** Full layout height includes external labels; side ports stay within this body. */
  height: number
  bodyHeight?: number
  roomKey?: string
  regionKey?: string
}
export interface ElkLayoutEdgeInput {
  id: string
  source: string
  target: string
  sourcePort?: ElkPortSide
  targetPort?: ElkPortSide
}
export type ElkLayoutFrameInput = Pick<VisualTopologyFrameInput, 'id' | 'key' | 'label' | 'kind' | 'parentKey' | 'memberDeviceIds'>
export interface ElkLayoutInput {
  nodes: readonly ElkLayoutNodeInput[]
  frames?: readonly ElkLayoutFrameInput[]
  edges: readonly ElkLayoutEdgeInput[]
  direction?: 'RIGHT' | 'DOWN'
  origin?: { x: number; y: number }
}
export interface ElkLayoutPosition { id: string; x: number; y: number; width: number; height: number }
export interface ElkLayoutEdgeResult {
  id: string
  source: string
  target: string
  sourcePoint: ElkPoint
  targetPoint: ElkPoint
  /** Absolute coordinates, excluding the two endpoint attachment points. */
  vertices: ElkPoint[]
}
export interface ElkLayoutResult {
  contextKey: string
  positions: ElkLayoutPosition[]
  frames: (ElkLayoutPosition & { key: string })[]
  edges: ElkLayoutEdgeResult[]
}
export interface ElkLayoutWorkerRequest { type: 'layout'; requestId: number; contextKey: string; graph: ElkNode }
export type ElkLayoutWorkerResponse =
  | { type: 'result'; requestId: number; contextKey: string; graph: ElkNode }
  | { type: 'error'; requestId: number; contextKey: string; error: string }

/** Small browser-worker surface, injectable for lifecycle tests. The ELK engine never enters this module. */
export interface ElkLayoutWorker {
  postMessage(message: ElkLayoutWorkerRequest): void
  terminate(): void
  onmessage: ((event: MessageEvent<ElkLayoutWorkerResponse>) => void) | null
  onerror: ((event: ErrorEvent) => void) | null
  onmessageerror: ((event: MessageEvent) => void) | null
}
export interface ElkLayoutRunOptions {
  /** Include project ID, view ID and a revision of the visible topology. */
  contextKey: string
  signal?: AbortSignal
  /** Checked before starting and again immediately before resolving a result. */
  isCurrent?: () => boolean
}
export interface ElkLayoutController {
  layout(input: ElkLayoutInput, options: ElkLayoutRunOptions): Promise<ElkLayoutResult>
  cancel(): void
  dispose(): void
}

interface GroupDescriptor extends ElkLayoutFrameInput { elkId: string }
const ROOT_ID = '@lingtopo:elk:root'
const frameId = (key: string) => '@lingtopo:elk:frame:' + encodeURIComponent(key)
function assertFinite(value: number | undefined, description: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) throw new Error('Invalid ELK ' + description)
  return value
}
function descriptors(input: ElkLayoutInput): Map<string, GroupDescriptor> {
  const groups = new Map<string, GroupDescriptor>()
  for (const frame of input.frames || []) {
    if (groups.has(frame.key)) throw new Error('Duplicate ELK frame key: ' + frame.key)
    groups.set(frame.key, { ...frame, elkId: frameId(frame.key), memberDeviceIds: [...frame.memberDeviceIds] })
  }
  for (const node of input.nodes) {
    if (node.regionKey && !groups.has(node.regionKey)) groups.set(node.regionKey, { id: node.regionKey,
      key: node.regionKey, kind: 'region', elkId: frameId(node.regionKey), memberDeviceIds: [] })
    if (node.roomKey && !groups.has(node.roomKey)) groups.set(node.roomKey, { id: node.roomKey,
      key: node.roomKey, kind: 'room', elkId: frameId(node.roomKey), parentKey: node.regionKey, memberDeviceIds: [] })
  }
  for (const group of groups.values()) {
    if (!group.parentKey && group.kind !== 'region') {
      const members = input.nodes.filter((node) => node.roomKey === group.key || group.memberDeviceIds.includes(node.id))
      const regions = [...new Set(members.map((node) => node.regionKey).filter((key): key is string => !!key && key !== group.key))]
      if (regions.length === 1 && groups.has(regions[0]!)) group.parentKey = regions[0]
      else {
        const parent = [...groups.values()].filter((outer) => outer.kind === 'region' && outer.key !== group.key
          && members.length > 0 && members.every((node) => outer.memberDeviceIds.includes(node.id)))
          .sort((a, b) => a.memberDeviceIds.length - b.memberDeviceIds.length || a.key.localeCompare(b.key))[0]
        if (parent) group.parentKey = parent.key
      }
    }
    const visited = new Set([group.key])
    let parent = group.parentKey
    while (parent && groups.has(parent)) {
      if (visited.has(parent)) throw new Error('Cyclic ELK frame hierarchy: ' + group.key)
      visited.add(parent)
      parent = groups.get(parent)!.parentKey
    }
  }
  return groups
}

function nodeGroup(node: ElkLayoutNodeInput, groups: Map<string, GroupDescriptor>): string | undefined {
  if (node.roomKey && groups.has(node.roomKey)) return node.roomKey
  if (node.regionKey && groups.has(node.regionKey)) return node.regionKey
  return [...groups.values()].filter((group) => group.memberDeviceIds.includes(node.id))
    .sort((a, b) => Number(a.kind === 'region') - Number(b.kind === 'region')
      || a.memberDeviceIds.length - b.memberDeviceIds.length || a.key.localeCompare(b.key))[0]?.key
}

/** Build a compound region -> room -> device graph, with a distinct fixed-side port per physical edge endpoint. */
export function buildElkGraph(input: ElkLayoutInput): ElkNode {
  const groups = descriptors(input)
  const direction = input.direction === 'DOWN' ? 'DOWN' : 'RIGHT'
  const options = { 'elk.algorithm': 'layered', 'elk.direction': direction, 'elk.edgeRouting': 'ORTHOGONAL',
    'elk.hierarchyHandling': 'INCLUDE_CHILDREN', 'elk.spacing.nodeNode': '64', 'elk.spacing.edgeEdge': '16',
    'elk.layered.spacing.nodeNodeBetweenLayers': '112', 'elk.layered.spacing.edgeNodeBetweenLayers': '32',
    'elk.padding': '[top=48,left=32,bottom=32,right=32]', 'elk.randomSeed': '1' }
  const root: ElkNode = { id: ROOT_ID, children: [], edges: [], layoutOptions: { ...options } }
  const physicalById = new Map<string, ElkNode>()
  const groupNodes = new Map<string, ElkNode>()
  const usedIds = new Set([ROOT_ID])
  for (const group of groups.values()) {
    if (usedIds.has(group.elkId)) throw new Error('Duplicate ELK graph ID: ' + group.elkId)
    usedIds.add(group.elkId)
    groupNodes.set(group.key, { id: group.elkId, children: [], layoutOptions: { ...options } })
  }
  for (const node of input.nodes) {
    if (!node.id || usedIds.has(node.id)) throw new Error('Duplicate or reserved ELK node ID: ' + node.id)
    usedIds.add(node.id)
    const width = assertFinite(node.width, 'node width')
    const height = assertFinite(node.height, 'node height')
    const bodyHeight = node.bodyHeight === undefined ? height : assertFinite(node.bodyHeight, 'node body height')
    if (width <= 0 || height <= 0) throw new Error('ELK node dimensions must be positive: ' + node.id)
    if (bodyHeight <= 0 || bodyHeight > height) throw new Error('ELK node body height must be within its layout height: ' + node.id)
    const child: ElkNode = { id: node.id, width, height, ports: [], layoutOptions: { 'elk.portConstraints': 'FIXED_POS' } }
    physicalById.set(node.id, child)
    const groupKey = nodeGroup(node, groups)
    const owner = (groupKey && groupNodes.get(groupKey)) || root
    owner.children!.push(child)
  }
  const nonEmpty = new Set<string>()
  for (const [key, group] of groupNodes) if (group.children!.length) {
    let next: string | undefined = key
    while (next && groups.has(next) && !nonEmpty.has(next)) {
      nonEmpty.add(next)
      next = groups.get(next)!.parentKey
    }
  }
  for (const [key, group] of groupNodes) if (nonEmpty.has(key)) {
    const parentKey = groups.get(key)!.parentKey
    const parent = (parentKey && groupNodes.get(parentKey)) || root
    parent.children!.push(group)
  }
  const edgeIds = new Set<string>()
  input.edges.forEach((edge, index) => {
    if (!edge.id || edgeIds.has(edge.id)) throw new Error('Duplicate ELK edge ID: ' + edge.id)
    edgeIds.add(edge.id)
    const source = physicalById.get(edge.source)
    const target = physicalById.get(edge.target)
    if (!source || !target) throw new Error('Unknown ELK edge endpoint: ' + edge.id)
    const sourcePort = '@lingtopo:elk:port:' + index + ':source'
    const targetPort = '@lingtopo:elk:port:' + index + ':target'
    if (usedIds.has(sourcePort) || usedIds.has(targetPort)) throw new Error('Reserved ELK port ID collision')
    usedIds.add(sourcePort)
    usedIds.add(targetPort)
    source.ports!.push({ id: sourcePort, width: 0, height: 0,
      layoutOptions: { 'elk.port.side': edge.sourcePort || (direction === 'DOWN' ? 'SOUTH' : 'EAST') } })
    target.ports!.push({ id: targetPort, width: 0, height: 0,
      layoutOptions: { 'elk.port.side': edge.targetPort || (direction === 'DOWN' ? 'NORTH' : 'WEST') } })
    root.edges!.push({ id: edge.id, sources: [sourcePort], targets: [targetPort] })
  })
  for (const node of input.nodes) {
    const elkNode = physicalById.get(node.id)!
    const bodyHeight = node.bodyHeight ?? node.height
    for (const side of ['NORTH', 'SOUTH', 'EAST', 'WEST'] as const) {
      const ports = elkNode.ports!.filter((port) => port.layoutOptions?.['elk.port.side'] === side)
      ports.forEach((port, index) => {
        const fraction = (index + 1) / (ports.length + 1)
        const eastWest = side === 'EAST' || side === 'WEST'
        port.x = eastWest ? (side === 'EAST' ? node.width : 0) : node.width * fraction
        // SOUTH stays below the label box; EAST/WEST attach only to the actual body.
        port.y = eastWest ? bodyHeight * fraction : (side === 'SOUTH' ? node.height : 0)
      })
    }
  }
  return root
}

function sectionPath(sections: ElkEdgeSection[]): ElkPoint[] {
  const byId = new Map(sections.map((section) => [section.id, section]))
  const first = sections.find((section) => !section.incomingSections?.some((id) => byId.has(id))) || sections[0]
  const ordered: ElkEdgeSection[] = []
  const seen = new Set<string>()
  let current: ElkEdgeSection | undefined = first
  while (current && !seen.has(current.id)) {
    ordered.push(current)
    seen.add(current.id)
    current = current.outgoingSections?.map((id) => byId.get(id)).find((section) => section && !seen.has(section.id))
  }
  if (ordered.length !== sections.length) throw new Error('Unsupported branched ELK edge sections')
  const points = ordered.flatMap((section) => [section.startPoint, ...(section.bendPoints || []), section.endPoint])
  return points.filter((point, index) => index === 0 || point.x !== points[index - 1]!.x || point.y !== points[index - 1]!.y)
}

/** Flatten all compound-relative node and edge coordinates before handing them to X6. */
export function extractElkLayoutResult(graph: ElkNode, input: ElkLayoutInput, contextKey: string): ElkLayoutResult {
  const origin = { x: input.origin?.x ?? 0, y: input.origin?.y ?? 0 }
  assertFinite(origin.x, 'origin x')
  assertFinite(origin.y, 'origin y')
  const groups = descriptors(input)
  const groupById = new Map([...groups.values()].map((group) => [group.elkId, group]))
  const inputIds = new Set(input.nodes.map((node) => node.id))
  const offsets = new Map<string, ElkPoint>()
  const positions = new Map<string, ElkLayoutPosition>()
  const frames: ElkLayoutResult['frames'] = []
  const edges = new Map<string, { edge: ElkExtendedEdge; ownerId: string }>()
  function visit(node: ElkNode, parent: ElkPoint): void {
    const isRoot = node === graph
    const x = parent.x + (isRoot ? 0 : assertFinite(node.x, 'node x'))
    const y = parent.y + (isRoot ? 0 : assertFinite(node.y, 'node y'))
    offsets.set(node.id, { x, y })
    if (inputIds.has(node.id) || groupById.has(node.id)) {
      const position = { id: node.id, x, y, width: assertFinite(node.width, 'node width'), height: assertFinite(node.height, 'node height') }
      if (inputIds.has(node.id)) positions.set(node.id, position)
      else {
        const group = groupById.get(node.id)!
        frames.push({ ...position, id: group.id, key: group.key })
      }
    }
    for (const edge of node.edges || []) edges.set(edge.id, { edge, ownerId: node.id })
    for (const child of node.children || []) visit(child, { x, y })
  }
  visit(graph, origin)
  if (positions.size !== input.nodes.length) throw new Error('Incomplete ELK node positions')
  const results = input.edges.map((source) => {
    const entry = edges.get(source.id)
    if (!entry?.edge.sections?.length) throw new Error('Missing ELK edge route: ' + source.id)
    const offset = offsets.get(entry.edge.container || entry.ownerId)
    if (!offset) throw new Error('Unknown ELK edge container: ' + source.id)
    const points = sectionPath(entry.edge.sections).map((point) => ({
      x: assertFinite(point.x, 'edge x') + offset.x, y: assertFinite(point.y, 'edge y') + offset.y }))
    if (points.length < 2) throw new Error('Invalid ELK edge route: ' + source.id)
    return { id: source.id, source: source.source, target: source.target,
      sourcePoint: points[0]!, targetPoint: points[points.length - 1]!, vertices: points.slice(1, -1) }
  })
  return { contextKey, positions: input.nodes.map((node) => positions.get(node.id)!), frames, edges: results }
}

function abortError(message: string): Error {
  const error = new Error(message)
  error.name = 'AbortError'
  return error
}
function createLocalWorker(): ElkLayoutWorker {
  return new Worker(new URL('../workers/elk_layout.worker.ts', import.meta.url), { type: 'module', name: 'lingtopo-elk-layout' })
}

/** One active job per canvas. Terminating on every settlement also releases ELK's large heap. */
export function createElkLayoutController(config: { workerFactory?: () => ElkLayoutWorker; timeoutMs?: number } = {}): ElkLayoutController {
  let sequence = 0
  let disposed = false
  let cancelActive: (() => void) | null = null
  const cancel = () => { cancelActive?.() }
  return {
    layout(input, options) {
      cancel()
      if (disposed) return Promise.reject(abortError('ELK layout controller disposed'))
      if (options.signal?.aborted) return Promise.reject(abortError('ELK layout cancelled'))
      let graph: ElkNode
      try {
        if (options.isCurrent && !options.isCurrent()) return Promise.reject(abortError('Stale ELK layout context'))
        graph = buildElkGraph(input)
      } catch (error) { return Promise.reject(error) }
      const requestId = ++sequence
      return new Promise<ElkLayoutResult>((resolve, reject) => {
        let worker: ElkLayoutWorker | undefined
        let timer: ReturnType<typeof setTimeout> | undefined
        let settled = false
        const finish = (error?: unknown, result?: ElkLayoutResult) => {
          if (settled) return
          settled = true
          if (timer !== undefined) clearTimeout(timer)
          options.signal?.removeEventListener('abort', onAbort)
          if (worker) {
            worker.onmessage = null
            worker.onerror = null
            worker.onmessageerror = null
            worker.terminate()
          }
          if (cancelActive === onAbort) cancelActive = null
          if (error) reject(error)
          else resolve(result!)
        }
        const onAbort = () => finish(abortError('ELK layout cancelled'))
        cancelActive = onAbort
        options.signal?.addEventListener('abort', onAbort, { once: true })
        try {
          worker = (config.workerFactory || createLocalWorker)()
          worker.onmessage = (event) => {
            const message = event.data
            if (settled || message.requestId !== requestId || message.contextKey !== options.contextKey) return
            try {
              if (options.signal?.aborted || (options.isCurrent && !options.isCurrent())) {
                finish(abortError('Stale ELK layout context'))
              } else if (message.type === 'error') finish(new Error(message.error))
              else if (message.type === 'result') finish(undefined, extractElkLayoutResult(message.graph, input, options.contextKey))
            } catch (error) { finish(error) }
          }
          worker.onerror = (event) => { event.preventDefault?.(); finish(new Error(event.message || 'ELK worker failed')) }
          worker.onmessageerror = () => finish(new Error('ELK worker returned an unreadable message'))
          const timeout = Number.isFinite(config.timeoutMs) ? Math.max(1, config.timeoutMs!) : 60000
          timer = setTimeout(() => finish(new Error('ELK layout timed out')), timeout)
          // Snapshot only serializable graph data; no stores, refs, or callbacks cross the worker boundary.
          worker.postMessage({ type: 'layout', requestId, contextKey: options.contextKey, graph })
        } catch (error) { finish(error) }
      })
    },
    cancel,
    dispose() { disposed = true; cancel() }
  }
}
