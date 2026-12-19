import type {
  FiberTypeDict,
  LinkColorCondition,
  LinkColorRule,
  LinkColorRulesConfig,
  LinkMediaClass,
  LinkUsageType,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

export const LINK_USAGE_OPTIONS: { label: string; value: LinkUsageType }[] = [
  { label: '常规业务互联 (normal)', value: 'normal' },
  { label: 'peer-link (M-LAG核心链路)', value: 'peer-link' },
  { label: 'dad (双主检测心跳线)', value: 'dad' },
  { label: 'stack-link (交换机堆叠线)', value: 'stack-link' },
  { label: '带外管理网连线 (mgmt)', value: 'mgmt' },
  { label: 'Console 串口线 (console)', value: 'console' }
]

export const LINK_MEDIA_CLASS_OPTIONS: { label: string; value: LinkMediaClass }[] = [
  { label: '单模光纤', value: 'sm_fiber' },
  { label: '多模光纤', value: 'mm_fiber' },
  { label: '单芯光纤', value: 'single_core' },
  { label: '多芯光纤', value: 'multi_core' },
  { label: '电缆', value: 'copper_cable' },
  { label: '未分类', value: 'unknown' }
]

export const LINK_CROSS_ROOM_OPTIONS: { label: string; value: 'yes' | 'no' | 'unknown' }[] = [
  { label: '是（跨机房）', value: 'yes' },
  { label: '否（同机房）', value: 'no' },
  { label: '待定', value: 'unknown' }
]

export const LINK_UNTAGGED_TAG = '__untagged__'

export const LINK_COLOR_PRESETS = [
  '#16a34a', '#2563eb', '#f59e0b', '#ef4444', '#9333ea', '#0d9488',
  '#db2777', '#ea580c', '#64748b', '#0891b2', '#65a30d', '#7c3aed'
]

export const DEFAULT_LINK_COLOR_RULES_CONFIG: LinkColorRulesConfig = {
  schema_version: 1,
  rules: [],
  legend: { only_matched: true }
}

/** Defensive view over persisted settings; old projects have no link_color_rules at all. */
export function normalizeLinkColorRulesConfig(raw: unknown): LinkColorRulesConfig {
  const obj = raw && typeof raw === 'object' ? raw as Record<string, unknown> : null
  if (!obj || !Array.isArray(obj.rules)) return { ...DEFAULT_LINK_COLOR_RULES_CONFIG, rules: [], legend: { only_matched: true } }
  const rules = (obj.rules as unknown[]).filter((rule): rule is LinkColorRule => {
    const r = rule as Partial<LinkColorRule> | null
    return !!r && typeof r.id === 'string' && typeof r.name === 'string' && typeof r.color === 'string' && Array.isArray(r.conditions)
  }).map((rule) => ({
    ...rule,
    enabled: rule.enabled !== false,
    legend_label: typeof rule.legend_label === 'string' ? rule.legend_label : '',
    conditions: rule.conditions
  }))
  const legend = obj.legend && typeof obj.legend === 'object' ? obj.legend as Record<string, unknown> : {}
  return { schema_version: 1, rules, legend: { only_matched: legend.only_matched !== false } }
}

export interface LinkColorEvalContext {
  deviceTagsById: ReadonlyMap<string, readonly string[]>
  fiberTypesByName: ReadonlyMap<string, Pick<FiberTypeDict, 'fiber_mode' | 'fiber_cores'>>
}

export function makeLinkColorEvalContext(
  devices: readonly Pick<ProjectDevice, 'id' | 'tags'>[],
  fiberTypes: readonly Pick<FiberTypeDict, 'name' | 'fiber_mode' | 'fiber_cores'>[]
): LinkColorEvalContext {
  const deviceTagsById = new Map<string, readonly string[]>()
  for (const device of devices) deviceTagsById.set(device.id, device.tags || [])
  const fiberTypesByName = new Map<string, Pick<FiberTypeDict, 'fiber_mode' | 'fiber_cores'>>()
  for (const ft of fiberTypes) fiberTypesByName.set(ft.name, ft)
  return { deviceTagsById, fiberTypesByName }
}

function tagKey(value: string): string {
  return (value || '').trim().toLowerCase()
}

function linkLabels(link: Pick<ProjectLink, 'tags'>): Set<string> {
  const out = new Set<string>()
  for (const tag of link.tags || []) {
    const key = tagKey(tag)
    if (key) out.add(key)
  }
  return out
}

/**
 * Derive the (possibly multi-valued) media class set from fiber_type.
 * A single-mode single-core fiber is both sm_fiber and single_core; core count and
 * optical mode are independent dimensions. Dictionary hit wins; names are a fallback
 * because legacy imports use free text such as 网线 / 单模单芯光纤.
 */
export function linkMediaClasses(
  fiberType: string,
  ctx: Pick<LinkColorEvalContext, 'fiberTypesByName'>,
  cache?: Map<string, LinkMediaClass[]>
): LinkMediaClass[] {
  const name = (fiberType || '').trim()
  const cached = cache?.get(name)
  if (cached) return cached
  const labels = new Set<LinkMediaClass>()
  if (!name) {
    const only: LinkMediaClass[] = ['unknown']
    cache?.set(name, only)
    return only
  }
  const dict = ctx.fiberTypesByName.get(name)
  if (dict) {
    const mode = (dict.fiber_mode || '').trim().toUpperCase()
    if (mode === 'SM') labels.add('sm_fiber')
    else if (mode === 'MM') labels.add('mm_fiber')
    else if (['COPPER', 'DAC', 'AOC', 'STACK', 'CONSOLE'].includes(mode)) labels.add('copper_cable')
    const cores = Number(dict.fiber_cores) || 0
    if (cores === 1) labels.add('single_core')
    else if (cores > 1) labels.add('multi_core')
  }
  if (labels.size === 0) {
    const lower = name.toLowerCase()
    if (/单模/.test(name)) labels.add('sm_fiber')
    if (/多模/.test(name)) labels.add('mm_fiber')
    if (/单芯|单纤|bidi/.test(lower)) labels.add('single_core')
    const coreMatch = name.match(/([0-9]+)\s*芯/)
    if (coreMatch) {
      if (Number(coreMatch[1]) === 1) labels.add('single_core')
      else labels.add('multi_core')
    }
    if (/双芯|多芯|并行/.test(name)) labels.add('multi_core')
    if (/网线|电缆|铜缆|铜线|堆叠|串口|console|cat\s*[0-9]|cat[0-9]|dac|aoc|cu[0-9]|高速线/.test(lower)) labels.add('copper_cable')
  }
  const out: LinkMediaClass[] = ['sm_fiber', 'mm_fiber', 'single_core', 'multi_core', 'copper_cable']
    .filter((value) => labels.has(value as LinkMediaClass)) as LinkMediaClass[]
  const result: LinkMediaClass[] = out.length ? out : ['unknown']
  cache?.set(name, result)
  return result
}

export function linkCrossRoomClass(spaceType: string | undefined): 'yes' | 'no' | 'unknown' {
  if (spaceType === 'cross_room') return 'yes'
  if (spaceType === 'unknown' || !spaceType) return 'unknown'
  return 'no'
}

function deviceMatchesTags(deviceTags: readonly string[] | undefined, wanted: readonly string[], mode: 'any' | 'all'): boolean {
  const have = new Set((deviceTags || []).map(tagKey).filter(Boolean))
  const wantedKeys = [...new Set(wanted.map(tagKey).filter(Boolean))]
  if (wantedKeys.length === 0) return false
  if (mode === 'all') return wantedKeys.every((tag) => have.has(tag))
  return wantedKeys.some((tag) => have.has(tag))
}

export function linkColorConditionMatches(
  condition: LinkColorCondition,
  link: Pick<ProjectLink, 'src_device_id' | 'dst_device_id' | 'link_usage' | 'space_type' | 'src_port_rate' | 'fiber_type' | 'tags'>,
  ctx: LinkColorEvalContext,
  classes?: LinkMediaClass[]
): boolean {
  switch (condition.type) {
    case 'link_tag': {
      const have = linkLabels(link)
      const rawWanted = [...new Set(condition.tags.map(tagKey).filter(Boolean))]
      const wantsUntagged = rawWanted.includes(LINK_UNTAGGED_TAG)
      const wanted = rawWanted.filter((tag) => tag !== LINK_UNTAGGED_TAG)
      if (!rawWanted.length) return false
      if (condition.mode === 'all') {
        if (wantsUntagged && have.size > 0) return false
        return wanted.every((tag) => have.has(tag))
      }
      if (condition.mode === 'none') {
        if (wantsUntagged && have.size === 0) return false
        return wanted.every((tag) => !have.has(tag))
      }
      return (wantsUntagged && have.size === 0) || wanted.some((tag) => have.has(tag))
    }
    case 'link_usage':
      return condition.values.includes(link.link_usage)
    case 'cross_room':
      return linkCrossRoomClass(link.space_type) === condition.value
    case 'bandwidth': {
      const rate = (link.src_port_rate || '').trim().toUpperCase()
      return condition.values.some((value) => value.trim().toUpperCase() === rate)
    }
    case 'link_type': {
      const actual = classes || linkMediaClasses(link.fiber_type, ctx)
      return actual.some((value) => condition.values.includes(value))
    }
    case 'device_tag': {
      const src = deviceMatchesTags(ctx.deviceTagsById.get(link.src_device_id), condition.tags, condition.tag_mode || 'any')
      const dst = deviceMatchesTags(ctx.deviceTagsById.get(link.dst_device_id), condition.tags, condition.tag_mode || 'any')
      return (condition.endpoint || 'any') === 'both' ? src && dst : src || dst
    }
    case 'device': {
      const set = new Set(condition.device_ids)
      const src = set.has(link.src_device_id)
      const dst = set.has(link.dst_device_id)
      return (condition.endpoint || 'any') === 'both' ? src && dst : src || dst
    }
    default:
      return false
  }
}

export function linkMatchesColorRule(
  rule: LinkColorRule,
  link: Pick<ProjectLink, 'src_device_id' | 'dst_device_id' | 'link_usage' | 'space_type' | 'src_port_rate' | 'fiber_type' | 'tags'>,
  ctx: LinkColorEvalContext,
  classes?: LinkMediaClass[]
): boolean {
  if (!rule.enabled || !rule.conditions.length) return false
  return rule.conditions.every((condition) => linkColorConditionMatches(condition, link, ctx, classes))
}

/** First enabled, fully-matched rule in array order wins. Absent = default color. */
export function resolveEffectiveLinkRules(
  links: readonly ProjectLink[],
  config: LinkColorRulesConfig,
  ctx: LinkColorEvalContext
): Map<string, LinkColorRule> {
  const out = new Map<string, LinkColorRule>()
  if (!config.rules.length) return out
  const mediaCache = new Map<string, LinkMediaClass[]>()
  for (const link of links) {
    const classes = linkMediaClasses(link.fiber_type, ctx, mediaCache)
    for (const rule of config.rules) {
      if (linkMatchesColorRule(rule, link, ctx, classes)) {
        out.set(link.id, rule)
        break
      }
    }
  }
  return out
}

export interface LinkLegendItem {
  key: string
  label: string
  color: string
  ruleIds: string[]
}

/**
 * Legend items follow rule priority. Rules with the same label + color merge; a rule
 * without a legend label still colors links but never appears in the legend.
 */
export function buildLinkLegend(
  rules: readonly LinkColorRule[],
  effectiveByLinkId: ReadonlyMap<string, LinkColorRule>,
  visibleLinkIds: ReadonlySet<string>,
  onlyMatched: boolean
): LinkLegendItem[] {
  const matchedRuleIds = new Set<string>()
  for (const id of visibleLinkIds) {
    const rule = effectiveByLinkId.get(id)
    if (rule) matchedRuleIds.add(rule.id)
  }
  const out: LinkLegendItem[] = []
  const seen = new Map<string, LinkLegendItem>()
  for (const rule of rules) {
    if (!rule.enabled) continue
    const label = (rule.legend_label || '').trim()
    if (!label) continue
    if (onlyMatched && !matchedRuleIds.has(rule.id)) continue
    const color = (rule.color || '').toLowerCase()
    const key = label.toLowerCase() + '|' + color
    const existing = seen.get(key)
    if (existing) {
      existing.ruleIds.push(rule.id)
      continue
    }
    const item: LinkLegendItem = { key, label, color, ruleIds: [rule.id] }
    seen.set(key, item)
    out.push(item)
  }
  return out
}

export function describeLinkColorCondition(condition: LinkColorCondition, labelOfMedia?: (value: LinkMediaClass) => string): string {
  switch (condition.type) {
    case 'link_tag':
      return condition.mode === 'all' ? '链路标签同时包含 ' + condition.tags.join(' + ') : condition.mode === 'none' ? '链路标签不包含 ' + condition.tags.join(' / ') : '链路标签包含任一 ' + condition.tags.join(' / ')
    case 'link_usage':
      return '链路用途 ∈ {' + condition.values.join(', ') + '}'
    case 'cross_room':
      return '是否跨机房 = ' + (condition.value === 'yes' ? '是' : condition.value === 'no' ? '否' : '待定')
    case 'bandwidth':
      return '链路带宽 ∈ {' + condition.values.join(', ') + '}'
    case 'link_type':
      return '链路类型 ∈ {' + condition.values.map((v) => labelOfMedia ? labelOfMedia(v) : v).join(', ') + '}'
    case 'device_tag':
      return '设备标签' + (condition.tag_mode === 'all' ? '同时包含 ' : '包含任一 ') + condition.tags.join(' / ') + (condition.endpoint === 'both' ? '（链路两端都命中）' : '（链路任一端命中）')
    case 'device':
      return '指定设备 ' + condition.device_ids.length + ' 台' + (condition.endpoint === 'both' ? '（仅设备之间互联）' : '（任一端命中）')
    default:
      return ''
  }
}
