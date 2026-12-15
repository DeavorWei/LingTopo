import { beforeEach, describe, expect, it } from 'vitest'
import {
  CANVAS_PREFS_STORAGE_KEY, DEFAULT_ARRANGE_PREFS, DEFAULT_CANVAS_PREFS, DEFAULT_EDGE_ROUTING_PREFS,
  loadCanvasPreferences, normalizeCanvasEdgeRoutingPrefs, normalizeCanvasPortLabelMode, normalizeCollapsedFrameKeys, saveCanvasPreferences
} from '@/utils/canvas_theme'

describe('routing and collapsed-frame view preferences', () => {
  beforeEach(() => localStorage.clear())
  it('loads old views with safe smart-routing defaults and preserves Phase 1 arrangement defaults', () => {
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY, JSON.stringify({ nodeStyle: 'card' }))
    const value = loadCanvasPreferences()
    expect(value.nodeStyle).toBe('card')
    expect(value.edgeRouting).toEqual(DEFAULT_EDGE_ROUTING_PREFS)
    expect(value.portLabelMode).toBe('all')
    expect(value.collapsedFrameKeys).toEqual([])
    expect(value.arrangePrefs).toEqual(DEFAULT_ARRANGE_PREFS)
  })
  it('validates portLabelMode values and round-trips through storage', () => {
    expect(DEFAULT_CANVAS_PREFS.portLabelMode).toBe('all')
    expect(normalizeCanvasPortLabelMode('focus')).toBe('focus')
    expect(normalizeCanvasPortLabelMode('hidden')).toBe('hidden')
    expect(normalizeCanvasPortLabelMode('invalid')).toBe('all')
    expect(normalizeCanvasPortLabelMode(123)).toBe('all')
    const prefs = loadCanvasPreferences()
    prefs.portLabelMode = 'focus'
    saveCanvasPreferences(prefs)
    expect(loadCanvasPreferences().portLabelMode).toBe('focus')
  })
  it('validates untrusted routing values strictly and clamps the physical-link threshold', () => {
    expect(normalizeCanvasEdgeRoutingPrefs({ routerMode: 'diagonal', connectorMode: 'bezier', avoidThirdPartyRooms: 'false', corridorTrackSeparation: 0, trunkMinLinkCount: '2' })).toEqual(DEFAULT_EDGE_ROUTING_PREFS)
    expect(normalizeCanvasEdgeRoutingPrefs({ routerMode: 'orth', connectorMode: 'jumpover', avoidThirdPartyRooms: false, corridorTrackSeparation: false, crossRoomTrunkBundling: true, trunkMinLinkCount: 99 })).toEqual({ routerMode: 'orth', connectorMode: 'jumpover', avoidThirdPartyRooms: false, corridorTrackSeparation: false, crossRoomTrunkBundling: true, trunkMinLinkCount: 50 })
    expect(normalizeCanvasEdgeRoutingPrefs({ trunkMinLinkCount: -4 }).trunkMinLinkCount).toBe(2)
    expect(normalizeCanvasEdgeRoutingPrefs({ trunkMinLinkCount: Infinity }).trunkMinLinkCount).toBe(3)
    for (const raw of [null, 1, [], false]) expect(normalizeCanvasEdgeRoutingPrefs(raw)).toEqual(DEFAULT_EDGE_ROUTING_PREFS)
    for (const routerMode of ['manhattan', 'orth', 'elk_orth', 'direct']) expect(normalizeCanvasEdgeRoutingPrefs({ routerMode }).routerMode).toBe(routerMode)
    for (const connectorMode of ['rounded', 'jumpover', 'normal']) expect(normalizeCanvasEdgeRoutingPrefs({ connectorMode }).connectorMode).toBe(connectorMode)
  })
  it('normalizes frame keys, rejects controls and enforces 200-key / 128-character bounds', () => {
    expect(normalizeCollapsedFrameKeys([' room::甲 ', 'room::甲', '', null, 1, 'x'.repeat(129), 'bad\nkey', '😀'.repeat(128)])).toEqual(['room::甲', '😀'.repeat(128)])
    expect(normalizeCollapsedFrameKeys(Array.from({ length: 220 }, (_, i) => 'room::' + i))).toHaveLength(200)
    expect(normalizeCollapsedFrameKeys('room::甲')).toEqual([])
  })
  it('round-trips view-only values without mutating default objects', () => {
    const a = loadCanvasPreferences(), b = loadCanvasPreferences()
    a.edgeRouting.routerMode = 'direct'; a.collapsedFrameKeys.push('room::A')
    expect(b.edgeRouting.routerMode).toBe('manhattan')
    expect(b.collapsedFrameKeys).toEqual([])
    expect(DEFAULT_CANVAS_PREFS.collapsedFrameKeys).toEqual([])
    saveCanvasPreferences(a)
    expect(loadCanvasPreferences().edgeRouting.routerMode).toBe('direct')
    expect(loadCanvasPreferences().collapsedFrameKeys).toEqual(['room::A'])
  })
})
