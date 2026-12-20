import { beforeEach, describe, expect, it } from 'vitest'
import {
  applyTableColumnSettings,
  computeAdaptiveColumnWidths,
  emptyTableColumnSetting,
  loadTableColumnSetting,
  readTableColumnSettingsMap,
  saveTableColumnSetting,
  sumTableColumnWidths,
  TABLE_COLUMN_SETTINGS_STORAGE_KEY,
  tableColumnDefinitions,
  updateColumnVisibility,
  updateColumnWidth
} from '@/utils/table_column_settings'

const columns = [
  { title: '设备名称', key: 'hostname', width: 175, fixed: 'left' as const },
  { title: '厂商', key: 'vendor', width: 78 },
  { title: '机房 / 机柜 / U位', key: 'location', width: 195 },
  { title: '对端设备与端口', key: 'peer_summary', minWidth: 220 }
]

describe('global table column settings', () => {
  beforeEach(() => localStorage.clear())

  it('lists configurable columns in order', () => {
    expect(tableColumnDefinitions(columns)).toEqual([
      { key: 'hostname', title: '设备名称' },
      { key: 'vendor', title: '厂商' },
      { key: 'location', title: '机房 / 机柜 / U位' },
      { key: 'peer_summary', title: '对端设备与端口' }
    ])
  })

  it('defaults to adaptive widths while keeping pinned columns numeric', () => {
    const resolved = applyTableColumnSettings(columns, emptyTableColumnSetting())
    expect(resolved.map((column: any) => column.key)).toEqual(['hostname', 'vendor', 'location', 'peer_summary'])
    expect((resolved[0] as any).width).toBe(175)
    expect((resolved[1] as any).width).toBeUndefined()
    expect((resolved[1] as any).minWidth).toBeGreaterThan(0)
    expect((resolved[2] as any).width).toBeUndefined()
    expect((resolved[3] as any).minWidth).toBeGreaterThanOrEqual(220)
  })

  it('applies manual widths and hides columns without mutating the source definitions', () => {
    const setting = { widths: { hostname: 260, vendor: 120 }, hidden: ['location'] }
    const resolved = applyTableColumnSettings(columns, setting)
    expect(resolved.map((column: any) => column.key)).toEqual(['hostname', 'vendor', 'peer_summary'])
    expect((resolved[0] as any).width).toBe(260)
    expect((resolved[0] as any).minWidth).toBeUndefined()
    expect((resolved[1] as any).width).toBe(120)
    expect((columns[0] as any).width).toBe(175)
  })

  it('persists settings globally per table and tolerates corrupt storage', () => {
    saveTableColumnSetting('devices', { widths: { hostname: 300, bad: NaN as any }, hidden: ['vendor', 'vendor', 7 as any] })
    saveTableColumnSetting('links', { widths: { src_hostname: 180 }, hidden: [] })
    expect(loadTableColumnSetting('devices')).toEqual({ widths: { hostname: 300 }, hidden: ['vendor'] })
    expect(loadTableColumnSetting('links')).toEqual({ widths: { src_hostname: 180 }, hidden: [] })
    expect(loadTableColumnSetting('missing')).toEqual({ widths: {}, hidden: [] })
    const raw = JSON.parse(localStorage.getItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY)!)
    expect(Object.keys(raw).sort()).toEqual(['devices', 'links'])

    localStorage.setItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY, '{bad')
    expect(readTableColumnSettingsMap()).toEqual({})
    localStorage.setItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY, JSON.stringify({ devices: { widths: { hostname: 5 }, hidden: 'bad' } }))
    expect(loadTableColumnSetting('devices')).toEqual({ widths: { hostname: 40 }, hidden: [] })
  })

  it('updates visibility and width immutably with clamping and reset-to-adaptive', () => {
    const base = { widths: { hostname: 200 }, hidden: [] as string[] }
    const hidden = updateColumnVisibility(base, 'vendor', false)
    expect(hidden).toEqual({ widths: { hostname: 200 }, hidden: ['vendor'] })
    expect(base.hidden).toEqual([])
    expect(updateColumnVisibility(hidden, 'vendor', true)).toEqual({ widths: { hostname: 200 }, hidden: [] })
    expect(updateColumnWidth(base, 'vendor', 9999)).toEqual({ widths: { hostname: 200, vendor: 1200 }, hidden: [] })
    expect(updateColumnWidth(base, 'hostname', null)).toEqual({ widths: {}, hidden: [] })
  })

  it('adapts resolved widths to actual cell content and expands long columns', () => {
    const dataColumns = [
      { title: '设备名称', key: 'hostname', width: 175, fixed: 'left' as const },
      { title: '厂商', key: 'vendor', width: 78 },
      { title: 'U高', key: 'u_height', width: 52 },
      { title: '机房 / 机柜 / U位', key: 'location', width: 195 }
    ]
    const rows = [
      { hostname: 'SW-CORE-01', vendor: 'Huawei', u_height: 1, location: 'A栋3F核心机房 / C01机柜 · U10-U12 ⚠ 冲突' },
      { hostname: 'SW-CORE-01-LEAF-ACCESS-0123456789', vendor: 'Huawei', u_height: 2, location: 'A栋3F核心机房 / C01机柜 · U13-U16 ⚠ 冲突' }
    ]
    const contentWidths = computeAdaptiveColumnWidths(dataColumns, rows)
    expect(contentWidths.vendor).toBeLessThan(contentWidths.location)
    expect(contentWidths.u_height).toBeLessThan(contentWidths.location)
    expect(contentWidths.location).toBeGreaterThan(195)
    expect(contentWidths.hostname).toBeGreaterThan(175)

    const resolved = applyTableColumnSettings(dataColumns, emptyTableColumnSetting(), contentWidths)
    const byKey = Object.fromEntries(resolved.map((column: any) => [column.key, column]))
    expect(byKey.vendor.width).toBe(contentWidths.vendor)
    expect(byKey.u_height.width).toBe(contentWidths.u_height)
    expect(byKey.location.width).toBe(contentWidths.location)
    expect(byKey.hostname.width).toBe(contentWidths.hostname)
    expect(byKey.vendor.minWidth).toBeUndefined()
    expect(sumTableColumnWidths(resolved)).toBe(
      resolved.reduce((total: number, column: any) => total + column.width, 0)
    )

    const manual = applyTableColumnSettings(dataColumns, { widths: { vendor: 200 }, hidden: ['location'] }, contentWidths)
    const manualByKey = Object.fromEntries(manual.map((column: any) => [column.key, column]))
    expect(manualByKey.vendor.width).toBe(200)
    expect(manualByKey.location).toBeUndefined()
  })
})
