import type { CanvasFilterState, ProjectDevice, ProjectLink, DeviceStatus, TagFilterMode } from '@/types/models'
import { matchesDeviceTags, UNTAGGED_TAG } from '@/utils/device_tags'

export const DEFAULT_CANVAS_FILTER: CanvasFilterState = {
  enabled: false,
  tagMode: 'any',
  tags: [],
  includeUntagged: false,
  linkTags: [],
  linkTagMode: 'any',
  regions: [],
  rooms: [],
  tiers: [],
  categories: [],
  formFactors: [],
  statuses: [],
  roles: [],
  keyword: '',
  pinnedVisibleIds: [],
  pinnedHiddenIds: []
}

const STATUS_VALUES: readonly DeviceStatus[] = ['new', 'reused', 'relocated', 'retired']
const FORM_FACTOR_VALUES = ['fixed', 'chassis'] as const

function stringList(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return [...new Set(value.filter((item): item is string => typeof item === 'string').map((item) => item.trim()).filter(Boolean))]
}

/** Normalize stale and partial persisted preferences without mutating their source object. */
export function normalizeCanvasFilterState(raw: unknown): CanvasFilterState {
  const value = raw && typeof raw === 'object' ? raw as Partial<CanvasFilterState> : {}
  return {
    enabled: value.enabled === true,
    tagMode: value.tagMode === 'all' || value.tagMode === 'exclude' ? value.tagMode : 'any',
    tags: stringList(value.tags),
    includeUntagged: value.includeUntagged === true,
    linkTags: stringList(value.linkTags),
    linkTagMode: value.linkTagMode === 'all' || value.linkTagMode === 'exclude' ? value.linkTagMode : 'any',
    regions: stringList(value.regions),
    rooms: stringList(value.rooms),
    tiers: stringList(value.tiers),
    categories: stringList(value.categories),
    formFactors: stringList(value.formFactors).filter((item): item is 'fixed' | 'chassis' => FORM_FACTOR_VALUES.includes(item as 'fixed' | 'chassis')),
    statuses: stringList(value.statuses).filter((item): item is DeviceStatus => STATUS_VALUES.includes(item as DeviceStatus)),
    roles: stringList(value.roles),
    keyword: typeof value.keyword === 'string' ? value.keyword : '',
    pinnedVisibleIds: stringList(value.pinnedVisibleIds),
    pinnedHiddenIds: stringList(value.pinnedHiddenIds)
  }
}

function matchesAny(values: readonly string[], candidate: string | null | undefined): boolean {
  return values.length === 0 || values.includes(candidate || '')
}

export function matchesCanvasFilter(device: ProjectDevice, state: CanvasFilterState): boolean {
  if (!device.on_canvas) return false
  if (state.pinnedHiddenIds.includes(device.id)) return false
  if (!state.enabled) return true
  if (state.pinnedVisibleIds.includes(device.id)) return true
  if ((state.tags.length > 0 || state.includeUntagged) && !matchesDeviceTags(device.tags, state.tags, state.tagMode, state.includeUntagged)) return false
  if (!matchesAny(state.regions, device.region)) return false
  if (!matchesAny(state.rooms, device.room)) return false
  if (!matchesAny(state.tiers, device.tier)) return false
  if (!matchesAny(state.categories, device.category)) return false
  if (state.formFactors.length > 0 && !state.formFactors.includes(device.form_factor)) return false
  if (state.statuses.length > 0 && !state.statuses.includes(device.status)) return false
  if (!matchesAny(state.roles, device.role)) return false
  const keyword = state.keyword.trim().toLowerCase()
  if (keyword && ![device.hostname, device.mgmt_ip, device.model, device.cabinet].some((field) => (field || '').toLowerCase().includes(keyword))) return false
  return true
}

/** Same matching rules as the `link_tag` condition of link color rules. */
function matchesCanvasLinkTags(linkTags: readonly string[] | undefined, selected: readonly string[], mode: TagFilterMode): boolean {
  const have = new Set((linkTags || []).map((tag) => tag.trim().toLowerCase()).filter(Boolean))
  const wanted = new Set<string>()
  let includeUntagged = false
  for (const raw of selected) {
    const key = (raw || '').trim().toLowerCase()
    if (!key) continue
    if (key === UNTAGGED_TAG) includeUntagged = true
    else wanted.add(key)
  }
  if (!includeUntagged && wanted.size === 0) return true
  if (mode === 'exclude') {
    if (includeUntagged && have.size === 0) return false
    return [...wanted].every((tag) => !have.has(tag))
  }
  if (mode === 'all') {
    if (includeUntagged && have.size > 0) return false
    return [...wanted].every((tag) => have.has(tag))
  }
  return (includeUntagged && have.size === 0) || [...wanted].some((tag) => have.has(tag))
}

/** Link tag filters only affect links; device visibility is governed by matchesCanvasFilter. */
export function matchesCanvasLinkFilter(link: Pick<ProjectLink, 'tags'>, state: CanvasFilterState): boolean {
  if (!state.enabled) return true
  if (state.linkTags.length === 0) return true
  return matchesCanvasLinkTags(link.tags, state.linkTags, state.linkTagMode)
}

export function getCanvasVisibility(devices: readonly ProjectDevice[], state: CanvasFilterState) {
  const visibleDevices = devices.filter((device) => matchesCanvasFilter(device, state))
  const visibleIds = new Set(visibleDevices.map((device) => device.id))
  return {
    visibleDevices,
    visibleIds,
    hiddenIds: new Set(devices.filter((device) => device.on_canvas && !visibleIds.has(device.id)).map((device) => device.id))
  }
}

/** Undirected BFS using only links whose two endpoints are in the currently visible graph. */
export function visibleConnectedComponent(startId: string, links: readonly ProjectLink[], visibleIds: ReadonlySet<string>): string[] {
  if (!visibleIds.has(startId)) return []
  const neighbors = new Map<string, Set<string>>()
  for (const link of links) {
    if (!visibleIds.has(link.src_device_id) || !visibleIds.has(link.dst_device_id)) continue
    const a = neighbors.get(link.src_device_id) || new Set<string>()
    const b = neighbors.get(link.dst_device_id) || new Set<string>()
    a.add(link.dst_device_id)
    b.add(link.src_device_id)
    neighbors.set(link.src_device_id, a)
    neighbors.set(link.dst_device_id, b)
  }
  const seen = new Set([startId])
  const queue = [startId]
  for (let index = 0; index < queue.length; index++) {
    for (const next of neighbors.get(queue[index]!) || []) {
      if (seen.has(next)) continue
      seen.add(next)
      queue.push(next)
    }
  }
  return queue
}

export interface CanvasPositionPatch { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }

/** If the new visible cluster overlaps stored hidden devices, translate the visible group to the right. */
export function offsetLayoutAroundHidden(
  patches: readonly CanvasPositionPatch[],
  hiddenDevices: readonly ProjectDevice[],
  nodeWidth = 190,
  nodeHeight = 90,
  gap = 180
): CanvasPositionPatch[] {
  if (patches.length === 0 || hiddenDevices.length === 0) return patches.map((patch) => ({ ...patch }))
  const hiddenRight = Math.max(...hiddenDevices.map((device) => device.canvas_x + nodeWidth))
  const hiddenTop = Math.min(...hiddenDevices.map((device) => device.canvas_y))
  const hiddenBottom = Math.max(...hiddenDevices.map((device) => device.canvas_y + nodeHeight))
  const visibleLeft = Math.min(...patches.map((patch) => patch.canvas_x))
  const visibleRight = Math.max(...patches.map((patch) => patch.canvas_x + nodeWidth))
  const visibleTop = Math.min(...patches.map((patch) => patch.canvas_y))
  const visibleBottom = Math.max(...patches.map((patch) => patch.canvas_y + nodeHeight))
  const overlapsX = visibleLeft < hiddenRight && visibleRight > Math.min(...hiddenDevices.map((device) => device.canvas_x))
  const overlapsY = visibleTop < hiddenBottom && visibleBottom > hiddenTop
  if (!overlapsX || !overlapsY) return patches.map((patch) => ({ ...patch }))
  const dx = hiddenRight + gap - visibleLeft
  return patches.map((patch) => ({ ...patch, canvas_x: Math.round(patch.canvas_x + dx) }))
}

export function canvasFilterFingerprint(filter: CanvasFilterState): string {
  return JSON.stringify(normalizeCanvasFilterState(filter))
}
