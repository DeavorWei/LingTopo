import { defineStore } from 'pinia'
import { ref, computed, watch } from 'vue'
import { api, CLIENT_ID } from '@/api/client'
import { feLogger } from '@/utils/fe_logger'
import type {
  BOMSummaryResponse,
  CanvasAnnotation,
  CanvasLayoutSummary,
  CanvasViewport,
  DeviceTemplate,
  FiberTypeDict,
  HealthCheckIssue,
  HealthCheckSummary,
  InterfaceTypeDict,
  LinecardTemplate,
  OpticModuleDict,
  PortAliasDict,
  ProjectCabinet,
  ProjectDevice,
  ProjectLink,
  ProjectRegistry,
  ProjectSettings,
  SystemInfo
} from '@/types/models'

export type WorkspaceViewKey = 'topology' | 'devices' | 'links' | 'racks' | 'bom' | 'settings'
export type InspectorTabKey = 'info' | 'chassis' | 'ports'

export interface WorkspaceViewIntent {
  focusDeviceId?: string
  openInspectorDeviceId?: string
  inspectorTab?: InspectorTabKey
  fromHealthCursor?: boolean
  deviceFilterPreset?: { keyword?: string; kpi?: string; room?: string; cabinet?: string }
  linkSubTab?: 'links' | 'ports' | 'oob'
  deviceFilterId?: string
  onlyMissingLength?: boolean
  onlyMediaWarning?: boolean
  openEditLinkId?: string
  openBatchLinkModal?: boolean
  openBatchLengthModal?: boolean
  rackRoom?: string
  highlightCabinetId?: string
  settingsTab?: 'meta' | 'space' | 'rules' | 'health'
}

export const useWorkspaceStore = defineStore('workspace', () => {
  const systemInfo = ref<SystemInfo | null>(null)
  const projects = ref<ProjectRegistry[]>([])
  const currentProject = ref<ProjectRegistry | null>(null)

  // Global Device Center state (shared across all projects)
  const interfaceTypes = ref<InterfaceTypeDict[]>([])
  const templates = ref<DeviceTemplate[]>([])
  const linecards = ref<LinecardTemplate[]>([])
  const opticModules = ref<OpticModuleDict[]>([])
  const fiberTypes = ref<FiberTypeDict[]>([])
  const portAliases = ref<PortAliasDict[]>([])

  // Current isolated project state
  const devices = ref<ProjectDevice[]>([])
  const links = ref<ProjectLink[]>([])
  const racks = ref<ProjectCabinet[]>([])
  const annotations = ref<CanvasAnnotation[]>([])
  const savedViewport = ref<CanvasViewport | null>(null)
  const savedCanvasPrefs = ref<Record<string, any> | null>(null)
  const canvasLayouts = ref<CanvasLayoutSummary[]>([])
  const activeCanvasLayoutId = ref<string>('')
  const healthReport = ref<HealthCheckSummary | null>(null)
  const projectSettings = ref<ProjectSettings>({
    regions: [],
    rooms: [],
    default_region: '',
    default_room: '',
    default_rack_u: 42,
    setup_completed: true
  })
  const bom = ref<BOMSummaryResponse>({
    optics_totals: [],
    optics_by_device: [],
    cable_purchase: [],
    cross_room_routes: [],
    cross_cabinet_routes: [],
    device_purchase: [],
    accessory_purchase: [],
    linecard_purchase: [],
    total_devices_count: 0,
    total_linecards_count: 0,
    total_optics_count: 0,
    total_cables_count: 0,
    missing_length_count: 0,
    media_warning_count: 0
  })

  // UI selection & display toggles
  const selectedDeviceId = ref<string | null>(null)
  const selectedDeviceIds = ref<string[]>([])
  const activeView = ref<WorkspaceViewKey>('topology')
  const pendingIntent = ref<WorkspaceViewIntent | null>(null)
  const inspectorVisible = ref<boolean>(false)
  const inspectorDeviceId = ref<string | null>(null)
  const inspectorTab = ref<InspectorTabKey>('info')
  const healthPanelOpen = ref<boolean>(false)
  const healthCursorIssues = ref<HealthCheckIssue[]>([])
  const healthCursorIndex = ref<number>(0)
  const healthCursorActive = ref<boolean>(false)
  let inspectorLeaveGuard: (() => Promise<boolean>) | null = null

  const savedAggMode =
    typeof window !== 'undefined' ? window.localStorage.getItem('lingtopo_agg_links') === '1' : false
  const aggregateLinksMode = ref<boolean>(savedAggMode)
  const globalLoading = ref<boolean>(true)
  const globalLoaded = ref<boolean>(false)
  const globalLoadError = ref<string>('')
  const loadingProject = ref<boolean>(false)
  const openingProjectId = ref<string | null>(null)

  let ws: WebSocket | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null

  const selectedDevice = computed(() =>
    devices.value.find((d) => d.id === selectedDeviceId.value) || null
  )
  const inspectorDevice = computed(() =>
    devices.value.find((d) => d.id === inspectorDeviceId.value) || null
  )
  const currentHealthCursorIssue = computed<HealthCheckIssue | null>(() =>
    healthCursorActive.value ? healthCursorIssues.value[healthCursorIndex.value] || null : null
  )

  function registerInspectorLeaveGuard(fn: (() => Promise<boolean>) | null) {
    inspectorLeaveGuard = fn
  }

  async function openHealthPanel(): Promise<boolean> {
    if (inspectorVisible.value && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    inspectorVisible.value = false
    inspectorDeviceId.value = null
    healthCursorActive.value = false
    healthPanelOpen.value = true
    return true
  }

  function closeHealthPanel() {
    healthPanelOpen.value = false
  }

  async function toggleHealthPanel(): Promise<boolean> {
    if (healthPanelOpen.value) {
      healthPanelOpen.value = false
      return true
    }
    return await openHealthPanel()
  }

  function setHealthCursor(issues: HealthCheckIssue[], index: number) {
    healthCursorIssues.value = [...issues]
    healthCursorIndex.value = Math.max(0, Math.min(index, Math.max(0, issues.length - 1)))
    healthCursorActive.value = issues.length > 0
  }

  function clearHealthCursor() {
    healthCursorActive.value = false
    healthCursorIssues.value = []
    healthCursorIndex.value = 0
  }

  async function returnToHealthList(): Promise<boolean> {
    if (inspectorVisible.value && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    inspectorVisible.value = false
    inspectorDeviceId.value = null
    healthCursorActive.value = false
    healthPanelOpen.value = true
    return true
  }

  async function openInspector(
    deviceId: string,
    tab: InspectorTabKey = 'info',
    opts?: { fromHealthCursor?: boolean }
  ): Promise<boolean> {
    if (
      inspectorVisible.value &&
      inspectorDeviceId.value &&
      inspectorDeviceId.value !== deviceId &&
      inspectorLeaveGuard
    ) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    healthPanelOpen.value = false
    if (opts?.fromHealthCursor) {
      healthCursorActive.value = true
    } else {
      healthCursorActive.value = false
      healthCursorIssues.value = []
      healthCursorIndex.value = 0
    }
    inspectorDeviceId.value = deviceId
    selectedDeviceId.value = deviceId
    inspectorTab.value = tab
    inspectorVisible.value = true
    return true
  }

  async function closeInspector(force = false): Promise<boolean> {
    if (!force && inspectorVisible.value && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    inspectorVisible.value = false
    inspectorDeviceId.value = null
    healthCursorActive.value = false
    return true
  }

  async function navigateToView(view: WorkspaceViewKey, intent?: WorkspaceViewIntent): Promise<boolean> {
    const switchingView = view !== activeView.value
    const targetOpenId = intent?.openInspectorDeviceId
    const changingInspector =
      inspectorVisible.value &&
      inspectorDeviceId.value &&
      (switchingView ? targetOpenId !== inspectorDeviceId.value : Boolean(targetOpenId && targetOpenId !== inspectorDeviceId.value))
    if (changingInspector && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }

    activeView.value = view
    pendingIntent.value = intent ? { ...intent } : null

    if (targetOpenId) {
      healthPanelOpen.value = false
      if (intent?.fromHealthCursor) {
        healthCursorActive.value = true
      } else {
        healthCursorActive.value = false
        healthCursorIssues.value = []
        healthCursorIndex.value = 0
      }
      inspectorDeviceId.value = targetOpenId
      selectedDeviceId.value = targetOpenId
      inspectorTab.value = intent?.inspectorTab || 'info'
      inspectorVisible.value = true
    } else if (switchingView) {
      inspectorVisible.value = false
      inspectorDeviceId.value = null
      healthCursorActive.value = false
    }
    return true
  }

  function consumeViewIntent(): WorkspaceViewIntent | null {
    const val = pendingIntent.value
    pendingIntent.value = null
    return val
  }

  const uConflictCount = computed(() => devices.value.filter((d) => d.u_conflict).length)

  const fixedTemplates = computed(() => templates.value.filter((t) => t.form_factor === 'fixed'))
  const chassisTemplates = computed(() => templates.value.filter((t) => t.form_factor === 'chassis'))
  const projectChassisDevices = computed(() => devices.value.filter((d) => d.form_factor === 'chassis'))

  const interfaceSpecMap = computed(() => {
    const m: Record<string, InterfaceTypeDict> = {}
    for (const it of interfaceTypes.value) {
      m[it.code] = it
    }
    return m
  })

  const opticModuleMap = computed(() => {
    const m: Record<string, OpticModuleDict> = {}
    for (const om of opticModules.value) {
      m[om.model] = om
      const base = om.model.split('(')[0].trim()
      if (base && !m[base]) m[base] = om
    }
    return m
  })

  const fiberTypeMap = computed(() => {
    const m: Record<string, FiberTypeDict> = {}
    for (const ft of fiberTypes.value) {
      m[ft.name] = ft
    }
    return m
  })

  const healthErrorCount = computed(() => healthReport.value?.error_count || 0)
  const healthWarningCount = computed(() => healthReport.value?.warning_count || 0)

  const uniqueRegions = computed(() => {
    const seen = new Set<string>()
    const out: string[] = []
    const add = (val?: string) => {
      const v = val?.trim()
      if (!v || v === '默认区域' || seen.has(v)) return
      seen.add(v)
      out.push(v)
    }
    for (const r of projectSettings.value.regions || []) add(r)
    for (const rm of projectSettings.value.rooms || []) add(rm.region)
    for (const d of devices.value) add(d.region)
    for (const rk of racks.value) add(rk.region)
    return out
  })

  const uniqueRooms = computed(() => {
    const seen = new Set<string>()
    const out: string[] = []
    const add = (val?: string) => {
      const v = val?.trim()
      if (!v || seen.has(v)) return
      seen.add(v)
      out.push(v)
    }
    for (const rm of projectSettings.value.rooms || []) add(rm.name)
    for (const d of devices.value) add(d.room)
    for (const rk of racks.value) add(rk.room)
    return out
  })

  const roomRegionMap = computed(() => {
    const m: Record<string, string> = {}
    for (const rm of projectSettings.value.rooms || []) {
      if (rm.name?.trim() && rm.region?.trim()) {
        m[rm.name.trim()] = rm.region.trim()
      }
    }
    return m
  })

  const uniqueCabinets = computed(() => {
    const s = new Set<string>()
    for (const d of devices.value) {
      if (d.cabinet?.trim()) s.add(d.cabinet.trim())
    }
    return Array.from(s).sort()
  })

  async function initGlobalData() {
    globalLoading.value = true
    globalLoadError.value = ''
    try {
      const [sys, projs, ifSpecs, tpls, cards, optics, fibers, aliases] = await Promise.all([
        api.getSystemInfo(),
        api.listProjects(),
        api.listInterfaceTypes(),
        api.listTemplates(),
        api.listLinecards(),
        api.listOpticModules(),
        api.listFiberTypes(),
        api.listPortAliases()
      ])
      systemInfo.value = sys
      projects.value = projs || []
      interfaceTypes.value = ifSpecs || []
      templates.value = tpls || []
      linecards.value = cards || []
      opticModules.value = optics || []
      fiberTypes.value = fibers || []
      portAliases.value = aliases || []
      globalLoaded.value = true
      connectWebSocket()
    } catch (e: any) {
      globalLoadError.value = e?.message || '连接本地服务失败'
      throw e
    } finally {
      globalLoading.value = false
    }
  }

  async function refreshProjects() {
    projects.value = (await api.listProjects()) || []
  }

  async function refreshDeviceCenter() {
    const [ifSpecs, tpls, cards, optics, fibers, aliases] = await Promise.all([
      api.listInterfaceTypes(),
      api.listTemplates(),
      api.listLinecards(),
      api.listOpticModules(),
      api.listFiberTypes(),
      api.listPortAliases()
    ])
    interfaceTypes.value = ifSpecs || []
    templates.value = tpls || []
    linecards.value = cards || []
    opticModules.value = optics || []
    fiberTypes.value = fibers || []
    portAliases.value = aliases || []
  }

  function applyProjectSnapshot(snap: import('@/types/models').ProjectSnapshot, fallbackProj?: ProjectRegistry | null) {
    if (snap.project) currentProject.value = snap.project
    else if (fallbackProj) currentProject.value = fallbackProj
    devices.value = snap.devices || []
    if (inspectorVisible.value && inspectorDeviceId.value && !devices.value.some((d) => d.id === inspectorDeviceId.value)) {
      inspectorVisible.value = false
      inspectorDeviceId.value = null
    }
    links.value = snap.links || []
    racks.value = snap.racks || []
    bom.value = snap.bom || null
    healthReport.value = snap.health || null
    annotations.value = snap.canvas?.annotations || []
    savedViewport.value = snap.canvas?.viewport || null
    savedCanvasPrefs.value = snap.canvas?.prefs || null
    canvasLayouts.value = snap.canvas?.layouts || []
    activeCanvasLayoutId.value = snap.canvas?.active_layout_id || ''
    projectSettings.value = snap.settings || {
      regions: [],
      rooms: [],
      default_region: '',
      default_room: '',
      default_rack_u: 42,
      setup_completed: true,
      health_disabled_rules: [],
      hostname_regex: ''
    }
  }

  async function openProject(projectId: string) {
    loadingProject.value = true
    openingProjectId.value = projectId
    try {
      const [proj, snap] = await Promise.all([
        api.getProject(projectId, true),
        api.getProjectSnapshot(projectId)
      ])
      selectedDeviceId.value = null
      selectedDeviceIds.value = []
      activeView.value = 'topology'
      pendingIntent.value = null
      inspectorVisible.value = false
      inspectorDeviceId.value = null
      inspectorTab.value = 'info'
      applyProjectSnapshot(snap, proj)
      sendWSSubscribe(projectId)
      feLogger.info('workspace', `Entered project ${proj.name} (${proj.id})`)
    } finally {
      loadingProject.value = false
      openingProjectId.value = null
    }
  }

  function closeCurrentProject() {
    currentProject.value = null
    selectedDeviceId.value = null
    selectedDeviceIds.value = []
    activeView.value = 'topology'
    pendingIntent.value = null
    inspectorVisible.value = false
    inspectorDeviceId.value = null
    inspectorTab.value = 'info'
    devices.value = []
    links.value = []
    racks.value = []
    annotations.value = []
    savedViewport.value = null
    savedCanvasPrefs.value = null
    canvasLayouts.value = []
    activeCanvasLayoutId.value = ''
    healthReport.value = null
    projectSettings.value = {
      regions: [],
      rooms: [],
      default_region: '',
      default_room: '',
      default_rack_u: 42,
      setup_completed: true,
      health_disabled_rules: [],
      hostname_regex: ''
    }
    sendWSSubscribe('')
    void refreshProjects()
  }

  async function refreshCurrentProjectMeta() {
    if (!currentProject.value) return
    const proj = await api.getProject(currentProject.value.id, false)
    currentProject.value = proj
    await refreshProjects()
  }

  async function reloadProjectAll(pid?: string) {
    const targetId = pid || currentProject.value?.id
    if (!targetId) return
    const snap = await api.getProjectSnapshot(targetId)
    applyProjectSnapshot(snap)
  }

  async function reloadByScopes(pid: string, scopes: string[]) {
    if (!scopes || scopes.length === 0) {
      await reloadProjectAll(pid)
      return
    }
    const onlyCanvas = scopes.every((s) => s === 'canvas')
    const onlyPositions = scopes.every((s) => s === 'positions')
    const onlyProject = scopes.every((s) => s === 'project')
    if (onlyCanvas) {
      const canvasRes = await api.getCanvasState(pid).catch(() => null)
      if (canvasRes) {
        annotations.value = canvasRes.annotations || []
        savedViewport.value = canvasRes.viewport || null
        savedCanvasPrefs.value = canvasRes.prefs || null
        canvasLayouts.value = canvasRes.layouts || []
        activeCanvasLayoutId.value = canvasRes.active_layout_id || ''
      }
      return
    }
    if (onlyPositions) {
      devices.value = (await api.listDevices(pid)) || []
      if (inspectorVisible.value && inspectorDeviceId.value && !devices.value.some((d) => d.id === inspectorDeviceId.value)) {
        inspectorVisible.value = false
        inspectorDeviceId.value = null
      }
      return
    }
    if (onlyProject) {
      await refreshCurrentProjectMeta()
      projectSettings.value = (await api.getProjectSettings(pid)) || projectSettings.value
      return
    }
    await reloadProjectAll(pid)
  }

  watch(aggregateLinksMode, (val) => {
    if (typeof window !== 'undefined') {
      try {
        window.localStorage.setItem('lingtopo_agg_links', val ? '1' : '0')
      } catch {
        // ignore storage errors
      }
    }
  })

  function connectWebSocket() {
    if (typeof window === 'undefined') return
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      return
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const pid = currentProject.value?.id || ''
    const url = `${proto}//${window.location.host}/api/v1/ws?projectId=${encodeURIComponent(pid)}&clientId=${encodeURIComponent(CLIENT_ID)}`
    ws = new WebSocket(url)

    ws.onopen = () => {
      if (currentProject.value?.id) {
        sendWSSubscribe(currentProject.value.id)
      }
    }

    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data)
        if (msg.type !== 'EVENT_PROJECT_UPDATED') return
        const scopes: string[] = msg.scope || []
        if (scopes.includes('device_center')) {
          void refreshDeviceCenter()
        }
        if (scopes.includes('projects')) {
          void refreshProjects()
        }
        if (
          currentProject.value &&
          (!msg.project_id || msg.project_id === currentProject.value.id) &&
          msg.source_client_id !== CLIENT_ID
        ) {
          void reloadByScopes(currentProject.value.id, scopes)
        }
      } catch {
        // ignore malformed message
      }
    }

    ws.onclose = () => {
      ws = null
      if (!reconnectTimer) {
        reconnectTimer = setTimeout(() => {
          reconnectTimer = null
          connectWebSocket()
        }, 2500)
      }
    }
  }

  function sendWSSubscribe(projectId: string) {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ action: 'subscribe', project_id: projectId }))
    }
  }

  return {
    systemInfo,
    projects,
    currentProject,
    interfaceTypes,
    interfaceSpecMap,
    opticModules,
    fiberTypes,
    portAliases,
    opticModuleMap,
    fiberTypeMap,
    templates,
    fixedTemplates,
    chassisTemplates,
    linecards,
    devices,
    projectChassisDevices,
    links,
    racks,
    annotations,
    savedViewport,
    savedCanvasPrefs,
    canvasLayouts,
    activeCanvasLayoutId,
    bom,
    healthReport,
    healthErrorCount,
    healthWarningCount,
    projectSettings,
    roomRegionMap,
    selectedDeviceId,
    selectedDeviceIds,
    selectedDevice,
    activeView,
    pendingIntent,
    inspectorVisible,
    inspectorDeviceId,
    inspectorTab,
    inspectorDevice,
    healthPanelOpen,
    healthCursorIssues,
    healthCursorIndex,
    healthCursorActive,
    currentHealthCursorIssue,
    aggregateLinksMode,
    globalLoading,
    globalLoaded,
    globalLoadError,
    loadingProject,
    openingProjectId,
    uConflictCount,
    uniqueRegions,
    uniqueRooms,
    uniqueCabinets,
    initGlobalData,
    refreshProjects,
    refreshDeviceCenter,
    openProject,
    closeCurrentProject,
    refreshCurrentProjectMeta,
    reloadProjectAll,
    registerInspectorLeaveGuard,
    openHealthPanel,
    closeHealthPanel,
    toggleHealthPanel,
    setHealthCursor,
    clearHealthCursor,
    returnToHealthList,
    openInspector,
    closeInspector,
    navigateToView,
    consumeViewIntent
  }
})
