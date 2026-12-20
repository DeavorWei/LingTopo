import type { ProjectDevice } from '@/types/models'
import type { OobPortExportMode } from './port_panel_layout'

export type DeviceNamingFieldKey =
  | 'hostname'
  | 'model'
  | 'vendor'
  | 'region'
  | 'room'
  | 'cabinet'
  | 'u_range'
  | 'category'
  | 'role'
  | 'tier'
  | 'mgmt_ip'
  | 'serial_no'
  | 'port_usage'

export interface DeviceNamingFieldMeta {
  key: DeviceNamingFieldKey
  label: string
  group: 'common' | 'extra'
  sample: string
}

export const DEVICE_NAMING_FIELDS: DeviceNamingFieldMeta[] = [
  { key: 'hostname', label: '设备名称', group: 'common', sample: 'SW-CORE-01' },
  { key: 'model', label: '型号', group: 'common', sample: 'CE6820H-48S6CQ' },
  { key: 'vendor', label: '厂商', group: 'common', sample: 'Huawei' },
  { key: 'room', label: '机房', group: 'common', sample: 'A1机房' },
  { key: 'cabinet', label: '机柜', group: 'common', sample: 'C01' },
  { key: 'u_range', label: 'U位', group: 'common', sample: 'U10' },
  { key: 'region', label: '区域', group: 'extra', sample: '核心区' },
  { key: 'category', label: '设备类型', group: 'extra', sample: 'Switch' },
  { key: 'role', label: '设备角色', group: 'extra', sample: '核心交换机' },
  { key: 'tier', label: '网络层级', group: 'extra', sample: '核心' },
  { key: 'mgmt_ip', label: '管理IP', group: 'extra', sample: '10.0.0.10' },
  { key: 'serial_no', label: '序列号', group: 'extra', sample: 'SN1001' },
  { key: 'port_usage', label: '端口占用', group: 'extra', sample: '12/48' }
]

export const DEVICE_NAMING_FIELD_MAP: Record<DeviceNamingFieldKey, DeviceNamingFieldMeta> = Object.fromEntries(
  DEVICE_NAMING_FIELDS.map((f) => [f.key, f])
) as Record<DeviceNamingFieldKey, DeviceNamingFieldMeta>

export type NamingToken =
  | { id: string; kind: 'field'; key: DeviceNamingFieldKey }
  | { id: string; kind: 'text'; value: string }

export interface NamingPreset {
  id: string
  label: string
  tokens: Array<{ kind: 'field'; key: DeviceNamingFieldKey } | { kind: 'text'; value: string }>
}

export const NAMING_PRESETS: NamingPreset[] = [
  {
    id: 'hostname_model',
    label: '设备名称_型号',
    tokens: [
      { kind: 'field', key: 'hostname' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'model' }
    ]
  },
  {
    id: 'hostname_only',
    label: '仅设备名称',
    tokens: [{ kind: 'field', key: 'hostname' }]
  },
  {
    id: 'room_cabinet_hostname',
    label: '机房_机柜_设备名称',
    tokens: [
      { kind: 'field', key: 'room' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'cabinet' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'hostname' }
    ]
  },
  {
    id: 'full_location_model',
    label: '区域_机房_机柜_U位_设备名称_型号',
    tokens: [
      { kind: 'field', key: 'region' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'room' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'cabinet' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'u_range' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'hostname' },
      { kind: 'text', value: '_' },
      { kind: 'field', key: 'model' }
    ]
  }
]

let tokenSeq = 0
export function createTokenId(prefix = 'tok'): string {
  return `${prefix}_${++tokenSeq}_${Math.random().toString(36).slice(2, 6)}`
}

export function instantiateNamingPreset(presetId = 'hostname_model'): NamingToken[] {
  const preset = NAMING_PRESETS.find((p) => p.id === presetId) || NAMING_PRESETS[0]
  return preset.tokens.map((t) =>
    t.kind === 'field'
      ? { id: createTokenId('fld'), kind: 'field', key: t.key }
      : { id: createTokenId('txt'), kind: 'text', value: t.value }
  )
}

export interface PortUsageOverride {
  used: number
  total: number
}

export function resolveDeviceFieldValue(
  device: ProjectDevice,
  key: DeviceNamingFieldKey,
  usageOverride?: PortUsageOverride
): string {
  switch (key) {
    case 'hostname':
      return (device.hostname || '').trim()
    case 'model':
      return (device.model || '').trim()
    case 'vendor':
      return (device.vendor || '').trim()
    case 'region':
      return (device.region || '').trim()
    case 'room':
      return (device.room || '').trim()
    case 'cabinet':
      return (device.cabinet || '').trim()
    case 'u_range':
      return (device.u_range_text || (device.u_start ? `U${device.u_start}` : '')).trim()
    case 'category':
      return (device.category || '').trim()
    case 'role':
      return (device.role || '').trim()
    case 'tier':
      return (device.tier || '').trim()
    case 'mgmt_ip':
      return (device.mgmt_ip || '').trim()
    case 'serial_no':
      return (device.serial_no || '').trim()
    case 'port_usage': {
      const used = usageOverride ? usageOverride.used : device.used_ports
      const total = usageOverride ? usageOverride.total : device.total_ports
      return `${used}/${total}`
    }
  }
}

const PURE_SEPARATOR_RE = /^[\s_\-./·|]+$/

/**
 * Renders the visual naming template for a device.
 * Empty fields automatically suppress dangling separators so `机房_机柜_设备名`
 * with an empty cabinet cleanly resolves to `A1机房_SW-01` instead of `A1机房__SW-01`.
 */
export function renderDeviceNaming(
  tokens: NamingToken[],
  device: ProjectDevice,
  usageOverride?: PortUsageOverride
): { title: string; filenameStem: string } {
  type Piece = { kind: 'field' | 'text'; value: string; nonEmpty: boolean }
  const pieces: Piece[] = tokens.map((tok) => {
    if (tok.kind === 'field') {
      const v = resolveDeviceFieldValue(device, tok.key, usageOverride)
      return { kind: 'field', value: v, nonEmpty: v.length > 0 }
    }
    return { kind: 'text', value: tok.value, nonEmpty: tok.value.length > 0 }
  })

  // Filter out empty field pieces and drop pure separator text pieces that are now
  // leading, trailing, or adjacent to another separator piece.
  const out: string[] = []
  let pendingSep = ''
  let hasContent = false

  for (const p of pieces) {
    if (p.kind === 'field') {
      if (!p.nonEmpty) continue
      if (hasContent && pendingSep) {
        out.push(pendingSep)
      }
      pendingSep = ''
      out.push(p.value)
      hasContent = true
    } else {
      if (!p.value) continue
      if (PURE_SEPARATOR_RE.test(p.value)) {
        if (hasContent && !pendingSep) {
          pendingSep = p.value
        }
      } else {
        if (hasContent && pendingSep) {
          out.push(pendingSep)
        }
        pendingSep = ''
        out.push(p.value)
        hasContent = true
      }
    }
  }

  const rawTitle = out.join('').trim()
  const fallback = (device.hostname || device.id || 'device').trim()
  const title = rawTitle || fallback
  const filenameStem = sanitizeExportFilenameStem(title, fallback)
  return { title, filenameStem }
}

export function sanitizeExportFilenameStem(input: string, fallback = 'device'): string {
  const cleaned = (input || '')
    .replace(/[\\/:*?"<>|\r\n\t]+/g, '-')
    .replace(/-{2,}/g, '-')
    .replace(/^[\s.-]+|[\s.-]+$/g, '')
    .slice(0, 140)
    .trim()
  if (cleaned) return cleaned
  const fb = (fallback || 'device')
    .replace(/[\\/:*?"<>|\r\n\t]+/g, '-')
    .replace(/^[\s.-]+|[\s.-]+$/g, '')
    .slice(0, 140)
    .trim()
  return fb || 'device'
}

export function createFilenameDeduplicator() {
  const counts = new Map<string, number>()
  return (stem: string, ext: 'png' | 'svg'): string => {
    const cleanStem = sanitizeExportFilenameStem(stem)
    const base = `${cleanStem}.${ext}`
    const lower = base.toLowerCase()
    if (!counts.has(lower)) {
      counts.set(lower, 1)
      return base
    }
    let next = (counts.get(lower) || 1) + 1
    while (true) {
      const candidate = `${cleanStem}_${next}.${ext}`
      const candLower = candidate.toLowerCase()
      if (!counts.has(candLower)) {
        counts.set(lower, next)
        counts.set(candLower, 1)
        return candidate
      }
      next++
    }
  }
}

export type PortPanelExportFormat = 'png2x' | 'png3x' | 'svg'
export type PortPanelTheme = 'light' | 'dark'

export interface PortPanelExportConfig {
  tokens: NamingToken[]
  format: PortPanelExportFormat
  oobMode: OobPortExportMode
  theme: PortPanelTheme
}

const EXPORT_CONFIG_STORAGE_KEY = 'lingtopo.port_panel_export.config.v1'

export function defaultPortPanelExportConfig(): PortPanelExportConfig {
  return {
    tokens: instantiateNamingPreset('hostname_model'),
    format: 'png2x',
    oobMode: 'hide',
    theme: 'light'
  }
}

export function loadPortPanelExportConfig(): PortPanelExportConfig {
  const fallback = defaultPortPanelExportConfig()
  try {
    const raw = localStorage.getItem(EXPORT_CONFIG_STORAGE_KEY)
    if (!raw) return fallback
    const parsed = JSON.parse(raw)
    const tokens: NamingToken[] = []
    if (Array.isArray(parsed?.tokens)) {
      for (const item of parsed.tokens) {
        if (item?.kind === 'field' && typeof item.key === 'string' && item.key in DEVICE_NAMING_FIELD_MAP) {
          tokens.push({ id: createTokenId('fld'), kind: 'field', key: item.key as DeviceNamingFieldKey })
        } else if (item?.kind === 'text' && typeof item.value === 'string' && item.value.length > 0) {
          tokens.push({ id: createTokenId('txt'), kind: 'text', value: item.value.slice(0, 40) })
        }
      }
    }
    const format: PortPanelExportFormat =
      parsed?.format === 'png2x' || parsed?.format === 'png3x' || parsed?.format === 'svg'
        ? parsed.format
        : fallback.format
    const oobMode: OobPortExportMode =
      parsed?.oobMode === 'hide' || parsed?.oobMode === 'append_right' || parsed?.oobMode === 'separate'
        ? parsed.oobMode
        : fallback.oobMode
    const theme: PortPanelTheme =
      parsed?.theme === 'light' || parsed?.theme === 'dark' ? parsed.theme : fallback.theme
    return {
      tokens: tokens.length > 0 ? tokens : fallback.tokens,
      format,
      oobMode,
      theme
    }
  } catch {
    return fallback
  }
}

export function savePortPanelExportConfig(cfg: PortPanelExportConfig): void {
  try {
    const serializable = {
      tokens: cfg.tokens.map((t) =>
        t.kind === 'field' ? { kind: 'field', key: t.key } : { kind: 'text', value: t.value }
      ),
      format: cfg.format,
      oobMode: cfg.oobMode,
      theme: cfg.theme
    }
    localStorage.setItem(EXPORT_CONFIG_STORAGE_KEY, JSON.stringify(serializable))
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}
