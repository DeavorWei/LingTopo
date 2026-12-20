import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  CANVAS_PREFS_STORAGE_KEY,
  DEFAULT_ARRANGE_PREFS,
  DEFAULT_CANVAS_PREFS,
  loadCanvasPreferences,
  normalizeCanvasArrangePrefs,
  saveCanvasPreferences
} from '@/utils/canvas_theme'

describe('canvas arrangement preferences', () => {
  beforeEach(() => localStorage.clear())
  afterEach(() => vi.restoreAllMocks())

  it('defines only Phase 1 defaults and returns independent normalized copies', () => {
    expect(DEFAULT_ARRANGE_PREFS).toEqual({
      spacingMode: 'pitch', includeLabelBounds: true, preventOverlap: true,
      anchor: 'start', orthogonalAlign: 'top', horizontalValue: 192, verticalValue: 128,
      gridColumns: 4, gridOrderBy: 'canvas_reading', gridOrderByUplinkPort: true, gridLastRowAlign: 'center',
      roomGapX: 80, roomGapY: 64, snapToGrid: false
    })
    const prefs = normalizeCanvasArrangePrefs({ futureRouting: 'ignored' })
    expect(prefs).toEqual(DEFAULT_ARRANGE_PREFS)
    prefs.horizontalValue = 999
    expect(DEFAULT_ARRANGE_PREFS.horizontalValue).toBe(192)
    expect(DEFAULT_CANVAS_PREFS.arrangePrefs).toEqual(DEFAULT_ARRANGE_PREFS)
    expect(DEFAULT_CANVAS_PREFS.arrangePrefs).not.toBe(DEFAULT_ARRANGE_PREFS)
  })

  it.each([undefined, null, [], 'invalid', true, 42])('uses safe defaults for non-object input %j', (raw) => {
    expect(normalizeCanvasArrangePrefs(raw)).toEqual(DEFAULT_ARRANGE_PREFS)
  })

  it('fills partial old preferences while retaining valid enums and false booleans', () => {
    const prefs = normalizeCanvasArrangePrefs({
      spacingMode: 'gap', includeLabelBounds: false, preventOverlap: false, snapToGrid: true,
      anchor: 'end', orthogonalAlign: 'none', gridOrderBy: 'hostname_natural', gridOrderByUplinkPort: false, gridLastRowAlign: 'left'
    })
    expect(prefs).toEqual({ ...DEFAULT_ARRANGE_PREFS,
      spacingMode: 'gap', includeLabelBounds: false, preventOverlap: false, snapToGrid: true,
      anchor: 'end', orthogonalAlign: 'none', gridOrderBy: 'hostname_natural', gridOrderByUplinkPort: false, gridLastRowAlign: 'left'
    })
    for (const gridOrderBy of ['canvas_reading', 'hostname_natural', 'cabinet_u', 'tier_ha']) {
      expect(normalizeCanvasArrangePrefs({ gridOrderBy }).gridOrderBy).toBe(gridOrderBy)
    }
    expect(normalizeCanvasArrangePrefs({ anchor: 'center', orthogonalAlign: 'center' })).toMatchObject({ anchor: 'center', orthogonalAlign: 'center' })
  })

  it('does not coerce invalid types, unknown enum values, or non-finite numbers', () => {
    expect(normalizeCanvasArrangePrefs({
      spacingMode: 'visual', includeLabelBounds: 'false', preventOverlap: 0, snapToGrid: 'true',
      anchor: {}, orthogonalAlign: 'left', gridOrderBy: 'random', gridOrderByUplinkPort: 'false', gridLastRowAlign: 'right',
      horizontalValue: Infinity, verticalValue: NaN, gridColumns: -Infinity,
      roomGapX: '80', roomGapY: null
    })).toEqual(DEFAULT_ARRANGE_PREFS)
  })

  it('clamps pixel bounds, allows zero gap, and requires positive pitch', () => {
    expect(normalizeCanvasArrangePrefs({ horizontalValue: 0, verticalValue: -1, roomGapX: -20, roomGapY: 9000 })).toMatchObject({ horizontalValue: 1, verticalValue: 1, roomGapX: 0, roomGapY: 4096 })
    expect(normalizeCanvasArrangePrefs({ spacingMode: 'gap', horizontalValue: -2, verticalValue: 10000 })).toMatchObject({ horizontalValue: 0, verticalValue: 4096 })
    expect(normalizeCanvasArrangePrefs({ horizontalValue: 12.5 }).horizontalValue).toBe(12.5)
    expect(normalizeCanvasArrangePrefs({ spacingMode: 'gap', horizontalValue: 0 }).horizontalValue).toBe(0)
  })

  it.each([[0, 1], [99, 50], [2.4, 2], [2.6, 3], [50, 50]])('normalizes columns %s to %s', (input, expected) => {
    expect(normalizeCanvasArrangePrefs({ gridColumns: input }).gridColumns).toBe(expected)
  })

  it('loads old project view preferences without losing nested label/filter defaults', () => {
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY + ':old', JSON.stringify({
      canvasTheme: 'dark_tech', labelFields: { model: true }, filter: { enabled: true, keyword: 'core' }
    }))
    const prefs = loadCanvasPreferences('old')
    expect(prefs.canvasTheme).toBe('dark_tech')
    expect(prefs.labelFields).toMatchObject({ hostname: true, model: true, tags: false })
    expect(prefs.filter).toMatchObject({ enabled: true, keyword: 'core', tags: [] })
    expect(prefs.arrangePrefs).toEqual(DEFAULT_ARRANGE_PREFS)
    prefs.arrangePrefs.horizontalValue = 700
    expect(loadCanvasPreferences('old').arrangePrefs.horizontalValue).toBe(192)
    expect(DEFAULT_CANVAS_PREFS.arrangePrefs.horizontalValue).toBe(192)
  })

  it('deep-normalizes partial project arrangement JSON and keeps projects isolated', () => {
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY + ':one', JSON.stringify({ arrangePrefs: { spacingMode: 'gap', horizontalValue: -20, verticalValue: '128', gridColumns: 99, preventOverlap: false } }))
    const prefs = loadCanvasPreferences('one')
    expect(prefs.arrangePrefs).toEqual({ ...DEFAULT_ARRANGE_PREFS, spacingMode: 'gap', horizontalValue: 0, gridColumns: 50, preventOverlap: false })
    expect(loadCanvasPreferences('two').arrangePrefs).toEqual(DEFAULT_ARRANGE_PREFS)
    saveCanvasPreferences(prefs, 'two')
    expect(loadCanvasPreferences('two').arrangePrefs).toEqual(prefs.arrangePrefs)
    expect(loadCanvasPreferences().arrangePrefs).toEqual(DEFAULT_ARRANGE_PREFS)
  })

  it('falls back for corrupt storage without sharing the nested default', () => {
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY, '{')
    const prefs = loadCanvasPreferences()
    expect(prefs).toEqual(DEFAULT_CANVAS_PREFS)
    expect(prefs.arrangePrefs).not.toBe(DEFAULT_CANVAS_PREFS.arrangePrefs)
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('storage unavailable') })
    expect(loadCanvasPreferences()).toEqual(DEFAULT_CANVAS_PREFS)
  })
})
