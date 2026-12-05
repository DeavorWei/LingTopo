import { describe, expect, it, beforeEach, afterEach, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'

const apiMock = vi.hoisted(() => ({
  getProject: vi.fn(),
  getProjectSnapshot: vi.fn(),
  getCanvasState: vi.fn(),
  listDevices: vi.fn(),
  listLinks: vi.fn(),
  listRacks: vi.fn(),
  getProjectSettings: vi.fn(),
  getBOMSummary: vi.fn(),
  runHealthCheck: vi.fn(),
  listProjects: vi.fn(),
  getSystemInfo: vi.fn(),
  listInterfaceTypes: vi.fn(),
  listTemplates: vi.fn(),
  listLinecards: vi.fn(),
  listOpticModules: vi.fn(),
  listFiberTypes: vi.fn(),
  listPortAliases: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: apiMock, CLIENT_ID: 'test-client' }))
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

import { useWorkspaceStore } from '@/stores/workspace'
import { createPinia, setActivePinia } from 'pinia'

const project = (id: string) => ({ id, name: id, db_filename: id + '.ltopo' }) as any
const snapshot = (id: string, devices: any[] = []) => ({ project: project(id), devices, links: [], racks: [], canvas: null, settings: null })

describe('workspace project concurrency guards', () => {
  const sockets: any[] = []
  afterEach(() => { vi.unstubAllGlobals() })
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
    sockets.length = 0
    vi.stubGlobal('WebSocket', class {
      static OPEN = 1
      static CONNECTING = 0
      readyState = 1
      onmessage: ((event: { data: string }) => void) | null = null
      onclose: (() => void) | null = null
      onopen: (() => void) | null = null
      close = vi.fn()
      constructor(public url: string) { sockets.push(this) }
    })
  })

  it('keeps the newest openProject result when A resolves after B', async () => {
    let resolveA!: (v: any) => void
    let resolveB!: (v: any) => void
    apiMock.getProject.mockImplementation((id: string) => new Promise((resolve) => (id === 'A' ? (resolveA = resolve) : (resolveB = resolve))))
    apiMock.getProjectSnapshot.mockImplementation((id: string) => new Promise((resolve) => setTimeout(() => resolve(snapshot(id)), id === 'A' ? 0 : 0)))
    const store = useWorkspaceStore()
    const a = store.openProject('A')
    const b = store.openProject('B')
    resolveB(project('B'))
    await Promise.resolve()
    resolveA(project('A'))
    await Promise.all([a, b])
    expect(store.currentProject?.id).toBe('B')
    expect(store.loadingProject).toBe(false)
  })

  it('does not let an older scoped reload overwrite a newer response', async () => {
    const store = useWorkspaceStore()
    store.currentProject = project('P')
    let resolveOld!: (v: any) => void
    let resolveNew!: (v: any) => void
    apiMock.listDevices
      .mockImplementationOnce(() => new Promise((resolve) => (resolveOld = resolve)))
      .mockImplementationOnce(() => new Promise((resolve) => (resolveNew = resolve)))
    const old = store.reloadByScopes('P', ['devices'])
    const newer = store.reloadByScopes('P', ['devices'])
    await Promise.resolve()
    await Promise.resolve()
    resolveNew([{ id: 'new' }])
    await Promise.resolve()
    resolveOld([{ id: 'old' }])
    await Promise.all([old, newer])
    expect(store.devices.map((d: any) => d.id)).toEqual(['new'])
  })

  it('applies unaffected snapshot resources when a newer scoped refresh wins one resource', async () => {
    const store = useWorkspaceStore()
    store.currentProject = project('P')
    store.devices = [{ id: 'before' }] as any
    let resolveSnapshot!: (value: any) => void
    apiMock.getProjectSnapshot.mockImplementationOnce(() => new Promise((resolve) => { resolveSnapshot = resolve }))
    const full = store.reloadProjectAll()
    await flushPromises()
    apiMock.listLinks.mockResolvedValueOnce([{ id: 'new-link' }])
    await store.reloadByScopes('P', ['links'])
    resolveSnapshot({ ...snapshot('P', [{ id: 'snapshot-device' }]), links: [{ id: 'old-link' }], racks: [{ id: 'snapshot-rack' }] })
    await full
    expect(store.links.map((row) => row.id)).toEqual(['new-link'])
    expect(store.devices.map((row) => row.id)).toEqual(['snapshot-device'])
    expect(store.racks.map((row) => row.id)).toEqual(['snapshot-rack'])
  })

  it('preserves resources edited during a same-project open while applying unchanged snapshot scopes', async () => {
    const store = useWorkspaceStore()
    store.currentProject = project('A')
    apiMock.getProject.mockResolvedValueOnce(project('A'))
    let resolveSnapshot!: (value: any) => void
    apiMock.getProjectSnapshot.mockImplementationOnce(() => new Promise((resolve) => { resolveSnapshot = resolve }))
    const opening = store.openProject('A')
    await flushPromises()
    store.devices = [{ id: 'local-device', canvas_x: 50, canvas_y: 60 }] as any
    store.savedCanvasPrefs = { canvasTheme: 'dark_tech' }
    store.invalidateProjectResources('A', ['devices', 'canvas'])
    resolveSnapshot({ ...snapshot('A', [{ id: 'stale-device' }]), links: [{ id: 'fresh-link' }], canvas: { prefs: { canvasTheme: 'pure_white' } } })
    await opening
    expect(store.devices[0].id).toBe('local-device')
    expect(store.savedCanvasPrefs?.canvasTheme).toBe('dark_tech')
    expect(store.links[0].id).toBe('fresh-link')
  })

  it('keeps the websocket disconnected while no project is open', async () => {
    apiMock.getSystemInfo.mockResolvedValue({})
    apiMock.listProjects.mockResolvedValue([])
    apiMock.listInterfaceTypes.mockResolvedValue([])
    apiMock.listTemplates.mockResolvedValue([])
    apiMock.listLinecards.mockResolvedValue([])
    apiMock.listOpticModules.mockResolvedValue([])
    apiMock.listFiberTypes.mockResolvedValue([])
    apiMock.listPortAliases.mockResolvedValue([])
    const socket = vi.fn()
    vi.stubGlobal('WebSocket', socket)
    const store = useWorkspaceStore()
    await store.initGlobalData()
    expect(socket).not.toHaveBeenCalled()
    expect(store.currentProject).toBeNull()
  })

  it('reloads each known scope without falling back to a full snapshot', async () => {
    const store = useWorkspaceStore()
    store.currentProject = project('P')
    apiMock.listDevices.mockResolvedValue([{ id: 'd' }])
    apiMock.listLinks.mockResolvedValue([{ id: 'l' }])
    await store.reloadByScopes('P', ['devices', 'links'])
    expect(apiMock.listDevices).toHaveBeenCalledWith('P')
    expect(apiMock.listLinks).toHaveBeenCalledWith('P')
    expect(apiMock.getProjectSnapshot).not.toHaveBeenCalled()
  })

  it('propagates open failures while clearing loading state', async () => {
    apiMock.getProject.mockRejectedValueOnce(new Error('offline'))
    apiMock.getProjectSnapshot.mockResolvedValueOnce(snapshot('P'))
    const store = useWorkspaceStore()
    await expect(store.openProject('P')).rejects.toThrow('offline')
    expect(store.loadingProject).toBe(false)
    expect(store.currentProject).toBeNull()
  })

  it.each(['open', 'snapshot', 'canvas'])('propagates a canvas flush failure before %s requests can replace local state', async (action) => {
    const store = useWorkspaceStore()
    store.currentProject = project('A')
    store.devices = [{ id: 'local' }] as any
    const flush = vi.fn().mockRejectedValue(new Error('save failed'))
    store.registerCanvasPersistence({ flush, mergeDevices: (_pid, rows) => rows, mergeAnnotations: (_pid, rows) => rows })
    const operation = action === 'open' ? store.openProject('B') : action === 'snapshot' ? store.reloadProjectAll() : store.reloadByScopes('A', ['canvas'])
    await expect(operation).rejects.toThrow('save failed')
    expect(flush).toHaveBeenCalledWith('A')
    expect(store.currentProject?.id).toBe('A')
    expect(store.devices[0].id).toBe('local')
    expect(apiMock.getProject).not.toHaveBeenCalled()
    expect(apiMock.getProjectSnapshot).not.toHaveBeenCalled()
    expect(apiMock.getCanvasState).not.toHaveBeenCalled()
    expect(store.loadingProject).toBe(false)
  })

  it('rejects a scoped response from an earlier visit to the same project', async () => {
    const store = useWorkspaceStore()
    store.currentProject = project('A')
    let resolveOld!: (rows: any[]) => void
    apiMock.listDevices.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve }))
    const old = store.reloadByScopes('A', ['devices'])
    await flushPromises()
    apiMock.getProject.mockImplementation(async (id) => project(id))
    apiMock.getProjectSnapshot.mockImplementation(async (id) => snapshot(id, [{ id: id + '-current' }]))
    await store.openProject('B')
    await store.openProject('A')
    resolveOld([{ id: 'stale-A' }])
    await old
    expect(store.devices[0].id).toBe('A-current')
    expect(sockets[0].close).toHaveBeenCalled()
  })

  it('filters websocket self events and reloads only named resources for a remote mixed-scope event', async () => {
    const store = useWorkspaceStore()
    apiMock.getProject.mockResolvedValue(project('A'))
    apiMock.getProjectSnapshot.mockResolvedValue(snapshot('A'))
    await store.openProject('A')
    const socket = sockets[0]
    expect(socket.url).toContain('projectId=A&clientId=test-client')
    apiMock.getProjectSnapshot.mockClear()
    apiMock.listDevices.mockResolvedValue([{ id: 'remote-device' }])
    apiMock.listLinks.mockResolvedValue([{ id: 'remote-link' }])
    socket.onmessage({ data: JSON.stringify({ type: 'EVENT_PROJECT_UPDATED', project_id: 'A', source_client_id: 'test-client', scope: ['devices', 'links'] }) })
    await flushPromises()
    expect(apiMock.listDevices).not.toHaveBeenCalled()
    socket.onmessage({ data: JSON.stringify({ type: 'EVENT_PROJECT_UPDATED', project_id: 'B', source_client_id: 'other', scope: ['devices'] }) })
    await flushPromises()
    expect(apiMock.listDevices).not.toHaveBeenCalled()
    socket.onmessage({ data: JSON.stringify({ type: 'EVENT_PROJECT_UPDATED', project_id: 'A', source_client_id: 'other', scope: ['devices', 'links'] }) })
    await flushPromises()
    expect(apiMock.listDevices).toHaveBeenCalledWith('A')
    expect(apiMock.listLinks).toHaveBeenCalledWith('A')
    expect(apiMock.getProjectSnapshot).not.toHaveBeenCalled()
    expect(store.devices[0].id).toBe('remote-device')
    expect(store.links[0].id).toBe('remote-link')
  })

  it.each(['other', 'test-client'])('converges %s global health and BOM events queued while switching projects', async (source) => {
    const store = useWorkspaceStore()
    apiMock.getProject.mockImplementation((id: string) => Promise.resolve(project(id)))
    apiMock.getProjectSnapshot.mockResolvedValueOnce(snapshot('A'))
    await store.openProject('A')
    const oldSocket = sockets[0]
    apiMock.runHealthCheck.mockResolvedValue({ source: 'global-health' })
    apiMock.getBOMSummary.mockResolvedValue({ source: 'global-bom' })
    let resolveB!: (value: any) => void
    apiMock.getProjectSnapshot.mockImplementationOnce(() => new Promise((resolve) => { resolveB = resolve }))
    const opening = store.openProject('B')
    await flushPromises()
    oldSocket.onmessage({ data: JSON.stringify({ type: 'EVENT_PROJECT_UPDATED', project_id: '', source_client_id: source, scope: ['health', 'bom'] }) })
    resolveB(snapshot('B'))
    await opening
    await flushPromises()
    expect(apiMock.runHealthCheck).toHaveBeenCalledWith('B')
    expect(apiMock.getBOMSummary).toHaveBeenCalledWith('B')
    expect(store.healthReport).toEqual({ source: 'global-health' })
    expect(store.bom).toEqual({ source: 'global-bom' })
  })
})
