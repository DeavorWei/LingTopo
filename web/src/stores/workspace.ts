import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { api, CLIENT_ID } from '@/api/client'
import { feLogger } from '@/utils/fe_logger'
import type {
  BOMSummaryResponse,
  DeviceTemplate,
  InterfaceTypeDict,
  LinecardTemplate,
  ProjectCabinet,
  ProjectDevice,
  ProjectLink,
  ProjectRegistry,
  SystemInfo
} from '@/types/models'

export const useWorkspaceStore = defineStore('workspace', () => {
  const systemInfo = ref<SystemInfo | null>(null)
  const projects = ref<ProjectRegistry[]>([])
  const currentProject = ref<ProjectRegistry | null>(null)

  // Global Device Center state (shared across all projects)
  const interfaceTypes = ref<InterfaceTypeDict[]>([])
  const templates = ref<DeviceTemplate[]>([])
  const linecards = ref<LinecardTemplate[]>([])

  // Current isolated project state
  const devices = ref<ProjectDevice[]>([])
  const links = ref<ProjectLink[]>([])
  const racks = ref<ProjectCabinet[]>([])
  const bom = ref<BOMSummaryResponse>({
    optics_totals: [],
    optics_by_device: [],
    cable_purchase: [],
    cross_room_routes: [],
    cross_cabinet_routes: [],
    total_optics_count: 0,
    total_cables_count: 0,
    missing_length_count: 0,
    media_warning_count: 0
  })

  // UI selection & display toggles
  const selectedDeviceId = ref<string | null>(null)
  const aggregateLinksMode = ref<boolean>(true)
  const loadingProject = ref<boolean>(false)

  let ws: WebSocket | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null

  const selectedDevice = computed(() =>
    devices.value.find((d) => d.id === selectedDeviceId.value) || null
  )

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

  const uniqueRegions = computed(() => {
    const s = new Set<string>()
    for (const d of devices.value) {
      if (d.region?.trim()) s.add(d.region.trim())
    }
    return Array.from(s).sort()
  })

  const uniqueRooms = computed(() => {
    const s = new Set<string>()
    for (const d of devices.value) {
      if (d.room?.trim()) s.add(d.room.trim())
    }
    return Array.from(s).sort()
  })

  const uniqueCabinets = computed(() => {
    const s = new Set<string>()
    for (const d of devices.value) {
      if (d.cabinet?.trim()) s.add(d.cabinet.trim())
    }
    return Array.from(s).sort()
  })

  async function initGlobalData() {
    const [sys, projs, ifSpecs, tpls, cards] = await Promise.all([
      api.getSystemInfo(),
      api.listProjects(),
      api.listInterfaceTypes(),
      api.listTemplates(),
      api.listLinecards()
    ])
    systemInfo.value = sys
    projects.value = projs || []
    interfaceTypes.value = ifSpecs || []
    templates.value = tpls || []
    linecards.value = cards || []
    connectWebSocket()
  }

  async function refreshProjects() {
    projects.value = (await api.listProjects()) || []
  }

  async function refreshDeviceCenter() {
    const [ifSpecs, tpls, cards] = await Promise.all([
      api.listInterfaceTypes(),
      api.listTemplates(),
      api.listLinecards()
    ])
    interfaceTypes.value = ifSpecs || []
    templates.value = tpls || []
    linecards.value = cards || []
  }

  async function openProject(projectId: string) {
    loadingProject.value = true
    try {
      const proj = await api.getProject(projectId, true)
      currentProject.value = proj
      selectedDeviceId.value = null
      await reloadProjectAll(projectId)
      sendWSSubscribe(projectId)
      feLogger.info('workspace', `Entered project ${proj.name} (${proj.id})`)
    } finally {
      loadingProject.value = false
    }
  }

  function closeCurrentProject() {
    currentProject.value = null
    selectedDeviceId.value = null
    devices.value = []
    links.value = []
    racks.value = []
    sendWSSubscribe('')
    void refreshProjects()
  }

  async function reloadProjectAll(pid?: string) {
    const targetId = pid || currentProject.value?.id
    if (!targetId) return
    const [devs, lnks, rks, bomRes] = await Promise.all([
      api.listDevices(targetId),
      api.listLinks(targetId),
      api.listRacks(targetId),
      api.getBOMSummary(targetId)
    ])
    devices.value = devs || []
    links.value = lnks || []
    racks.value = rks || []
    bom.value = bomRes
  }

  function connectWebSocket() {
    if (typeof window === 'undefined') return
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      return
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const pid = currentProject.value?.id || ''
    const url = `${proto}//${window.location.host}/api/v1/ws?projectId=${encodeURIComponent(pid)}&clientId=${encodeURIComponent(CLIENT_ID)}`
    ws = new WebSocket(url)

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
          void reloadProjectAll(currentProject.value.id)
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
    templates,
    fixedTemplates,
    chassisTemplates,
    linecards,
    devices,
    projectChassisDevices,
    links,
    racks,
    bom,
    selectedDeviceId,
    selectedDevice,
    aggregateLinksMode,
    loadingProject,
    uConflictCount,
    uniqueRegions,
    uniqueRooms,
    uniqueCabinets,
    initGlobalData,
    refreshProjects,
    refreshDeviceCenter,
    openProject,
    closeCurrentProject,
    reloadProjectAll
  }
})
