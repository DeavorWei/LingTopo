import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Graph } from '@antv/x6'
import { History } from '@antv/x6-plugin-history'
import { createCanvasHistoryOptions } from '@/utils/canvasHistory'

// This suite deliberately imports the real Graph, Model and History plugin.
// The lifecycle suite covers async persistence separately with a mocked view.
describe('filtered Canvas real X6 History integration', () => {
  let graph: Graph | null = null
  let container: HTMLDivElement | null = null
  beforeEach(() => {
    // happy-dom 21 inherits Element's string className. X6 text needs the
    // browser SVGAnimatedString shape; only this DOM capability is shimmed.
    vi.spyOn(SVGElement.prototype, 'className', 'get').mockImplementation(function (this: SVGElement) {
      const element = this
      return {
        get baseVal() { return element.getAttribute('class') || '' },
        set baseVal(value: string) { element.setAttribute('class', value) },
        get animVal() { return element.getAttribute('class') || '' }
      }
    })
    // Its SVGPoint also lacks matrixTransform. Use the browser's 2D affine
    // contract rather than substituting any graph or history behavior.
    vi.spyOn(SVGSVGElement.prototype, 'createSVGPoint').mockImplementation(() => {
      const point = new DOMPoint()
      point.matrixTransform = (matrix = {}) => {
        const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = matrix
        return new DOMPoint(a * point.x + c * point.y + e, b * point.x + d * point.y + f)
      }
      return point
    })
    // X6's renderer can log a caught exception while the model still changes.
    // Keep the output visible and make such an exception fail this suite.
    vi.spyOn(console, 'log')
    vi.spyOn(console, 'warn')
    vi.spyOn(console, 'error')
  })
  afterEach(() => {
    try {
      graph?.dispose()
      container?.remove()
      expect(console.log).not.toHaveBeenCalled()
      expect(console.warn).not.toHaveBeenCalled()
      expect(console.error).not.toHaveBeenCalled()
    } finally {
      graph = null
      container = null
      vi.restoreAllMocks()
    }
  })

  function setup() {
    container = document.createElement('div')
    document.body.appendChild(container)
    graph = new Graph({ container, width: 640, height: 480, async: false })
    let syncing = false
    graph.use(new History(createCanvasHistoryOptions(() => syncing)))
    const device = graph.addNode({ id: 'device', shape: 'rect', x: 10, y: 20, width: 60, height: 40, data: { deviceId: 'device' } })
    const annotation = graph.addNode({ id: 'annotation', shape: 'rect', x: 100, y: 120, width: 160, height: 60, data: { annotationId: 'annotation' } })
    const frame = graph.addNode({ id: 'frame', shape: 'rect', x: 0, y: 0, width: 400, height: 300, data: { roomFrame: true } })
    // Absolute terminals avoid happy-dom's incomplete SVG node-anchor geometry.
    // The graph, model, history commands and undo/redo remain the real X6 stack.
    const edge = graph.addEdge({ source: { x: 40, y: 40 }, target: { x: 180, y: 150 } })
    return { graph, device, annotation, frame, edge, setSyncing: (value: boolean) => { syncing = value } }
  }

  it('keeps an unrelated filtered device fixed through real visible-move undo and redo', () => {
    const { graph, device, annotation, frame, setSyncing } = setup()
    const hiddenPosition = { x: -3200.25, y: 4700.75 }
    const hidden = graph.addNode({ id: 'hidden', shape: 'rect', ...hiddenPosition, width: 60, height: 40, data: { deviceId: 'hidden' } })
    // Filter before moving the visible selection, just as Canvas rebuilds its
    // visible cells under the history guard. The hidden id has no move command.
    setSyncing(true)
    graph.resetCells([device, annotation, frame])
    setSyncing(false)
    graph.batchUpdate('move-visible-selection', () => {
      device.position(45, 55)
      annotation.position(145, 165)
    })
    expect(graph.canUndo()).toBe(true)
    for (const direction of ['undo', 'redo', 'undo', 'redo'] as const) {
      setSyncing(true)
      const rehydrated = graph.addNode(hidden.toJSON())
      graph[direction]()
      expect(rehydrated.getPosition()).toEqual(hiddenPosition)
      expect(hidden.getPosition()).toEqual(hiddenPosition)
      expect(device.getPosition()).toEqual(direction === 'undo' ? { x: 10, y: 20 } : { x: 45, y: 55 })
      expect(annotation.getPosition()).toEqual(direction === 'undo' ? { x: 100, y: 120 } : { x: 145, y: 165 })
      graph.removeNode(rehydrated)
      setSyncing(false)
      expect(graph.getCellById('hidden')).toBeNull()
      expect(graph.canUndo()).toBe(direction === 'redo')
      expect(graph.canRedo()).toBe(direction === 'undo')
    }
  })

  it('retains a position batch across filtered resets and rehydrates hidden ids for undo and redo', () => {
    const { graph, device, annotation, frame, setSyncing } = setup()
    graph.batchUpdate('move-selection', () => {
      device.position(45, 55)
      annotation.position(145, 165)
    })
    expect(graph.canUndo()).toBe(true)

    // Canvas rendering uses a reset under the syncing guard while keeping history.
    setSyncing(true)
    graph.resetCells([frame])
    setSyncing(false)
    expect(graph.getCellById('device')).toBeNull()
    expect(graph.getCellById('annotation')).toBeNull()
    expect(graph.canUndo()).toBe(true)

    const applyHiddenHistory = (direction: 'undo' | 'redo', x: number, y: number, ax: number, ay: number) => {
      setSyncing(true)
      const hiddenDevice = graph.addNode({ id: 'device', shape: 'rect', x, y, width: 60, height: 40, data: { deviceId: 'device' } })
      const hiddenAnnotation = graph.addNode({ id: 'annotation', shape: 'rect', x: ax, y: ay, width: 160, height: 60, data: { annotationId: 'annotation' } })
      graph[direction]()
      const positions = [hiddenDevice.getPosition(), hiddenAnnotation.getPosition()]
      graph.removeNode(hiddenDevice)
      graph.removeNode(hiddenAnnotation)
      setSyncing(false)
      return positions
    }
    expect(applyHiddenHistory('undo', 45, 55, 145, 165)).toEqual([{ x: 10, y: 20 }, { x: 100, y: 120 }])
    expect(graph.getCellById('device')).toBeNull()
    expect(graph.getCellById('annotation')).toBeNull()
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(true)

    expect(applyHiddenHistory('redo', 10, 20, 100, 120)).toEqual([{ x: 45, y: 55 }, { x: 145, y: 165 }])
    expect(graph.getCellById('device')).toBeNull()
    expect(graph.getCellById('annotation')).toBeNull()
    expect(graph.canUndo()).toBe(true)
    expect(graph.canRedo()).toBe(false)
  })
})
