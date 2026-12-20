import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, shallowMount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import DeviceLedgerView from '@/views/workspace/DeviceLedgerView.vue'
import LinkMatrixView from '@/views/workspace/LinkMatrixView.vue'
import TableColumnFilterPopover from '@/components/common/TableColumnFilterPopover.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { EMPTY_FILTER_VALUE } from '@/utils/table_column_filter'
import type { ProjectDevice, ProjectLink } from '@/types/models'

const mocks = vi.hoisted(() => ({
  filterMatches: vi.fn(),
  exportTableXLSX: vi.fn(),
  listProjectInterfaces: vi.fn(),
  listProjectInterfaceColumnValues: vi.fn(),
  previewBatchDeleteDevices: vi.fn(),
  batchDeleteDevices: vi.fn(),
  batchUpdateDevices: vi.fn(),
  batchConfigureChassisCards: vi.fn(),
  batchCloneDevices: vi.fn(),
  allocateMgmtIP: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
  warning: vi.fn(),
  dialog: vi.fn(),
  destroyDialog: vi.fn()
}))

vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'header-filter-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => mocks,
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => mocks
}))

function makeDevice(idx: number, overrides: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id: `dev-${idx}`,
    hostname: `SW-${idx}`,
    template_id: 'tpl-1',
    vendor: idx <= 50 ? 'Huawei' : idx <= 80 ? 'H3C' : 'Cisco',
    category: 'Switch',
    form_factor: 'fixed',
    model: idx <= 50 ? 'CE6865' : idx <= 80 ? 'S6850' : 'N9K',
    role: 'Access',
    tier: '接入',
    tags: idx % 2 === 0 ? ['业务网'] : [],
    status: 'new',
    serial_no: '',
    region: '华东',
    room: idx <= 80 ? 'DC1' : 'DC2',
    cabinet: idx <= 50 ? 'A01' : 'B01',
    u_start: idx,
    u_height: (idx % 4) + 1,
    u_range_text: `U${idx}`,
    mgmt_ip: idx === 1 ? '' : `10.0.0.${idx}`,
    chassis_ready: true,
    on_canvas: idx % 3 === 0,
    canvas_x: 0,
    canvas_y: 0,
    remark: '',
    total_ports: 48,
    used_ports: idx % 10,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: '',
    ...overrides
  }
}

function makeLink(idx: number, overrides: Partial<ProjectLink> = {}): ProjectLink {
  return {
    id: `lnk-${idx}`,
    tags: idx % 2 === 0 ? ['核心互联'] : [],
    src_device_id: `dev-${idx}`,
    src_interface_id: `if-s-${idx}`,
    dst_device_id: `dev-${idx + 1}`,
    dst_interface_id: `if-d-${idx}`,
    part_category: 'optic_fiber',
    src_optic_type: idx <= 30 ? '100G-SR4' : '10G-SR',
    dst_optic_type: idx <= 30 ? '100G-SR4' : '10G-SR',
    fiber_type: idx <= 30 ? 'OM4' : 'OS2',
    cable_length: idx === 1 ? null : idx * 2,
    link_group: `LAG-${idx}`,
    link_usage: idx <= 35 ? 'normal' : 'mgmt',
    space_type: 'cross_cabinet',
    is_cross_room: '否',
    is_cross_cabinet: '是',
    remark: '',
    created_at: '',
    updated_at: '',
    src_hostname: `SW-${idx}`,
    src_model: 'CE6865',
    src_region: '华东',
    src_room: 'DC1',
    src_cabinet: 'A01',
    src_u_text: `U${idx}`,
    src_port_name: `100GE1/0/${idx}`,
    src_connector: 'QSFP28',
    src_port_rate: '100G',
    src_supported_rates: ['100G'],
    dst_hostname: `SW-${idx + 1}`,
    dst_model: 'CE6865',
    dst_region: '华东',
    dst_room: 'DC1',
    dst_cabinet: 'B01',
    dst_u_text: `U${idx}`,
    dst_port_name: `100GE1/0/${idx}`,
    dst_connector: 'QSFP28',
    dst_port_rate: '100G',
    dst_supported_rates: ['100G'],
    media_warning: '',
    ...overrides
  }
}

let wrapper: ReturnType<typeof shallowMount> | ReturnType<typeof mount> | undefined

beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  mocks.exportTableXLSX.mockResolvedValue(undefined)
  mocks.listProjectInterfaces.mockResolvedValue({
    items: [],
    total: 0,
    free_count: 0,
    page: 1,
    page_size: 50,
    available_rates: ['10G', '100G'],
    available_connectors: ['SFP+', 'QSFP28']
  })
  mocks.listProjectInterfaceColumnValues.mockResolvedValue({
    column: 'port_rate',
    items: [
      { value: '10G', label: '10G', count: 120 },
      { value: '100G', label: '100G', count: 48 }
    ],
    total_distinct: 2,
    truncated: false
  })
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
})

describe('DeviceLedgerView Excel header filtering & global sorting across pages', () => {
  it('aggregates header options from ALL toolbar-filtered devices across pages, not only current page', async () => {
    const store = useWorkspaceStore()
    store.currentProject = { id: 'proj-1' } as any
    store.activeView = 'devices'
    // 120 devices total: 1..50 Huawei (DC1), 51..80 H3C (DC1), 81..120 Cisco (DC2)
    store.devices = Array.from({ length: 120 }, (_, i) => makeDevice(i + 1))

    wrapper = shallowMount(DeviceLedgerView, {
      global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } }
    })
    const state = (wrapper.vm as any).$.setupState
    state.pageSize = 50
    // Top toolbar filters to room=DC1 -> 80 devices across 2 pages (50 Huawei on page 1, 30 H3C on page 2)
    state.filters.room = 'DC1'
    await nextTick()

    expect(state.filteredDevices.length).toBe(80)
    expect(state.pagedDevices.length).toBe(50)
    // Current page only contains Huawei!
    expect(new Set(state.pagedDevices.map((d: ProjectDevice) => d.vendor))).toEqual(new Set(['Huawei']))

    // Opening 'vendor' header filter MUST include H3C (30) from page 2, and NOT Cisco (DC2)!
    const vendorOpts = state.deviceHeaderFilter.getColumnOptions('vendor')
    expect(vendorOpts).toEqual([
      { value: 'H3C', label: 'H3C', count: 30 },
      { value: 'Huawei', label: 'Huawei', count: 50 }
    ])

    // Selecting H3C (which was entirely on page 2) returns all 30 H3C devices on page 1
    state.page = 2
    state.deviceHeaderFilter.applyColumnFilter('vendor', ['H3C'])
    await nextTick()

    expect(state.page).toBe(1)
    expect(state.filteredDevices.length).toBe(30)
    expect(state.pagedDevices.length).toBe(30)
    expect(state.pagedDevices.every((d: ProjectDevice) => d.vendor === 'H3C')).toBe(true)

    // Cross-filtering: 'model' options now only show S6850 (30), while 'vendor' still shows both H3C & Huawei
    expect(state.deviceHeaderFilter.getColumnOptions('model')).toEqual([{ value: 'S6850', label: 'S6850', count: 30 }])
    expect(state.deviceHeaderFilter.getColumnOptions('vendor').map((o: any) => o.value)).toEqual(['H3C', 'Huawei'])

    // selectAllFilteredDevices selects all 30 H3C devices
    state.selectAllFilteredDevices()
    expect(state.selectedRowKeys.length).toBe(30)
  })

  it('sorts globally across pages (IPv4 numeric & empty-last) and passes col_filters + sort to XLSX export', async () => {
    const store = useWorkspaceStore()
    store.currentProject = { id: 'proj-1' } as any
    store.activeView = 'devices'
    store.devices = [
      makeDevice(1, { hostname: 'SW-10', mgmt_ip: '10.0.0.10', vendor: 'Huawei' }),
      makeDevice(2, { hostname: 'SW-2', mgmt_ip: '10.0.0.2', vendor: 'Huawei' }),
      makeDevice(3, { hostname: 'SW-empty', mgmt_ip: '', vendor: 'Huawei' }),
      makeDevice(4, { hostname: 'SW-1', mgmt_ip: '10.0.0.1', vendor: 'H3C' })
    ]

    wrapper = shallowMount(DeviceLedgerView, {
      global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } }
    })
    const state = (wrapper.vm as any).$.setupState
    state.pageSize = 2

    // Global IPv4 ascending across pages: page 1 -> 10.0.0.1, 10.0.0.2; page 2 -> 10.0.0.10, '' (empty last)
    state.deviceHeaderFilter.setSort('mgmt_ip', 'asc')
    await nextTick()
    expect(state.pagedDevices.map((d: ProjectDevice) => d.mgmt_ip)).toEqual(['10.0.0.1', '10.0.0.2'])
    state.page = 2
    await nextTick()
    expect(state.pagedDevices.map((d: ProjectDevice) => d.mgmt_ip)).toEqual(['10.0.0.10', ''])

    // Global IPv4 descending: empty STILL last
    state.deviceHeaderFilter.setSort('mgmt_ip', 'desc')
    await nextTick()
    expect(state.filteredDevices.map((d: ProjectDevice) => d.mgmt_ip)).toEqual(['10.0.0.10', '10.0.0.2', '10.0.0.1', ''])

    // Column settings definitions still preserve all plain string titles
    expect(state.columnDefinitions.map((c: any) => c.key)).toContain('mgmt_ip')
    expect(state.columnDefinitions.find((c: any) => c.key === 'mgmt_ip').title).toBe('管理 IP')

    // Apply column filter and export
    state.deviceHeaderFilter.applyColumnFilter('vendor', ['Huawei'])
    await state.handleIOCommand('export_xlsx')
    expect(mocks.exportTableXLSX).toHaveBeenCalledWith(
      'proj-1',
      'devices',
      expect.objectContaining({
        col_filters: { vendor: ['Huawei'] },
        sort_by: 'mgmt_ip',
        sort_order: 'desc'
      })
    )
  })
})

describe('LinkMatrixView header filtering & sorting (links, ports, oob)', () => {
  it('filters and sorts links globally across pages instead of only current page', async () => {
    const store = useWorkspaceStore()
    const nav = useNavigationStore()
    nav.linkTab = 'links'
    store.currentProject = { id: 'proj-1' } as any
    store.activeView = 'links'
    // 60 links: pageSize=25 -> 3 pages. Links 1..30 are OM4, 31..60 are OS2.
    store.links = Array.from({ length: 60 }, (_, i) => makeLink(i + 1))

    wrapper = shallowMount(LinkMatrixView, {
      global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } }
    })
    const state = (wrapper.vm as any).$.setupState
    state.linkPagination.pageSize = 25
    await nextTick()

    // Page 1 only has OM4, but header options for fiber_type must include OS2 (30) from pages 2-3!
    expect(state.linkHeaderFilter.getColumnOptions('fiber_type')).toEqual([
      { value: 'OM4', label: 'OM4', count: 30 },
      { value: 'OS2', label: 'OS2', count: 30 }
    ])

    // Filter OS2 + sort cable_length desc globally (link 1 has null length, filtered out here anyway; test global desc)
    state.linkHeaderFilter.applyColumnFilter('fiber_type', ['OS2'])
    state.linkHeaderFilter.setSort('cable_length', 'desc')
    await nextTick()
    expect(state.filteredLinks.length).toBe(30)
    expect(state.pagedLinks[0].cable_length).toBe(120) // link 60 * 2
    expect(state.pagedLinks[24].cable_length).toBe(72) // link 36 * 2

    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenCalledWith(
      'proj-1',
      'links',
      expect.objectContaining({
        col_filters: { fiber_type: ['OS2'] },
        sort_by: 'cable_length',
        sort_order: 'desc'
      })
    )
  })

  it('sends server-side col_filters, sort_by, sort_order and loads column values for ports tab', async () => {
    const store = useWorkspaceStore()
    const nav = useNavigationStore()
    nav.linkTab = 'ports'
    store.currentProject = { id: 'proj-1' } as any
    store.activeView = 'links'

    wrapper = shallowMount(LinkMatrixView, {
      global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } }
    })
    const state = (wrapper.vm as any).$.setupState
    await flushPromises()

    state.applyPortColumnFilter('port_rate', ['100G'])
    state.setPortSort('port_rate', 'desc')
    await flushPromises()

    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith(
      'proj-1',
      expect.objectContaining({
        col_filters: { port_rate: ['100G'] },
        sort_by: 'port_rate',
        sort_order: 'desc',
        page: 1
      }),
      expect.any(AbortSignal)
    )

    const loaded = await state.loadPortColumnOptions('port_rate', '100', new AbortController().signal)
    expect(loaded.items.length).toBe(2)
    expect(mocks.listProjectInterfaceColumnValues).toHaveBeenCalledWith(
      'proj-1',
      'port_rate',
      expect.objectContaining({ col_filters: { port_rate: ['100G'] } }),
      '100',
      expect.any(AbortSignal)
    )

    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenCalledWith(
      'proj-1',
      'ports',
      expect.objectContaining({
        col_filters: { port_rate: ['100G'] },
        sort_by: 'port_rate',
        sort_order: 'desc'
      })
    )
  })

  it('filters and sorts OOB management matrix across all rows', async () => {
    const store = useWorkspaceStore()
    const nav = useNavigationStore()
    nav.linkTab = 'oob'
    store.currentProject = { id: 'proj-1' } as any
    store.activeView = 'links'
    store.devices = [
      makeDevice(1, { hostname: 'SW-A', mgmt_ip: '10.0.0.20', tier: '核心' }),
      makeDevice(2, { hostname: 'SW-B', mgmt_ip: '10.0.0.3', tier: '接入' }),
      makeDevice(3, { hostname: 'SW-C', mgmt_ip: '', tier: '核心' })
    ]
    store.links = [makeLink(1, { src_device_id: 'dev-1', dst_device_id: 'dev-2', link_usage: 'mgmt' })]

    wrapper = shallowMount(LinkMatrixView, {
      global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } }
    })
    const state = (wrapper.vm as any).$.setupState
    await nextTick()

    state.oobHeaderFilter.applyColumnFilter('tier', ['核心'])
    state.oobHeaderFilter.setSort('mgmt_ip', 'asc')
    await nextTick()
    expect(state.filteredOOBRows.map((r: any) => r.device.hostname)).toEqual(['SW-A', 'SW-C'])
  })
})

describe('TableColumnFilterPopover Excel search & sort UX', () => {
  it('filters via search and confirms matched values, and supports quick sort toggle', async () => {
    wrapper = mount(TableColumnFilterPopover, {
      props: {
        columnKey: 'vendor',
        title: '厂商',
        sortKind: 'text',
        sortOrder: null,
        selectedValues: [],
        options: [
          { value: 'Cisco', label: 'Cisco', count: 5 },
          { value: 'H3C', label: 'H3C', count: 12 },
          { value: 'Huawei', label: 'Huawei', count: 20 },
          { value: EMPTY_FILTER_VALUE, label: '(空白)', count: 2 }
        ]
      }
    })

    // Click sort asc button -> emits sort('asc') and close
    await wrapper.get('[data-testid="col-sort-asc-vendor"]').trigger('click')
    expect(wrapper.emitted('sort')).toEqual([['asc']])
    expect(wrapper.emitted('close')?.length).toBe(1)

    // Search "hu" -> matches Huawei, confirm emits applyFilter(['Huawei'])
    const input = wrapper.get('[data-testid="col-filter-search-vendor"] input')
    await input.setValue('hu')
    await nextTick()
    await wrapper.get('[data-testid="col-filter-confirm-vendor"]').trigger('click')
    expect(wrapper.emitted('applyFilter')).toEqual([[['Huawei']]])
  })
})
