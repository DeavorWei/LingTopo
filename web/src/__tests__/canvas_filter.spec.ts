import { describe, expect, it } from 'vitest'
import type { ProjectDevice, ProjectLink } from '@/types/models'
import { DEFAULT_CANVAS_FILTER, getCanvasVisibility, matchesCanvasFilter, matchesCanvasLinkFilter, normalizeCanvasFilterState, offsetLayoutAroundHidden, visibleConnectedComponent } from '@/utils/canvas_filter'

function device(id: string, patch: Partial<ProjectDevice> = {}): ProjectDevice {
  return { id, hostname: id, template_id: '', vendor: '', category: 'Switch', form_factor: 'fixed', model: 'model', role: 'core', tier: 'core', status: 'new', serial_no: '', region: 'north', room: 'r1', cabinet: '', u_start: null, u_height: 1, u_range_text: '', mgmt_ip: '', chassis_ready: false, on_canvas: true, canvas_x: 0, canvas_y: 0, remark: '', total_ports: 0, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: null, u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: '', tags: [], ...patch }
}

function link(src: string, dst: string): ProjectLink {
  return { src_device_id: src, dst_device_id: dst } as ProjectLink
}

describe('canvas filter engine', () => {
  it('normalizes old and partial persisted filters without sharing arrays', () => {
    const normalized = normalizeCanvasFilterState({ tags: [' LAN ', 'LAN', null], statuses: ['new', 'bogus'], tagMode: 'bad', enabled: true })
    expect(normalized).toMatchObject({ ...DEFAULT_CANVAS_FILTER, enabled: true, tags: ['LAN'], statuses: ['new'] })
    normalized.tags.push('changed')
    expect(DEFAULT_CANVAS_FILTER.tags).toEqual([])
  })

  it('matches tag modes case-insensitively and treats untagged as documented', () => {
    const tagged = device('a', { tags: ['Production', 'OOB'] })
    const empty = device('b')
    expect(matchesCanvasFilter(tagged, { ...DEFAULT_CANVAS_FILTER, enabled: true, tags: ['production'] })).toBe(true)
    expect(matchesCanvasFilter(tagged, { ...DEFAULT_CANVAS_FILTER, enabled: true, tagMode: 'all', tags: ['Production', 'missing'] })).toBe(false)
    expect(matchesCanvasFilter(tagged, { ...DEFAULT_CANVAS_FILTER, enabled: true, tagMode: 'exclude', tags: ['production'] })).toBe(false)
    expect(matchesCanvasFilter(empty, { ...DEFAULT_CANVAS_FILTER, enabled: true, tagMode: 'exclude', tags: ['production'] })).toBe(true)
    expect(matchesCanvasFilter(empty, { ...DEFAULT_CANVAS_FILTER, enabled: true, includeUntagged: true })).toBe(true)
    expect(matchesCanvasFilter(tagged, { ...DEFAULT_CANVAS_FILTER, enabled: true, includeUntagged: true })).toBe(false)
    expect(matchesCanvasFilter(empty, { ...DEFAULT_CANVAS_FILTER, enabled: true, tags: ['__untagged__'] })).toBe(true)
    expect(matchesCanvasFilter(tagged, { ...DEFAULT_CANVAS_FILTER, enabled: true, tags: ['__untagged__'] })).toBe(false)
  })

  it('applies pinned hidden, disabled bypass and pinned visible precedence without mutating on_canvas', () => {
    const row = device('a', { tags: ['x'] })
    expect(matchesCanvasFilter(row, { ...DEFAULT_CANVAS_FILTER, enabled: true, tags: ['y'], pinnedVisibleIds: ['a'] })).toBe(true)
    expect(matchesCanvasFilter(row, { ...DEFAULT_CANVAS_FILTER, enabled: false, pinnedHiddenIds: ['a'] })).toBe(false)
    expect(matchesCanvasFilter(row, { ...DEFAULT_CANVAS_FILTER, enabled: false, pinnedVisibleIds: ['a'] })).toBe(true)
    expect(matchesCanvasFilter(device('off', { on_canvas: false }), DEFAULT_CANVAS_FILTER)).toBe(false)
    expect(row.on_canvas).toBe(true)
  })

  it('ANDs field dimensions and lowercases trimmed keyword for searchable fields', () => {
    const row = device('a', { hostname: 'edge-a', cabinet: 'Cab-A', region: 'west' })
    const filter = { ...DEFAULT_CANVAS_FILTER, enabled: true, regions: ['west'], categories: ['Switch'], keyword: ' CAB-a ' }
    expect(matchesCanvasFilter(row, filter)).toBe(true)
    expect(matchesCanvasFilter(row, { ...filter, rooms: ['other'] })).toBe(false)
  })

  it('BFS includes only the visible undirected connected component', () => {
    const visible = new Set(['a', 'b', 'c'])
    const edges = [link('a', 'b'), link('c', 'b'), link('c', 'hidden'), link('x', 'y')]
    expect(visibleConnectedComponent('a', edges, visible)).toEqual(['a', 'b', 'c'])
    expect(visibleConnectedComponent('hidden', edges, visible)).toEqual([])
  })

  it('moves visible layout past hidden bounds only when the planned group overlaps', () => {
    const hidden = [device('h', { canvas_x: 100, canvas_y: 100 })]
    const patches = [{ id: 'v', on_canvas: true, canvas_x: 110, canvas_y: 110 }]
    expect(offsetLayoutAroundHidden(patches, hidden, 50, 40, 20)[0]?.canvas_x).toBe(170)
    expect(offsetLayoutAroundHidden(patches, [], 50, 40)).toEqual(patches)
    expect(patches[0]?.canvas_x).toBe(110)
  })

  it('normalizes link tag filters and keeps old filters backward compatible', () => {
    const normalized = normalizeCanvasFilterState({ linkTags: [' 核心 ', '核心', null, 'WAN'], linkTagMode: 'exclude' })
    expect(normalized.linkTags).toEqual(['核心', 'WAN'])
    expect(normalized.linkTagMode).toBe('exclude')
    expect(normalizeCanvasFilterState({}).linkTags).toEqual([])
    expect(normalizeCanvasFilterState({}).linkTagMode).toBe('any')
    expect(normalizeCanvasFilterState({ linkTagMode: 'bogus' }).linkTagMode).toBe('any')
  })

  it('filters links by link tags with any / all / exclude and untagged semantics', () => {
    const state = (patch: Partial<typeof DEFAULT_CANVAS_FILTER> = {}) => ({ ...DEFAULT_CANVAS_FILTER, enabled: true, ...patch })
    const packed = (tags?: string[]) => ({ tags } as Pick<ProjectLink, 'tags'>)
    expect(matchesCanvasLinkFilter(packed(['核心']), { ...state(), enabled: false, linkTags: ['不存在'] })).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心']), state())).toBe(true)

    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心'] }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed([' CORE ']), state({ linkTags: ['core'] }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心', '备份']), state({ linkTags: ['存储'] }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['核心'] }))).toBe(false)

    expect(matchesCanvasLinkFilter(packed(['核心', '骨干', 'x']), state({ linkTags: ['核心', '骨干'], linkTagMode: 'all' }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心', '骨干'], linkTagMode: 'all' }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心'], linkTagMode: 'exclude' }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(['其他']), state({ linkTags: ['核心'], linkTagMode: 'exclude' }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['核心'], linkTagMode: 'exclude' }))).toBe(true)

    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['__untagged__'] }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['__untagged__'] }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心', '__untagged__'] }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['核心', '__untagged__'] }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['__untagged__'], linkTagMode: 'all' }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['__untagged__'], linkTagMode: 'all' }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心', '__untagged__'], linkTagMode: 'all' }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(), state({ linkTags: ['__untagged__'], linkTagMode: 'exclude' }))).toBe(false)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['__untagged__'], linkTagMode: 'exclude' }))).toBe(true)
    expect(matchesCanvasLinkFilter(packed(['核心']), state({ linkTags: ['核心', '__untagged__'], linkTagMode: 'exclude' }))).toBe(false)
  })

  it('applies link tag filters only to links without hiding matching devices', () => {
    const rows = [device('a'), device('b')]
    const filter = { ...DEFAULT_CANVAS_FILTER, enabled: true, linkTags: ['核心'] }
    expect(getCanvasVisibility(rows, filter).visibleIds.size).toBe(2)
    expect(matchesCanvasLinkFilter({ tags: ['核心'] }, filter)).toBe(true)
    expect(matchesCanvasLinkFilter({ tags: ['其他'] }, filter)).toBe(false)
  })
})
