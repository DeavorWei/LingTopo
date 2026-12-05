import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectDevice } from '@/types/models'

const mockGraphInstances: any[] = []
const mockResizeCallbacks: ResizeObserverCallback[] = []

vi.mock('@antv/x6', () => {
  class MockGraph {
    opts: any
    handlers: Record<string, Function[]> = {}
    nodesById = new Map<string, any>()
    resize = vi.fn()
    use = vi.fn()
    dispose = vi.fn()
    clearCells = vi.fn()
    resetCells = vi.fn(() => {
      this.nodesById.clear()
    })
    batchUpdate = vi.fn((_name: string, fn: Function) => fn())
    addNode = vi.fn((cfg: any) => {
      const node = {
        id: cfg?.id || 'n1',
        isNode: () => true,
        getData: () => cfg?.data || {},
        getPosition: () => ({ x: cfg?.x ?? 0, y: cfg?.y ?? 0 }),
        getSize: () => ({ width: cfg?.width ?? 68, height: cfg?.height ?? 50 }),
        getBBox: () => {
          const x = cfg?.x ?? 0
          const y = cfg?.y ?? 0
          const width = cfg?.width ?? 68
          const height = cfg?.height ?? 50
          return { x, y, width, height, center: { x: x + width / 2, y: y + height / 2 } }
        },
        attr: vi.fn(),
        position: vi.fn(),
        setData: vi.fn(),
        getPorts: vi.fn(() => []),
        portProp: vi.fn()
      }
      this.nodesById.set(node.id, node)
      return node
    })
    removeNode = vi.fn((cell: any) => {
      const id = typeof cell === 'string' ? cell : cell?.id
      if (id) this.nodesById.delete(id)
    })
    addEdge = vi.fn()
    getNodes = vi.fn(() => Array.from(this.nodesById.values()))
    getEdges = vi.fn(() => [])
    getConnectedEdges = vi.fn(() => [])
    getCellById = vi.fn((id: string) => this.nodesById.get(id) || null)
    enablePanning = vi.fn()
    disablePanning = vi.fn()
    enableRubberband = vi.fn()
    disableRubberband = vi.fn()
    enableSelection = vi.fn()
    disableSelection = vi.fn()
    cleanSelection = vi.fn()
    select = vi.fn()
    resetSelection = vi.fn()
    cleanHistory = vi.fn()
    canUndo = vi.fn(() => true)
    canRedo = vi.fn(() => false)
    undo = vi.fn()
    redo = vi.fn()
    translate = vi.fn(() => ({ tx: 0, ty: 0 }))
    zoom = vi.fn(() => 1)
    zoomTo = vi.fn()
    zoomToFit = vi.fn()
    clientToLocal = vi.fn(({ x, y }: { x: number; y: number }) => ({ x, y }))
    localToGraph = vi.fn((x: number, y: number) => ({ x, y }))
    centerPoint = vi.fn()
    centerCell = vi.fn()
    drawBackground = vi.fn()
    drawGrid = vi.fn()
    showGrid = vi.fn()
    hideGrid = vi.fn()
    on = vi.fn((evt: string, fn: Function) => {
      if (!this.handlers[evt]) this.handlers[evt] = []
      this.handlers[evt].push(fn)
    })
    emitMock(evt: string, payload: any) {
      for (const fn of this.handlers[evt] || []) fn(payload)
    }
    constructor(opts: any) {
      this.opts = opts
      mockGraphInstances.push(this)
    }
  }
  return { Graph: MockGraph }
})

vi.mock('@antv/x6-plugin-export', () => ({ Export: class {} }))
vi.mock('@antv/x6-plugin-snapline', () => ({ Snapline: class {} }))
vi.mock('@antv/x6-plugin-history', () => ({ History: class {} }))
vi.mock('@antv/x6-plugin-selection', () => ({ Selection: class {} }))

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 1 }),
    saveCanvasViewport: vi.fn().mockResolvedValue({ saved: true }),
    listDeviceInterfaces: vi.fn().mockResolvedValue([])
  }
}))

function makeDevice(id: string, hostname: string, x = 120, y = 120): ProjectDevice {
  return {
    id,
    hostname,
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6881',
    role: '核心交换机',
    tier: '核心',
    status: 'new',
    serial_no: '',
    region: '',
    room: '',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    power_w: 100,
    weight_kg: 5,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: true,
    canvas_x: x,
    canvas_y: y,
    canvas_color: '',
    remark: '',
    total_ports: 48,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: ''
  }
}

describe('TopologyCanvas.vue keep-alive & lifecycle guards', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    mockGraphInstances.length = 0
    mockResizeCallbacks.length = 0

    vi.stubGlobal(
      'ResizeObserver',
      class {
        cb: ResizeObserverCallback
        constructor(cb: ResizeObserverCallback) {
          this.cb = cb
          mockResizeCallbacks.push(cb)
        }
        observe() {}
        disconnect() {}
        unobserve() {}
      }
    )
  })

  function mountCanvas(initialActive = true, attachToBody = false) {
    const active = ref(initialActive)
    const canvasRef = ref<any>(null)
    const Wrapper = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () =>
              h(NDialogProvider, null, {
                default: () =>
                  h(NNotificationProvider, null, {
                    default: () => h(TopologyCanvas, { ref: canvasRef, active: active.value })
                  })
              })
          })
      }
    })
    const wrapper = mount(Wrapper, attachToBody ? { attachTo: document.body } : undefined)
    return { wrapper, active, canvasRef }
  }

  it('isolates keyboard shortcuts, blocks zero-size ResizeObserver, flushes positions, and defers sync when inactive', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_canvas',
      name: 'Canvas Proj',
      db_filename: 'canvas.ltopo',
      project_code: 'C01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.devices = [makeDevice('dev_1', 'SW-01', 100, 120)]
    store.selectedDeviceIds = ['dev_1']
    store.selectedDeviceId = 'dev_1'

    const { wrapper, active, canvasRef } = mountCanvas(true)
    await flushPromises()
    expect(mockGraphInstances.length).toBe(1)
    const graph = mockGraphInstances[0]

    // Set non-zero clientWidth/clientHeight on the stage div
    const stageEl = wrapper.find('.x6-stage').element as HTMLElement
    Object.defineProperty(stageEl, 'clientWidth', { configurable: true, value: 1000 })
    Object.defineProperty(stageEl, 'clientHeight', { configurable: true, value: 600 })

    // Simulate node move (queues pendingPositions with 300ms debounce)
    const mockNode = {
      id: 'dev_1',
      getData: () => ({ deviceId: 'dev_1' }),
      getPosition: () => ({ x: 355, y: 266 })
    }
    graph.emitMock('node:moved', { node: mockNode })

    // Switch active: true -> false: must immediately flush pendingPositions!
    active.value = false
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.patchPositions).toHaveBeenCalledWith('proj_canvas', [
      { id: 'dev_1', on_canvas: true, canvas_x: 355, canvas_y: 266 }
    ])

    // While inactive: Ctrl+Z, Ctrl+A, Ctrl+D, Delete on window must NOT invoke graph methods or remove/clone
    graph.undo.mockClear()
    graph.resetSelection.mockClear()
    vi.mocked(api.patchPositions).mockClear()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    await flushPromises()
    expect(graph.undo).not.toHaveBeenCalled()
    expect(graph.resetSelection).not.toHaveBeenCalled()
    expect(api.patchPositions).not.toHaveBeenCalled()

    // ResizeObserver fired while inactive OR zero-sized must NOT call graph.resize
    graph.resize.mockClear()
    for (const cb of mockResizeCallbacks) cb([], {} as any)
    expect(graph.resize).not.toHaveBeenCalled()

    // Mutate store.devices while inactive: resetCells must be deferred!
    graph.resetCells.mockClear()
    store.devices = [makeDevice('dev_1', 'SW-01', 355, 266), makeDevice('dev_2', 'SW-02', 500, 120)]
    await flushPromises()
    expect(graph.resetCells).not.toHaveBeenCalled()

    // Offscreen capture preparation syncs deferred graph & resizes to 1440x900
    canvasRef.value.prepareOffscreenCapture(1440, 900)
    expect(graph.resetCells).toHaveBeenCalledTimes(1)
    expect(graph.resize).toHaveBeenCalledWith(1440, 900)
    expect(graph.zoomToFit).toHaveBeenCalled()

    // Switch back to active: true -> false -> mutating -> true triggers deferred sync cleanly
    graph.resetCells.mockClear()
    store.devices = [makeDevice('dev_1', 'SW-01', 355, 266)]
    await flushPromises()
    expect(graph.resetCells).not.toHaveBeenCalled()

    graph.resize.mockClear()
    active.value = true
    await flushPromises()
    expect(graph.resize).toHaveBeenCalledWith(1000, 600)
    expect(graph.resetCells).toHaveBeenCalledTimes(1)

    wrapper.unmount()
  })

  it('temporarily switches box_select to hand panning while holding Space and restores on keyup or blur', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_space',
      name: 'Space Proj',
      db_filename: 'space.ltopo',
      project_code: 'S01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.devices = [makeDevice('dev_1', 'SW-01', 120, 140)]

    const { wrapper } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const canvasRoot = wrapper.find('.canvas-wrapper')

    const toolBtns = wrapper.findAll('.canvas-tool-strip .tool-btn')
    const selectBtn = toolBtns[0]
    const boxSelectBtn = toolBtns[1]

    // In select mode, Space must NOT activate temporary hand panning
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(selectBtn.classes()).toContain('active')

    // Switch to box_select mode
    await boxSelectBtn.trigger('click')
    await flushPromises()
    expect(boxSelectBtn.classes()).toContain('active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')
    expect(graph.disablePanning).toHaveBeenCalled()
    expect(graph.enableRubberband).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(true)

    // Space inside an editable input must be ignored
    const fakeInput = document.createElement('input')
    document.body.appendChild(fakeInput)
    fakeInput.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    fakeInput.remove()

    // Press Space while box_select button has focus -> activates temporary hand panning & prevents default
    graph.enablePanning.mockClear()
    graph.disableRubberband.mockClear()
    graph.disableSelection.mockClear()
    const spaceDown = new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true, cancelable: true })
    boxSelectBtn.element.dispatchEvent(spaceDown)
    await flushPromises()

    expect(spaceDown.defaultPrevented).toBe(true)
    expect(canvasRoot.classes()).toContain('space-pan-active')
    expect(canvasRoot.classes()).not.toContain('box-select-cursor')
    expect(boxSelectBtn.classes()).toContain('active')
    expect(boxSelectBtn.classes()).toContain('temp-hand')
    expect(boxSelectBtn.text()).toContain('抓手')
    expect(graph.disableRubberband).toHaveBeenCalled()
    expect(graph.disableSelection).toHaveBeenCalled()
    expect(graph.enablePanning).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(false)

    // Release Space -> restores box_select mode cleanly
    graph.disablePanning.mockClear()
    graph.enableSelection.mockClear()
    graph.enableRubberband.mockClear()
    window.dispatchEvent(new KeyboardEvent('keyup', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()

    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')
    expect(boxSelectBtn.classes()).toContain('active')
    expect(boxSelectBtn.text()).toContain('框选')
    expect(graph.disablePanning).toHaveBeenCalled()
    expect(graph.enableSelection).toHaveBeenCalled()
    expect(graph.enableRubberband).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(true)

    // Press Space again then blur window -> restores box_select mode safely
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).toContain('space-pan-active')

    window.dispatchEvent(new Event('blur'))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')

    wrapper.unmount()
  })

  it('highlights hovered devices in connect mode with halo, floating hint, and full-port warning', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_connect',
      name: 'Connect Proj',
      db_filename: 'connect.ltopo',
      project_code: 'L01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const dev1 = makeDevice('dev_1', 'CORE-SW-01', 160, 180)
    dev1.total_ports = 48
    dev1.used_ports = 8
    const dev2 = makeDevice('dev_2', 'FULL-SW-02', 420, 180)
    dev2.total_ports = 24
    dev2.used_ports = 24
    store.devices = [dev1, dev2]

    const { wrapper } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const node1 = graph.getCellById('dev_1')
    const node2 = graph.getCellById('dev_2')
    expect(node1).toBeTruthy()
    expect(node2).toBeTruthy()

    const connectBtn = wrapper.findAll('.canvas-tool-strip .tool-btn')[2]
    await connectBtn.trigger('click')
    await flushPromises()
    expect(connectBtn.classes()).toContain('active')

    // Hover dev_1 (has free ports)
    node1.attr.mockClear()
    graph.emitMock('node:mouseenter', { node: node1 })
    await flushPromises()

    expect(node1.attr).toHaveBeenCalledWith('card/stroke', '#2563eb')
    expect(node1.attr).toHaveBeenCalledWith(
      'connectHalo',
      expect.objectContaining({ opacity: 1, stroke: '#2563eb' })
    )
    const hint1 = wrapper.find('.connect-hover-hint')
    expect(hint1.exists()).toBe(true)
    expect(hint1.classes()).toContain('candidate')
    expect(hint1.text()).toContain('CORE-SW-01')
    expect(hint1.text()).toContain('空闲 40/48口')
    expect(hint1.text()).toContain('点击选源端口')

    // Leave dev_1
    node1.attr.mockClear()
    graph.emitMock('node:mouseleave', { node: node1 })
    await flushPromises()

    expect(node1.attr).toHaveBeenCalledWith('connectHalo', { opacity: 0 })
    expect(wrapper.find('.connect-hover-hint').exists()).toBe(false)

    // Hover dev_2 (all ports occupied -> full warning)
    node2.attr.mockClear()
    graph.emitMock('node:mouseenter', { node: node2 })
    await flushPromises()

    expect(node2.attr).toHaveBeenCalledWith('card/stroke', '#ef4444')
    expect(node2.attr).toHaveBeenCalledWith(
      'connectHalo',
      expect.objectContaining({ opacity: 1, stroke: '#ef4444' })
    )
    const hint2 = wrapper.find('.connect-hover-hint')
    expect(hint2.exists()).toBe(true)
    expect(hint2.classes()).toContain('full')
    expect(hint2.text()).toContain('FULL-SW-02')
    expect(hint2.text()).toContain('端口已满')

    // Exit connect mode clears hover highlight
    node2.attr.mockClear()
    await connectBtn.trigger('click')
    await flushPromises()
    expect(wrapper.find('.connect-hover-hint').exists()).toBe(false)
    expect(node2.attr).toHaveBeenCalledWith('connectHalo', { opacity: 0 })

    wrapper.unmount()
  })
})
