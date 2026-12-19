import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { shallowMount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import DeviceLedgerView from '@/views/workspace/DeviceLedgerView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice } from '@/types/models'
import { TABLE_COLUMN_SETTINGS_STORAGE_KEY } from '@/utils/table_column_settings'

const mocks = vi.hoisted(() => ({
  filterMatches: vi.fn(), exportTableXLSX: vi.fn(),
  previewBatchDeleteDevices: vi.fn(), batchDeleteDevices: vi.fn(), batchUpdateDevices: vi.fn(),
  batchConfigureChassisCards: vi.fn(), batchCloneDevices: vi.fn(), allocateMgmtIP: vi.fn(),
  success: vi.fn(), error: vi.fn(), warning: vi.fn(), dialog: vi.fn(), destroyDialog: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'regex-test' }))
vi.mock('naive-ui', async (original) => ({ ...(await original<typeof import('naive-ui')>()),
  useMessage: () => mocks, useDialog: () => ({ warning: mocks.dialog }), useNotification: () => mocks }))
function device(id: string, room: string): ProjectDevice {
  return { id, hostname: id, template_id: 'tpl', model: 'model', vendor: '', category: 'Switch', form_factor: 'fixed',
    role: '', tier: '', status: 'new', serial_no: '', region: '', room, cabinet: '', u_start: null, u_height: 1,
    u_range_text: '', mgmt_ip: '', chassis_ready: true, on_canvas: false, canvas_x: 0, canvas_y: 0, remark: '',
    total_ports: 2, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: [], u_conflict: false,
    u_conflict_detail: '', created_at: '', updated_at: '', tags: ['业务网'] }
}
let wrapper: ReturnType<typeof shallowMount> | undefined
function open() {
  const store = useWorkspaceStore(); store.currentProject = { id: 'A' } as any; store.activeView = 'devices'
  store.devices = [device('SW.1', 'A'), device('SW-2', 'B')]
  vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
  wrapper = shallowMount(DeviceLedgerView, { global: { renderStubDefaultSlot: true, stubs: { Pagination: { template: '<div />', inheritAttrs: false } } } })
  return { store, state: (wrapper.vm as any).$.setupState }
}
beforeEach(() => { setActivePinia(createPinia()); vi.useFakeTimers(); vi.resetAllMocks()
  mocks.filterMatches.mockResolvedValue({ scope: 'devices', keyword_mode: 'regex', ids: ['SW-2'] })
  mocks.exportTableXLSX.mockResolvedValue(undefined)
  mocks.previewBatchDeleteDevices.mockResolvedValue({ device_count: 1, devices_with_links: 0, affected_link_count: 0 })
  mocks.dialog.mockReturnValue({ destroy: mocks.destroyDialog })
})
afterEach(() => { wrapper?.unmount(); wrapper = undefined; vi.useRealTimers() })
const ids = (rows: ProjectDevice[]) => rows.map((row) => row.id)
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: Error) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
async function openReady() {
  const context = open()
  context.state.filters.keyword = '^SW-'
  context.state.regexEnabled = true
  await flushPromises()
  context.state.updateSelection(['SW-2'])
  return context
}
async function nextQuery(state: ReturnType<typeof open>['state']) {
  state.filters.keyword = '^SW'
  expect(state.selectedRowKeys).toEqual([])
  expect(state.keywordBlocked).toBe(true)
  state.submitKeyword()
  await flushPromises()
  expect(state.keywordBlocked).toBe(false)
}
const batchModals = [
  { name: 'attributes', open: 'openBatchAttrModal', submit: 'submitBatchAttr', visible: 'batchAttrVisible',
    saving: 'savingBatchAttr', api: 'batchUpdateDevices', result: { updated_count: 1 } },
  { name: 'chassis cards', open: 'openBatchChassisModal', submit: 'submitBatchChassis', visible: 'batchChassisVisible',
    saving: 'savingBatchChassis', api: 'batchConfigureChassisCards', result: { updated_count: 1 } },
  { name: 'clone', open: 'openBatchCloneModal', submit: 'submitBatchClone', visible: 'batchCloneVisible',
    saving: 'savingBatchClone', api: 'batchCloneDevices', result: { cloned_count: 1 } }
] as const
const allocation = (count: number) => ({ assigned_count: count, skipped_count: 0, items: [] })

describe('device regex filter integration', () => {
  it('limits text candidates to the selected raw field and sends B$ unchanged for regex field matching/export', async () => {
    const { state, store } = open()
    store.devices = [{ ...device('target', 'DC-A'), hostname: 'DEV-A', cabinet: 'Rack B' }]
    state.filters.keyword = ' b '
    expect(ids(state.filteredDevices)).toEqual(['target'])
    state.keywordField = 'hostname'
    expect(ids(state.filteredDevices)).toEqual([])
    state.keywordField = 'cabinet'
    expect(ids(state.filteredDevices)).toEqual(['target'])
    state.filters.keyword = 'B$'
    expect(ids(state.filteredDevices)).toEqual([]) // Text is still literal, not a browser regexp.
    mocks.filterMatches.mockImplementation((_pid, _scope, _keyword, _mode, _signal, field) => Promise.resolve({ ids: field === 'hostname' ? [] : ['target'] }))
    state.regexEnabled = true
    await flushPromises()
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'devices', 'B$', 'regex', expect.any(AbortSignal), 'cabinet')
    expect(ids(state.filteredDevices)).toEqual(['target'])
    state.keywordField = 'hostname'; await flushPromises()
    expect(ids(state.filteredDevices)).toEqual([])
    state.keywordField = 'all'; await flushPromises()
    expect(ids(state.filteredDevices)).toEqual(['target'])
    state.keywordField = 'cabinet'; await flushPromises()
    await state.handleIOCommand('export_xlsx')
    expect(mocks.exportTableXLSX).toHaveBeenLastCalledWith('A', 'devices', expect.objectContaining({ keyword: 'B$', keyword_mode: 'regex', keyword_field: 'cabinet' }))
  })

  it('clears field-based selections and old delete confirmations even when a text query and IDs remain identical', async () => {
    const { state } = open()
    state.filters.keyword = 'SW'
    state.updateSelection(['SW-2'])
    await state.confirmBatchDelete()
    const old = mocks.dialog.mock.calls[0]![0]
    state.page = 3
    state.keywordField = 'hostname'
    expect(state.selectedRowKeys).toEqual([])
    expect(state.page).toBe(1)
    expect(mocks.destroyDialog).toHaveBeenCalledTimes(1)
    state.updateSelection(['SW-2'])
    expect(await old.onPositiveClick()).toBe(false)
    expect(mocks.batchDeleteDevices).not.toHaveBeenCalled()
    expect(mocks.filterMatches).not.toHaveBeenCalled()
  })

  it('retains the selected field and mode on clear, offers reset with no keyword, and restores defaults on project change', async () => {
    const { state, store } = open()
    state.keywordField = 'cabinet'; state.filters.keyword = 'B$'; state.regexEnabled = true
    await flushPromises()
    state.filters.keyword = ''
    expect(state.keywordField).toBe('cabinet'); expect(state.regexEnabled).toBe(true)
    expect(ids(state.filteredDevices)).toHaveLength(2)
    state.regexEnabled = false
    expect(state.hasAnyFilter).toBe(true)
    state.resetFilters()
    expect(state.keywordField).toBe('all'); expect(state.hasAnyFilter).toBe(false)
    state.keywordField = 'hostname'; store.currentProject = { id: 'B' } as any
    expect(state.keywordField).toBe('all')
  })

  it('preserves literal text search and exposes the adjacent toggle', async () => {
    const { state } = open()
    expect(wrapper!.findComponent({ name: 'RegexFilterButton' }).exists()).toBe(true)
    state.selectedRowKeys = ['SW-2']; state.filters.keyword = 'SW.'; await nextTick()
    expect(state.selectedRowKeys).toEqual(['SW-2'])
    expect(ids(state.filteredDevices)).toEqual(['SW.1'])
    expect(mocks.filterMatches).not.toHaveBeenCalled()
  })
  it('intersects server IDs with local filters without replacing workspace data', async () => {
    const { store, state } = open(); state.filters.keyword = '^SW-'; state.regexEnabled = true
    await flushPromises()
    expect(ids(state.filteredDevices)).toEqual(['SW-2']); expect(store.devices).toHaveLength(2)
    state.filters.room = 'A'; await nextTick()
    expect(ids(state.filteredDevices)).toEqual([]); expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })
  it('blocks selection and export immediately on a new draft, then exports raw pattern and mode', async () => {
    const { state } = open(); state.regexEnabled = true; state.filters.keyword = String.raw` \D+ `
    state.selectedRowKeys = ['SW.1']; state.filters.keyword = String.raw` \D+&中文# `
    expect(state.selectedRowKeys).toEqual([]); expect(state.keywordBlocked).toBe(true)
    state.updateSelection(['SW.1']); expect(state.selectedRowKeys).toEqual([])
    await state.handleIOCommand('export_xlsx'); expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
    state.submitKeyword(); await flushPromises(); await state.handleIOCommand('export_xlsx')
    expect(mocks.exportTableXLSX).toHaveBeenCalledWith('A', 'devices', expect.objectContaining({ keyword: String.raw` \D+&中文# `, keyword_mode: 'regex' }))
  })
  it('shows invalid status while preserving prior results and lets reset recover', async () => {
    const { state } = open(); state.filters.keyword = '^SW-'; state.regexEnabled = true; await flushPromises()
    mocks.filterMatches.mockRejectedValueOnce(Object.assign(new Error('正则表达式有误'), { data: { kind: 'invalid_regex' } }))
    state.filters.keyword = '('; state.submitKeyword(); await flushPromises()
    expect(ids(state.filteredDevices)).toEqual(['SW-2'])
    expect(wrapper!.text()).toContain('本次筛选未生效'); expect(state.keywordBlocked).toBe(true)
    state.resetFilters(); await nextTick()
    expect(state.regexEnabled).toBe(false); expect(state.filters.keyword).toBe('')
    expect(state.keywordBlocked).toBe(false); expect(ids(state.filteredDevices)).toHaveLength(2)
  })
  it('applies incoming keyword intents literally and resets regex on project change', async () => {
    const { store, state } = open(); state.keywordField = 'cabinet'; state.filters.keyword = '^SW-'; state.regexEnabled = true; await flushPromises()
    vi.spyOn(store, 'consumeViewIntent').mockReturnValueOnce({ deviceFilterPreset: { keyword: 'SW.' } } as any)
    state.consumeIncomingIntent(); await nextTick()
    expect(state.regexEnabled).toBe(false); expect(state.keywordField).toBe('all'); expect(ids(state.filteredDevices)).toEqual(['SW.1'])
    state.regexEnabled = true; store.currentProject = { id: 'B' } as any; await nextTick()
    expect(state.regexEnabled).toBe(false); expect(state.filters.keyword).toBe('')
  })
})


describe('device batch query-generation safety', () => {
  it.each(['query', 'field', 'selection', 'project', 'resources', 'view', 'unmount'] as const)(
    'discards a delete preview after %s invalidation, even after readiness returns', async (change) => {
      const { state, store } = await openReady()
      const preview = deferred<{ device_count: number; devices_with_links: number; affected_link_count: number }>()
      mocks.previewBatchDeleteDevices.mockReturnValueOnce(preview.promise)
      const pending = state.confirmBatchDelete()
      expect(mocks.previewBatchDeleteDevices).toHaveBeenCalledWith('A', ['SW-2'])
      if (change === 'query') await nextQuery(state)
      else if (change === 'field') {
        state.keywordField = 'hostname'
        await flushPromises()
        expect(state.keywordBlocked).toBe(false)
      } else if (change === 'selection') {
        state.updateSelection(['SW.1'])
        state.updateSelection(['SW-2'])
      } else if (change === 'project') {
        store.currentProject = { id: 'B' } as any
        store.currentProject = { id: 'A' } as any
        await nextTick()
      } else if (change === 'resources') {
        store.devices[1]!.hostname = 'SW-2 changed'
        state.submitKeyword()
        await flushPromises()
        expect(state.keywordBlocked).toBe(false)
      } else if (change === 'view') {
        store.activeView = 'links'
        store.activeView = 'devices'
        state.submitKeyword()
        await flushPromises()
        expect(state.keywordBlocked).toBe(false)
      } else {
        wrapper!.unmount()
        wrapper = undefined
      }
      preview.resolve({ device_count: 1, devices_with_links: 0, affected_link_count: 0 })
      await pending
      expect(mocks.dialog).not.toHaveBeenCalled()
      expect(mocks.batchDeleteDevices).not.toHaveBeenCalled()
      expect(store.reloadProjectAll).not.toHaveBeenCalled()
      expect(mocks.error).not.toHaveBeenCalled()
    }
  )

  it('rejects an old delete confirmation after a new valid query and identical reselection', async () => {
    const { state } = await openReady()
    await state.confirmBatchDelete()
    const confirmation = mocks.dialog.mock.calls[0]![0]
    await nextQuery(state)
    state.updateSelection(['SW-2'])
    expect(mocks.destroyDialog).toHaveBeenCalledTimes(1)
    expect(await confirmation.onPositiveClick()).toBe(false)
    expect(mocks.batchDeleteDevices).not.toHaveBeenCalled()
  })

  it('clears selection on invalid regex and blocks all selection-based bulk entry points and export', async () => {
    const { state } = await openReady()
    mocks.filterMatches.mockRejectedValueOnce(Object.assign(new Error('invalid'), { data: { kind: 'invalid_regex' } }))
    state.filters.keyword = '('
    state.submitKeyword()
    await flushPromises()
    expect(state.keywordBlocked).toBe(true)
    expect(state.selectedRowKeys).toEqual([])
    state.updateSelection(['SW-2'])
    expect(state.selectedRowKeys).toEqual([])
    for (const modal of batchModals) {
      state[modal.open]()
      await state[modal.submit]()
      expect(state[modal.visible]).toBe(false)
      expect(mocks[modal.api]).not.toHaveBeenCalled()
    }
    state.openMgmtIPModal(true)
    await state.runIPDryRun()
    await state.commitIPAllocation()
    await state.confirmBatchDelete()
    await state.handleIOCommand('export_xlsx')
    expect(state.ipModalVisible).toBe(false)
    expect(mocks.allocateMgmtIP).not.toHaveBeenCalled()
    expect(mocks.previewBatchDeleteDevices).not.toHaveBeenCalled()
    expect(mocks.exportTableXLSX).not.toHaveBeenCalled()
  })

  it.each(batchModals)('never reuses a stale $name modal after a new query becomes ready', async (modal) => {
    const { state } = await openReady()
    state[modal.open]()
    expect(state[modal.visible]).toBe(true)
    await nextQuery(state)
    state.updateSelection(['SW-2'])
    expect(state[modal.visible]).toBe(false)
    await state[modal.submit]()
    expect(mocks[modal.api]).not.toHaveBeenCalled()
  })

  for (const outcome of ['resolve', 'reject'] as const) {
    it.each(batchModals)(
      'does not let a late $name ' + outcome + ' affect a newer save after query invalidation', async (modal) => {
        const { state, store } = await openReady()
        state[modal.open]()
        const oldRequest = deferred<typeof modal.result>()
        const newRequest = deferred<typeof modal.result>()
        mocks[modal.api].mockReturnValueOnce(oldRequest.promise).mockReturnValueOnce(newRequest.promise)
        const previous = state[modal.submit]()
        expect(mocks[modal.api]).toHaveBeenNthCalledWith(1, 'A', expect.objectContaining({ device_ids: ['SW-2'] }))
        mocks.filterMatches.mockResolvedValueOnce({ scope: 'devices', keyword_mode: 'regex', ids: ['SW.1'] })
        await nextQuery(state)
        state.updateSelection(['SW.1'])
        state[modal.open]()
        const current = state[modal.submit]()
        await state[modal.submit]()
        expect(mocks[modal.api]).toHaveBeenCalledTimes(2)
        expect(mocks[modal.api]).toHaveBeenNthCalledWith(2, 'A', expect.objectContaining({ device_ids: ['SW.1'] }))
        if (outcome === 'resolve') oldRequest.resolve(modal.result)
        else oldRequest.reject(new Error('obsolete save'))
        await previous
        expect(state[modal.visible]).toBe(true)
        expect(state[modal.saving]).toBe(true)
        expect(store.reloadProjectAll).not.toHaveBeenCalled()
        expect(mocks.success).not.toHaveBeenCalled()
        expect(mocks.error).not.toHaveBeenCalled()
        newRequest.resolve(modal.result)
        await current
        expect(store.reloadProjectAll).toHaveBeenCalledTimes(1)
        expect(state[modal.visible]).toBe(false)
        expect(state[modal.saving]).toBe(false)
        expect(mocks.success).toHaveBeenCalledTimes(1)
      }
    )
  }

  it.each(batchModals)('ignores a late $name response after switching away and back to the same project ID', async (modal) => {
    const { state, store } = await openReady()
    state[modal.open]()
    const request = deferred<typeof modal.result>()
    mocks[modal.api].mockReturnValueOnce(request.promise)
    const previous = state[modal.submit]()
    store.currentProject = { id: 'B' } as any
    store.currentProject = { id: 'A' } as any
    await nextTick()
    state.updateSelection(['SW.1'])
    state[modal.open]()
    request.resolve(modal.result)
    await previous
    expect(state[modal.visible]).toBe(true)
    expect(state[modal.saving]).toBe(false)
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it('discards an old selected-IP preview and preserves the newer preview request', async () => {
    const { state, store } = await openReady()
    state.openMgmtIPModal(true)
    const oldRequest = deferred<ReturnType<typeof allocation>>()
    const newRequest = deferred<ReturnType<typeof allocation>>()
    mocks.allocateMgmtIP.mockReturnValueOnce(oldRequest.promise).mockReturnValueOnce(newRequest.promise)
    const previous = state.runIPDryRun()
    await nextQuery(state)
    expect(state.ipModalVisible).toBe(false)
    expect(state.ipPreviewResult).toBeNull()
    await state.commitIPAllocation()
    expect(mocks.allocateMgmtIP).toHaveBeenCalledTimes(1)
    state.updateSelection(['SW-2'])
    state.openMgmtIPModal(true)
    const current = state.runIPDryRun()
    oldRequest.resolve(allocation(99))
    await previous
    expect(state.ipPreviewResult).toBeNull()
    expect(state.loadingIpPreview).toBe(true)
    newRequest.resolve(allocation(1))
    await current
    expect(state.ipPreviewResult.assigned_count).toBe(1)
    expect(state.loadingIpPreview).toBe(false)
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.allocateMgmtIP).toHaveBeenNthCalledWith(2, 'A', expect.objectContaining({ device_ids: ['SW-2'], dry_run: true }))
  })

  it.each(['resolve', 'reject'] as const)('ignores an old selected-IP commit %s without releasing a newer save', async (outcome) => {
    const { state, store } = await openReady()
    state.openMgmtIPModal(true)
    const oldRequest = deferred<ReturnType<typeof allocation>>()
    const newRequest = deferred<ReturnType<typeof allocation>>()
    mocks.allocateMgmtIP.mockReturnValueOnce(oldRequest.promise).mockReturnValueOnce(newRequest.promise)
    const previous = state.commitIPAllocation()
    await nextQuery(state)
    state.updateSelection(['SW-2'])
    state.openMgmtIPModal(true)
    const current = state.commitIPAllocation()
    await state.commitIPAllocation()
    expect(mocks.allocateMgmtIP).toHaveBeenCalledTimes(2)
    if (outcome === 'resolve') oldRequest.resolve(allocation(99))
    else oldRequest.reject(new Error('obsolete IP commit'))
    await previous
    expect(state.ipModalVisible).toBe(true)
    expect(state.committingIP).toBe(true)
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.error).not.toHaveBeenCalled()
    newRequest.resolve(allocation(1))
    await current
    expect(state.ipModalVisible).toBe(false)
    expect(state.committingIP).toBe(false)
    expect(store.reloadProjectAll).toHaveBeenCalledTimes(1)
    expect(mocks.success).toHaveBeenCalledTimes(1)
  })

  it('selects every filtered device from the header toggle across pages and saves global column settings', async () => {
    localStorage.clear()
    const { state, store } = open()
    store.devices = Array.from({ length: 120 }, (_, index) => device('D' + index, index < 60 ? 'A' : 'B'))
    state.pageSize = 100
    await nextTick()
    expect(state.filteredDevices).toHaveLength(120)
    expect(state.pagedDevices).toHaveLength(100)
    state.toggleAllFilteredDevices(true)
    expect(state.selectedRowKeys).toEqual(state.filteredDevices.map((row: ProjectDevice) => row.id))
    expect(state.selectedRowKeys).toHaveLength(120)
    expect(state.allFilteredDevicesSelected).toBe(true)
    expect(state.pagedDevices.every((row: ProjectDevice) => state.selectedRowKeys.includes(row.id))).toBe(true)

    state.updateColumnSetting({ widths: { hostname: 260 }, hidden: ['vendor'] })
    expect(state.columns.some((column: any) => column.key === 'vendor')).toBe(false)
    expect(state.columns.find((column: any) => column.key === 'hostname').width).toBe(260)
    const saved = JSON.parse(localStorage.getItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY)!)
    expect(saved.devices).toEqual({ widths: { hostname: 260 }, hidden: ['vendor'] })

    state.toggleAllFilteredDevices(false)
    expect(state.selectedRowKeys).toEqual([])
  })
})
