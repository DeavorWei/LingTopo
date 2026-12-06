/** Pure visual layout reuse. Never writes devices, physical links, filters, or canvas state. */
export type TransferPartition = 'region_room' | 'room_only' | 'tier_only' | 'global'
export type TransferMode = 'in_place' | 'offset_right' | 'offset_bottom'
export type TransferHASide = 'left' | 'right' | ''

export interface TransferDevice {
  id: string
  hostname: string
  x: number
  y: number
  region?: string
  room?: string
  tier?: number
  category?: string
  formFactor?: string
  model?: string
  role?: string
  visibleDegree?: number
  haSide?: TransferHASide
  cabinet?: string
  uStart?: number | null
  color?: string
  width?: number
  height?: number
  /** Explicit feature overrides used by UUID-free templates. */
  numberIndex?: number | null
  nameRank?: number
}

/** A structural subset of ProjectDevice; no runtime dependency on application models. */
export interface TransferProjectDevice {
  id: string
  hostname: string
  canvas_x: number
  canvas_y: number
  region?: string
  room?: string
  tier?: string
  category?: string
  form_factor?: string
  model?: string
  role?: string
  cabinet?: string
  u_start?: number | null
  canvas_color?: string
}
export interface TransferLink {
  src_device_id: string
  dst_device_id: string
  link_usage?: string
}
export interface TransferOptions {
  partition?: TransferPartition
  mode?: TransferMode
  gap?: number
  /** target bucket key -> source bucket key; null leaves that bucket unmatched. */
  bucketMapping?: Readonly<Record<string, string | null>>
  /** target device id -> source device id; null explicitly leaves the target unchanged. */
  nodeMapping?: Readonly<Record<string, string | null>>
  copyColors?: boolean
}
export interface TransferBucket {
  key: string
  label: string
  devices: TransferDevice[]
  deviceIds: string[]
  count: number
}
export interface TransferBucketPair {
  sourceKey: string | null
  targetKey: string
  sourceLabel: string
  targetLabel: string
  sourceCount: number
  targetCount: number
  method: 'exact' | 'normalized' | 'cardinality' | 'manual' | 'unmatched'
  confidence: number
}
export interface TransferMatch {
  sourceId: string | null
  targetId: string
  x: number
  y: number
  color?: string
  bucketKey: string
  targetBucketKey: string
  sourceBucketKey: string | null
  cost: number
  confidence: number
  kind: 'same_id' | 'manual' | 'matched' | 'overflow'
  overflow: boolean
}
export interface TransferPlan {
  matches: TransferMatch[]
  buckets: TransferBucketPair[]
  sourceBuckets: TransferBucket[]
  targetBuckets: TransferBucket[]
  warnings: string[]
  offset: { x: number; y: number }
  emptySourceIds: string[]
  unmatchedTargetIds: string[]
}

export const LAYOUT_TEMPLATE_MAX_BYTES = 2 * 1024 * 1024
export const LAYOUT_TEMPLATE_MAX_SLOTS = 2000
export const LAYOUT_TRANSFER_MAX_BUCKET_SIZE = 500
const MAX_COORDINATE = 10_000_000
const PARTITIONS: readonly TransferPartition[] = ['region_room', 'room_only', 'tier_only', 'global']
const MODES: readonly TransferMode[] = ['in_place', 'offset_right', 'offset_bottom']
const collator = new Intl.Collator('zh-CN', { numeric: true, sensitivity: 'base' })
const own = (object: object, key: string): boolean => Object.prototype.hasOwnProperty.call(object, key)
const text = (value: string | undefined): string => (value || '').normalize('NFKC').trim()
const fold = (value: string | undefined): string => text(value).toLowerCase()
const compare = (a: string, b: string): number => collator.compare(a, b) || (a < b ? -1 : a > b ? 1 : 0)

/** Only recognized plane tokens are replaced; letters embedded in words such as LAB survive. */
export function normalizePlaneIdentifier(value: string): string {
  return fold(value)
    .replace(/(?:[ab]\s*网|[红蓝]网|[一二12]\s*平面|平面\s*[一二12ab]|plane[-_\s]*[ab12])/gi, '*')
    .replace(/(^|[-_\s])(?:[ab])(?=$|[-_\s])/gi, '$1*')
    .replace(/[-_\s]+/g, '-')
}

function classifyTier(device: TransferProjectDevice, degree: number): number {
  const explicit = fold(device.tier)
  const tierOf = (value: string): number | null => {
    if (/出口|边界|防火墙|路由|^(fw|rt|0)$/.test(value)) return 0
    if (/核心|core|spine|^1$/.test(value)) return 1
    if (/汇聚|agg|dist|^2$/.test(value)) return 2
    if (/接入|access|leaf|tor|^3$/.test(value)) return 3
    if (/服务器|存储|server|storage|^4$/.test(value)) return 4
    return null
  }
  const stated = tierOf(explicit)
  if (stated !== null) return stated
  const description = fold(device.role) + ' ' + fold(device.hostname)
  const category = fold(device.category)
  if (/^(router|firewall)$/.test(category) || /出口|边界|fw|rt/.test(description)) return 0
  if (device.form_factor === 'chassis' || /核心|core|spine/.test(description)) return 1
  if (/汇聚|agg|dist/.test(description)) return 2
  if (/接入|access|leaf|tor/.test(description)) return 3
  if (/^(server|storage)$/.test(category) || /服务器|srv|存储/.test(description)) return 4
  return degree >= 4 ? 2 : 3
}

/** Degree and HA features are calculated only from links with BOTH ends in this visible set. */
export function makeTransferDevices(devices: readonly TransferProjectDevice[], links: readonly TransferLink[] = []): TransferDevice[] {
  const ids = new Set(devices.map(device => device.id))
  const degree = new Map<string, number>()
  const peers = new Map<string, Set<string>>()
  for (const link of links) {
    const a = link.src_device_id, b = link.dst_device_id
    if (!ids.has(a) || !ids.has(b) || a === b) continue
    degree.set(a, (degree.get(a) || 0) + 1)
    degree.set(b, (degree.get(b) || 0) + 1)
    if (link.link_usage === 'peer-link' || link.link_usage === 'stack-link') {
      if (!peers.has(a)) peers.set(a, new Set())
      if (!peers.has(b)) peers.set(b, new Set())
      peers.get(a)!.add(b)
      peers.get(b)!.add(a)
    }
  }
  const byId = new Map(devices.map(device => [device.id, device]))
  return devices.map(device => {
    let haSide: TransferHASide = ''
    const group = [device, ...[...(peers.get(device.id) || [])].map(id => byId.get(id)!).filter(Boolean)]
    if (group.length > 1) {
      group.sort((a, b) => {
        const ai = trailingNumber(a.hostname), bi = trailingNumber(b.hostname)
        return (ai !== null && bi !== null ? ai - bi : 0) ||
          compare(normalizePlaneIdentifier(a.hostname), normalizePlaneIdentifier(b.hostname)) || compare(a.id, b.id)
      })
      haSide = group[0].id === device.id ? 'left' : 'right'
    }
    return {
      id: device.id, hostname: device.hostname, x: device.canvas_x, y: device.canvas_y,
      region: device.region || '', room: device.room || '', tier: classifyTier(device, degree.get(device.id) || 0),
      category: device.category || '', formFactor: device.form_factor || '', model: device.model || '', role: device.role || '',
      visibleDegree: degree.get(device.id) || 0, haSide, cabinet: device.cabinet || '', uStart: device.u_start ?? null,
      color: device.canvas_color || '',
    }
  })
}

function tier(device: TransferDevice): number { return device.tier ?? 3 }
function bucketParts(device: TransferDevice, partition: TransferPartition): string[] {
  if (partition === 'global') return []
  if (partition === 'tier_only') return [String(tier(device))]
  if (partition === 'room_only') return [text(device.room)]
  return [text(device.region), text(device.room)]
}
function deviceOrder(a: TransferDevice, b: TransferDevice): number {
  return compare(normalizePlaneIdentifier(a.hostname), normalizePlaneIdentifier(b.hostname)) ||
    compare(text(a.cabinet), text(b.cabinet)) || (a.uStart ?? 0) - (b.uStart ?? 0) || compare(a.id, b.id)
}

export function getTransferBuckets(devices: readonly TransferDevice[], partition: TransferPartition = 'region_room'): TransferBucket[] {
  if (!PARTITIONS.includes(partition)) throw new Error('不支持的布局分区类型')
  const groups = new Map<string, TransferBucket>()
  for (const device of devices) {
    const parts = bucketParts(device, partition)
    const key = JSON.stringify([partition, ...parts])
    let bucket = groups.get(key)
    if (!bucket) {
      bucket = { key, label: partition === 'global' ? '全图' : partition === 'tier_only' ? '层级 ' + parts[0] : parts.map(part => part || '未指定').join(' / '), devices: [], deviceIds: [], count: 0 }
      groups.set(key, bucket)
    }
    bucket.devices.push(device)
  }
  return [...groups.values()].sort((a, b) => compare(a.key, b.key)).map(bucket => {
    bucket.devices.sort(deviceOrder)
    bucket.deviceIds = bucket.devices.map(device => device.id)
    bucket.count = bucket.devices.length
    return bucket
  })
}

interface Row { y: number; minY: number; devices: TransferDevice[] }
function visualRows(devices: readonly TransferDevice[]): Row[] {
  const ordered = [...devices].sort((a, b) => a.y - b.y || a.x - b.x || deviceOrder(a, b))
  const rows: Row[] = []
  for (const device of ordered) {
    let row = rows[rows.length - 1]
    // A row's complete vertical spread is <=28px; chained points cannot drift into another row.
    if (!row || device.y - row.minY > 28) {
      row = { y: device.y, minY: device.y, devices: [] }
      rows.push(row)
    }
    row.devices.push(device)
    row.y = row.devices.reduce((sum, item) => sum + item.y, 0) / row.devices.length
  }
  for (const row of rows) row.devices.sort((a, b) => a.x - b.x || deviceOrder(a, b))
  return rows
}
function visualOrder(devices: readonly TransferDevice[]): TransferDevice[] { return visualRows(devices).flatMap(row => row.devices) }
function trailingNumber(hostname: string): number | null {
  const match = normalizePlaneIdentifier(hostname).match(/(\d+)\D*$/)
  if (!match) return null
  const result = Number(match[1])
  return Number.isSafeInteger(result) ? result : null
}
function numberIndex(device: TransferDevice): number | null {
  return device.numberIndex !== undefined ? device.numberIndex : trailingNumber(device.hostname)
}
function featureRanks(devices: readonly TransferDevice[]): Map<string, number> {
  return new Map([...devices].sort((a, b) => {
    const ai = numberIndex(a), bi = numberIndex(b)
    if (ai !== null && bi !== null) return ai - bi || deviceOrder(a, b)
    if (ai !== null || bi !== null) return ai !== null ? -1 : 1
    return compare(normalizePlaneIdentifier(a.cabinet || ''), normalizePlaneIdentifier(b.cabinet || '')) ||
      (a.uStart ?? 0) - (b.uStart ?? 0) || deviceOrder(a, b)
  }).map((device, index) => [device.id, device.nameRank ?? index]))
}

/** Six design dimensions; same-ID is additionally locked before ANY assignment is solved. */
export function transferMatchCost(source: TransferDevice, target: TransferDevice, sourceRank = 0, targetRank = 0): number {
  if (source.id === target.id) return -10000
  let cost = Math.abs(tier(source) - tier(target)) * 200
  cost += fold(source.category) === fold(target.category) ? 0 : 80
  cost += fold(source.formFactor) === fold(target.formFactor) ? 0 : 40
  cost += fold(source.model) === fold(target.model) ? 0 : 35
  cost += normalizePlaneIdentifier(source.role || '') === normalizePlaneIdentifier(target.role || '') ? 0 : 25
  cost += Math.min(25, Math.abs((source.visibleDegree || 0) - (target.visibleDegree || 0)) * 5)
  cost += (source.haSide || '') === (target.haSide || '') ? 0 : 25
  const si = numberIndex(source), ti = numberIndex(target)
  cost += si !== null && ti !== null && si === ti ? 0 : Math.min(40, Math.abs(sourceRank - targetRank) * 15 + (si !== ti ? 1 : 0))
  return Math.min(1000, cost)
}

/** Rectangular deterministic Hungarian; row index -> unique column index. O(min(n,m)^2*max(n,m)). */
export function deterministicHungarian(costs: readonly (readonly number[])[]): number[] {
  const n = costs.length
  if (!n) return []
  const m = costs[0].length
  if (!m || n > m || costs.some(row => row.length !== m || row.some(value => !Number.isFinite(value)))) {
    throw new Error('匈牙利代价矩阵必须有限、矩形且行数不大于列数')
  }
  const u = new Array<number>(n + 1).fill(0), v = new Array<number>(m + 1).fill(0)
  const p = new Array<number>(m + 1).fill(0), way = new Array<number>(m + 1).fill(0)
  for (let i = 1; i <= n; i++) {
    p[0] = i
    let j0 = 0
    const min = new Array<number>(m + 1).fill(Infinity), used = new Array<boolean>(m + 1).fill(false)
    do {
      used[j0] = true
      const i0 = p[j0]
      let delta = Infinity, j1 = 0
      for (let j = 1; j <= m; j++) if (!used[j]) {
        const reduced = costs[i0 - 1][j - 1] - u[i0] - v[j]
        if (reduced < min[j]) { min[j] = reduced; way[j] = j0 }
        if (min[j] < delta) { delta = min[j]; j1 = j }
      }
      for (let j = 0; j <= m; j++) {
        if (used[j]) { u[p[j]] += delta; v[j] -= delta }
        else min[j] -= delta
      }
      j0 = j1
    } while (p[j0] !== 0)
    do {
      const j1 = way[j0]
      p[j0] = p[j1]
      j0 = j1
    } while (j0 !== 0)
  }
  const result = new Array<number>(n).fill(-1)
  for (let j = 1; j <= m; j++) if (p[j]) result[p[j] - 1] = j - 1
  return result
}

function validateDevices(devices: readonly TransferDevice[], side: string): void {
  if (!Array.isArray(devices) || devices.length > LAYOUT_TEMPLATE_MAX_SLOTS) throw new Error(side + '设备数量超限')
  const ids = new Set<string>()
  for (const device of devices) {
    if (!device || typeof device !== 'object' || typeof device.id !== 'string' || !device.id || ids.has(device.id)) throw new Error(side + '设备ID为空或重复')
    ids.add(device.id)
    if (typeof device.hostname !== 'string') throw new Error(side + '设备名类型无效')
    for (const coordinate of [device.x, device.y]) if (!validNumber(coordinate, -MAX_COORDINATE, MAX_COORDINATE)) throw new Error(side + '坐标必须为有限数值且不超过安全范围')
    if (device.tier !== undefined && (!Number.isInteger(device.tier) || device.tier < 0 || device.tier > 4)) throw new Error(side + '网络层级无效')
    if (device.visibleDegree !== undefined && (!Number.isInteger(device.visibleDegree) || device.visibleDegree < 0 || device.visibleDegree > 100000)) throw new Error(side + '拓扑度数无效')
    if (device.haSide !== undefined && !['', 'left', 'right'].includes(device.haSide)) throw new Error(side + 'HA侧无效')
    for (const value of [device.width, device.height]) if (value !== undefined && !validNumber(value, 1, 10000)) throw new Error(side + '节点尺寸无效')
    if (device.numberIndex !== undefined && device.numberIndex !== null && (!Number.isSafeInteger(device.numberIndex) || device.numberIndex < 0)) throw new Error(side + '自然编号无效')
    if (device.nameRank !== undefined && (!Number.isInteger(device.nameRank) || device.nameRank < 0 || device.nameRank >= LAYOUT_TEMPLATE_MAX_SLOTS)) throw new Error(side + '自然排名无效')
    if (device.uStart !== undefined && device.uStart !== null && !validNumber(device.uStart, 0, 10000)) throw new Error(side + '机柜U位无效')
    for (const key of ['region', 'room', 'category', 'formFactor', 'model', 'role', 'cabinet', 'color'] as const) {
      if (device[key] !== undefined && (typeof device[key] !== 'string' || device[key]!.length > 512)) throw new Error(side + '设备特征类型或长度无效')
    }
  }
}

function pairBuckets(source: TransferBucket[], target: TransferBucket[], partition: TransferPartition, mapping: TransferOptions['bucketMapping']): TransferBucketPair[] {
  const sourceByKey = new Map(source.map(bucket => [bucket.key, bucket]))
  const targetByKey = new Map(target.map(bucket => [bucket.key, bucket]))
  const pairs = new Map<string, TransferBucketPair>(), used = new Set<string>()
  const put = (a: TransferBucket | undefined, b: TransferBucket, method: TransferBucketPair['method'], confidence: number): void => {
    if (a) used.add(a.key)
    pairs.set(b.key, { sourceKey: a?.key ?? null, targetKey: b.key, sourceLabel: a?.label ?? '', targetLabel: b.label, sourceCount: a?.count ?? 0, targetCount: b.count, method, confidence })
  }
  for (const [targetKey, sourceKey] of Object.entries(mapping || {}).sort(([a], [b]) => compare(a, b))) {
    const b = targetByKey.get(targetKey), a = sourceKey === null ? undefined : sourceByKey.get(sourceKey)
    if (!b || (sourceKey !== null && !a)) throw new Error('人工分区映射引用了未知分区')
    if (a && used.has(a.key)) throw new Error('人工分区映射不能重复占用源分区')
    put(a, b, sourceKey === null ? 'unmatched' : 'manual', sourceKey === null ? 0 : 1)
  }
  for (const b of target) if (!pairs.has(b.key)) {
    const a = sourceByKey.get(b.key)
    if (a && !used.has(a.key)) put(a, b, 'exact', 1)
  }
  const normalizedKey = (bucket: TransferBucket): string => JSON.stringify(bucketParts(bucket.devices[0], partition).map(normalizePlaneIdentifier))
  for (const b of target) if (!pairs.has(b.key)) {
    const candidates = source.filter(a => !used.has(a.key) && normalizedKey(a) === normalizedKey(b))
    const targetCandidates = target.filter(other => !pairs.has(other.key) && normalizedKey(other) === normalizedKey(b))
    if (candidates.length === 1 && targetCandidates.length === 1) put(candidates[0], b, 'normalized', 0.9)
  }
  // Cardinality is a suggestion only when the remaining distributions identify a UNIQUE pairing.
  const remainingSource = source.filter(a => !used.has(a.key)), remainingTarget = target.filter(b => !pairs.has(b.key))
  if (remainingSource.length === remainingTarget.length) for (const b of remainingTarget) {
    const candidates = remainingSource.filter(a => a.count === b.count)
    if (candidates.length === 1 && remainingTarget.filter(other => other.count === b.count).length === 1) put(candidates[0], b, 'cardinality', 0.65)
  }
  for (const b of target) if (!pairs.has(b.key)) put(undefined, b, 'unmatched', 0)
  return target.map(bucket => pairs.get(bucket.key)!)
}

function median(values: number[], fallback: number): number {
  if (!values.length) return fallback
  values.sort((a, b) => a - b)
  const middle = Math.floor(values.length / 2)
  return values.length % 2 ? values[middle] : (values[middle - 1] + values[middle]) / 2
}
interface Occupied { x: number; y: number; width: number; height: number }
function rectangle(device: TransferDevice): Occupied { return { x: device.x, y: device.y, width: device.width ?? 190, height: device.height ?? 90 } }
function overlaps(a: Occupied, b: Occupied): boolean {
  return a.x < b.x + b.width && a.x + a.width > b.x && a.y < b.y + b.height && a.y + a.height > b.y
}
function overflowSlots(bucket: TransferBucket, targets: TransferDevice[], occupied: Occupied[]): { target: TransferDevice; x: number; y: number }[] {
  const rows = visualRows(bucket.devices)
  const last = rows[rows.length - 1]
  if (!last) return []
  const width = Math.max(...bucket.devices.map(device => device.width ?? 190))
  const height = Math.max(...bucket.devices.map(device => device.height ?? 90))
  const columns = Math.max(...rows.map(row => row.devices.length))
  const dx = Math.max(width + 2, median(rows.flatMap(row => row.devices.slice(1).map((device, index) => device.x - row.devices[index].x).filter(gap => gap > 0)), 192))
  const dy = Math.max(height + 16, median(rows.slice(1).map((row, index) => row.y - rows[index].y).filter(gap => gap > 28), 128))
  const startX = Math.min(...bucket.devices.map(device => device.x))
  let index = last.devices.length
  const result: { target: TransferDevice; x: number; y: number }[] = []
  for (const target of [...targets].sort(deviceOrder)) {
    let candidate: Occupied
    do {
      const col = index % columns, row = Math.floor(index / columns)
      candidate = { x: startX + col * dx, y: last.y + row * dy, width: target.width ?? width, height: target.height ?? height }
      index++
    } while (occupied.some(rect => overlaps(candidate, rect)))
    if (!validNumber(candidate.x, -MAX_COORDINATE, MAX_COORDINATE) || !validNumber(candidate.y, -MAX_COORDINATE, MAX_COORDINATE)) throw new Error('顺延槽位坐标超出安全范围')
    occupied.push(candidate)
    result.push({ target, x: candidate.x, y: candidate.y })
  }
  return result
}

export function buildLayoutTransfer(source: readonly TransferDevice[], target: readonly TransferDevice[], options: TransferOptions = {}): TransferPlan {
  validateDevices(source, '源'); validateDevices(target, '目标')
  const partition = options.partition ?? 'region_room', mode = options.mode ?? 'in_place', gap = options.gap ?? 220
  if (!PARTITIONS.includes(partition) || !MODES.includes(mode) || !validNumber(gap, 0, 100000)) throw new Error('布局套用选项无效')
  const sourceBuckets = getTransferBuckets(source, partition), targetBuckets = getTransferBuckets(target, partition)
  if ([...sourceBuckets, ...targetBuckets].some(bucket => bucket.count > LAYOUT_TRANSFER_MAX_BUCKET_SIZE)) throw new Error('单个分区最多支持500台设备，请按机房或层级划分')
  const buckets = pairBuckets(sourceBuckets, targetBuckets, partition, options.bucketMapping)
  const sourceById = new Map(source.map(device => [device.id, device])), targetById = new Map(target.map(device => [device.id, device]))
  const sourceBucketById = new Map(sourceBuckets.flatMap(bucket => bucket.devices.map(device => [device.id, bucket.key] as const)))
  const targetBucketById = new Map(targetBuckets.flatMap(bucket => bucket.devices.map(device => [device.id, bucket.key] as const)))
  const warnings: string[] = [], matches: TransferMatch[] = [], usedSource = new Set<string>(), usedTarget = new Set<string>()
  const excludedTarget = new Set<string>()
  const offset = { x: 0, y: 0 }
  if (source.length && mode !== 'in_place') {
    if (mode === 'offset_right') offset.x = Math.max(...source.map(device => device.x + (device.width ?? 190))) - Math.min(...source.map(device => device.x)) + gap
    else offset.y = Math.max(...source.map(device => device.y + (device.height ?? 90))) - Math.min(...source.map(device => device.y)) + gap
  }
  const add = (a: TransferDevice, b: TransferDevice, kind: TransferMatch['kind'], cost: number, confidence: number): void => {
    if (usedSource.has(a.id) || usedTarget.has(b.id)) throw new Error('设备映射不能重复占用源槽位或目标设备')
    usedSource.add(a.id); usedTarget.add(b.id)
    const sameId = kind === 'same_id'
    const match: TransferMatch = { sourceId: a.id, targetId: b.id, x: a.x + (sameId ? 0 : offset.x), y: a.y + (sameId ? 0 : offset.y),
      bucketKey: targetBucketById.get(b.id)!, targetBucketKey: targetBucketById.get(b.id)!, sourceBucketKey: sourceBucketById.get(a.id)!,
      cost, confidence, kind, overflow: false }
    if (options.copyColors !== false) match.color = a.color || ''
    matches.push(match)
  }
  // Same-ID locking happens globally, before partition pairing or manual reassignment.
  for (const b of [...target].sort(deviceOrder)) {
    const a = sourceById.get(b.id)
    if (!a) continue
    if (own(options.nodeMapping || {}, b.id) && options.nodeMapping![b.id] !== a.id) throw new Error('共用同ID设备已锁定，不能人工改绑或排除')
    add(a, b, 'same_id', -10000, 1)
  }
  if (mode !== 'in_place' && matches.length) warnings.push('共用同ID设备保留自身源槽位，不随并排布局偏移')
  for (const [targetId, sourceId] of Object.entries(options.nodeMapping || {}).sort(([a], [b]) => compare(a, b))) {
    const b = targetById.get(targetId), a = sourceId === null ? undefined : sourceById.get(sourceId)
    if (!b || (sourceId !== null && !a)) throw new Error('人工设备映射引用了未知设备')
    if (sourceId === null) { excludedTarget.add(targetId); continue }
    if (usedTarget.has(targetId) && targetId === sourceId) continue
    add(a!, b, 'manual', transferMatchCost(a!, b), 1)
  }
  const occupied = source.map(rectangle)
  for (const pair of buckets) {
    if (pair.sourceKey === null) { warnings.push('分区“' + pair.targetLabel + '”尚未匹配，请人工指定源分区'); continue }
    const aBucket = sourceBuckets.find(bucket => bucket.key === pair.sourceKey)!
    const bBucket = targetBuckets.find(bucket => bucket.key === pair.targetKey)!
    const a = visualOrder(aBucket.devices.filter(device => !usedSource.has(device.id)))
    const b = bBucket.devices.filter(device => !usedTarget.has(device.id) && !excludedTarget.has(device.id)).sort(deviceOrder)
    const ar = featureRanks(aBucket.devices), br = featureRanks(bBucket.devices)
    const cost = (s: TransferDevice, t: TransferDevice): number => transferMatchCost(s, t, ar.get(s.id), br.get(t.id))
    if (a.length && b.length) {
      if (a.length <= b.length) {
        deterministicHungarian(a.map(s => b.map(t => cost(s, t)))).forEach((j, i) => add(a[i], b[j], 'matched', cost(a[i], b[j]), pair.confidence * (1 - cost(a[i], b[j]) / 1000)))
      } else {
        deterministicHungarian(b.map(t => a.map(s => cost(s, t)))).forEach((j, i) => add(a[j], b[i], 'matched', cost(a[j], b[i]), pair.confidence * (1 - cost(a[j], b[i]) / 1000)))
      }
    }
    const extra = b.filter(device => !usedTarget.has(device.id))
    for (const slot of overflowSlots(aBucket, extra, occupied)) {
      usedTarget.add(slot.target.id)
      matches.push({ sourceId: null, targetId: slot.target.id, x: slot.x + offset.x, y: slot.y + offset.y, bucketKey: pair.targetKey, targetBucketKey: pair.targetKey,
        sourceBucketKey: pair.sourceKey, cost: 1000, confidence: 0.4, kind: 'overflow', overflow: true })
    }
    if (extra.length) warnings.push('分区“' + pair.targetLabel + '”有' + extra.length + '台设备顺延补位')
    const empty = aBucket.devices.filter(device => !usedSource.has(device.id)).length
    if (empty) warnings.push('源分区“' + pair.sourceLabel + '”保留' + empty + '个空槽位')
    if (pair.method === 'cardinality') warnings.push('分区“' + pair.targetLabel + '”仅依据设备数量建议配对，请核对')
  }
  for (const match of matches) if (!validNumber(match.x, -MAX_COORDINATE, MAX_COORDINATE) || !validNumber(match.y, -MAX_COORDINATE, MAX_COORDINATE)) throw new Error('套用后坐标超出安全范围')
  return { matches: matches.sort((a, b) => compare(a.targetId, b.targetId)), buckets, sourceBuckets, targetBuckets, warnings: [...new Set(warnings)], offset,
    emptySourceIds: source.filter(device => !usedSource.has(device.id)).map(device => device.id).sort(compare),
    unmatchedTargetIds: target.filter(device => !usedTarget.has(device.id)).map(device => device.id).sort(compare) }
}

export interface LayoutTemplatePrefs {
  nodeStyle?: 'compact' | 'card'
  labelFields?: Partial<Record<'hostname' | 'model' | 'location' | 'ports' | 'mgmt_ip' | 'role' | 'tier' | 'status' | 'tags', boolean>>
  frameGroupMode?: 'room' | 'region' | 'region_room' | 'room_only' | 'tier'
  showRoomFrames?: boolean
  showDomainFrames?: boolean
  edgeRouting?: {
    routerMode?: 'direct' | 'orth' | 'manhattan' | 'elk_orth'
    connectorMode?: 'normal' | 'rounded' | 'jumpover'
    avoidThirdPartyRooms?: boolean
    corridorTrackSeparation?: boolean
    crossRoomTrunkBundling?: boolean
    trunkMinLinkCount?: number
  }
}
export interface LayoutTemplateSlot {
  slotId: string
  x: number
  y: number
  region: string
  room: string
  tier: number
  category: string
  formFactor: string
  model: string
  role: string
  visibleDegree: number
  haSide: TransferHASide
  cabinet: string
  uStart: number | null
  numberIndex: number | null
  nameRank: number
  color: string
  width?: number
  height?: number
}
export interface LayoutTransferTemplate {
  format: 'lingtopo-layout'
  version: 1
  name: string
  partition: TransferPartition
  slots: LayoutTemplateSlot[]
  prefs?: LayoutTemplatePrefs
  viewport?: { tx: number; ty: number; zoom: number }
}
export interface CreateLayoutTemplateOptions {
  name?: string
  partition?: TransferPartition
  prefs?: unknown
  viewport?: unknown
}

function validNumber(value: unknown, min: number, max: number): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= min && value <= max
}
function isRecord(value: unknown): value is Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  const prototype = Object.getPrototypeOf(value)
  return prototype === Object.prototype || prototype === null
}
function record(value: unknown, allowed: readonly string[], label: string): Record<string, unknown> {
  if (!isRecord(value)) throw new Error(label + '必须为对象')
  if (Object.keys(value).some(key => !allowed.includes(key))) throw new Error(label + '含不允许的字段')
  return value
}
function safeFeature(value: string): string {
  return text(value)
    .replace(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi, '[redacted]')
    .replace(/(?:[0-9]{1,3}\.){3}[0-9]{1,3}/g, '[redacted]')
    .replace(/(?:[0-9a-f]{0,4}:){2,}[0-9a-f:.]{0,}/gi, '[redacted]')
    .replace(/[\u0000-\u001f\u007f]/g, '')
    .slice(0, 256)
}
function stringFeature(value: unknown, label: string): string {
  if (typeof value !== 'string' || value.length > 256 || value !== safeFeature(value)) throw new Error(label + '必须为脱敏的短文本')
  return value
}
const LABEL_KEYS = ['hostname', 'model', 'location', 'ports', 'mgmt_ip', 'role', 'tier', 'status', 'tags'] as const
const ROUTING_KEYS = ['routerMode', 'connectorMode', 'avoidThirdPartyRooms', 'corridorTrackSeparation', 'crossRoomTrunkBundling', 'trunkMinLinkCount'] as const
const PREF_KEYS = ['nodeStyle', 'labelFields', 'frameGroupMode', 'showRoomFrames', 'showDomainFrames', 'edgeRouting'] as const
function parsePrefs(value: unknown): LayoutTemplatePrefs {
  const input = record(value, PREF_KEYS, '模板偏好'), output: Record<string, unknown> = {}
  for (const [key, field] of Object.entries(input)) {
    if (key === 'nodeStyle') { if (field !== 'compact' && field !== 'card') throw new Error('模板节点样式无效') }
    else if (key === 'frameGroupMode') { if (!['room', 'region', 'region_room', 'room_only', 'tier'].includes(field as string)) throw new Error('模板分组样式无效') }
    else if (key === 'labelFields') {
      const labels = record(field, LABEL_KEYS, '模板标签字段')
      if (Object.values(labels).some(item => typeof item !== 'boolean')) throw new Error('模板标签字段必须为布尔值')
      output[key] = { ...labels }; continue
    } else if (key === 'edgeRouting') {
      const routing = record(field, ROUTING_KEYS, '模板路由设置')
      for (const [name, item] of Object.entries(routing)) {
        if (name === 'routerMode') { if (!['direct', 'orth', 'manhattan', 'elk_orth'].includes(item as string)) throw new Error('模板路由类型无效') }
        else if (name === 'connectorMode') { if (!['normal', 'rounded', 'jumpover'].includes(item as string)) throw new Error('模板转角类型无效') }
        else if (name === 'trunkMinLinkCount') { if (!Number.isInteger(item) || !validNumber(item, 2, 50)) throw new Error('模板干线阈值无效') }
        else if (typeof item !== 'boolean') throw new Error('模板路由开关必须为布尔值')
      }
      output[key] = { ...routing }; continue
    } else if (typeof field !== 'boolean') throw new Error('模板显示开关必须为布尔值')
    output[key] = field
  }
  return output as LayoutTemplatePrefs
}
function parseViewport(value: unknown): { tx: number; ty: number; zoom: number } {
  const input = record(value, ['tx', 'ty', 'zoom'], '模板视口')
  if (!validNumber(input.tx, -MAX_COORDINATE, MAX_COORDINATE) || !validNumber(input.ty, -MAX_COORDINATE, MAX_COORDINATE) || !validNumber(input.zoom, 0.02, 10)) throw new Error('模板视口数值无效')
  return { tx: input.tx, ty: input.ty, zoom: input.zoom }
}
const SLOT_KEYS = ['slotId', 'x', 'y', 'region', 'room', 'tier', 'category', 'formFactor', 'model', 'role', 'visibleDegree', 'haSide', 'cabinet', 'uStart', 'numberIndex', 'nameRank', 'color', 'width', 'height'] as const
function validateTemplate(value: unknown): LayoutTransferTemplate {
  const input = record(value, ['format', 'version', 'name', 'partition', 'slots', 'prefs', 'viewport'], '布局模板')
  if (input.format !== 'lingtopo-layout' || input.version !== 1 || !PARTITIONS.includes(input.partition as TransferPartition)) throw new Error('不支持的布局模板格式或版本')
  const name = stringFeature(input.name, '模板名称')
  if (!Array.isArray(input.slots) || input.slots.length > LAYOUT_TEMPLATE_MAX_SLOTS) throw new Error('模板槽位数量超限或类型无效')
  const ids = new Set<string>()
  const slots = input.slots.map((raw, index): LayoutTemplateSlot => {
    const slot = record(raw, SLOT_KEYS, '模板槽位')
    if (typeof slot.slotId !== 'string' || !/^slot-[1-9][0-9]{0,3}$/.test(slot.slotId) || ids.has(slot.slotId)) throw new Error('模板槽位ID无效或重复')
    ids.add(slot.slotId)
    for (const key of SLOT_KEYS.filter(key => !['width', 'height'].includes(key))) if (!own(slot, key)) throw new Error('模板槽位缺少字段：' + key)
    const result: LayoutTemplateSlot = { slotId: slot.slotId, x: slot.x as number, y: slot.y as number, tier: slot.tier as number,
      region: stringFeature(slot.region, '区域'), room: stringFeature(slot.room, '机房'), category: stringFeature(slot.category, '分类'), formFactor: stringFeature(slot.formFactor, '形态'),
      model: stringFeature(slot.model, '型号'), role: stringFeature(slot.role, '角色'), visibleDegree: slot.visibleDegree as number, haSide: slot.haSide as TransferHASide,
      cabinet: stringFeature(slot.cabinet, '机柜'), uStart: slot.uStart as number | null, numberIndex: slot.numberIndex as number | null,
      nameRank: slot.nameRank as number, color: stringFeature(slot.color, '颜色') }
    if (own(slot, 'width')) result.width = slot.width as number
    if (own(slot, 'height')) result.height = slot.height as number
    // Required numeric/null fields are checked here instead of silently coercing JSON strings or booleans.
    if (typeof result.tier !== 'number' || typeof result.visibleDegree !== 'number' || typeof result.nameRank !== 'number' ||
      (result.numberIndex !== null && typeof result.numberIndex !== 'number') || (result.uStart !== null && typeof result.uStart !== 'number') || typeof result.haSide !== 'string') throw new Error('模板槽位特征类型无效：' + index)
    validateDevices([{ ...result, id: result.slotId, hostname: '' }], '模板')
    if (result.color && !/^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(result.color)) throw new Error('模板颜色必须为十六进制色值')
    return result
  })
  const result: LayoutTransferTemplate = { format: 'lingtopo-layout', version: 1, name, partition: input.partition as TransferPartition, slots }
  if (own(input, 'prefs')) result.prefs = parsePrefs(input.prefs)
  if (own(input, 'viewport')) result.viewport = parseViewport(input.viewport)
  return result
}

/** Export is a whitelist, not object-spread serialization of project/snapshot data. */
export function createLayoutTransferTemplate(source: readonly TransferDevice[], options: CreateLayoutTemplateOptions = {}): LayoutTransferTemplate {
  validateDevices(source, '源')
  const partition = options.partition ?? 'region_room'
  const buckets = getTransferBuckets(source, partition)
  let index = 0
  const slots = buckets.flatMap(bucket => {
    const ranks = featureRanks(bucket.devices)
    return visualOrder(bucket.devices).map((device): LayoutTemplateSlot => {
      const slot: LayoutTemplateSlot = { slotId: 'slot-' + (++index), x: device.x, y: device.y, region: safeFeature(device.region || ''), room: safeFeature(device.room || ''),
        tier: tier(device), category: safeFeature(device.category || ''), formFactor: safeFeature(device.formFactor || ''), model: safeFeature(device.model || ''),
        role: safeFeature(normalizePlaneIdentifier(device.role || '')), visibleDegree: device.visibleDegree || 0, haSide: device.haSide || '',
        cabinet: safeFeature(device.cabinet || ''), uStart: device.uStart ?? null, numberIndex: numberIndex(device), nameRank: ranks.get(device.id)!,
        color: /^#(?:[0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(device.color || '') ? device.color! : '' }
      if (device.width !== undefined) slot.width = device.width
      if (device.height !== undefined) slot.height = device.height
      return slot
    })
  })
  const result: LayoutTransferTemplate = { format: 'lingtopo-layout', version: 1, name: safeFeature(options.name || '布局模板'), partition, slots }
  if (isRecord(options.prefs)) {
    const selected: Record<string, unknown> = {}
    for (const key of PREF_KEYS) if (own(options.prefs, key)) selected[key] = options.prefs[key]
    if (isRecord(selected.labelFields)) selected.labelFields = Object.fromEntries(Object.entries(selected.labelFields).filter(([key]) => LABEL_KEYS.includes(key as typeof LABEL_KEYS[number])))
    if (isRecord(selected.edgeRouting)) selected.edgeRouting = Object.fromEntries(Object.entries(selected.edgeRouting).filter(([key]) => ROUTING_KEYS.includes(key as typeof ROUTING_KEYS[number])))
    result.prefs = parsePrefs(selected)
  }
  if (options.viewport !== undefined && options.viewport !== null) result.viewport = parseViewport(options.viewport)
  return validateTemplate(result)
}
function utf8Size(value: string): number {
  let bytes = 0
  for (const char of value) { const point = char.codePointAt(0)!; bytes += point <= 0x7f ? 1 : point <= 0x7ff ? 2 : point <= 0xffff ? 3 : 4 }
  return bytes
}
export function serializeLayoutTransferTemplate(template: LayoutTransferTemplate): string {
  const result = JSON.stringify(validateTemplate(template), null, 2)
  if (utf8Size(result) > LAYOUT_TEMPLATE_MAX_BYTES) throw new Error('布局模板超过2MB上限')
  return result
}
export function parseLayoutTransferTemplate(value: string): LayoutTransferTemplate {
  if (typeof value !== 'string' || value.length > LAYOUT_TEMPLATE_MAX_BYTES || utf8Size(value) > LAYOUT_TEMPLATE_MAX_BYTES) throw new Error('布局模板超过2MB上限或类型无效')
  let parsed: unknown
  try { parsed = JSON.parse(value) } catch { throw new Error('布局模板不是有效JSON') }
  return validateTemplate(parsed)
}
export function templateTransferDevices(template: LayoutTransferTemplate): TransferDevice[] {
  return validateTemplate(template).slots.map(slot => ({ id: slot.slotId, hostname: '', x: slot.x, y: slot.y, region: slot.region, room: slot.room,
    tier: slot.tier, category: slot.category, formFactor: slot.formFactor, model: slot.model, role: slot.role, visibleDegree: slot.visibleDegree,
    haSide: slot.haSide, cabinet: slot.cabinet, uStart: slot.uStart, color: slot.color, width: slot.width, height: slot.height,
    numberIndex: slot.numberIndex, nameRank: slot.nameRank }))
}
