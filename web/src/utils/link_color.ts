import type {
  LinkColorCondition,
  LinkColorRule,
  LinkColorRulesConfig,
  ProjectLink
} from '@/types/models'

export const LINK_COLOR_PRESETS = [
  '#16a34a', '#2563eb', '#f59e0b', '#ef4444', '#9333ea', '#0d9488',
  '#db2777', '#ea580c', '#64748b', '#0891b2', '#65a30d', '#7c3aed'
]

export const DEFAULT_LINK_COLOR_RULES_CONFIG: LinkColorRulesConfig = {
  schema_version: 1,
  rules: [],
  legend: { only_matched: true }
}

/** Reserved canvas-filter placeholder; never a real link tag and never a color condition tag. */
const RESERVED_UNTAGGED_TAG = '__untagged__'
const MAX_RULES = 200
const MAX_CONDITION_TAGS = 50
const MAX_TAG_RUNES = 64
const MAX_RULE_NAME_RUNES = 60
const MAX_LEGEND_RUNES = 32
const RULE_ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/
const HEX_COLOR_PATTERN = /^#[0-9a-fA-F]{6}$/
const CONTROL_CHAR_PATTERN = /\p{Cc}/u

function tagKey(value: unknown): string {
  return typeof value === 'string' ? value.trim().toLowerCase() : ''
}

function isReservedUntaggedTag(key: string): boolean {
  return key === RESERVED_UNTAGGED_TAG
}

function runeLength(value: string): number {
  return Array.from(value).length
}

/**
 * Mirrors the backend read sanitizer: a reserved sentinel, control characters, overlong
 * tags or more than MAX_CONDITION_TAGS tags invalidate the whole rule instead of being
 * partially ignored. Empty entries are skipped and duplicates collapse case-insensitively.
 */
function normalizeConditionTags(raw: unknown): string[] | null {
  if (!Array.isArray(raw)) return null
  const out: string[] = []
  const seen = new Set<string>()
  for (const item of raw) {
    if (typeof item !== 'string') return null
    if (CONTROL_CHAR_PATTERN.test(item)) return null
    const tag = item.trim()
    if (!tag) continue
    if (runeLength(tag) > MAX_TAG_RUNES) return null
    const key = tag.toLowerCase()
    if (isReservedUntaggedTag(key)) return null
    if (seen.has(key)) continue
    seen.add(key)
    out.push(tag)
  }
  if (out.length > MAX_CONDITION_TAGS) return null
  return out
}

/**
 * The tag-only model has exactly one condition per rule: a link_tag condition whose
 * mode combines the selected tags with OR (any) or AND (all). Anything else is legacy
 * persisted data and is dropped during normalization.
 */
function normalizeTagCondition(raw: unknown): LinkColorCondition | null {
  if (!raw || typeof raw !== 'object') return null
  const cond = raw as Record<string, unknown>
  const type = typeof cond.type === 'string' ? cond.type.trim() : ''
  if (type !== 'link_tag') return null
  const rawMode = typeof cond.mode === 'string' ? cond.mode.trim() : ''
  const mode = rawMode === '' ? 'any' : rawMode
  if (mode !== 'any' && mode !== 'all') return null
  const tags = normalizeConditionTags(cond.tags)
  if (!tags || !tags.length) return null
  return { type: 'link_tag', mode, tags }
}

function normalizeRule(raw: unknown, seenIds: Set<string>): LinkColorRule | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  if (!Array.isArray(r.conditions) || r.conditions.length !== 1) return null
  const condition = normalizeTagCondition(r.conditions[0])
  if (!condition) return null
  const id = typeof r.id === 'string' ? r.id.trim() : ''
  if (!RULE_ID_PATTERN.test(id) || seenIds.has(id)) return null
  const name = typeof r.name === 'string' ? r.name.trim() : ''
  if (!name || runeLength(name) > MAX_RULE_NAME_RUNES) return null
  const color = typeof r.color === 'string' ? r.color.trim().toLowerCase() : ''
  if (!HEX_COLOR_PATTERN.test(color)) return null
  const legendLabel = typeof r.legend_label === 'string' ? r.legend_label.trim() : ''
  if (runeLength(legendLabel) > MAX_LEGEND_RUNES || CONTROL_CHAR_PATTERN.test(legendLabel)) return null
  seenIds.add(id)
  return {
    id,
    name,
    // Go stores enabled as a plain bool; a missing/false value means the rule is off.
    enabled: r.enabled === true,
    color,
    legend_label: legendLabel,
    conditions: [condition]
  }
}

/**
 * Defensive view over persisted settings; old projects have no link_color_rules at all
 * and older ones may still contain conditions for removed attributes. Only rules that
 * are already tag-only survive; the rest are dropped instead of crashing evaluation.
 */
export function normalizeLinkColorRulesConfig(raw: unknown): LinkColorRulesConfig {
  const obj = raw && typeof raw === 'object' ? raw as Record<string, unknown> : null
  const legendRaw = obj?.legend && typeof obj.legend === 'object' ? obj.legend as Record<string, unknown> : null
  const legend = { only_matched: legendRaw?.only_matched !== false }
  if (!obj || !Array.isArray(obj.rules)) return { schema_version: 1, rules: [], legend }
  const rules: LinkColorRule[] = []
  const seenIds = new Set<string>()
  for (const rawRule of obj.rules) {
    if (rules.length >= MAX_RULES) break
    const rule = normalizeRule(rawRule, seenIds)
    if (rule) rules.push(rule)
  }
  return { schema_version: 1, rules, legend }
}

/** Case-insensitive, trimmed comparison. Empty wanted list or removed condition/mode never matches. */
export function linkColorConditionMatches(condition: LinkColorCondition, link: Pick<ProjectLink, 'tags'>): boolean {
  const cond = condition as unknown as Record<string, unknown> | null | undefined
  if (!cond || typeof cond !== 'object' || cond.type !== 'link_tag') return false
  const mode = cond.mode
  if (mode !== 'any' && mode !== 'all') return false
  if (!Array.isArray(cond.tags)) return false
  const wanted: string[] = []
  const seen = new Set<string>()
  for (const raw of cond.tags) {
    const key = tagKey(raw)
    if (!key || isReservedUntaggedTag(key) || seen.has(key)) continue
    seen.add(key)
    wanted.push(key)
  }
  if (!wanted.length) return false
  const have = new Set<string>()
  const linkTags = link && Array.isArray(link.tags) ? link.tags : []
  for (const raw of linkTags) {
    const key = tagKey(raw)
    if (key && !isReservedUntaggedTag(key)) have.add(key)
  }
  return mode === 'all' ? wanted.every((tag) => have.has(tag)) : wanted.some((tag) => have.has(tag))
}

/** A rule matches only when enabled and every one of its conditions matches. */
export function linkMatchesColorRule(rule: LinkColorRule, link: Pick<ProjectLink, 'tags'>): boolean {
  if (!rule || !rule.enabled) return false
  const conditions = Array.isArray(rule.conditions) ? rule.conditions : []
  if (!conditions.length) return false
  return conditions.every((condition) => linkColorConditionMatches(condition, link))
}

/** First enabled, fully-matched rule in array order wins. Absent = default color. */
export function resolveEffectiveLinkRules(
  links: readonly ProjectLink[],
  config: LinkColorRulesConfig
): Map<string, LinkColorRule> {
  const out = new Map<string, LinkColorRule>()
  const rules = config && Array.isArray(config.rules) ? config.rules : []
  if (!rules.length) return out
  for (const link of links) {
    for (const rule of rules) {
      if (linkMatchesColorRule(rule, link)) {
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

/** Short Chinese summary of the single tag condition, used in management/diagnostic UI. */
export function describeLinkColorCondition(condition: LinkColorCondition): string {
  if (!condition || condition.type !== 'link_tag') return ''
  const tags = (Array.isArray(condition.tags) ? condition.tags : [])
    .map((tag) => (typeof tag === 'string' ? tag.trim() : ''))
    .filter((tag) => tag && !isReservedUntaggedTag(tag.toLowerCase()))
  if (!tags.length) return ''
  return condition.mode === 'all'
    ? '链路标签同时包含：' + tags.join(' + ')
    : '链路标签包含任一：' + tags.join(' / ')
}
