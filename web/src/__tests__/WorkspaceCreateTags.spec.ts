import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import WorkspaceShell from '@/views/WorkspaceShell.vue'
import DeviceTagInput from '@/components/common/DeviceTagInput.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { DeviceTemplate, ProjectDevice } from '@/types/models'

const mocks = vi.hoisted(() => ({
  createDevice: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
  error: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'create-tags-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({
    success: mocks.success,
    warning: mocks.warning,
    error: mocks.error
  }),
  useDialog: () => ({ warning: vi.fn(), info: vi.fn() }),
  useNotification: () => ({ warning: mocks.warning, success: mocks.success })
}))
vi.mock('@/views/workspace/TopologyStudioView.vue', () => ({
  default: { name: 'TopologyStudioView', template: '<div />' }
}))

function template(form_factor: 'fixed' | 'chassis'): DeviceTemplate {
  return {
    id: form_factor,
    vendor: 'Vendor',
    category: 'Switch',
    form_factor,
    model: form_factor,
    display_name: form_factor,
    u_height: form_factor === 'chassis' ? 10 : 1,
    power_w: 240,
    weight_kg: 4,
    icon_type: '',
    port_groups: [],
    chassis_slots: {} as DeviceTemplate['chassis_slots'],
    total_ports: 0,
    remark: '',
    is_builtin: false,
    created_at: '',
    updated_at: ''
  }
}
function device(id = 'existing'): ProjectDevice {
  return {
    id,
    hostname: id,
    template_id: 'fixed',
    vendor: 'Vendor',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'fixed',
    role: '',
    tier: '',
    status: 'new',
    serial_no: '',
    region: 'R',
    room: 'DC',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    power_w: 0,
    weight_kg: 0,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: true,
    canvas_x: 20,
    canvas_y: 40,
    canvas_color: '',
    remark: '',
    total_ports: 0,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    tags: ['LAN', '生产'],
    created_at: '',
    updated_at: ''
  }
}
function deferred<T = unknown>() {
  let resolve!: (value: T) => void
  let reject!: (reason: Error) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}
const mounted: ReturnType<typeof shallowMount>[] = []
function open(formFactor: 'fixed' | 'chassis' = 'fixed', autoSpot = false) {
  const wrapper = shallowMount(WorkspaceShell, {
    global: { renderStubDefaultSlot: true }
  })
  mounted.push(wrapper)
  const state = (wrapper.vm as any).$.setupState
  const store = useWorkspaceStore()
  state.openCreateDeviceModal(template(formFactor), 500, 600, true, autoSpot)
  return { wrapper, state, store }
}
function created(form_factor: 'fixed' | 'chassis' = 'fixed') {
  return { id: 'created', hostname: 'Created Device', form_factor }
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  localStorage.clear()
  const store = useWorkspaceStore()
  store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as any
  store.projectSettings = {
    ...store.projectSettings,
    setup_completed: true,
    default_region: 'R',
    default_room: 'DC'
  }
  store.templates = [template('fixed'), template('chassis')]
  store.devices = [device()]
  vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
  vi.spyOn(store, 'openInspector').mockResolvedValue(true)
  mocks.createDevice.mockResolvedValue(created())
})
afterEach(() => mounted.splice(0).forEach((wrapper) => wrapper.unmount()))

describe('single-device creation tags', () => {
  it('offers project labels, edits tags through the shared input, and resets a new form', async () => {
    const { wrapper, state } = open()
    await nextTick()
    const input = wrapper.findComponent(DeviceTagInput)
    expect(input.exists()).toBe(true)
    expect(input.props('options')).toHaveLength(2)
    expect(input.props('options')).toEqual(
      expect.arrayContaining([
        { label: 'LAN', value: 'LAN', count: 1 },
        { label: '生产', value: '生产', count: 1 }
      ])
    )
    input.vm.$emit('update:modelValue', ['LAN'])
    expect(state.createForm.tags).toEqual(['LAN'])
    state.createForm.template_id = 'chassis'
    state.onCreateTemplateChanged()
    expect(state.createForm.tags).toEqual(['LAN'])
    state.createDevModalVisible = false
    state.openCreateDeviceModal(template('fixed'), 3, 4, false)
    expect(state.createForm.tags).toEqual([])
  })

  it('normalizes tag payload and preserves normal device attributes and placement', async () => {
    const { state, store } = open()
    Object.assign(state.createForm, {
      hostname: '  Edge-1  ',
      tags: [' LAN ', 'lan', '', ' 生产 '],
      serial_no: ' sn ',
      mgmt_ip: ' 10.0.0.1 ',
      remark: ' note ',
      cabinet: 'A01',
      u_start: 4
    })
    await state.submitCreateDevice()
    expect(mocks.createDevice).toHaveBeenCalledWith(
      'A',
      expect.objectContaining({
        hostname: 'Edge-1',
        tags: ['LAN', '生产'],
        serial_no: 'sn',
        mgmt_ip: '10.0.0.1',
        remark: 'note',
        cabinet: 'A01',
        u_start: 4,
        on_canvas: true,
        canvas_x: 500,
        canvas_y: 600,
        template_id: 'fixed',
        u_height: 1,
        power_w: 240,
        weight_kg: 4
      })
    )
    expect(store.reloadProjectAll).toHaveBeenCalledWith('A')
    expect(store.openInspector).not.toHaveBeenCalled()
    expect(state.createDevModalVisible).toBe(false)
    expect(state.creatingDevice).toBe(false)
    expect(mocks.success).toHaveBeenCalledTimes(1)
  })

  it('submits empty tags by default and retains smart canvas positioning', async () => {
    const { state } = open('fixed', true)
    await state.submitCreateDevice()
    expect(mocks.createDevice).toHaveBeenCalledWith(
      'A',
      expect.objectContaining({
        tags: [],
        on_canvas: true,
        canvas_x: 260,
        canvas_y: 40
      })
    )
  })

  it('keeps chassis off canvas and opens its slot configuration with submitted tags', async () => {
    const { state, store } = open('chassis')
    mocks.createDevice.mockResolvedValueOnce(created('chassis'))
    state.createForm.tags = [' 核心 ']
    state.createForm.on_canvas = true
    await state.submitCreateDevice()
    expect(mocks.createDevice).toHaveBeenCalledWith(
      'A',
      expect.objectContaining({
        tags: ['核心'],
        on_canvas: false,
        template_id: 'chassis',
        u_height: 10
      })
    )
    expect(store.openInspector).toHaveBeenCalledWith('created', 'chassis')
    expect(state.createDevModalVisible).toBe(false)
  })

  it.each([
    ['__untagged__'],
    ['line\nbreak'],
    ['a'.repeat(33)],
    Array.from({ length: 21 }, (_, i) => 'tag' + i)
  ])(
    'rejects invalid labels before sending a request: %j',
    async (...tags: string[]) => {
      const { state } = open()
      state.createForm.tags = tags
      await state.submitCreateDevice()
      expect(mocks.createDevice).not.toHaveBeenCalled()
      expect(mocks.error).toHaveBeenCalledTimes(1)
      expect(state.createDevModalVisible).toBe(true)
      expect(state.creatingDevice).toBe(false)
    }
  )
})

describe('single-device create modal ownership', () => {
  it('ignores old success after cancellation and reopening without a new submit', async () => {
    const first = deferred()
    mocks.createDevice.mockReturnValueOnce(first.promise)
    const { state, store } = open('chassis')
    const pending = state.submitCreateDevice()
    state.createDevModalVisible = false
    state.openCreateDeviceModal(template('fixed'), 5, 6, true)
    state.createForm.tags = ['new form']
    first.resolve(created('chassis'))
    await pending
    expect(state.createDevModalVisible).toBe(true)
    expect(state.createForm.tags).toEqual(['new form'])
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(store.openInspector).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it.each(['resolve', 'reject'] as const)(
    'does not let an old %s clear the new save or duplicate requests',
    async (outcome) => {
      const first = deferred()
      const second = deferred()
      mocks.createDevice
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise)
      const { state } = open()
      state.createForm.tags = ['first']
      const pending1 = state.submitCreateDevice()
      state.createDevModalVisible = false
      state.openCreateDeviceModal(template('fixed'), 5, 6, true)
      state.createForm.tags = ['second']
      const pending2 = state.submitCreateDevice()
      await state.submitCreateDevice()
      expect(mocks.createDevice).toHaveBeenCalledTimes(2)
      expect(mocks.createDevice.mock.calls.map((call) => call[1].tags)).toEqual(
        [['first'], ['second']]
      )
      if (outcome === 'reject') first.reject(new Error('old failure'))
      else first.resolve(created())
      await pending1
      expect(state.creatingDevice).toBe(true)
      expect(state.createDevModalVisible).toBe(true)
      expect(mocks.error).not.toHaveBeenCalled()
      second.resolve(created())
      await pending2
      expect(state.createDevModalVisible).toBe(false)
      expect(state.creatingDevice).toBe(false)
      expect(mocks.success).toHaveBeenCalledTimes(1)
    }
  )

  it('ignores a stale reload after cancellation and reopening', async () => {
    const reload = deferred<void>()
    const { state, store } = open('chassis')
    mocks.createDevice.mockResolvedValueOnce(created('chassis'))
    vi.mocked(store.reloadProjectAll).mockReturnValueOnce(reload.promise)
    const pending = state.submitCreateDevice()
    await flushPromises()
    expect(store.reloadProjectAll).toHaveBeenCalledWith('A')
    state.createDevModalVisible = false
    state.openCreateDeviceModal(template('fixed'), 5, 6, true)
    reload.resolve()
    await pending
    expect(state.createDevModalVisible).toBe(true)
    expect(store.openInspector).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it('does not close a new form when an awaited chassis inspector completes', async () => {
    const inspector = deferred<boolean>()
    const { state, store } = open('chassis')
    mocks.createDevice.mockResolvedValueOnce(created('chassis'))
    vi.mocked(store.openInspector).mockReturnValueOnce(inspector.promise)
    const pending = state.submitCreateDevice()
    await flushPromises()
    expect(store.openInspector).toHaveBeenCalledWith('created', 'chassis')
    state.createDevModalVisible = false
    state.openCreateDeviceModal(template('fixed'), 5, 6, true)
    inspector.resolve(true)
    await pending
    expect(state.createDevModalVisible).toBe(true)
    expect(state.creatingDevice).toBe(false)
  })

  it.each(['project', 'unmount'] as const)(
    'ignores responses after %s ownership ends',
    async (change) => {
      const request = deferred()
      mocks.createDevice.mockReturnValueOnce(request.promise)
      const { wrapper, state, store } = open('chassis')
      state.createForm.tags = ['old project']
      const pending = state.submitCreateDevice()
      if (change === 'project') {
        store.currentProject = {
          id: 'B',
          name: 'B',
          db_filename: 'B.ltopo'
        } as any
        expect(state.createDevModalVisible).toBe(false)
        expect(state.createForm.tags).toEqual([])
      } else wrapper.unmount()
      request.resolve(created('chassis'))
      await pending
      expect(store.reloadProjectAll).not.toHaveBeenCalled()
      expect(store.openInspector).not.toHaveBeenCalled()
      expect(mocks.success).not.toHaveBeenCalled()
      expect(mocks.error).not.toHaveBeenCalled()
    }
  )
})
