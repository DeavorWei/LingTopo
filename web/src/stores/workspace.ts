import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api, auth, CLIENT_ID } from '@/api/client'
import { canSendSessionRequest } from '@/api/auth_session'
import { networkApi } from '@/api/network'
import { feLogger } from '@/utils/fe_logger'
import type {
  BOMSummaryResponse,
  CanvasAnnotation,
  CanvasLayoutSummary,
  CanvasViewMode,
  DeviceL3Interface,
  DeviceLAG,
  DevicePortL2L3Config,
  DeviceTemplate,
  FiberTypeDict,
  GatewayGroup,
  HADomain,
  HealthCheckIssue,
  HealthCheckSummary,
  InterfaceTypeDict,
  LinecardTemplate,
  OpticModuleDict,
  PortAliasDict,
  ProjectCabinet,
  ProjectDevice,
  ProjectIPAddress,
  ProjectIPPrefix,
  ProjectLink,
  ProjectNetworkSnapshot,
  ProjectRegistry,
  ProjectSettings,
  ProjectVLAN,
  ProjectVRF,
  SystemInfo
} from '@/types/models'

export type WorkspaceViewKey = 'topology' | 'devices' | 'links' | 'network' | 'racks' | 'bom' | 'export' | 'settings'
export type InspectorTabKey = 'info' | 'chassis' | 'network'

export interface WorkspaceNavigationDriver {
  openProject: (projectId: string) => Promise<boolean>
  closeCurrentProject: () => Promise<boolean>
  navigateToView: (view: WorkspaceViewKey, intent?: WorkspaceViewIntent) => Promise<boolean>
}

export interface WorkspaceProjectContext {
  projectId: string
  epoch: number
}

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
  rackRoom?: string
  highlightCabinetId?: string
  exportTab?: 'package' | 'drawings' | 'history'
  settingsTab?: 'meta' | 'space' | 'catalog' | 'rules' | 'health'
  networkTab?: 'vrfs' | 'vlans' | 'ipam' | 'interfaces'
  focusVlanId?: string
  focusPrefixId?: string
  focusVrfId?: string
  canvasViewMode?: CanvasViewMode
  traceVlanId?: string
}

function emptyBOM(): BOMSummaryResponse {
  return {
    optics_totals: [], optics_by_room: [], optics_by_device: [], cable_purchase: [], cable_by_room: [], cross_room_routes: [],
    cross_cabinet_routes: [], device_purchase: [], accessory_purchase: [], linecard_purchase: [],
    total_devices_count: 0, total_linecards_count: 0, total_optics_count: 0,
    total_cables_count: 0, missing_length_count: 0, media_warning_count: 0
  }
}

function emptyProjectSettings(): ProjectSettings {
  return {
    regions: [],
    rooms: [],
    default_region: '',
    default_room: '',
    default_rack_u: 42,
    setup_completed: true,
    health_disabled_rules: [],
    hostname_regex: '',
    allowed_template_ids: [],
    allowed_optic_models: [],
    template_scope_restricted: false,
    optic_scope_restricted: false
  }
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
  const savedCanvasPrefs = ref<Record<string, any> | null>(null)
  const canvasLayouts = ref<CanvasLayoutSummary[]>([])
  const activeCanvasLayoutId = ref<string>('')
  const healthReport = ref<HealthCheckSummary | null>(null)
  // L2/L3 network planning state (Schema v11)
  const vrfs = ref<ProjectVRF[]>([])
  const vlans = ref<ProjectVLAN[]>([])
  const ipPrefixes = ref<ProjectIPPrefix[]>([])
  const ipAddresses = ref<ProjectIPAddress[]>([])
  const deviceLags = ref<DeviceLAG[]>([])
  const portL2L3Configs = ref<DevicePortL2L3Config[]>([])
  const l3Interfaces = ref<DeviceL3Interface[]>([])
  const gatewayGroups = ref<GatewayGroup[]>([])
  const haDomains = ref<HADomain[]>([])
  const hasL2L3Data = ref<boolean>(false)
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
    optics_by_room: [],
    optics_by_device: [],
    cable_purchase: [],
    cable_by_room: [],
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
  const inspectorPinned = ref<boolean>(false)
  const portPanelVisible = ref<boolean>(false)
  const portPanelDeviceId = ref<string | null>(null)
  const healthPanelOpen = ref<boolean>(false)
  const healthCursorIssues = ref<HealthCheckIssue[]>([])
  const healthCursorIndex = ref<number>(0)
  const healthCursorActive = ref<boolean>(false)
  let inspectorLeaveGuard: (() => Promise<boolean>) | null = null
  let navigationDriver: WorkspaceNavigationDriver | null = null
  let viewSequence = 0
  let pointerGestureActive = false
  let inspectorTriggerActive = false
  let inspectorTriggerTimer: ReturnType<typeof setTimeout> | null = null

  function registerNavigationDriver(driver: WorkspaceNavigationDriver | null) {
    navigationDriver = driver
  }

  const aggregateLinksMode = ref<boolean>(false)
  const globalLoading = ref<boolean>(true)
  const globalLoaded = ref<boolean>(false)
  const globalLoadError = ref<string>('')
  const loadingProject = ref<boolean>(false)
  const openingProjectId = ref<string | null>(null)

  let ws: WebSocket | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null
  let reconnectDelay = 1000

  const selectedDevice = computed(() =>
    devices.value.find((d) => d.id === selectedDeviceId.value) || null
  )
  const inspectorDevice = computed(() =>
    devices.value.find((d) => d.id === inspectorDeviceId.value) || null
  )
  const portPanelDevice = computed(() =>
    devices.value.find((d) => d.id === portPanelDeviceId.value) || null
  )
  const currentHealthCursorIssue = computed<HealthCheckIssue | null>(() =>
    healthCursorActive.value ? healthCursorIssues.value[healthCursorIndex.value] || null : null
  )

  function beginInspectorPointerGesture() {
    pointerGestureActive = true
    inspectorTriggerActive = false
    if (inspectorTriggerTimer) {
      clearTimeout(inspectorTriggerTimer)
      inspectorTriggerTimer = null
    }
  }

  function endInspectorPointerGesture() {
    pointerGestureActive = false
  }

  function markInspectorTriggered() {
    inspectorTriggerActive = true
    if (inspectorTriggerTimer) {
      clearTimeout(inspectorTriggerTimer)
      inspectorTriggerTimer = null
    }
    if (pointerGestureActive) {
      inspectorTriggerTimer = setTimeout(() => {
        inspectorTriggerActive = false
        pointerGestureActive = false
        inspectorTriggerTimer = null
      }, 250)
    } else {
      queueMicrotask(() => {
        if (!pointerGestureActive) {
          inspectorTriggerActive = false
        }
      })
    }
  }

  function consumeInspectorTriggered(): boolean {
    const triggered = inspectorTriggerActive
    inspectorTriggerActive = false
    pointerGestureActive = false
    if (inspectorTriggerTimer) {
      clearTimeout(inspectorTriggerTimer)
      inspectorTriggerTimer = null
    }
    return triggered
  }

  function setInspectorPinned(pinned: boolean) {
    inspectorPinned.value = pinned
  }

  function toggleInspectorPinned() {
    inspectorPinned.value = !inspectorPinned.value
  }

  function openPortPanel(deviceId: string) {
    if (!deviceId) return
    markInspectorTriggered()
    portPanelDeviceId.value = deviceId
    portPanelVisible.value = true
  }

  function closePortPanel() {
    portPanelVisible.value = false
    portPanelDeviceId.value = null
  }

  function registerInspectorLeaveGuard(fn: (() => Promise<boolean>) | null) {
    inspectorLeaveGuard = fn
  }

  async function openHealthPanel(isCurrent: () => boolean = () => true): Promise<boolean> {
    if (inspectorVisible.value && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    if (!isCurrent()) return false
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
    markInspectorTriggered()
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
    const targetDevice = devices.value.find((d) => d.id === deviceId)
    const normalizedTab: InspectorTabKey = tab === 'chassis' && targetDevice && targetDevice.form_factor !== 'chassis' ? 'info' : tab
    inspectorDeviceId.value = deviceId
    selectedDeviceId.value = deviceId
    inspectorTab.value = normalizedTab
    inspectorVisible.value = true
    return true
  }

  async function closeInspector(force = false, isCurrent: () => boolean = () => true): Promise<boolean> {
    if (!force && inspectorVisible.value && inspectorLeaveGuard) {
      const ok = await inspectorLeaveGuard()
      if (!ok) return false
    }
    if (!isCurrent()) return false
    inspectorVisible.value = false
    inspectorDeviceId.value = null
    healthCursorActive.value = false
    return true
  }

  async function activateView(view: WorkspaceViewKey, intent?: WorkspaceViewIntent, isCurrent: () => boolean = () => true): Promise<boolean> {
    const seq = ++viewSequence
    const pid = currentProject.value?.id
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

    if (seq !== viewSequence || pid !== currentProject.value?.id || !isCurrent()) return false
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

  function navigateToView(view: WorkspaceViewKey, intent?: WorkspaceViewIntent): Promise<boolean> {
    return navigationDriver ? navigationDriver.navigateToView(view, intent) : activateView(view, intent)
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

  const projectTemplateScopeRestricted = computed(() => Boolean(projectSettings.value.template_scope_restricted))
  const projectOpticScopeRestricted = computed(() => Boolean(projectSettings.value.optic_scope_restricted))

  const allowedTemplateIdSet = computed(() => new Set(projectSettings.value.allowed_template_ids || []))
  const allowedOpticModelSet = computed(() => {
    const exact = new Set<string>()
    const lower = new Set<string>()
    for (const m of projectSettings.value.allowed_optic_models || []) {
      const clean = m.trim()
      if (!clean) continue
      exact.add(clean)
      lower.add(clean.toLowerCase())
    }
    return { exact, lower }
  })

  const projectTemplates = computed(() => {
    if (!projectTemplateScopeRestricted.value) return templates.value
    const allowed = allowedTemplateIdSet.value
    return templates.value.filter((t) => allowed.has(t.id))
  })
  const projectFixedTemplates = computed(() => projectTemplates.value.filter((t) => t.form_factor === 'fixed'))
  const projectChassisTemplates = computed(() => projectTemplates.value.filter((t) => t.form_factor === 'chassis'))

  function isOpticModelAllowedInProject(rawModel: string): boolean {
    if (!projectOpticScopeRestricted.value) return true
    const clean = (rawModel || '').trim()
    if (!clean) return false
    const { exact, lower } = allowedOpticModelSet.value
    if (exact.has(clean) || lower.has(clean.toLowerCase())) return true
    const resolved = opticModuleMap.value[clean] || opticModuleMap.value[clean.split('(')[0].trim()]
    if (resolved) {
      if (exact.has(resolved.model) || lower.has(resolved.model.toLowerCase())) return true
    }
    return false
  }

  const projectOpticModules = computed(() => {
    if (!projectOpticScopeRestricted.value) return opticModules.value
    return opticModules.value.filter((om) => isOpticModelAllowedInProject(om.model))
  })

  function opticFitsFiber(om: OpticModuleDict, ft: FiberTypeDict): boolean {
    if (om.fiber_mode === 'MM' && ft.fiber_mode !== 'MM') return false
    if ((om.fiber_mode === 'SM' || om.fiber_mode === 'BiDi') && ft.fiber_mode !== 'SM') return false
    if (om.optical_interface === 'LC' && ft.optical_interface.startsWith('MPO')) return false
    if (om.optical_interface.startsWith('MPO') && ft.optical_interface === 'LC') return false
    if (om.optical_interface === 'MPO-16' && ft.optical_interface === 'MPO-12' && ft.fiber_cores < 16) return false
    return true
  }

  function isOpticalFiberAllowedInProject(fiberName: string, selectedOpticModel?: string): boolean {
    const clean = (fiberName || '').trim()
    if (!clean) return false
    const ft = fiberTypeMap.value[clean]
    if (!ft) return !projectOpticScopeRestricted.value
    // Cables (Copper, DAC, AOC, Stack, Console) are always unrestricted.
    if (ft.fiber_mode !== 'MM' && ft.fiber_mode !== 'SM') return true
    if (!projectOpticScopeRestricted.value) return true
    if (selectedOpticModel?.trim()) {
      const om = opticModuleMap.value[selectedOpticModel.trim()] || opticModuleMap.value[selectedOpticModel.split('(')[0].trim()]
      if (om) return opticFitsFiber(om, ft)
    }
    return projectOpticModules.value.some((om) => opticFitsFiber(om, ft))
  }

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
    for (const r of projectSettings.value.suggested_regions || []) add(r)
    for (const rm of projectSettings.value.rooms || []) add(rm.region)
    for (const rm of projectSettings.value.suggested_rooms || []) add(rm.region)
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
    for (const rm of projectSettings.value.suggested_rooms || []) add(rm.name)
    for (const d of devices.value) add(d.room)
    for (const rk of racks.value) add(rk.room)
    return out
  })

  const roomRegionMap = computed(() => {
    const m: Record<string, string> = {}
    // Registered directory entries win when a usage suggestion has the same name.
    for (const rm of [...(projectSettings.value.suggested_rooms || []), ...(projectSettings.value.rooms || [])]) {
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

  let projectSequence = 0
  const projectEpoch = ref(0)
  const pendingProjectScopes = new Map<string, Set<string>>()
  const projectUpdateDrains = new Map<string, { epoch: number; promise: Promise<void> }>()
  let socketSequence = 0
  let socketProjectEpoch = -1
  let projectsSequence = 0
  let catalogSequence = 0
  const resourceSequences = new Map<string, number>()
  const projectResources = ['project', 'devices', 'links', 'racks', 'bom', 'health', 'canvas', 'network']
  let canvasPersistence: {
    flush: (pid: string) => Promise<void>
    mergeDevices: (pid: string, rows: ProjectDevice[]) => ProjectDevice[]
    mergeAnnotations: (pid: string, rows: CanvasAnnotation[]) => CanvasAnnotation[]
  } | null = null

  function registerCanvasPersistence(handler: typeof canvasPersistence) {
    canvasPersistence = handler
  }

  function captureProjectContext(): WorkspaceProjectContext | null {
    const projectId = currentProject.value?.id
    return projectId && !loadingProject.value ? { projectId, epoch: projectSequence } : null
  }

  function isProjectContextCurrent(context: WorkspaceProjectContext): boolean {
    return currentProject.value?.id === context.projectId && projectSequence === context.epoch && !loadingProject.value
  }

  function invalidateProjectResources(pid: string, resources: string[]) {
    if (currentProject.value?.id !== pid) return
    for (const resource of resources) resourceSequences.set(resource, (resourceSequences.get(resource) || 0) + 1)
  }

  function projectGuard(pid: string, resources: string[]) {
    const epoch = projectSequence
    invalidateProjectResources(pid, resources)
    const versions = resources.map((key) => resourceSequences.get(key))
    return () => currentProject.value?.id === pid && !loadingProject.value && epoch === projectSequence &&
      resources.every((key, index) => resourceSequences.get(key) === versions[index])
  }

  function checkInspectorDevice() {
    if (inspectorDeviceId.value && !devices.value.some((d) => d.id === inspectorDeviceId.value)) {
      inspectorVisible.value = false
      inspectorDeviceId.value = null
    }
    if (portPanelDeviceId.value && !devices.value.some((d) => d.id === portPanelDeviceId.value)) {
      portPanelVisible.value = false
      portPanelDeviceId.value = null
    }
  }

  async function initGlobalData() {
    globalLoading.value = true
    globalLoadError.value = ''
    try {
      const [sys] = await Promise.all([api.getSystemInfo(), refreshProjects(), refreshDeviceCenter()])
      systemInfo.value = sys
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
    const seq = ++projectsSequence
    const rows = await api.listProjects()
    if (seq === projectsSequence) projects.value = rows || []
  }

  async function refreshDeviceCenter() {
    const seq = ++catalogSequence
    const [ifSpecs, tpls, cards, optics, fibers, aliases] = await Promise.all([
      api.listInterfaceTypes(), api.listTemplates(), api.listLinecards(),
      api.listOpticModules(), api.listFiberTypes(), api.listPortAliases()
    ])
    if (seq !== catalogSequence) return
    interfaceTypes.value = ifSpecs || []
    templates.value = tpls || []
    linecards.value = cards || []
    opticModules.value = optics || []
    fiberTypes.value = fibers || []
    portAliases.value = aliases || []
  }

  function applyCanvasState(pid: string, canvas: import('@/types/models').CanvasState | null | undefined) {
    const rows = canvas?.annotations || []
    annotations.value = canvasPersistence?.mergeAnnotations(pid, rows) || rows
    savedCanvasPrefs.value = canvas?.prefs || null
    canvasLayouts.value = canvas?.layouts || []
    activeCanvasLayoutId.value = canvas?.active_layout_id || ''
  }

  function applyProjectSnapshot(
    snap: import('@/types/models').ProjectSnapshot,
    fallbackProj?: ProjectRegistry | null,
    accepts: (resource: string) => boolean = () => true
  ) {
    if (accepts('project')) {
      if (snap.project) currentProject.value = snap.project
      else if (fallbackProj) currentProject.value = fallbackProj
      projectSettings.value = snap.settings || emptyProjectSettings()
    }
    const pid = currentProject.value!.id
    if (accepts('devices')) {
      const rows = snap.devices || []
      devices.value = canvasPersistence?.mergeDevices(pid, rows) || rows
      checkInspectorDevice()
    }
    if (accepts('links')) links.value = snap.links || []
    if (accepts('racks')) racks.value = snap.racks || []
    if (accepts('bom')) bom.value = snap.bom || emptyBOM()
    if (accepts('health')) healthReport.value = snap.health || null
    if (accepts('canvas')) applyCanvasState(pid, snap.canvas)
  }

  async function loadProject(projectId: string, isCurrent: () => boolean = () => true): Promise<boolean> {
    ++viewSequence
    const seq = ++projectSequence
    projectEpoch.value = seq
    const previousId = currentProject.value?.id
    loadingProject.value = true
    openingProjectId.value = projectId
    let openingSocket: WebSocket | null = null
    let subscriptionNeedsSync = false
    try {
      if (previousId) await canvasPersistence?.flush(previousId)
      if (seq !== projectSequence || !isCurrent()) return false
      // Subscribe before requesting the snapshot. Keep the previous connection
      // alive for global events until the target project can be committed.
      if (typeof window !== 'undefined') {
        const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
        openingSocket = new WebSocket(`${proto}//${window.location.host}/api/v1/ws?projectId=${encodeURIComponent(projectId)}&clientId=${encodeURIComponent(CLIENT_ID)}`)
        openingSocket.onmessage = (ev) => {
          if (seq !== projectSequence || openingProjectId.value !== projectId) return
          let msg: any
          try { msg = JSON.parse(ev.data) } catch { return }
          if (msg.type !== 'EVENT_PROJECT_UPDATED') return
          const scopes: string[] = Array.isArray(msg.scope) ? msg.scope.filter((s: unknown): s is string => typeof s === 'string') : []
          const globalScopes = msg.project_id === '' ? normalizeProjectScopes(scopes) : []
          if (msg.source_client_id === CLIENT_ID && !globalScopes.length) return
          if (msg.project_id === projectId) queueProjectScopes(projectId, scopes)
          else if (globalScopes.length) queueProjectScopes(projectId, globalScopes)
        }
        // Do not block opening on the handshake. If HTTP starts before the
        // subscription is ready, even a quiet connection needs a recovery pull:
        // changes before onopen cannot have been buffered by this client.
        subscriptionNeedsSync = openingSocket.readyState !== WebSocket.OPEN
        openingSocket.onopen = () => {
          if (seq === projectSequence && openingProjectId.value === projectId && subscriptionNeedsSync) {
            queueProjectScopes(projectId, [])
          }
        }
        openingSocket.onclose = () => {
          subscriptionNeedsSync = true
          if (seq === projectSequence && openingProjectId.value === projectId) queueProjectScopes(projectId, [])
        }
      }
      if (seq !== projectSequence || !isCurrent()) return false
      const versions = new Map(resourceSequences)
      const [proj, snap] = await Promise.all([
        api.getProject(projectId, true), api.getProjectSnapshot(projectId)
      ])
      if (seq !== projectSequence || openingProjectId.value !== projectId || !isCurrent()) return false
      if (proj.id !== projectId || (snap.project && snap.project.id !== projectId)) throw new Error('工程响应与请求不匹配')
      // The previous canvas remains interactive while the target is loading.
      // Save any edits made during that request before replacing its graph/state.
      if (previousId) await canvasPersistence?.flush(previousId)
      if (seq !== projectSequence || openingProjectId.value !== projectId || !isCurrent()) return false
      clearNetworkState()
      clearHealthCursor()
      closeHealthPanel()
      aggregateLinksMode.value = false
      selectedDeviceId.value = null
      selectedDeviceIds.value = []
      activeView.value = 'topology'
      pendingIntent.value = null
      inspectorVisible.value = false
      inspectorDeviceId.value = null
      inspectorTab.value = 'info'
      portPanelVisible.value = false
      portPanelDeviceId.value = null
      applyProjectSnapshot(snap, proj, (resource) => previousId !== projectId || resourceSequences.get(resource) === versions.get(resource))
      void refreshNetworkData(proj.id).catch(logBackgroundError)
      disconnectWebSocket()
      const subscribed = openingSocket && (openingSocket.readyState === WebSocket.OPEN || openingSocket.readyState === WebSocket.CONNECTING)
      // Adopt without another handshake. A late or interrupted subscription
      // still needs recovery, even when it has not received any events.
      connectWebSocket(!subscribed || subscriptionNeedsSync, subscribed ? openingSocket : null)
      if (subscribed) openingSocket = null
      feLogger.info('workspace', `Entered project ${proj.name} (${proj.id})`)
      return true
    } catch (e) {
      if (seq !== projectSequence || !isCurrent()) return false
      feLogger.error('workspace', `Open project ${projectId} failed: ${String(e)}`)
      throw e
    } finally {
      if (openingSocket) {
        openingSocket.onmessage = null
        openingSocket.onopen = null
        openingSocket.onerror = null
        openingSocket.onclose = null
        openingSocket.close()
      }
      if (seq === projectSequence) {
        loadingProject.value = false
        openingProjectId.value = null
        settleProjectUpdates()
      }
    }
  }

  async function unloadProject(isCurrent: () => boolean = () => true): Promise<boolean> {
    ++viewSequence
    const seq = ++projectSequence
    projectEpoch.value = seq
    const pid = currentProject.value?.id
    loadingProject.value = true
    openingProjectId.value = null
    try {
      if (pid) await canvasPersistence?.flush(pid)
      if (seq !== projectSequence || currentProject.value?.id !== pid || !isCurrent()) return false
      disconnectWebSocket()
      currentProject.value = null
      selectedDeviceId.value = null
      selectedDeviceIds.value = []
      activeView.value = 'topology'
      pendingIntent.value = null
      inspectorVisible.value = false
      inspectorDeviceId.value = null
      inspectorTab.value = 'info'
      portPanelVisible.value = false
      portPanelDeviceId.value = null
      devices.value = []
      links.value = []
      racks.value = []
      annotations.value = []
      clearNetworkState()
      clearHealthCursor()
      closeHealthPanel()
      savedCanvasPrefs.value = null
      canvasLayouts.value = []
      activeCanvasLayoutId.value = ''
      healthReport.value = null
      bom.value = emptyBOM()
      projectSettings.value = emptyProjectSettings()
      aggregateLinksMode.value = false
      void refreshProjects().catch(logBackgroundError)
      return true
    } catch (e) {
      if (seq !== projectSequence || !isCurrent()) return false
      throw e
    } finally {
      if (seq === projectSequence) {
        loadingProject.value = false
        openingProjectId.value = null
        settleProjectUpdates()
      }
    }
  }

  function openProject(projectId: string): Promise<boolean> {
    return navigationDriver ? navigationDriver.openProject(projectId) : loadProject(projectId)
  }

  function closeCurrentProject(): Promise<boolean> {
    return navigationDriver ? navigationDriver.closeCurrentProject() : unloadProject()
  }

  // Router-only application entry: reuse the existing save and request-epoch
  // guards without recursively issuing another navigation command.
  async function applyNavigationTarget(
    projectId: string | null,
    view: WorkspaceViewKey,
    intent?: WorkspaceViewIntent,
    isCurrent: () => boolean = () => true
  ): Promise<boolean> {
    if (!isCurrent()) return false
    if (projectId !== currentProject.value?.id && inspectorVisible.value) {
      if (!await closeInspector(false, isCurrent) || !isCurrent()) return false
    }
    if (!projectId) {
      if (!currentProject.value && !loadingProject.value) return true
      return await unloadProject(isCurrent)
    }
    if (projectId !== currentProject.value?.id || loadingProject.value) {
      if (!await loadProject(projectId, isCurrent)) return false
    }
    if (!isCurrent()) return false
    if (view !== activeView.value || intent) return await activateView(view, intent, isCurrent)
    return true
  }

  async function refreshCurrentProjectMeta() {
    const pid = currentProject.value?.id
    if (!pid) return
    await reloadByScopes(pid, ['project'])
    await refreshProjects()
  }

  async function reloadProjectAll(pid?: string) {
    const targetId = pid || currentProject.value?.id
    const epoch = projectSequence
    if (!targetId || targetId !== currentProject.value?.id || loadingProject.value) return
    await canvasPersistence?.flush(targetId)
    if (epoch !== projectSequence || targetId !== currentProject.value?.id || loadingProject.value) return
    const isCurrent = projectGuard(targetId, [])
    // A newer request for one scope must not discard unrelated snapshot resources.
    const guards = new Map(projectResources.map((resource) => [resource, projectGuard(targetId, [resource])]))
    const snap = await api.getProjectSnapshot(targetId)
    if (!isCurrent() || (snap.project && snap.project.id !== targetId)) return
    applyProjectSnapshot(snap, null, (resource) => guards.get(resource)!())
    void refreshNetworkData(targetId).catch(logBackgroundError)
  }

  function clearNetworkState() {
    vrfs.value = []
    vlans.value = []
    ipPrefixes.value = []
    ipAddresses.value = []
    deviceLags.value = []
    portL2L3Configs.value = []
    l3Interfaces.value = []
    gatewayGroups.value = []
    haDomains.value = []
    hasL2L3Data.value = false
  }

  function applyNetworkSnapshot(snap: ProjectNetworkSnapshot | null | undefined) {
    if (!snap) {
      clearNetworkState()
      return
    }
    vrfs.value = snap.vrfs || []
    vlans.value = snap.vlans || []
    ipPrefixes.value = snap.prefixes || []
    ipAddresses.value = snap.ip_addresses || []
    deviceLags.value = snap.lags || []
    portL2L3Configs.value = snap.port_configs || []
    l3Interfaces.value = snap.l3_interfaces || []
    gatewayGroups.value = snap.gateway_groups || []
    haDomains.value = snap.ha_domains || []
    hasL2L3Data.value = Boolean(snap.has_l2l3_data)
  }

  async function refreshNetworkData(pid?: string) {
    const targetId = pid || currentProject.value?.id
    if (!targetId) return
    const isCurrent = projectGuard(targetId, ['network'])
    const snap = await networkApi.getSnapshot(targetId)
    if (isCurrent()) applyNetworkSnapshot(snap)
  }

  async function reloadByScopes(pid: string, scopes: string[]) {
    if (pid !== currentProject.value?.id || loadingProject.value) return
    if (!scopes.length) return reloadProjectAll(pid)
    const requested = new Set(scopes.filter((s) => projectResources.includes(s) || s === 'positions' || s === 'vrfs' || s === 'vlans' || s === 'ipam' || s === 'l2l3'))
    if (requested.has('positions')) requested.add('devices')
    if (requested.has('vrfs') || requested.has('vlans') || requested.has('ipam') || requested.has('l2l3')) requested.add('network')
    requested.delete('positions')
    requested.delete('vrfs')
    requested.delete('vlans')
    requested.delete('ipam')
    requested.delete('l2l3')
    if (requested.size === 0) return reloadProjectAll(pid)
    const epoch = projectSequence
    if (requested.has('devices') || requested.has('canvas')) await canvasPersistence?.flush(pid)
    if (epoch !== projectSequence || pid !== currentProject.value?.id || loadingProject.value) return
    await Promise.all([...requested].map(async (scope) => {
      const isCurrent = projectGuard(pid, [scope])
      switch (scope) {
        case 'project': {
          const [proj, settings] = await Promise.all([api.getProject(pid, false), api.getProjectSettings(pid)])
          if (isCurrent() && proj.id === pid) { currentProject.value = proj; projectSettings.value = settings || emptyProjectSettings() }
          break
        }
        case 'devices': {
          const rows = (await api.listDevices(pid)) || []
          if (isCurrent()) { devices.value = canvasPersistence?.mergeDevices(pid, rows) || rows; checkInspectorDevice() }
          break
        }
        case 'links': { const rows = await api.listLinks(pid); if (isCurrent()) links.value = rows || []; break }
        case 'racks': { const rows = await api.listRacks(pid); if (isCurrent()) racks.value = rows || []; break }
        case 'bom': { const value = await api.getBOMSummary(pid); if (isCurrent()) bom.value = value || emptyBOM(); break }
        case 'health': { const value = await api.runHealthCheck(pid); if (isCurrent()) healthReport.value = value || null; break }
        case 'canvas': { const value = await api.getCanvasState(pid); if (isCurrent()) applyCanvasState(pid, value); break }
        case 'network': { const value = await networkApi.getSnapshot(pid); if (isCurrent()) applyNetworkSnapshot(value); break }
      }
    }))
  }

  function logBackgroundError(error: unknown) {
    feLogger.error('workspace', `Background refresh failed: ${String(error)}`)
  }

  function normalizeProjectScopes(scopes: string[]): string[] {
    const out: string[] = []
    const seen = new Set<string>()
    for (const s of scopes) {
      let target = s
      if (s === 'positions') target = 'devices'
      else if (s === 'vrfs' || s === 'vlans' || s === 'ipam' || s === 'l2l3') target = 'network'
      if (projectResources.includes(target) && !seen.has(target)) {
        seen.add(target)
        out.push(target)
      }
    }
    return out
  }

  function queueProjectScopes(pid: string, scopes: string[]) {
    const dirty = pendingProjectScopes.get(pid) || new Set<string>()
    const known = normalizeProjectScopes(scopes)
    for (const scope of known.length ? known : ['*']) dirty.add(scope)
    pendingProjectScopes.set(pid, dirty)
  }

  function drainProjectUpdates(pid: string): Promise<void> {
    if (loadingProject.value || currentProject.value?.id !== pid) return Promise.resolve()
    const epoch = projectSequence
    const active = projectUpdateDrains.get(pid)
    if (active?.epoch === epoch) return active.promise
    const drain = async () => {
      while (currentProject.value?.id === pid && epoch === projectSequence && !loadingProject.value) {
        const dirty = pendingProjectScopes.get(pid)
        if (!dirty?.size) return
        pendingProjectScopes.delete(pid)
        try {
          if (dirty.has('*')) await reloadProjectAll(pid)
          else await reloadByScopes(pid, [...dirty])
        } catch (error) {
          // Keep dirty work for the next event/handshake. Retrying immediately on
          // persistent HTTP or save errors would create an unbounded refresh loop.
          if (currentProject.value?.id === pid && epoch === projectSequence) queueProjectScopes(pid, [...dirty])
          throw error
        }
      }
    }
    const state = { epoch, promise: Promise.resolve() as Promise<void> }
    state.promise = drain().finally(() => {
      if (projectUpdateDrains.get(pid) === state) projectUpdateDrains.delete(pid)
    })
    projectUpdateDrains.set(pid, state)
    return state.promise
  }

  function settleProjectUpdates() {
    const pid = currentProject.value?.id
    for (const dirtyPid of pendingProjectScopes.keys()) if (dirtyPid !== pid) pendingProjectScopes.delete(dirtyPid)
    if (pid && ws && socketProjectEpoch !== projectSequence) {
      disconnectWebSocket()
      connectWebSocket()
    }
    if (pid) void drainProjectUpdates(pid).catch(logBackgroundError)
  }

  function disconnectWebSocket() {
    ++socketSequence
    reconnectDelay = 1000
    if (reconnectTimer) clearTimeout(reconnectTimer)
    reconnectTimer = null
    const socket = ws
    ws = null
    if (socket) { socket.onclose = null; socket.onmessage = null; socket.onopen = null; socket.close() }
  }

  function connectWebSocket(resuming = true, subscribedSocket: WebSocket | null = null) {
    const pid = currentProject.value?.id
    if (typeof window === 'undefined' || !pid) return
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) return
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const epoch = projectSequence
    const connection = ++socketSequence
    const socket = subscribedSocket || new WebSocket(`${proto}//${window.location.host}/api/v1/ws?projectId=${encodeURIComponent(pid)}&clientId=${encodeURIComponent(CLIENT_ID)}`)
    ws = socket
    socketProjectEpoch = epoch
    let synchronized = false
    const ownsSocket = () => ws === socket && socketSequence === connection
    socket.onopen = () => {
      if (synchronized || !ownsSocket() || epoch !== projectSequence || currentProject.value?.id !== pid) return
      synchronized = true
      reconnectDelay = 1000
      // Initial subscriptions buffered events before the snapshot request;
      // only recovery needs a full sync. Drain buffered scopes after loading.
      if (resuming) queueProjectScopes(pid, [])
      void drainProjectUpdates(pid).catch(logBackgroundError)
    }
    socket.onmessage = (ev) => {
      if (!ownsSocket() || (!loadingProject.value && epoch !== projectSequence)) return
      let msg: any
      try { msg = JSON.parse(ev.data) } catch { return }
      if (msg.type !== 'EVENT_PROJECT_UPDATED') return
      const scopes: string[] = Array.isArray(msg.scope) ? msg.scope.filter((s: unknown): s is string => typeof s === 'string') : []
      const globalProjectChange = msg.project_id === '' && normalizeProjectScopes(scopes).length > 0
      if (msg.source_client_id === CLIENT_ID && !globalProjectChange) return
      if (scopes.includes('device_center')) void refreshDeviceCenter().catch(logBackgroundError)
      if (scopes.includes('projects')) void refreshProjects().catch(logBackgroundError)
      const openedPid = openingProjectId.value || currentProject.value?.id
      const projectScoped = msg.project_id === pid && (pid === currentProject.value?.id || pid === openingProjectId.value)
      const globalProjectScopes = msg.project_id === ''
        ? normalizeProjectScopes(scopes)
        : []
      const globalScoped = msg.project_id === '' && Boolean(openedPid) && globalProjectScopes.length > 0
      if (projectScoped || globalScoped) {
        const targetPid = projectScoped ? pid : openedPid!
        queueProjectScopes(targetPid, projectScoped ? scopes : globalProjectScopes)
        void drainProjectUpdates(targetPid).catch(logBackgroundError)
      }
    }
    socket.onclose = (ev) => {
      if (!ownsSocket()) return
      ws = null
      if (ev.code === 1008 || !canSendSessionRequest()) {
        void auth.session().catch(logBackgroundError)
        return
      }
      if (currentProject.value?.id && !reconnectTimer) {
        reconnectTimer = setTimeout(() => { reconnectTimer = null; connectWebSocket() }, reconnectDelay)
        reconnectDelay = Math.min(reconnectDelay * 2, 30000)
      }
    }
  }

  return {
    systemInfo,
    projects,
    currentProject,
    projectEpoch: computed(() => projectEpoch.value),
    captureProjectContext,
    isProjectContextCurrent,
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
    projectTemplateScopeRestricted,
    projectOpticScopeRestricted,
    allowedTemplateIdSet,
    projectTemplates,
    projectFixedTemplates,
    projectChassisTemplates,
    projectOpticModules,
    isOpticModelAllowedInProject,
    isOpticalFiberAllowedInProject,
    linecards,
    devices,
    projectChassisDevices,
    links,
    racks,
    annotations,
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
    inspectorPinned,
    inspectorDevice,
    portPanelVisible,
    portPanelDeviceId,
    portPanelDevice,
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
    reloadByScopes,
    registerCanvasPersistence,
    invalidateProjectResources,
    guardProjectResources: projectGuard,
    registerInspectorLeaveGuard,
    openHealthPanel,
    closeHealthPanel,
    toggleHealthPanel,
    setHealthCursor,
    clearHealthCursor,
    returnToHealthList,
    openInspector,
    closeInspector,
    setInspectorPinned,
    toggleInspectorPinned,
    beginInspectorPointerGesture,
    endInspectorPointerGesture,
    markInspectorTriggered,
    consumeInspectorTriggered,
    openPortPanel,
    closePortPanel,
    navigateToView,
    registerNavigationDriver,
    applyNavigationTarget,
    consumeViewIntent,
    // L2/L3 state & actions
    vrfs,
    vlans,
    ipPrefixes,
    ipAddresses,
    deviceLags,
    portL2L3Configs,
    l3Interfaces,
    gatewayGroups,
    haDomains,
    hasL2L3Data,
    refreshNetworkData,
    clearNetworkState
  }
})
