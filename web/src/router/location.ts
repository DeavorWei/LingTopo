import type { RouteLocationNormalized, RouteLocationRaw } from 'vue-router'
import type { WorkspaceViewKey } from '@/stores/workspace'

export type PanelKey = '' | 'catalog' | 'backups'
export type LinkTab = 'links' | 'ports' | 'oob'
export type NetworkTab = 'vrfs' | 'vlans' | 'ipam' | 'interfaces'
export type SettingsTab = 'meta' | 'space' | 'catalog' | 'rules' | 'health'
export type BomTab = 'procurement' | 'optics' | 'cables'
export type CatalogTab = 'fixed' | 'chassis' | 'cards' | 'specs' | 'media' | 'aliases'
export type MediaTab = 'optics' | 'fibers'
export type BackupTab = 'recycle' | 'backups' | 'diff'
export type ExportTab = 'package' | 'drawings' | 'history'

export interface AppLocation {
  projectId: string | null
  view: WorkspaceViewKey
  tab: string
  room: string
  panel: PanelKey
  panelTab: string
  mediaTab: MediaTab
  health: boolean
}

export const workspaceViews: WorkspaceViewKey[] = ['topology', 'devices', 'links', 'network', 'racks', 'bom', 'export', 'settings']
export const pageTabs = {
  links: ['links', 'ports', 'oob'],
  network: ['vrfs', 'vlans', 'ipam', 'interfaces'],
  settings: ['space', 'meta', 'catalog', 'rules', 'health'],
  bom: ['procurement', 'optics', 'cables'],
  export: ['package', 'drawings', 'history']
} as const
export const panelTabs = {
  catalog: ['fixed', 'chassis', 'cards', 'specs', 'media', 'aliases'],
  backups: ['recycle', 'backups', 'diff']
} as const

function one(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function member<T extends string>(value: unknown, choices: readonly T[]): T {
  return choices.includes(value as T) ? value as T : choices[0]!
}

export function defaultTab(view: WorkspaceViewKey): string {
  return view in pageTabs ? pageTabs[view as keyof typeof pageTabs][0] : ''
}

export function hubLocation(): AppLocation {
  return { projectId: null, view: 'topology', tab: '', room: '', panel: '', panelTab: '', mediaTab: 'optics', health: false }
}

// Strict allowlists keep credentials, unknown query keys and repeated values out
// of canonical URLs. URL state describes navigation, never editable project data.
export function readLocation(route: Pick<RouteLocationNormalized, 'params' | 'query'> & { name?: RouteLocationNormalized['name'] | null }): AppLocation {
  const result = hubLocation()
  const projectId = one(route.params.projectId)
  if (route.name === 'workspace' && /^[a-zA-Z0-9_-]{1,128}$/.test(projectId)) {
    result.projectId = projectId
    result.view = member(one(route.params.view), workspaceViews)
    if (result.view in pageTabs) {
      result.tab = member(one(route.query.tab), pageTabs[result.view as keyof typeof pageTabs])
    }
    if (result.view === 'racks') result.room = one(route.query.room).slice(0, 200)
    result.health = route.query.health === '1'
  }
  const panel = one(route.query.panel)
  if (result.projectId && panel === 'export') {
    result.view = 'export'
    result.tab = member(one(route.query.panelTab), pageTabs.export)
    result.room = ''
    result.panel = ''
    result.panelTab = ''
  } else if (panel === 'catalog' || (result.projectId && panel === 'backups')) {
    result.panel = panel
    result.panelTab = member(one(route.query.panelTab), panelTabs[panel])
    if (panel === 'catalog' && result.panelTab === 'media') {
      result.mediaTab = member(one(route.query.media), ['optics', 'fibers'] as const)
    }
  }
  return result
}

export function locationToRoute(location: AppLocation): Exclude<RouteLocationRaw, string> {
  const query: Record<string, string> = {}
  if (location.projectId) {
    if (location.tab && location.tab !== defaultTab(location.view)) query.tab = location.tab
    if (location.view === 'racks' && location.room) query.room = location.room
    if (location.health) query.health = '1'
  }
  if (location.panel) {
    query.panel = location.panel
    if (location.panelTab && location.panelTab !== panelTabs[location.panel][0]) query.panelTab = location.panelTab
    if (location.panel === 'catalog' && location.panelTab === 'media' && location.mediaTab === 'fibers') query.media = 'fibers'
  }
  return {
    path: location.projectId ? `/projects/${encodeURIComponent(location.projectId)}/${location.view}` : '/projects',
    query
  }
}
