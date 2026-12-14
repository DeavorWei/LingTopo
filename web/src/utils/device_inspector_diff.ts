import type { DeviceStatus, ProjectDevice } from '@/types/models'
import { normalizeDeviceTags } from '@/utils/device_tags'

export interface DeviceInspectorFormModel {
  hostname: string
  tags: string[]
  role: string
  tier: string
  status: DeviceStatus
  serial_no: string
  region: string
  room: string
  cabinet: string
  u_start: number | null
  u_height: number
  rack_slot: 'full' | 'left' | 'right'
  power_w: number
  weight_kg: number
  mgmt_ip: string
  canvas_color: string
  remark: string
}

export type InspectorTrackedField = keyof DeviceInspectorFormModel

export const INSPECTOR_TRACKED_FIELDS: readonly InspectorTrackedField[] = [
  'hostname',
  'tags',
  'role',
  'tier',
  'status',
  'serial_no',
  'region',
  'room',
  'cabinet',
  'u_start',
  'u_height',
  'rack_slot',
  'power_w',
  'weight_kg',
  'mgmt_ip',
  'canvas_color',
  'remark'
] as const

export const INSPECTOR_FIELD_LABELS: Record<InspectorTrackedField, string> = {
  hostname: '设备名称',
  tags: '设备标签',
  role: '设备角色',
  tier: '网络层级',
  status: '设备状态',
  serial_no: '序列号 (SN)',
  region: '所属区域',
  room: '所属机房',
  cabinet: '机柜编号',
  u_start: '起始 U 位',
  u_height: '占用 U 高',
  rack_slot: '安装槽位',
  power_w: '功耗 (W)',
  weight_kg: '重量 (kg)',
  mgmt_ip: '管理 IP',
  canvas_color: '节点底色',
  remark: '备注'
}

export function extractInspectorSnapshot(dev: ProjectDevice): DeviceInspectorFormModel {
  return {
    hostname: (dev.hostname || '').trim(),
    tags: normalizeDeviceTags(dev.tags),
    role: (dev.role || '').trim(),
    tier: (dev.tier || '').trim(),
    status: dev.status || 'new',
    serial_no: (dev.serial_no || '').trim(),
    region: (dev.region || '').trim(),
    room: (dev.room || '').trim(),
    cabinet: (dev.cabinet || '').trim(),
    u_start: dev.u_start ?? null,
    u_height: Number(dev.u_height) || 1,
    rack_slot: dev.rack_slot === 'left' || dev.rack_slot === 'right' ? dev.rack_slot : 'full',
    power_w: Number(dev.power_w) || 0,
    weight_kg: Number(dev.weight_kg) || 0,
    mgmt_ip: (dev.mgmt_ip || '').trim(),
    canvas_color: (dev.canvas_color || '').trim().toLowerCase(),
    remark: (dev.remark || '').trim()
  }
}

export function cloneInspectorSnapshot(snap: DeviceInspectorFormModel): DeviceInspectorFormModel {
  return { ...snap, tags: [...snap.tags] }
}

export function isFieldEqual(
  field: InspectorTrackedField,
  a: DeviceInspectorFormModel,
  b: DeviceInspectorFormModel
): boolean {
  if (field === 'tags') {
    const left = normalizeDeviceTags(a.tags).map((tag) => tag.toLowerCase()).sort()
    const right = normalizeDeviceTags(b.tags).map((tag) => tag.toLowerCase()).sort()
    return left.length === right.length && left.every((tag, index) => tag === right[index])
  }
  const va = a[field]
  const vb = b[field]
  if (field === 'u_start') {
    return (va ?? null) === (vb ?? null)
  }
  if (field === 'u_height' || field === 'power_w' || field === 'weight_kg') {
    return Number(va ?? 0) === Number(vb ?? 0)
  }
  const sa = String(va ?? '').trim()
  const sb = String(vb ?? '').trim()
  if (field === 'canvas_color') {
    return sa.toLowerCase() === sb.toLowerCase()
  }
  return sa === sb
}

export function computeDirtyFields(
  base: DeviceInspectorFormModel,
  draft: DeviceInspectorFormModel
): InspectorTrackedField[] {
  const dirty: InspectorTrackedField[] = []
  for (const field of INSPECTOR_TRACKED_FIELDS) {
    if (!isFieldEqual(field, draft, base)) {
      dirty.push(field)
    }
  }
  return dirty
}

export interface ThreeWayReconcileResult {
  nextBase: DeviceInspectorFormModel
  nextDraft: DeviceInspectorFormModel
  conflictFields: InspectorTrackedField[]
  silentUpdatedFields: InspectorTrackedField[]
}

/**
 * Business-field 3-way reconciliation against a WebSocket / reload remote snapshot:
 * 1. If local didn't edit field k (draft[k] == base[k]) and remote changed (remote[k] != base[k]),
 *    silently update both draft[k] and base[k] to remote[k].
 * 2. If local edited field k (draft[k] != base[k]) and remote didn't touch it (remote[k] == base[k]),
 *    keep local draft[k] with ZERO false conflict (ignores on_canvas/canvas_x/canvas_y/updated_at).
 * 3. If both local and remote changed field k to different values, keep local draft[k],
 *    advance base[k] to remote[k], and report k in conflictFields.
 */
export function reconcileRemoteDeviceUpdate(
  base: DeviceInspectorFormModel,
  draft: DeviceInspectorFormModel,
  remoteDevice: ProjectDevice
): ThreeWayReconcileResult {
  const remote = extractInspectorSnapshot(remoteDevice)
  const nextBase = cloneInspectorSnapshot(remote)
  const nextDraft = cloneInspectorSnapshot(draft)
  const conflictFields: InspectorTrackedField[] = []
  const silentUpdatedFields: InspectorTrackedField[] = []

  for (const field of INSPECTOR_TRACKED_FIELDS) {
    const localChanged = !isFieldEqual(field, draft, base)
    const remoteChanged = !isFieldEqual(field, remote, base)

    if (!localChanged && remoteChanged) {
      if (field === 'tags') nextDraft.tags = [...remote.tags]
      else (nextDraft as any)[field] = (remote as any)[field]
      silentUpdatedFields.push(field)
    } else if (localChanged && remoteChanged) {
      if (!isFieldEqual(field, draft, remote)) {
        conflictFields.push(field)
      }
    }
  }

  return {
    nextBase,
    nextDraft,
    conflictFields,
    silentUpdatedFields
  }
}
