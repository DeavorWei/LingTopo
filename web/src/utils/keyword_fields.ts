/** Searchable raw fields shared by selectors, local text matching and request types. */
export const keywordFieldOptions = {
  devices: [
    { value: 'all', label: '全部可搜索字段' },
    { value: 'hostname', label: '主机名' },
    { value: 'mgmt_ip', label: '管理 IP' },
    { value: 'model', label: '型号' },
    { value: 'serial_no', label: '序列号' },
    { value: 'region', label: '区域' },
    { value: 'room', label: '机房' },
    { value: 'cabinet', label: '机柜' },
    { value: 'role', label: '角色' },
    { value: 'tier', label: '网络层级' },
    { value: 'tags', label: '标签' }
  ],
  links: [
    { value: 'all', label: '全部可搜索字段' },
    { value: 'src_hostname', label: '源端设备名' },
    { value: 'dst_hostname', label: '目标端设备名' },
    { value: 'src_port_name', label: '源端端口名' },
    { value: 'dst_port_name', label: '目标端端口名' },
    { value: 'src_room', label: '源端机房' },
    { value: 'dst_room', label: '目标端机房' },
    { value: 'src_optic_type', label: '源端光模块' },
    { value: 'dst_optic_type', label: '目标端光模块' },
    { value: 'link_usage', label: '链路用途' },
    { value: 'link_group', label: '逻辑组' }
  ],
  ports: [
    { value: 'all', label: '全部可搜索字段' },
    { value: 'hostname', label: '本端设备名' },
    { value: 'device_model', label: '设备型号' },
    { value: 'room', label: '本端机房' },
    { value: 'port_name', label: '本端端口名' },
    { value: 'port_rate', label: '本端速率' },
    { value: 'connector', label: '本端连接器' },
    { value: 'peer_hostname', label: '对端设备名' },
    { value: 'peer_port_name', label: '对端端口名' }
  ],
  oob: [
    { value: 'all', label: '全部可搜索字段' },
    { value: 'hostname', label: '主机名' },
    { value: 'mgmt_ip', label: '管理 IP' },
    { value: 'room', label: '机房' }
  ]
} as const

export type KeywordScope = keyof typeof keywordFieldOptions
export type KeywordFieldFor<S extends KeywordScope> = typeof keywordFieldOptions[S][number]['value']
export type KeywordField = KeywordFieldFor<KeywordScope>
export type DeviceKeywordField = KeywordFieldFor<'devices'>
export type LinkKeywordField = KeywordFieldFor<'links'>
export type PortKeywordField = KeywordFieldFor<'ports'>
export type OOBKeywordField = KeywordFieldFor<'oob'>

const allPlaceholders: Record<KeywordScope, string> = {
  devices: '搜索主机名 / IP / 型号 / 标签 / SN (Ctrl+F)...',
  links: '搜索设备 / 端口 / 机房 / 光模块 / 逻辑组...',
  ports: '服务端检索：主机 / 端口 / 型号 / 速率 / 对端...',
  oob: '搜索设备主机名 / 管理 IP / 机房...'
}
export function keywordPlaceholder(scope: KeywordScope, field: KeywordField, regex: boolean): string {
  if (regex && field === 'all') return '输入正则表达式，如 ^SW- 或 业务网|管理网'
  if (field === 'all') return allPlaceholders[scope]
  const label = keywordFieldOptions[scope].find((option) => option.value === field)?.label || '所选字段'
  return regex ? '匹配' + label + '的正则表达式，如 B$' : '搜索' + label + '...'
}

// Ports are deliberately excluded: their legacy all/peer candidates are resolved by the server.
type LocalKeywordScope = Exclude<KeywordScope, 'ports'>
type RawKeywordRow = Partial<Record<Exclude<KeywordField, 'all' | 'tags'>, string | null>> & { tags?: string[] | null }
export function keywordTextValues(scope: LocalKeywordScope, row: RawKeywordRow, field: KeywordField): string[] {
  const fields = keywordFieldOptions[scope].filter((option) => option.value !== 'all'
    && (field === 'all' || field === option.value))
  return fields.flatMap(({ value }) => {
    if (value === 'all') return []
    if (value === 'tags') return row.tags || []
    const raw = row[value]
    return raw ? [raw] : []
  })
}
export function matchesKeywordText(scope: LocalKeywordScope, row: RawKeywordRow, keyword: string, field: KeywordField): boolean {
  const normalized = keyword.trim().toLowerCase()
  return !normalized || keywordTextValues(scope, row, field).some((value) => value.toLowerCase().includes(normalized))
}
