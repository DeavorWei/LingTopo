import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick } from 'vue'
import ProjectTagManager from '@/components/common/ProjectTagManager.vue'
import BatchCreateDevicesModal from '@/components/BatchCreateDevicesModal.vue'
import DeviceInspectorPanel from '@/components/common/DeviceInspectorPanel.vue'
import ExcelImportPreviewModal from '@/components/ExcelImportPreviewModal.vue'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice } from '@/types/models'

const messages = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn() }))
vi.mock('naive-ui', async () => {
  const actual = await vi.importActual('naive-ui')
  return { ...actual, useMessage: () => messages, useNotification: () => messages, useDialog: () => ({ warning: vi.fn() }) }
})
vi.mock('@/api/client', () => ({ CLIENT_ID: 'tag-test', api: {
  renameProjectTag: vi.fn(), removeProjectTag: vi.fn(), updateProjectSettings: vi.fn(),
  previewBatchCreateDevices: vi.fn(), batchCreateDevices: vi.fn(), updateDevice: vi.fn(),
  listDeviceInterfaces: vi.fn().mockResolvedValue([])
} }))

const wrappers: VueWrapper[] = []
function keep<T extends VueWrapper>(wrapper: T): T { wrappers.push(wrapper); return wrapper }
function state(wrapper: VueWrapper) { return (wrapper.vm as any).$.setupState }
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (cause: Error) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
function device(tags = ['LAN']): ProjectDevice {
  return { id: 'd1', hostname: 'SW1', tags, form_factor: 'fixed', category: 'Switch', chassis_cards: [], lpu_slots: [] } as unknown as ProjectDevice
}
function setupProject() {
  const store = useWorkspaceStore()
  store.currentProject = { id: 'pA', name: 'A' } as any
  store.devices = [device()]
  return store
}
function switchProject(store: ReturnType<typeof useWorkspaceStore>) {
  store.loadingProject = true
  store.currentProject = { id: 'pB', name: 'B' } as any
  store.devices = [device(['B-tag'])]
  store.loadingProject = false
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.clearAllMocks()
  setActivePinia(createPinia())
  vi.mocked(api.previewBatchCreateDevices).mockResolvedValue({ rows: [] } as any)
})
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount())
  vi.useRealTimers()
})

describe('project tag management ownership', () => {
  it('renames for the captured project and suppresses stale refreshes and messages', async () => {
    const store = setupProject()
    const reload = vi.spyOn(store, 'reloadByScopes').mockResolvedValue()
    const pending = deferred<{ updated_count: number }>()
    vi.mocked(api.renameProjectTag).mockReturnValue(pending.promise)
    const wrapper = keep(shallowMount(ProjectTagManager, { props: { show: true } }))
    state(wrapper).names.LAN = 'Core'
    const operation = state(wrapper).renameTag('LAN')
    expect(api.renameProjectTag).toHaveBeenCalledWith('pA', 'LAN', 'Core')
    switchProject(store)
    await nextTick()
    pending.resolve({ updated_count: 1 })
    await operation
    expect(reload).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('update:show')).toBeUndefined()
    expect(state(wrapper).busy).toBe(false)
  })

  it('changes only tag_colors while preserving other colors and global settings', async () => {
    const store = setupProject()
    store.projectSettings.tag_colors = { lan: '#123456', WAN: '#654321' }
    store.projectSettings.default_room = 'A机房'
    const reload = vi.spyOn(store, 'reloadByScopes').mockResolvedValue()
    vi.mocked(api.updateProjectSettings).mockResolvedValue(store.projectSettings)
    const wrapper = keep(shallowMount(ProjectTagManager, { props: { show: true } }))
    state(wrapper).colors.LAN = '#abcdef'
    await state(wrapper).saveColor('LAN')
    expect(api.updateProjectSettings).toHaveBeenLastCalledWith('pA', { tag_colors: { LAN: '#abcdef', WAN: '#654321' } })
    expect(store.projectSettings.default_room).toBe('A机房')
    expect(reload).toHaveBeenCalledWith('pA', ['project', 'devices', 'canvas'])
    await state(wrapper).saveColor('LAN', true)
    expect(api.updateProjectSettings).toHaveBeenLastCalledWith('pA', { tag_colors: { WAN: '#654321' } })
  })

  it('saves and clears the first color for a legal __proto__ tag as an own data property', async () => {
    const store = setupProject()
    store.devices = [device(['__proto__'])]
    store.projectSettings.tag_colors = { WAN: '#654321' }
    vi.spyOn(store, 'reloadByScopes').mockResolvedValue()
    vi.mocked(api.updateProjectSettings).mockResolvedValue(store.projectSettings)
    const wrapper = keep(shallowMount(ProjectTagManager, { props: { show: true } }))
    state(wrapper).colors.__proto__ = '#abcdef'
    await state(wrapper).saveColor('__proto__')
    const [projectId, payload] = vi.mocked(api.updateProjectSettings).mock.lastCall!
    expect(projectId).toBe('pA')
    expect(Object.prototype.hasOwnProperty.call(payload.tag_colors, '__proto__')).toBe(true)
    expect(payload.tag_colors?.__proto__).toBe('#abcdef')
    expect(JSON.parse(JSON.stringify(payload))).toEqual({ tag_colors: Object.fromEntries([['WAN', '#654321'], ['__proto__', '#abcdef']]) })
    await state(wrapper).saveColor('__proto__', true)
    expect(api.updateProjectSettings).toHaveBeenLastCalledWith('pA', { tag_colors: { WAN: '#654321' } })
  })

  it('rejects stale errors after closing and supports captured-project removal', async () => {
    const store = setupProject()
    const pending = deferred<{ updated_count: number }>()
    vi.mocked(api.removeProjectTag).mockReturnValue(pending.promise)
    const wrapper = keep(shallowMount(ProjectTagManager, { props: { show: true } }))
    const operation = state(wrapper).removeTag('LAN')
    expect(api.removeProjectTag).toHaveBeenCalledWith('pA', 'LAN')
    await wrapper.setProps({ show: false })
    pending.reject(new Error('old project failed'))
    await operation
    expect(messages.error).not.toHaveBeenCalled()
  })
})

describe('batch and inspector tag entry', () => {
  it('sends normalized batch-wide tags and previews matching tag capsules', async () => {
    const store = setupProject()
    vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
    vi.mocked(api.batchCreateDevices).mockResolvedValue({ created_count: 2, auto_placed_count: 0 } as any)
    const wrapper = keep(shallowMount(BatchCreateDevicesModal, { props: { modelValue: true } }))
    const vm = state(wrapper)
    Object.assign(vm.cfg, { template_id: 'tpl', count: 2, tags: [' LAN ', 'lan', 'WAN'] })
    await vm.refreshServerPreview()
    expect(api.previewBatchCreateDevices).toHaveBeenCalledWith('pA', expect.objectContaining({ tags: ['LAN', 'WAN'] }))
    await vm.submitBatch()
    expect(api.batchCreateDevices).toHaveBeenCalledWith('pA', expect.objectContaining({ tags: ['LAN', 'WAN'], items: expect.arrayContaining([expect.objectContaining({ hostname: 'ACC-SW-01' })]) }))
    const column = vm.previewColumns.find((col: any) => col.key === 'tags')
    expect(column.render(vm.previewRows[0]).type).toBe(DeviceTagBadges)
  })

  it('ignores preview and create completions after a project switch', async () => {
    const store = setupProject()
    const reload = vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
    const preview = deferred<any>()
    const creation = deferred<any>()
    vi.mocked(api.previewBatchCreateDevices).mockReturnValue(preview.promise)
    vi.mocked(api.batchCreateDevices).mockReturnValue(creation.promise)
    const wrapper = keep(shallowMount(BatchCreateDevicesModal, { props: { modelValue: true } }))
    Object.assign(state(wrapper).cfg, { template_id: 'tpl', count: 1, tags: ['LAN'] })
    const previewOperation = state(wrapper).refreshServerPreview()
    const createOperation = state(wrapper).submitBatch()
    switchProject(store)
    await nextTick()
    preview.resolve({ rows: [{ issue: 'old-project conflict' }] })
    creation.resolve({ created_count: 1, auto_placed_count: 0 })
    await Promise.all([previewOperation, createOperation])
    expect(state(wrapper).serverPreview).toBeNull()
    expect(state(wrapper).cfg.tags).toEqual([])
    expect(reload).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
  })

  it('includes inspector tags in saves and rejects stale project responses', async () => {
    const store = setupProject()
    const reload = vi.spyOn(store, 'reloadProjectAll').mockResolvedValue()
    store.inspectorDeviceId = 'd1'
    store.inspectorVisible = true
    const pending = deferred<any>()
    vi.mocked(api.updateDevice).mockReturnValue(pending.promise)
    const wrapper = keep(shallowMount(DeviceInspectorPanel, { props: { mode: 'docked' } }))
    state(wrapper).draft.tags = ['LAN', 'MGMT']
    const operation = state(wrapper).saveDeviceInfo()
    expect(api.updateDevice).toHaveBeenCalledWith('pA', 'd1', expect.objectContaining({ tags: ['LAN', 'MGMT'] }))
    switchProject(store)
    await nextTick()
    pending.resolve({ device: device(['old result']) })
    expect(await operation).toBe(false)
    expect(reload).not.toHaveBeenCalled()
    expect(messages.success).not.toHaveBeenCalled()
    expect(state(wrapper).draft.tags).toEqual(['B-tag'])
  })

  it('renders Excel preview tags through the shared badges component', () => {
    setupProject()
    const wrapper = keep(shallowMount(ExcelImportPreviewModal, { props: { modelValue: true, preview: null } }))
    const col = state(wrapper).columns.find((column: any) => column.key === 'tags')
    const rendered = col.render({ tags: ['LAN', 'WAN'] })
    expect(rendered.type).toBe(DeviceTagBadges)
    expect(rendered.props.tags).toEqual(['LAN', 'WAN'])
  })
})
