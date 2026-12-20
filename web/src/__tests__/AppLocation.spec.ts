import { describe, expect, it } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { createAppRouter } from '@/router'
import { hubLocation, locationToRoute, readLocation } from '@/router/location'

const router = createAppRouter(createMemoryHistory())
const decode = (path: string) => readLocation(router.resolve(path))
const normalize = (path: string) => router.resolve(locationToRoute(decode(path))).fullPath

describe('bookmarkable workspace locations', () => {
  it.each(['topology', 'devices', 'links', 'racks', 'bom', 'export', 'settings'])('round-trips the %s workspace', view => {
    const path = `/projects/prj_123/${view}`
    expect(normalize(path)).toBe(path)
    expect(decode(path)).toMatchObject({ projectId: 'prj_123', view })
  })

  it.each([
    ['links', 'links', ''], ['links', 'ports', '?tab=ports'], ['links', 'oob', '?tab=oob'],
    ['settings', 'space', ''], ['settings', 'meta', '?tab=meta'],
    ['settings', 'rules', '?tab=rules'], ['settings', 'health', '?tab=health'],
    ['bom', 'procurement', ''], ['bom', 'optics', '?tab=optics'], ['bom', 'cables', '?tab=cables'],
    ['export', 'package', ''], ['export', 'drawings', '?tab=drawings'], ['export', 'history', '?tab=history']
  ])('supports %s/%s and omits default query values', (view, tab, suffix) => {
    const path = `/projects/P/${view}`
    expect(normalize(`${path}?tab=${tab}`)).toBe(path + suffix)
  })

  it.each([
    ['catalog', 'fixed'], ['catalog', 'chassis'], ['catalog', 'cards'], ['catalog', 'specs'], ['catalog', 'media'], ['catalog', 'aliases'],
    ['backups', 'recycle'], ['backups', 'backups'], ['backups', 'diff']
  ])('restores the %s panel at %s', (panel, panelTab) => {
    const decoded = decode(`/projects/P/devices?panel=${panel}&panelTab=${panelTab}`)
    expect(decoded).toMatchObject({ panel, panelTab })
    expect(readLocation(router.resolve(locationToRoute(decoded)))).toEqual(decoded)
  })

  it.each([
    ['package', '/projects/P/export'],
    ['drawings', '/projects/P/export?tab=drawings'],
    ['history', '/projects/P/export?tab=history']
  ])('normalizes legacy export panel URL (%s) to the dedicated export view', (panelTab, expected) => {
    expect(normalize(`/projects/P/devices?panel=export&panelTab=${panelTab}`)).toBe(expected)
  })

  it('restores the global catalog from the project hub with fiber media selected', () => {
    const path = '/projects?panel=catalog&panelTab=media&media=fibers'
    expect(normalize(path)).toBe(path)
    expect(decode(path)).toMatchObject({ projectId: null, panel: 'catalog', panelTab: 'media', mediaTab: 'fibers' })
  })

  it('round-trips Chinese room names, reserved query characters and the self-check panel', () => {
    const location = { ...hubLocation(), projectId: 'P', view: 'racks' as const, room: '机房 A/测试 & + #', health: true }
    const resolved = router.resolve(locationToRoute(location))
    expect(resolved.fullPath).not.toContain('机房')
    expect(readLocation(resolved)).toEqual(location)
  })

  it('removes invalid, repeated, irrelevant and credential-like query parameters', () => {
    expect(normalize('/projects/P/links?tab=ports&tab=oob&room=wrong&token=secret&panel=wrong&health=0')).toBe('/projects/P/links')
    expect(normalize('/projects?panel=export&panelTab=history&health=1')).toBe('/projects')
    expect(normalize('/projects/P/bom?tab=wrong&panel=catalog&panelTab=media&media=wrong')).toBe('/projects/P/bom?panel=catalog&panelTab=media')
  })

  it('bounds room strings and rejects invalid project IDs and unknown modules', () => {
    expect(decode('/projects/P/racks?room=' + 'x'.repeat(250)).room).toHaveLength(200)
    expect(normalize('/projects/a%2Fb/links')).toBe('/projects')
    expect(normalize('/projects/' + 'x'.repeat(129) + '/links')).toBe('/projects')
    expect(normalize('/projects/P/unknown?tab=ports')).toBe('/projects/P/topology')
  })
})
