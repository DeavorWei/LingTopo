import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import CanvasAnnotationModal from '@/components/CanvasAnnotationModal.vue'
import BatchLengthModal from '@/components/BatchLengthModal.vue'
import LinkCreatorModal from '@/components/LinkCreatorModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { CanvasAnnotation } from '@/types/models'

const mocks = vi.hoisted(() => ({
  updateAnnotation: vi.fn(), createAnnotation: vi.fn(), deleteAnnotation: vi.fn(),
  previewBatchLinkUpdate: vi.fn(), applyBatchLinkUpdate: vi.fn(),
  listDeviceInterfaces: vi.fn(), createLinks: vi.fn(), updateLink: vi.fn(),
  success: vi.fn(), warning: vi.fn(), error: vi.fn(), dialog: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'test-client' }))
vi.mock('naive-ui', async (original) => ({
  ...await original<typeof import('naive-ui')>(),
  useMessage: () => ({ success: mocks.success, warning: mocks.warning, error: mocks.error }),
  useDialog: () => ({ warning: mocks.dialog }),
  useNotification: () => ({ warning: vi.fn() })
}))
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

const annotation = (): CanvasAnnotation => ({
  id: 'shared', kind: 'text', title: 'before', content: '', x: 10, y: 20, width: 160, height: 60,
  bg_color: '', border_color: '', text_color: '', linked_device_id: '', link_label: '', z_index: 0, created_at: '', updated_at: ''
})
const port = (id: string) => ({ id, port_name: id, port_rate: '10G', supported_rates: ['10G'], interface_spec_code: '' })

function deferred<T = any>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

describe('canvas modal project ownership and preview contracts', () => {
  const mounted: ReturnType<typeof mount>[] = []
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
    localStorage.clear()
    const store = useWorkspaceStore()
    store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as any
    store.annotations = [annotation()]
    vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
    vi.spyOn(store, 'reloadByScopes').mockResolvedValue()
    mocks.listDeviceInterfaces.mockImplementation(async (_pid: string, deviceId: string) => [port(deviceId + '-1'), port(deviceId + '-2')])
    mocks.createLinks.mockResolvedValue({ created: 1 })
    mocks.previewBatchLinkUpdate.mockResolvedValue({ links: [{ id: 'link' }], count: 1, preview_token: 'token-A' })
    mocks.applyBatchLinkUpdate.mockResolvedValue({ affected_count: 1 })
  })
  afterEach(() => { mounted.splice(0).forEach((wrapper) => wrapper.unmount()) })

  function annotationModal() {
    const wrapper = mount(CanvasAnnotationModal, { props: { modelValue: true, editAnnotation: annotation() } })
    mounted.push(wrapper)
    return { wrapper, state: (wrapper.vm as any).$.setupState, store: useWorkspaceStore() }
  }
  function batchModal() {
    const wrapper = mount(BatchLengthModal, { props: { modelValue: true, preselectedIds: ['link'] } })
    mounted.push(wrapper)
    return { wrapper, state: (wrapper.vm as any).$.setupState, store: useWorkspaceStore() }
  }

  function linkModal() {
    const store = useWorkspaceStore()
    store.devices = [{ id: 'src', hostname: 'source', model: 'switch' }, { id: 'dst', hostname: 'destination', model: 'switch' }] as any
    const wrapper = mount(LinkCreatorModal, { props: { modelValue: true, initialSrcDeviceId: 'src', initialSrcInterfaceId: 'src-1', initialDstDeviceId: 'dst', initialDstInterfaceId: 'dst-1' } })
    mounted.push(wrapper)
    return { wrapper, state: (wrapper.vm as any).$.setupState, store }
  }

  it.each(['src', 'dst'] as const)('ignores an out-of-order %s port load in the same modal session', async (side) => {
    const { state } = linkModal()
    await flushPromises()
    const first = deferred()
    mocks.listDeviceInterfaces.mockReturnValueOnce(first.promise).mockResolvedValueOnce([port('latest')])
    state[`${side}DeviceId`] = 'old-device'
    const oldLoad = side === 'src' ? state.loadSrcInterfaces() : state.loadDstInterfaces()
    state[`${side}DeviceId`] = 'new-device'
    await (side === 'src' ? state.loadSrcInterfaces() : state.loadDstInterfaces())
    first.resolve([port('stale')])
    await oldLoad
    expect(state[`${side}Ports`].map((item: any) => item.id)).toEqual(['latest'])
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it.each(['success', 'failure'] as const)('isolates a late A port-load %s from a reopened B modal with the same device IDs', async (outcome) => {
    const oldRequest = deferred()
    mocks.listDeviceInterfaces.mockReturnValueOnce(oldRequest.promise)
    const { state, store, wrapper } = linkModal()
    store.loadingProject = true
    expect(state.linkSession).toBeNull()
    store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    store.loadingProject = false
    await wrapper.setProps({ modelValue: false })
    await wrapper.setProps({ modelValue: true })
    await flushPromises()
    if (outcome === 'success') oldRequest.resolve([port('A-only')])
    else oldRequest.reject(new Error('A-only error'))
    await flushPromises()
    expect(state.linkSession.context.projectId).toBe('B')
    expect(state.srcPorts.map((item: any) => item.id)).toEqual(['src-1', 'src-2'])
    expect(state.selectedSrcPortIds).toEqual(['src-1'])
    expect(mocks.error).not.toHaveBeenCalled()
  })

  it('retries only the original failed link batch and consumes force confirmation once', async () => {
    const { state, store, wrapper } = linkModal()
    await flushPromises()
    state.selectedSrcPortIds = ['src-1', 'src-2']
    state.selectedDstPortIds = ['dst-1', 'dst-2']
    state.crossOrderPair = true
    state.cableLengthInput = '12'
    state.form.remark = 'original batch'
    mocks.createLinks.mockRejectedValueOnce(new Error('介质/模块校验失败'))
    await state.submitLinks()
    const [pid, original] = mocks.createLinks.mock.calls[0]
    expect(pid).toBe('A')
    expect(original).toEqual([expect.objectContaining({ src_interface_id: 'src-1', dst_interface_id: 'dst-2', cable_length: 12, remark: 'original batch', force_override: false }), expect.objectContaining({ src_interface_id: 'src-2', dst_interface_id: 'dst-1', force_override: false })])
    const confirm = mocks.dialog.mock.calls[0][0].onPositiveClick
    await Promise.all([confirm(), confirm()])
    expect(mocks.createLinks).toHaveBeenCalledTimes(2)
    expect(mocks.createLinks.mock.calls[1]).toEqual(['A', original.map((item: any) => ({ ...item, force_override: true }))])
    expect(store.reloadByScopes).toHaveBeenCalledExactlyOnceWith('A', ['devices', 'links', 'bom', 'health'])
    expect(wrapper.emitted('saved')).toHaveLength(1)
  })

  it.each(['form', 'ports', 'project', 'new-submit', 'change-and-restore'] as const)('revokes an old link force confirmation after %s changes', async (change) => {
    const { state, store } = linkModal()
    await flushPromises()
    mocks.createLinks.mockRejectedValue(new Error('介质/模块校验失败'))
    await state.submitLinks()
    expect(mocks.createLinks).toHaveBeenCalledOnce()
    const confirm = mocks.dialog.mock.calls[0][0].onPositiveClick
    if (change === 'form') state.form.remark = 'new form'
    else if (change === 'ports') state.selectedDstPortIds = ['dst-2']
    else if (change === 'project') {
      store.loadingProject = true
      store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
      store.loadingProject = false
    } else if (change === 'new-submit') await state.submitLinks()
    else { state.form.remark = 'temporary'; state.form.remark = '' }
    const calls = mocks.createLinks.mock.calls.length
    await confirm()
    expect(mocks.createLinks).toHaveBeenCalledTimes(calls)
    expect(store.reloadByScopes).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
  })

  it('keeps a late A link-save response from refreshing, notifying or closing a reopened B modal', async () => {
    const { state, store, wrapper } = linkModal()
    await flushPromises()
    const request = deferred()
    mocks.createLinks.mockReturnValueOnce(request.promise)
    const saving = state.submitLinks()
    store.loadingProject = true
    store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    store.loadingProject = false
    await wrapper.setProps({ modelValue: false })
    await wrapper.setProps({ modelValue: true })
    await flushPromises()
    request.resolve({ created: 1 })
    await saving
    expect(state.linkSession.context.projectId).toBe('B')
    expect(state.saving).toBe(false)
    expect(store.reloadByScopes).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('saved')).toBeUndefined()
    expect(localStorage.getItem('lingtopo_last_link_parts_v1')).toBeNull()
  })

  it('edits annotation content without sending the coordinates captured before a later drag', async () => {
    const { state, store } = annotationModal()
    store.annotations[0].x = 90
    store.annotations[0].y = 100
    state.form.title = 'after'
    await state.handleSubmit()
    expect(mocks.updateAnnotation).toHaveBeenCalledOnce()
    const [pid, id, payload] = mocks.updateAnnotation.mock.calls[0]
    expect([pid, id, payload.title]).toEqual(['A', 'shared', 'after'])
    expect(payload).not.toHaveProperty('x')
    expect(payload).not.toHaveProperty('y')
  })

  it.each(['save', 'delete'] as const)('closes an A annotation session synchronously and ignores a late %s response in B', async (action) => {
    const { state, store, wrapper } = annotationModal()
    const request = deferred()
    const apiCall = action === 'save' ? mocks.updateAnnotation : mocks.deleteAnnotation
    apiCall.mockReturnValueOnce(request.promise)
    const saving = action === 'save' ? state.handleSubmit() : state.handleDelete()
    store.loadingProject = true
    expect(state.annotationSession).toBeNull()
    expect(wrapper.emitted('update:modelValue')?.at(-1)).toEqual([false])
    store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    store.annotations = [annotation()]
    store.loadingProject = false
    request.resolve({})
    await saving
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    await state.handleSubmit()
    expect(apiCall).toHaveBeenCalledOnce()
  })

  it('refuses to open a stale annotation while another project is loading', async () => {
    const store = useWorkspaceStore()
    store.loadingProject = true
    const { state, wrapper } = annotationModal()
    expect(state.annotationSession).toBeNull()
    expect(wrapper.emitted('update:modelValue')).toContainEqual([false])
    await state.handleSubmit()
    expect(mocks.updateAnnotation).not.toHaveBeenCalled()
  })

  it('sends the preview token and discards it on HTTP 409 until an explicit new preview', async () => {
    const { state } = batchModal()
    await flushPromises()
    mocks.applyBatchLinkUpdate.mockRejectedValueOnce({ status: 409, message: 'changed' })
    await state.applyBatchChanges(false)
    expect(mocks.applyBatchLinkUpdate.mock.calls[0]).toEqual(['A', expect.objectContaining({ preview_token: 'token-A', link_ids: ['link'] })])
    expect(state.previewToken).toBe('')
    expect(state.previewLinks).toEqual([])
    expect(state.previewStale).toBe(true)
    await state.applyBatchChanges(false)
    expect(mocks.applyBatchLinkUpdate).toHaveBeenCalledOnce()
    mocks.previewBatchLinkUpdate.mockResolvedValueOnce({ links: [{ id: 'link' }], count: 1, preview_token: 'token-new' })
    await state.runPreview()
    await state.applyBatchChanges(false)
    expect(mocks.applyBatchLinkUpdate.mock.calls[1][1].preview_token).toBe('token-new')
  })

  it('rejects an out-of-order preview and invalidates a changed filter immediately', async () => {
    const first = deferred()
    mocks.previewBatchLinkUpdate.mockReturnValueOnce(first.promise)
    const { state } = batchModal()
    state.filter.only_empty = true
    mocks.previewBatchLinkUpdate.mockResolvedValueOnce({ links: [{ id: 'new' }], count: 1, preview_token: 'new' })
    await state.runPreview()
    first.resolve({ links: [{ id: 'old' }], count: 1, preview_token: 'old' })
    await flushPromises()
    expect(state.previewToken).toBe('new')
    expect(state.previewLinks[0].id).toBe('new')
    state.filter.fiber_type = 'changed'
    expect(state.previewToken).toBe('')
    await state.applyBatchChanges(false)
    expect(mocks.applyBatchLinkUpdate).not.toHaveBeenCalled()
  })

  it('keeps a successful A apply response from refreshing or notifying B', async () => {
    const { state, store } = batchModal()
    await flushPromises()
    const request = deferred()
    mocks.applyBatchLinkUpdate.mockReturnValueOnce(request.promise)
    const applying = state.applyBatchChanges(false)
    store.loadingProject = true
    store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    store.loadingProject = false
    request.resolve({ affected_count: 1 })
    await applying
    expect(store.reloadProjectAll).not.toHaveBeenCalled()
    expect(mocks.success).not.toHaveBeenCalled()
    expect(state.batchSession).toBeNull()
  })
})
