// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'
import ELK from 'elkjs/lib/elk.bundled.js'
import { buildElkGraph, createElkLayoutController, extractElkLayoutResult,
  type ElkLayoutInput, type ElkLayoutWorker, type ElkLayoutWorkerRequest, type ElkLayoutWorkerResponse } from '@/utils/canvas_elk_layout'

function fixture(): ElkLayoutInput {
  return {
    origin: { x: 128, y: 64 },
    nodes: [
      { id: 'core1', width: 68, height: 50, roomKey: 'room-a', regionKey: 'region-a' },
      { id: 'core2', width: 68, height: 50, roomKey: 'room-a', regionKey: 'region-a' },
      { id: 'acc1', width: 68, height: 50, roomKey: 'room-b', regionKey: 'region-b' },
      { id: 'acc2', width: 68, height: 50, roomKey: 'room-b', regionKey: 'region-b' },
      { id: 'standalone', width: 120, height: 70 }
    ],
    edges: [
      { id: 'same-room', source: 'core1', target: 'core2', sourcePort: 'SOUTH', targetPort: 'NORTH' },
      { id: 'cross-region1', source: 'core1', target: 'acc1' },
      { id: 'cross-region2', source: 'core2', target: 'acc2' },
      { id: 'outside', source: 'acc2', target: 'standalone' }
    ]
  }
}
function expectOrthogonal(result: ReturnType<typeof extractElkLayoutResult>) {
  for (const edge of result.edges) {
    const path = [edge.sourcePoint, ...edge.vertices, edge.targetPoint]
    for (let i = 1; i < path.length; i++) {
      expect(path[i]!.x === path[i - 1]!.x || path[i]!.y === path[i - 1]!.y).toBe(true)
    }
  }
}

class FakeWorker implements ElkLayoutWorker {
  onmessage: ElkLayoutWorker['onmessage'] = null
  onerror: ElkLayoutWorker['onerror'] = null
  onmessageerror: ElkLayoutWorker['onmessageerror'] = null
  request?: ElkLayoutWorkerRequest
  terminate = vi.fn()
  postMessage(message: ElkLayoutWorkerRequest) { this.request = message }
  emit(response: ElkLayoutWorkerResponse) { this.onmessage?.({ data: response } as MessageEvent<ElkLayoutWorkerResponse>) }
  async complete() {
    const request = this.request!
    const graph = await new ELK().layout(request.graph)
    this.emit({ type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph })
  }
}

const single = (): ElkLayoutInput => ({ nodes: [{ id: 'a', width: 68, height: 50 }], edges: [] })

describe('compound ELK layout', () => {
  it('computes absolute region/room positions and orthogonal routes using the real engine', async () => {
    const input = fixture()
    const original = JSON.stringify(input)
    const graph = buildElkGraph(input)
    const result = extractElkLayoutResult(await new ELK().layout(graph), input, 'project:view:1')
    expect(result.contextKey).toBe('project:view:1')
    expect(result.positions).toHaveLength(5)
    expect(result.frames).toHaveLength(4)
    expect(result.edges.map((edge) => edge.id)).toEqual(input.edges.map((edge) => edge.id))
    for (const node of input.nodes.filter((entry) => entry.roomKey)) {
      const position = result.positions.find((entry) => entry.id === node.id)!
      const room = result.frames.find((entry) => entry.key === node.roomKey)!
      const region = result.frames.find((entry) => entry.key === node.regionKey)!
      expect(position.x).toBeGreaterThanOrEqual(room.x)
      expect(position.y).toBeGreaterThanOrEqual(room.y)
      expect(position.x + position.width).toBeLessThanOrEqual(room.x + room.width)
      expect(position.y + position.height).toBeLessThanOrEqual(room.y + room.height)
      expect(room.x).toBeGreaterThanOrEqual(region.x)
      expect(room.y).toBeGreaterThanOrEqual(region.y)
      expect(room.x + room.width).toBeLessThanOrEqual(region.x + region.width)
      expect(room.y + room.height).toBeLessThanOrEqual(region.y + region.height)
    }
    expectOrthogonal(result)
    expect(JSON.stringify(input)).toBe(original)
  })
  it('honors fixed-side ports and separate parallel edge tracks', async () => {
    const input: ElkLayoutInput = { nodes: [{ id: 'a', width: 100, height: 100 }, { id: 'b', width: 100, height: 100 }],
      edges: [1, 2, 3].map((id) => ({ id: String(id), source: 'a', target: 'b', sourcePort: 'EAST', targetPort: 'WEST' })) }
    const result = extractElkLayoutResult(await new ELK().layout(buildElkGraph(input)), input, 'context')
    const a = result.positions[0]!
    const b = result.positions[1]!
    for (const edge of result.edges) {
      expect(edge.sourcePoint.x).toBe(a.x + a.width)
      expect(edge.targetPoint.x).toBe(b.x)
    }
    expect(new Set(result.edges.map((edge) => JSON.stringify([edge.sourcePoint, ...edge.vertices, edge.targetPoint]))).size).toBe(3)
    expectOrthogonal(result)
  })
  it.each([['EAST', 'WEST'], ['WEST', 'EAST'], ['SOUTH', 'NORTH'], ['NORTH', 'SOUTH']] as const)(
    'keeps real %s/%s sections aligned to fixed body ports while retaining label space (F06)', async (sourcePort, targetPort) => {
      const input: ElkLayoutInput = {
        nodes: [{ id: 'a', width: 68, height: 90, bodyHeight: 50 }, { id: 'b', width: 68, height: 90, bodyHeight: 50 }],
        edges: [1, 2, 3].map(id => ({ id: String(id), source: 'a', target: 'b', sourcePort, targetPort }))
      }
      const graph = buildElkGraph(input)
      for (const node of graph.children!) {
        expect(node.layoutOptions?.['elk.portConstraints']).toBe('FIXED_POS')
        expect(node.height).toBe(90)
      }
      const computed = await new ELK().layout(graph)
      const result = extractElkLayoutResult(computed, input, 'label-body')
      result.edges.forEach((edge, index) => {
        for (const terminal of ['source', 'target'] as const) {
          const node = computed.children!.find(node => node.id === (terminal === 'source' ? 'a' : 'b'))!
          const port = node.ports!.find(port => port.id === '@lingtopo:elk:port:' + index + ':' + terminal)!
          const side = terminal === 'source' ? sourcePort : targetPort
          const point = terminal === 'source' ? edge.sourcePoint : edge.targetPoint
          expect(point.x).toBeCloseTo(node.x! + port.x!, 8)
          expect(point.y).toBeCloseTo(node.y! + port.y!, 8)
          if (side === 'EAST' || side === 'WEST') {
            expect(port.x).toBeCloseTo(side === 'EAST' ? 68 : 0, 8)
            expect(port.y).toBeGreaterThan(0)
            expect(port.y).toBeLessThan(50)
          } else {
            expect(port.y).toBeCloseTo(side === 'SOUTH' ? 90 : 0, 8)
            expect(port.x).toBeGreaterThan(0)
            expect(port.x).toBeLessThan(68)
          }
        }
      })
      expectOrthogonal(result)
      expect(new Set(result.edges.map(edge => JSON.stringify(edge.sourcePoint))).size).toBe(3)
    }
  )
  it.each([NaN, 0, -1, 91])('rejects invalid bodyHeight %s before starting ELK', bodyHeight => {
    expect(() => buildElkGraph({ nodes: [{ id: 'a', width: 68, height: 90, bodyHeight }], edges: [] })).toThrow(/body height/)
  })
  it('translates every node and bend point by the requested canvas origin', async () => {
    const input = fixture()
    const graph = await new ELK().layout(buildElkGraph(input))
    const base = extractElkLayoutResult(graph, { ...input, origin: { x: 0, y: 0 } }, 'base')
    const moved = extractElkLayoutResult(graph, input, 'moved')
    base.positions.forEach((node, i) => {
      expect(moved.positions[i]!.x - node.x).toBe(128)
      expect(moved.positions[i]!.y - node.y).toBe(64)
    })
    base.edges.forEach((edge, i) => {
      expect(moved.edges[i]!.sourcePoint.x - edge.sourcePoint.x).toBe(128)
      expect(moved.edges[i]!.sourcePoint.y - edge.sourcePoint.y).toBe(64)
      edge.vertices.forEach((point, j) => {
        expect(moved.edges[i]!.vertices[j]!.x - point.x).toBe(128)
        expect(moved.edges[i]!.vertices[j]!.y - point.y).toBe(64)
      })
    })
  })
  it('supports explicit membership-only compound frames and downward layout', async () => {
    const input: ElkLayoutInput = { direction: 'DOWN', nodes: [{ id: 'a', width: 80, height: 60 }, { id: 'b', width: 80, height: 60 }],
      frames: [{ id: 'region-node', key: 'region', kind: 'region', memberDeviceIds: ['a', 'b'] },
        { id: 'room-node', key: 'room', kind: 'room', parentKey: 'region', memberDeviceIds: ['a'] }],
      edges: [{ id: 'ab', source: 'a', target: 'b' }] }
    const result = extractElkLayoutResult(await new ELK().layout(buildElkGraph(input)), input, 'c')
    expect(result.frames.map((frame) => frame.id)).toEqual(expect.arrayContaining(['region-node', 'room-node']))
    const a = result.positions.find((node) => node.id === 'a')!
    expect(result.edges[0]!.sourcePoint.y).toBe(a.y + a.height)
    expectOrthogonal(result)
  })
  it('rejects cycles, duplicate IDs, missing endpoints and malformed dimensions before allocating a worker', () => {
    expect(() => buildElkGraph({ nodes: [{ id: 'a', width: NaN, height: 3 }], edges: [] })).toThrow('node width')
    expect(() => buildElkGraph({ nodes: [{ id: 'a', width: 0, height: 3 }], edges: [] })).toThrow('positive')
    expect(() => buildElkGraph({ nodes: [...single().nodes, ...single().nodes], edges: [] })).toThrow('Duplicate')
    expect(() => buildElkGraph({ ...single(), edges: [{ id: 'ab', source: 'a', target: 'missing' }] })).toThrow('Unknown')
    expect(() => buildElkGraph({ ...single(), frames: [
      { id: 'x', key: 'x', parentKey: 'y', memberDeviceIds: ['a'] },
      { id: 'y', key: 'y', parentKey: 'x', memberDeviceIds: ['a'] }
    ] })).toThrow('Cyclic')
  })
})

describe('ELK controller lifetime and context guards', () => {
  it('does not create a worker until an explicit layout request, then terminates after success', async () => {
    const worker = new FakeWorker()
    const factory = vi.fn(() => worker)
    const controller = createElkLayoutController({ workerFactory: factory })
    expect(factory).not.toHaveBeenCalled()
    const pending = controller.layout(single(), { contextKey: 'p:v:1' })
    expect(factory).toHaveBeenCalledOnce()
    await worker.complete()
    expect((await pending).positions).toHaveLength(1)
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(worker.onmessage).toBeNull()
    controller.dispose()
    expect(worker.terminate).toHaveBeenCalledOnce()
  })
  it('rejects an aborted request without allocating a worker', async () => {
    const factory = vi.fn(() => new FakeWorker())
    const abort = new AbortController()
    abort.abort()
    const controller = createElkLayoutController({ workerFactory: factory })
    await expect(controller.layout(single(), { contextKey: 'c', signal: abort.signal })).rejects.toMatchObject({ name: 'AbortError' })
    expect(factory).not.toHaveBeenCalled()
  })
  it('aborts a running request and removes its abort handler', async () => {
    const worker = new FakeWorker()
    const abort = new AbortController()
    const removed = vi.spyOn(abort.signal, 'removeEventListener')
    const controller = createElkLayoutController({ workerFactory: () => worker })
    const pending = controller.layout(single(), { contextKey: 'c', signal: abort.signal })
    const rejection = expect(pending).rejects.toMatchObject({ name: 'AbortError' })
    abort.abort()
    await rejection
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(removed).toHaveBeenCalledWith('abort', expect.any(Function))
  })
  it('cancels the old request and ignores its late result after a new view request', async () => {
    const oldWorker = new FakeWorker()
    const nextWorker = new FakeWorker()
    const workers = [oldWorker, nextWorker]
    const controller = createElkLayoutController({ workerFactory: () => workers.shift()! })
    const old = controller.layout(single(), { contextKey: 'old' })
    const oldReject = expect(old).rejects.toMatchObject({ name: 'AbortError' })
    const oldHandler = oldWorker.onmessage!
    const current = controller.layout(single(), { contextKey: 'current' })
    await oldReject
    expect(oldWorker.terminate).toHaveBeenCalledOnce()
    const request = oldWorker.request!
    oldHandler({ data: { type: 'error', requestId: request.requestId, contextKey: 'old', error: 'late failure' } } as MessageEvent<ElkLayoutWorkerResponse>)
    await nextWorker.complete()
    expect((await current).contextKey).toBe('current')
    expect(nextWorker.terminate).toHaveBeenCalledOnce()
  })
  it('rejects a stale project/view revision before resolving results', async () => {
    const worker = new FakeWorker()
    let current = true
    const controller = createElkLayoutController({ workerFactory: () => worker })
    const pending = controller.layout(single(), { contextKey: 'project:view:revision', isCurrent: () => current })
    const rejected = expect(pending).rejects.toMatchObject({ name: 'AbortError' })
    current = false
    await worker.complete()
    await rejected
    expect(worker.terminate).toHaveBeenCalledOnce()
  })
  it('filters wrong request/context envelopes and handles worker failures without leaking', async () => {
    const worker = new FakeWorker()
    const controller = createElkLayoutController({ workerFactory: () => worker })
    const pending = controller.layout(single(), { contextKey: 'c' })
    const request = worker.request!
    worker.emit({ type: 'error', requestId: request.requestId + 1, contextKey: 'c', error: 'ignore' })
    worker.emit({ type: 'error', requestId: request.requestId, contextKey: 'other', error: 'ignore' })
    expect(worker.terminate).not.toHaveBeenCalled()
    worker.emit({ type: 'error', requestId: request.requestId, contextKey: 'c', error: 'engine failure' })
    await expect(pending).rejects.toThrow('engine failure')
    expect(worker.terminate).toHaveBeenCalledOnce()
  })
  it('terminates on timeout, deserialization errors, disposal, and constructor failures', async () => {
    vi.useFakeTimers()
    try {
      const worker = new FakeWorker()
      const controller = createElkLayoutController({ workerFactory: () => worker, timeoutMs: 20 })
      const pending = controller.layout(single(), { contextKey: 'c' })
      const rejection = expect(pending).rejects.toThrow('timed out')
      await vi.advanceTimersByTimeAsync(20)
      await rejection
      expect(worker.terminate).toHaveBeenCalledOnce()
    } finally { vi.useRealTimers() }
    const worker = new FakeWorker()
    const controller = createElkLayoutController({ workerFactory: () => worker })
    const pending = controller.layout(single(), { contextKey: 'c' })
    worker.onmessageerror?.({} as MessageEvent)
    await expect(pending).rejects.toThrow('unreadable')
    const disposed = controller.layout(single(), { contextKey: 'c2' })
    controller.dispose()
    await expect(disposed).rejects.toMatchObject({ name: 'AbortError' })
    await expect(controller.layout(single(), { contextKey: 'c3' })).rejects.toMatchObject({ name: 'AbortError' })
    const failed = createElkLayoutController({ workerFactory: () => { throw new Error('CSP blocked worker') } })
    await expect(failed.layout(single(), { contextKey: 'c' })).rejects.toThrow('CSP blocked')
    failed.dispose()
  })
})
