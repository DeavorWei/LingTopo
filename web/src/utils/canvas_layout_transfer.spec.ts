import { describe, expect, it } from 'vitest'
import {
  buildLayoutTransfer, createLayoutTransferTemplate, deterministicHungarian,
  getTransferBuckets, LAYOUT_TEMPLATE_MAX_BYTES, LAYOUT_TEMPLATE_MAX_SLOTS,
  makeTransferDevices, normalizePlaneIdentifier, parseLayoutTransferTemplate,
  serializeLayoutTransferTemplate, templateTransferDevices, transferMatchCost,
  type LayoutTransferTemplate, type TransferDevice, type TransferProjectDevice,
} from './canvas_layout_transfer'

function node(id: string, patch: Partial<TransferDevice> = {}): TransferDevice {
  return { id, hostname: id, x: 0, y: 0, region: '一区', room: '一号机房', tier: 3,
    category: 'switch', formFactor: 'fixed', model: 'S1', role: '接入', visibleDegree: 2,
    haSide: '', width: 68, height: 50, ...patch }
}
function plane(planeName: 'A' | 'B'): TransferDevice[] {
  return Array.from({ length: 4 }, (_, room) => Array.from({ length: 6 }, (_, index) => {
    const family = ['core', 'core', 'access', 'access', 'server', 'server'][index]
    const name = family + '-' + ((index % 2) + 1)
    return node(planeName + '-' + room + '-' + name, {
      hostname: planeName + '-网-' + name, region: '华东' + planeName + '网', room: (room + 1) + '机房-' + planeName + '网',
      tier: index < 2 ? 1 : index < 4 ? 3 : 4, category: index < 4 ? 'switch' : 'server',
      model: index < 2 ? 'Core' : index < 4 ? 'Access' : 'Compute', role: planeName + '网' + family,
      visibleDegree: index < 2 ? 6 : 2, haSide: index < 2 ? index === 0 ? 'left' : 'right' : '',
      x: room * 600 + (index % 2) * 192, y: Math.floor(index / 2) * 128, color: '#123456',
    })
  })).flat()
}
function pairs(plan: ReturnType<typeof buildLayoutTransfer>): Record<string, string | null> {
  return Object.fromEntries(plan.matches.map(match => [match.targetId, match.sourceId]))
}
function template(): LayoutTransferTemplate {
  return createLayoutTransferTemplate([node('secret-id', { hostname: 'A-access-01', color: '#abcdef' })])
}
function imported(edit: (value: any) => void): () => LayoutTransferTemplate {
  const value = JSON.parse(JSON.stringify(template()))
  edit(value)
  return () => parseLayoutTransferTemplate(JSON.stringify(value))
}

describe('layout transfer partitioning and deterministic assignment', () => {
  it.each([
    ['华东A网 / 主机房', '华东B网 / 主机房'], ['红网-机房', '蓝网-机房'],
    ['机房-一平面', '机房-二平面'], ['DC-plane-A', 'DC-plane-B'], ['DC_A', 'DC_B'],
  ])('normalizes plane markers in %s and %s', (a, b) => {
    expect(normalizePlaneIdentifier(a)).toBe(normalizePlaneIdentifier(b))
  })

  it('retains ordinary room text and distinct region boundaries', () => {
    expect(normalizePlaneIdentifier('LAB-2')).toBe('lab-2')
    expect(normalizePlaneIdentifier('DC-A-1')).not.toBe(normalizePlaneIdentifier('DC-B-2'))
    const buckets = getTransferBuckets([node('a', { region: '一', room: '二' }), node('b', { region: '一 / 二', room: '' })])
    expect(buckets).toHaveLength(2)
    expect(getTransferBuckets(buckets.flatMap(bucket => bucket.devices), 'room_only')).toHaveLength(2)
    expect(getTransferBuckets(buckets.flatMap(bucket => bucket.devices), 'global')).toHaveLength(1)
  })

  it('transfers 24 heterogeneous devices in four corresponding rooms and is input-order independent', () => {
    const source = plane('A'), target = plane('B').map(device => ({ ...device, x: 9000, y: -500 }))
    const before = JSON.stringify({ source, target })
    const plan = buildLayoutTransfer(source, target)
    expect(plan.matches).toHaveLength(24)
    expect(plan.buckets).toHaveLength(4)
    expect(plan.buckets.every(bucket => bucket.method === 'normalized')).toBe(true)
    expect(plan.unmatchedTargetIds).toEqual([])
    expect(plan.emptySourceIds).toEqual([])
    for (const match of plan.matches) {
      const expected = source.find(device => device.id === match.targetId.replace(/^B-/, 'A-'))!
      expect(match.sourceId).toBe(expected.id)
      expect([match.x, match.y, match.color, match.cost]).toEqual([expected.x, expected.y, expected.color, 0])
    }
    expect(buildLayoutTransfer([...source].reverse(), [...target].reverse())).toEqual(plan)
    expect(JSON.stringify({ source, target })).toBe(before)
  })

  it('suggests cardinality only for a unique remaining room distribution', () => {
    const source = [node('s1', { room: 'old-one' }), node('s2', { room: 'old-two' }), node('s3', { room: 'old-two' })]
    const target = [node('t1', { room: 'new-one' }), node('t2', { room: 'new-two' }), node('t3', { room: 'new-two' })]
    const unique = buildLayoutTransfer(source, target)
    expect(unique.matches).toHaveLength(3)
    expect(unique.buckets.map(bucket => bucket.method)).toEqual(['cardinality', 'cardinality'])
    expect(unique.warnings.some(warning => warning.includes('数量建议'))).toBe(true)
    const ambiguous = buildLayoutTransfer(source.slice(0, 2), target.slice(0, 2))
    expect(ambiguous.matches).toEqual([])
    expect(ambiguous.unmatchedTargetIds).toEqual(['t1', 't2'])
  })

  it('finds a global optimum instead of greedily choosing each row minimum', () => {
    expect(deterministicHungarian([[4, 1, 3], [2, 0, 5], [3, 2, 2]])).toEqual([1, 0, 2])
    expect(deterministicHungarian([[0, 0, 0], [0, 0, 0]])).toEqual([0, 1])
    expect(deterministicHungarian([])).toEqual([])
    expect(() => deterministicHungarian([[1], [2]])).toThrow()
    expect(() => deterministicHungarian([[1, Infinity]])).toThrow()
  })

  it('matches exhaustive optima for deterministic rectangular examples including negative costs', () => {
    for (let seed = 0; seed < 12; seed++) {
      const matrix = Array.from({ length: 3 }, (_, i) => Array.from({ length: 4 }, (_, j) => ((i + 3) * (j + 7) * (seed + 11)) % 23 - 8))
      let minimum = Infinity
      for (let a = 0; a < 4; a++) for (let b = 0; b < 4; b++) for (let c = 0; c < 4; c++) {
        if (a !== b && b !== c && a !== c) minimum = Math.min(minimum, matrix[0][a] + matrix[1][b] + matrix[2][c])
      }
      const assignment = deterministicHungarian(matrix)
      expect(new Set(assignment).size).toBe(3)
      expect(assignment.reduce((sum, column, row) => sum + matrix[row][column], 0)).toBe(minimum)
    }
  })

  it('uses hierarchy, category/form, model/role, degree/HA and natural numbering in matching cost', () => {
    const source = node('s', { hostname: 'A-access-2' }), target = node('t', { hostname: 'B-access-2' })
    expect(transferMatchCost(source, target)).toBe(0)
    expect(transferMatchCost(source, { ...target, tier: 2 })).toBe(200)
    expect(transferMatchCost(source, { ...target, category: 'router' })).toBe(80)
    expect(transferMatchCost(source, { ...target, formFactor: 'chassis' })).toBe(40)
    expect(transferMatchCost(source, { ...target, model: 'S2' })).toBe(35)
    expect(transferMatchCost(source, { ...target, role: '核心' })).toBe(25)
    expect(transferMatchCost(source, { ...target, visibleDegree: 10, haSide: 'right' })).toBe(50)
    expect(transferMatchCost(source, { ...target, hostname: 'B-access-10' }, 0, 1)).toBeGreaterThan(0)
    expect(transferMatchCost(source, { ...target, id: 's', tier: 0 })).toBe(-10000)
    const natural = buildLayoutTransfer([node('s2', { hostname: 'A-sw-2', x: 100 }), node('s10', { hostname: 'A-sw-10', x: 300 })],
      [node('t10', { hostname: 'B-sw-10' }), node('t2', { hostname: 'B-sw-2' })])
    expect(pairs(natural)).toEqual({ t2: 's2', t10: 's10' })
  })
})

describe('partial, overflow, shared boundaries, and explicit mapping', () => {
  const source = [node('s1', { hostname: 'sw-1', x: 0 }), node('s2', { hostname: 'sw-2', x: 192 }),
    node('s3', { hostname: 'sw-3', x: 0, y: 128 }), node('s4', { hostname: 'sw-4', x: 192, y: 128 })]
  const targets = source.map(device => node(device.id.replace('s', 't'), { hostname: device.hostname }))

  it('leaves one source slot empty when a target is missing', () => {
    const plan = buildLayoutTransfer(source, targets.slice(0, 3))
    expect(pairs(plan)).toEqual({ t1: 's1', t2: 's2', t3: 's3' })
    expect(plan.emptySourceIds).toEqual(['s4'])
    expect(plan.matches.every(match => !match.overflow)).toBe(true)
  })

  it('adds one overflow below the final full row without changing source input', () => {
    const plan = buildLayoutTransfer(source, [...targets, node('t5', { hostname: 'sw-5' })])
    const overflow = plan.matches.find(match => match.targetId === 't5')!
    expect(overflow).toMatchObject({ sourceId: null, x: 0, y: 256, kind: 'overflow', overflow: true })
    expect(new Set(plan.matches.map(match => match.x + ':' + match.y)).size).toBe(5)
    expect(source.map(device => [device.x, device.y])).toEqual([[0, 0], [192, 0], [0, 128], [192, 128]])
  })

  it('fills the remainder of an incomplete last row and avoids other source-room rectangles', () => {
    const blocker = node('other', { room: 'other', x: 192, y: 128 })
    const plan = buildLayoutTransfer([...source.slice(0, 3), blocker], [...targets, node('t5', { hostname: 'sw-5' })])
    const overflow = plan.matches.filter(match => match.overflow)
    expect(overflow).toHaveLength(2)
    expect(overflow.map(match => [match.x, match.y])).toEqual([[0, 256], [192, 256]])
  })

  it.each(['offset_right', 'offset_bottom'] as const)('applies %s while retaining a shared same-ID source boundary', mode => {
    const shared = node('shared', { room: 'source-only', hostname: 'shared-fw', x: -200, y: -150, color: '#ff0000' })
    const input = [...source, shared]
    const plan = buildLayoutTransfer(input, [...targets, { ...shared, room: 'target-only', x: 8000, y: 8000 }], { mode, gap: 220 })
    const expectedOffset = mode === 'offset_right' ? { x: 680, y: 0 } : { x: 0, y: 548 }
    expect(plan.offset).toEqual(expectedOffset)
    expect(plan.matches.find(match => match.targetId === 'shared')).toMatchObject({ sourceId: 'shared', kind: 'same_id', x: -200, y: -150 })
    expect(plan.matches.find(match => match.targetId === 't2')).toMatchObject({ x: 192 + expectedOffset.x, y: expectedOffset.y })
    expect(plan.warnings.some(warning => warning.includes('共用同ID'))).toBe(true)
  })

  it('locks common IDs before every manual override and forbids stealing their slots', () => {
    const s = [node('shared'), node('s2')], t = [node('shared'), node('t2')]
    expect(() => buildLayoutTransfer(s, t, { nodeMapping: { shared: 's2' } })).toThrow(/同ID/)
    expect(() => buildLayoutTransfer(s, t, { nodeMapping: { shared: null } })).toThrow(/同ID/)
    expect(() => buildLayoutTransfer(s, t, { nodeMapping: { t2: 'shared' } })).toThrow(/重复占用/)
    expect(buildLayoutTransfer(s, t, { nodeMapping: { shared: 'shared' } }).matches[0].kind).toBe('same_id')
  })

  it('gives manual nodes first choice over automatic nodes and rejects duplicate explicit occupancy', () => {
    const plan = buildLayoutTransfer(source.slice(0, 2), targets.slice(0, 2), { nodeMapping: { t1: 's2' } })
    expect(pairs(plan)).toEqual({ t1: 's2', t2: 's1' })
    expect(plan.matches.find(match => match.targetId === 't1')?.kind).toBe('manual')
    expect(() => buildLayoutTransfer(source, targets, { nodeMapping: { t1: 's2', t2: 's2' } })).toThrow(/重复占用/)
    expect(() => buildLayoutTransfer(source, targets, { nodeMapping: { missing: 's1' } })).toThrow(/未知设备/)
    const excluded = buildLayoutTransfer(source, targets, { nodeMapping: { t1: null }, copyColors: false })
    expect(excluded.unmatchedTargetIds).toEqual(['t1'])
    expect(excluded.matches.every(match => !Object.hasOwn(match, 'color'))).toBe(true)
  })

  it('supports manual cross-bucket nodes and one-to-one manual bucket replacement', () => {
    const s = [node('s1', { room: 'A', x: 50 }), node('s2', { room: 'B', x: 500 })]
    const t = [node('t1', { room: 'A' }), node('t2', { room: 'B' })]
    const plan = buildLayoutTransfer(s, t, { nodeMapping: { t1: 's2', t2: 's1' } })
    expect(pairs(plan)).toEqual({ t1: 's2', t2: 's1' })
    const [sa, sb] = getTransferBuckets(s), [ta, tb] = getTransferBuckets(t)
    const swapped = buildLayoutTransfer(s, t, { bucketMapping: { [ta.key]: sb.key, [tb.key]: sa.key } })
    expect(pairs(swapped)).toEqual({ t1: 's2', t2: 's1' })
    expect(swapped.buckets.every(bucket => bucket.method === 'manual')).toBe(true)
    expect(() => buildLayoutTransfer(s, t, { bucketMapping: { [ta.key]: sa.key, [tb.key]: sa.key } })).toThrow(/重复占用/)
    const unmatched = buildLayoutTransfer(s, t, { bucketMapping: { [ta.key]: null } })
    expect(unmatched.unmatchedTargetIds).toEqual(['t1'])
  })

  it('handles empty inputs and rejects nonfinite coordinates, invalid ranks, and unsafe output', () => {
    expect(buildLayoutTransfer([], []).matches).toEqual([])
    expect(buildLayoutTransfer([], [node('t')]).unmatchedTargetIds).toEqual(['t'])
    expect(buildLayoutTransfer([node('s')], []).emptySourceIds).toEqual(['s'])
    for (const x of [NaN, Infinity, -Infinity, 10_000_001]) expect(() => buildLayoutTransfer([node('s', { x })], [])).toThrow(/坐标/)
    expect(() => buildLayoutTransfer([node('s'), node('s')], [])).toThrow(/重复/)
    expect(() => buildLayoutTransfer([node('s', { tier: 8 })], [])).toThrow(/层级/)
    expect(() => buildLayoutTransfer([node('s', { nameRank: -1 })], [])).toThrow(/排名/)
    expect(() => buildLayoutTransfer([node('s', { x: 10_000_000 })], [node('t')], { mode: 'offset_right' })).toThrow(/安全范围/)
  })
})

describe('ProjectDevice feature adapter', () => {
  it('counts only visible internal links and derives HA side from natural hostname order', () => {
    const devices: TransferProjectDevice[] = ['A-access-2', 'A-access-10', 'A-core-1'].map((hostname, index) => ({
      id: 'd' + index, hostname, canvas_x: index * 192, canvas_y: 50, category: 'switch', form_factor: 'fixed',
    }))
    const links = [
      { src_device_id: 'd0', dst_device_id: 'd1', link_usage: 'peer-link' },
      { src_device_id: 'd0', dst_device_id: 'd2' },
      { src_device_id: 'd0', dst_device_id: 'outside' },
      { src_device_id: 'd0', dst_device_id: 'd0' },
    ]
    const result = makeTransferDevices(devices, links)
    expect(result.map(device => device.visibleDegree)).toEqual([2, 1, 1])
    expect(result.map(device => device.haSide)).toEqual(['left', 'right', ''])
    expect(result.map(device => device.tier)).toEqual([3, 3, 1])
    const crowded = makeTransferDevices(devices, [...links, ...links, ...links])
    expect(crowded[0].tier).toBe(3)
  })

  it('prioritizes the HA trailing ordinal even when hostname prefixes sort oppositely', () => {
    const devices = ['Z-core-01', 'A-core-02'].map((hostname, index) => ({ id: 'd' + index, hostname, canvas_x: 0, canvas_y: 0 }))
    const result = makeTransferDevices(devices, [{ src_device_id: 'd0', dst_device_id: 'd1', link_usage: 'stack-link' }])
    expect(result.map(device => device.haSide)).toEqual(['left', 'right'])
  })
})

describe('UUID-free templates and strict import validation', () => {
  it('retains layout matching features without UUIDs, hostnames, IPs, serials or filters', () => {
    const uuid = '12345678-1234-1234-1234-123456789abc'
    const device = { ...node(uuid, { hostname: 'private-host-17', model: 'S-Model', role: 'A网接入',
      region: '区10.0.0.1', room: '室' + uuid, cabinet: '柜2001:db8::1', visibleDegree: 7, haSide: 'left', color: '#123456' }),
      mgmt_ip: '192.168.1.1', serial_number: 'SECRET-SERIAL', filter: 'PRIVATE-FILTER',
    }
    const result = createLayoutTransferTemplate([device], { name: '示例',
      prefs: { nodeStyle: 'compact', filter: 'PRIVATE-FILTER', selectedDeviceIds: [uuid], labelFields: { hostname: true, private: true },
        edgeRouting: { routerMode: 'manhattan', connectorMode: 'rounded', trunkMinLinkCount: 4, private: uuid } },
    })
    const json = serializeLayoutTransferTemplate(result)
    for (const secret of [uuid, 'private-host-17', '192.168.1.1', '10.0.0.1', '2001:db8::1', 'SECRET-SERIAL', 'PRIVATE-FILTER']) expect(json).not.toContain(secret)
    expect(result.slots[0]).toMatchObject({ slotId: 'slot-1', numberIndex: 17, nameRank: 0, model: 'S-Model', visibleDegree: 7, haSide: 'left' })
    expect(result.prefs).toEqual({ nodeStyle: 'compact', labelFields: { hostname: true }, edgeRouting: { routerMode: 'manhattan', connectorMode: 'rounded', trunkMinLinkCount: 4 } })
    expect(parseLayoutTransferTemplate(json)).toEqual(result)
  })

  it('reuses matching features after hostname/UUID removal for all 24 devices', () => {
    const source = plane('A'), target = plane('B')
    const saved = parseLayoutTransferTemplate(serializeLayoutTransferTemplate(createLayoutTransferTemplate(source)))
    const plan = buildLayoutTransfer(templateTransferDevices(saved), target)
    expect(plan.matches).toHaveLength(24)
    for (const match of plan.matches) {
      const original = source.find(device => device.id === match.targetId.replace(/^B-/, 'A-'))!
      expect([match.x, match.y, match.cost]).toEqual([original.x, original.y, 0])
    }
  })

  it.each([2, 50])('accepts trunk threshold boundary %s consistently with canvas preferences', (count) => {
    const value = template()
    value.prefs = { edgeRouting: { trunkMinLinkCount: count } }
    expect(parseLayoutTransferTemplate(JSON.stringify(value)).prefs?.edgeRouting?.trunkMinLinkCount).toBe(count)
    expect(serializeLayoutTransferTemplate(value)).toContain('\"trunkMinLinkCount\": ' + count)
  })

  it.each([
    ['trunk threshold below minimum', (value: any) => { value.prefs = { edgeRouting: { trunkMinLinkCount: 1 } } }],
    ['trunk threshold above maximum', (value: any) => { value.prefs = { edgeRouting: { trunkMinLinkCount: 51 } } }],
    ['legacy oversized trunk threshold', (value: any) => { value.prefs = { edgeRouting: { trunkMinLinkCount: 1000 } } }],
    ['fractional trunk threshold', (value: any) => { value.prefs = { edgeRouting: { trunkMinLinkCount: 2.5 } } }],
    ['numeric-string trunk threshold', (value: any) => { value.prefs = { edgeRouting: { trunkMinLinkCount: '3' } } }],
    ['top-level filter', (value: any) => { value.filter = {} }],
    ['serial number', (value: any) => { value.slots[0].serial_number = 'secret' }],
    ['UUID field', (value: any) => { value.slots[0].id = 'private' }],
    ['hostname field', (value: any) => { value.slots[0].hostname = 'private' }],
    ['nested prefs filter', (value: any) => { value.prefs = { filter: {} } }],
    ['prototype pollution', (value: any) => { Object.defineProperty(value, '__proto__', { value: { polluted: true }, enumerable: true }) }],
    ['boolean coordinates', (value: any) => { value.slots[0].x = false }],
    ['numeric-string coordinates', (value: any) => { value.slots[0].x = '12' }],
    ['null coordinates', (value: any) => { value.slots[0].y = null }],
    ['oversized coordinates', (value: any) => { value.slots[0].x = 10_000_001 }],
    ['missing feature', (value: any) => { delete value.slots[0].visibleDegree }],
    ['wrong feature', (value: any) => { value.slots[0].visibleDegree = '2' }],
    ['negative degree', (value: any) => { value.slots[0].visibleDegree = -1 }],
    ['invalid HA side', (value: any) => { value.slots[0].haSide = 'left;script' }],
    ['invalid color', (value: any) => { value.slots[0].color = '#12345' }],
    ['duplicate slot', (value: any) => { value.slots.push({ ...value.slots[0] }) }],
    ['original UUID as slot', (value: any) => { value.slots[0].slotId = '12345678-1234-1234-1234-123456789abc' }],
    ['IP in feature', (value: any) => { value.slots[0].room = '10.0.0.1' }],
    ['unknown version', (value: any) => { value.version = 2 }],
    ['wrong slots shape', (value: any) => { value.slots = {} }],
    ['unsafe prefs type', (value: any) => { value.prefs = { showRoomFrames: 'false' } }],
  ])('rejects malicious or invalid template: %s', (_, edit) => {
    expect(imported(edit)).toThrow()
    expect(({} as { polluted?: boolean }).polluted).toBeUndefined()
  })

  it('ignores and never re-exports the retired viewport field from legacy templates', () => {
    const legacy = { ...template(), viewport: { tx: 12, ty: 34, zoom: 0.8 } }
    const parsed = parseLayoutTransferTemplate(JSON.stringify(legacy))
    expect('viewport' in parsed).toBe(false)
    expect(serializeLayoutTransferTemplate(parsed)).not.toContain('viewport')
  })

  it('rejects malformed, nonfinite, oversized UTF-8 and excessive-slot imports', () => {
    expect(() => parseLayoutTransferTemplate('{')).toThrow(/JSON/)
    expect(() => parseLayoutTransferTemplate('null')).toThrow()
    expect(() => parseLayoutTransferTemplate(JSON.stringify(template()).replace('"x":0', '"x":1e999'))).toThrow(/坐标/)
    expect(() => parseLayoutTransferTemplate(' '.repeat(LAYOUT_TEMPLATE_MAX_BYTES + 1))).toThrow(/2MB/)
    expect(() => parseLayoutTransferTemplate('中'.repeat(Math.ceil(LAYOUT_TEMPLATE_MAX_BYTES / 3)))).toThrow(/2MB/)
    expect(imported(value => { value.slots = Array.from({ length: LAYOUT_TEMPLATE_MAX_SLOTS + 1 }, (_, index) => ({ ...value.slots[0], slotId: 'slot-' + (index + 1) })) })).toThrow(/数量/)
  })
})
