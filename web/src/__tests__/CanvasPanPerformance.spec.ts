import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import type { Graph, Node } from '@antv/x6'
import { installSvgGeometrySupport } from '@/__tests__/helpers/svg_geometry'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice } from '@/types/models'
import { DEFAULT_EDGE_ROUTING_PREFS } from '@/utils/canvas_theme'
import {
  computeMiniMapOverlayRect,
  computeMiniMapViewport,
  computeOverscanMargin,
  createCssGridController,
  GRID_OVERSCAN_PX
} from '@/utils/canvas_pan_perf'

const { graphs } = vi.hoisted(() => ({ graphs: [] as Graph[] }))

vi.mock('@antv/x6', async (original) => {
  const actual = await original<typeof import('@antv/x6')>()
  return {
    ...actual,
    Graph: class extends actual.Graph {
      constructor(options: ConstructorParameters<typeof actual.Graph>[0]) {
        super({ ...options, width: 960, height: 640 })
        graphs.push(this)
      }
    }
  }
})

vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))
vi.mock('@/api/client', async (original) => ({
  ...await original<typeof import('@/api/client')>(),
  CLIENT_ID: 'pan-perf-client',
  api: {
    getSystemInfo: vi.fn(), getProject: vi.fn(), listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 1 }),
    saveCanvasPrefs: vi.fn().mockResolvedValue({ saved: true }),
  getCanvasState: vi.fn().mockResolvedValue({ annotations: [], layouts: [], active_layout_id: '' }),
    clearActiveCanvasLayout: vi.fn().mockResolvedValue({ cleared: true }),
    applyCanvasLayout: vi.fn(), saveCanvasLayout: vi.fn(), updateCanvasLayout: vi.fn(), deleteCanvasLayout: vi.fn(),
    batchUpdateDevices: vi.fn().mockResolvedValue({ updated_count: 0, media_warnings: [] }),
    updateAnnotation: vi.fn(), listDevices: vi.fn().mockResolvedValue([]),
    listDeviceInterfaces: vi.fn().mockResolvedValue([]),
    createLinks: vi.fn(), updateLink: vi.fn(), deleteLink: vi.fn(),
    batchUpdateDeviceColors: vi.fn(), updateDevice: vi.fn()
  }
}))

function makeDevice(id: string, x: number, y: number): ProjectDevice {
  return {
    id, hostname: id, template_id: 'tpl_1', vendor: 'Huawei', category: 'Switch',
    form_factor: 'fixed', model: 'CE6881', role: '核心交换机', tier: '核心', status: 'new',
    serial_no: '', region: '', room: '', cabinet: '', u_start: null, u_height: 1,
    u_range_text: '', power_w: 100, weight_kg: 5, mgmt_ip: '', chassis_ready: true,
    on_canvas: true, canvas_x: x, canvas_y: y, canvas_color: '', remark: '',
    total_ports: 48, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: [],
    u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: ''
  }
}

describe('canvas_pan_perf unit tests', () => {
  it('computes minimap viewport cleanly in pure math without DOM reads', () => {
    const empty = computeMiniMapViewport({ count: 0, minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity }, 960, 640, 0, 0, 1)
    expect(empty).toEqual({ viewBox: '0 0 400 300', vpRect: null, bounds: null })

    const atOrigin = computeMiniMapViewport({ count: 2, minX: 100, minY: 100, maxX: 500, maxY: 400 }, 960, 640, 0, 0, 1)
    expect(atOrigin.vpRect).toEqual({ x: 0, y: 0, w: 960, h: 640 })
    expect(atOrigin.bounds).toEqual({ vx: -120, vy: -120, vw: 1200, vh: 880 })
    expect(atOrigin.viewBox).toBe('-120 -120 1200 880')

    const pannedZoomed = computeMiniMapViewport({ count: 2, minX: 100, minY: 100, maxX: 500, maxY: 400 }, 960, 640, -200, 100, 2)
    expect(pannedZoomed.vpRect).toEqual({ x: 100, y: -50, w: 480, h: 320 })
    expect(pannedZoomed.bounds).toEqual({ vx: -20, vy: -170, vw: 720, vh: 690 })
  })

  it('computes overscan margin bounded by DPR texture cap', () => {
    expect(computeOverscanMargin(0, 640, 1)).toBe(0)
    expect(computeOverscanMargin(960, 640, 1)).toBe(256)
    expect(computeOverscanMargin(2560, 1440, 2)).toBe(256)
    expect(computeOverscanMargin(3840, 2160, 2)).toBe(0)
  })

  it('renders dot/mesh/none CSS grid with overscan alignment and skips backgroundImage rewrite on updatePosition', () => {
    const bgSetSpy = vi.fn()
    let storedBg = ''
    const rawStyle: Record<string, string> = {}
    const styleProxy = new Proxy(rawStyle, {
      set(target, prop, value) {
        const key = String(prop)
        if (key === 'backgroundImage') {
          storedBg = String(value)
          bgSetSpy(storedBg)
        }
        target[key] = String(value)
        return true
      },
      get(target, prop) {
        const key = String(prop)
        return key === 'backgroundImage' ? storedBg : (target[key] ?? '')
      }
    })
    const el = { style: styleProxy } as unknown as HTMLElement
    const ctrl = createCssGridController(() => el)

    ctrl.update({ mode: 'dot', color: '#cbd5e1', tx: 0, ty: 0, zoom: 1 })
    expect(storedBg).toContain('radial-gradient')
    expect(el.style.backgroundSize).toBe('16px 16px')
    expect(el.style.top).toBe(`-${GRID_OVERSCAN_PX}px`)
    expect(el.style.transform).toBe('translate3d(0px, 0px, 0)')
    expect(bgSetSpy).toHaveBeenCalledTimes(1)

    // updatePosition moves only transform, never rewriting backgroundImage
    ctrl.updatePosition(19, -5, 1)
    expect(bgSetSpy).toHaveBeenCalledTimes(1)
    expect(el.style.transform).toBe('translate3d(3px, 11px, 0)')

    // Zoom 0.5 -> step = 8px
    ctrl.update({ mode: 'mesh', color: '#94a3b8', tx: 3, ty: 5, zoom: 0.5 })
    expect(storedBg).toContain('linear-gradient')
    expect(el.style.backgroundSize).toBe('8px 8px')
    expect(el.style.transform).toBe('translate3d(3px, 5px, 0)')

    // Zoom 2.0 -> step = 32px
    ctrl.update({ mode: 'mesh', color: '#94a3b8', tx: 70, ty: -10, zoom: 2 })
    expect(el.style.backgroundSize).toBe('32px 32px')
    expect(el.style.transform).toBe('translate3d(6px, 22px, 0)')

    // Fallback when step > GRID_OVERSCAN_PX (zoom = 5 -> step = 80 > 64)
    ctrl.update({ mode: 'dot', color: '#cbd5e1', tx: 90, ty: -10, zoom: 5 })
    expect(el.style.top).toBe('0px')
    expect(el.style.transform).toBe('')
    expect(el.style.backgroundPosition).toBe('10px 70px')

    // mode 'none' clears styles
    ctrl.update({ mode: 'none', color: '#cbd5e1', tx: 0, ty: 0, zoom: 1 })
    expect(storedBg).toBe('')
    expect(el.style.backgroundSize).toBe('')
    expect(el.style.backgroundPosition).toBe('')

    ctrl.dispose()
  })

  it('maps minimap overlay rect using xMidYMid meet aspect-ratio fitting', () => {
    expect(computeMiniMapOverlayRect({ vx: 0, vy: 0, vw: 0, vh: 100 }, { x: 0, y: 0, w: 100, h: 100 }, 182, 114)).toBeNull()
    expect(computeMiniMapOverlayRect({ vx: 0, vy: 0, vw: 200, vh: 100 }, { x: 0, y: 0, w: 100, h: 100 }, 0, 114)).toBeNull()

    // 1000x500 viewBox inside 200x200 box -> scale = 0.2, centered vertically (padY = 50)
    const rect = computeMiniMapOverlayRect(
      { vx: -100, vy: -50, vw: 1000, vh: 500 },
      { x: 0, y: 0, w: 500, h: 250 },
      200,
      200
    )
    expect(rect).toEqual({ x: 20, y: 60, w: 100, h: 50, scale: 0.2, padX: 0, padY: 50 })

    // Clamps minimum box dimensions to 6px
    const tiny = computeMiniMapOverlayRect(
      { vx: 0, vy: 0, vw: 10000, vh: 5000 },
      { x: 10, y: 10, w: 5, h: 5 },
      100,
      50
    )
    expect(tiny?.w).toBe(6)
    expect(tiny?.h).toBe(6)
  })
})

describe('TopologyCanvas GPU-composited panning regressions with real X6', () => {
  const mounted: VueWrapper[] = []
  let restoreSvgGeometry: (() => void) | undefined
  let rafQueue: FrameRequestCallback[] = []
  let nextRafId = 1

  function flushRaf() {
    const callbacks = rafQueue.splice(0)
    for (const cb of callbacks) cb(performance.now())
  }

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    localStorage.clear()
    setAuthSession({ enabled: false, authenticated: false })
    graphs.length = 0
    rafQueue = []
    nextRafId = 1

    vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => {
      rafQueue.push(cb)
      return nextRafId++
    })
    vi.stubGlobal('cancelAnimationFrame', () => {
      rafQueue.length = 0
    })
    vi.stubGlobal('ResizeObserver', class {
      disconnect = vi.fn()
      observe = vi.fn()
      unobserve = vi.fn()
    })
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((() => ({
      font: '',
      measureText: (text: string) => ({ width: Array.from(text).length * 7 })
    })) as any)
    restoreSvgGeometry = installSvgGeometrySupport()
    vi.spyOn(SVGElement.prototype, 'className', 'get').mockImplementation(function (this: SVGElement) {
      const element = this
      return {
        get baseVal() { return element.getAttribute('class') || '' },
        set baseVal(value: string) { element.setAttribute('class', value) },
        get animVal() { return element.getAttribute('class') || '' }
      }
    })
    vi.spyOn(SVGSVGElement.prototype, 'createSVGPoint').mockImplementation(() => {
      const point = new DOMPoint()
      point.matrixTransform = (matrix = {}) => {
        const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = matrix
        return new DOMPoint(a * point.x + c * point.y + e, b * point.x + d * point.y + f)
      }
      return point
    })
  })

  afterEach(async () => {
    try {
      for (const wrapper of mounted.splice(0)) wrapper.unmount()
      await flushPromises()
    } finally {
      restoreSvgGeometry?.()
      restoreSvgGeometry = undefined
      vi.restoreAllMocks()
      vi.unstubAllGlobals()
    }
  })

  async function mountCanvas(savedPrefs: Record<string, unknown> = {}) {
    const store = useWorkspaceStore()
    store.currentProject = { id: 'pan-proj', name: 'Pan Proj', db_filename: 'pan.ltopo' } as any
    store.devices = [makeDevice('d1', 120, 140), makeDevice('d2', 420, 300)]
    store.links = []
    store.annotations = []
    store.savedCanvasPrefs = {
      nodeStyle: 'card',
      gridMode: 'dot',
      showRoomFrames: false,
      showDomainFrames: false,
      showMiniMap: true,
      edgeRouting: { ...DEFAULT_EDGE_ROUTING_PREFS, routerMode: 'direct', connectorMode: 'normal' },
      ...savedPrefs
    }
    store.canvasLayouts = []
    store.activeCanvasLayoutId = ''
    store.selectedDeviceIds = []

    const Wrapper = defineComponent({
      setup: () => () => h(NMessageProvider, null, {
        default: () => h(NDialogProvider, null, {
          default: () => h(NNotificationProvider, null, {
            default: () => h(TopologyCanvas, { active: true })
          })
        })
      })
    })
    const wrapper = mount(Wrapper, { attachTo: document.body })
    mounted.push(wrapper)
    await flushPromises()
    flushRaf()
    const canvas = wrapper.findComponent(TopologyCanvas)
    const state = (canvas.vm as any).$.setupState
    state.setInteractionMode('select')
    const graph = graphs.at(-1)!
    // Let the deferred initial fitView settle, then pin the viewport to a known origin.
    await new Promise((resolve) => setTimeout(resolve, 70))
    graph.zoomTo(1)
    graph.translate(0, 0)
    flushRaf()
    return { store, wrapper, canvas, state, graph }
  }

  it('uses CSS grid instead of X6 XMLSerializer grid and preserves 16px getGridSize', async () => {
    const serializeSpy = vi.spyOn(XMLSerializer.prototype, 'serializeToString')
    const { graph, wrapper, state } = await mountCanvas({ gridMode: 'dot' })

    expect((graph as any).grid.getGridSize()).toBe(16)
    const gridEl = wrapper.find('.x6-graph-grid').element as HTMLElement
    expect(gridEl.style.backgroundImage).toContain('radial-gradient')
    expect(serializeSpy).not.toHaveBeenCalled()

    state.prefs.gridMode = 'mesh'
    await flushPromises()
    expect(gridEl.style.backgroundImage).toContain('linear-gradient')
    expect(serializeSpy).not.toHaveBeenCalled()

    // Panning does not trigger XMLSerializer
    graph.translate(50, 40)
    flushRaf()
    expect(serializeSpy).not.toHaveBeenCalled()
  })

  it('does not enter GPU overscan on a pure blank click (< 2px move) and still fires blank:click', async () => {
    const { graph, wrapper } = await mountCanvas()
    const svgEl = wrapper.find('.x6-graph-svg').element as SVGSVGElement
    const blankClicks = vi.fn()
    graph.on('blank:click', blankClicks)

    svgEl.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 200, clientY: 200 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 201, clientY: 201 }))
    expect(svgEl.style.transform).toBe('')
    expect(svgEl.style.left).toBe('')

    svgEl.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, clientX: 201, clientY: 201 }))
    expect(blankClicks).toHaveBeenCalledTimes(1)
  })

  it('pans via GPU translate3d without calling graph.translate, stage.getScreenCTM, or rebuilding selection boxes during drag, then commits once on mouseup', async () => {
    const { graph, wrapper, state } = await mountCanvas()
    graph.select(graph.getCellById('d1')!)
    await flushPromises()
    flushRaf()

    const containerEl = wrapper.find('.x6-graph').element as HTMLElement
    const svgEl = wrapper.find('.x6-graph-svg').element as SVGSVGElement
    const gridEl = wrapper.find('.x6-graph-grid').element as HTMLElement
    const stageEl = wrapper.find('.x6-graph-svg-stage').element as SVGGElement
    const selectionEl = containerEl.querySelector('.x6-widget-selection') as HTMLElement
    const initialSelectionBox = containerEl.querySelector('.x6-widget-selection-box')

    expect(initialSelectionBox).toBeTruthy()
    expect(selectionEl).toBeTruthy()

    const initialTick = state.viewportTick
    const serializeSpy = vi.spyOn(XMLSerializer.prototype, 'serializeToString')
    const translateSpy = vi.spyOn(graph, 'translate')
    const clientToLocalSpy = vi.spyOn(graph, 'clientToLocal')
    const getScreenCTMSpy = vi.spyOn(stageEl, 'getScreenCTM')
    const blankClicks = vi.fn()
    graph.on('blank:click', blankClicks)

    // Start pan on blank SVG
    svgEl.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 100, clientY: 100 }))
    getScreenCTMSpy.mockClear()

    // Multiple mousemove events within one frame
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 120, clientY: 115 }))
    document.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 120, clientY: 115 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 145, clientY: 135 }))
    document.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 145, clientY: 135 }))

    flushRaf()

    // Zero X6 translate calls, zero getScreenCTM, zero clientToLocal, zero XMLSerializer, zero bitmap layer, zero viewportTick bumps during drag
    expect(translateSpy).not.toHaveBeenCalled()
    expect(getScreenCTMSpy).not.toHaveBeenCalled()
    expect(clientToLocalSpy).not.toHaveBeenCalled()
    expect(serializeSpy).not.toHaveBeenCalled()
    expect(containerEl.querySelector('.x6-pan-bitmap')).toBeNull()
    expect(state.viewportTick).toBe(initialTick)

    // Drag shield mounted on document.body during active drag
    const shieldEl = document.body.querySelector('.x6-pan-drag-shield') as HTMLElement | null
    expect(shieldEl).toBeTruthy()
    expect(shieldEl?.style.position).toBe('fixed')

    // GPU overscan styles applied
    expect(svgEl.style.transform).toBe('translate3d(45px, 35px, 0)')
    expect(svgEl.style.left).toBe('-256px')
    expect(svgEl.style.width).toBe(`${960 + 512}px`)
    expect(selectionEl.style.transform).toBe('translate3d(45px, 35px, 0)')
    expect(gridEl.style.transform).toContain('translate3d(')

    // Selection box DOM element was NOT destroyed/recreated during drag
    expect(containerEl.querySelector('.x6-widget-selection-box')).toBe(initialSelectionBox)

    // MiniMap HTML overlay box updates via translate3d with ZERO SVG attribute writes during pan
    const miniMapSvgEl = wrapper.find('.canvas-minimap svg').element as SVGSVGElement
    const miniMapSetAttrSpy = vi.spyOn(miniMapSvgEl, 'setAttribute')
    const vpBoxEl = wrapper.find('.minimap-vp-box').element as HTMLDivElement
    const transformBeforeSecondMove = vpBoxEl.style.transform
    expect(transformBeforeSecondMove).toContain('translate3d(')

    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 165, clientY: 155 }))
    flushRaf()
    expect(miniMapSetAttrSpy).not.toHaveBeenCalled()
    expect(vpBoxEl.style.transform).not.toBe(transformBeforeSecondMove)

    // Release mouse -> removes shield, restores inline styles, and commits translate once
    svgEl.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, clientX: 165, clientY: 155 }))

    const translateSetterCalls = translateSpy.mock.calls.filter((args) => args.length >= 2)
    expect(translateSetterCalls).toEqual([[65, 55]])
    expect(graph.translate()).toEqual({ tx: 65, ty: 55 })
    expect(document.body.querySelector('.x6-pan-drag-shield')).toBeNull()
    expect(svgEl.style.transform).toBe('')
    expect(svgEl.style.left).toBe('')
    expect(svgEl.style.width).toBe('')
    expect(selectionEl.style.transform).toBe('')
    expect(blankClicks).not.toHaveBeenCalled()
    expect(state.viewportTick).toBe(initialTick)
  })

  it('recenters overscan tile cleanly when dragging beyond margin (> 256px) and commits exact total displacement', async () => {
    const { graph, wrapper } = await mountCanvas()
    const svgEl = wrapper.find('.x6-graph-svg').element as SVGSVGElement
    const viewportEl = wrapper.find('.x6-graph-svg-viewport').element as SVGGElement

    svgEl.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 100, clientY: 100 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 250, clientY: 100 }))
    flushRaf()
    expect(svgEl.style.transform).toBe('translate3d(150px, 0px, 0)')

    // Cross recenterLimit (256 - 16 = 240px)
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 400, clientY: 180 }))
    flushRaf()
    expect(svgEl.style.transform).toBe('translate3d(0px, 0px, 0)')
    expect(viewportEl.getAttribute('transform')).toBe('matrix(1,0,0,1,556,336)')

    // Continue dragging further
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 460, clientY: 210 }))
    flushRaf()
    expect(svgEl.style.transform).toBe('translate3d(60px, 30px, 0)')

    svgEl.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, clientX: 460, clientY: 210 }))
    expect(graph.translate()).toEqual({ tx: 360, ty: 110 })
    expect(svgEl.style.transform).toBe('')
  })

  it('supports space-panning starting on top of a device node without moving the device', async () => {
    const { graph, wrapper } = await mountCanvas()
    const d1Node = graph.getCellById('d1') as Node
    const d1Before = d1Node.getPosition()

    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('space-pan-active')

    const d1El = wrapper.find('[data-cell-id="d1"]').element as Element
    d1El.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 150, clientY: 160 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 230, clientY: 220 }))
    flushRaf()

    expect((wrapper.find('.x6-graph-svg').element as SVGSVGElement).style.transform).toBe('translate3d(80px, 60px, 0)')

    d1El.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, clientX: 230, clientY: 220 }))
    window.dispatchEvent(new KeyboardEvent('keyup', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()

    expect(graph.translate()).toEqual({ tx: 80, ty: 60 })
    expect(d1Node.getPosition()).toEqual(d1Before)
  })

  it('commits active pan and cleans SVG overscan styles on mid-drag wheel or window blur', async () => {
    const { graph, wrapper } = await mountCanvas()
    const containerEl = wrapper.find('.x6-graph').element as HTMLElement
    const svgEl = wrapper.find('.x6-graph-svg').element as SVGSVGElement

    // Wheel mid-drag
    svgEl.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 100, clientY: 100 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 160, clientY: 140 }))
    flushRaf()
    expect(svgEl.style.transform).toBe('translate3d(60px, 40px, 0)')

    containerEl.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: -120 }))
    expect(graph.translate().tx).toBe(60)
    expect(graph.translate().ty).toBe(40)
    expect(svgEl.style.transform).toBe('')
    expect(svgEl.style.left).toBe('')
    expect(document.body.querySelector('.x6-pan-drag-shield')).toBeNull()
    svgEl.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, button: 0, clientX: 160, clientY: 140 }))

    // Blur mid-drag
    svgEl.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0, clientX: 100, clientY: 100 }))
    window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 130, clientY: 120 }))
    flushRaf()
    expect(svgEl.style.transform).toBe('translate3d(30px, 20px, 0)')
    expect(document.body.querySelector('.x6-pan-drag-shield')).toBeTruthy()

    window.dispatchEvent(new Event('blur'))
    expect(graph.translate()).toEqual({ tx: 90, ty: 60 })
    expect(svgEl.style.transform).toBe('')
    expect(svgEl.style.left).toBe('')
    expect(document.body.querySelector('.x6-pan-drag-shield')).toBeNull()
  })
})
