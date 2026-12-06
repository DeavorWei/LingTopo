import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import TopologyStudioView from '@/views/workspace/TopologyStudioView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { DeviceTemplate, ProjectDevice } from '@/types/models'

const STORAGE_KEY = 'lingtopo.topology.palette-collapsed'
const mocks = vi.hoisted(() => ({
  patchPositions: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  dialog: vi.fn(),
  canvasMounted: vi.fn(),
  canvasUnmounted: vi.fn(),
  fitView: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'palette-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({ success: mocks.success, warning: mocks.warning, error: mocks.error }),
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => ({ warning: mocks.warning, success: mocks.success })
}))
vi.mock('@/components/TopologyCanvas.vue', async () => {
  const { defineComponent, h, onMounted, onUnmounted } = await import('vue')
  return {
    default: defineComponent({
      name: 'TopologyCanvas',
      props: { active: Boolean },
      setup(_props, { expose }) {
        onMounted(mocks.canvasMounted)
        onUnmounted(mocks.canvasUnmounted)
        expose({ fitView: mocks.fitView })
        return () => h('div', { 'data-testid': 'topology-canvas' })
      }
    })
  }
})

function device(id: string, extra: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id,
    hostname: id,
    template_id: 'tpl',
    vendor: 'Vendor',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'edge-switch',
    role: '接入',
    status: 'new',
    serial_no: '',
    region: '',
    room: 'DC-A',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: false,
    canvas_x: 0,
    canvas_y: 0,
    remark: '',
    total_ports: 24,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: '',
    tags: [],
    ...extra
  }
}

function template(id: string, extra: Partial<DeviceTemplate> = {}): DeviceTemplate {
  return {
    id,
    vendor: 'Vendor',
    category: 'Switch',
    form_factor: 'fixed',
    model: id,
    display_name: id,
    u_height: 1,
    icon_type: 'switch',
    port_groups: [],
    chassis_slots: { lpu_slots: [], mpu_slots: [] },
    total_ports: 24,
    remark: '',
    is_builtin: true,
    created_at: '',
    updated_at: '',
    ...extra
  }
}

type PaletteState = {
  leftTab: 'templates' | 'pending'
  paletteSearch: string
  paletteCategory: string
  paletteFormFactor: '' | 'fixed' | 'chassis'
  pendingSearch: string
}
const mounted: Array<{ unmount: () => void }> = []
const initialWidth = Object.getOwnPropertyDescriptor(window, 'innerWidth')
let pinia: ReturnType<typeof createPinia>
function open(active = true) {
  const wrapper = shallowMount(TopologyStudioView, {
    attachTo: document.body,
    props: { active },
    global: {
      plugins: [pinia],
      renderStubDefaultSlot: true,
      // Run the mocked component's lifecycle, rather than shallowMount's automatic stub.
      stubs: { TopologyCanvas: false }
    }
  })
  mounted.push(wrapper)
  return {
    wrapper,
    state: (wrapper.vm as unknown as { $: { setupState: PaletteState } }).$.setupState,
    store: useWorkspaceStore()
  }
}
function close(wrapper: { unmount: () => void }) {
  mounted.splice(mounted.indexOf(wrapper), 1)
  wrapper.unmount()
}
type PaletteWrapper = ReturnType<typeof open>['wrapper']
function expectCollapsed(wrapper: PaletteWrapper, collapsed: boolean) {
  expect(wrapper.get('.left-palette').classes().includes('collapsed')).toBe(collapsed)
  expect(wrapper.get('.left-palette').isVisible()).toBe(true)
  // Both branches must exist: collapse hides content with v-show, preserving its DOM.
  expect(wrapper.get('.palette-expanded').isVisible()).toBe(!collapsed)
  expect(wrapper.get('.palette-rail').isVisible()).toBe(collapsed)
}
async function resize(width: number) {
  Object.defineProperty(window, 'innerWidth', { configurable: true, writable: true, value: width })
  window.dispatchEvent(new Event('resize'))
  await nextTick()
}

beforeEach(() => {
  vi.clearAllMocks()
  // happy-dom caches bound methods on each Storage instance. A fresh instance ensures
  // prototype spies observe this test instead of methods bound in an earlier test.
  vi.stubGlobal('localStorage', new Storage())
  localStorage.clear()
  Object.defineProperty(window, 'innerWidth', { configurable: true, writable: true, value: 1600 })
  pinia = createPinia()
  setActivePinia(pinia)
  const store = useWorkspaceStore()
  store.devices = [device('pending-a'), device('pending-b'), device('visible', { on_canvas: true })]
  store.templates = [
    template('edge-switch'),
    template('edge-chassis', { form_factor: 'chassis' }),
    template('core-router', { category: 'Router' })
  ]
})
afterEach(() => {
  mounted.splice(0).forEach((wrapper) => wrapper.unmount())
  vi.restoreAllMocks()
  localStorage.clear()
  vi.unstubAllGlobals()
  if (initialWidth) Object.defineProperty(window, 'innerWidth', initialWidth)
  else Reflect.deleteProperty(window, 'innerWidth')
})

describe('TopologyStudioView collapsible palette', () => {
  it('starts expanded and persists manual collapse and expand through native buttons', async () => {
    const write = vi.spyOn(Storage.prototype, 'setItem')
    const { wrapper } = open()
    expectCollapsed(wrapper, false)
    expect(write).not.toHaveBeenCalled()

    await wrapper.get('button.palette-collapse-btn').trigger('click')
    expectCollapsed(wrapper, true)
    expect(write).toHaveBeenLastCalledWith(STORAGE_KEY, 'true')
    expect(localStorage.getItem(STORAGE_KEY)).toBe('true')

    await wrapper.get('button.palette-expand-btn').trigger('click')
    expectCollapsed(wrapper, false)
    expect(write).toHaveBeenLastCalledWith(STORAGE_KEY, 'false')
    expect(localStorage.getItem(STORAGE_KEY)).toBe('false')
  })

  it('opens either tab directly from the rail and keeps the pending count and existing tabs live', async () => {
    const { wrapper, state, store } = open()
    await wrapper.get('button.palette-collapse-btn').trigger('click')
    const pending = wrapper.get('button.palette-rail-tab[data-tab="pending"]')
    expect(pending.text()).toMatch(/2/)
    store.devices[1]!.on_canvas = true
    await nextTick()
    expect(pending.text()).toMatch(/1/)

    await pending.trigger('click')
    expectCollapsed(wrapper, false)
    expect(state.leftTab).toBe('pending')
    expect(wrapper.findAll('.chassis-host').map((item) => item.text())).toEqual(['pending-a'])
    expect(wrapper.findAll('button.seg-tab')[1]!.text()).toMatch(/1/)

    await wrapper.findAll('button.seg-tab')[0]!.trigger('click')
    expect(state.leftTab).toBe('templates')
    await wrapper.findAll('button.seg-tab')[1]!.trigger('click')
    expect(state.leftTab).toBe('pending')
    await wrapper.get('button.palette-collapse-btn').trigger('click')
    await wrapper.get('button.palette-rail-tab[data-tab="templates"]').trigger('click')
    expectCollapsed(wrapper, false)
    expect(state.leftTab).toBe('templates')
    expect(wrapper.findAll('.tpl-model')).toHaveLength(3)
  })

  it('preserves search and list DOM/scroll in both tabs while mounting the canvas only once', async () => {
    const { wrapper, state } = open()
    state.paletteSearch = 'edge'
    state.paletteCategory = 'Switch'
    state.paletteFormFactor = 'fixed'
    await nextTick()
    const list = wrapper.get('.palette-expanded .tpl-list').element as HTMLElement
    const card = wrapper.get('.tpl-card').element
    list.scrollTop = 127
    expect(wrapper.findAll('.tpl-model').map((item) => item.text())).toEqual(['edge-switch'])

    await wrapper.get('button.palette-collapse-btn').trigger('click')
    expect(wrapper.get('.palette-expanded .tpl-list').element).toBe(list)
    expect(wrapper.get('.tpl-card').element).toBe(card)
    await wrapper.get('button.palette-expand-btn').trigger('click')
    expect(state.paletteSearch).toBe('edge')
    expect(state.paletteCategory).toBe('Switch')
    expect(state.paletteFormFactor).toBe('fixed')
    expect(wrapper.get('.palette-expanded .tpl-list').element).toBe(list)
    expect(list.scrollTop).toBe(127)

    await wrapper.findAll('button.seg-tab')[1]!.trigger('click')
    state.pendingSearch = 'pending-b'
    await nextTick()
    const pendingList = wrapper.get('.palette-expanded .tpl-list').element as HTMLElement
    const pendingCard = wrapper.get('.tpl-card').element
    pendingList.scrollTop = 83
    await wrapper.get('button.palette-collapse-btn').trigger('click')
    expect(wrapper.get('.tpl-card').element).toBe(pendingCard)
    await wrapper.get('button.palette-expand-btn').trigger('click')
    expect(state.pendingSearch).toBe('pending-b')
    expect(wrapper.get('.palette-expanded .tpl-list').element).toBe(pendingList)
    expect(pendingList.scrollTop).toBe(83)
    expect(wrapper.get('.chassis-host').text()).toBe('pending-b')
    expect(mocks.canvasMounted).toHaveBeenCalledTimes(1)
    expect(mocks.canvasUnmounted).not.toHaveBeenCalled()
    close(wrapper)
    expect(mocks.canvasUnmounted).toHaveBeenCalledTimes(1)
  })

  it('restores true/false storage values without rewriting them and ignores malformed values', () => {
    const write = vi.spyOn(Storage.prototype, 'setItem')
    for (const [value, collapsed] of [['true', true], ['false', false], ['invalid', false]] as const) {
      localStorage.setItem(STORAGE_KEY, value)
      write.mockClear()
      const { wrapper } = open()
      expectCollapsed(wrapper, collapsed)
      expect(write).not.toHaveBeenCalled()
      expect(localStorage.getItem(STORAGE_KEY)).toBe(value)
      close(wrapper)
    }
  })

  it('falls back to expanded after storage read errors and still toggles after write errors', async () => {
    const read = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('storage read denied')
    })
    const write = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('storage quota exceeded')
    })
    const { wrapper } = open()
    expect(read).toHaveBeenCalledWith(STORAGE_KEY)
    expectCollapsed(wrapper, false)
    await wrapper.get('button.palette-collapse-btn').trigger('click')
    expectCollapsed(wrapper, true)
    expect(write).toHaveBeenLastCalledWith(STORAGE_KEY, 'true')
    await wrapper.get('button.palette-expand-btn').trigger('click')
    expectCollapsed(wrapper, false)
    expect(write).toHaveBeenLastCalledWith(STORAGE_KEY, 'false')
  })

  it('keeps manual preference through automatic port sessions and lets an explicit expansion set a new preference', async () => {
    const write = vi.spyOn(Storage.prototype, 'setItem')
    localStorage.setItem(STORAGE_KEY, 'true')
    write.mockClear()
    await resize(1439)
    const { wrapper, store } = open()
    expectCollapsed(wrapper, true)
    store.inspectorTab = 'ports'
    store.inspectorVisible = true
    await nextTick()
    expectCollapsed(wrapper, true)
    store.inspectorVisible = false
    await nextTick()
    expectCollapsed(wrapper, true)
    expect(localStorage.getItem(STORAGE_KEY)).toBe('true')
    expect(write).not.toHaveBeenCalled()

    await wrapper.get('button.palette-expand-btn').trigger('click')
    expect(localStorage.getItem(STORAGE_KEY)).toBe('false')
    write.mockClear()
    store.inspectorVisible = true
    await nextTick()
    expectCollapsed(wrapper, true)
    expect(write).not.toHaveBeenCalled()
    expect(wrapper.get('button.palette-expand-btn').isVisible()).toBe(true)
    await wrapper.get('button.palette-expand-btn').trigger('click')
    expectCollapsed(wrapper, false)
    expect(write).toHaveBeenCalledWith(STORAGE_KEY, 'false')
    store.inspectorVisible = false
    await nextTick()
    expectCollapsed(wrapper, false)
    store.inspectorVisible = true
    await nextTick()
    expectCollapsed(wrapper, true)
    expect(localStorage.getItem(STORAGE_KEY)).toBe('false')
  })

  it('gates automatic collapse at 1440px, active and ports, retaining expansion until the port session ends', async () => {
    await resize(1439)
    const { wrapper, store } = open(false)
    store.inspectorVisible = true
    store.inspectorTab = 'ports'
    await nextTick()
    expectCollapsed(wrapper, false)
    await wrapper.setProps({ active: true })
    expectCollapsed(wrapper, true)
    await resize(1440)
    expectCollapsed(wrapper, false)
    await resize(1439)
    expectCollapsed(wrapper, true)
    store.inspectorTab = 'info'
    await nextTick()
    expectCollapsed(wrapper, false)
    store.inspectorTab = 'ports'
    await nextTick()
    expectCollapsed(wrapper, true)

    await wrapper.get('button.palette-rail-tab[data-tab="pending"]').trigger('click')
    expectCollapsed(wrapper, false)
    await resize(1600)
    await resize(1439)
    expectCollapsed(wrapper, false)
    await wrapper.setProps({ active: false })
    await wrapper.setProps({ active: true })
    expectCollapsed(wrapper, false)
    store.inspectorTab = 'info'
    await nextTick()
    store.inspectorTab = 'ports'
    await nextTick()
    expectCollapsed(wrapper, true)
  })
})
