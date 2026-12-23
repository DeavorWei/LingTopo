import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const mocks = vi.hoisted(() => ({
  getProject: vi.fn(),
  listProjects: vi.fn(),
  getProjectSnapshot: vi.fn(),
  getNetworkSnapshot: vi.fn()
}))
vi.mock('@/api/client', () => ({ api: mocks, CLIENT_ID: 'audit-test' }))
vi.mock('@/api/network', () => ({ networkApi: { getSnapshot: mocks.getNetworkSnapshot } }))
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

import { useWorkspaceStore } from '@/stores/workspace'
import { injectLinkLegendIntoSVG, planLinkLegendExport } from '@/utils/link_legend_export'
import { resolveCanvasTheme } from '@/utils/canvas_theme'

describe('audit fix regressions', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    setActivePinia(createPinia())
  })
  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('[H-18] clears A network state and health cursor when direct loadProject commits B, before B network arrives', async () => {
    vi.stubGlobal('WebSocket', class {
      static OPEN = 1
      static CONNECTING = 0
      readyState = 1
      close() {}
    })
    const store = useWorkspaceStore()
    store.currentProject = { id: 'A', name: 'A' } as any
    const networkKeys = ['vrfs', 'vlans', 'ipPrefixes', 'ipAddresses', 'deviceLags', 'portL2L3Configs', 'l3Interfaces', 'gatewayGroups', 'haDomains'] as const
    for (const key of networkKeys) store[key] = [{ id: 'A-only' }] as any
    store.hasL2L3Data = true
    store.healthCursorIssues = [{ rule_id: 'R-25' }, { rule_id: 'R-31' }] as any
    store.healthCursorIndex = 1
    store.healthCursorActive = true
    store.healthPanelOpen = true
    const projectB = { id: 'B', name: 'B', db_filename: 'B.ltopo' }
    mocks.getProject.mockResolvedValue(projectB)
    mocks.listProjects.mockResolvedValue([])
    mocks.getProjectSnapshot.mockResolvedValue({ project: projectB, devices: [], links: [], racks: [], canvas: null, settings: null })
    let resolveNetwork!: (value: null) => void
    mocks.getNetworkSnapshot.mockImplementation(() => new Promise((resolve) => { resolveNetwork = resolve }))
    try {
       // The store exposes the direct load path through openProject when no
       // navigation driver is installed.
       expect(await store.openProject('B')).toBe(true)
      expect(store.currentProject?.id).toBe('B')
      expect(mocks.getNetworkSnapshot).toHaveBeenCalledWith('B')
      // B's network request is still pending: clearing must not depend on its response.
      for (const key of networkKeys) expect(store[key], key).toEqual([])
      expect(store.hasL2L3Data).toBe(false)
      expect(store.healthCursorIssues).toEqual([])
      expect(store.healthCursorIndex).toBe(0)
      expect(store.healthCursorActive).toBe(false)
      expect(store.healthPanelOpen).toBe(false)
    } finally {
      resolveNetwork?.(null)
    }
  })

  it('[Low] inserts an SVG namespace legend without parsing untrusted labels or attributes', () => {
    const ns = 'http://www.w3.org/2000/svg'
    const svg = document.createElementNS(ns, 'svg')
    const label = '<script>alert("x")</script> & text'
    const key = '" onload="alert(1)'
    const plan = planLinkLegendExport({ x: 0, y: 0, width: 100, height: 100 },
      [{ key, label, color: '#123456', ruleIds: [] }],
      { background: '#ffffff', border: '#cccccc', text: '#000000', title: '#000000' })
    expect(plan).not.toBeNull()
    const create = vi.spyOn(document, 'createElementNS')
    injectLinkLegendIntoSVG(svg, plan)
    expect(create).toHaveBeenCalledWith(ns, 'g')
    const group = svg.querySelector('g[data-lt-link-legend="1"]')!
    expect(group.namespaceURI).toBe(ns)
    expect(group.textContent).toContain(label)
    expect(svg.querySelector('script')).toBeNull()
    expect(svg.querySelector('[onload]')).toBeNull()
    expect(group.querySelector('line')?.getAttribute('data-lt-legend-item')).toBe(key)
    expect(new XMLSerializer().serializeToString(svg)).toContain('&lt;script&gt;')
    injectLinkLegendIntoSVG(svg, plan)
    expect(svg.querySelectorAll('g[data-lt-link-legend="1"]')).toHaveLength(1)
  })

  it.each(['#1234', '#12345'])('[Low] rejects invalid hex length: %s', (color) => {
    expect(resolveCanvasTheme('custom', color).bg).toBe('#f8fafc')
  })

  it.each(['#123', '#aBc', '#123456', '#aBcDeF'])('[Low] accepts valid hex length: %s', (color) => {
    expect(resolveCanvasTheme('custom', color).bg).toBe(color)
  })
})
