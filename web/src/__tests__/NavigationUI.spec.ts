import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { nextTick, type Component } from 'vue'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import { startWorkspaceNavigation } from '@/router/workspaceNavigation'
import { NRadioGroup, NTabs } from 'naive-ui'
import WorkspaceShell from '@/views/WorkspaceShell.vue'
import LinkMatrixView from '@/views/workspace/LinkMatrixView.vue'
import ProjectSettingsView from '@/views/workspace/ProjectSettingsView.vue'
import BomCenterView from '@/views/workspace/BomCenterView.vue'
import RackStudioView from '@/views/workspace/RackStudioView.vue'
import DeviceCenterModal from '@/components/DeviceCenterModal.vue'
import BackupRecycleModal from '@/components/BackupRecycleModal.vue'
import ExportCenterModal from '@/components/ExportCenterModal.vue'
import { useNavigationStore } from '@/stores/navigation'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectCabinet, ProjectRegistry } from '@/types/models'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'navigation-ui-test',
  api: {
    getProjectSettings: vi.fn().mockResolvedValue({ regions: [], rooms: [] }),
    getProject: vi.fn().mockResolvedValue(null),
    listRecycleBin: vi.fn().mockResolvedValue([]),
    listBackups: vi.fn().mockResolvedValue([]),
    listExportHistory: vi.fn().mockResolvedValue([])
  }
}))
vi.mock('naive-ui', async (original) => ({
  ...(await original<typeof import('naive-ui')>()),
  useMessage: () => ({ success: vi.fn(), warning: vi.fn(), error: vi.fn() }),
  useDialog: () => ({ warning: vi.fn(), info: vi.fn() }),
  useNotification: () => ({ warning: vi.fn(), success: vi.fn() })
}))
vi.mock('@/views/workspace/TopologyStudioView.vue', () => ({
  default: { name: 'TopologyStudioView', template: '<div />' }
}))

const mounted: ReturnType<typeof shallowMount>[] = []
const navigationControllers: ReturnType<typeof startWorkspaceNavigation>[] = []
function mountUI(component: Component, props: Record<string, unknown> = {}) {
  const wrapper = shallowMount(component, {
    props,
    global: {
      renderStubDefaultSlot: true,
      stubs: {
        Pagination: { inheritAttrs: false, template: '<div />' },
        Button: { emits: ['click'], template: `<button @click="$emit('click')"><slot /></button>` }
      }
    }
  })
  mounted.push(wrapper)
  return wrapper
}
function cabinet(room: string): ProjectCabinet {
  return {
    id: room, region: 'R', room, cabinet: room + '-01', total_u: 42, sort_order: 0,
    remark: '', used_u: 0, device_count: 0, has_conflict: false, conflicts: [], devices: []
  }
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  localStorage.clear()
  const store = useWorkspaceStore()
  store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as ProjectRegistry
  store.projectSettings.setup_completed = true
})
afterEach(() => {
  navigationControllers.splice(0).forEach((controller) => controller.dispose())
  mounted.splice(0).forEach((wrapper) => wrapper.unmount())
  vi.restoreAllMocks()
})

describe('navigation selection in workspace UI', () => {
  it.each([
    { component: LinkMatrixView, field: 'linkTab', selected: 'oob', label: 'OOB 管理矩阵', selector: '.sub-pill', first: 'links' },
    { component: ProjectSettingsView, field: 'settingsTab', selected: 'health', label: '自检', selector: '.st-pill', first: 'meta' },
    { component: BomCenterView, field: 'bomTab', selected: 'cables', label: '线缆与跨机房统计', selector: '.bom-pill', first: 'procurement' }
  ] as const)('$field restores the selected tab and writes user changes back', async ({ component, field, selected, label, selector, first }) => {
    const navigation = useNavigationStore()
    navigation.$patch({ [field]: selected })
    const wrapper = mountUI(component)
    await flushPromises()
    expect(wrapper.get(selector + '.active').text()).toContain(label)

    await wrapper.findAll(selector)[0]!.trigger('click')
    expect(navigation[field]).toBe(first)
    navigation.$patch({ [field]: selected })
    await nextTick()
    expect(wrapper.get(selector + '.active').text()).toContain(label)
  })

  it.each([
    { component: BackupRecycleModal, field: 'backupTab', selected: 'diff', next: 'backups' },
    { component: ExportCenterModal, field: 'exportTab', selected: 'history', next: 'drawings' }
  ] as const)('$field survives closing and reopening its modal', async ({ component, field, selected, next }) => {
    const navigation = useNavigationStore()
    navigation.$patch({ [field]: selected })
    const wrapper = mountUI(component, {
      modelValue: true,
      ...(component === ExportCenterModal
        ? { capturePNG: async () => '', captureSVG: async () => '' }
        : {})
    })
    await flushPromises()
    expect(wrapper.getComponent(NTabs).props('value')).toBe(selected)

    wrapper.getComponent(NTabs).vm.$emit('update:value', next)
    await nextTick()
    expect(navigation[field]).toBe(next)
    await wrapper.setProps({ modelValue: false })
    await wrapper.setProps({ modelValue: true })
    expect(wrapper.getComponent(NTabs).props('value')).toBe(next)
  })

  it('restores the catalog media subtab and propagates both tab controls', async () => {
    const navigation = useNavigationStore()
    navigation.catalogTab = 'media'
    navigation.catalogMediaTab = 'fibers'
    const wrapper = mountUI(DeviceCenterModal, { modelValue: true })
    expect(wrapper.getComponent(NTabs).props('value')).toBe('media')
    expect(wrapper.getComponent(NRadioGroup).props('value')).toBe('fibers')
    expect(wrapper.text()).toContain('新增自定义光纤/线缆')

    wrapper.getComponent(NRadioGroup).vm.$emit('update:value', 'optics')
    await nextTick()
    expect(navigation.catalogMediaTab).toBe('optics')
    expect(wrapper.text()).toContain('新增自定义光模块')
    wrapper.getComponent(NTabs).vm.$emit('update:value', 'aliases')
    await nextTick()
    expect(navigation.catalogTab).toBe('aliases')
    navigation.catalogTab = 'cards'
    await nextTick()
    expect(wrapper.getComponent(NTabs).props('value')).toBe('cards')
  })

  it('replaces panels and ignores a delayed close from a replaced modal', async () => {
    const navigation = useNavigationStore()
    navigation.panel = 'backups'
    const wrapper = mountUI(WorkspaceShell)
    await flushPromises()
    const initiallyOpenBackup = wrapper.getComponent(BackupRecycleModal)
    expect(initiallyOpenBackup.props('modelValue')).toBe(true)
    initiallyOpenBackup.vm.$emit('update:modelValue', false)
    expect(navigation.panel).toBe('')
    await nextTick()

    await wrapper.findAll('button').find((button) => button.text() === '快照/回收站')!.trigger('click')
    const backup = wrapper.getComponent(BackupRecycleModal)
    expect(backup.props('modelValue')).toBe(true)
    expect(wrapper.findComponent(ExportCenterModal).exists()).toBe(false)

    await wrapper.findAll('button').find((button) => button.text() === '交付与导出中心')!.trigger('click')
    const exports = wrapper.getComponent(ExportCenterModal)
    expect(navigation.panel).toBe('export')
    expect(backup.props('modelValue')).toBe(false)
    expect(exports.props('modelValue')).toBe(true)
    backup.vm.$emit('update:modelValue', false)
    expect(navigation.panel).toBe('export')

    await wrapper.findAll('button').find((button) => button.text() === '快照/回收站')!.trigger('click')
    expect(navigation.panel).toBe('backups')
    exports.vm.$emit('update:modelValue', false)
    expect(navigation.panel).toBe('backups')
    navigation.panel = 'catalog'
    backup.vm.$emit('update:modelValue', false)
    exports.vm.$emit('update:modelValue', false)
    expect(navigation.panel).toBe('catalog')

    navigation.panel = 'export'
    exports.vm.$emit('update:modelValue', false)
    expect(navigation.panel).toBe('')
  })

  it('keeps a deep-linked room while loading, then supports room changes and removal', async () => {
    const store = useWorkspaceStore()
    const navigation = useNavigationStore()
    store.currentProject = null
    navigation.rackRoom = 'DC-B'
    const wrapper = mountUI(RackStudioView)
    expect(navigation.rackRoom).toBe('DC-B')

    store.loadingProject = true
    store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as ProjectRegistry
    store.racks = [cabinet('DC-A')]
    await nextTick()
    expect(navigation.rackRoom).toBe('DC-B')
    store.racks = [cabinet('DC-A'), cabinet('DC-B')]
    store.loadingProject = false
    await nextTick()
    expect(navigation.rackRoom).toBe('DC-B')
    expect(wrapper.get('.rm-pill.active').text()).toBe('DC-B')

    await wrapper.findAll('.rm-pill').find((button) => button.text() === 'DC-A')!.trigger('click')
    expect(navigation.rackRoom).toBe('DC-A')
    store.racks = [cabinet('DC-B')]
    await nextTick()
    expect(navigation.rackRoom).toBe('')
    expect(wrapper.get('.rm-pill.active').text()).toContain('全部机房')
  })

  it('clears an invalid room only once the project has finished loading', async () => {
    const store = useWorkspaceStore()
    const navigation = useNavigationStore()
    store.loadingProject = true
    navigation.rackRoom = 'missing-room'
    const wrapper = mountUI(RackStudioView)
    await nextTick()
    expect(navigation.rackRoom).toBe('missing-room')
    store.loadingProject = false
    await nextTick()
    expect(navigation.rackRoom).toBe('')
    expect(wrapper.get('.rm-pill.active').text()).toContain('全部机房')
  })
})

describe('rack URL navigation with the real UI consumer', () => {
  const originalScrollIntoView = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'scrollIntoView')
  beforeEach(() => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() })
  })
  afterEach(() => {
    if (originalScrollIntoView) {
      Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', originalScrollIntoView)
    } else Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView')
  })

  async function setupRackRoute() {
    const store = useWorkspaceStore()
    const navigation = useNavigationStore()
    store.globalLoaded = true
    store.racks = [cabinet('DC-A'), cabinet('DC-B')]
    const history = createMemoryHistory()
    const router = createAppRouter(history)
    await router.push('/projects/A/racks?room=DC-A')
    const wrapper = mountUI(RackStudioView)
    const controller = startWorkspaceNavigation(router, store, navigation, vi.fn())
    navigationControllers.push(controller)
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(wrapper.get('.rm-pill.active').text()).toBe('DC-A')
    expect(wrapper.findAll('.rack-column')).toHaveLength(1)
    return { store, navigation, router, history, wrapper }
  }

  it('keeps a highlighted cabinet in another room visible after the controller applies the route', async () => {
    const { store, navigation, router, wrapper } = await setupRackRoute()

    expect(await store.navigateToView('racks', { highlightCabinetId: 'DC-B' })).toBe(true)
    await flushPromises()

    expect(store.pendingIntent).toBeNull()
    expect(navigation.rackRoom).toBe('DC-B')
    expect(wrapper.get('.rm-pill.active').text()).toBe('DC-B')
    expect(wrapper.findAll('.rack-column')).toHaveLength(1)
    expect(wrapper.get('.rack-column.highlighted .cab-title-block strong').text()).toBe('DC-B · DC-B-01')
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/racks?room=DC-B')
    await nextTick()
    expect(wrapper.get('.rack-column.highlighted .cab-title-block strong').text()).toBe('DC-B · DC-B-01')
  })

  it('keeps a multi-room rack selection when reconciling the URL', async () => {
    const { navigation, router, wrapper } = await setupRackRoute()

    navigation.rackRoom = '["DC-A","DC-B"]'
    await flushPromises()

    expect(router.currentRoute.value.query.room).toBe('["DC-A","DC-B"]')
    expect(wrapper.findAll('.rm-pill.active').map((pill) => pill.text())).toEqual(['DC-A', 'DC-B'])
    expect(wrapper.findAll('.rack-column')).toHaveLength(2)
  })

  it('replaces an invalid external room after UI validation without adding a history entry', async () => {
    const { navigation, router, history, wrapper } = await setupRackRoute()
    const push = vi.spyOn(history, 'push')
    const replace = vi.spyOn(history, 'replace')

    await router.push('/projects/A/racks?room=missing-room')
    await flushPromises()

    expect(navigation.rackRoom).toBe('')
    expect(wrapper.get('.rm-pill.active').text()).toContain('全部机房')
    expect(wrapper.findAll('.rack-column')).toHaveLength(2)
    expect(router.currentRoute.value.query.room).toBeUndefined()
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/racks')
    expect(push).toHaveBeenCalledTimes(1)
    expect(replace).toHaveBeenCalledTimes(1)

    router.back()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/racks?room=DC-A')
    expect(wrapper.get('.rm-pill.active').text()).toBe('DC-A')
    expect(wrapper.findAll('.rack-column')).toHaveLength(1)
  })
})
