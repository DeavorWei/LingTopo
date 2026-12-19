import { describe, expect, it } from 'vitest'
import {
  DEFAULT_LINK_COLOR_RULES_CONFIG,
  LINK_COLOR_PRESETS,
  buildLinkLegend,
  describeLinkColorCondition,
  linkColorConditionMatches,
  linkMatchesColorRule,
  normalizeLinkColorRulesConfig,
  resolveEffectiveLinkRules,
} from '@/utils/link_color'
import { injectLinkLegendIntoSVG, legendPaletteForTheme, planLinkLegendExport } from '@/utils/link_legend_export'
import type { LinkColorCondition, LinkColorRule, LinkColorRulesConfig, ProjectLink } from '@/types/models'

function link(overrides: Partial<ProjectLink> = {}): ProjectLink {
  return { id: 'l1', tags: [], ...overrides } as unknown as ProjectLink
}

function condition(overrides: Partial<LinkColorCondition> = {}): LinkColorCondition {
  return { type: 'link_tag', mode: 'any', tags: ['核心'], ...overrides }
}

function rule(overrides: Partial<LinkColorRule> = {}): LinkColorRule {
  return {
    id: 'r1', name: '规则', enabled: true, color: '#16a34a', legend_label: '',
    conditions: [condition()], ...overrides
  }
}

describe('link color defaults', () => {
  it('ships an empty tag-only default config and hex color presets', () => {
    expect(DEFAULT_LINK_COLOR_RULES_CONFIG).toEqual({ schema_version: 1, rules: [], legend: { only_matched: true } })
    expect(LINK_COLOR_PRESETS.length).toBeGreaterThan(0)
    for (const color of LINK_COLOR_PRESETS) expect(color).toMatch(/^#[0-9a-f]{6}$/)
  })
})

describe('link tag condition matching', () => {
  const tagged = link({ tags: ['核心', 'WAN'] })

  it('any (OR) matches when at least one selected tag is present', () => {
    expect(linkColorConditionMatches(condition({ mode: 'any', tags: ['核心'] }), tagged)).toBe(true)
    expect(linkColorConditionMatches(condition({ mode: 'any', tags: ['备份'] }), tagged)).toBe(false)
    expect(linkColorConditionMatches(condition({ mode: 'any', tags: ['备份', 'wan'] }), tagged)).toBe(true)
  })

  it('all (AND) requires every selected tag', () => {
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['核心', 'wan'] }), tagged)).toBe(true)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['核心', '备份'] }), tagged)).toBe(false)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['核心'] }), tagged)).toBe(true)
  })

  it('compares tags trimmed and case-insensitively on both sides', () => {
    expect(linkColorConditionMatches(condition({ tags: [' 核心 ', 'WAN'] }), link({ tags: [' 核心 ', 'wan'] }))).toBe(true)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['CORE', ' wan '] }), link({ tags: ['core', 'WAN'] }))).toBe(true)
    expect(linkColorConditionMatches(condition({ tags: ['CORE'] }), link({ tags: ['core'] }))).toBe(true)
    // Duplicate wanted tags collapse case-insensitively.
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['CORE', 'core'] }), link({ tags: ['core'] }))).toBe(true)
  })

  it('never matches an empty or missing wanted list', () => {
    expect(linkColorConditionMatches(condition({ tags: [] }), tagged)).toBe(false)
    expect(linkColorConditionMatches(condition({ tags: ['', '   '] }), tagged)).toBe(false)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: [] }), link({ tags: [] }))).toBe(false)
    expect(linkColorConditionMatches(condition({ tags: ['核心'] }), link({ tags: [] }))).toBe(false)
    expect(linkColorConditionMatches(condition({ tags: ['核心'] }), link({ tags: undefined }))).toBe(false)
  })

  it('ignores the removed __untagged__ sentinel and never matches by it alone', () => {
    expect(linkColorConditionMatches(condition({ tags: ['__untagged__'] }), link({ tags: [] }))).toBe(false)
    expect(linkColorConditionMatches(condition({ tags: ['__untagged__'] }), link({ tags: ['核心'] }))).toBe(false)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['__untagged__'] }), link({ tags: [] }))).toBe(false)
    expect(linkColorConditionMatches(condition({ mode: 'all', tags: ['__untagged__', '核心'] }), link({ tags: ['核心'] }))).toBe(true)
    expect(linkColorConditionMatches(condition({ tags: ['__untagged__', '核心'] }), link({ tags: ['核心'] }))).toBe(true)
  })

  it('rejects removed condition types and modes at runtime', () => {
    const legacy = [
      { type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'any' },
      { type: 'device', device_ids: ['d1'], endpoint: 'any' },
      { type: 'link_usage', values: ['mgmt'] },
      { type: 'cross_room', value: 'yes' },
      { type: 'bandwidth', values: ['10G'] },
      { type: 'link_type', values: ['single_core'] },
    ] as unknown as LinkColorCondition[]
    for (const legacyCondition of legacy) {
      expect(linkColorConditionMatches(legacyCondition, link({ tags: ['核心'] }))).toBe(false)
    }
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'none', tags: ['核心'] } as unknown as LinkColorCondition, tagged)).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_tag', tags: ['核心'] } as unknown as LinkColorCondition, tagged)).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'any', tags: null } as unknown as LinkColorCondition, tagged)).toBe(false)
    expect(linkColorConditionMatches(null as unknown as LinkColorCondition, tagged)).toBe(false)
  })
})

describe('describeLinkColorCondition', () => {
  it('summarizes any and all tag conditions in Chinese', () => {
    expect(describeLinkColorCondition(condition({ mode: 'any', tags: ['核心', 'WAN'] }))).toBe('链路标签包含任一：核心 / WAN')
    expect(describeLinkColorCondition(condition({ mode: 'all', tags: ['核心', 'WAN'] }))).toBe('链路标签同时包含：核心 + WAN')
    expect(describeLinkColorCondition(condition({ mode: 'any', tags: [' 核心 ', ''] }))).toBe('链路标签包含任一：核心')
    expect(describeLinkColorCondition(condition({ tags: [] }))).toBe('')
    expect(describeLinkColorCondition({ type: 'link_usage', values: ['mgmt'] } as unknown as LinkColorCondition)).toBe('')
  })
})

describe('linkMatchesColorRule', () => {
  it('requires an enabled rule with matching tag conditions', () => {
    expect(linkMatchesColorRule(rule(), link({ tags: ['核心'] }))).toBe(true)
    expect(linkMatchesColorRule(rule(), link({ tags: ['备份'] }))).toBe(false)
    expect(linkMatchesColorRule(rule({ enabled: false }), link({ tags: ['核心'] }))).toBe(false)
    expect(linkMatchesColorRule(rule({ conditions: [] }), link({ tags: ['核心'] }))).toBe(false)
  })

  it('does not match a legacy multi-condition rule that references a removed condition type', () => {
    const legacy = rule({ conditions: [condition(), { type: 'link_usage', values: ['normal'] } as unknown as LinkColorCondition] })
    expect(linkMatchesColorRule(legacy, link({ tags: ['核心'] }))).toBe(false)
  })
})

describe('rule priority and effective colors', () => {
  const links = [
    link({ id: 'both', tags: ['核心', 'mgmt'] }),
    link({ id: 'mgmt-only', tags: ['MGMT'] }),
    link({ id: 'core-only', tags: ['核心'] }),
    link({ id: 'plain', tags: [] }),
  ]
  const config: LinkColorRulesConfig = {
    schema_version: 1,
    rules: [
      rule({ id: 'off', enabled: false, color: '#000000', legend_label: '已停用', conditions: [condition({ tags: ['核心'] })] }),
      rule({ id: 'mgmt', color: '#16a34a', legend_label: 'MGMT', conditions: [condition({ tags: ['mgmt'] })] }),
      rule({ id: 'core', color: '#2563eb', legend_label: '核心', conditions: [condition({ tags: ['核心'] })] }),
    ],
    legend: { only_matched: true }
  }

  it('evaluates top-down and returns the first enabled full match', () => {
    const result = resolveEffectiveLinkRules(links, config)
    expect(result.get('both')?.id).toBe('mgmt')
    expect(result.get('mgmt-only')?.id).toBe('mgmt')
    expect(result.get('core-only')?.id).toBe('core')
    expect(result.has('plain')).toBe(false)
  })

  it('never lets a disabled rule block a later rule', () => {
    const disabledFirst: LinkColorRulesConfig = {
      schema_version: 1, legend: { only_matched: true },
      rules: [
        rule({ id: 'off-core', enabled: false, color: '#000000', conditions: [condition({ tags: ['核心'] })] }),
        rule({ id: 'on-core', color: '#2563eb', conditions: [condition({ tags: ['核心'] })] }),
      ],
    }
    const result = resolveEffectiveLinkRules([link({ id: 'l', tags: ['核心'] })], disabledFirst)
    expect(result.get('l')?.id).toBe('on-core')
    expect(resolveEffectiveLinkRules([link({ id: 'l', tags: ['核心'] })], { schema_version: 1, legend: { only_matched: true }, rules: [rule({ enabled: false })] }).size).toBe(0)
  })

  it('ANDs tags within one rule and ORs tags when the mode is any', () => {
    const rules: LinkColorRulesConfig = {
      schema_version: 1, legend: { only_matched: true },
      rules: [
        rule({ id: 'all-core-backup', color: '#f59e0b', conditions: [condition({ mode: 'all', tags: ['核心', '备份'] })] }),
        rule({ id: 'any-core-or-backup', color: '#2563eb', conditions: [condition({ mode: 'any', tags: ['核心', '备份'] })] }),
      ],
    }
    const list = [
      link({ id: 'both', tags: ['核心', '备份'] }),
      link({ id: 'core', tags: ['核心'] }),
      link({ id: 'backup', tags: ['备份'] }),
      link({ id: 'plain', tags: [] }),
    ]
    const result = resolveEffectiveLinkRules(list, rules)
    expect(result.get('both')?.id).toBe('all-core-backup')
    expect(result.get('core')?.id).toBe('any-core-or-backup')
    expect(result.get('backup')?.id).toBe('any-core-or-backup')
    expect(result.has('plain')).toBe(false)
  })

  it('returns an empty map when no rules are configured', () => {
    expect(resolveEffectiveLinkRules(links, DEFAULT_LINK_COLOR_RULES_CONFIG).size).toBe(0)
  })
})

describe('legend builder', () => {
  const rules: LinkColorRule[] = [
    rule({ id: 'a', color: '#16a34a', legend_label: 'MGMT', conditions: [condition({ tags: ['mgmt'] })] }),
    rule({ id: 'b', color: '#2563eb', legend_label: '核心', conditions: [condition({ tags: ['核心'] })] }),
    rule({ id: 'c', color: '#f59e0b', legend_label: '未命中', conditions: [condition({ tags: ['dad'] })] }),
    rule({ id: 'd', color: '#16a34a', legend_label: 'MGMT', conditions: [condition({ tags: ['mgmt', 'oob'] })] }),
    rule({ id: 'e', color: '#ef4444', legend_label: '', conditions: [condition({ tags: ['mgmt'] })] }),
    rule({ id: 'f', enabled: false, color: '#000000', legend_label: '已停用', conditions: [condition({ tags: ['核心'] })] }),
  ]
  const effective: ReadonlyMap<string, LinkColorRule> = new Map([['l1', rules[0]], ['l2', rules[1]], ['l3', rules[3]]])
  const visible = new Set(['l1', 'l2', 'l3'])

  it('only shows matched, enabled, named legends and merges equal label+color', () => {
    const items = buildLinkLegend(rules, effective, visible, true)
    expect(items.map((i) => i.label)).toEqual(['MGMT', '核心'])
    expect(items[0].ruleIds).toEqual(['a', 'd'])
    expect(items[0].color).toBe('#16a34a')
    expect(items[1].ruleIds).toEqual(['b'])
  })

  it('shows every enabled named rule when only_matched is off', () => {
    const items = buildLinkLegend(rules, effective, visible, false)
    expect(items.map((i) => i.label)).toEqual(['MGMT', '核心', '未命中'])
  })

  it('limits matched entries to the visible link set', () => {
    const items = buildLinkLegend(rules, effective, new Set(['l1']), true)
    expect(items.map((i) => i.label)).toEqual(['MGMT'])
  })
})

describe('legend export layout', () => {
  const palette = legendPaletteForTheme({ isDark: false, textPrimary: '#0f172a', textSecondary: '#475569' })
  const items = [
    { key: 'mgmt|#16a34a', label: 'MGMT', color: '#16a34a', ruleIds: ['a'] },
    { key: 'x|#f59e0b', label: 'A&B <x>', color: '#f59e0b', ruleIds: ['b'] },
  ]

  it('returns null without items', () => {
    expect(planLinkLegendExport({ x: 0, y: 0, width: 400, height: 300 }, [], palette)).toBeNull()
  })

  it('reserves a right-side column in the viewBox and writes top-right inline SVG', () => {
    const plan = planLinkLegendExport({ x: 0, y: 0, width: 400, height: 300 }, items, palette)!
    expect(plan.viewBox.width).toBeGreaterThan(400)
    expect(plan.viewBox.height).toBe(300)
    expect(plan.legendBox.x).toBeGreaterThan(400)
    expect(plan.legendBox.y).toBe(8)
    expect(plan.legendBox.x + plan.legendBox.width).toBeLessThanOrEqual(plan.viewBox.width)
    expect(plan.markup).toContain('data-lt-link-legend="1"')
    expect(plan.markup).toContain('链路图例')
    expect(plan.markup).toContain('#16a34a')
    expect(plan.markup).toContain('A&amp;B &lt;x&gt;')
    expect(plan.markup).not.toContain('<script')
    expect(plan.markup).not.toContain('foreignObject')
  })

  it('wraps more than twelve items into another column', () => {
    const many = Array.from({ length: 13 }, (_, i) => ({ key: 'k' + i, label: '项' + i, color: '#2563eb', ruleIds: ['r' + i] }))
    const plan = planLinkLegendExport({ x: 0, y: 0, width: 400, height: 100 }, many, palette)!
    expect((plan.markup.match(/data-lt-legend-item=/g) || []).length).toBe(13)
    expect(plan.legendBox.height).toBe(12 * 22 + 22 + 24)
    expect(plan.viewBox.height).toBeGreaterThan(100)
  })

  it('injects one legend group into an exported svg and replaces an old one on repeat', () => {
    const plan = planLinkLegendExport({ x: 0, y: 0, width: 400, height: 300 }, items, palette)!
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
    injectLinkLegendIntoSVG(svg, plan)
    injectLinkLegendIntoSVG(svg, plan)
    expect(svg.querySelectorAll('[data-lt-link-legend="1"]').length).toBe(1)
    expect(svg.querySelector('[data-lt-link-legend="1"]')?.textContent).toContain('MGMT')
    injectLinkLegendIntoSVG(svg, null)
    expect(svg.querySelectorAll('[data-lt-link-legend="1"]').length).toBe(1)
  })
})

describe('normalizeLinkColorRulesConfig', () => {
  it('defaults old projects to an empty rule set with only_matched enabled', () => {
    expect(normalizeLinkColorRulesConfig(undefined)).toEqual({ schema_version: 1, rules: [], legend: { only_matched: true } })
    expect(normalizeLinkColorRulesConfig(null)).toEqual({ schema_version: 1, rules: [], legend: { only_matched: true } })
    expect(normalizeLinkColorRulesConfig({})).toEqual({ schema_version: 1, rules: [], legend: { only_matched: true } })
    expect(normalizeLinkColorRulesConfig({ rules: 'bad' })).toEqual({ schema_version: 1, rules: [], legend: { only_matched: true } })
    expect(normalizeLinkColorRulesConfig({ rules: [], legend: { only_matched: false } }).legend.only_matched).toBe(false)
    expect(normalizeLinkColorRulesConfig({ rules: [], legend: {} }).legend.only_matched).toBe(true)
  })

  it('keeps tag-only any/all rules, trims and dedupes tags, and defaults a missing mode to any', () => {
    const normalized = normalizeLinkColorRulesConfig({
      schema_version: 9,
      legend: { only_matched: false },
      rules: [
        { id: ' any-rule ', name: ' 核心链路 ', enabled: true, color: '#16A34A', legend_label: ' 核心 ', conditions: [{ type: 'link_tag', mode: 'any', tags: [' 核心 ', '核心', 'WAN'] }] },
        { id: 'all-rule', name: '全标签', enabled: false, color: '#2563eb', legend_label: '', conditions: [{ type: 'link_tag', mode: 'all', tags: ['核心', '备份'] }] },
        { id: 'default-mode', name: '缺省模式', enabled: true, color: '#f59e0b', legend_label: '默认', conditions: [{ type: 'link_tag', tags: ['核心'] }] },
      ],
    })
    expect(normalized.schema_version).toBe(1)
    expect(normalized.legend.only_matched).toBe(false)
    expect(normalized.rules).toEqual([
      { id: 'any-rule', name: '核心链路', enabled: true, color: '#16a34a', legend_label: '核心', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心', 'WAN'] }] },
      { id: 'all-rule', name: '全标签', enabled: false, color: '#2563eb', legend_label: '', conditions: [{ type: 'link_tag', mode: 'all', tags: ['核心', '备份'] }] },
      { id: 'default-mode', name: '缺省模式', enabled: true, color: '#f59e0b', legend_label: '默认', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] },
    ])
    expect(normalizeLinkColorRulesConfig(normalized)).toEqual(normalized)
  })

  it('drops legacy rules for removed condition types, multiple conditions, mode none and zero conditions', () => {
    const legacyConditions: Array<Record<string, unknown>> = [
      { type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'any' },
      { type: 'device', device_ids: ['d1'], endpoint: 'any' },
      { type: 'link_usage', values: ['mgmt'] },
      { type: 'cross_room', value: 'yes' },
      { type: 'bandwidth', values: ['10G'] },
      { type: 'link_type', values: ['single_core'] },
    ]
    const rules = [
      ...legacyConditions.map((cond, i) => ({ id: 'legacy-' + i, name: 'legacy ' + i, enabled: true, color: '#16a34a', legend_label: '旧', conditions: [cond] })),
      { id: 'mixed', name: 'mixed', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }, { type: 'link_usage', values: ['mgmt'] }] },
      { id: 'multi-tag', name: 'multi tag', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }, { type: 'link_tag', mode: 'all', tags: ['备份'] }] },
      { id: 'none', name: 'none', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'none', tags: ['核心'] }] },
      { id: 'empty', name: 'empty', enabled: true, color: '#16a34a', legend_label: '', conditions: [] },
      { id: 'keep', name: 'keep', enabled: true, color: '#2563eb', legend_label: '保留', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] },
      { id: 'keep-all', name: 'keep all', enabled: true, color: '#f59e0b', legend_label: '保留全部', conditions: [{ type: 'link_tag', mode: 'all', tags: ['核心', '备份'] }] },
    ]
    const normalized = normalizeLinkColorRulesConfig({ schema_version: 1, rules, legend: { only_matched: true } })
    expect(normalized.rules.map((r) => r.id)).toEqual(['keep', 'keep-all'])
  })

  it('drops rules whose tag list is reserved, empty, overlong or malformed', () => {
    const tooManyTags = Array.from({ length: 51 }, (_, i) => 't' + i)
    const rules = [
      { id: 'sentinel-only', name: '哨兵', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['__untagged__'] }] },
      { id: 'sentinel-mixed', name: '哨兵混合', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['__untagged__', '核心'] }] },
      { id: 'sentinel-case', name: '哨兵大写', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: [' __UNTAGGED__ '] }] },
      { id: 'blank', name: '空标签', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'all', tags: ['  ', ''] }] },
      { id: 'not-array', name: '非数组', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: '核心' }] },
      { id: 'long-tag', name: '超长标签', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['x'.repeat(65)] }] },
      { id: 'control-tag', name: '控制字符', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: ['a\nb'] }] },
      { id: 'too-many', name: '过多标签', enabled: true, color: '#16a34a', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: tooManyTags }] },
      { id: 'keep', name: '保留', enabled: true, color: '#2563eb', legend_label: '', conditions: [{ type: 'link_tag', mode: 'any', tags: [' 核心 ', '', '核心'] }] },
    ]
    const normalized = normalizeLinkColorRulesConfig({ schema_version: 1, rules, legend: { only_matched: true } })
    expect(normalized.rules.map((r) => r.id)).toEqual(['keep'])
    expect(normalized.rules[0].conditions[0].tags).toEqual(['核心'])
  })

  it('drops malformed rules and invalid ids/names/colors/legends instead of crashing evaluation', () => {
    const base = { name: '规则', enabled: true, color: '#16a34a', legend_label: '', conditions: [condition()] }
    const normalized = normalizeLinkColorRulesConfig({
      schema_version: 1,
      rules: [
        null,
        'not-a-rule',
        { ...base, id: 'bad id!' },
        { ...base, id: 'ok-1', name: '   ' },
        { ...base, id: 'ok-2', name: 'x'.repeat(61) },
        { ...base, id: 'ok-3', color: 'green' },
        { ...base, id: 'ok-4', color: '#12345' },
        { ...base, id: 'ok-5', legend_label: '图'.repeat(33) },
        { ...base, id: 'ok-6', legend_label: '换\n行' },
        { ...base, id: 'ok-7', enabled: false },
        { ...base, id: 'ok-7', name: 'duplicate id' },
        { ...base, id: 'ok-8', enabled: true, name: '唯一有效' },
      ],
    })
    expect(normalized.rules.map((r) => r.id)).toEqual(['ok-7', 'ok-8'])
    expect(normalized.rules[0].enabled).toBe(false)
    expect(normalized.rules[1].name).toBe('唯一有效')
  })

  it('treats a missing enabled flag as disabled, matching the backend read sanitizer', () => {
    const normalized = normalizeLinkColorRulesConfig({
      rules: [{ id: 'no-enabled', name: '未写启用', color: '#16a34a', legend_label: '', conditions: [condition()] }],
    })
    expect(normalized.rules).toHaveLength(1)
    expect(normalized.rules[0].enabled).toBe(false)
  })
})
