import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import { NButton, NInput } from 'naive-ui'
import LinkMatrixView from '@/views/workspace/LinkMatrixView.vue'
import RegexFilterButton from '@/components/common/RegexFilterButton.vue'
import KeywordFieldSelect from '@/components/common/KeywordFieldSelect.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice, ProjectInterfaceRow, ProjectInterfacesPage, ProjectLink } from '@/types/models'
import { TABLE_COLUMN_SETTINGS_STORAGE_KEY } from '@/utils/table_column_settings'

const mocks = vi.hoisted(() => ({
  filterMatches: vi.fn(), listProjectInterfaces: vi.fn(), exportTableXLSX: vi.fn(),
  previewBatchDeleteLinks: vi.fn(), batchDeleteLinks: vi.fn(),
  batchUpdateLinkAttributes: vi.fn(),
  success: vi.fn(), warning: vi.fn(), error: vi.fn(), dialog: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'matrix-regex-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({ success: mocks.success, warning: mocks.warning, error: mocks.error }),
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => ({ info: vi.fn(), warning: mocks.warning, success: mocks.success })
}))

function device(id: string, extra: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id, hostname: id, model: 'Switch', room: 'DC-A', mgmt_ip: '', tags: ['生产'],
    total_ports: 10, chassis_cards: [], lpu_slots: [], ...extra
  } as ProjectDevice
}
function link(id: string, extra: Partial<ProjectLink> = {}): ProjectLink {
  return {
    id, src_device_id: 'a', dst_device_id: 'b', src_hostname: 'SW.[A]', dst_hostname: 'SW-B',
    src_port_name: 'Ethernet1', dst_port_name: 'Ethernet2', src_room: 'DC-A', dst_room: 'DC-B',
    src_optic_type: '', dst_optic_type: '', link_usage: 'normal', link_group: '',
    space_type: 'cross_room', cable_length: null, media_warning: '', ...extra
  } as ProjectLink
}
function portPage(total = 0, id = 'port'): ProjectInterfacesPage {
  return {
    items: total ? [{ id, device_id: 'a', hostname: 'SW-A', port_name: id }] as ProjectInterfaceRow[] : [],
    total, free_count: total, page: 1, page_size: 50, available_rates: ['10G'], available_connectors: ['LC']
  }
}
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
function invalidRegex() { return Object.assign(new Error('正则表达式有误：缺少右括号'), { data: { kind: 'invalid_regex' } }) }
const ids = (rows: { id: string }[]) => rows.map(row => row.id)
const mounted: ReturnType<typeof shallowMount>[] = []
function open() {
  const wrapper = shallowMount(LinkMatrixView, {
    global: {
      renderStubDefaultSlot: true,
      stubs: {
        Pagination: { template: '<div />', inheritAttrs: false },
        DataTable: { props: ['data'], template: '<div><slot v-if="!data.length" name="empty" /></div>', inheritAttrs: false }
      }
    }
  })
  mounted.push(wrapper)
  return { wrapper, state: (wrapper.vm as any).$.setupState, store: useWorkspaceStore() }
}
async function tickSearch() { await vi.advanceTimersByTimeAsync(200); await flushPromises() }
async function openPorts(state: any) { state.activeSubTab = 'ports'; await flushPromises() }

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  vi.resetAllMocks()
  setActivePinia(createPinia())
  const store = useWorkspaceStore()
  store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as any
  store.devices = [device('a', { hostname: 'SW.[A]' }), device('b', { tags: ['备份'], mgmt_ip: '10.0.0.2' })]
  store.links = [link('la'), link('lb', { link_usage: 'mgmt', src_hostname: 'Router', src_device_id: 'b', dst_device_id: 'b' })]
  vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
  mocks.filterMatches.mockImplementation((_pid: string, scope: string) => Promise.resolve({ scope, keyword_mode: 'regex', ids: scope === 'links' ? ['la'] : ['a'] }))
  mocks.listProjectInterfaces.mockResolvedValue(portPage(3))
  mocks.exportTableXLSX.mockResolvedValue(undefined)
  mocks.previewBatchDeleteLinks.mockResolvedValue({ link_count: 1, affected_device_count: 2, freed_port_count: 2 })
})
afterEach(() => {
  mounted.splice(0).forEach(wrapper => wrapper.unmount())
  vi.useRealTimers()
})

describe('LinkMatrix regex integration for local link and OOB tables', () => {
  it('uses only the selected raw link/OOB text field and passes scoped regex/export fields', async () => {
    const { state, store, wrapper } = open()
    store.links = [link('la', { src_hostname: 'SRC-A', dst_hostname: 'DST-A', src_room: 'Rack B', dst_room: 'R2' })]
    state.linkFilters.keyword = 'rack b'
    expect(ids(state.filteredLinks)).toEqual(['la'])
    await wrapper.findComponent(KeywordFieldSelect).vm.$emit('update:value', 'src_hostname')
    expect(ids(state.filteredLinks)).toEqual([])
    state.linkKeywordField = 'src_room'
    expect(ids(state.filteredLinks)).toEqual(['la'])
    state.linkFilters.keyword = 'B$'; state.linkRegexEnabled = true
    await flushPromises()
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'links', 'B$', 'regex', expect.any(AbortSignal), 'src_room')
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'links', { keyword: 'B$', keyword_mode: 'regex', keyword_field: 'src_room' })
    state.activeSubTab = 'oob'
    state.oobKeyword = '10.0.0.2'
    state.oobKeywordField = 'hostname'
    expect(state.filteredOOBRows).toEqual([])
    state.oobKeywordField = 'mgmt_ip'
    expect(state.filteredOOBRows.map((row: any) => row.device.id)).toEqual(['b'])
    state.oobKeyword = '^10[.]'; state.oobRegexEnabled = true
    await flushPromises()
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'oob', '^10[.]', 'regex', expect.any(AbortSignal), 'mgmt_ip')
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'oob', { keyword: '^10[.]', keyword_mode: 'regex', keyword_field: 'mgmt_ip' })
  })

  it('invalidates old link confirmations on a text field switch without changing keyword or final IDs', async () => {
    const { state } = open()
    state.linkFilters.keyword = 'SW'
    state.selectedLinkIds = ['la']
    await state.confirmBatchDeleteLinks()
    const confirm = mocks.dialog.mock.calls[0]![0].onPositiveClick
    state.linkPagination.page = 3
    state.linkKeywordField = 'src_hostname'
    expect(state.selectedLinkIds).toEqual([])
    expect(state.linkPagination.page).toBe(1)
    state.selectedLinkIds = ['la']
    await confirm()
    expect(mocks.batchDeleteLinks).not.toHaveBeenCalled()
    expect(mocks.filterMatches).not.toHaveBeenCalled()
  })

  it.each(['deviceFilterId', 'focusDeviceId'] as const)('uses hostname scope for an OOB %s navigation intent instead of the prior text field', async (intentKey) => {
    const { state, store } = open()
    state.activeSubTab = 'oob'
    state.oobKeywordField = 'room'
    state.oobRegexEnabled = true
    vi.spyOn(store, 'consumeViewIntent').mockReturnValueOnce({ [intentKey]: 'a', linkSubTab: 'oob' })
    store.activeView = 'links'; store.pendingIntent = { [intentKey]: 'a', linkSubTab: 'oob' }
    state.applyIntentNow()
    expect(state.oobKeywordField).toBe('hostname'); expect(state.oobRegexEnabled).toBe(false)
    expect(state.oobKeyword).toBe('SW.[A]')
    expect(state.filteredOOBRows.map((row: any) => row.device.id)).toEqual(['a'])
    await nextTick()
  })

  it('restores both-endpoint link search for a device focus intent instead of the prior port-name scope', async () => {
    const { state, store } = open()
    state.linkKeywordField = 'src_port_name'
    state.linkRegexEnabled = true
    vi.spyOn(store, 'consumeViewIntent').mockReturnValueOnce({ focusDeviceId: 'a' })
    store.activeView = 'links'; store.pendingIntent = { focusDeviceId: 'a' }
    state.applyIntentNow()
    expect(state.linkKeywordField).toBe('all'); expect(state.linkRegexEnabled).toBe(false)
    expect(ids(state.filteredLinks)).toEqual(['la'])
    await nextTick()
  })

  it('retains independent fields on tab changes/clear and restores all on reset and project changes', async () => {
    const { state, store } = open()
    state.linkKeywordField = 'link_group'
    state.portKeywordField = 'peer_port_name'
    state.oobKeywordField = 'mgmt_ip'
    state.linkFilters.keyword = 'test'; state.linkRegexEnabled = true
    await flushPromises()
    state.linkFilters.keyword = ''
    expect(state.linkKeywordField).toBe('link_group'); expect(state.linkRegexEnabled).toBe(true)
    state.activeSubTab = 'oob'; state.oobKeyword = ''
    expect(state.oobKeywordField).toBe('mgmt_ip'); expect(state.hasOOBFilters).toBe(true)
    state.activeSubTab = 'links'
    expect(state.linkKeywordField).toBe('link_group')
    expect(state.portKeywordField).toBe('peer_port_name')
    state.resetLinkFilters(); state.resetOOBFilters()
    expect(state.linkKeywordField).toBe('all'); expect(state.oobKeywordField).toBe('all')
    state.linkKeywordField = 'src_hostname'; state.oobKeywordField = 'room'
    store.currentProject = { ...store.currentProject!, id: 'B' }
    expect([state.linkKeywordField, state.portKeywordField, state.oobKeywordField]).toEqual(['all', 'all', 'all'])
  })

  it('starts in three independent text modes and retains literal text search without remote matching', async () => {
    const { state, wrapper } = open()
    expect([state.linkRegexEnabled, state.portRegexEnabled, state.oobRegexEnabled]).toEqual([false, false, false])
    state.linkFilters.keyword = ' .[A] '
    expect(ids(state.filteredLinks)).toEqual(['la'])
    state.oobKeyword = '10.0.0.2'
    expect(state.filteredOOBRows.map((row: any) => row.device.id)).toEqual(['b'])
    expect(mocks.filterMatches).not.toHaveBeenCalled()
    expect(wrapper.findComponent(RegexFilterButton).props('enabled')).toBe(false)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'links', { keyword: '.[A]' })
  })

  it('intersects server IDs with existing link tags/usage and exports the untrimmed regex', async () => {
    const { state, store, wrapper } = open()
    const sourceLinks = [...store.links]
    const regex = ' ^SW-\\D+ $ '
    state.linkFilters.keyword = regex
    state.linkPagination.page = 3
    await wrapper.findComponent(RegexFilterButton).vm.$emit('update:enabled', true)
    await flushPromises()
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'links', regex, 'regex', expect.any(AbortSignal))
    expect(state.linkPagination.page).toBe(1)
    expect(ids(state.filteredLinks)).toEqual(['la'])
    state.linkFilters.tags = ['备份']
    state.linkFilters.tagScope = 'both'
    expect(ids(state.filteredLinks)).toEqual([])
    state.linkFilters.tagScope = 'either'
    state.linkFilters.usage = 'normal'
    expect(ids(state.filteredLinks)).toEqual(['la'])
    expect(store.links).toEqual(sourceLinks)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'links', {
      keyword: regex, keyword_mode: 'regex', usage: 'normal', tags: ['备份'], tag_mode: 'any', link_tag_scope: 'either'
    })
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })

  it('keeps the previous effective result, annotates invalid/loading state and blocks export/selection/bulk actions', async () => {
    const { state, wrapper } = open()
    state.linkFilters.keyword = 'SW.[A]'
    expect(ids(state.filteredLinks)).toEqual(['la'])
    const pending = deferred<{ ids: string[] }>()
    mocks.filterMatches.mockReturnValueOnce(pending.promise)
    state.selectedLinkIds = ['la']
    state.linkRegexEnabled = true
    expect(state.selectedLinkIds).toEqual([])
    expect(state.linkQueryBlocked).toBe(true)
    expect(ids(state.filteredLinks)).toEqual(['la'])
    await nextTick()
    expect(wrapper.text()).toContain('筛选中，当前结果尚未更新')
    expect(wrapper.findAllComponents(NButton).find(button => button.text().includes('导出 .xlsx'))?.props('disabled')).toBe(true)
    state.selectedLinkIds = ['la']
    state.selectAllFilteredLinks()
    state.openLinkBatchAttrModal()
    await state.confirmBatchDeleteLinks()
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    expect(mocks.previewBatchDeleteLinks).not.toHaveBeenCalled()
    expect(state.linkBatchAttrVisible).toBe(false)
    expect(state.linkColumns[0].disabled()).toBe(true)
    pending.reject(invalidRegex())
    await flushPromises()
    expect(state.linkQueryStatus).toBe('invalid')
    expect(ids(state.filteredLinks)).toEqual(['la'])
    expect(wrapper.text()).toContain('本次筛选未生效')
    state.selectedLinkIds = []
    await nextTick()
    expect(wrapper.findComponent(NInput).props('status')).toBe('error')
    mocks.filterMatches.mockResolvedValueOnce({ ids: [] })
    state.linkFilters.keyword = '^nothing$'
    await tickSearch()
    expect(state.linkQueryStatus).toBe('ready')
    expect(state.linkQueryBlocked).toBe(false)
    expect(state.filteredLinks).toEqual([])
    expect(state.linkQueryError).toBe('')
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenCalledTimes(1)
  })

  it('opens the batch attribute modal only for the current selection when the link query is ready', async () => {
    const { state } = open()
    state.openLinkBatchAttrModal()
    expect(state.linkBatchAttrVisible).toBe(false)
    state.selectedLinkIds = ['la', 'lb']
    state.openLinkBatchAttrModal()
    expect(state.linkBatchAttrVisible).toBe(true)
    expect(state.linkBatchAttrIds).toEqual(['la', 'lb'])
    state.selectedLinkIds = ['la']
    state.openLinkBatchAttrModal()
    expect(state.linkBatchAttrIds).toEqual(['la'])
  })

  it('applies an onlyMissingLength intent as a filter without opening the batch attribute modal', async () => {
    const { state, store } = open()
    vi.spyOn(store, 'consumeViewIntent').mockReturnValueOnce({ linkSubTab: 'links', onlyMissingLength: true })
    store.activeView = 'links'; store.pendingIntent = { linkSubTab: 'links', onlyMissingLength: true }
    state.applyIntentNow()
    expect(state.activeSubTab).toBe('links')
    expect(state.linkFilters.onlyMissingLength).toBe(true)
    expect(state.linkBatchAttrVisible).toBe(false)
    await nextTick()
  })

  it('keeps all tab inputs/modes separate, cancels hidden requests and matches OOB device IDs', async () => {
    const { state } = open()
    state.linkFilters.keyword = '^SW-'
    const old = deferred<{ ids: string[] }>()
    mocks.filterMatches.mockReturnValueOnce(old.promise)
    state.linkRegexEnabled = true
    const signal = mocks.filterMatches.mock.calls[0]![4] as AbortSignal
    state.activeSubTab = 'oob'
    expect(signal.aborted).toBe(true)
    state.oobKeyword = ' ^10[.] '
    state.oobRegexEnabled = true
    await flushPromises()
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'oob', ' ^10[.] ', 'regex', expect.any(AbortSignal))
    expect(state.filteredOOBRows.map((row: any) => row.device.id)).toEqual(['a'])
    state.oobTags = ['备份']
    expect(state.filteredOOBRows).toEqual([])
    state.oobTags = []
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'oob', { keyword: ' ^10[.] ', keyword_mode: 'regex' })
    old.resolve({ ids: ['lb'] })
    await flushPromises()
    expect(state.linkMatchedIds).toBeNull()
    expect(state.linkRegexEnabled).toBe(true)
    expect(state.linkFilters.keyword).toBe('^SW-')
    state.activeSubTab = 'links'
    await tickSearch()
    expect(ids(state.filteredLinks)).toEqual(['la'])
    expect(state.oobRegexEnabled).toBe(true)
    expect(state.oobKeyword).toBe(' ^10[.] ')
  })

  it('requeries deep resource updates, preserves last IDs while pending and ignores outdated replies', async () => {
    const { state, store } = open()
    state.linkFilters.keyword = '^SW-'
    state.linkRegexEnabled = true
    await flushPromises()
    const old = deferred<{ ids: string[] }>()
    const current = deferred<{ ids: string[] }>()
    mocks.filterMatches.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    state.linkFilters.keyword = '^Router'
    await tickSearch()
    const signal = mocks.filterMatches.mock.calls.at(-1)![4] as AbortSignal
    store.devices[0]!.hostname = 'renamed'
    expect(signal.aborted).toBe(true)
    expect(state.linkQueryBlocked).toBe(true)
    expect(ids(state.filteredLinks)).toEqual(['la'])
    await tickSearch()
    old.resolve({ ids: ['la'] })
    await flushPromises()
    expect(state.linkQueryStatus).toBe('loading')
    current.resolve({ ids: ['lb'] })
    await flushPromises()
    expect(ids(state.filteredLinks)).toEqual(['lb'])
  })

  it('does not request empty regex, preserves spaces, closes modes on reset/project changes and receives intents as text', async () => {
    const { state, store } = open()
    state.linkRegexEnabled = true
    expect(state.hasLinkFilters).toBe(true)
    expect(state.linkQueryBlocked).toBe(false)
    expect(mocks.filterMatches).not.toHaveBeenCalled()
    state.linkFilters.keyword = ' '
    await tickSearch()
    expect(mocks.filterMatches.mock.calls[0]![2]).toBe(' ')
    state.linkFilters.keyword = ''
    expect(state.linkQueryBlocked).toBe(false)
    expect(ids(state.filteredLinks)).toEqual(['la', 'lb'])
    state.resetLinkFilters()
    expect(state.linkRegexEnabled).toBe(false)
    state.linkRegexEnabled = true
    store.activeView = 'links'
    store.pendingIntent = { focusDeviceId: 'a' }
    state.applyIntentNow()
    expect(state.linkRegexEnabled).toBe(false)
    expect(state.linkFilters.keyword).toBe('SW.[A]')
    expect(ids(state.filteredLinks)).toEqual(['la'])
    state.oobRegexEnabled = true
    state.oobKeyword = '^SW'
    state.portRegexEnabled = true
    store.currentProject = { ...store.currentProject!, id: 'B' }
    expect([state.linkRegexEnabled, state.portRegexEnabled, state.oobRegexEnabled]).toEqual([false, false, false])
    expect([state.linkFilters.keyword, state.portKeywordInput, state.oobKeyword]).toEqual(['', '', ''])
    expect(state.linkMatchedIds).toBeNull()
    expect(state.oobMatchedIds).toBeNull()
  })

  it('rejects a stale bulk-delete confirmation after resource invalidation and a later successful query', async () => {
    const { state, store } = open()
    state.linkFilters.keyword = '^SW'
    state.linkRegexEnabled = true
    await flushPromises()
    state.selectedLinkIds = ['la']
    await state.confirmBatchDeleteLinks()
    const confirm = mocks.dialog.mock.calls[0]![0].onPositiveClick
    store.links[0]!.src_port_name = 'changed'
    expect(state.selectedLinkIds).toEqual([])
    await tickSearch()
    expect(state.linkQueryBlocked).toBe(false)
    await confirm()
    expect(mocks.batchDeleteLinks).not.toHaveBeenCalled()
  })
})

describe('server-paged port query lifecycle', () => {
  it('immediately rechecks only-field changes, discards late pages and includes the field in paging/export snapshots', async () => {
    const { state } = open()
    await openPorts(state)
    state.portKeywordInput = 'B$'; state.portRegexEnabled = true
    await flushPromises()
    state.onPortPageChange(3); await flushPromises()
    const old = deferred<ProjectInterfacesPage>(), current = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    state.portKeywordField = 'hostname'
    expect(state.portFilters.page).toBe(1)
    const first = mocks.listProjectInterfaces.mock.calls.at(-1)!
    expect(first[1]).toMatchObject({ keyword: 'B$', keyword_mode: 'regex', keyword_field: 'hostname', page: 1 })
    const before = mocks.listProjectInterfaces.mock.calls.length
    state.onPortEnter()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(before)
    state.portKeywordField = 'peer_hostname'
    expect((first[2] as AbortSignal).aborted).toBe(true)
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(before + 1)
    expect(state.portQueryBlocked).toBe(true)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    old.resolve(portPage(99, 'stale')); await flushPromises()
    expect(state.loadingPorts).toBe(true); expect(state.portPage.total).toBe(3)
    current.resolve(portPage(2, 'latest')); await flushPromises()
    expect(state.appliedPortQuery.keyword_field).toBe('peer_hostname')
    expect(state.portPage.items[0].id).toBe('latest')
    state.onPortEnter()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(before + 1)
    state.onPortPageChange(2); await flushPromises()
    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith('A', expect.objectContaining({ keyword: 'B$', keyword_field: 'peer_hostname', page: 2 }), expect.any(AbortSignal))
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'ports', { keyword: 'B$', keyword_mode: 'regex', keyword_field: 'peer_hostname' })
    state.portKeywordField = 'hostname'; await flushPromises()
    expect(state.appliedPortQuery.keyword_field).toBe('hostname')
    expect(state.portFilters.page).toBe(1)
  })

  it('keeps fields for text queries, clear and hidden tabs but resets to all, preserving debounce and IME behavior', async () => {
    const { state } = open()
    await openPorts(state)
    state.portKeywordField = 'port_name'; await flushPromises()
    mocks.listProjectInterfaces.mockClear()
    state.portKeywordInput = ' Eth%_ '
    await vi.advanceTimersByTimeAsync(199)
    expect(mocks.listProjectInterfaces).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1); await flushPromises()
    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith('A', expect.objectContaining({ keyword: 'Eth%_', keyword_field: 'port_name' }), expect.any(AbortSignal))
    state.onPortCompositionStart()
    state.portKeywordField = 'device_model'
    const before = mocks.listProjectInterfaces.mock.calls.length
    await tickSearch()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(before)
    state.onPortCompositionEnd(); state.onPortEnter(); await flushPromises()
    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith('A', expect.objectContaining({ keyword_field: 'device_model' }), expect.any(AbortSignal))
    state.portRegexEnabled = true; await flushPromises()
    state.portKeywordInput = ''; await flushPromises()
    expect(state.portKeywordField).toBe('device_model'); expect(state.portRegexEnabled).toBe(true)
    expect(state.portQueryBlocked).toBe(false)
    state.activeSubTab = 'links'; await flushPromises()
    expect(state.portKeywordField).toBe('device_model')
    await openPorts(state)
    expect(state.appliedPortQuery.keyword_field).toBe('device_model')
    state.resetPortFilters(); await flushPromises()
    expect(state.portKeywordField).toBe('all'); expect(state.portRegexEnabled).toBe(false)
    expect(state.appliedPortQuery.keyword_field).toBeUndefined()
  })

  it('treats invalid_keyword_field as a blocked parameter error in text mode, preserving the previous page', async () => {
    const { state, wrapper } = open()
    await openPorts(state)
    const previous = state.appliedPortQuery
    mocks.listProjectInterfaces.mockRejectedValueOnce(Object.assign(new Error('invalid field'), { data: { kind: 'invalid_keyword_field' } }))
    state.portKeywordField = 'hostname'; await flushPromises()
    expect(state.portQueryStatus).toBe('invalid'); expect(state.portQueryBlocked).toBe(true)
    expect(state.portPage.total).toBe(3); expect(state.appliedPortQuery).toEqual(previous)
    expect(state.portQueryError).toContain('匹配字段参数错误'); expect(state.portQueryError).not.toContain('正则')
    expect(wrapper.text()).toContain('本次筛选未生效')
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
  })

  it('shows an error placeholder without a previous successful page, not a zero-match result', async () => {
    const { state, wrapper } = open()
    state.portKeywordInput = '('
    state.portRegexEnabled = true
    mocks.listProjectInterfaces.mockRejectedValueOnce(invalidRegex())
    await openPorts(state)
    expect(state.portQueryStatus).toBe('invalid')
    expect(wrapper.text()).toContain('本次筛选未生效，请修正条件或重试')
    expect(wrapper.text()).not.toContain('没有匹配结果')
    expect(wrapper.text()).not.toContain('共 0 个端口')
    mocks.listProjectInterfaces.mockResolvedValueOnce(portPage())
    state.portKeywordInput = '^nothing$'
    state.onPortEnter()
    await flushPromises()
    expect(wrapper.text()).toContain('没有匹配结果')
    expect(wrapper.text()).toContain('共 0 个端口')
  })

  it('preserves ordinary 200ms debounce but blocks export synchronously from the first draft edit', async () => {
    const { state } = open()
    await openPorts(state)
    expect(state.portQueryBlocked).toBe(false)
    mocks.listProjectInterfaces.mockClear()
    state.portFilters.page = 4
    state.portKeywordInput = '  Eth%_  '
    expect(state.portFilters.page).toBe(1)
    expect(state.portQueryBlocked).toBe(true)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(199)
    expect(mocks.listProjectInterfaces).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    await flushPromises()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledWith('A', expect.objectContaining({ keyword: 'Eth%_', page: 1 }), expect.any(AbortSignal))
    expect(state.portQueryBlocked).toBe(false)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'ports', { keyword: 'Eth%_' })
    expect(mocks.filterMatches).not.toHaveBeenCalled()
  })

  it('passes raw regex with all structured filters and exports all matching rows rather than the current page', async () => {
    const { state } = open()
    await openPorts(state)
    Object.assign(state.portFilters, { device_id: 'a', room: 'DC-A', port_rate: '10G', connector: 'LC', occupied: 'free', tags: ['生产'], tagMode: 'all' })
    await flushPromises()
    state.portKeywordInput = ' ^Eth[0-9]+ $ '
    state.portRegexEnabled = true
    await flushPromises()
    const expected = { keyword: ' ^Eth[0-9]+ $ ', keyword_mode: 'regex', device_id: 'a', room: 'DC-A', port_rate: '10G', connector: 'LC', occupied: 'free', tags: ['生产'], tag_mode: 'all' }
    expect(mocks.listProjectInterfaces).toHaveBeenLastCalledWith('A', expect.objectContaining({ ...expected, page: 1, page_size: 50 }), expect.any(AbortSignal))
    state.onPortPageChange(2)
    await flushPromises()
    expect(mocks.listProjectInterfaces.mock.calls.at(-1)![1].page).toBe(2)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'ports', expected)
    expect(mocks.filterMatches).not.toHaveBeenCalled()
  })

  it('aborts on draft change immediately and prevents late response/finally from replacing a newer query', async () => {
    const { state } = open()
    await openPorts(state)
    const old = deferred<ProjectInterfacesPage>()
    const current = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    state.portKeywordInput = 'first'
    state.onPortEnter()
    const oldSignal = mocks.listProjectInterfaces.mock.calls.at(-1)![2] as AbortSignal
    state.portKeywordInput = 'second'
    expect(oldSignal.aborted).toBe(true)
    expect(state.portQueryBlocked).toBe(true)
    state.onPortEnter()
    old.resolve(portPage(99, 'stale'))
    await flushPromises()
    expect(state.loadingPorts).toBe(true)
    expect(state.portPage.total).toBe(3)
    current.resolve(portPage(2, 'latest'))
    await flushPromises()
    expect(state.portPage.total).toBe(2)
    expect(state.portPage.items[0].id).toBe('latest')
    expect(state.loadingPorts).toBe(false)
    const calls = mocks.listProjectInterfaces.mock.calls.length
    state.onPortEnter()
    await tickSearch()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(calls)
  })

  it('retains the last good port page on syntax/network errors, distinguishes zero rows and supports retry', async () => {
    const { state, wrapper } = open()
    await openPorts(state)
    mocks.listProjectInterfaces.mockRejectedValueOnce(invalidRegex())
    state.portKeywordInput = '('
    state.portRegexEnabled = true
    await flushPromises()
    expect(state.portQueryStatus).toBe('invalid')
    expect(state.portPage.total).toBe(3)
    expect(state.portQueryBlocked).toBe(true)
    expect(wrapper.findComponent(NInput).props('status')).toBe('error')
    expect(wrapper.text()).toContain('本次筛选未生效')
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    mocks.listProjectInterfaces.mockRejectedValueOnce(new Error('offline'))
    state.portKeywordInput = '^new'
    await tickSearch()
    expect(state.portQueryStatus).toBe('error')
    expect(state.portQueryError).toBe('筛选失败，请重试')
    expect(mocks.error).not.toHaveBeenCalled()
    mocks.listProjectInterfaces.mockResolvedValueOnce(portPage())
    state.retryCurrentQuery()
    await flushPromises()
    expect(state.portQueryStatus).toBe('ready')
    expect(state.portQueryBlocked).toBe(false)
    expect(state.portPage.total).toBe(0)
    expect(state.portQueryError).toBe('')
  })

  it('handles IME composition and Enter through the existing input without duplicate queries', async () => {
    const { state, wrapper } = open()
    await openPorts(state)
    mocks.listProjectInterfaces.mockClear()
    const input = wrapper.findComponent(NInput)
    input.vm.$emit('compositionstart')
    input.vm.$emit('update:value', '管理网')
    input.vm.$emit('keydown', { key: 'Enter', isComposing: true })
    await tickSearch()
    expect(state.portQueryBlocked).toBe(true)
    expect(mocks.listProjectInterfaces).not.toHaveBeenCalled()
    input.vm.$emit('compositionend')
    input.vm.$emit('keydown', { key: 'Enter', isComposing: false })
    await flushPromises()
    await tickSearch()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(1)
    expect(mocks.listProjectInterfaces.mock.calls[0]![1].keyword).toBe('管理网')
  })

  it('invalidates synchronously on structured filters, resources and hidden tabs, retaining independent mode/input', async () => {
    const { state, store } = open()
    await openPorts(state)
    state.portKeywordInput = '^Eth'
    state.portRegexEnabled = true
    await flushPromises()
    const first = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(first.promise)
    state.portFilters.room = 'DC-B'
    expect(state.portQueryBlocked).toBe(true)
    await state.exportCurrentTabXLSX()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    await flushPromises()
    const resourceSignal = mocks.listProjectInterfaces.mock.calls.at(-1)![2] as AbortSignal
    store.links[0]!.src_port_name = 'new-port'
    expect(resourceSignal.aborted).toBe(true)
    await flushPromises()
    const second = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(second.promise)
    state.portFilters.occupied = 'used'
    await flushPromises()
    const tabSignal = mocks.listProjectInterfaces.mock.calls.at(-1)![2] as AbortSignal
    state.activeSubTab = 'oob'
    expect(tabSignal.aborted).toBe(true)
    const count = mocks.listProjectInterfaces.mock.calls.length
    store.devices[0]!.model = 'changed'
    await tickSearch()
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(count)
    expect(state.portRegexEnabled).toBe(true)
    expect(state.portKeywordInput).toBe('^Eth')
    first.resolve(portPage(99)); second.resolve(portPage(100))
    await flushPromises()
    expect(state.portPage.total).toBe(3)
    await openPorts(state)
    expect(state.portQueryBlocked).toBe(false)
  })

  it('resets page/mode, cancels invalid queries and rejects overlong UTF-8 regex without calling the API', async () => {
    const { state, wrapper } = open()
    await openPorts(state)
    state.portKeywordInput = '管'.repeat(171)
    state.portRegexEnabled = true
    expect(state.portQueryStatus).toBe('invalid')
    expect(state.portQueryError).toContain('512')
    expect(mocks.listProjectInterfaces).toHaveBeenCalledTimes(1)
    state.portKeywordInput = ''
    await flushPromises()
    expect(state.portRegexEnabled).toBe(true)
    expect(state.portQueryBlocked).toBe(false)
    expect(mocks.listProjectInterfaces.mock.calls.at(-1)![1].keyword).toBeUndefined()
    state.portFilters.page = 3
    await nextTick()
    await wrapper.findAllComponents(NButton).find(button => button.text() === '重置')!.vm.$emit('click', new MouseEvent('click'))
    await flushPromises()
    expect(state.portRegexEnabled).toBe(false)
    expect(state.portFilters.page).toBe(1)
    expect(state.portQueryBlocked).toBe(false)
    expect(mocks.listProjectInterfaces.mock.calls.at(-1)![1].keyword_mode).toBeUndefined()
  })

  it('aborts all in-flight port work on project switch/unmount and keeps an already exported snapshot immutable', async () => {
    const { state, store, wrapper } = open()
    await openPorts(state)
    state.portFilters.tags = ['生产']
    state.portKeywordInput = ' ^Eth '
    state.portRegexEnabled = true
    await flushPromises()
    const download = deferred<void>()
    mocks.exportTableXLSX.mockReturnValueOnce(download.promise)
    const exporting = state.exportCurrentTabXLSX()
    const snapshot = mocks.exportTableXLSX.mock.calls.at(-1)![2]
    state.portFilters.tags.push('新标签')
    state.portKeywordInput = 'different'
    expect(snapshot).toEqual({ keyword: ' ^Eth ', keyword_mode: 'regex', tags: ['生产'], tag_mode: 'any' })
    download.resolve(); await exporting
    const pending = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(pending.promise)
    state.onPortEnter()
    const signal = mocks.listProjectInterfaces.mock.calls.at(-1)![2] as AbortSignal
    store.currentProject = { ...store.currentProject!, id: 'B' }
    expect(signal.aborted).toBe(true)
    expect(state.portRegexEnabled).toBe(false)
    expect(state.portKeywordInput).toBe('')
    pending.reject(new Error('old project failed'))
    await flushPromises()
    expect(state.portQueryError).toBe('')
    const last = deferred<ProjectInterfacesPage>()
    mocks.listProjectInterfaces.mockReturnValueOnce(last.promise)
    const loading = state.fetchProjectPorts()
    const lastSignal = mocks.listProjectInterfaces.mock.calls.at(-1)![2] as AbortSignal
    wrapper.unmount()
    expect(lastSignal.aborted).toBe(true)
    last.resolve(portPage(99)); await loading
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('selects every filtered link from the header toggle across pages and persists per-table column settings globally', async () => {
    localStorage.clear()
    const { state, store } = open()
    store.links = Array.from({ length: 120 }, (_, index) =>
      link('l' + index, { link_usage: index < 60 ? 'normal' : 'mgmt' })
    )
    await nextTick()
    state.linkFilters.usage = 'normal'
    state.linkPagination.pageSize = 25
    await nextTick()
    expect(state.filteredLinks).toHaveLength(60)
    expect(state.pagedLinks).toHaveLength(25)
    state.toggleAllFilteredLinks(true)
    expect(state.selectedLinkIds).toEqual(state.filteredLinks.map((row: ProjectLink) => row.id))
    expect(state.selectedLinkIds).toHaveLength(60)
    expect(state.allFilteredLinksSelected).toBe(true)

    state.updateColumnSetting({ widths: { src_hostname: 222 }, hidden: ['src_loc'] })
    await nextTick()
    expect(state.linkColumns.some((column: any) => column.key === 'src_loc')).toBe(false)
    expect(state.linkColumns.find((column: any) => column.key === 'src_hostname').width).toBe(222)

    state.activeSubTab = 'ports'
    await flushPromises()
    state.updateColumnSetting({ widths: { port_name: 210 }, hidden: ['slot_no'] })
    await nextTick()
    expect(state.portColumns.some((column: any) => column.key === 'slot_no')).toBe(false)
    expect(state.portColumns.find((column: any) => column.key === 'port_name').width).toBe(210)

    state.activeSubTab = 'links'
    await nextTick()
    expect(state.linkColumns.some((column: any) => column.key === 'src_loc')).toBe(false)
    expect(state.linkColumns.find((column: any) => column.key === 'src_hostname').width).toBe(222)
    const saved = JSON.parse(localStorage.getItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY)!)
    expect(saved.links).toEqual({ widths: { src_hostname: 222 }, hidden: ['src_loc'] })
    expect(saved.ports).toEqual({ widths: { port_name: 210 }, hidden: ['slot_no'] })

    state.toggleAllFilteredLinks(false)
    expect(state.selectedLinkIds).toEqual([])
  })
})
