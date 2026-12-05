import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Graph } from '@antv/x6'
import { History } from '@antv/x6-plugin-history'
import { createCanvasHistoryOptions } from '@/utils/canvasHistory'

// This suite deliberately imports the real Graph, Model and History plugin.
// The lifecycle suite covers async persistence separately with a mocked view.
describe('canvas real X6 History integration', () => {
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

  it('undoes/redoes real device and annotation position commands in one batch without reverting derived rendering', () => {
    const { graph, device, annotation, frame, edge } = setup()
    expect(graph.canUndo()).toBe(false)
    graph.batchUpdate('move-selection', () => { device.position(45, 55); annotation.position(145, 165) })
    device.attr('body/fill', '#00ff00')
    annotation.resize(200, 80)
    frame.position(500, 500)
    edge.setVertices([{ x: 70, y: 80 }])
    edge.setLabels([{ attrs: { label: { text: 'derived label' } } }])
    // X6 converts label spaces to non-breaking spaces in SVG text.
    expect(container?.querySelector('.x6-edge-label text')?.textContent?.replace(/ /g, ' ')).toBe('derived label')
    expect(graph.canUndo()).toBe(true)
    graph.undo()
    expect(device.getPosition()).toEqual({ x: 10, y: 20 })
    expect(annotation.getPosition()).toEqual({ x: 100, y: 120 })
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(true)
    expect(device.attr('body/fill')).toBe('#00ff00')
    expect(annotation.getSize()).toEqual({ width: 200, height: 80 })
    expect(frame.getPosition()).toEqual({ x: 500, y: 500 })
    expect(edge.getVertices()).toEqual([{ x: 70, y: 80 }])
    expect(edge.getLabels()[0]?.attrs?.label?.text).toBe('derived label')
    graph.redo()
    expect(device.getPosition()).toEqual({ x: 45, y: 55 })
    expect(annotation.getPosition()).toEqual({ x: 145, y: 165 })
    expect(graph.canRedo()).toBe(false)
  })

  it('ignores programmatic snapshot synchronization and keeps the next user command undoable', () => {
    const { graph, device, annotation, setSyncing } = setup()
    setSyncing(true)
    graph.batchUpdate('snapshot', () => { device.position(200, 220); annotation.position(300, 320) })
    setSyncing(false)
    expect(graph.canUndo()).toBe(false)
    annotation.position(340, 360)
    graph.undo()
    expect(annotation.getPosition()).toEqual({ x: 300, y: 320 })
    expect(device.getPosition()).toEqual({ x: 200, y: 220 })
    graph.redo()
    expect(annotation.getPosition()).toEqual({ x: 340, y: 360 })
  })
})
