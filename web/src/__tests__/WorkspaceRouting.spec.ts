import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { flushPromises } from '@vue/test-utils'
import { createAppRouter } from '@/router'
import { startWorkspaceNavigation } from '@/router/workspaceNavigation'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import type { ProjectRegistry } from '@/types/models'

const api = vi.hoisted(() => ({
  getProject: vi.fn(), getProjectSnapshot: vi.fn(), listProjects: vi.fn(),
  getSystemInfo: vi.fn(), listInterfaceTypes: vi.fn(), listTemplates: vi.fn(),
  listLinecards: vi.fn(), listOpticModules: vi.fn(), listFiberTypes: vi.fn(), listPortAliases: vi.fn()
}))
vi.mock('@/api/client', () => ({ api, CLIENT_ID: 'routing-test' }))
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

const project = (id: string): ProjectRegistry => ({
  id, name: id, db_filename: id + '.ltopo', project_code: '', customer: '', author: '',
  version: '', description: '', device_count: 0, link_count: 0, last_opened_at: '', created_at: '', updated_at: ''
})
const snapshot = (id: string) => ({ project: project(id), devices: [], links: [], racks: [], canvas: null, settings: null })
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((yes, no) => { resolve = yes; reject = no })
  return { promise, resolve, reject }
}
const controllers: ReturnType<typeof startWorkspaceNavigation>[] = []
const stores: ReturnType<typeof useWorkspaceStore>[] = []

async function setup(path: string, bootstrap = true) {
  const router = createAppRouter(createMemoryHistory())
  await router.push(path)
  const store = useWorkspaceStore()
  const nav = useNavigationStore()
  store.globalLoaded = bootstrap
  const notice = vi.fn()
  const controller = startWorkspaceNavigation(router, store, nav, notice)
  controllers.push(controller)
  stores.push(store)
  return { router, store, nav, notice, controller }
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  api.getProject.mockImplementation(async (id: string) => project(id))
  api.getProjectSnapshot.mockImplementation(async (id: string) => snapshot(id))
  api.listProjects.mockResolvedValue([])
  api.getSystemInfo.mockResolvedValue({})
  for (const name of ['listInterfaceTypes', 'listTemplates', 'listLinecards', 'listOpticModules', 'listFiberTypes', 'listPortAliases'] as const) api[name].mockResolvedValue([])
  vi.stubGlobal('WebSocket', class {
    static OPEN = 1
    static CONNECTING = 0
    readyState = 1
    onclose = null
    close() {}
  })
})
afterEach(() => {
  controllers.splice(0).forEach(controller => controller.dispose())
  stores.splice(0).forEach(store => store.$dispose())
  vi.unstubAllGlobals()
})

describe('workspace URL restoration and navigation', () => {
  it('restores project, child tab and panel only after loading the project snapshot', async () => {
    const { router, store, nav, controller } = await setup('/projects/P/links?tab=oob&panel=backups&panelTab=diff')
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(controller.initializing.value).toBe(false)
    expect(store.currentProject?.id).toBe('P')
    expect(store.activeView).toBe('links')
    expect(nav.linkTab).toBe('oob')
    expect(nav.panel).toBe('backups')
    expect(nav.backupTab).toBe('diff')
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/links?tab=oob&panel=backups&panelTab=diff')
  })

  it('restores the dedicated export view and its tab directly', async () => {
    const { router, store, nav, controller } = await setup('/projects/P/export?tab=history')
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(store.currentProject?.id).toBe('P')
    expect(store.activeView).toBe('export')
    expect(nav.exportTab).toBe('history')
    expect(nav.panel).toBe('')
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/export?tab=history')
  })

  it('redirects legacy ?panel=export bookmarks to the dedicated export view', async () => {
    const { router, store, nav, controller } = await setup('/projects/P/links?tab=oob&panel=export&panelTab=history')
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(store.currentProject?.id).toBe('P')
    expect(store.activeView).toBe('export')
    expect(nav.exportTab).toBe('history')
    expect(nav.panel).toBe('')
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/export?tab=history')
  })

  it('waits for global bootstrap while preserving the requested page', async () => {
    const pending = deferred<object>()
    api.getSystemInfo.mockReturnValueOnce(pending.promise)
    const { router, store, controller } = await setup('/projects/P/settings?tab=rules', false)
    const restoring = controller.retry()
    await flushPromises()
    expect(controller.initializing.value).toBe(true)
    expect(store.currentProject).toBeNull()
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/settings?tab=rules')
    pending.resolve({})
    await restoring
    expect(store.activeView).toBe('settings')
  })

  it('keeps a deep link after bootstrap failure and recovers on retry', async () => {
    api.getSystemInfo.mockRejectedValueOnce(new Error('network offline'))
    const { router, store, nav, controller } = await setup('/projects/P/bom?tab=cables', false)
    await controller.retry()
    expect(controller.error.value).toBe('network offline')
    expect(store.currentProject).toBeNull()
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/bom?tab=cables')
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(store.activeView).toBe('bom')
    expect(nav.bomTab).toBe('cables')
  })

  it('preserves a project URL on a temporary snapshot failure', async () => {
    api.getProjectSnapshot.mockRejectedValueOnce(Object.assign(new Error('service restarting'), { status: 503 }))
    const { router, store, controller } = await setup('/projects/P/devices')
    await controller.retry()
    expect(controller.error.value).toBe('service restarting')
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/devices')
    await controller.retry()
    expect(store.activeView).toBe('devices')
    expect(controller.error.value).toBe('')
  })

  it('falls back to the hub only for an actual missing project', async () => {
    api.getProject.mockRejectedValueOnce(Object.assign(new Error('not found'), { status: 404 }))
    const { router, store, notice, controller } = await setup('/projects/missing/racks')
    await controller.retry()
    expect(controller.error.value).toBe('')
    expect(store.currentProject).toBeNull()
    expect(router.currentRoute.value.fullPath).toBe('/projects')
    expect(notice).toHaveBeenCalledWith('warning', expect.stringContaining('不存在'))
  })

  it('canonicalizes unknown views and query parameters without losing the project', async () => {
    const { router, store, controller } = await setup('/projects/P/unknown?tab=ports&token=secret')
    await controller.retry()
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/topology')
    expect(store.currentProject?.id).toBe('P')
    expect(store.activeView).toBe('topology')
  })

  it('restores the most recent address edited during slow cold startup', async () => {
    const pending = deferred<ProjectRegistry>()
    api.getProject.mockImplementationOnce(() => pending.promise)
    const { router, store, nav, controller } = await setup('/projects/A/devices')
    const restoring = controller.retry()
    await flushPromises()
    await router.push('/projects/B/settings?tab=health')
    pending.resolve(project('A'))
    await restoring
    expect(store.currentProject?.id).toBe('B')
    expect(store.activeView).toBe('settings')
    expect(nav.settingsTab).toBe('health')
  })

  it.each([404, 500])('ignores an obsolete startup failure (%s) and restores the latest URL', async status => {
    const pending = deferred<ProjectRegistry>()
    api.getProject.mockImplementationOnce(() => pending.promise)
    const { router, store, controller } = await setup('/projects/A/devices')
    const restoring = controller.retry()
    await flushPromises()
    await router.push('/projects/B/bom?tab=cables')
    pending.reject(Object.assign(new Error('old A failure'), { status }))
    await restoring
    expect(controller.error.value).toBe('')
    expect(store.currentProject?.id).toBe('B')
    expect(store.activeView).toBe('bom')
    expect(router.currentRoute.value.fullPath).toBe('/projects/B/bom?tab=cables')
  })

  it('routes existing store commands and one-shot intents through the same address', async () => {
    const { router, store, nav, controller } = await setup('/projects')
    await controller.retry()
    expect(await store.openProject('P')).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/topology')
    expect(await store.navigateToView('links', { linkSubTab: 'ports', deviceFilterId: 'D' })).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/links?tab=ports')
    expect(nav.linkTab).toBe('ports')
    expect(store.consumeViewIntent()).toMatchObject({ deviceFilterId: 'D' })
    expect(store.consumeViewIntent()).toBeNull()
    expect(await store.navigateToView('racks', { rackRoom: '机房 A' })).toBe(true)
    expect(router.currentRoute.value.query.room).toBe('机房 A')
    expect(await store.closeCurrentProject()).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/projects')
  })

  it('writes tabs and panels to history and restores them with Back and Forward', async () => {
    const { router, nav, controller } = await setup('/projects/P/links')
    await controller.retry()
    nav.linkTab = 'oob'
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/links?tab=oob')
    nav.panel = 'backups'
    nav.backupTab = 'diff'
    await flushPromises()
    expect(router.currentRoute.value.query).toMatchObject({ tab: 'oob', panel: 'backups', panelTab: 'diff' })
    router.back()
    await flushPromises()
    expect(nav.panel).toBe('')
    expect(nav.linkTab).toBe('oob')
    router.forward()
    await flushPromises()
    expect(nav.panel).toBe('backups')
    expect(nav.backupTab).toBe('diff')
  })

  it('rejects page and project navigation when inspector edits deny leaving', async () => {
    const { router, store, controller } = await setup('/projects/P/devices')
    await controller.retry()
    await store.openInspector('D')
    store.registerInspectorLeaveGuard(async () => false)
    expect(await store.navigateToView('bom')).toBe(false)
    expect(await store.openProject('Q')).toBe(false)
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/devices')
    expect(store.currentProject?.id).toBe('P')
    expect(store.activeView).toBe('devices')
    expect(store.inspectorVisible).toBe(true)
  })

  it('also protects browser Back from leaving an unsaved inspector', async () => {
    const { router, store, controller } = await setup('/projects/P/topology')
    await controller.retry()
    await store.navigateToView('devices')
    await store.openInspector('D')
    store.registerInspectorLeaveGuard(async () => false)
    router.back()
    await flushPromises()
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/devices')
    expect(store.activeView).toBe('devices')
    expect(store.inspectorVisible).toBe(true)
  })

  it('retains the current project and URL when canvas persistence fails', async () => {
    const { router, store, notice, controller } = await setup('/projects/P/topology')
    await controller.retry()
    store.registerCanvasPersistence({ flush: async () => { throw new Error('save failed') }, mergeDevices: (_pid, rows) => rows, mergeAnnotations: (_pid, rows) => rows })
    expect(await store.openProject('Q')).toBe(false)
    expect(router.currentRoute.value.fullPath).toBe('/projects/P/topology')
    expect(store.currentProject?.id).toBe('P')
    expect(notice).toHaveBeenCalledWith('error', 'save failed')
  })

  it('saves the previous canvas both before and after loading another project', async () => {
    const { store, controller } = await setup('/projects/P/topology')
    await controller.retry()
    const flush = vi.fn(async () => {})
    store.registerCanvasPersistence({ flush, mergeDevices: (_pid, rows) => rows, mergeAnnotations: (_pid, rows) => rows })
    await store.openProject('Q')
    expect(flush.mock.calls).toEqual([['P'], ['P']])
  })

  it('does not allow an older project request to overwrite a newer navigation', async () => {
    const pending = deferred<ProjectRegistry>()
    const { router, store, controller } = await setup('/projects/A/devices')
    await controller.retry()
    api.getProject.mockImplementationOnce(() => pending.promise)
    const older = store.openProject('B')
    await flushPromises()
    expect(await store.openProject('C')).toBe(true)
    pending.resolve(project('B'))
    expect(await older).toBe(false)
    expect(store.currentProject?.id).toBe('C')
    expect(router.currentRoute.value.fullPath).toBe('/projects/C/topology')
    await store.navigateToView('settings', { settingsTab: 'meta' })
    expect(router.currentRoute.value.fullPath).toBe('/projects/C/settings?tab=meta')
  })

  it('does not revive an older transition after its inspector confirmation resolves late', async () => {
    const pending = deferred<boolean>()
    const { router, store, controller } = await setup('/projects/A/devices')
    await controller.retry()
    await store.openInspector('D')
    store.registerInspectorLeaveGuard(vi.fn().mockImplementationOnce(() => pending.promise).mockResolvedValue(true))
    const older = store.openProject('B')
    await flushPromises()
    expect(await store.openProject('C')).toBe(true)
    pending.resolve(true)
    expect(await older).toBe(false)
    expect(store.currentProject?.id).toBe('C')
    expect(router.currentRoute.value.fullPath).toBe('/projects/C/topology')
    expect(api.getProject).not.toHaveBeenCalledWith('B', true)
  })

  it('cancels a slow pending project switch when reselecting the visible page', async () => {
    const pending = deferred<ProjectRegistry>()
    const { router, store, controller } = await setup('/projects/A/topology')
    await controller.retry()
    api.getProject.mockImplementationOnce(() => pending.promise)
    const older = store.openProject('B')
    await flushPromises()
    expect(await store.navigateToView('topology')).toBe(true)
    pending.resolve(project('B'))
    expect(await older).toBe(false)
    expect(store.currentProject?.id).toBe('A')
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/topology')
  })

  it('does not apply an obsolete health-panel confirmation to the latest page', async () => {
    const pending = deferred<boolean>()
    const { router, store, controller } = await setup('/projects/A/topology')
    await controller.retry()
    await store.openInspector('D')
    store.registerInspectorLeaveGuard(() => pending.promise)
    const older = router.push('/projects/A/topology?health=1')
    await flushPromises()
    expect(await store.navigateToView('topology')).toBe(true)
    pending.resolve(true)
    await older
    await flushPromises()
    expect(store.healthPanelOpen).toBe(false)
    expect(store.inspectorVisible).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/topology')
  })

  it('does not close the current inspector after an obsolete project confirmation', async () => {
    const pending = deferred<boolean>()
    const { router, store, controller } = await setup('/projects/A/topology')
    await controller.retry()
    await store.openInspector('D')
    store.registerInspectorLeaveGuard(() => pending.promise)
    const older = store.openProject('B')
    await flushPromises()
    expect(await store.navigateToView('topology')).toBe(true)
    pending.resolve(true)
    expect(await older).toBe(false)
    expect(store.currentProject?.id).toBe('A')
    expect(store.inspectorVisible).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/projects/A/topology')
    expect(api.getProject).not.toHaveBeenCalledWith('B', true)
  })

  it('restores the self-check panel without reapplying any saved canvas layout', async () => {
    const { store, controller } = await setup('/projects/P/topology?health=1')
    await controller.retry()
    expect(store.healthPanelOpen).toBe(true)
    expect(api.getProjectSnapshot).toHaveBeenCalledOnce()
  })
})
