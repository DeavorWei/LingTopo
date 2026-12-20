import { describe, expect, it } from 'vitest'
import {
  applyColumnFilters,
  buildActiveFilterChips,
  buildColumnFilterOptions,
  EMPTY_FILTER_VALUE,
  naturalCompare,
  parseIPv4ToUint32,
  parsePortRateMbps,
  serializeColumnFilters,
  sortRowsByColumn,
  type ColumnFilterSpec
} from '@/utils/table_column_filter'

interface SampleRow {
  id: string
  name: string
  vendor: string
  ip: string
  uHeight: number
  rate: string
  tags: string[]
}

const sampleSpecs: Record<string, ColumnFilterSpec<SampleRow>> = {
  name: {
    key: 'name',
    label: '设备名称',
    sortKind: 'text',
    getFilterValues: (r) => [r.name]
  },
  vendor: {
    key: 'vendor',
    label: '厂商',
    sortKind: 'text',
    getFilterValues: (r) => [r.vendor]
  },
  ip: {
    key: 'ip',
    label: '管理 IP',
    sortKind: 'ip',
    getFilterValues: (r) => [r.ip]
  },
  uHeight: {
    key: 'uHeight',
    label: 'U高',
    sortKind: 'number',
    getFilterValues: (r) => [r.uHeight],
    formatValue: (v) => `${v}U`,
    getSortValue: (r) => r.uHeight
  },
  rate: {
    key: 'rate',
    label: '速率',
    sortKind: 'rate',
    getFilterValues: (r) => [r.rate]
  },
  tags: {
    key: 'tags',
    label: '标签',
    emptyLabel: '(无标签)',
    getFilterValues: (r) => r.tags
  }
}

const rows: SampleRow[] = [
  { id: '1', name: 'SW-10', vendor: 'Huawei', ip: '10.0.0.10', uHeight: 2, rate: '100G', tags: ['核心网', '双活'] },
  { id: '2', name: 'SW-2', vendor: 'Huawei', ip: '10.0.0.2', uHeight: 1, rate: '10G', tags: ['接入网'] },
  { id: '3', name: 'SW-1', vendor: 'H3C', ip: '', uHeight: 10, rate: '1G', tags: [] },
  { id: '4', name: 'FW-1', vendor: '', ip: '10.0.0.1', uHeight: 2, rate: '400G', tags: ['安全区'] },
  { id: '5', name: 'RT-1', vendor: 'Cisco', ip: '10.0.0.20/24', uHeight: 4, rate: '100M', tags: ['核心网'] }
]

describe('table_column_filter utilities', () => {
  it('parses IPv4 addresses and port rates accurately', () => {
    expect(parseIPv4ToUint32('10.0.0.2')).toBeLessThan(parseIPv4ToUint32('10.0.0.10')!)
    expect(parseIPv4ToUint32('10.0.0.20/24')).toBe(parseIPv4ToUint32('10.0.0.20'))
    expect(parseIPv4ToUint32('999.0.0.1')).toBeNull()
    expect(parseIPv4ToUint32('not-an-ip')).toBeNull()

    expect(parsePortRateMbps('100M')).toBe(100)
    expect(parsePortRateMbps('1G')).toBe(1000)
    expect(parsePortRateMbps('2.5G')).toBe(2500)
    expect(parsePortRateMbps('100G')).toBe(100000)
    expect(parsePortRateMbps('1T')).toBe(1000000)
    expect(parsePortRateMbps('unknown')).toBeNull()

    expect(naturalCompare('SW-2', 'SW-10')).toBeLessThan(0)
  })

  it('applies cross-column AND and intra-column OR filters including empty sentinel and multi-value tags', () => {
    // Filter vendor = Huawei or empty
    const byVendor = applyColumnFilters(rows, sampleSpecs, { vendor: ['Huawei', EMPTY_FILTER_VALUE] })
    expect(byVendor.map((r) => r.id)).toEqual(['1', '2', '4'])

    // Multi-value tags OR match + (无标签)
    const byTags = applyColumnFilters(rows, sampleSpecs, { tags: ['核心网', EMPTY_FILTER_VALUE] })
    expect(byTags.map((r) => r.id)).toEqual(['1', '3', '5'])

    // Combined AND across vendor + tags
    const combined = applyColumnFilters(rows, sampleSpecs, {
      vendor: ['Huawei'],
      tags: ['核心网']
    })
    expect(combined.map((r) => r.id)).toEqual(['1'])
  })

  it('builds cross-filtered options excluding the target column and preserving orphan selections', () => {
    // Active filter: vendor = Huawei -> name options should only show Huawei devices
    const nameOpts = buildColumnFilterOptions(rows, sampleSpecs, { vendor: ['Huawei'] }, 'name')
    expect(nameOpts.map((o) => [o.value, o.count])).toEqual([
      ['SW-2', 1],
      ['SW-10', 1]
    ])

    // Opening vendor itself still shows all vendors (with empty at bottom)
    const vendorOpts = buildColumnFilterOptions(rows, sampleSpecs, { vendor: ['Huawei'] }, 'vendor')
    expect(vendorOpts.map((o) => [o.value, o.label, o.count])).toEqual([
      ['Cisco', 'Cisco', 1],
      ['H3C', 'H3C', 1],
      ['Huawei', 'Huawei', 2],
      [EMPTY_FILTER_VALUE, '(空白)', 1]
    ])

    // Orphan selection (previously selected 'Juniper') stays visible at top with count 0
    const orphanOpts = buildColumnFilterOptions(rows, sampleSpecs, { vendor: ['Juniper'] }, 'vendor')
    expect(orphanOpts[0]).toEqual({ value: 'Juniper', label: 'Juniper', count: 0 })
  })

  it('sorts globally by natural text, IPv4, number, and rate while keeping empty values last', () => {
    // Natural text asc
    expect(sortRowsByColumn(rows, sampleSpecs, { key: 'name', order: 'asc' }).map((r) => r.name)).toEqual([
      'FW-1',
      'RT-1',
      'SW-1',
      'SW-2',
      'SW-10'
    ])

    // IP asc: empty IP stays LAST
    expect(sortRowsByColumn(rows, sampleSpecs, { key: 'ip', order: 'asc' }).map((r) => r.id)).toEqual([
      '4', // 10.0.0.1
      '2', // 10.0.0.2
      '1', // 10.0.0.10
      '5', // 10.0.0.20/24
      '3'  // empty -> last
    ])

    // IP desc: empty IP STILL stays LAST
    expect(sortRowsByColumn(rows, sampleSpecs, { key: 'ip', order: 'desc' }).map((r) => r.id)).toEqual([
      '5',
      '1',
      '2',
      '4',
      '3'
    ])

    // Numeric U height asc
    expect(sortRowsByColumn(rows, sampleSpecs, { key: 'uHeight', order: 'asc' }).map((r) => r.uHeight)).toEqual([
      1, 2, 2, 4, 10
    ])

    // Port rate asc
    expect(sortRowsByColumn(rows, sampleSpecs, { key: 'rate', order: 'asc' }).map((r) => r.rate)).toEqual([
      '100M',
      '1G',
      '10G',
      '100G',
      '400G'
    ])
  })

  it('builds active filter chips and serializes non-empty filters', () => {
    const chips = buildActiveFilterChips(sampleSpecs, {
      uHeight: ['2'],
      tags: [EMPTY_FILTER_VALUE, '核心网']
    })
    expect(chips).toEqual([
      { key: 'uHeight', label: 'U高', values: ['2'], displayValues: ['2U'] },
      { key: 'tags', label: '标签', values: [EMPTY_FILTER_VALUE, '核心网'], displayValues: ['(无标签)', '核心网'] }
    ])
    expect(serializeColumnFilters({ vendor: [], ip: ['10.0.0.1', '10.0.0.1'] })).toEqual({ ip: ['10.0.0.1'] })
    expect(serializeColumnFilters({ vendor: [] })).toBeUndefined()
  })
})
