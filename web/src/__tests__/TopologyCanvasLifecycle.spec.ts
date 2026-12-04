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
    handlers: Record<string, Function[]> = {}
    resize = vi.fn()
    use = vi.fn()
    dispose = vi.fn()
    clearCells = vi.fn()
    resetCells = vi.fn()
    batchUpdate = vi.fn((_name: string, fn: Function) => fn())
    addNode = vi.fn(() => ({ id: 'n1', getData: () => ({}), setAttrs: vi.fn(), attr: vi.fn() }))
    addEdge = vi.fn()
    getNodes = vi.fn(() => [
      {
        id: 'dev_1',
        isNode: () => true,
        getData: () => ({ deviceId: 'dev_1' }),
        getPosition: () => ({ x: 300, y: 400 }),
        getBBox: () => ({ x: 300, y: 400, width: 160, height: 74, center: { x: 380, y: 437 } }),
        attr: vi.fn(),
        position: vi.fn(),
        setData: vi.fn()
      }
    ])
    getEdges = vi.fn(() => [])
    getCellById = vi.fn((id: string) =>
      id === 'dev_1'
        ? {
            id: 'dev_1',
            isNode: () => true,
            getData: () => ({ deviceId: 'dev_1' }),
            getPosition: () => ({ x: 300, y: 400 }),
            getBBox: () => ({ x: 300, y: 400, width: 160, height: 74, center: { x: 380, y: 437 } }),
            attr: vi.fn(),
            position: vi.fn()
          }
        : null
    )
    resetSelection = vi.fn()
    canUndo = vi.fn(() => true)
    canRedo = vi.fn(() => false)
    undo = vi.fn()
    redo = vi.fn()
    translate = vi.fn(() => ({ tx: 0, ty: 0 }))
    zoom = vi.fn(() => 1)
    zoomToFit = vi.fn()
    clientToLocal = vi.fn(({ x, y }: { x: number; y: number }) => ({ x, y }))
    localToGraph = vi.fn((x: number, y: number) => ({ x, y }))
    centerPoint = vi.fn()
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
    constructor(_opts: any) {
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

  function mountCanvas(initialActive = true) {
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
    const wrapper = mount(Wrapper)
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
})
