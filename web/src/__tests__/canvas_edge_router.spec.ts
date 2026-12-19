import { describe, expect, it, vi } from 'vitest'
import { Model, Point, Rectangle, Registry, Shape, type EdgeView, type Graph } from '@antv/x6'
import {
  EdgeRouteCache, allocateDirectionalPorts, buildDragRoutingConfig, buildRouteLabelPositions,
  buildX6EdgeRoutingConfig, buildFastOrthogonalRoute, captureX6RoutePath, collectAffectedRouteEdgeIds, createRouteCacheKey,
  installDirectionalPorts, isOrthogonalRoute, resolvePortLabelLayouts, routeAvoidsObstacles, separateCorridorTracks,
  type RoutePath, type RoutingEdge, type RoutingNode, withDragRoutingDegradation
} from '@/utils/canvas_edge_router'

const node = (id: string, x: number, y: number, extra: Partial<RoutingNode> = {}): RoutingNode => ({ id, x, y, width: 68, height: 50, ...extra })
const edge = (id: string, sourceId: string, targetId: string, extra: Partial<RoutingEdge> = {}): RoutingEdge => ({ id, sourceId, targetId, ...extra })
const path = (id: string, values: number[][]): RoutePath => ({ id, points: values.map(([x, y]) => ({ x: x!, y: y! })) })

function realRouterScene(blocker?: { x: number; y: number; width: number; height: number }) {
  const model = new Model()
  const a = new Shape.Rect({ id: 'a', x: 0, y: 0, width: 64, height: 48 })
  const b = new Shape.Rect({ id: 'b', x: 320, y: 160, width: 64, height: 48 })
  const e = new Shape.Edge({ id: 'e', source: { cell: 'a' }, target: { cell: 'b' } })
  model.addCells([a, b, e])
  if (blocker) model.addCell(new Shape.Rect({ id: 'blocker', ...blocker }))
  const view = {
    sourceBBox: new Rectangle(0, 0, 64, 48), targetBBox: new Rectangle(320, 160, 64, 48),
    sourceAnchor: new Point(64, 24), targetAnchor: new Point(320, 184), cell: e,
    graph: { model, grid: { getGridSize: () => 16 } }
  } as unknown as EdgeView
  return { model, a, b, e, view }
}

describe('four-side routing ports', () => {
  it('uses horizontal HA ports, hierarchical vertical ports and room-center axes', () => {
    const nodes = [node('a', 0, 0, { frameId: 'A' }), node('b', 180, 55, { frameId: 'A' }), node('c', 10, 200, { frameId: 'B' })]
    const frames = [{ id: 'A', x: -20, y: -20, width: 300, height: 300 }, { id: 'B', x: 500, y: 0, width: 300, height: 300 }]
    const ports = allocateDirectionalPorts(nodes, [edge('ha', 'a', 'b', { linkUsage: 'peer-link' }), edge('local', 'a', 'b'), edge('cross', 'a', 'c')], frames)
    expect(ports.edges.get('ha')!.source.direction).toBe('right')
    expect(ports.edges.get('ha')!.target.direction).toBe('left')
    expect(ports.edges.get('local')!.source.direction).toBe('bottom')
    expect(ports.edges.get('cross')!.source.direction).toBe('right')
    frames[1]!.x = 0; frames[1]!.y = 700
    expect(allocateDirectionalPorts(nodes, [edge('cross', 'a', 'c')], frames).edges.get('cross')!.source.direction).toBe('bottom')
  })
  it('sorts comb slots by peer position and natural port name, beyond compact labels', () => {
    const nodes = [node('core', 100, 0, { bottomExtra: 65 }), node('left', 0, 200), node('right', 300, 200)]
    const edges = [edge('right', 'core', 'right'), edge('p10', 'core', 'left', { sourcePortName: 'Eth10' }), edge('p2', 'core', 'left', { sourcePortName: 'Eth2' })]
    const allocated = allocateDirectionalPorts(nodes, edges)
    const ports = allocated.portsByNode.get('core')!
    expect(ports.map((port) => port.edgeId)).toEqual(['p2', 'p10', 'right'])
    expect(ports[0]!.x).toBeCloseTo(68 * 0.18)
    expect(ports[2]!.x).toBeCloseTo(68 * 0.82)
    expect(ports.every((port) => port.y === 50 + 65 + 6)).toBe(true)
    expect(allocateDirectionalPorts(nodes, [...edges].reverse()).portsByNode.get('core')).toEqual(ports)
    expect(allocateDirectionalPorts(nodes, [edge('missing', 'absent', 'core')]).edges.size).toBe(0)
  })
  it('installs ports atomically and skips unchanged geometry while preserving manual metadata', () => {
    const a = new Shape.Rect({ id: 'a', ports: { groups: { top: { position: 'top', attrs: { circle: { r: 4 } } } }, items: [{ id: 'p_top', group: 'top', attrs: { circle: { fill: 'red' } } }] } })
    const ports = allocateDirectionalPorts([node('a', 0, 0), node('b', 200, 0)], [edge('e', 'a', 'b')]).portsByNode.get('a')!
    const changed = vi.fn()
    a.on('change:ports', changed)
    const write = vi.spyOn(a, 'setPropByPath')
    const plainNode = new Shape.Rect({ id: 'plain', ports: { groups: { top: { position: 'top' } }, items: [{ id: 'p_top', group: 'top' }] } })
    const plainChanged = vi.fn()
    plainNode.on('change:ports', plainChanged)
    expect(installDirectionalPorts(plainNode, [], { async: false })).toBe(false)
    expect(plainChanged).not.toHaveBeenCalled()
    expect(plainNode.getPropByPath('ports/groups/smart-top')).toBeUndefined()
    expect(installDirectionalPorts(a, ports, { async: false })).toBe(true)
    expect(write).toHaveBeenCalledTimes(1)
    expect(write).toHaveBeenLastCalledWith(['ports'], expect.any(Object), expect.objectContaining({ async: false, rewrite: true }))
    expect(changed).toHaveBeenCalledTimes(1)
    installDirectionalPorts(a, ports.map((port) => ({ ...port })), { async: false })
    expect(write).toHaveBeenCalledTimes(1)
    expect(changed).toHaveBeenCalledTimes(1)
    expect(a.getPort('p_top')).toMatchObject({ attrs: { circle: { fill: 'red' } } })
    expect(a.getPropByPath('ports/groups/top')).toMatchObject({ attrs: { circle: { r: 4 } } })
    installDirectionalPorts(a, ports.map((port) => ({ ...port, y: port.y + 7 })))
    expect(changed).toHaveBeenCalledTimes(2)
    expect(a.getPort(ports[0]!.portId)).toMatchObject({ args: { y: 32 } })
    installDirectionalPorts(a, [])
    expect(changed).toHaveBeenCalledTimes(3)
    expect(a.getPorts().map((port) => port.id)).toEqual(['p_top'])
  })
  it('F01 migrates every removed smart-port terminal before X6 can delete visible, hidden or loop edges', () => {
    const model = new Model()
    const nodes = [node('a', 0, 0), node('b', 200, 0), node('c', 200, 200)]
    const descriptors = [edge('keep', 'a', 'b'), edge('hidden-out', 'a', 'c'), edge('hidden-in', 'b', 'a'), edge('loop', 'a', 'a')]
    const cells = nodes.map((metadata) => new Shape.Rect({ ...metadata,
      ports: { groups: { top: { position: 'top' } }, items: [{ id: 'manual', group: 'top' }] }
    }))
    model.addCells(cells)
    const allocation = allocateDirectionalPorts(nodes, descriptors)
    cells.forEach((cell) => installDirectionalPorts(cell, allocation.portsByNode.get(cell.id) || []))
    const edges = descriptors.map((descriptor) => {
      const ports = allocation.edges.get(descriptor.id)!
      return new Shape.Edge({ id: descriptor.id,
        source: { cell: descriptor.sourceId, port: ports.source.portId, connectionPoint: { name: 'anchor' } },
        target: { cell: descriptor.targetId, port: ports.target.portId, anchor: { name: 'center' } }
      })
    })
    model.addCells(edges)
    edges.slice(1).forEach((edge) => edge.hide())
    const manual = new Shape.Edge({ id: 'manual-edge', source: { cell: 'a', port: 'manual' }, target: { cell: 'b', port: 'manual' } })
    model.addCell(manual)
    const removed = vi.fn()
    model.on('cell:removed', removed)
    const reduced = allocateDirectionalPorts(nodes, descriptors.slice(0, 1))
    cells.forEach((cell) => installDirectionalPorts(cell, reduced.portsByNode.get(cell.id) || [], { async: false }))
    expect(model.getEdges()).toHaveLength(5)
    expect(removed).not.toHaveBeenCalled()
    for (const edge of edges) expect(model.getCell(edge.id)).toBe(edge)
    expect(edges[0]!.getSourcePortId()).toBe(allocation.edges.get('keep')!.source.portId)
    for (const edge of edges.slice(1)) {
      expect(edge.isVisible()).toBe(false)
      expect(edge.getSourcePortId()).toBeUndefined()
      expect(edge.getTargetPortId()).toBeUndefined()
      expect(edge.getSource()).toEqual({ cell: edge.getSourceCellId(), connectionPoint: { name: 'anchor' } })
      expect(edge.getTarget()).toEqual({ cell: edge.getTargetCellId(), anchor: { name: 'center' } })
    }
    cells.forEach((cell) => installDirectionalPorts(cell, []))
    expect(edges[0]!.getSourcePortId()).toBeUndefined()
    expect(edges[0]!.getTargetPortId()).toBeUndefined()
    expect(manual.getSourcePortId()).toBe('manual')
    expect(manual.getTargetPortId()).toBe('manual')
    expect(removed).not.toHaveBeenCalled()
    expect(model.getEdges()).toHaveLength(5)
  })
  it('installs absolute X6 ports without removing manual editing magnets', () => {
    const a = new Shape.Rect({ id: 'a', ports: { groups: { top: { position: 'top' } }, items: [{ id: 'p_top', group: 'top' }] } })
    const ports = allocateDirectionalPorts([node('a', 0, 0), node('b', 200, 0)], [edge('e', 'a', 'b')]).portsByNode.get('a')!
    installDirectionalPorts(a, ports)
    expect(a.getPort('p_top')).toMatchObject({ id: 'p_top', group: 'top' })
    expect(a.getPort(ports[0]!.portId)).toMatchObject({ group: 'smart-right', args: { x: 68, y: 25 } })
    expect(a.getPortProp(ports[0]!.portId, 'group')).toBe('smart-right')
    installDirectionalPorts(a, ports)
    expect(a.getPorts()).toHaveLength(2)
    installDirectionalPorts(a, [])
    expect(a.getPorts().map((port) => port.id)).toEqual(['p_top'])
  })
})

describe('real X6 smart-router configuration', () => {
  it('keeps third-party frames and uses asymmetric compact padding plus real orth fallback', () => {
    const source = node('a', 0, 0, { frameId: 'A' }), target = node('b', 320, 160, { frameId: 'B' })
    const frames = ['A', 'B', 'C'].map((id, i) => ({ id, x: i * 200, y: 0, width: 180, height: 300 }))
    const config = buildX6EdgeRoutingConfig({ routerMode: 'manhattan' }, { source, target, nodes: [source, target, node('tall-label', 0, 0, { bottomExtra: 75 })], frames, sourceDirection: 'right', targetDirection: 'left' })
    const router = config.router as Registry.Router.NativeItem<'manhattan'>
    expect(router.name).toBe('manhattan')
    expect(router.args).toMatchObject({ step: 16, maxLoopCount: 800, padding: { top: 16, left: 16, right: 16, bottom: 85 }, excludeNodes: ['A', 'B'], excludeTerminals: ['source', 'target'], startDirections: ['right'], endDirections: ['left'] })
    expect(router.args!.fallbackRouter).toBe(Registry.Router.presets.orth)
    expect((buildX6EdgeRoutingConfig({ routerMode: 'manhattan', avoidThirdPartyRooms: false }, { source, target, frames }).router as typeof router).args!.excludeNodes).toEqual(['A', 'B', 'C'])
  })
  it('runs local X6 Manhattan around a third-party obstacle with orthogonal segments', () => {
    const blocker = { x: 130, y: 20, width: 100, height: 180 }
    const { view } = realRouterScene(blocker)
    const router = buildX6EdgeRoutingConfig({ routerMode: 'manhattan' }, { sourceDirection: 'right', targetDirection: 'left' }).router as Registry.Router.NativeItem<'manhattan'>
    const vertices = Registry.Router.presets.manhattan.call(view, [], router.args!, view)
    const points = [view.sourceAnchor, ...vertices, view.targetAnchor]
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(routeAvoidsObstacles(points, [blocker], 0)).toBe(true)
  })
  it('exits standalone terminal frames while retaining the intervening third-party frame', () => {
    const { model, view } = realRouterScene()
    const frames = [
      { id: 'frame-a', x: -30, y: -30, width: 124, height: 108 },
      { id: 'frame-b', x: 290, y: 130, width: 124, height: 108 },
      { id: 'frame-c', x: 120, y: -20, width: 120, height: 240 }
    ]
    frames.forEach((frame) => model.addCell(new Shape.Rect(frame)))
    const router = buildX6EdgeRoutingConfig({ routerMode: 'manhattan' }, {
      source: node('a', 0, 0, { frameId: 'frame-a' }), target: node('b', 320, 160, { frameId: 'frame-b' }),
      frames, sourceDirection: 'right', targetDirection: 'left'
    }).router as Registry.Router.NativeItem<'manhattan'>
    const fallback = vi.fn(Registry.Router.presets.orth)
    const vertices = Registry.Router.presets.manhattan.call(view, [], { ...router.args, fallbackRouter: fallback }, view)
    const points = [view.sourceAnchor, ...vertices, view.targetAnchor]
    expect(fallback).not.toHaveBeenCalled()
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(routeAvoidsObstacles(points, [frames[2]!], 0)).toBe(true)
  })
  it('keeps fractional comb ports orthogonal in both room-axis directions', () => {
    for (const axis of ['horizontal', 'vertical']) {
      const scene = realRouterScene()
      const view = {
        cell: scene.e, graph: scene.view.graph,
        sourceBBox: new Rectangle(0, 0, 68, 50), targetBBox: new Rectangle(320, 160, 68, 50),
        sourceAnchor: axis === 'horizontal' ? new Point(68, 9) : new Point(12.24, 121),
        targetAnchor: axis === 'horizontal' ? new Point(320, 201) : new Point(375.76, 160)
      } as unknown as EdgeView
      const router = buildX6EdgeRoutingConfig({ routerMode: 'manhattan' }, {
        sourceDirection: axis === 'horizontal' ? 'right' : 'bottom', targetDirection: axis === 'horizontal' ? 'left' : 'top'
      }).router as Registry.Router.NativeItem<'manhattan'>
      const vertices = Registry.Router.presets.manhattan.call(view, [], router.args!, view)
      expect(isOrthogonalRoute([view.sourceAnchor, ...vertices, view.targetAnchor]), `${axis}: ${JSON.stringify(vertices)}`).toBe(true)
    }
  })
  it('executes callable orth fallback when local X6 exhausts Manhattan search', () => {
    const { view } = realRouterScene({ x: 70, y: -1000, width: 200, height: 2000 })
    const router = buildX6EdgeRoutingConfig({ routerMode: 'manhattan' }).router as Registry.Router.NativeItem<'manhattan'>
    const fallback = vi.fn(Registry.Router.presets.orth)
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    try {
      const vertices = Registry.Router.presets.manhattan.call(view, [], { ...router.args, maxLoopCount: 0, fallbackRouter: fallback }, view)
      expect(fallback).toHaveBeenCalledTimes(1)
      expect(isOrthogonalRoute([view.sourceAnchor, ...vertices, view.targetAnchor])).toBe(true)
    } finally { warn.mockRestore() }
  })
  it('supports all 4 router modes and all 3 connectors without invented X6 values', () => {
    expect(buildX6EdgeRoutingConfig({}).router).toEqual({ name: 'normal' })
    expect(buildX6EdgeRoutingConfig({ routerMode: 'direct' }).router).toEqual({ name: 'normal' })
    expect(buildX6EdgeRoutingConfig({ routerMode: 'orth' }).router).toEqual({ name: 'orth', args: { padding: 16 } })
    expect(buildX6EdgeRoutingConfig({ routerMode: 'elk_orth' }).router).toEqual({ name: 'orth', args: { padding: 16 } })
    expect(buildX6EdgeRoutingConfig({ connectorMode: 'jumpover' }).connector).toEqual({ name: 'jumpover', args: { type: 'arc', size: 6, radius: 4 } })
    expect(buildX6EdgeRoutingConfig({ connectorMode: 'rounded' }).connector).toEqual({ name: 'rounded', args: { radius: 8 } })
    expect(buildX6EdgeRoutingConfig({ connectorMode: 'normal' }).connector).toEqual({ name: 'normal' })
  })
})

describe('bounded fast orthogonal corridor candidates', () => {
  it('keeps exact fractional anchors and directed horizontal terminal stems', () => {
    const source = { x: 68, y: 12.24 }, target = { x: 320, y: 181.76 }
    const points = buildFastOrthogonalRoute({ source, target, sourceDirection: 'right', targetDirection: 'left' })!
    expect(points[0]).toEqual(source); expect(points.at(-1)).toEqual(target)
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(points[1]!.x).toBeGreaterThan(source.x)
    expect(points.at(-2)!.x).toBeLessThan(target.x)
    expect(source).toEqual({ x: 68, y: 12.24 })
  })
  it('uses a safe third-party frame corridor with asymmetric label padding', () => {
    const box = { id: 'third-room', x: 120, y: 0, width: 60, height: 60 }
    const points = buildFastOrthogonalRoute({ source: { x: 0, y: 50 }, target: { x: 300, y: 50 }, sourceDirection: 'right', targetDirection: 'left', obstacles: [box], padding: { top: 16, right: 16, bottom: 70, left: 16 } })!
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(routeAvoidsObstacles(points, [{ x: 104, y: -16, width: 92, height: 146 }])).toBe(true)
    expect(points.some(p => p.y <= -16)).toBe(true)
  })
  it('preserves vertical port exits around a compact label obstacle', () => {
    const obstacle = { x: -20, y: 95, width: 140, height: 70 }
    const points = buildFastOrthogonalRoute({ source: { x: 12.24, y: 50 }, target: { x: 212.24, y: 300 }, sourceDirection: 'bottom', targetDirection: 'top', obstacles: [obstacle] })!
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(points[1]!.x).toBe(12.24); expect(points[1]!.y).toBeGreaterThan(50)
    expect(points.at(-2)!.x).toBe(212.24); expect(points.at(-2)!.y).toBeLessThan(300)
    expect(routeAvoidsObstacles(points, [obstacle], 16)).toBe(true)
  })
  it('keeps twenty-pixel stems for close anchors instead of accepting a short direct shortcut', () => {
    const source = { x: 0, y: 0 }, target = { x: 10, y: 0 }
    const points = buildFastOrthogonalRoute({ source, target, sourceDirection: 'right', targetDirection: 'left' })
    if (points) {
      expect(points[1]!.x - source.x).toBeGreaterThanOrEqual(20)
      expect(target.x - points.at(-2)!.x).toBeGreaterThanOrEqual(20)
    }
  })
  it('supports every terminal direction without mutating options or obstacles', () => {
    const vectors = { top: { x: 0, y: -1 }, right: { x: 1, y: 0 }, bottom: { x: 0, y: 1 }, left: { x: -1, y: 0 } }
    for (const sourceDirection of Object.keys(vectors) as (keyof typeof vectors)[]) {
      for (const targetDirection of Object.keys(vectors) as (keyof typeof vectors)[]) {
        const options = { source: { x: 0.24, y: 0.76 }, target: { x: 300.24, y: 200.76 }, sourceDirection, targetDirection, obstacles: [{ x: 120, y: 70, width: 40, height: 40 }] }
        const before = JSON.stringify(options), points = buildFastOrthogonalRoute(options)!
        expect(points, sourceDirection + '/' + targetDirection).toBeDefined()
        expect(isOrthogonalRoute(points)).toBe(true)
        expect(routeAvoidsObstacles(points, options.obstacles, 16)).toBe(true)
        const first = points[1]!, last = points.at(-2)!, sv = vectors[sourceDirection], tv = vectors[targetDirection]
        expect((first.x - options.source.x) * sv.x + (first.y - options.source.y) * sv.y).toBeGreaterThanOrEqual(20 - 1e-6)
        expect((last.x - options.target.x) * tv.x + (last.y - options.target.y) * tv.y).toBeGreaterThanOrEqual(20 - 1e-6)
        expect(JSON.stringify(options)).toBe(before)
      }
    }
  })
  it('returns undefined for a blocked terminal instead of creating an unsafe detour', () => {
    expect(buildFastOrthogonalRoute({ source: { x: 0, y: 0 }, target: { x: 300, y: 0 }, sourceDirection: 'right', targetDirection: 'left', obstacles: [{ x: -10, y: -10, width: 40, height: 20 }] })).toBeUndefined()
    expect(buildFastOrthogonalRoute({ source: { x: NaN, y: 0 }, target: { x: 300, y: 0 }, sourceDirection: 'right', targetDirection: 'left' })).toBeUndefined()
  })
  it('routes cleanly around a tall blocking room frame even with 20 interior device obstacles near midpoint', () => {
    const wall = { id: 'tall-room', x: 220, y: -300, width: 160, height: 700 }
    const interior = Array.from({ length: 20 }, (_, i) => ({
      id: `dev-${i}`, x: 240 + (i % 4) * 32, y: -120 + Math.floor(i / 4) * 60, width: 24, height: 24
    }))
    const points = buildFastOrthogonalRoute({
      source: { x: 80, y: 50 },
      target: { x: 520, y: 50 },
      sourceDirection: 'right',
      targetDirection: 'left',
      obstacles: [...interior, wall],
      padding: 16
    })
    expect(points).toBeDefined()
    expect(isOrthogonalRoute(points!)).toBe(true)
    expect(routeAvoidsObstacles(points!, [wall], 16)).toBe(true)
  })
})

describe('safe seven-pixel corridor tracks', () => {
  it('separates horizontal and vertical overlaps with fixed endpoints and 90-degree doglegs', () => {
    const routes = [path('a', [[0, 0], [200, 0]]), path('b', [[0, 0], [200, 0]]), path('c', [[0, 0], [200, 0]])]
    const output = separateCorridorTracks(routes)
    expect(output[0]!.points).toEqual(routes[0]!.points)
    expect(output[1]!.points.some((p) => p.y === 7)).toBe(true)
    expect(output[2]!.points.some((p) => p.y === -7)).toBe(true)
    for (const route of output) {
      expect(isOrthogonalRoute(route.points)).toBe(true)
      expect(route.points[0]).toEqual({ x: 0, y: 0 })
      expect(route.points.at(-1)).toEqual({ x: 200, y: 0 })
    }
    const vertical = separateCorridorTracks([path('a', [[0, 0], [0, 200]]), path('b', [[0, 0], [0, 200]])])
    expect(vertical[1]!.points.some((p) => p.x === 7)).toBe(true)
    expect(vertical.every((route) => isOrthogonalRoute(route.points))).toBe(true)
  })
  it('keeps eight ordered comb routes noncrossing in all four orientations', () => {
    const turns = [(p: { x: number; y: number }) => p, (p: { x: number; y: number }) => ({ x: -p.y, y: p.x }), (p: { x: number; y: number }) => ({ x: -p.x, y: -p.y }), (p: { x: number; y: number }) => ({ x: p.y, y: -p.x })]
    for (const turn of turns) for (const corridor of [20, 480]) {
      const targets = [-400, -300, -200, -100, 400, 500, 600, 700]
      const routes = targets.map((target, i) => ({ id: 'comb-' + (7 - i), points: [{ x: 100 + i * 8, y: 0 }, { x: 100 + i * 8, y: corridor }, { x: target, y: corridor }, { x: target, y: 500 }].map(turn) }))
      const original = JSON.stringify(routes), output = separateCorridorTracks(routes)
      expect(JSON.stringify(routes)).toBe(original)
      for (let a = 0; a < output.length; a++) {
        const route = output[a]!
        expect(isOrthogonalRoute(route.points)).toBe(true)
        expect(route.points[0]).toEqual(routes[a]!.points[0])
        expect(route.points.at(-1)).toEqual(routes[a]!.points.at(-1))
        for (let b = a + 1; b < output.length; b++) for (let i = 1; i < route.points.length; i++) for (let j = 1; j < output[b]!.points.length; j++) {
          let p = route.points[i - 1]!, q = route.points[i]!, u = output[b]!.points[j - 1]!, v = output[b]!.points[j]!
          const h = Math.abs(p.y - q.y) < 1e-6, k = Math.abs(u.y - v.y) < 1e-6
          if (h === k) continue
          if (!h) { [p, u] = [u, p]; [q, v] = [v, q] }
          const crossing = u.x > Math.min(p.x, q.x) + 1e-6 && u.x < Math.max(p.x, q.x) - 1e-6 && p.y > Math.min(u.y, v.y) + 1e-6 && p.y < Math.max(u.y, v.y) - 1e-6
          expect(crossing).toBe(false)
        }
      }
      const lanes = [...new Set(output.map(route => { const p = route.points[1]!; return turn({ x: 0, y: 1 }).x ? p.x : p.y }))].sort((a, b) => a - b)
      expect(lanes).toHaveLength(4)
      expect(lanes.slice(1).every((lane, i) => lane - lanes[i]! >= 7 - 1e-6)).toBe(true)
    }
  })
  it('tries the opposite lane instead of shifting into an adjacent frame', () => {
    const obstacles = [{ x: 40, y: 3, width: 120, height: 100 }]
    const output = separateCorridorTracks([path('a', [[0, 0], [200, 0]]), path('b', [[0, 0], [200, 0]])], obstacles)
    expect(output[1]!.points.some((point) => point.y === -7)).toBe(true)
    expect(output.every((route) => routeAvoidsObstacles(route.points, obstacles, 2))).toBe(true)
  })
  it('retains the safe original in a too-narrow corridor and preserves caller arrays', () => {
    const obstacles = [{ x: 0, y: 3, width: 200, height: 100 }, { x: 0, y: -103, width: 200, height: 100 }]
    const routes = [path('a', [[0, 0], [200, 0]]), path('b', [[0, 0], [200, 0]])]
    const before = JSON.stringify(routes)
    const output = separateCorridorTracks(routes, obstacles)
    expect(output[1]!.points).toEqual(routes[1]!.points)
    expect(JSON.stringify(routes)).toBe(before)
    expect(output[1]!.points).not.toBe(routes[1]!.points)
    expect(output.every((route) => routeAvoidsObstacles(route.points, obstacles, 2))).toBe(true)
  })
  it('validates adjacent bends after shifting an interior corridor', () => {
    const routes = [path('a', [[0, 0], [50, 0], [50, 150], [180, 150]]), path('b', [[0, 30], [50, 30], [50, 200], [180, 200]])]
    const obstacles = [{ x: 53, y: 60, width: 50, height: 65 }]
    const output = separateCorridorTracks(routes, obstacles)
    // Either peer may move after geometry ordering; every complete route must stay safe.
    expect(output.some((r, i) => JSON.stringify(r.points) !== JSON.stringify(routes[i]!.points))).toBe(true)
    expect(output.every((r) => isOrthogonalRoute(r.points) && routeAvoidsObstacles(r.points, obstacles, 2))).toBe(true)
  })
  it('filters terminal obstacles per route, and leaves diagonal direct edges untouched', () => {
    const routes = [path('a', [[0, 0], [200, 0]]), { ...path('b', [[0, 0], [200, 0]]), excludeObstacleIds: ['own-frame'] }]
    const output = separateCorridorTracks(routes, [{ id: 'own-frame', x: -5, y: -5, width: 30, height: 20 }])
    expect(output[1]!.points.length).toBeGreaterThan(2)
    const diagonal = [path('direct', [[0, 0], [200, 100]])]
    expect(separateCorridorTracks(diagonal)).toEqual(diagonal)
  })
})

describe('path labels, drag degradation and route cache', () => {
  it('places labels on cable centerlines with icon clearance and aggregate on longest middle straight', () => {
    const points = path('e', [[0, 0], [80, 0], [80, 140], [300, 140], [300, 200]]).points
    const labels = buildRouteLabelPositions(points)
    expect(labels.source).toMatchObject({ distance: 38 / 500, offset: { x: 0, y: 0 }, angle: 0 })
    expect(labels.sourceTextAnchor).toBe('middle')
    expect(labels.target).toMatchObject({ distance: 479.5 / 500, offset: { x: 0, y: 0 }, angle: 0 })
    expect(labels.targetTextAnchor).toBe('middle')
    expect(labels.aggregate.distance).toBeCloseTo((80 + 140 + 110) / 500)
    expect(labels.aggregate.offset).toEqual({ x: 0, y: 0 })
    expect(labels.aggregate.options!.keepGradient).toBe(false)

    const shortEdge = buildRouteLabelPositions([{ x: 0, y: 0 }, { x: 0, y: 10 }])
    expect(shortEdge.source.distance).toBeCloseTo(0.35, 6)
    expect(shortEdge.target.distance).toBeCloseTo(0.65, 6)

    const wideNames = buildRouteLabelPositions([{ x: 0, y: 0 }, { x: 400, y: 0 }], { sourceLabel: '10GE1/0/48', targetLabel: 'GE1/0/1' })
    expect(wideNames.source.distance).toBeGreaterThan(1 - wideNames.target.distance)
    expect(wideNames.source.offset).toEqual({ x: 0, y: 0 })

    const diagonal = buildRouteLabelPositions([{ x: 0, y: 0 }, { x: 240, y: 120 }], { sourceLabel: '10GE1/0/48', targetLabel: '10GE1/0/48' })
    expect(diagonal.source.offset).toEqual({ x: 0, y: 0 })
    expect(diagonal.target.offset).toEqual({ x: 0, y: 0 })

    const downward = buildRouteLabelPositions([{ x: 100, y: 50 }, { x: 100, y: 350 }], { sourceBottomClearance: 40 })
    expect(downward.source.distance * 300).toBeGreaterThanOrEqual(40 + 6.5 + 8 - 1e-6)

    const shortStemRight = buildRouteLabelPositions(path('sr', [[0, 0], [20, 0], [20, 120], [200, 120]]).points, { sourceLabel: '10GE1/0/48' })
    expect(shortStemRight.sourceTextAnchor).toBe('start')
    expect(shortStemRight.source.distance * (20 + 120 + 180)).toBeCloseTo(12, 6)

    const shortStemLeft = buildRouteLabelPositions(path('sl', [[200, 0], [180, 0], [180, 120], [0, 120]]).points, { sourceLabel: '10GE1/0/48' })
    expect(shortStemLeft.sourceTextAnchor).toBe('end')
  })
  it('captures real source/target connection points rather than cell centers', () => {
    const view = { sourcePoint: { x: 10, y: 0 }, sourceAnchor: { x: 0, y: 0 }, routePoints: [{ x: 50, y: 0 }, { x: 50, y: 100 }], targetPoint: { x: 90, y: 100 }, targetAnchor: { x: 100, y: 100 } } as EdgeView
    expect(captureX6RoutePath(view)).toEqual([{ x: 10, y: 0 }, { x: 50, y: 0 }, { x: 50, y: 100 }, { x: 90, y: 100 }])
  })
  it('only degrades incident edges, keeps direct mode straight, and switches to normal above sixty', () => {
    expect(collectAffectedRouteEdgeIds([edge('one', 'a', 'b'), edge('two', 'b', 'c'), edge('three', 'c', 'd')], ['a'])).toEqual(['one'])
    expect(buildDragRoutingConfig(60, { routerMode: 'manhattan' })).toEqual({ router: { name: 'orth', args: { padding: 12 } }, connector: { name: 'normal' } })
    expect(buildDragRoutingConfig(61, { routerMode: 'manhattan' })).toEqual({ router: { name: 'normal' }, connector: { name: 'normal' } })
    expect(buildDragRoutingConfig(10, { routerMode: 'direct' })).toEqual({ router: { name: 'normal' }, connector: { name: 'normal' } })
    const { model, e } = realRouterScene()
    const untouched = new Shape.Edge({ id: 'untouched', source: { cell: 'a' }, target: { cell: 'b' }, router: { name: 'manhattan' }, connector: { name: 'jumpover' } })
    model.addCell(untouched)
    e.setRouter('manhattan'); e.setConnector('rounded'); e.setVertices([{ x: 100, y: 24 }])
    const graph = { getCellById: (id: string) => model.getCell(id), batchUpdate: (_name: string, fn: () => void) => fn() } as unknown as Graph
    const recompute = vi.fn()
    const restore = withDragRoutingDegradation(graph, ['e'], recompute, { routerMode: 'manhattan' })
    expect(e.getRouter()).toEqual({ name: 'orth', args: { padding: 12 } })
    expect(e.getConnector()).toEqual({ name: 'normal' })
    expect(untouched.getConnector()).toEqual({ name: 'jumpover' })
    restore(); restore()
    expect(e.getRouter()!.name).toBe('manhattan')
    expect(e.getConnector()!.name).toBe('rounded')
    expect(e.getVertices()).toEqual([])
    expect(recompute).toHaveBeenCalledTimes(1)

    e.setRouter('normal'); e.setConnector('jumpover')
    const directRecompute = vi.fn()
    const restoreDirect = withDragRoutingDegradation(graph, ['e'], directRecompute, { routerMode: 'direct' })
    expect(e.getRouter()).toEqual({ name: 'normal' })
    expect(e.getConnector()).toEqual({ name: 'normal' })
    restoreDirect()
    expect(e.getRouter()!.name).toBe('normal')
    expect(e.getConnector()!.name).toBe('jumpover')
    expect(directRecompute).toHaveBeenCalledTimes(1)

    const savedVerts = [{ x: 100, y: 24 }, { x: 100, y: 184 }]
    e.setRouter('normal'); e.setConnector('jumpover'); e.setVertices(savedVerts)
    const preserveRecompute = vi.fn()
    const restorePreserve = withDragRoutingDegradation(graph, ['e'], preserveRecompute, { routerMode: 'manhattan', connectorMode: 'jumpover' })
    expect(e.getVertices()).toEqual([])
    expect(e.getConnector()!.name).toBe('normal')
    restorePreserve({ preserveVertices: true })
    expect(e.getRouter()!.name).toBe('normal')
    expect(e.getConnector()!.name).toBe('jumpover')
    expect(e.getVertices()).toEqual(savedVerts)
    expect(preserveRecompute).not.toHaveBeenCalled()
  })
  it('uses deterministic geometry keys, invalidates moved labels, and isolates cached arrays', () => {
    const nodes = [node('b', 300, 0), node('a', 0, 0)]
    const input = { nodes, edges: [edge('e', 'a', 'b')] }
    const key = createRouteCacheKey(input)
    expect(createRouteCacheKey({ ...input, nodes: [...nodes].reverse() })).toBe(key)
    expect(createRouteCacheKey({ ...input, nodes: [nodes[0]!, { ...nodes[1]!, bottomExtra: 60 }] })).not.toBe(key)
    const cache = new EdgeRouteCache(2), points = [{ x: 0, y: 0 }, { x: 100, y: 0 }]
    cache.set('e', key, points); points[0]!.x = 42
    expect(cache.get('e', key)![0]!.x).toBe(0)
    cache.get('e', key)![0]!.x = 32
    expect(cache.get('e', key)![0]!.x).toBe(0)
    expect(cache.get('e', 'changed')).toBeUndefined()
    cache.set('two', key, points); cache.set('three', key, points)
    expect(cache.size).toBe(2)
    expect(cache.get('e', key)).toBeUndefined()
    cache.invalidate(['two']); expect(cache.size).toBe(1)
    cache.clear(); expect(cache.size).toBe(0)
  })
})

describe('along-cable port label collision solver', () => {
  const sampleAt = (pts: readonly { x: number; y: number }[], ratio: number) => {
    const segs = pts.slice(1).map((p, i) => ({ a: pts[i]!, b: p, len: Math.hypot(p.x - pts[i]!.x, p.y - pts[i]!.y) }))
    const total = segs.reduce((s, seg) => s + seg.len, 0)
    let rem = ratio * total
    for (const seg of segs) {
      if (rem <= seg.len + 1e-6) {
        const t = seg.len > 1e-6 ? Math.min(1, Math.max(0, rem / seg.len)) : 0
        return { x: seg.a.x + (seg.b.x - seg.a.x) * t, y: seg.a.y + (seg.b.y - seg.a.y) * t }
      }
      rem -= seg.len
    }
    return pts.at(-1)!
  }
  const rectFor = (pt: { x: number; y: number }, label: string, anchor: 'start' | 'middle' | 'end') => {
    const w = Math.min(46, Math.max(16, Math.ceil((label.length * 6.2 + 4) / 2))) * 2 + 4
    const h = 15
    const x = anchor === 'start' ? pt.x : anchor === 'end' ? pt.x - w : pt.x - w / 2
    return { x, y: pt.y - h / 2, width: w, height: h }
  }
  const overlaps = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
    Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x) > 1e-6 &&
    Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y) > 1e-6

  it('keeps a collision-free single edge identical to buildRouteLabelPositions', () => {
    const pts = path('e', [[0, 0], [500, 0]]).points
    const solved = resolvePortLabelLayouts([{ edgeId: 'e', points: pts, isIndividual: true, sourceLabel: 'GE1/0/1', targetLabel: 'GE1/0/2' }])
    expect(solved.get('e')).toEqual(buildRouteLabelPositions(pts, { sourceLabel: 'GE1/0/1', targetLabel: 'GE1/0/2' }))
  })

  it('staggers a 10-cable high-fanout hub deterministically with zero pairwise overlap', () => {
    const items = Array.from({ length: 10 }, (_, i) => ({
      edgeId: `fan-${i}`,
      points: [{ x: 168, y: 205 + i * 4 }, { x: 760, y: 40 + i * 48 }],
      isIndividual: true,
      sourceLabel: `10GE1/0/${i + 1}`,
      targetLabel: `10GE1/0/${i + 20}`
    }))
    const forward = resolvePortLabelLayouts(items)
    const reversed = resolvePortLabelLayouts([...items].reverse())
    const srcRects = items.map((item) => {
      const res = forward.get(item.edgeId)!
      expect(res.source.offset).toEqual({ x: 0, y: 0 })
      expect(res.source.distance).toBeGreaterThan(0)
      expect(res.source.distance).toBeLessThanOrEqual(0.44 + 1e-6)
      expect(reversed.get(item.edgeId)).toEqual(res)
      return rectFor(sampleAt(item.points, res.source.distance), item.sourceLabel, res.sourceTextAnchor)
    })
    for (let i = 0; i < srcRects.length; i++) {
      for (let j = i + 1; j < srcRects.length; j++) {
        expect(overlaps(srcRects[i]!, srcRects[j]!), `fan-${i} vs fan-${j}`).toBe(false)
      }
    }
  })

  it('separates parallel horizontal and diagonal cables without overlap', () => {
    const horiz = Array.from({ length: 4 }, (_, i) => ({
      edgeId: `h-${i}`,
      points: [{ x: 100, y: 100 + i * 11 }, { x: 600, y: 100 + i * 11 }],
      isIndividual: true,
      sourceLabel: `10GE1/0/${i + 1}`,
      targetLabel: `10GE1/0/${i + 1}`
    }))
    const horizRes = resolvePortLabelLayouts(horiz)
    const hRects = horiz.map((item) => rectFor(sampleAt(item.points, horizRes.get(item.edgeId)!.source.distance), item.sourceLabel, horizRes.get(item.edgeId)!.sourceTextAnchor))
    for (let i = 0; i < hRects.length; i++) for (let j = i + 1; j < hRects.length; j++) expect(overlaps(hRects[i]!, hRects[j]!)).toBe(false)

    const diag = [
      { edgeId: 'd-0', points: [{ x: 150, y: 240 }, { x: 480, y: 520 }], isIndividual: true, sourceLabel: '100GE1/0/1', targetLabel: '100GE1/0/1' },
      { edgeId: 'd-1', points: [{ x: 162, y: 230 }, { x: 492, y: 510 }], isIndividual: true, sourceLabel: '100GE1/0/2', targetLabel: '100GE1/0/2' }
    ]
    const diagRes = resolvePortLabelLayouts(diag)
    const d0 = rectFor(sampleAt(diag[0]!.points, diagRes.get('d-0')!.source.distance), diag[0]!.sourceLabel, diagRes.get('d-0')!.sourceTextAnchor)
    const d1 = rectFor(sampleAt(diag[1]!.points, diagRes.get('d-1')!.source.distance), diag[1]!.sourceLabel, diagRes.get('d-1')!.sourceTextAnchor)
    expect(overlaps(d0, d1)).toBe(false)
  })

  it('slides labels clear of wide device hostname obstacle boxes', () => {
    const hostnameObstacle = { x: 30, y: 256, width: 210, height: 48 }
    const items = [
      { edgeId: 'down-1', points: [{ x: 160, y: 240 }, { x: 520, y: 420 }], isIndividual: true, sourceLabel: '10GE1/0/9', targetLabel: '10GE1/0/1' },
      { edgeId: 'down-2', points: [{ x: 156, y: 245 }, { x: 520, y: 460 }], isIndividual: true, sourceLabel: '10GE1/0/10', targetLabel: '10GE1/0/2' }
    ]
    const solved = resolvePortLabelLayouts(items, [hostnameObstacle])
    for (const item of items) {
      const r = solved.get(item.edgeId)!
      const box = rectFor(sampleAt(item.points, r.source.distance), item.sourceLabel, r.sourceTextAnchor)
      expect(overlaps(box, hostnameObstacle), item.edgeId).toBe(false)
    }
  })

  it('keeps staggered orthogonal labels at least 8px clear of interior bend vertices', () => {
    const pts = path('bend', [[0, 0], [90, 0], [90, 200], [400, 200]]).points
    const blocker = { x: 10, y: -12, width: 70, height: 24 }
    const solved = resolvePortLabelLayouts([{ edgeId: 'bend', points: pts, isIndividual: true, sourceLabel: '10GE1/0/1', targetLabel: '10GE1/0/2' }], [blocker])
    const total = 90 + 200 + 310
    const abs = solved.get('bend')!.source.distance * total
    expect(Math.abs(abs - 90)).toBeGreaterThanOrEqual(8 - 1e-6)
  })

  it('solves a dense 50-edge fanout with spatial grid hashing without overlap', () => {
    const items = Array.from({ length: 50 }, (_, i) => {
      const hub = Math.floor(i / 10)
      const k = i % 10
      const hx = 100 + hub * 700
      const hy = 240 + (hub % 2) * 520
      return {
        edgeId: `dense-${i}`,
        points: [
          { x: hx, y: hy + k * 4 },
          { x: hx + 592, y: hy - 165 + k * 48 }
        ],
        isIndividual: true,
        sourceLabel: `10GE1/0/${hub * 10 + k + 1}`,
        targetLabel: `10GE1/0/${hub * 10 + k + 1}`
      }
    })
    const obstacles = Array.from({ length: 5 }, (_, hub) => {
      const hx = 100 + hub * 700
      const hy = 240 + (hub % 2) * 520
      return { x: hx - 90, y: hy - 18, width: 80, height: 60 }
    })
    const res = resolvePortLabelLayouts(items, obstacles)
    const reversed = resolvePortLabelLayouts([...items].reverse(), obstacles)
    const rects = items.map((item) => {
      const r = res.get(item.edgeId)!
      expect(reversed.get(item.edgeId)!.source.distance).toBe(r.source.distance)
      return rectFor(sampleAt(item.points, r.source.distance), item.sourceLabel, r.sourceTextAnchor)
    })
    for (let i = 0; i < rects.length; i++) {
      for (const obs of obstacles) {
        expect(overlaps(rects[i]!, obs), `dense-${i} vs obs`).toBe(false)
      }
      for (let j = i + 1; j < rects.length; j++) {
        expect(overlaps(rects[i]!, rects[j]!), `dense-${i} vs dense-${j}`).toBe(false)
      }
    }
  })
})
