import { nextTick, ref, watch } from 'vue'
import { isNavigationFailure, type RouteLocationNormalized, type Router } from 'vue-router'
import { useWorkspaceStore, type WorkspaceViewIntent, type WorkspaceViewKey } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { defaultTab, hubLocation, locationToRoute, readLocation, type AppLocation, type BackupTab, type BomTab, type CatalogTab, type ExportTab, type LinkTab, type NetworkTab, type SettingsTab } from './location'

type Notice = (kind: 'error' | 'warning', text: string) => void

// Installed only after AuthGate allows the workspace to mount. The same loader
// serves startup, links, application commands and browser history navigation.
export function startWorkspaceNavigation(
  router: Router,
  store: ReturnType<typeof useWorkspaceStore>,
  nav: ReturnType<typeof useNavigationStore>,
  notice: Notice
) {
  const initializing = ref(true)
  const error = ref('')
  let ready = false
  let applying = false
  let disposed = false
  let sequence = 0
  const routeSequences = new WeakMap<object, number>()
  let command: { path: string; intent?: WorkspaceViewIntent } | null = null

  function fromState(): AppLocation {
    const view = store.activeView
    const panel = nav.panel
    return {
      projectId: store.currentProject?.id || null, view,
      tab: view === 'links' ? nav.linkTab : view === 'network' ? nav.networkTab : view === 'settings' ? nav.settingsTab : view === 'bom' ? nav.bomTab : view === 'export' ? nav.exportTab : '',
      room: view === 'racks' ? nav.rackRoom : '',
      panel,
      panelTab: panel === 'catalog' ? nav.catalogTab : panel === 'backups' ? nav.backupTab : '',
      mediaTab: nav.catalogMediaTab, health: Boolean(store.currentProject && store.healthPanelOpen)
    }
  }

  function writeState(target: AppLocation) {
    nav.linkTab = target.view === 'links' ? target.tab as LinkTab : 'links'
    nav.networkTab = target.view === 'network' ? target.tab as NetworkTab : 'vrfs'
    nav.settingsTab = target.view === 'settings' ? target.tab as SettingsTab : 'space'
    nav.bomTab = target.view === 'bom' ? target.tab as BomTab : 'procurement'
    nav.rackRoom = target.room
    nav.catalogTab = target.panel === 'catalog' ? target.panelTab as CatalogTab : 'fixed'
    nav.catalogMediaTab = target.mediaTab
    nav.backupTab = target.panel === 'backups' ? target.panelTab as BackupTab : 'recycle'
    nav.exportTab = target.view === 'export' ? target.tab as ExportTab : 'package'
    nav.panel = target.panel
  }

  function canonical(route: RouteLocationNormalized) {
    return router.resolve(locationToRoute(readLocation(route))).fullPath
  }

  async function apply(target: AppLocation, seq: number, intent?: WorkspaceViewIntent) {
    const ok = await store.applyNavigationTarget(target.projectId, target.view, intent, () => seq === sequence && !disposed)
    if (!ok || seq !== sequence || disposed) return false
    if (target.health !== store.healthPanelOpen) {
      if (target.health) {
        if (!await store.openHealthPanel(() => seq === sequence && !disposed)) return false
      } else store.closeHealthPanel()
    }
    if (seq !== sequence || disposed) return false
    writeState(target)
    // Drain component intent consumers while URL write-back is still paused.
    await nextTick()
    return seq === sequence && !disposed
  }

  const removeGuard = router.beforeEach(async to => {
    const normalized = canonical(to)
    if (normalized !== to.fullPath) return { ...locationToRoute(readLocation(to)), replace: true }
    if (!ready) return true
    const seq = ++sequence
    routeSequences.set(to, seq)
    const intent = command?.path === to.fullPath ? command.intent : undefined
    applying = true
    try {
      return await apply(readLocation(to), seq, intent)
    } catch (e) {
      if (seq !== sequence || disposed) return false
      const failure = e as { status?: number; message?: string }
      if (failure.status === 404) {
        notice('warning', '目标工程已不存在，已返回项目管理中心')
        return locationToRoute(hubLocation())
      }
      notice('error', failure.message || '页面切换失败，请重试')
      return false
    }
  })

  const removeAfter = router.afterEach((to, _from, failure) => {
    // A canceled older transition must not resume URL write-back or reset tabs
    // while the latest transition is still loading.
    if (!ready || routeSequences.get(to) !== sequence) return
    if (failure) writeState(readLocation(router.currentRoute.value))
    applying = false
    if (!failure) reconcileAddress(sequence)
  })

  // A mounted view can normalize data-dependent state (for example a deleted
  // room) while write-back is paused. Publish that effective state after commit.
  function reconcileAddress(seq: number) {
    void nextTick().then(async () => {
      if (!ready || applying || disposed || initializing.value || seq !== sequence) return
      await navigate(fromState(), undefined, true)
    }).catch(e => notice('error', e?.message || '更新页面地址失败'))
  }

  async function navigate(target: AppLocation, intent?: WorkspaceViewIntent, replace = false): Promise<boolean> {
    if (!ready || disposed) return false
    const route = locationToRoute(target)
    const path = router.resolve(route).fullPath
    const sameAddress = path === router.currentRoute.value.fullPath
    if (replace && sameAddress) return true
    const ownCommand = { path, intent }
    command = ownCommand
    try {
      // Even reselecting the visible page must supersede a pending transition.
      // Force its guard to run, while replace avoids a duplicate history entry.
      const failure = await (sameAddress || replace ? router.replace({ ...route, force: true }) : router.push(route))
      return !isNavigationFailure(failure) && router.currentRoute.value.fullPath === path
    } finally { if (command === ownCommand) command = null }
  }

  store.registerNavigationDriver({
    openProject: projectId => navigate({ ...hubLocation(), projectId, view: 'topology' }),
    closeCurrentProject: () => navigate(hubLocation()),
    navigateToView: (view: WorkspaceViewKey, intent?: WorkspaceViewIntent) => {
      if (!store.currentProject) return Promise.resolve(false)
      const current = fromState()
      const target: AppLocation = {
        ...current, view, panel: '', panelTab: '',
        tab: view === current.view ? current.tab : defaultTab(view),
        room: view === 'racks' && view === current.view ? current.room : '',
        health: intent?.openInspectorDeviceId || intent?.fromHealthCursor ? false : current.health
      }
      if (view === 'links' && intent?.linkSubTab) target.tab = intent.linkSubTab
      if (view === 'network' && intent?.networkTab) target.tab = intent.networkTab
      if (view === 'export' && intent?.exportTab) target.tab = intent.exportTab
      if (view === 'settings' && intent?.settingsTab) target.tab = intent.settingsTab
      if (view === 'racks' && intent?.rackRoom !== undefined) target.room = intent.rackRoom
      if (view === 'racks' && intent?.highlightCabinetId && target.room) {
        const cabinet = store.racks.find(row => row.id === intent.highlightCabinetId)
        if (cabinet) target.room = cabinet.room
      }
      return navigate(target, intent)
    }
  })

  const stopWatch = watch(
    () => JSON.stringify(fromState()),
    () => {
      if (!ready || applying || disposed || initializing.value) return
      const target = fromState()
      if (router.resolve(locationToRoute(target)).fullPath === router.currentRoute.value.fullPath) return
      // Query-state changes use the same route guard as page commands.
      void navigate(target).catch(e => notice('error', e?.message || '更新页面地址失败'))
    },
    { flush: 'post' }
  )

  async function retry() {
    if (disposed) return
    initializing.value = true
    error.value = ''
    ready = false
    applying = true
    try {
      await router.isReady()
      if (!store.globalLoaded) await store.initGlobalData()
      // A user may edit the address while the project is loading. Only expose
      // the workspace once its latest URL has finished restoring.
      while (!disposed) {
        const route = router.currentRoute.value
        const normalized = canonical(route)
        if (normalized !== route.fullPath) {
          await router.replace(normalized)
          continue
        }
        try {
          if (!await apply(readLocation(route), ++sequence)) {
            if (router.currentRoute.value.fullPath !== route.fullPath) continue
            throw new Error('页面恢复已取消，请重试')
          }
        } catch (e) {
          // A failed request for an old startup URL must not erase a newer URL.
          if (router.currentRoute.value.fullPath !== route.fullPath) continue
          if ((e as { status?: number }).status !== 404) throw e
          notice('warning', '目标工程已不存在，已返回项目管理中心')
          await router.replace(locationToRoute(hubLocation()))
          continue
        }
        if (router.currentRoute.value.fullPath === route.fullPath) break
      }
      ready = !disposed
    } catch (e) {
      error.value = (e as Error).message || '无法恢复页面，请检查服务连接后重试'
    } finally {
      await nextTick()
      applying = false
      initializing.value = false
      if (ready) reconcileAddress(sequence)
    }
  }

  async function goToHub() {
    await router.replace(locationToRoute(hubLocation()))
    await retry()
  }

  function dispose() {
    disposed = true
    ++sequence
    store.registerNavigationDriver(null)
    stopWatch()
    removeGuard()
    removeAfter()
  }

  return { initializing, error, retry, goToHub, dispose }
}
