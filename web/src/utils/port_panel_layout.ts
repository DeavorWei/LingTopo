import type { DeviceInterface, ProjectDevice } from '@/types/models'

export type OobPortExportMode = 'hide' | 'append_right' | 'separate'
export type PortPanelViewMode = 'business_only' | 'with_oob_right' | 'oob_only'

export interface PortPanelSection {
  key: string
  title: string
  isOob: boolean
  total: number
  occupied: number
  free: number
  items: DeviceInterface[]
  /** Two horizontal faceplate rows: rows[0] = top ports (even idx), rows[1] = bottom ports (odd idx). */
  rows: [DeviceInterface[], DeviceInterface[]]
  columnCount: number
}

export interface PortPanelRow {
  key: string
  title: string
  isChassisSlot: boolean
  isOobRow: boolean
  total: number
  occupied: number
  free: number
  sections: PortPanelSection[]
  totalColumns: number
}

export interface PortPanelLayout {
  formFactor: 'fixed' | 'chassis'
  mode: PortPanelViewMode
  rows: PortPanelRow[]
  totalPorts: number
  occupiedPorts: number
  freePorts: number
  hasBusinessPorts: boolean
  hasOobPorts: boolean
}

export function isManagementOrConsolePort(p: DeviceInterface): boolean {
  const role = (p.port_role || '').trim().toLowerCase()
  if (role === 'mgmt' || role === 'console' || role === 'oob' || role === 'bmc') return true
  if (role === 'service' || role === 'uplink' || role === 'stack') return false
  const spec = (p.interface_spec_code || '').trim().toLowerCase()
  const rate = (p.port_rate || '').trim().toLowerCase()
  const name = (p.port_name || '').trim().toLowerCase()
  if (spec.includes('mgmt') || spec.includes('console')) return true
  if (rate === 'console') return true
  return /^(console|meth|mgmt|ibmc|bmc)/i.test(name)
}

export function shortPortIndex(portName: string): string {
  const clean = (portName || '').trim()
  if (!clean) return '-'
  if (/^console$/i.test(clean)) return 'Con'
  if (/^eth$/i.test(clean)) return 'ETH'
  const m = clean.match(/(\d+)$/)
  if (m) return m[1]
  return clean.slice(0, 5)
}

export function shortPortRate(rate: string): string {
  const clean = (rate || '').trim()
  if (!clean) return ''
  if (/^console$/i.test(clean)) return 'Con'
  return clean
}

function buildSectionTitle(items: DeviceInterface[], isOob: boolean): string {
  if (isOob) return '管理/Console'
  const rates: string[] = []
  const connectors: string[] = []
  for (const p of items) {
    const r = (p.port_rate || '').trim()
    if (r && !rates.includes(r)) rates.push(r)
    const c = (p.connector || '').trim()
    if (c && !connectors.includes(c)) connectors.push(c)
  }
  const rateText = rates.slice(0, 2).join('/')
  const connText = connectors[0] || ''
  if (rateText && connText) return `${rateText} ${connText}`
  if (rateText) return rateText
  if (connText) return connText
  return items[0]?.interface_spec_code || '业务端口'
}

function makeSection(key: string, items: DeviceInterface[], isOob: boolean): PortPanelSection {
  const top: DeviceInterface[] = []
  const bottom: DeviceInterface[] = []
  items.forEach((p, idx) => {
    if (idx % 2 === 0) top.push(p)
    else bottom.push(p)
  })
  const occupied = items.filter((p) => Boolean(p.occupied_link_id)).length
  const total = items.length
  return {
    key,
    title: buildSectionTitle(items, isOob),
    isOob,
    total,
    occupied,
    free: total - occupied,
    items,
    rows: [top, bottom],
    columnCount: Math.max(top.length, bottom.length)
  }
}

function groupBusinessSections(items: DeviceInterface[], prefixKey: string): PortPanelSection[] {
  const map = new Map<string, DeviceInterface[]>()
  for (const p of items) {
    const groupKey = p.interface_spec_code || `${p.port_rate || 'port'}_${p.connector || ''}`
    const list = map.get(groupKey) || []
    list.push(p)
    map.set(groupKey, list)
  }
  const sections: PortPanelSection[] = []
  let idx = 0
  for (const [groupKey, groupItems] of map.entries()) {
    sections.push(makeSection(`${prefixKey}::${groupKey}::${idx++}`, groupItems, false))
  }
  return sections
}

function makeRow(
  key: string,
  title: string,
  sections: PortPanelSection[],
  opts: { isChassisSlot: boolean; isOobRow: boolean }
): PortPanelRow {
  const total = sections.reduce((sum, s) => sum + s.total, 0)
  const occupied = sections.reduce((sum, s) => sum + s.occupied, 0)
  const totalColumns = sections.reduce((sum, s) => sum + s.columnCount, 0)
  return {
    key,
    title,
    isChassisSlot: opts.isChassisSlot,
    isOobRow: opts.isOobRow,
    total,
    occupied,
    free: total - occupied,
    sections,
    totalColumns
  }
}

/**
 * Builds the unified faceplate layout shared by both the interactive Port Panel modal
 * and the exported PNG/SVG port panel graphics.
 *
 * - Fixed devices: all business ports stay in ONE single horizontal row (2 ports per column,
 *   different rates side-by-side without wrapping). When OOB ports follow the main panel,
 *   they appear as the rightmost section in that same row.
 * - Chassis devices: one horizontal row per Slot from top to bottom; mixed rates within
 *   a single slot also stay side-by-side without wrapping.
 */
export function buildPortPanelLayout(
  device: Pick<ProjectDevice, 'form_factor'>,
  allPorts: DeviceInterface[],
  mode: PortPanelViewMode
): PortPanelLayout {
  const formFactor: 'fixed' | 'chassis' = device.form_factor === 'chassis' ? 'chassis' : 'fixed'
  const businessPorts: DeviceInterface[] = []
  const oobPorts: DeviceInterface[] = []

  for (const p of allPorts) {
    if (isManagementOrConsolePort(p)) oobPorts.push(p)
    else businessPorts.push(p)
  }

  const rows: PortPanelRow[] = []

  if (mode === 'oob_only') {
    if (oobPorts.length > 0) {
      const sec = makeSection('oob::only', oobPorts, true)
      rows.push(makeRow('oob-only', '管理/Console', [sec], { isChassisSlot: false, isOobRow: true }))
    }
  } else if (formFactor === 'fixed') {
    const sections = groupBusinessSections(businessPorts, 'fixed')
    if (mode === 'with_oob_right' && oobPorts.length > 0) {
      sections.push(makeSection('fixed::oob', oobPorts, true))
    }
    if (sections.length > 0) {
      rows.push(makeRow('fixed-main', '业务端口面板', sections, { isChassisSlot: false, isOobRow: false }))
    }
  } else {
    // Chassis: group business ports by slot_no (preserving backend slot order)
    const slotMap = new Map<string, DeviceInterface[]>()
    for (const p of businessPorts) {
      const slotKey = (p.slot_no || '').trim()
      const list = slotMap.get(slotKey) || []
      list.push(p)
      slotMap.set(slotKey, list)
    }
    const oobBySlot = new Map<string, DeviceInterface[]>()
    const chassisLevelOob: DeviceInterface[] = []
    if (mode === 'with_oob_right') {
      for (const p of oobPorts) {
        const slotKey = (p.slot_no || '').trim()
        if (slotKey && slotMap.has(slotKey)) {
          const list = oobBySlot.get(slotKey) || []
          list.push(p)
          oobBySlot.set(slotKey, list)
        } else {
          chassisLevelOob.push(p)
        }
      }
    }

    for (const [slotKey, slotPorts] of slotMap.entries()) {
      const rowKey = slotKey ? `slot-${slotKey}` : 'slot-base'
      const rowTitle = slotKey ? `Slot ${slotKey}` : '主框面板'
      const sections = groupBusinessSections(slotPorts, rowKey)
      const slotOob = oobBySlot.get(slotKey)
      if (slotOob && slotOob.length > 0) {
        sections.push(makeSection(`${rowKey}::oob`, slotOob, true))
      }
      if (sections.length > 0) {
        rows.push(makeRow(rowKey, rowTitle, sections, { isChassisSlot: Boolean(slotKey), isOobRow: false }))
      }
    }

    if (mode === 'with_oob_right' && chassisLevelOob.length > 0) {
      if (rows.length === 1 && !rows[0].isChassisSlot) {
        const oobSec = makeSection('chassis::oob', chassisLevelOob, true)
        const merged = [...rows[0].sections, oobSec]
        rows[0] = makeRow(rows[0].key, rows[0].title, merged, { isChassisSlot: false, isOobRow: false })
      } else {
        const oobSec = makeSection('chassis::oob', chassisLevelOob, true)
        rows.push(makeRow('chassis-oob', '管理/Console', [oobSec], { isChassisSlot: false, isOobRow: true }))
      }
    }
  }

  const totalPorts = rows.reduce((sum, r) => sum + r.total, 0)
  const occupiedPorts = rows.reduce((sum, r) => sum + r.occupied, 0)
  return {
    formFactor,
    mode,
    rows,
    totalPorts,
    occupiedPorts,
    freePorts: totalPorts - occupiedPorts,
    hasBusinessPorts: businessPorts.length > 0,
    hasOobPorts: oobPorts.length > 0
  }
}
