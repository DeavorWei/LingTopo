import { describe, expect, it } from 'vitest'
import type { CanvasArrangePrefs } from '@/utils/canvas_theme'
import {
  alignCrossRoomTierBaselines,
  arrangeGroupFrames,
  arrangeNodesInGrid,
  arrangeNodesWithSpacing,
  comparePortNames,
  findCommonUplinkCandidates,
  measureNodeSpacing,
  snapArrangeCoordinate,
  withUplinkPorts,
  type ArrangeFrame,
  type ArrangeLink,
  type ArrangeNode,
  type ArrangePosition
} from '@/utils/canvas_arrange'

function prefs(patch: Partial<CanvasArrangePrefs> = {}): CanvasArrangePrefs {
  return {
    spacingMode: 'pitch', includeLabelBounds: true, preventOverlap: true,
    anchor: 'start', orthogonalAlign: 'top', horizontalValue: 192, verticalValue: 128,
    gridColumns: 4, gridOrderBy: 'canvas_reading', gridOrderByUplinkPort: true, gridLastRowAlign: 'center',
    roomGapX: 80, roomGapY: 64, snapToGrid: false, ...patch
  }
}

function node(id: string, patch: Partial<ArrangeNode> = {}): ArrangeNode {
  return { id, x: 0, y: 0, width: 68, height: 50, ...patch }
}

function apply(nodes: ArrangeNode[], result: ArrangePosition[]): ArrangeNode[] {
  const byId = new Map(result.map((position) => [position.id, position]))
  return nodes.map((entry) => ({ ...entry, ...byId.get(entry.id) }))
}

function visual(nodes: ArrangeNode[], labels = true) {
  const left = Math.min(...nodes.map((entry) => entry.x - (labels ? entry.sidePad || 0 : 0)))
  const right = Math.max(...nodes.map((entry) => entry.x + entry.width + (labels ? entry.sidePad || 0 : 0)))
  const top = Math.min(...nodes.map((entry) => entry.y))
  const bottom = Math.max(...nodes.map((entry) => entry.y + entry.height + (labels ? entry.bottomExtra || 0 : 0)))
  return { left, right, top, bottom, cx: (left + right) / 2, cy: (top + bottom) / 2 }
}

const cx = (entry: ArrangeNode) => entry.x + entry.width / 2
const cy = (entry: ArrangeNode) => entry.y + entry.height / 2
const gapX = (a: ArrangeNode, b: ArrangeNode) => b.x - (b.sidePad || 0) - a.x - a.width - (a.sidePad || 0)
const gapY = (a: ArrangeNode, b: ArrangeNode) => b.y - a.y - a.height - (a.bottomExtra || 0)
const inReadingOrder = (nodes: ArrangeNode[]) => [...nodes].sort((a, b) => cy(a) - cy(b) || cx(a) - cx(b)).map((entry) => entry.id)

function frame(id: string, patch: Partial<ArrangeFrame> = {}): ArrangeFrame {
  return { id, x: 0, y: 0, width: 200, height: 180, memberDeviceIds: [], ...patch }
}

function translatedFrame(original: ArrangeFrame, before: ArrangeNode, after: ArrangeNode): ArrangeFrame {
  return { ...original, x: original.x + after.x - before.x, y: original.y + after.y - before.y }
}

describe('snapArrangeCoordinate', () => {
  it.each([
    [18.25, false, 16, 18.25], [18.25, true, 16, 16],
    [-25, true, 16, -32], [10.2, true, 2.5, 10],
    [18.25, true, 0, 18.25], [18.25, true, -1, 18.25]
  ])('snaps %s only when enabled with a valid grid', (value, enabled, size, expected) => {
    expect(snapArrangeCoordinate(value as number, enabled as boolean, size as number)).toBe(expected)
  })
})

describe('arrangeNodesWithSpacing', () => {
  it('handles empty and single-node selections without moving them', () => {
    const single = [node('a', { x: 19.5, y: 3 })]
    expect(arrangeNodesWithSpacing([], 'h', prefs())).toEqual([])
    expect(arrangeNodesWithSpacing(single, 'v', prefs({ snapToGrid: true }))).toEqual([{ id: 'a', x: 19.5, y: 3 }])
  })

  it('arranges two different-width bodies by center pitch, retaining input order', () => {
    const input = [node('right', { x: 500, width: 190, y: 140 }), node('left', { x: 40, width: 68, y: 100 })]
    const result = arrangeNodesWithSpacing(input, 'h', prefs({ horizontalValue: 240.25, preventOverlap: false }))
    const [right, left] = apply(input, result)
    expect(result.map((entry) => entry.id)).toEqual(['right', 'left'])
    expect(cx(right!) - cx(left!)).toBeCloseTo(240.25)
    expect(left!.x).toBe(40)
    expect(right!.y).toBe(100)
    expect(left!.y).toBe(100)
  })

  it('keeps exact fractional visual gaps for mixed sizes and long labels', () => {
    const input = [node('a', { x: 100.25, sidePad: 90.5 }), node('b', { x: 500, width: 190, sidePad: 4 }), node('c', { x: 900, width: 31.5, sidePad: 25.75 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ spacingMode: 'gap', horizontalValue: 13.375 })))
    expect(gapX(arranged[0]!, arranged[1]!)).toBeCloseTo(13.375)
    expect(gapX(arranged[1]!, arranged[2]!)).toBeCloseTo(13.375)
    expect(visual(arranged).left).toBe(visual(input).left)
  })

  it('locally expands pitch only where visual half-widths require a 12px gap', () => {
    const input = [node('a', { x: 0, width: 20 }), node('b', { x: 300, width: 20 }), node('c', { x: 600, width: 20, sidePad: 180 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ horizontalValue: 100 })))
    expect(cx(arranged[1]!) - cx(arranged[0]!)).toBe(100)
    expect(cx(arranged[2]!) - cx(arranged[1]!)).toBe(212)
    expect(gapX(arranged[1]!, arranged[2]!)).toBe(12)
    const exact = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ horizontalValue: 100, preventOverlap: false })))
    expect(cx(exact[1]!) - cx(exact[0]!)).toBe(100)
    expect(cx(exact[2]!) - cx(exact[1]!)).toBe(100)
  })

  it('can exclude external labels from the chosen geometry', () => {
    const input = [node('a', { x: 100, sidePad: 100 }), node('b', { x: 500, sidePad: 100 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ spacingMode: 'gap', includeLabelBounds: false, horizontalValue: 10.25 })))
    expect(arranged[1]!.x - arranged[0]!.x - 68).toBe(10.25)
    expect(visual(arranged, false).left).toBe(visual(input, false).left)
  })

  it('uses body centers for unequal-height vertical pitch rather than label centers', () => {
    const input = [node('a', { y: 20, height: 40, bottomExtra: 100 }), node('b', { y: 500, height: 110, bottomExtra: 5 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'v', prefs({ verticalValue: 90.75, preventOverlap: false })))
    expect(cy(arranged[1]!) - cy(arranged[0]!)).toBeCloseTo(90.75)
    expect(arranged[0]!.y).toBe(20)
  })

  it('uses asymmetric lower-label extent for vertical pitch overlap prevention', () => {
    const input = [node('a', { height: 40, bottomExtra: 100 }), node('b', { y: 500, height: 110 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'v', prefs({ verticalValue: 80 })))
    expect(cy(arranged[1]!) - cy(arranged[0]!)).toBe(187)
    expect(gapY(arranged[0]!, arranged[1]!)).toBe(12)
  })

  it('keeps exact vertical net gaps below labels with unequal body heights', () => {
    const input = [node('a', { height: 40, bottomExtra: 73.5 }), node('b', { y: 300, height: 105, bottomExtra: 9 }), node('c', { y: 700, height: 20 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'v', prefs({ spacingMode: 'gap', verticalValue: 9.625 })))
    expect(gapY(arranged[0]!, arranged[1]!)).toBeCloseTo(9.625)
    expect(gapY(arranged[1]!, arranged[2]!)).toBeCloseTo(9.625)
  })

  it.each(['start', 'center', 'end'] as const)('preserves the overall visual %s anchor on either axis', (anchor) => {
    const input = [node('a', { x: 50, y: 40, sidePad: 15, bottomExtra: 80 }), node('b', { x: 420, y: 390, width: 160, height: 90, sidePad: 60, bottomExtra: 10 }), node('c', { x: 800, y: 680, sidePad: 8 })]
    const before = visual(input)
    for (const axis of ['h', 'v'] as const) {
      const arranged = apply(input, arrangeNodesWithSpacing(input, axis, prefs({ anchor, spacingMode: 'gap', horizontalValue: 20.5, verticalValue: 18.5, orthogonalAlign: 'none' })))
      const after = visual(arranged)
      const key = axis === 'h' ? anchor === 'start' ? 'left' : anchor === 'end' ? 'right' : 'cx' : anchor === 'start' ? 'top' : anchor === 'end' ? 'bottom' : 'cy'
      expect(after[key]).toBeCloseTo(before[key])
    }
  })

  it('aligns orthogonal body centers even with different label heights', () => {
    const input = [node('a', { x: 100, y: 50, height: 40, bottomExtra: 140 }), node('b', { x: 450, y: 120, height: 120, bottomExtra: 4 })]
    const horizontal = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ orthogonalAlign: 'center' })))
    expect(cy(horizontal[0]!)).toBe(125)
    expect(cy(horizontal[1]!)).toBe(125)
    const vertical = apply(input, arrangeNodesWithSpacing(input, 'v', prefs({ orthogonalAlign: 'center' })))
    expect(cx(vertical[0]!)).toBe(cx(vertical[1]!))
  })

  it('leaves the orthogonal axis unchanged when alignment is disabled', () => {
    const input = [node('a', { x: 13.5, y: 4.25 }), node('b', { x: 700.1, y: 179.2 })]
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', prefs({ snapToGrid: true, orthogonalAlign: 'none' })))
    expect(arranged.map((entry) => entry.y)).toEqual(input.map((entry) => entry.y))
  })

  it.each(['gap', 'pitch'] as const)('snaps the group anchor without changing fractional %s', (spacingMode) => {
    const input = [node('a', { x: 19.25, width: 67.5, sidePad: 20.125 }), node('b', { x: 800, width: 112.75, sidePad: 3.25 })]
    const options = prefs({ spacingMode, horizontalValue: 17.375, preventOverlap: false, snapToGrid: true })
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', options))
    expect(visual(arranged).left % 16).toBeCloseTo(0)
    expect(spacingMode === 'gap' ? gapX(arranged[0]!, arranged[1]!) : cx(arranged[1]!) - cx(arranged[0]!)).toBeCloseTo(17.375)
  })

  it('keeps exact-position ties stable and does not mutate inputs or preferences', () => {
    const input = [node('z', { x: 100 }), node('a', { x: 100 }), node('m', { x: 100 })]
    const options = prefs({ preventOverlap: false })
    const snapshot = structuredClone({ input, options })
    const arranged = apply(input, arrangeNodesWithSpacing(input, 'h', options))
    expect([...arranged].sort((a, b) => a.x - b.x).map((entry) => entry.id)).toEqual(['z', 'a', 'm'])
    expect({ input, options }).toEqual(snapshot)
  })
})

describe('measureNodeSpacing', () => {
  it('measures body pitch and visual gap regardless of selection order', () => {
    const a = node('a', { x: 10.25, width: 100, sidePad: 20 })
    const b = node('b', { x: 230.75, width: 60, sidePad: 10 })
    expect(measureNodeSpacing([b, a], 'h')).toEqual({ pitch: 200.5, gap: 90.5 })
    expect(measureNodeSpacing([a, b], 'h', false)).toEqual({ pitch: 200.5, gap: 120.5 })
  })

  it('measures asymmetric vertical labels and preserves a negative overlap gap', () => {
    const a = node('a', { y: 20, height: 40, bottomExtra: 90 })
    const b = node('b', { y: 100, height: 100 })
    expect(measureNodeSpacing([b, a], 'v')).toEqual({ pitch: 110, gap: -50 })
    expect(measureNodeSpacing([b, a], 'v', false)).toEqual({ pitch: 110, gap: 40 })
  })

  it('returns null unless exactly two devices are provided', () => {
    for (const input of [[], [node('a')], [node('a'), node('b'), node('c')]]) {
      expect(measureNodeSpacing(input, 'h')).toBeNull()
    }
  })
})

describe('arrangeNodesInGrid', () => {
  it('uses maximum visual column widths and row heights for mixed bodies and labels', () => {
    const input = [
      node('a', { x: 100, y: 100, width: 30, height: 40, sidePad: 80, bottomExtra: 80 }),
      node('b', { x: 600, y: 100, width: 190, height: 80 }),
      node('c', { x: 100, y: 500, width: 190, height: 110, sidePad: 20 }),
      node('d', { x: 600, y: 500, width: 50, height: 20, bottomExtra: 150 })
    ]
    const options = prefs({ spacingMode: 'gap', gridColumns: 2, horizontalValue: 15.25, verticalValue: 9.5 })
    const arranged = apply(input, arrangeNodesInGrid(input, options))
    expect(cx(arranged[0]!)).toBe(cx(arranged[2]!))
    expect(cx(arranged[1]!)).toBe(cx(arranged[3]!))
    expect(cy(arranged[0]!)).toBe(cy(arranged[1]!))
    expect(cy(arranged[2]!)).toBe(cy(arranged[3]!))
    const left = visual([arranged[0]!, arranged[2]!])
    const right = visual([arranged[1]!, arranged[3]!])
    const top = visual(arranged.slice(0, 2))
    const bottom = visual(arranged.slice(2))
    expect(right.left - left.right).toBeCloseTo(15.25)
    expect(bottom.top - top.bottom).toBeCloseTo(9.5)
    expect(visual(arranged).left).toBe(visual(input).left)
    expect(visual(arranged).top).toBe(visual(input).top)
  })

  it('prevents pitch overlap across rows using each entire column envelope', () => {
    const input = [node('a', { x: 0, y: 0, width: 20 }), node('b', { x: 300, y: 0, width: 20, sidePad: 120 }), node('c', { x: 0, y: 400, width: 20, sidePad: 150 }), node('d', { x: 300, y: 400, width: 20 })]
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridColumns: 2, horizontalValue: 80 })))
    const leftColumn = visual([arranged[0]!, arranged[2]!])
    const rightColumn = visual([arranged[1]!, arranged[3]!])
    expect(rightColumn.left - leftColumn.right).toBe(12)
    expect(cx(arranged[0]!)).toBe(cx(arranged[2]!))
  })

  it('keeps exact body-center pitch when overlap prevention is disabled', () => {
    const input = Array.from({ length: 4 }, (_, index) => node(String(index), { x: index % 2 * 300, y: Math.floor(index / 2) * 300, sidePad: 100, bottomExtra: 100 }))
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridColumns: 2, preventOverlap: false, horizontalValue: 50.25, verticalValue: 40.125 })))
    expect(cx(arranged[1]!) - cx(arranged[0]!)).toBe(50.25)
    expect(cy(arranged[2]!) - cy(arranged[0]!)).toBe(40.125)
  })

  it('aligns a same-parity partial last row onto centered column tracks without label overlap', () => {
    const input = Array.from({ length: 6 }, (_, index) =>
      node(String(index), { x: index * 300, y: 200, sidePad: index === 5 ? 90 : index === 4 ? 45 : 10 })
    )
    const options = prefs({ spacingMode: 'gap', horizontalValue: 20.5, gridColumns: 4, gridLastRowAlign: 'center' })
    const arranged = apply(input, arrangeNodesInGrid(input, options))
    expect(cx(arranged[4]!)).toBeCloseTo(cx(arranged[1]!))
    expect(cx(arranged[5]!)).toBeCloseTo(cx(arranged[2]!))
    expect(gapX(arranged[4]!, arranged[5]!)).toBeGreaterThanOrEqual(20.5 - 1e-6)
    const left = apply(input, arrangeNodesInGrid(input, { ...options, gridLastRowAlign: 'left' }))
    expect(cx(left[4]!)).toBe(cx(left[0]!))
  })

  it('centers an opposite-parity partial last row by icon body bounds despite asymmetric labels', () => {
    const input = Array.from({ length: 7 }, (_, index) =>
      node(String(index), { x: index * 300, y: 200, sidePad: index === 6 ? 120 : 10 })
    )
    const options = prefs({ spacingMode: 'gap', horizontalValue: 20.5, gridColumns: 4, gridLastRowAlign: 'center' })
    const arranged = apply(input, arrangeNodesInGrid(input, options))
    expect(visual(arranged.slice(4), false).cx).toBeCloseTo(visual(arranged.slice(0, 4), false).cx)
  })

  it('orders hostnames naturally and keeps equal names stable', () => {
    const input = [node('10', { hostname: 'SW-10' }), node('2', { hostname: 'SW-2' }), node('1a', { hostname: 'sw-1' }), node('1b', { hostname: 'SW-1' })]
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridOrderBy: 'hostname_natural', gridColumns: 4 })))
    expect(inReadingOrder(arranged)).toEqual(['1a', '1b', '2', '10'])
  })

  it('orders cabinets naturally, then U position, with stable ties', () => {
    const input = [node('r10', { cabinet: 'R10', uStart: 1 }), node('r2-10', { cabinet: 'R2', uStart: 10 }), node('r2-2a', { cabinet: 'R2', uStart: 2 }), node('r2-2b', { cabinet: 'R2', uStart: 2 }), node('missing', { cabinet: 'R2' })]
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridOrderBy: 'cabinet_u', gridColumns: 5 })))
    expect(inReadingOrder(arranged)).toEqual(['r2-2a', 'r2-2b', 'r2-10', 'missing', 'r10'])
  })

  it('preserves canvas reading bands with a fixed 36px tolerance and stable ties', () => {
    const input = [node('right', { x: 300, y: 0 }), node('left', { x: 0, y: 30 }), node('next', { x: -500, y: 60 }), node('tie', { x: 0, y: 30 })]
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridColumns: 4 })))
    expect(inReadingOrder(arranged)).toEqual(['left', 'tie', 'right', 'next'])
  })

  it('keeps HA components adjacent within tier, including one-way links and cycles', () => {
    const input = [node('a', { tier: 1, x: 0, haPeerIds: ['c', 'missing'] }), node('b', { tier: 1, x: 100 }), node('c', { tier: 1, x: 200, haPeerIds: ['a', 'c'] }), node('d', { tier: 0, x: 300, haPeerIds: ['b'] }), node('e', { tier: 2, x: 400 })]
    const before = structuredClone(input)
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridOrderBy: 'tier_ha', gridColumns: 5 })))
    expect(inReadingOrder(arranged)).toEqual(['d', 'a', 'c', 'b', 'e'])
    expect(input).toEqual(before)
  })

  it.each(['start', 'center', 'end'] as const)('preserves both visual %s anchors', (anchor) => {
    const input = [node('a', { x: 37.5, y: 79.25, sidePad: 15 }), node('b', { x: 400, y: 100, sidePad: 55 }), node('c', { x: 900, y: 700, bottomExtra: 80 })]
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ anchor, gridColumns: 2, spacingMode: 'gap' })))
    const old = visual(input)
    const next = visual(arranged)
    const keys = anchor === 'start' ? ['left', 'top'] as const : anchor === 'end' ? ['right', 'bottom'] as const : ['cx', 'cy'] as const
    for (const key of keys) expect(next[key]).toBeCloseTo(old[key])
  })

  it('snaps only its overall anchor while preserving fractional track gaps', () => {
    const input = Array.from({ length: 4 }, (_, index) => node(String(index), { x: 19.125 + index % 2 * 300, y: 27.25 + Math.floor(index / 2) * 300, sidePad: 8.5, bottomExtra: 21.25 }))
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ spacingMode: 'gap', gridColumns: 2, horizontalValue: 9.125, verticalValue: 7.375, snapToGrid: true })))
    expect(visual(arranged).left % 16).toBeCloseTo(0)
    expect(visual(arranged).top % 16).toBeCloseTo(0)
    expect(gapX(arranged[0]!, arranged[1]!)).toBeCloseTo(9.125)
    expect(gapY(arranged[0]!, arranged[2]!)).toBeCloseTo(7.375)
  })

  it('clamps column count to a usable integer and does not mutate inputs', () => {
    const input = [node('a'), node('b', { x: 400 }), node('c', { x: 800 })]
    const before = structuredClone(input)
    const arranged = apply(input, arrangeNodesInGrid(input, prefs({ gridColumns: 0 })))
    expect(new Set(arranged.map(cx)).size).toBe(1)
    expect(input).toEqual(before)
    expect(arrangeNodesInGrid([], prefs())).toEqual([])
    expect(arrangeNodesInGrid([input[0]!], prefs())).toEqual([{ id: 'a', x: 0, y: 0 }])
  })

  it('orders by uplink port first and falls back to gridOrderBy on ties or when disabled', () => {
    const input = [
      node('d10', { hostname: 'SW-A', uplinkPort: 'GE1/0/10' }),
      node('d2b', { hostname: 'SW-Z', uplinkPort: 'GE1/0/2' }),
      node('d2a', { hostname: 'SW-B', uplinkPort: 'GE1/0/2' }),
      node('d1', { hostname: 'SW-C', uplinkPort: 'GE1/0/1' }),
      node('missing', { hostname: 'SW-0' })
    ]
    const before = structuredClone(input)
    const byPort = apply(input, arrangeNodesInGrid(input, prefs({ gridOrderBy: 'hostname_natural', gridOrderByUplinkPort: true, gridColumns: 5 })))
    expect(inReadingOrder(byPort)).toEqual(['d1', 'd2a', 'd2b', 'd10', 'missing'])
    const byHost = apply(input, arrangeNodesInGrid(input, prefs({ gridOrderBy: 'hostname_natural', gridOrderByUplinkPort: false, gridColumns: 5 })))
    expect(inReadingOrder(byHost)).toEqual(['missing', 'd10', 'd2a', 'd1', 'd2b'])
    expect(input).toEqual(before)
  })
})

describe('common uplink detection and port sorting', () => {
  it('compares port names naturally and sorts empty names last', () => {
    const sorted = ['', '100GE1/0/1', 'GE1/0/10', 'GE1/0/2', '10GE1/0/13', 'GE1/0/1'].sort(comparePortNames)
    expect(sorted).toEqual(['10GE1/0/13', '100GE1/0/1', 'GE1/0/1', 'GE1/0/2', 'GE1/0/10', ''])
    expect(comparePortNames('', ' ')).toBe(0)
  })

  it('detects a single MGMT upstream managing a Core switch while ignoring console/HA links', () => {
    const mgmt = node('mgmt', { hostname: 'FB317-CMS-S5732-MGMT-A', y: 0, tier: 3 })
    const core = node('core', { hostname: 'FB317-RDN-S6750-Core-A', x: 100, y: 200, tier: 1 })
    const sps1 = node('sps1', { hostname: 'SPS-1', x: 200, y: 200, tier: 4 })
    const sps2 = node('sps2', { hostname: 'SPS-2', x: 300, y: 200, tier: 4 })
    const consoleHub = node('con', { hostname: 'CON-1', y: -50, tier: 3 })
    const partial = node('acc', { hostname: 'ACC-1', y: 100, tier: 3 })
    const hidden = node('hidden', { hostname: 'HID-1', y: -100, tier: 1 })
    const selected = [sps2, core, sps1]
    const allVisible = [mgmt, consoleHub, partial, ...selected]
    const links: ArrangeLink[] = [
      { srcDeviceId: 'mgmt', dstDeviceId: 'core', srcPortName: 'GE1/0/1', dstPortName: 'ETH', linkUsage: 'mgmt' },
      { srcDeviceId: 'mgmt', dstDeviceId: 'sps1', srcPortName: 'GE1/0/10', dstPortName: 'meth', linkUsage: 'mgmt' },
      { srcDeviceId: 'mgmt', dstDeviceId: 'sps2', srcPortName: 'GE1/0/2', dstPortName: 'meth', linkUsage: 'mgmt' },
      // Multi-link takes the smallest uplink port
      { srcDeviceId: 'sps1', dstDeviceId: 'mgmt', srcPortName: 'meth2', dstPortName: 'GE1/0/4', linkUsage: 'mgmt' },
      // Ignored usages
      ...selected.map((d, i) => ({ srcDeviceId: 'con', dstDeviceId: d.id, srcPortName: `C${i + 1}`, linkUsage: 'console' })),
      { srcDeviceId: 'sps1', dstDeviceId: 'sps2', srcPortName: 'p1', dstPortName: 'p1', linkUsage: 'peer-link' },
      // Partial coverage excluded
      { srcDeviceId: 'partial', dstDeviceId: 'sps1', srcPortName: 'GE1/0/1', linkUsage: 'normal' },
      { srcDeviceId: 'acc', dstDeviceId: 'sps1', srcPortName: 'GE1/0/1', linkUsage: 'normal' },
      // Invisible node excluded
      ...selected.map((d, i) => ({ srcDeviceId: hidden.id, dstDeviceId: d.id, srcPortName: `GE1/0/${i + 1}`, linkUsage: 'normal' }))
    ]
    const candidates = findCommonUplinkCandidates(selected, allVisible, links)
    expect(candidates).toHaveLength(1)
    expect(candidates[0]).toEqual({
      deviceId: 'mgmt',
      hostname: 'FB317-CMS-S5732-MGMT-A',
      linkKind: 'mgmt',
      portByDeviceId: { core: 'GE1/0/1', sps1: 'GE1/0/4', sps2: 'GE1/0/2' },
      minPortName: 'GE1/0/1',
      maxPortName: 'GE1/0/4'
    })
    const before = structuredClone(selected)
    const annotated = withUplinkPorts(selected, candidates[0])
    expect(annotated.map((n) => n.uplinkPort)).toEqual(['GE1/0/2', 'GE1/0/1', 'GE1/0/4'])
    expect(selected).toEqual(before)
  })

  it('orders multiple common upstream candidates by above > linkKind > tier > position > hostname', () => {
    const selected = [node('s1', { y: 300 }), node('s2', { y: 300 }), node('s3', { y: 300 })]
    const mgmtAbove = node('mgmtAbove', { hostname: 'MGMT-1', y: 100, tier: 1 })
    const bizAbove = node('bizAbove', { hostname: 'BIZ-1', y: 120, tier: 3 })
    const bizBelow = node('bizBelow', { hostname: 'BIZ-BELOW', y: 500, tier: 1 })
    const allVisible = [mgmtAbove, bizAbove, bizBelow, ...selected]
    const links: ArrangeLink[] = [
      ...selected.map((d, i) => ({ srcDeviceId: 'mgmtAbove', dstDeviceId: d.id, srcPortName: `GE1/0/${i + 1}`, linkUsage: 'mgmt' })),
      ...selected.map((d, i) => ({ srcDeviceId: 'bizAbove', dstDeviceId: d.id, srcPortName: `GE1/0/${i + 1}`, linkUsage: 'normal' })),
      ...selected.map((d, i) => ({ srcDeviceId: 'bizBelow', dstDeviceId: d.id, srcPortName: `GE1/0/${i + 1}`, linkUsage: 'normal' }))
    ]
    const candidates = findCommonUplinkCandidates(selected, allVisible, links)
    expect(candidates.map((c) => c.deviceId)).toEqual(['bizAbove', 'mgmtAbove', 'bizBelow'])
  })
})

describe('arrangeGroupFrames', () => {
  const nodes = [node('a', { x: 30.125, y: 70.25 }), node('b', { x: 130.75, y: 120.5 }), node('c', { x: 730.375, y: 250.125 }), node('d', { x: 880.625, y: 370.25 }), node('outside', { x: 2000, y: 2000 })]
  const frames = [frame('left', { x: 13.25, y: 25.5, width: 260.75, height: 250, memberDeviceIds: ['a', 'b'] }), frame('right', { x: 700.5, y: 200.25, width: 500.125, height: 300, memberDeviceIds: ['c', 'd'] })]

  it.each(['h', 'v'] as const)('keeps members rigid, exact frame gaps and orthogonal alignment on %s', (axis) => {
    const before = structuredClone({ nodes, frames })
    const result = arrangeGroupFrames(frames, nodes, axis, prefs({ roomGapX: 37.625, roomGapY: 29.375, orthogonalAlign: 'none' }))
    const arranged = apply(nodes, result)
    const left = translatedFrame(frames[0]!, nodes[0]!, arranged[0]!)
    const right = translatedFrame(frames[1]!, nodes[2]!, arranged[2]!)
    expect(result.map((entry) => entry.id)).toEqual(['a', 'b', 'c', 'd'])
    for (const [first, second] of [[0, 1], [2, 3]]) {
      expect(arranged[second!]!.x - arranged[first!]!.x).toBeCloseTo(nodes[second!]!.x - nodes[first!]!.x)
      expect(arranged[second!]!.y - arranged[first!]!.y).toBeCloseTo(nodes[second!]!.y - nodes[first!]!.y)
    }
    if (axis === 'h') {
      expect(right.x - left.x - left.width).toBeCloseTo(37.625)
      expect(right.y).toBe(left.y)
    } else {
      expect(right.y - left.y - left.height).toBeCloseTo(29.375)
      expect(right.x).toBe(left.x)
    }
    expect({ nodes, frames }).toEqual(before)
  })

  it('keeps rigid fractional member offsets when snapping the group anchor', () => {
    const arranged = apply(nodes, arrangeGroupFrames(frames, nodes, 'h', prefs({ snapToGrid: true, roomGapX: 11.375 })))
    const left = translatedFrame(frames[0]!, nodes[0]!, arranged[0]!)
    const right = translatedFrame(frames[1]!, nodes[2]!, arranged[2]!)
    expect(left.x).toBe(16)
    expect(left.y).toBe(32)
    expect(right.x - left.x - left.width).toBeCloseTo(11.375)
    expect(arranged[1]!.x - arranged[0]!.x).toBeCloseTo(nodes[1]!.x - nodes[0]!.x)
    expect(arranged[3]!.y - arranged[2]!.y).toBeCloseTo(nodes[3]!.y - nodes[2]!.y)
  })

  it('moves repeated members exactly once using their first input frame', () => {
    const input = [frame('first', { x: 500, memberDeviceIds: ['a', 'a', 'missing'] }), frame('second', { x: 0, memberDeviceIds: ['a', 'b'] })]
    const members = [node('a', { x: 520 }), node('b', { x: 20 })]
    const result = arrangeGroupFrames(input, members, 'h', prefs())
    expect(result).toHaveLength(2)
    expect(result.find((entry) => entry.id === 'a')!.x).toBe(300)
    expect(result.find((entry) => entry.id === 'b')!.x).toBe(20)
    expect(arrangeGroupFrames([], members, 'h', prefs())).toEqual([])
  })

  it('respects a frame width dictated by its title rather than member bounds', () => {
    const input = [frame('a', { width: 800, memberDeviceIds: ['a'] }), frame('b', { x: 1500, width: 200, memberDeviceIds: ['b'] })]
    const members = [node('a', { x: 20 }), node('b', { x: 1520 })]
    const result = apply(members, arrangeGroupFrames(input, members, 'h', prefs({ roomGapX: 80 })))
    expect(result[1]!.x).toBe(900)
  })
})

describe('alignCrossRoomTierBaselines', () => {
  it('aligns equal tiers across rooms while keeping horizontal positions intact', () => {
    const input = [node('a-core', { x: 0, y: 100, roomKey: 'a', tier: 1, bottomExtra: 40 }), node('a-access', { x: 0, y: 400, roomKey: 'a', tier: 3 }), node('b-core', { x: 500, y: 135, roomKey: 'b', tier: 1 }), node('b-access', { x: 500, y: 440, roomKey: 'b', tier: 3 })]
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs()))
    expect(cy(arranged[0]!)).toBe(cy(arranged[2]!))
    expect(cy(arranged[1]!)).toBe(cy(arranged[3]!))
    expect(arranged.map((entry) => entry.x)).toEqual(input.map((entry) => entry.x))
    expect(visual(arranged).top).toBe(visual(input).top)
  })

  it('keeps different horizontal room bands independent', () => {
    const input = [node('a', { y: 100, roomKey: 'a', tier: 1 }), node('b', { x: 500, y: 125, roomKey: 'b', tier: 1 }), node('c', { y: 1000, roomKey: 'c', tier: 1 }), node('d', { x: 500, y: 1030, roomKey: 'd', tier: 1 })]
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs()))
    expect(arranged.map((entry) => entry.y)).toEqual([100, 100, 1000, 1000])
  })

  it('uses optional room frames when device bounds alone do not overlap', () => {
    const input = [node('a', { y: 100, roomKey: 'a', tier: 1 }), node('b', { x: 500, y: 300, roomKey: 'b', tier: 1 })]
    expect(alignCrossRoomTierBaselines(input, prefs())).toEqual(input.map(({ id, x, y }) => ({ id, x, y })))
    const frames = [frame('a', { y: 0, height: 500, memberDeviceIds: ['a'] }), frame('room_frame_b', { x: 500, y: 20, height: 500, memberDeviceIds: ['b'] })]
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs(), frames))
    expect(arranged.map((entry) => entry.y)).toEqual([100, 100])
  })

  it('preserves multiple subrow order with a common safe stride and pushes later tiers', () => {
    const input = [
      node('a-core-1', { x: 0, y: 100, roomKey: 'a', tier: 1, bottomExtra: 80 }),
      node('a-core-2', { x: 0, y: 220, roomKey: 'a', tier: 1, bottomExtra: 10 }),
      node('a-access', { x: 0, y: 280, roomKey: 'a', tier: 3 }),
      node('b-core-1', { x: 500, y: 120, roomKey: 'b', tier: 1 }),
      node('b-core-2', { x: 500, y: 240, roomKey: 'b', tier: 1 }),
      node('b-core-3', { x: 500, y: 360, roomKey: 'b', tier: 1 }),
      node('b-access', { x: 500, y: 420, roomKey: 'b', tier: 3 })
    ]
    const before = structuredClone(input)
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs({ spacingMode: 'gap', verticalValue: 20.5 })))
    expect(arranged[0]!.y).toBe(arranged[3]!.y)
    expect(arranged[1]!.y).toBe(arranged[4]!.y)
    expect(arranged[4]!.y - arranged[3]!.y).toBeCloseTo(150.5)
    expect(arranged[5]!.y - arranged[4]!.y).toBeCloseTo(150.5)
    expect(arranged[2]!.y).toBe(arranged[6]!.y)
    expect(arranged[2]!.y).toBeGreaterThanOrEqual(arranged[5]!.y + 130 + 20.5)
    expect(input).toEqual(before)
  })

  it('uses body centers with unlike heights and does not let long labels shift that center', () => {
    const input = [node('a', { y: 100, height: 40, bottomExtra: 200, roomKey: 'a', tier: 1 }), node('b', { x: 500, y: 120, height: 100, roomKey: 'b', tier: 1 })]
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs()))
    expect(cy(arranged[0]!)).toBe(cy(arranged[1]!))
  })

  it('recognizes body-centered subrows of unlike icon heights and remains stable on reapplication', () => {
    const input = [
      node('a-small', { x: 0, y: 100, height: 40, roomKey: 'a', tier: 1 }),
      node('a-tall', { x: 100, y: 20, height: 200, bottomExtra: 50, roomKey: 'a', tier: 1 }),
      node('a-next', { x: 0, y: 450, height: 40, roomKey: 'a', tier: 1 }),
      node('b-small', { x: 500, y: 135, height: 40, roomKey: 'b', tier: 1 }),
      node('b-next', { x: 500, y: 485, height: 40, roomKey: 'b', tier: 1 })
    ]
    const settings = prefs({ spacingMode: 'gap', verticalValue: 20.5 })
    const first = alignCrossRoomTierBaselines(input, settings)
    const arranged = apply(input, first)
    expect(cy(arranged[0]!)).toBe(cy(arranged[1]!))
    expect(cy(arranged[0]!)).toBe(cy(arranged[3]!))
    expect(cy(arranged[2]!)).toBe(cy(arranged[4]!))
    expect(alignCrossRoomTierBaselines(arranged, settings)).toEqual(first)
  })

  it('does not rearrange a lone classified room because an overlapping room lacks tiers', () => {
    const input = [node('a-first', { y: 100, roomKey: 'a', tier: 1 }), node('a-next', { y: 120, roomKey: 'a', tier: 3 }), node('b', { x: 500, y: 110, roomKey: 'b' })]
    expect(alignCrossRoomTierBaselines(input, prefs({ snapToGrid: true }))).toEqual(input.map(({ id, x, y }) => ({ id, x, y })))
  })

  it('ignores missing metadata and lone rooms, and snaps each whole band only once', () => {
    const input = [node('a', { y: 19.25, roomKey: 'a', tier: 1, bottomExtra: 20.125 }), node('a2', { y: 220, roomKey: 'a', tier: 2 }), node('b', { x: 500, y: 39.75, roomKey: 'b', tier: 1 }), node('b2', { x: 500, y: 240, roomKey: 'b', tier: 2 }), node('no-room', { y: 50, tier: 1 }), node('no-tier', { y: 40, roomKey: 'a' }), node('lone', { y: 2000, roomKey: 'c', tier: 1 })]
    const arranged = apply(input, alignCrossRoomTierBaselines(input, prefs({ spacingMode: 'gap', verticalValue: 7.375, snapToGrid: true })))
    expect(visual(arranged.slice(0, 4)).top % 16).toBeCloseTo(0)
    expect(arranged[0]!.y).toBe(arranged[2]!.y)
    expect(arranged[1]!.y).toBe(arranged[3]!.y)
    expect(arranged.slice(4)).toEqual(input.slice(4))
    expect(alignCrossRoomTierBaselines([], prefs())).toEqual([])
  })
})
