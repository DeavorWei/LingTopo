import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider, NSlider } from 'naive-ui'
import type { Graph, Node } from '@antv/x6'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import CanvasArrangePopover from '@/components/CanvasArrangePopover.vue'
import type { CanvasArrangePrefs } from '@/utils/canvas_theme'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice, ProjectLink } from '@/types/models'
import { installSvgGeometrySupport } from './helpers/svg_geometry'

const { graphs } = vi.hoisted(() => ({ graphs: [] as Graph[] }))

// Keep Graph, Model, Selection and History real. Only supply the viewport size
// that happy-dom cannot measure, and retain the graph for observable assertions.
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
  CLIENT_ID: 'arrange-integration-client',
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

function makeDevice(id: string, x: number, y: number, extra: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id, hostname: id, template_id: 'tpl_1', vendor: 'Huawei', category: 'Switch',
    form_factor: 'fixed', model: 'CE6881', role: '核心交换机', tier: '核心', status: 'new',
    serial_no: '', region: '', room: '', cabinet: '', u_start: null, u_height: 1,
    u_range_text: '', power_w: 100, weight_kg: 5, mgmt_ip: '', chassis_ready: true,
    on_canvas: true, canvas_x: x, canvas_y: y, canvas_color: '', remark: '',
    total_ports: 48, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: [],
    u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: '', ...extra
  }
}

function makeLink(id: string, src: string, dst: string, extra: Partial<ProjectLink> = {}): ProjectLink {
  return {
    id, src_device_id: src, src_interface_id: src + '-p1', dst_device_id: dst, dst_interface_id: dst + '-p1',
    part_category: '光纤', src_optic_type: '10GBASE-SR', dst_optic_type: '10GBASE-SR', fiber_type: '多模',
    cable_length: 5, link_group: '', link_usage: 'normal', space_type: 'unknown', is_cross_room: '', is_cross_cabinet: '',
    remark: 'physical connection must stay intact', created_at: '', updated_at: '',
    src_hostname: src, src_model: 'CE6881', src_region: '', src_room: '', src_cabinet: '', src_u_text: '',
    src_port_name: '10GE1/0/1', src_connector: 'SFP+', src_port_rate: '10G', src_supported_rates: ['10G'],
    dst_hostname: dst, dst_model: 'CE6881', dst_region: '', dst_room: '', dst_cabinet: '', dst_u_text: '',
    dst_port_name: '10GE1/0/1', dst_connector: 'SFP+', dst_port_rate: '10G', dst_supported_rates: ['10G'], media_warning: '',
    ...extra
  }
}

function showProject(id: string, devices: ProjectDevice[], savedPrefs: Record<string, unknown> = {}) {
  const store = useWorkspaceStore()
  store.currentProject = { id, name: id, db_filename: id + '.ltopo' } as any
  store.devices = devices
  store.links = []
  store.annotations = []
  store.savedCanvasPrefs = { nodeStyle: 'card', gridMode: 'none', ...savedPrefs }
  store.canvasLayouts = []
  store.activeCanvasLayoutId = ''
  store.selectedDeviceIds = []
  return store
}

const mounted: VueWrapper[] = []
let restoreSvgGeometry: (() => void) | undefined

async function setup(devices = [makeDevice('d1', 10, 20), makeDevice('d2', 510, 80)], savedPrefs: Record<string, unknown> = {}, links: ProjectLink[] = []) {
  const store = showProject('A', devices, savedPrefs)
  store.links = links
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
  const canvas = wrapper.findComponent(TopologyCanvas)
  const state = (canvas.vm as any).$.setupState
  state.setInteractionMode('select')
  const graph = graphs.at(-1)!
  const panel = wrapper.findComponent(CanvasArrangePopover)
  return { store, wrapper, canvas, state, graph, panel }
}

function deviceNode(graph: Graph, id: string): Node {
  const node = graph.getCellById(id)
  expect(node?.isNode(), 'visible device node ' + id).toBe(true)
  return node as Node
}

type CanvasFixture = Awaited<ReturnType<typeof setup>>

async function select(fixture: CanvasFixture, ids: string[]) {
  fixture.graph.resetSelection(ids.map((id) => deviceNode(fixture.graph, id)))
  await nextTick()
  expect([...fixture.store.selectedDeviceIds].sort()).toEqual([...ids].sort())
}

async function setArrangePrefs(fixture: CanvasFixture, patch: Partial<CanvasArrangePrefs>) {
  fixture.panel.vm.$emit('update:modelValue', { ...fixture.panel.props('modelValue'), ...patch })
  await nextTick()
}

function storePositions(fixture: Pick<CanvasFixture, 'store'>) {
  return fixture.store.devices.map((device) => ({
    id: device.id, x: device.canvas_x, y: device.canvas_y, onCanvas: device.on_canvas
  }))
}

function graphPositions(graph: Graph, ids = ['d1', 'd2']) {
  return ids.map((id) => ({ id, ...deviceNode(graph, id).getPosition() }))
}

function pressKey(key: string, options: KeyboardEventInit = {}, target: EventTarget = document.body) {
  const event = new KeyboardEvent('keydown', { bubbles: true, cancelable: true, key, ...options })
  target.dispatchEvent(event)
  return event
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  localStorage.clear()
  setAuthSession({ enabled: false, authenticated: false })
  graphs.length = 0
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} })
  restoreSvgGeometry = installSvgGeometrySupport()
  // The same browser capability shims used by CanvasFilteredHistory.spec.ts.
  // These do not replace any graph, position, batching, or history behavior.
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
  vi.spyOn(console, 'log')
  vi.spyOn(console, 'warn')
  vi.spyOn(console, 'error')
})

afterEach(async () => {
  try {
    for (const wrapper of mounted.splice(0)) wrapper.unmount()
    await flushPromises()
    expect(console.log).not.toHaveBeenCalled()
    expect(console.warn).not.toHaveBeenCalled()
    expect(console.error).not.toHaveBeenCalled()
  } finally {
    restoreSvgGeometry?.()
    restoreSvgGeometry = undefined
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})

describe('TopologyCanvas arrangement integration with real X6 History', () => {
  it('mounts the production canvas with real device geometry and an empty movement history', async () => {
    const { graph } = await setup()
    expect(deviceNode(graph, 'd1').getPosition()).toEqual({ x: 10, y: 20 })
    expect(deviceNode(graph, 'd2').getPosition()).toEqual({ x: 510, y: 80 })
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(false)
  })

  it('routes the two-device arrange event through the position queue and preserves a fractional gap', async () => {
    const fixture = await setup()
    const { graph, panel, state, store } = fixture
    await select(fixture, ['d1', 'd2'])
    expect(panel.props('selectedCount')).toBe(2)
    expect(panel.props('modelValue').snapToGrid).toBe(false)
    expect(graph.getGridSize()).toBe(1)
    await setArrangePrefs(fixture, { spacingMode: 'gap', horizontalValue: 17.5, includeLabelBounds: false, orthogonalAlign: 'top' })
    panel.vm.$emit('arrange', 'h')
    await nextTick()
    const first = deviceNode(graph, 'd1')
    const second = deviceNode(graph, 'd2')
    expect(first.getPosition()).toEqual({ x: 10, y: 20 })
    expect(second.getPosition().x - first.getPosition().x - first.getSize().width).toBeCloseTo(17.5)
    expect(second.getPosition().y).toBe(20)
    const expectedX = second.getPosition().x
    expect(expectedX % 1).toBe(0.5)
    expect(store.devices.find((device) => device.id === 'd2')).toMatchObject({ canvas_x: expectedX, canvas_y: 20, on_canvas: true })
    await state.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd2', on_canvas: true, canvas_x: expectedX, canvas_y: 20 }
    ])

    pressKey('z', { ctrlKey: true })
    await state.flushPositionsNow()
    expect(graphPositions(graph)).toEqual([{ id: 'd1', x: 10, y: 20 }, { id: 'd2', x: 510, y: 80 }])
    expect(graph.canUndo()).toBe(false)
    pressKey('z', { ctrlKey: true, shiftKey: true })
    await state.flushPositionsNow()
    expect(deviceNode(graph, 'd2').getPosition()).toEqual({ x: expectedX, y: 20 })
    expect(store.devices.find((device) => device.id === 'd2')?.canvas_x).toBe(expectedX)
    expect(graph.canRedo()).toBe(false)
  })

  it('ignores hidden and non-canvas IDs even when stale selection includes them', async () => {
    const fixture = await setup([
      makeDevice('d1', 10, 20), makeDevice('d2', 510, 80),
      makeDevice('hidden', 712.25, 812.5), makeDevice('off', 912.75, 1012.5, { on_canvas: false })
    ], { filter: { pinnedHiddenIds: ['hidden'] } })
    const { graph, panel, state, store } = fixture
    expect(graph.getCellById('hidden')).toBeFalsy()
    expect(graph.getCellById('off')).toBeFalsy()
    store.selectedDeviceIds = ['d1', 'd2', 'hidden', 'off']
    await nextTick()
    expect(panel.props('selectedCount')).toBe(2)
    const before = storePositions(fixture)
    await setArrangePrefs(fixture, { horizontalValue: 300, includeLabelBounds: false, preventOverlap: false })
    panel.vm.$emit('arrange', 'h')
    await state.flushPositionsNow()
    expect(storePositions(fixture).slice(2)).toEqual(before.slice(2))
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd2', on_canvas: true, canvas_x: 310, canvas_y: 20 }
    ])
    expect(store.devices.map((device) => device.on_canvas)).toEqual([true, true, true, false])
    expect(api.updateDevice).not.toHaveBeenCalled()
    expect(api.batchUpdateDevices).not.toHaveBeenCalled()
    expect(api.createLinks).not.toHaveBeenCalled()
    expect(api.updateLink).not.toHaveBeenCalled()
    expect(api.deleteLink).not.toHaveBeenCalled()
  })

  it('keeps repeated previews out of the store, API and real History, then commits one undoable batch', async () => {
    const fixture = await setup()
    const { graph, panel, state } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { spacingMode: 'pitch', horizontalValue: 300, includeLabelBounds: false, preventOverlap: false, anchor: 'center' })
    const original = graphPositions(graph)
    const originalStore = storePositions(fixture)
    vi.useFakeTimers()
    panel.vm.$emit('previewStart', 'h')
    for (const value of [380, 340, 300]) {
      panel.vm.$emit('preview', 'h', value)
      await nextTick()
      expect(deviceNode(graph, 'd1').getPosition()).toEqual({ x: 260 - value / 2, y: 20 })
      expect(deviceNode(graph, 'd2').getPosition()).toEqual({ x: 260 + value / 2, y: 20 })
      expect(storePositions(fixture)).toEqual(originalStore)
      expect(graph.canUndo()).toBe(false)
      await vi.advanceTimersByTimeAsync(700)
      expect(api.patchPositions).not.toHaveBeenCalled()
    }
    panel.vm.$emit('previewEnd', true)
    await state.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd1', on_canvas: true, canvas_x: 110, canvas_y: 20 },
      { id: 'd2', on_canvas: true, canvas_x: 410, canvas_y: 20 }
    ])
    expect(graph.canUndo()).toBe(true)
    expect(graph.canRedo()).toBe(false)
    pressKey('z', { ctrlKey: true })
    expect(graphPositions(graph)).toEqual(original)
    expect(storePositions(fixture)).toEqual(originalStore)
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(true)
    await state.flushPositionsNow()
    pressKey('y', { ctrlKey: true })
    expect(graphPositions(graph)).toEqual([{ id: 'd1', x: 110, y: 20 }, { id: 'd2', x: 410, y: 20 }])
    expect(graph.canUndo()).toBe(true)
    expect(graph.canRedo()).toBe(false)
    await state.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledTimes(3)
  })

  it('defers both coordinate and preference saves throughout a real slider drag and saves only the final value', async () => {
    const fixture = await setup(undefined, {
      arrangePrefs: { includeLabelBounds: false, preventOverlap: false, anchor: 'center' }
    })
    const { graph, panel, state } = fixture
    await select(fixture, ['d1', 'd2'])
    state.arrangePopoverVisible = true
    await flushPromises()
    const slider = panel.findComponent(NSlider)
    expect(slider.exists()).toBe(true)
    vi.spyOn(slider.get('.n-slider-handles').element, 'getBoundingClientRect').mockReturnValue({
      x: 0, y: 0, left: 0, top: 0, right: 400, bottom: 10, width: 400, height: 10, toJSON: () => ({})
    })
    const originalStore = storePositions(fixture)
    vi.useFakeTimers()
    await vi.advanceTimersByTimeAsync(350)
    vi.mocked(api.saveCanvasPrefs).mockClear()
    await slider.trigger('mousedown', { button: 0, clientX: 20 })
    for (const clientX of [24, 32, 40]) {
      document.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX }))
      await nextTick()
      await vi.advanceTimersByTimeAsync(700)
      expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
      expect(api.patchPositions).not.toHaveBeenCalled()
      expect(storePositions(fixture)).toEqual(originalStore)
      expect(graph.canUndo()).toBe(false)
    }
    const finalPrefs = { ...panel.props('modelValue') }
    expect(finalPrefs.horizontalValue).not.toBe(192)
    expect(panel.emitted('previewStart')).toEqual([['h']])
    document.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, clientX: 40 }))
    await nextTick()
    await state.flushPositionsNow()
    await vi.advanceTimersByTimeAsync(350)
    expect(panel.emitted('previewEnd')).toEqual([[true]])
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.saveCanvasPrefs).toHaveBeenCalledExactlyOnceWith('A', expect.objectContaining({ arrangePrefs: finalPrefs }))
    expect(graph.canUndo()).toBe(true)
    pressKey('z', { ctrlKey: true })
    expect(storePositions(fixture)).toEqual(originalStore)
    expect(graph.canUndo()).toBe(false)
  })

  it.each(['previewEnd', 'Escape'] as const)('restores the exact snapshot on %s cancellation with no position save or undo entry', async (cancel) => {
    const fixture = await setup([makeDevice('d1', 10.25, 20.75), makeDevice('d2', 510.5, 80.125)])
    const { graph, panel, state } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { includeLabelBounds: false, preventOverlap: false, anchor: 'center' })
    const original = graphPositions(graph)
    const originalStore = storePositions(fixture)
    panel.vm.$emit('previewStart', 'h')
    panel.vm.$emit('preview', 'h', 289.5)
    expect(graphPositions(graph)).not.toEqual(original)
    if (cancel === 'previewEnd') panel.vm.$emit('previewEnd', false)
    else pressKey('Escape')
    await state.flushPositionsNow()
    expect(graphPositions(graph)).toEqual(original)
    expect(storePositions(fixture)).toEqual(originalStore)
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(false)
    expect(api.patchPositions).not.toHaveBeenCalled()
  })

  it.each(['selection', 'filter', 'view'] as const)('cancels a preview when its %s context changes and ignores late commit', async (context) => {
    const fixture = await setup()
    const { graph, panel, state, store } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { includeLabelBounds: false, preventOverlap: false })
    const originalStore = storePositions(fixture)
    panel.vm.$emit('previewStart', 'h')
    panel.vm.$emit('preview', 'h', 300)
    expect(deviceNode(graph, 'd2').getPosition().x).toBe(310)
    if (context === 'selection') store.selectedDeviceIds = ['d1']
    if (context === 'filter') state.prefs.filter.pinnedHiddenIds = ['d2']
    if (context === 'view') store.activeCanvasLayoutId = 'another-view'
    await flushPromises()
    panel.vm.$emit('previewEnd', true)
    await state.flushPositionsNow()
    expect(storePositions(fixture)).toEqual(originalStore)
    expect(deviceNode(graph, 'd1').getPosition()).toEqual({ x: 10, y: 20 })
    if (context !== 'filter') expect(deviceNode(graph, 'd2').getPosition()).toEqual({ x: 510, y: 80 })
    expect(graph.canUndo()).toBe(false)
    expect(api.patchPositions).not.toHaveBeenCalled()
  })

  it('requires three visible selected devices for a matrix and applies a two-column grid as one undo', async () => {
    const fixture = await setup([makeDevice('d1', 10, 20), makeDevice('d2', 700, 80), makeDevice('d3', 1000, 140)])
    const { graph, panel, state } = fixture
    await setArrangePrefs(fixture, { horizontalValue: 300, verticalValue: 200, gridColumns: 2, gridLastRowAlign: 'left', gridOrderBy: 'hostname_natural', includeLabelBounds: false, preventOverlap: false })
    await select(fixture, ['d1', 'd2'])
    panel.vm.$emit('grid')
    await state.flushPositionsNow()
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(graph.canUndo()).toBe(false)
    await select(fixture, ['d1', 'd2', 'd3'])
    expect(panel.props('selectedCount')).toBe(3)
    const original = graphPositions(graph, ['d1', 'd2', 'd3'])
    panel.vm.$emit('grid')
    await state.flushPositionsNow()
    expect(graphPositions(graph, ['d1', 'd2', 'd3'])).toEqual([
      { id: 'd1', x: 10, y: 20 }, { id: 'd2', x: 310, y: 20 }, { id: 'd3', x: 10, y: 220 }
    ])
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd2', on_canvas: true, canvas_x: 310, canvas_y: 20 },
      { id: 'd3', on_canvas: true, canvas_x: 10, canvas_y: 220 }
    ])
    pressKey('z', { ctrlKey: true })
    expect(graphPositions(graph, ['d1', 'd2', 'd3'])).toEqual(original)
    expect(graph.canUndo()).toBe(false)
  })

  it('samples only an exact two-device selection without moving or saving any node', async () => {
    const fixture = await setup([makeDevice('d1', 10, 20), makeDevice('d2', 510.5, 80), makeDevice('d3', 1000, 140)])
    const { graph, panel, state } = fixture
    await setArrangePrefs(fixture, { spacingMode: 'gap', includeLabelBounds: false, horizontalValue: 17.5 })
    const original = graphPositions(graph, ['d1', 'd2', 'd3'])
    await select(fixture, ['d1', 'd2', 'd3'])
    panel.vm.$emit('sample', 'h')
    await nextTick()
    expect(panel.props('modelValue').horizontalValue).toBe(17.5)
    await select(fixture, ['d1', 'd2'])
    panel.vm.$emit('sample', 'h')
    await nextTick()
    expect(panel.props('modelValue').horizontalValue).toBeCloseTo(500.5 - deviceNode(graph, 'd1').getSize().width)
    expect(graphPositions(graph, ['d1', 'd2', 'd3'])).toEqual(original)
    expect(graph.canUndo()).toBe(false)
    await state.flushPositionsNow()
    expect(api.patchPositions).not.toHaveBeenCalled()
  })

  it('nudges selected visible devices 1px or Shift+16px and queues the resulting coordinates', async () => {
    const fixture = await setup()
    const { graph, state } = fixture
    await select(fixture, ['d1'])
    expect(pressKey('ArrowRight').defaultPrevented).toBe(true)
    expect(deviceNode(graph, 'd1').getPosition()).toEqual({ x: 11, y: 20 })
    expect(pressKey('ArrowDown', { shiftKey: true }).defaultPrevented).toBe(true)
    expect(deviceNode(graph, 'd1').getPosition()).toEqual({ x: 11, y: 36 })
    expect(deviceNode(graph, 'd2').getPosition()).toEqual({ x: 510, y: 80 })
    await state.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd1', on_canvas: true, canvas_x: 11, canvas_y: 36 }
    ])
  })

  it.each(['input', 'textarea', 'select', 'contenteditable', 'dialog', 'modal'] as const)('does not nudge while a %s owns the keyboard', async (kind) => {
    const fixture = await setup()
    const { graph, canvas, state } = fixture
    await select(fixture, ['d1', 'd2'])
    const original = graphPositions(graph)
    const element = document.createElement(['input', 'textarea', 'select'].includes(kind) ? kind : 'div')
    if (kind === 'contenteditable') element.setAttribute('contenteditable', 'true')
    if (kind === 'dialog') element.setAttribute('role', 'dialog')
    if (kind === 'modal') state.batchTagModalVisible = true
    canvas.element.appendChild(element)
    element.focus()
    pressKey('ArrowRight', { shiftKey: true }, element)
    await state.flushPositionsNow()
    expect(graphPositions(graph)).toEqual(original)
    expect(graph.canUndo()).toBe(false)
    expect(api.patchPositions).not.toHaveBeenCalled()
    element.remove()
    if (kind === 'modal') state.batchTagModalVisible = false
  })

  it('cancels an old project preview before a replacement project reuses the same device IDs', async () => {
    const fixture = await setup()
    const { panel, state, store } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { includeLabelBounds: false, preventOverlap: false })
    panel.vm.$emit('previewStart', 'h')
    panel.vm.$emit('preview', 'h', 300)
    showProject('B', [makeDevice('d1', 121.25, 220.75), makeDevice('d2', 721.5, 280.125)])
    await flushPromises()
    const newGraph = graphs.at(-1)!
    panel.vm.$emit('previewEnd', true)
    await state.flushPositionsNow()
    expect(store.currentProject?.id).toBe('B')
    expect(graphPositions(newGraph)).toEqual([{ id: 'd1', x: 121.25, y: 220.75 }, { id: 'd2', x: 721.5, y: 280.125 }])
    expect(storePositions(fixture)).toEqual([
      { id: 'd1', x: 121.25, y: 220.75, onCanvas: true }, { id: 'd2', x: 721.5, y: 280.125, onCanvas: true }
    ])
    expect(newGraph.canUndo()).toBe(false)
    expect(api.patchPositions).not.toHaveBeenCalled()
  })

  it('rebuilds room frames after rigid member translation and saves only visible on-canvas members', async () => {
    const ids = ['d1', 'd2', 'd3', 'd4']
    const fixture = await setup([
      makeDevice('d1', 100, 100, { region: 'R', room: 'A' }),
      makeDevice('d2', 280, 180, { region: 'R', room: 'A' }),
      makeDevice('d3', 1000, 300, { region: 'R', room: 'B' }),
      makeDevice('d4', 1180, 380, { region: 'R', room: 'B' }),
      makeDevice('hidden', 2010.25, 2030.75, { region: 'R', room: 'B' }),
      makeDevice('off', 3010.25, 3030.75, { region: 'R', room: 'B', on_canvas: false })
    ], { showRoomFrames: true, frameGroupMode: 'room', filter: { pinnedHiddenIds: ['hidden'] } })
    const { graph, panel, state } = fixture
    const frames = () => graph.getNodes().filter((node) => node.getData()?.frameKind === 'room').sort((a, b) => a.getPosition().x - b.getPosition().x)
    expect(frames()).toHaveLength(2)
    expect(panel.props('frameCount')).toBe(2)
    await setArrangePrefs(fixture, { roomGapX: 67.5, includeLabelBounds: false })
    const original = graphPositions(graph, ids)
    const protectedPositions = storePositions(fixture).slice(4)
    panel.vm.$emit('frames', 'h')
    await state.flushPositionsNow()
    const moved = graphPositions(graph, ids)
    expect(moved).not.toEqual(original)
    for (const [first, second] of [[0, 1], [2, 3]] as const) {
      expect(moved[second]!.x - moved[first]!.x).toBe(original[second]!.x - original[first]!.x)
      expect(moved[second]!.y - moved[first]!.y).toBe(original[second]!.y - original[first]!.y)
    }
    const [left, right] = frames()
    expect(right!.getPosition().x - left!.getPosition().x - left!.getSize().width).toBeCloseTo(67.5)
    expect(right!.getPosition().y).toBe(left!.getPosition().y)
    expect(storePositions(fixture).slice(4)).toEqual(protectedPositions)
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(vi.mocked(api.patchPositions).mock.calls[0]![1].map((patch) => patch.id).sort()).toEqual(['d3', 'd4'])
    expect(graph.canUndo()).toBe(true)
    pressKey('z', { ctrlKey: true })
    expect(graphPositions(graph, ids)).toEqual(original)
    expect(graph.canUndo()).toBe(false)
    expect(frames()).toHaveLength(2)
  })

  it('F09 keeps toolbar room targets independent of dismissed or still-open region menus', async () => {
    const ids = ['d1', 'd2', 'd3', 'd4']
    const fixture = await setup([
      makeDevice('d1', 100, 100, { region: 'R', room: 'A' }),
      makeDevice('d2', 280, 180, { region: 'R', room: 'A' }),
      makeDevice('d3', 1000, 300, { region: 'R', room: 'B' }),
      makeDevice('d4', 1180, 380, { region: 'R', room: 'B' })
    ], { showRoomFrames: true, frameGroupMode: 'region_room' })
    const { graph, panel, state } = fixture
    await setArrangePrefs(fixture, { roomGapX: 67.5, includeLabelBounds: false })
    const original = graphPositions(graph, ids)
    expect(panel.props('frameCount')).toBe(2)

    for (const dismiss of [true, false]) {
      const region = graph.getNodes().find((node) => node.getData()?.frameKind === 'region')!
      state.openContextMenuAt(100, 100, 'frame', region.id)
      if (dismiss) state.closeContextMenu()
      expect(state.ctxMenu.visible).toBe(!dismiss)
      panel.vm.$emit('frames', 'h')
      await state.flushPositionsNow()

      expect(graphPositions(graph, ids)).not.toEqual(original)
      const [left, right] = graph.getNodes().filter((node) => node.getData()?.frameKind === 'room')
        .sort((a, b) => a.getPosition().x - b.getPosition().x)
      expect(right!.getPosition().x - left!.getPosition().x - left!.getSize().width).toBeCloseTo(67.5)
      expect(right!.getPosition().y).toBe(left!.getPosition().y)
      state.closeContextMenu()
      pressKey('z', { ctrlKey: true })
      await state.flushPositionsNow()
      expect(graphPositions(graph, ids)).toEqual(original)
    }
  })

  it('F09 preserves explicit region and room context targets even when the menu closes before the action', async () => {
    const ids = ['d1', 'd2', 'd3', 'd4']
    const fixture = await setup([
      makeDevice('d1', 100, 100, { region: 'West', room: 'A' }),
      makeDevice('d2', 600, 250, { region: 'West', room: 'B' }),
      makeDevice('d3', 1800, 450, { region: 'East', room: 'C' }),
      makeDevice('d4', 2300, 650, { region: 'East', room: 'D' })
    ], { showRoomFrames: true, frameGroupMode: 'region_room' })
    const { graph, canvas, panel, state } = fixture
    await setArrangePrefs(fixture, { roomGapX: 67.5, includeLabelBounds: false })
    const original = graphPositions(graph, ids)
    expect(panel.props('frameCount')).toBe(4)

    for (const kind of ['region', 'room'] as const) {
      const frame = graph.getNodes().find((node) => node.getData()?.frameKind === kind)!
      state.openContextMenuAt(100, 100, 'frame', frame.id)
      await nextTick()
      const action = canvas.findAll('button.ctx-item').find((button) => button.text() === '与其他同级框顶对齐并水平定距')!
      expect(action.exists()).toBe(true)
      // A close event may run before the queued action; its explicit frame kind must survive.
      state.closeContextMenu()
      await action.trigger('click')
      await state.flushPositionsNow()
      expect(state.ctxMenu.visible).toBe(false)
      const moved = graphPositions(graph, ids)
      expect(moved).not.toEqual(original)
      const frames = graph.getNodes().filter((node) => node.getData()?.frameKind === kind)
        .sort((a, b) => a.getPosition().x - b.getPosition().x)
      expect(frames).toHaveLength(kind === 'region' ? 2 : 4)
      for (let i = 1; i < frames.length; i++) {
        expect(frames[i]!.getPosition().x - frames[i - 1]!.getPosition().x - frames[i - 1]!.getSize().width).toBeCloseTo(67.5)
        expect(frames[i]!.getPosition().y).toBe(frames[0]!.getPosition().y)
      }
      if (kind === 'region') {
        for (const [first, second] of [[0, 1], [2, 3]] as const) {
          expect(moved[second]!.x - moved[first]!.x).toBe(original[second]!.x - original[first]!.x)
          expect(moved[second]!.y - moved[first]!.y).toBe(original[second]!.y - original[first]!.y)
        }
      }
      pressKey('z', { ctrlKey: true })
      await state.flushPositionsNow()
      expect(graphPositions(graph, ids)).toEqual(original)
    }
  })

  it('aligns matching tier baselines across horizontally adjacent rooms while preserving X and roomless devices', async () => {
    const ids = ['d1', 'd2', 'd3', 'd4', 'roomless']
    const fixture = await setup([
      makeDevice('d1', 100, 100, { region: 'R', room: 'A', tier: '核心' }),
      makeDevice('d2', 100, 330, { region: 'R', room: 'A', tier: '接入' }),
      makeDevice('d3', 1000, 140, { region: 'R', room: 'B', tier: '核心' }),
      makeDevice('d4', 1000, 390, { region: 'R', room: 'B', tier: '接入' }),
      makeDevice('roomless', 2000, 85, { tier: '核心' }),
      makeDevice('hidden', 1000, 60, { region: 'R', room: 'B', tier: '核心' })
    ], { showRoomFrames: true, frameGroupMode: 'room', filter: { pinnedHiddenIds: ['hidden'] } })
    const { graph, panel, state } = fixture
    expect(panel.props('canAlignBaselines')).toBe(true)
    await setArrangePrefs(fixture, { spacingMode: 'gap', verticalValue: 23.5, includeLabelBounds: false })
    const original = graphPositions(graph, ids)
    const hidden = storePositions(fixture).at(-1)
    panel.vm.$emit('baselines')
    await state.flushPositionsNow()
    const after = graphPositions(graph, ids)
    expect(after).not.toEqual(original)
    expect(after.map((position) => position.x)).toEqual(original.map((position) => position.x))
    const centerY = (id: string) => deviceNode(graph, id).getPosition().y + deviceNode(graph, id).getSize().height / 2
    expect(centerY('d1')).toBe(centerY('d3'))
    expect(centerY('d2')).toBe(centerY('d4'))
    expect(centerY('d2') - centerY('d1')).toBeGreaterThanOrEqual(deviceNode(graph, 'd1').getSize().height + 23.5)
    expect(after.at(-1)).toEqual(original.at(-1))
    expect(storePositions(fixture).at(-1)).toEqual(hidden)
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(vi.mocked(api.patchPositions).mock.calls[0]![1].map((patch) => patch.id).sort()).toEqual(['d3', 'd4'])
    pressKey('z', { ctrlKey: true })
    expect(graphPositions(graph, ids)).toEqual(original)
    expect(graph.canUndo()).toBe(false)
  })

  it('preserves actual physical links and graph endpoints through arrangement, undo and redo', async () => {
    const links = [makeLink('link-1', 'd1', 'd2')]
    const fixture = await setup(undefined, {}, links)
    const { graph, panel, state, store } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { horizontalValue: 300, includeLabelBounds: false, preventOverlap: false })
    const beforeLinks = JSON.parse(JSON.stringify(store.links))
    const edgeEndpoints = () => graph.getEdges().map((edge) => ({ id: edge.id, src: edge.getSourceCellId(), dst: edge.getTargetCellId() }))
    const beforeEdges = edgeEndpoints()
    expect(beforeEdges).toHaveLength(1)
    expect(beforeEdges[0]).toMatchObject({ src: 'd1', dst: 'd2' })
    panel.vm.$emit('arrange', 'h')
    await state.flushPositionsNow()
    pressKey('z', { ctrlKey: true })
    await state.flushPositionsNow()
    pressKey('y', { ctrlKey: true })
    await state.flushPositionsNow()
    expect(store.links).toEqual(beforeLinks)
    expect(edgeEndpoints()).toEqual(beforeEdges)
    expect(store.devices.every((device) => device.on_canvas)).toBe(true)
    expect(api.createLinks).not.toHaveBeenCalled()
    expect(api.updateLink).not.toHaveBeenCalled()
    expect(api.deleteLink).not.toHaveBeenCalled()
    expect(api.updateDevice).not.toHaveBeenCalled()
    expect(api.batchUpdateDevices).not.toHaveBeenCalled()
  })

  it('keeps a delayed arrangement save scoped to its original project after the project switches', async () => {
    const fixture = await setup()
    const { graph, panel, state, store } = fixture
    await select(fixture, ['d1', 'd2'])
    await setArrangePrefs(fixture, { horizontalValue: 300, includeLabelBounds: false, preventOverlap: false })
    const pending = deferred<{ updated: number }>()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => pending.promise)
    panel.vm.$emit('arrange', 'h')
    expect(deviceNode(graph, 'd2').getPosition().x).toBe(310)
    const saving = state.flushPositionsNow()
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledExactlyOnceWith('A', [
      { id: 'd2', on_canvas: true, canvas_x: 310, canvas_y: 20 }
    ])
    showProject('B', [makeDevice('d1', 120, 220), makeDevice('d2', 720, 280)])
    await flushPromises()
    pending.resolve({ updated: 1 })
    await saving
    await flushPromises()
    expect(store.currentProject?.id).toBe('B')
    expect(graphPositions(graphs.at(-1)!)).toEqual([{ id: 'd1', x: 120, y: 220 }, { id: 'd2', x: 720, y: 280 }])
    expect(store.devices.find((device) => device.id === 'd2')).toMatchObject({ canvas_x: 720, canvas_y: 280 })
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
  })

  it('orders selected devices by common MGMT uplink port in filtered view (respecting linkTags) and supports undo', async () => {
    const devices = [
      makeDevice('mgmt', 400, 0, { hostname: 'FB317-CMS-S5732-MGMT-A', role: '带外管理交换机', tier: '接入', tags: ['MGMT-A'] }),
      makeDevice('biz', 400, 40, { hostname: 'FB317-RDN-Access-1', role: '接入交换机', tier: '接入', tags: ['MGMT-A'] }),
      makeDevice('d_p10', 100, 200, { hostname: 'SPS-A', role: '串口服务器', tier: '服务器', tags: ['MGMT-A'] }),
      makeDevice('d_p2', 300, 200, { hostname: 'SPS-B', role: '串口服务器', tier: '服务器', tags: ['MGMT-A'] }),
      makeDevice('d_p1', 500, 200, { hostname: 'Core-A', role: '核心交换机', tier: '核心', tags: ['MGMT-A'] })
    ]
    const links = [
      makeLink('m1', 'mgmt', 'd_p1', { src_port_name: 'GE1/0/1', dst_port_name: 'ETH', link_usage: 'mgmt', tags: ['MGMT'] }),
      makeLink('m2', 'mgmt', 'd_p2', { src_port_name: 'GE1/0/2', dst_port_name: 'meth', link_usage: 'mgmt', tags: ['MGMT'] }),
      makeLink('m10', 'mgmt', 'd_p10', { src_port_name: 'GE1/0/10', dst_port_name: 'meth', link_usage: 'mgmt', tags: ['MGMT'] }),
      // Filtered-out business links should NOT affect candidate detection in MGMT-A view
      makeLink('b1', 'biz', 'd_p1', { src_port_name: 'GE1/0/3', dst_port_name: 'p1', link_usage: 'normal', tags: [] }),
      makeLink('b2', 'biz', 'd_p2', { src_port_name: 'GE1/0/2', dst_port_name: 'p1', link_usage: 'normal', tags: [] }),
      makeLink('b3', 'biz', 'd_p10', { src_port_name: 'GE1/0/1', dst_port_name: 'p1', link_usage: 'normal', tags: [] })
    ]
    const fixture = await setup(devices, {
      filter: {
        enabled: true, tagMode: 'all', tags: ['MGMT-A'], includeUntagged: false,
        linkTags: ['MGMT'], linkTagMode: 'any',
        regions: [], rooms: [], tiers: [], categories: [], formFactors: [], statuses: [], roles: [],
        keyword: '', pinnedVisibleIds: [], pinnedHiddenIds: []
      }
    }, links)
    const { graph, panel, state } = fixture
    await select(fixture, ['d_p10', 'd_p2', 'd_p1'])
    const uplinkCandidates = panel.props('uplinkCandidates') ?? []
    expect(uplinkCandidates).toHaveLength(1)
    expect(uplinkCandidates[0]!.deviceId).toBe('mgmt')
    await setArrangePrefs(fixture, { gridColumns: 3, gridOrderBy: 'hostname_natural', gridOrderByUplinkPort: true, horizontalValue: 220, includeLabelBounds: false, preventOverlap: false })
    panel.vm.$emit('grid')
    await state.flushPositionsNow()
    const order = ['d_p10', 'd_p2', 'd_p1'].sort((a, b) => deviceNode(graph, a).getPosition().x - deviceNode(graph, b).getPosition().x)
    expect(order).toEqual(['d_p1', 'd_p2', 'd_p10'])
    pressKey('z', { ctrlKey: true })
    await state.flushPositionsNow()
    expect(deviceNode(graph, 'd_p10').getPosition().x).toBe(100)
  })

  it('supports switching between multiple visible common upstreams', async () => {
    const devices = [
      makeDevice('mgmt', 400, 0, { hostname: 'MGMT-SW', role: '带外管理交换机', tier: '接入' }),
      makeDevice('biz', 400, 20, { hostname: 'BIZ-SW', role: '接入交换机', tier: '接入' }),
      makeDevice('s1', 100, 200, { hostname: 'SPS-1' }),
      makeDevice('s2', 300, 200, { hostname: 'SPS-2' }),
      makeDevice('s3', 500, 200, { hostname: 'SPS-3' })
    ]
    const links = [
      makeLink('m1', 'mgmt', 's3', { src_port_name: 'GE1/0/1', link_usage: 'mgmt' }),
      makeLink('m2', 'mgmt', 's2', { src_port_name: 'GE1/0/2', link_usage: 'mgmt' }),
      makeLink('m3', 'mgmt', 's1', { src_port_name: 'GE1/0/3', link_usage: 'mgmt' }),
      makeLink('b1', 'biz', 's1', { src_port_name: 'GE1/0/1', link_usage: 'normal' }),
      makeLink('b2', 'biz', 's2', { src_port_name: 'GE1/0/2', link_usage: 'normal' }),
      makeLink('b3', 'biz', 's3', { src_port_name: 'GE1/0/3', link_usage: 'normal' })
    ]
    const fixture = await setup(devices, {}, links)
    const { graph, panel, state } = fixture
    await select(fixture, ['s1', 's2', 's3'])
    const candidates = panel.props('uplinkCandidates') ?? []
    expect(candidates.map((c) => c.deviceId)).toEqual(['biz', 'mgmt'])
    await setArrangePrefs(fixture, { gridColumns: 3, gridOrderByUplinkPort: true, horizontalValue: 220, includeLabelBounds: false, preventOverlap: false })
    panel.vm.$emit('grid')
    await state.flushPositionsNow()
    expect(['s1', 's2', 's3'].sort((a, b) => deviceNode(graph, a).getPosition().x - deviceNode(graph, b).getPosition().x)).toEqual(['s1', 's2', 's3'])

    panel.vm.$emit('update:selectedUplinkId', 'mgmt')
    await nextTick()
    panel.vm.$emit('grid')
    await state.flushPositionsNow()
    expect(['s1', 's2', 's3'].sort((a, b) => deviceNode(graph, a).getPosition().x - deviceNode(graph, b).getPosition().x)).toEqual(['s3', 's2', 's1'])
  })
})
