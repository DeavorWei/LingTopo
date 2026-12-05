import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import DeviceLedgerView from '@/views/workspace/DeviceLedgerView.vue'
import LinkMatrixView from '@/views/workspace/LinkMatrixView.vue'
import RackStudioView from '@/views/workspace/RackStudioView.vue'
import TopologyStudioView from '@/views/workspace/TopologyStudioView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectCabinet, ProjectDevice, ProjectLink } from '@/types/models'

const mocks = vi.hoisted(() => ({
  batchUpdateDevices: vi.fn(),
  exportTableXLSX: vi.fn(),
  listProjectInterfaces: vi.fn(),
  patchPositions: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  dialog: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'tag-workspace-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({
    success: mocks.success,
    warning: mocks.warning,
    error: mocks.error
  }),
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => ({ warning: mocks.warning, success: mocks.success })
}))
vi.mock('@/components/TopologyCanvas.vue', () => ({
  default: {
    name: 'TopologyCanvas',
    template: '<div />',
    methods: { fitView: vi.fn() }
  }
}))

function device(
  id: string,
  tags?: string[],
  extra: Partial<ProjectDevice> = {}
): ProjectDevice {
  return {
    id,
    hostname: id,
    template_id: 'tpl',
    vendor: 'Vendor',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'model',
    role: '接入',
    tier: '接入',
    status: 'new',
    serial_no: '',
    region: '区域',
    room: 'DC-A',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    power_w: 0,
    weight_kg: 0,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: false,
    canvas_x: 0,
    canvas_y: 0,
    canvas_color: '',
    remark: '',
    total_ports: 2,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: '',
    tags,
    ...extra
  }
}
function link(
  id: string,
  src: string,
  dst: string,
  extra: Partial<ProjectLink> = {}
): ProjectLink {
  return {
    id,
    src_device_id: src,
    dst_device_id: dst,
    src_hostname: src,
    dst_hostname: dst,
    src_port_name: '1',
    dst_port_name: '2',
    src_room: 'DC-A',
    dst_room: 'DC-A',
    src_optic_type: '',
    dst_optic_type: '',
    link_usage: 'normal',
    link_group: '',
    space_type: 'cross_cabinet',
    cable_length: null,
    media_warning: '',
    ...extra
  } as ProjectLink
}
function portPage(total = 0) {
  return {
    items: [],
    total,
    free_count: total,
    page: 1,
    page_size: 50,
    available_rates: [],
    available_connectors: []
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
const ids = (items: ProjectDevice[] | ProjectLink[]) =>
  items.map((item) => item.id)
const mounted: ReturnType<typeof shallowMount>[] = []
function open(component: any, props: Record<string, unknown> = {}) {
  const wrapper = shallowMount(component, {
    props,
    global: {
      renderStubDefaultSlot: true,
      stubs: { Pagination: { template: '<div />', inheritAttrs: false } }
    }
  })
  mounted.push(wrapper)
  return {
    wrapper,
    state: (wrapper.vm as any).$.setupState,
    store: useWorkspaceStore()
  }
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  localStorage.clear()
  const store = useWorkspaceStore()
  store.currentProject = {
    id: 'A',
    name: 'Project A',
    db_filename: 'A.ltopo'
  } as any
  store.devices = [
    device('alpha', ['VRF-A', '生产']),
    device('beta', ['VRF-B']),
    device('legacy'),
    device('empty', [])
  ]
  vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
  mocks.batchUpdateDevices.mockResolvedValue({ updated_count: 1 })
  mocks.exportTableXLSX.mockResolvedValue(undefined)
  mocks.listProjectInterfaces.mockResolvedValue(portPage())
  mocks.patchPositions.mockResolvedValue({ updated: 1 })
})
afterEach(() => {
  mounted.splice(0).forEach((wrapper) => wrapper.unmount())
})

describe('device ledger tag interactions', () => {
  it('preserves empty-tag defaults and combines any/all/exclude/untagged with existing criteria and selection', async () => {
    const { state } = open(DeviceLedgerView)
    expect(ids(state.filteredDevices)).toEqual([
      'alpha',
      'beta',
      'legacy',
      'empty'
    ])
    state.selectedRowKeys = ['alpha', 'beta']
    state.filters.tags = ['VRF-A', 'VRF-B']
    expect(ids(state.filteredDevices)).toEqual(['alpha', 'beta'])
    state.filters.tagMode = 'all'
    expect(ids(state.filteredDevices)).toEqual([])
    state.filters.tags = ['vrf-a', '生产']
    expect(ids(state.filteredDevices)).toEqual(['alpha'])
    state.filters.tags = ['VRF-A']
    state.filters.tagMode = 'exclude'
    expect(ids(state.filteredDevices)).toEqual(['beta', 'legacy', 'empty'])
    state.filters.tags = ['__untagged__']
    state.filters.tagMode = 'any'
    expect(ids(state.filteredDevices)).toEqual(['legacy', 'empty'])
    state.filters.room = 'DC-B'
    expect(ids(state.filteredDevices)).toEqual([])
    state.resetFilters()
    state.filters.keyword = '生产'
    expect(ids(state.filteredDevices)).toEqual(['alpha'])
    await nextTick()
    expect(state.selectedRowKeys).toEqual(['alpha', 'beta'])
    expect(state.columns.some((column: any) => column.key === 'tags')).toBe(
      true
    )
  })

  it('exports the exact current tag, keyword, location and KPI filters and omits tags when cleared', async () => {
    const { state } = open(DeviceLedgerView)
    state.filters.tags = ['__untagged__']
    state.filters.tagMode = 'all'
    state.filters.keyword = ' alpha '
    state.filters.room = 'DC-A'
    state.kpiFilter = 'unracked'
    await state.handleIOCommand('export_xlsx')
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith(
      'A',
      'devices',
      expect.objectContaining({
        tags: ['__untagged__'],
        tag_mode: 'all',
        keyword: 'alpha',
        room: 'DC-A',
        kpi_preset: 'unracked'
      })
    )
    state.resetFilters()
    await state.handleIOCommand('export_xlsx')
    expect(mocks.exportTableXLSX.mock.calls.at(-1)?.[2].tags).toBeUndefined()
    expect(
      mocks.exportTableXLSX.mock.calls.at(-1)?.[2].tag_mode
    ).toBeUndefined()
  })

  it.each(['append', 'remove', 'replace'] as const)(
    'submits %s independently of other unchecked batch fields, allowing empty replacement',
    async (operation) => {
      const { state, store } = open(DeviceLedgerView)
      state.selectedRowKeys = ['alpha', 'beta']
      state.openBatchAttrModal()
      state.batchAttr.applyTags = true
      state.batchAttr.tagOp = operation
      state.batchAttr.tags = operation === 'replace' ? [] : ['生产']
      await state.submitBatchAttr()
      expect(mocks.batchUpdateDevices).toHaveBeenCalledWith(
        'A',
        expect.objectContaining({
          device_ids: ['alpha', 'beta'],
          tag_op: operation,
          tags: operation === 'replace' ? [] : ['生产']
        })
      )
      expect(mocks.batchUpdateDevices.mock.calls[0]?.[1]).not.toHaveProperty(
        'region'
      )
      expect(store.reloadProjectAll).toHaveBeenCalledWith('A')
    }
  )

  it('rejects empty append/remove and ignores a late batch response after a project switch', async () => {
    const { state, store } = open(DeviceLedgerView)
    state.selectedRowKeys = ['alpha']
    state.openBatchAttrModal()
    state.batchAttr.applyTags = true
    state.batchAttr.tagOp = 'append'
    state.batchAttr.tags = []
    await state.submitBatchAttr()
    expect(mocks.batchUpdateDevices).not.toHaveBeenCalled()
    const pending = deferred<{ updated_count: number }>()
    mocks.batchUpdateDevices.mockReturnValueOnce(pending.promise)
    state.batchAttr.tags = ['生产']
    const saving = state.submitBatchAttr()
    store.currentProject = { ...store.currentProject!, id: 'B' }
    await nextTick()
    pending.resolve({ updated_count: 1 })
    await saving
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(state.filters.tags).toEqual([])
    expect(state.selectedRowKeys).toEqual([])
    expect(mocks.success).not.toHaveBeenCalled()
  })
  it('keeps a reopened modal intact when a cancelled save finishes without a newer submit', async () => {
    const { state, store } = open(DeviceLedgerView)
    state.selectedRowKeys = ['alpha']
    state.openBatchAttrModal()
    state.batchAttr.applyTags = true
    state.batchAttr.tags = ['old']
    const pending = deferred<{ updated_count: number }>()
    mocks.batchUpdateDevices.mockReturnValueOnce(pending.promise)
    const previousSave = state.submitBatchAttr()
    state.batchAttrVisible = false
    state.openBatchAttrModal()
    state.batchAttr.applyTags = true
    state.batchAttr.tags = ['new draft']
    pending.resolve({ updated_count: 1 })
    await previousSave
    expect(state.batchAttrVisible).toBe(true)
    expect(state.batchAttr.tags).toEqual(['new draft'])
    expect(state.savingBatchAttr).toBe(false)
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it.each(['resolve', 'reject'] as const)(
    'preserves a newer modal save while an old save %ss and blocks duplicate submits',
    async (outcome) => {
      const { state, store } = open(DeviceLedgerView)
      state.selectedRowKeys = ['alpha']
      state.openBatchAttrModal()
      state.batchAttr.applyTags = true
      state.batchAttr.tags = ['old']
      const oldRequest = deferred<{ updated_count: number }>()
      const newRequest = deferred<{ updated_count: number }>()
      mocks.batchUpdateDevices
        .mockReturnValueOnce(oldRequest.promise)
        .mockReturnValueOnce(newRequest.promise)
      const previousSave = state.submitBatchAttr()
      state.batchAttrVisible = false
      state.openBatchAttrModal()
      state.batchAttr.applyTags = true
      state.batchAttr.tags = ['new']
      const currentSave = state.submitBatchAttr()
      await state.submitBatchAttr()
      expect(mocks.batchUpdateDevices).toHaveBeenCalledTimes(2)
      if (outcome === 'resolve') oldRequest.resolve({ updated_count: 1 })
      else oldRequest.reject(new Error('old request failed'))
      await previousSave
      expect(state.batchAttrVisible).toBe(true)
      expect(state.savingBatchAttr).toBe(true)
      expect(state.batchAttr.tags).toEqual(['new'])
      expect(store.reloadProjectAll).not.toHaveBeenCalled()
      expect(mocks.error).not.toHaveBeenCalled()
      expect(mocks.success).not.toHaveBeenCalled()
      newRequest.resolve({ updated_count: 1 })
      await currentSave
      expect(store.reloadProjectAll).toHaveBeenCalledTimes(1)
      expect(state.batchAttrVisible).toBe(false)
      expect(state.savingBatchAttr).toBe(false)
      expect(mocks.success).toHaveBeenCalledTimes(1)
    }
  )

  it('ignores a completed reload after the saving modal was cancelled and reopened', async () => {
    const { state, store } = open(DeviceLedgerView)
    state.selectedRowKeys = ['alpha']
    state.openBatchAttrModal()
    state.batchAttr.applyTags = true
    state.batchAttr.tags = ['old']
    const reloading = deferred<void>()
    vi.mocked(store.reloadProjectAll).mockReturnValueOnce(reloading.promise)
    const previousSave = state.submitBatchAttr()
    await nextTick()
    expect(store.reloadProjectAll).toHaveBeenCalledTimes(1)
    state.batchAttrVisible = false
    state.openBatchAttrModal()
    state.batchAttr.applyTags = true
    state.batchAttr.tags = ['new draft']
    reloading.resolve(undefined)
    await previousSave
    expect(state.batchAttrVisible).toBe(true)
    expect(state.batchAttr.tags).toEqual(['new draft'])
    expect(mocks.success).not.toHaveBeenCalled()
  })
})

describe('link, OOB and server-paged port matrices', () => {
  it('matches either/both endpoints using mapped device tags while retaining untagged default behavior', () => {
    const store = useWorkspaceStore()
    store.devices.push(device('alpha2', ['VRF-A']))
    store.links = [
      link('ab', 'alpha', 'beta'),
      link('aa', 'alpha', 'alpha2'),
      link('bu', 'beta', 'legacy')
    ]
    const { state } = open(LinkMatrixView)
    expect(ids(state.filteredLinks)).toEqual(['ab', 'aa', 'bu'])
    state.linkFilters.tags = ['VRF-A']
    expect(ids(state.filteredLinks)).toEqual(['ab', 'aa'])
    state.linkFilters.tagScope = 'both'
    expect(ids(state.filteredLinks)).toEqual(['aa'])
    state.linkFilters.tagScope = 'either'
    state.linkFilters.tags = ['__untagged__']
    expect(ids(state.filteredLinks)).toEqual(['bu'])
    state.linkFilters.tags = ['VRF-A']
    state.linkFilters.tagMode = 'exclude'
    state.linkFilters.tagScope = 'both'
    expect(ids(state.filteredLinks)).toEqual(['bu'])
    state.resetLinkFilters()
    expect(ids(state.filteredLinks)).toEqual(['ab', 'aa', 'bu'])
  })

  it('filters OOB on the device itself and exports all visible link and OOB criteria', async () => {
    const { state, store } = open(LinkMatrixView)
    store.devices[0]!.mgmt_ip = '10.0.0.1'
    state.oobTags = ['VRF-A']
    expect(state.filteredOOBRows.map((row: any) => row.device.id)).toEqual([
      'alpha'
    ])
    state.oobOnlyMissingIP = true
    expect(state.filteredOOBRows).toEqual([])
    Object.assign(state.linkFilters, {
      tags: ['生产'],
      tagMode: 'exclude',
      tagScope: 'both',
      usage: 'normal',
      spaceType: 'cross_room',
      onlyMissingLength: true,
      onlyMediaWarning: true,
      keyword: ' core '
    })
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'links', {
      tags: ['生产'],
      tag_mode: 'exclude',
      link_tag_scope: 'both',
      usage: 'normal',
      space_type: 'cross_room',
      only_missing_length: true,
      only_media_warning: true,
      keyword: 'core'
    })
    state.activeSubTab = 'oob'
    state.oobOnlyMissing = true
    state.oobKeyword = 'alpha'
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'oob', {
      tags: ['VRF-A'],
      tag_mode: 'any',
      oob_only_missing: true,
      oob_only_missing_ip: true,
      keyword: 'alpha'
    })
  })

  it('resets server pagination on tags/mode changes and exports the same parameters without pagination', async () => {
    const { state } = open(LinkMatrixView)
    state.activeSubTab = 'ports'
    await flushPromises()
    state.portFilters.page = 4
    state.portFilters.tags = ['__untagged__', 'VRF-A']
    await flushPromises()
    expect(state.portFilters.page).toBe(1)
    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith(
      'A',
      expect.objectContaining({
        tags: ['__untagged__', 'VRF-A'],
        tag_mode: 'any',
        page: 1,
        page_size: 50
      }),
      expect.any(AbortSignal)
    )
    state.portFilters.page = 3
    state.portFilters.tagMode = 'exclude'
    await flushPromises()
    expect(state.portFilters.page).toBe(1)
    Object.assign(state.portFilters, {
      keyword: 'Ethernet',
      device_id: 'alpha',
      room: 'DC-A',
      port_rate: '10G',
      connector: 'LC',
      occupied: 'free'
    })
    await flushPromises()
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'ports', {
      keyword: 'Ethernet',
      device_id: 'alpha',
      room: 'DC-A',
      port_rate: '10G',
      connector: 'LC',
      occupied: 'free',
      tags: ['__untagged__', 'VRF-A'],
      tag_mode: 'exclude'
    })
    state.resetPortFilters()
    await flushPromises()
    expect(
      mocks.listProjectInterfaces.mock.calls.at(-1)?.[1].tags
    ).toBeUndefined()
    expect(
      mocks.listProjectInterfaces.mock.calls.at(-1)?.[1].tag_mode
    ).toBeUndefined()
  })

  it('ignores old filtered port responses within a project and after a project switch', async () => {
    const { state, store } = open(LinkMatrixView)
    state.activeSubTab = 'ports'
    await flushPromises()
    const first = deferred<ReturnType<typeof portPage>>()
    mocks.listProjectInterfaces
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce(portPage(2))
    const oldLoad = state.fetchProjectPorts()
    state.portFilters.room = 'DC-B'
    await state.fetchProjectPorts()
    first.resolve(portPage(99))
    await oldLoad
    expect(state.portPage.total).toBe(2)
    const second = deferred<ReturnType<typeof portPage>>()
    mocks.listProjectInterfaces.mockReturnValueOnce(second.promise)
    const previousProjectLoad = state.fetchProjectPorts()
    state.linkFilters.tags = ['VRF-A']
    store.currentProject = { ...store.currentProject!, id: 'B' }
    await nextTick()
    second.resolve(portPage(100))
    await previousProjectLoad
    expect(state.portPage.total).toBe(0)
    expect(state.linkFilters.tags).toEqual([])
    expect(mocks.error).not.toHaveBeenCalled()
  })
})

describe('rack tag highlighting and pool filtering', () => {
  it('filters the unmounted pool by tag/keyword and keeps every occupied U row when highlighting', async () => {
    const store = useWorkspaceStore()
    store.devices.push(
      device('mounted-a', ['VRF-A'], { cabinet: 'C01', u_start: 1 }),
      device('mounted-b', ['VRF-B'], {
        cabinet: 'C01',
        u_start: 3,
        u_height: 2
      })
    )
    const slots = [
      {
        device_id: 'mounted-a',
        hostname: 'mounted-a',
        model: 'model',
        category: 'Switch',
        form_factor: 'fixed',
        role: '',
        u_start: 1,
        u_end: 1,
        u_height: 1,
        mgmt_ip: '',
        has_conflict: false
      },
      {
        device_id: 'mounted-b',
        hostname: 'mounted-b',
        model: 'model',
        category: 'Switch',
        form_factor: 'fixed',
        role: '',
        u_start: 3,
        u_end: 4,
        u_height: 2,
        mgmt_ip: '',
        has_conflict: false
      }
    ]
    store.racks = [
      {
        id: 'rack',
        region: '区域',
        room: 'DC-A',
        cabinet: 'C01',
        total_u: 6,
        sort_order: 0,
        remark: '',
        used_u: 3,
        device_count: 2,
        has_conflict: false,
        conflicts: [],
        devices: slots
      } as ProjectCabinet
    ]
    const { state, wrapper } = open(RackStudioView)
    const rows = state.buildRackRows(store.racks[0])
    expect(wrapper.findAll('.u-device')).toHaveLength(2)
    state.poolTags = ['__untagged__']
    expect(ids(state.filteredUnmountedDevices)).toEqual(['legacy', 'empty'])
    state.poolTags = []
    state.poolSearch = '生产'
    expect(ids(state.filteredUnmountedDevices)).toEqual(['alpha'])
    state.highlightTags = ['VRF-A']
    await nextTick()
    expect(state.buildRackRows(store.racks[0])).toEqual(rows)
    expect(wrapper.findAll('.u-device')).toHaveLength(2)
    expect(wrapper.findAll('.u-device.tag-dimmed')).toHaveLength(1)
    expect(state.matchesRackHighlight('mounted-a')).toBe(true)
    expect(state.matchesRackHighlight('mounted-b')).toBe(false)
    state.highlightTags = []
    await nextTick()
    expect(wrapper.findAll('.u-device.tag-dimmed')).toHaveLength(0)
  })
})

describe('pending topology pool tag interactions', () => {
  it('places only matching ready off-canvas devices and leaves hidden-on-canvas and unready chassis alone', async () => {
    const store = useWorkspaceStore()
    store.devices.push(
      device('already-visible', ['VRF-A'], { on_canvas: true }),
      device('chassis', ['VRF-A'], {
        form_factor: 'chassis',
        chassis_ready: false
      })
    )
    const { state } = open(TopologyStudioView, { active: true })
    state.pendingTags = ['VRF-A']
    expect(ids(state.filteredOffCanvasDevices)).toEqual(['alpha', 'chassis'])
    expect(ids(state.placeableOffCanvasDevices)).toEqual(['alpha'])
    await state.placeAllReadyToCanvas()
    expect(mocks.patchPositions).toHaveBeenCalledWith('A', [
      { id: 'alpha', on_canvas: true, canvas_x: 330, canvas_y: 120 }
    ])
    expect(store.reloadProjectAll).toHaveBeenCalledWith('A')
    state.resetPendingFilters()
    state.pendingSearch = '生产'
    expect(ids(state.filteredOffCanvasDevices)).toEqual(['alpha'])
    state.resetPendingFilters()
    state.pendingTags = ['__untagged__']
    expect(ids(state.filteredOffCanvasDevices)).toEqual(['legacy', 'empty'])
  })

  it('preserves the unfiltered bulk behavior and ignores repeated clicks and late responses after switching projects', async () => {
    const { state, store } = open(TopologyStudioView, { active: true })
    expect(ids(state.placeableOffCanvasDevices)).toEqual([
      'alpha',
      'beta',
      'legacy',
      'empty'
    ])
    const pending = deferred()
    mocks.patchPositions.mockReturnValueOnce(pending.promise)
    const saving = state.placeAllReadyToCanvas()
    await state.placeAllReadyToCanvas()
    expect(mocks.patchPositions).toHaveBeenCalledTimes(1)
    expect(
      mocks.patchPositions.mock.calls[0]?.[1].map((patch: any) => patch.id)
    ).toEqual(['alpha', 'beta', 'legacy', 'empty'])
    state.pendingTags = ['VRF-A']
    store.currentProject = { ...store.currentProject!, id: 'B' }
    await nextTick()
    pending.resolve(undefined)
    await saving
    expect(state.pendingTags).toEqual([])
    expect(state.placingAll).toBe(false)
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })
})
