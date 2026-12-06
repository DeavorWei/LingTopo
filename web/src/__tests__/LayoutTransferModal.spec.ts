import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h, nextTick, type ComponentPublicInstance } from 'vue'
import { NSelect } from 'naive-ui'
import LayoutTransferModal, { type LayoutTransferApplyPayload } from '@/components/LayoutTransferModal.vue'
import type { CanvasAnnotation, CanvasLayoutDetail, CanvasLayoutSummary, ProjectDevice, ProjectLink } from '@/types/models'
import { createLayoutTransferTemplate, serializeLayoutTransferTemplate, type TransferPlan } from '@/utils/canvas_layout_transfer'

const { getDetail } = vi.hoisted(() => ({ getDetail: vi.fn() }))
vi.mock('@/api/client', () => ({ api: { getCanvasLayoutDetail: getDetail } }))

// Exercise real Naive UI controls and the real pure engine; omit only modal teleport/transitions.
const ModalStub = defineComponent({
  name: 'NModal', props: ['show', 'title'], emits: ['update:show'],
  setup(props, { slots }) { return () => props.show ? h('div', { role: 'dialog' }, [h('h2', String(props.title)), slots.default?.(), slots.footer?.()]) : null }
})
function device(id: string, overrides: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id, hostname: id, canvas_x: 900, canvas_y: 800, canvas_color: '', on_canvas: true,
    region: 'B网', room: '机房1', tier: '接入', category: 'switch', form_factor: 'fixed', model: 'SW24',
    cabinet: '', u_start: null, role: 'access', tags: ['目标'], status: 'new', mgmt_ip: '', ...overrides
  } as ProjectDevice
}
function summary(id = 'layout-1'): CanvasLayoutSummary {
  return { id, name: id === 'layout-1' ? 'A网布局' : 'A网另一视图', description: '', device_count: 5, visible_device_count: 2, created_at: '', updated_at: '' }
}
function detail(id = 'layout-1', x = -100): CanvasLayoutDetail {
  return {
    summary: summary(id),
    positions: [
      { device_id: 's1', on_canvas: true, canvas_x: x, canvas_y: 50, canvas_color: '#aabbcc' },
      { device_id: 's2', on_canvas: true, canvas_x: x + 220, canvas_y: 50, canvas_color: '#ddeeff' },
      { device_id: 'source-filtered', on_canvas: true, canvas_x: 999, canvas_y: 999, canvas_color: '' },
      { device_id: 'source-off-canvas', on_canvas: false, canvas_x: 500, canvas_y: 500, canvas_color: '' },
      { device_id: 'removed-device', on_canvas: true, canvas_x: 600, canvas_y: 600, canvas_color: '' }
    ],
    annotations: [{ id: 'annotation-1', kind: 'text', title: '源关联标注', linked_device_id: 's1' } as CanvasAnnotation],
    viewport: { tx: 20, ty: 30, zoom: 0.8 },
    prefs: { nodeStyle: 'card', filter: { enabled: true, tags: ['源'] }, edgeRouting: { routerMode: 'manhattan' } }
  }
}
function fixtures() {
  return {
    show: true, projectId: 'project-1', contextKey: 'project-1:view-b:target',
    layouts: [summary(), summary('layout-2')],
    devices: [
      device('s1', { hostname: 'A-SW01', region: 'A网', tags: ['源'], on_canvas: false }),
      device('s2', { hostname: 'A-SW02', region: 'A网', tags: ['源'], on_canvas: false }),
      device('source-filtered', { region: 'A网', tags: ['其他'] }),
      device('source-off-canvas', { region: 'A网', tags: ['源'] }),
      device('t1', { hostname: 'B-SW01' }), device('t2', { hostname: 'B-SW02' }),
      device('target-hidden'), device('target-off-canvas', { on_canvas: false })
    ], links: [] as ProjectLink[], targetIds: ['t1', 't2', 'target-off-canvas'],
    currentPrefs: { nodeStyle: 'compact', filter: { enabled: true, tags: ['目标'] } },
    currentViewport: { tx: 1, ty: 2, zoom: 1 }
  }
}
const wrappers: VueWrapper[] = []
const previewRecords = new WeakMap<VueWrapper, Array<TransferPlan | null>>()
function mountModal(props: Partial<ReturnType<typeof fixtures>> = {}) {
  const previews: Array<TransferPlan | null> = []
  const wrapper = mount(LayoutTransferModal, { props: { ...fixtures(), ...props, onPreview: (plan) => previews.push(plan) }, attachTo: document.body, global: { stubs: { NModal: ModalStub, Modal: ModalStub } } })
  previewRecords.set(wrapper, previews)
  wrappers.push(wrapper)
  return wrapper
}
type ModalWrapper = ReturnType<typeof mountModal>
type Control = VueWrapper<ComponentPublicInstance<{ disabled?: boolean; value?: unknown; checked?: boolean; options?: Array<{ label: string; value: string }> }>>
function control(wrapper: ModalWrapper, id: string) {
  if (id.startsWith('bucket-') && id !== 'bucket-pagination') {
    const select = wrapper.findAllComponents(NSelect).find((entry) => entry.attributes('data-testid') === id)
    if (!select) throw new Error('Missing bucket control: ' + id)
    return select as Control
  }
  return wrapper.getComponent('[data-testid=' + JSON.stringify(id) + ']') as Control
}
async function update(wrapper: ModalWrapper, id: string, event: string, value: unknown) { control(wrapper, id).vm.$emit(event, value); await nextTick() }
function lastPlan(wrapper: ModalWrapper): TransferPlan | null { return previewRecords.get(wrapper)?.at(-1) || null }
function applied(wrapper: ModalWrapper) { return wrapper.emitted('apply')?.at(-1)?.[0] as LayoutTransferApplyPayload | undefined }
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: Error) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
async function importFile(wrapper: ModalWrapper, file: Pick<File, 'size' | 'text'>) {
  await update(wrapper, 'source-kind', 'update:value', 'template')
  const input = wrapper.get('[data-testid="template-file"]')
  Object.defineProperty(input.element, 'files', { configurable: true, value: [file] })
  await input.trigger('change')
  await flushPromises()
}
function templateText() {
  return serializeLayoutTransferTemplate(createLayoutTransferTemplate([
    { id: 'private-device-id', hostname: 'PRIVATE-HOST-01', x: 35, y: 75, region: 'A网', room: '机房1', category: 'switch', tier: 3, model: 'SW24', role: 'access' },
    { id: 'private-device-id-2', hostname: 'PRIVATE-HOST-02', x: 255, y: 75, region: 'A网', room: '机房1', category: 'switch', tier: 3, model: 'SW24', role: 'access' }
  ], { name: '跨项目标准布局', partition: 'room_only', prefs: { nodeStyle: 'card' }, viewport: { tx: 5, ty: 6, zoom: 1.2 } }))
}

beforeEach(() => { getDetail.mockReset(); getDetail.mockResolvedValue(detail()) })
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount())
  document.body.innerHTML = ''
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('LayoutTransferModal', () => {
  it('renders the Chinese workflow and defaults; filters saved source membership and never changes devices', async () => {
    const props = fixtures()
    const before = JSON.stringify(props)
    const wrapper = mountModal(props)
    await flushPromises()
    for (const label of ['套用布局至当前视图', '选择源布局', '分区与落位方式', '匹配诊断与人工微调', '同步选项', '当前筛选条件保留', 'Ctrl+Z']) expect(wrapper.text()).toContain(label)
    expect(getDetail).toHaveBeenCalledExactlyOnceWith('project-1', 'layout-1')
    expect(control(wrapper, 'partition').props('value')).toBe('region_room')
    expect(control(wrapper, 'placement-mode').props('value')).toBe('in_place')
    expect(control(wrapper, 'offset-gap').props('value')).toBe(220)
    expect(control(wrapper, 'offset-gap').props('disabled')).toBe(true)
    for (const id of ['copy-colors', 'copy-display', 'copy-viewport']) expect(control(wrapper, id).props('checked')).toBe(true)
    expect(control(wrapper, 'copy-annotations').props('checked')).toBe(false)
    const plan = lastPlan(wrapper)!
    expect(plan.sourceBuckets.flatMap((bucket) => bucket.deviceIds).sort()).toEqual(['s1', 's2'])
    expect(plan.targetBuckets.flatMap((bucket) => bucket.deviceIds).sort()).toEqual(['t1', 't2'])
    expect(plan.matches.map((match) => [match.targetId, match.sourceId, match.x, match.y])).toEqual([['t1', 's1', -100, 50], ['t2', 's2', 120, 50]])
    expect(plan.matches[0]?.color).toBe('#aabbcc')
    expect(wrapper.text()).toContain('同构匹配完成')
    expect(JSON.stringify(props)).toBe(before)
    expect(wrapper.emitted('apply')).toBeUndefined()
  })

  it('ignores stale source responses and stale failures when another source finishes first', async () => {
    const first = deferred<CanvasLayoutDetail>()
    const second = deferred<CanvasLayoutDetail>()
    getDetail.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    const wrapper = mountModal()
    expect(lastPlan(wrapper)).toBeNull()
    await update(wrapper, 'source-layout', 'update:value', 'layout-2')
    second.resolve(detail('layout-2', 300))
    await flushPromises()
    expect(lastPlan(wrapper)!.matches[0]!.x).toBe(300)
    first.reject(new Error('过期响应不应显示'))
    await flushPromises()
    expect(lastPlan(wrapper)!.matches[0]!.x).toBe(300)
    expect(wrapper.find('[data-testid="transfer-error"]').exists()).toBe(false)
  })

  it.each(['project', 'context', 'selection', 'external-close', 'cancel', 'unmount'] as const)('revokes pending preview on %s and does not revive it after the response', async (reason) => {
    const pending = deferred<CanvasLayoutDetail>()
    getDetail.mockReturnValueOnce(pending.promise)
    const wrapper = mountModal()
    if (reason === 'project') await wrapper.setProps({ projectId: 'project-2' })
    if (reason === 'context') await wrapper.setProps({ contextKey: 'other-view' })
    if (reason === 'selection') await wrapper.setProps({ targetIds: ['t1'] })
    if (reason === 'external-close') await wrapper.setProps({ show: false })
    if (reason === 'cancel') await wrapper.get('[data-testid="cancel-transfer"]').trigger('click')
    if (reason === 'unmount') { wrapper.unmount(); wrappers.splice(wrappers.indexOf(wrapper), 1) }
    const previewCount = previewRecords.get(wrapper)!.length
    pending.resolve(detail())
    await flushPromises()
    expect(lastPlan(wrapper)).toBeNull()
    expect(previewRecords.get(wrapper)!.length).toBe(previewCount)
    expect(wrapper.emitted('apply')).toBeUndefined()
    if (['project', 'context', 'selection', 'cancel'].includes(reason)) expect(wrapper.emitted('update:show')!.at(-1)).toEqual([false])
  })

  it('reopens against a new project/context in one prop update without restoring the previous request', async () => {
    const previous = deferred<CanvasLayoutDetail>()
    const current = deferred<CanvasLayoutDetail>()
    getDetail.mockReturnValueOnce(previous.promise).mockReturnValueOnce(current.promise)
    const wrapper = mountModal()
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true, projectId: 'project-2', contextKey: 'project-2:view-current' })
    expect(getDetail).toHaveBeenLastCalledWith('project-2', 'layout-1')
    current.resolve(detail('layout-1', 450))
    await flushPromises()
    expect(lastPlan(wrapper)!.matches[0]!.x).toBe(450)
    expect(control(wrapper, 'apply-transfer').props('disabled')).toBe(false)
    previous.resolve(detail('layout-1', -500))
    await flushPromises()
    expect(lastPlan(wrapper)!.matches[0]!.x).toBe(450)
    expect(wrapper.emitted('update:show')).toBeUndefined()
  })

  it('paginates bucket and device editors while keeping every target and manual mapping in the plan', async () => {
    const props = fixtures()
    const source = detail()
    source.positions = []
    props.devices = []
    props.targetIds = []
    for (let index = 1; index <= 55; index += 1) {
      const number = String(index).padStart(2, '0')
      const room = '机房' + number
      props.devices.push(device('s' + number, { hostname: 'A-SW' + number, region: 'A网', room, tags: ['源'] }), device('t' + number, { hostname: 'B-SW' + number, room }))
      props.targetIds.push('t' + number)
      source.positions.push({ device_id: 's' + number, on_canvas: true, canvas_x: index * 220, canvas_y: 50, canvas_color: '' })
    }
    getDetail.mockResolvedValue(source)
    const wrapper = mountModal(props)
    await flushPromises()
    expect(lastPlan(wrapper)!.matches).toHaveLength(55)
    expect(wrapper.findAll('[data-testid^="match-"]')).toHaveLength(50)
    await update(wrapper, 'node-t01', 'update:value', 's02')
    const lastBucket = lastPlan(wrapper)!.targetBuckets.at(-1)!
    await update(wrapper, 'node-pagination', 'update:page', 2)
    expect(wrapper.findAll('[data-testid^="match-"]')).toHaveLength(5)
    expect(wrapper.find('[data-testid="match-t55"]').exists()).toBe(true)
    await update(wrapper, 'node-t55', 'update:value', 's01')
    expect(lastPlan(wrapper)!.matches).toHaveLength(55)
    await update(wrapper, 'bucket-pagination', 'update:page', 2)
    expect(control(wrapper, 'bucket-' + lastBucket.key).exists()).toBe(true)
    await update(wrapper, 'node-pagination', 'update:page', 1)
    expect(control(wrapper, 'node-t01').props('value')).toBe('s02')
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 't55')).toMatchObject({ sourceId: 's01', kind: 'manual' })
  })

  it('reports source failures, disables apply, and can reload the source', async () => {
    getDetail.mockRejectedValueOnce(new Error('源视图已经删除'))
    const wrapper = mountModal()
    await flushPromises()
    expect(wrapper.get('[data-testid="transfer-error"]').text()).toContain('源视图已经删除')
    expect(control(wrapper, 'apply-transfer').props('disabled')).toBe(true)
    await wrapper.get('[data-testid="reload-source"]').trigger('click')
    await flushPromises()
    expect(control(wrapper, 'apply-transfer').props('disabled')).toBe(false)
    expect(wrapper.find('[data-testid="transfer-error"]').exists()).toBe(false)
  })

  it('rebinds nodes, swaps explicit reservations, excludes a node, and restores automatic matching', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await update(wrapper, 'node-t1', 'update:value', 's2')
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 't1')).toMatchObject({ sourceId: 's2', kind: 'manual', x: 120 })
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 't2')!.sourceId).toBe('s1')
    await update(wrapper, 'node-t2', 'update:value', 's2')
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 't1')!.sourceId).toBe('s1')
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 't2')!.sourceId).toBe('s2')
    await update(wrapper, 'node-t2', 'update:value', '__preserve__')
    expect(lastPlan(wrapper)!.matches.map((match) => match.targetId)).toEqual(['t1'])
    expect(lastPlan(wrapper)!.unmatchedTargetIds).toContain('t2')
    await wrapper.get('[data-testid="reset-mapping"]').trigger('click')
    expect(lastPlan(wrapper)!.matches).toHaveLength(2)
    expect(lastPlan(wrapper)!.matches.every((match) => match.kind === 'matched')).toBe(true)
  })

  it('supports explicit bucket mapping, preserves excluded buckets, and clears overrides on partition change', async () => {
    const wrapper = mountModal()
    await flushPromises()
    const original = lastPlan(wrapper)!
    const targetKey = original.targetBuckets[0]!.key
    const sourceKey = original.sourceBuckets[0]!.key
    await update(wrapper, 'bucket-' + targetKey, 'update:value', '__preserve__')
    expect(lastPlan(wrapper)!.matches).toHaveLength(0)
    expect(control(wrapper, 'apply-transfer').props('disabled')).toBe(true)
    await update(wrapper, 'bucket-' + targetKey, 'update:value', sourceKey)
    expect(lastPlan(wrapper)!.buckets[0]!.method).toBe('manual')
    await update(wrapper, 'partition', 'update:value', 'room_only')
    expect(lastPlan(wrapper)!.buckets[0]!.method).toBe('exact')
    expect(control(wrapper, 'reset-mapping').props('disabled')).toBe(true)
  })

  it('shows overflow separately from confidence and source surplus diagnostics', async () => {
    const props = fixtures()
    props.devices.push(device('t3', { hostname: 'B-SW03' }))
    props.targetIds.push('t3')
    const wrapper = mountModal(props)
    await flushPromises()
    expect(lastPlan(wrapper)!.matches.filter((match) => match.overflow)).toHaveLength(1)
    expect(wrapper.get('[data-testid="diagnostic"]').text()).toContain('1 台顺延补位')
    expect(wrapper.get('[data-testid="transfer-warnings"]').text()).toContain('顺延补位')
    const surplus = mountModal({ targetIds: ['t1'] })
    await flushPromises()
    expect(surplus.get('[data-testid="diagnostic"]').text()).toContain('1 个源槽位留空')
  })

  it('computes a 220px right-side gap and emits one complete immutable apply payload', async () => {
    const wrapper = mountModal()
    await flushPromises()
    await update(wrapper, 'placement-mode', 'update:value', 'offset_right')
    expect(lastPlan(wrapper)!.offset).toEqual({ x: 630, y: 0 })
    expect(control(wrapper, 'copy-viewport').props('disabled')).toBe(true)
    expect(control(wrapper, 'copy-viewport').props('checked')).toBe(false)
    await update(wrapper, 'copy-colors', 'update:checked', false)
    await update(wrapper, 'copy-annotations', 'update:checked', true)
    const preview = lastPlan(wrapper)!
    expect(preview.matches.every((match) => match.color === undefined)).toBe(true)
    await wrapper.get('[data-testid="apply-transfer"]').trigger('click')
    const payload = applied(wrapper)!
    expect(payload.plan).toEqual(preview)
    expect(payload.plan).not.toBe(preview)
    expect(payload.options).toMatchObject({ partition: 'region_room', mode: 'offset_right', gap: 220, copyColors: false, copyDisplayPrefs: true, copyViewport: false, copyAnnotations: true })
    expect(payload.sourceDetail?.summary.id).toBe('layout-1')
    expect(payload.template).toBeUndefined()
    expect(lastPlan(wrapper)).toBeNull()
    expect(wrapper.emitted('update:show')!.at(-1)).toEqual([false])
    expect(wrapper.emitted('apply')).toHaveLength(1)
  })

  it('locks common same-ID slots and keeps the canvas unchanged while previewing', async () => {
    const props = fixtures()
    props.devices.push(device('shared', { hostname: '共同设备', tags: ['源'] }))
    props.targetIds.push('shared')
    const source = detail()
    source.positions.push({ device_id: 'shared', on_canvas: true, canvas_x: 800, canvas_y: 300, canvas_color: '' })
    getDetail.mockResolvedValue(source)
    const wrapper = mountModal(props)
    await flushPromises()
    expect(control(wrapper, 'node-shared').props('disabled')).toBe(true)
    expect(lastPlan(wrapper)!.matches.find((match) => match.targetId === 'shared')).toMatchObject({ kind: 'same_id', x: 800, y: 300 })
    expect(props.devices.find((entry) => entry.id === 'shared')!.canvas_x).toBe(900)
  })

  it('imports a validated template, adopts its partition, and emits a UUID-free template apply payload', async () => {
    const wrapper = mountModal({ layouts: [] })
    const text = templateText()
    expect(text).not.toContain('private-device-id')
    expect(text).not.toContain('PRIVATE-HOST')
    await importFile(wrapper, new File([text], '标准.ltopo-layout.json', { type: 'application/json' }))
    expect(wrapper.text()).toContain('跨项目标准布局')
    expect(control(wrapper, 'partition').props('value')).toBe('room_only')
    expect(control(wrapper, 'copy-annotations').props('disabled')).toBe(true)
    expect(lastPlan(wrapper)!.matches.map((match) => match.x)).toEqual([35, 255])
    await wrapper.get('[data-testid="apply-transfer"]').trigger('click')
    expect(applied(wrapper)!.template?.name).toBe('跨项目标准布局')
    expect(applied(wrapper)!.sourceDetail).toBeUndefined()
    expect(applied(wrapper)!.options.copyViewport).toBe(true)
    expect(applied(wrapper)!.options.copyAnnotations).toBe(false)
  })

  it('rejects unsafe or oversized templates and ignores an import finishing after cancellation', async () => {
    const wrapper = mountModal({ layouts: [] })
    await importFile(wrapper, new File(['{"format":"unknown"}'], 'unsafe.json'))
    expect(wrapper.find('[data-testid="transfer-error"]').exists()).toBe(true)
    expect(lastPlan(wrapper)).toBeNull()
    const text = vi.fn().mockResolvedValue(templateText())
    await importFile(wrapper, { size: 2 * 1024 * 1024 + 1, text })
    expect(text).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="transfer-error"]').text()).toContain('不能超过 2 MB')
    const pending = deferred<string>()
    await importFile(wrapper, { size: 100, text: () => pending.promise })
    await wrapper.get('[data-testid="cancel-transfer"]').trigger('click')
    pending.resolve(templateText())
    await flushPromises()
    expect(lastPlan(wrapper)).toBeNull()
    expect(wrapper.emitted('apply')).toBeUndefined()
  })

  it('downloads a real JSON Blob for the visible target and strips private identity/filter data', async () => {
    const wrapper = mountModal()
    await flushPromises()
    const createObjectURL = vi.fn().mockReturnValue('blob:layout-template')
    const revokeObjectURL = vi.fn()
    vi.stubGlobal('URL', { createObjectURL, revokeObjectURL })
    let download = ''
    let href = ''
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) { download = this.download; href = this.href; expect(this.isConnected).toBe(true) })
    vi.useFakeTimers()
    await update(wrapper, 'template-name', 'update:value', 'B网/标准布局')
    await wrapper.get('[data-testid="export-target"]').trigger('click')
    expect(createObjectURL).toHaveBeenCalledOnce()
    const blob = createObjectURL.mock.calls[0]![0] as Blob
    const json = JSON.parse(await blob.text())
    expect(json.format).toBe('lingtopo-layout')
    expect(json.slots).toHaveLength(2)
    expect(json.prefs).toEqual({ nodeStyle: 'compact' })
    expect(json.viewport).toEqual({ tx: 1, ty: 2, zoom: 1 })
    expect(JSON.stringify(json)).not.toContain('B-SW01')
    expect(JSON.stringify(json)).not.toContain('filter')
    expect(download).toBe('B网_标准布局.ltopo-layout.json')
    expect(href).toBe('blob:layout-template')
    expect(wrapper.get('[data-testid="export-notice"]').text()).toContain('2 个槽位')
    await vi.advanceTimersByTimeAsync(1000)
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:layout-template')
    expect(document.querySelector('a[download]')).toBeNull()
  })

  it('reports download errors without disabling a valid layout application', async () => {
    const wrapper = mountModal()
    await flushPromises()
    vi.stubGlobal('URL', { createObjectURL: vi.fn(() => { throw new Error('浏览器下载不可用') }), revokeObjectURL: vi.fn() })
    await wrapper.get('[data-testid="export-target"]').trigger('click')
    expect(wrapper.get('[data-testid="export-error"]').text()).toContain('浏览器下载不可用')
    expect(control(wrapper, 'apply-transfer').props('disabled')).toBe(false)
    expect(lastPlan(wrapper)!.matches).toHaveLength(2)
  })

  it('keeps confirmation disabled with no target and while the parent is applying', async () => {
    const empty = mountModal({ targetIds: [] })
    await flushPromises()
    expect(empty.get('[data-testid="empty-state"]').text()).toContain('没有可套用')
    expect(control(empty, 'apply-transfer').props('disabled')).toBe(true)
    const applying = mountModal()
    await flushPromises()
    await applying.setProps({ applying: true })
    expect(control(applying, 'apply-transfer').props('disabled')).toBe(true)
    control(applying, 'apply-transfer').vm.$emit('click')
    expect(applying.emitted('apply')).toBeUndefined()
  })
})
