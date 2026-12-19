import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick } from 'vue'
import LinkBatchAttrModal from '@/components/LinkBatchAttrModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'

const mocks = vi.hoisted(() => ({
  batchUpdateLinkAttributes: vi.fn(),
  success: vi.fn(), warning: vi.fn(), error: vi.fn(),
  dialogWarning: vi.fn(), notifyWarning: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'batch-attr-test' }))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({ success: mocks.success, warning: mocks.warning, error: mocks.error }),
  useDialog: () => ({ warning: mocks.dialogWarning, error: vi.fn(), info: vi.fn(), success: vi.fn() }),
  useNotification: () => ({ warning: mocks.notifyWarning, success: vi.fn(), info: vi.fn(), error: vi.fn() })
}))

// Exercise real Naive UI controls; omit only modal teleport/transitions.
const ModalStub = defineComponent({
  name: 'NModal',
  props: ['show', 'title'],
  emits: ['update:show'],
  setup(props, { slots }) {
    return () => props.show
      ? h('div', { role: 'dialog' }, [h('h2', String(props.title)), slots.default?.(), slots.footer?.()])
      : null
  }
})

function deferred<T = any>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

const mounted: ReturnType<typeof mount>[] = []
function modal(linkIds: string[] = ['l1', 'l2']) {
  const wrapper = mount(LinkBatchAttrModal, {
    props: { modelValue: true, linkIds },
    global: { stubs: { NModal: ModalStub, Modal: ModalStub } }
  })
  mounted.push(wrapper)
  return { wrapper, state: (wrapper.vm as any).$.setupState, store: useWorkspaceStore() }
}

beforeEach(() => {
  vi.resetAllMocks()
  setActivePinia(createPinia())
  const store = useWorkspaceStore()
  store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as any
  store.loadingProject = false
  store.links = [
    { id: 'l1', tags: ['生产', '核心'], link_usage: 'normal', link_group: '', cable_length: null, remark: '' },
    { id: 'l2', tags: ['备份'], link_usage: 'normal', link_group: '', cable_length: null, remark: '' }
  ] as any
  vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
  mocks.batchUpdateLinkAttributes.mockResolvedValue({ affected_count: 2, media_warnings: [] })
})
afterEach(() => {
  mounted.splice(0).forEach((wrapper) => wrapper.unmount())
})

describe('LinkBatchAttrModal', () => {
  it('renders the selected count title, tip and footer without any cable-length editing', async () => {
    const { wrapper, state } = modal()
    await flushPromises()
    const text = wrapper.text()
    expect(text).toContain('批量修改选中的 2 条连线属性')
    expect(text).toContain('仅勾选修改的字段才会更新；未勾选字段保持原值。')
    expect(text).not.toContain('线缆长度')
    expect(text).not.toContain('批量修改线缆长度')
    expect(text).not.toContain('批量修改连线属性与线缆长度')
    expect(text).not.toContain('线长')
    const buttons = wrapper.findAll('button').map((button) => button.text())
    expect(buttons.some((label) => label.includes('取消'))).toBe(true)
    expect(buttons.some((label) => label.includes('确认批量修改'))).toBe(true)

    state.patch.applyMedia = true
    await nextTick()
    const mediaText = wrapper.text()
    expect(mediaText).toContain('部件类别')
    expect(mediaText).toContain('光纤/线缆类型')
    expect(mediaText).toContain('源端模块型号')
    expect(mediaText).toContain('目的端模块型号')
    expect(mediaText).not.toContain('线缆长度')
    expect(mediaText).not.toContain('批量修改线缆长度')
  })

  it('sends only the checked fields, trims values and never sends cable-length keys', async () => {
    const { state } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    state.patch.applyGroup = true
    state.patch.group = '  Eth-Trunk10  '
    state.patch.applyTags = true
    state.patch.tagOp = 'append'
    state.patch.tags = [' 生产 ', '', '核心']
    await state.submitBatch()

    expect(mocks.batchUpdateLinkAttributes).toHaveBeenCalledOnce()
    const [pid, payload] = mocks.batchUpdateLinkAttributes.mock.calls[0]
    expect(pid).toBe('A')
    expect(payload).toEqual({
      link_ids: ['l1', 'l2'],
      link_usage: 'mgmt',
      link_group: 'Eth-Trunk10',
      tag_op: 'append',
      tags: ['生产', '核心'],
      force_override: false
    })
    for (const key of ['cable_length', 'update_length', 'target_length', 'remark', 'update_media', 'part_category']) {
      expect(payload).not.toHaveProperty(key)
    }
  })

  it('sends empty clear values and an empty replacement tag list when checked', async () => {
    const { state } = modal()
    state.patch.applyGroup = true
    state.patch.group = '   '
    state.patch.applyRemark = true
    state.patch.remark = '  '
    state.patch.applyTags = true
    state.patch.tagOp = 'replace'
    state.patch.tags = []
    await state.submitBatch()

    expect(mocks.batchUpdateLinkAttributes.mock.calls[0][1]).toEqual({
      link_ids: ['l1', 'l2'],
      link_group: '',
      remark: '',
      tag_op: 'replace',
      tags: [],
      force_override: false
    })
  })

  it('blocks submission when no attribute is checked', async () => {
    const { state } = modal()
    await state.submitBatch()
    expect(mocks.batchUpdateLinkAttributes).not.toHaveBeenCalled()
    expect(mocks.warning).toHaveBeenCalledWith('请至少勾选一项要批量修改的属性')
  })

  it.each([
    ['append', '请选择要追加的链路标签'],
    ['remove', '请选择要移除的链路标签']
  ] as const)('blocks empty %s tag selections before calling the API', async (tagOp, warning) => {
    const { state } = modal()
    state.patch.applyTags = true
    state.patch.tagOp = tagOp
    state.patch.tags = ['   ']
    await state.submitBatch()
    expect(mocks.batchUpdateLinkAttributes).not.toHaveBeenCalled()
    expect(mocks.warning).toHaveBeenCalledWith(warning)
  })

  it('blocks submission when the selection is empty', async () => {
    const { state } = modal([])
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    await state.submitBatch()
    expect(mocks.batchUpdateLinkAttributes).not.toHaveBeenCalled()
    expect(mocks.warning).toHaveBeenCalledWith('请先选择要修改的连线')
  })

  it('reloads the project, notifies, emits applied and closes after a successful update', async () => {
    mocks.batchUpdateLinkAttributes.mockResolvedValue({ affected_count: 2, media_warnings: ['源端模块与光纤类型不匹配'] })
    const { wrapper, state, store } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    await state.submitBatch()
    await flushPromises()

    expect(store.reloadProjectAll).toHaveBeenCalledWith('A')
    expect(mocks.success).toHaveBeenCalledWith('已批量修改 2 条连线')
    expect(mocks.notifyWarning).toHaveBeenCalledWith(expect.objectContaining({
      title: '批量介质核查提醒',
      content: '源端模块与光纤类型不匹配'
    }))
    expect(wrapper.emitted('applied')).toHaveLength(1)
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([false])
    expect(state.batchSession).toBeNull()
    expect(state.visible).toBe(false)
    expect(state.applying).toBe(false)
  })

  it('ignores a late response after the project context changes without reloading or notifying', async () => {
    const request = deferred()
    mocks.batchUpdateLinkAttributes.mockReturnValueOnce(request.promise)
    const { wrapper, state, store } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    const submitting = state.submitBatch()
    store.loadingProject = true
    store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    store.loadingProject = false
    await nextTick()
    expect(state.batchSession).toBeNull()
    expect(state.visible).toBe(false)
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([false])

    request.resolve({ affected_count: 2, media_warnings: [] })
    await submitting
    await flushPromises()
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(mocks.notifyWarning).not.toHaveBeenCalled()
    expect(wrapper.emitted('applied')).toBeUndefined()
  })

  it('ignores a late response from a closed and reopened modal for the same project and links', async () => {
    const request = deferred()
    mocks.batchUpdateLinkAttributes.mockReturnValueOnce(request.promise)
    const { wrapper, state, store } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    const submitting = state.submitBatch()
    const firstSession = state.batchSession
    await wrapper.setProps({ modelValue: false })
    await wrapper.setProps({ modelValue: true })
    await flushPromises()
    expect(state.batchSession).not.toBe(firstSession)
    expect(state.visible).toBe(true)

    request.resolve({ affected_count: 2, media_warnings: [] })
    await submitting
    await flushPromises()
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('applied')).toBeUndefined()
    expect(state.visible).toBe(true)
  })

  it('sends optic and fiber values when the media bundle targets optic fiber', async () => {
    const { state } = modal()
    state.patch.applyMedia = true
    state.patch.partCategory = 'optic_fiber'
    state.patch.srcOptic = '25G-SFP28-LR'
    state.patch.dstOptic = '25G-SFP28-LR'
    state.patch.fiberType = 'LC-LC OS2单模双芯光纤'
    await state.submitBatch()

    expect(mocks.batchUpdateLinkAttributes.mock.calls[0][1]).toEqual({
      link_ids: ['l1', 'l2'],
      update_media: true,
      part_category: 'optic_fiber',
      src_optic_type: '25G-SFP28-LR',
      dst_optic_type: '25G-SFP28-LR',
      fiber_type: 'LC-LC OS2单模双芯光纤',
      force_override: false
    })
  })

  it('sends empty optic models for media categories that do not use optics', async () => {
    const { state } = modal()
    state.patch.applyMedia = true
    state.patch.partCategory = 'dac'
    state.patch.srcOptic = '25G-SFP28-LR'
    state.patch.dstOptic = '25G-SFP28-LR'
    state.patch.fiberType = 'DAC-1m'
    await state.submitBatch()

    expect(mocks.batchUpdateLinkAttributes.mock.calls[0][1]).toEqual({
      link_ids: ['l1', 'l2'],
      update_media: true,
      part_category: 'dac',
      src_optic_type: '',
      dst_optic_type: '',
      fiber_type: 'DAC-1m',
      force_override: false
    })
  })

  it('filters media options and resets defaults to the project-allowed scope when restricted', async () => {
    const store = useWorkspaceStore()
    store.opticModules = [
      { model: '25G-SFP28-LR', fiber_mode: 'SM', optical_interface: 'LC', fiber_cores: 2 },
      { model: '25G-SFP28-SR', fiber_mode: 'MM', optical_interface: 'LC', fiber_cores: 2 }
    ] as any
    store.fiberTypes = [
      { name: 'LC-LC OS2单模双芯光纤', fiber_mode: 'SM', optical_interface: 'LC', fiber_cores: 2 },
      { name: 'LC-LC OM3多模双芯光纤', fiber_mode: 'MM', optical_interface: 'LC', fiber_cores: 2 },
      { name: 'DAC-1m', fiber_mode: 'DAC', optical_interface: 'DAC', fiber_cores: 0 }
    ] as any
    store.projectSettings = {
      ...store.projectSettings,
      optic_scope_restricted: true,
      allowed_optic_models: ['25G-SFP28-LR']
    }
    const { state } = modal()
    await flushPromises()

    expect(state.patch.srcOptic).toBe('25G-SFP28-LR')
    expect(state.patch.dstOptic).toBe('25G-SFP28-LR')
    expect(state.patch.fiberType).toBe('LC-LC OS2单模双芯光纤')
    expect(state.opticOptions.map((o: any) => o.value)).toEqual(['25G-SFP28-LR'])
    expect(state.fiberDictOptions.map((o: any) => o.value)).toEqual(['LC-LC OS2单模双芯光纤'])
    expect(state.isFiberRestricted).toBe(true)

    state.patch.applyMedia = true
    state.patch.partCategory = 'dac'
    await flushPromises()
    expect(state.needsOptic).toBe(false)
    expect(state.isFiberRestricted).toBe(false)
    expect(state.fiberDictOptions.map((o: any) => o.value)).toEqual([
      'LC-LC OS2单模双芯光纤',
      'LC-LC OM3多模双芯光纤',
      'DAC-1m'
    ])
  })

  it('offers a single force-confirm retry with force_override:true when media validation fails', async () => {
    mocks.batchUpdateLinkAttributes.mockRejectedValueOnce(new Error('介质校验不通过：源端模块与光纤类型不匹配'))
    const { wrapper, state } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    await state.submitBatch()

    expect(mocks.batchUpdateLinkAttributes).toHaveBeenCalledOnce()
    expect(mocks.dialogWarning).toHaveBeenCalledOnce()
    expect(mocks.error).not.toHaveBeenCalled()
    const options = mocks.dialogWarning.mock.calls[0][0]
    expect(options.title).toBe('批量介质一致性校验拦截')
    expect(options.positiveText).toBe('强制应用并备注')

    mocks.batchUpdateLinkAttributes.mockResolvedValueOnce({ affected_count: 2, media_warnings: [] })
    await Promise.all([options.onPositiveClick(), options.onPositiveClick()])
    await flushPromises()
    expect(mocks.batchUpdateLinkAttributes).toHaveBeenCalledTimes(2)
    expect(mocks.batchUpdateLinkAttributes.mock.calls[1]).toEqual(['A', {
      link_ids: ['l1', 'l2'],
      link_usage: 'mgmt',
      force_override: true
    }])
    expect(mocks.success).toHaveBeenCalledWith('已批量修改 2 条连线')
    expect(wrapper.emitted('applied')).toHaveLength(1)
  })

  it.each(['form', 'selection', 'project'] as const)('revokes a force confirmation after %s changes', async (change) => {
    mocks.batchUpdateLinkAttributes.mockRejectedValueOnce(new Error('介质校验不通过'))
    const { wrapper, state, store } = modal()
    state.patch.applyUsage = true
    state.patch.usage = 'mgmt'
    await state.submitBatch()
    expect(mocks.dialogWarning).toHaveBeenCalledOnce()
    const options = mocks.dialogWarning.mock.calls[0][0]

    if (change === 'form') state.patch.usage = 'normal'
    else if (change === 'selection') await wrapper.setProps({ linkIds: ['l1'] })
    else {
      store.loadingProject = true
      store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
      store.loadingProject = false
    }

    await options.onPositiveClick()
    await flushPromises()
    expect(mocks.batchUpdateLinkAttributes).toHaveBeenCalledOnce()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('applied')).toBeUndefined()
  })

  it('reports backend errors and maps project-scope media restrictions to an error message', async () => {
    const { state } = modal()
    state.patch.applyMedia = true
    mocks.batchUpdateLinkAttributes.mockRejectedValueOnce(new Error('所选光模块未在当前项目允许范围内'))
    await state.submitBatch()
    expect(mocks.error).toHaveBeenCalledWith('所选光模块未在当前项目允许范围内')
    expect(mocks.dialogWarning).not.toHaveBeenCalled()
  })
})
