import { describe, expect, it } from 'vitest'
import {
  buildLinkLegend,
  linkColorConditionMatches,
  linkCrossRoomClass,
  linkMediaClasses,
  makeLinkColorEvalContext,
  normalizeLinkColorRulesConfig,
  resolveEffectiveLinkRules,
} from '@/utils/link_color'
import { injectLinkLegendIntoSVG, legendPaletteForTheme, planLinkLegendExport } from '@/utils/link_legend_export'
import type { LinkColorCondition, LinkColorRule, LinkColorRulesConfig, ProjectDevice, ProjectLink } from '@/types/models'

function link(overrides: Partial<ProjectLink> = {}): ProjectLink {
  return {
    id: 'l1', src_device_id: 'd1', dst_device_id: 'd2', link_usage: 'normal',
    space_type: 'intra_cabinet', src_port_rate: '10G', fiber_type: '', tags: [], ...overrides
  } as unknown as ProjectLink
}

const fiberTypes = [
  { name: 'LC-LC OS2单模双芯光纤', fiber_mode: 'SM', fiber_cores: 2 },
  { name: 'LC-LC OM4多模双芯光纤', fiber_mode: 'MM', fiber_cores: 2 },
  { name: 'LC-LC OS2单模单芯光纤(BiDi)', fiber_mode: 'SM', fiber_cores: 1 },
  { name: 'SFP+ AOC有源光线缆', fiber_mode: 'AOC', fiber_cores: 0 },
  { name: 'SFP+专用堆叠电缆', fiber_mode: 'Stack', fiber_cores: 0 },
]

function ctx(devices: Partial<ProjectDevice>[] = []) {
  return makeLinkColorEvalContext(devices as ProjectDevice[], fiberTypes)
}

function rule(overrides: Partial<LinkColorRule>): LinkColorRule {
  return {
    id: 'r1', name: '规则', enabled: true, color: '#16a34a', legend_label: '',
    conditions: [{ type: 'link_usage', values: ['mgmt'] }], ...overrides
  }
}

describe('link type classification', () => {
  it('uses the fiber dictionary then keyword fallback, returning multi-label sets', () => {
    const c = ctx()
    expect(linkMediaClasses('网线', c)).toEqual(['copper_cable'])
    expect(linkMediaClasses('单模单芯光纤', c)).toEqual(['sm_fiber', 'single_core'])
    expect(linkMediaClasses('单模双芯光纤', c)).toEqual(['sm_fiber', 'multi_core'])
    expect(linkMediaClasses('QSFP-40G-CU1M 高速电缆', c)).toEqual(['copper_cable'])
    expect(linkMediaClasses('', c)).toEqual(['unknown'])
    expect(linkMediaClasses('LC-LC OS2单模双芯光纤', c)).toEqual(['sm_fiber', 'multi_core'])
    expect(linkMediaClasses('LC-LC OM4多模双芯光纤', c)).toEqual(['mm_fiber', 'multi_core'])
    expect(linkMediaClasses('LC-LC OS2单模单芯光纤(BiDi)', c)).toEqual(['sm_fiber', 'single_core'])
    expect(linkMediaClasses('SFP+ AOC有源光线缆', c)).toEqual(['copper_cable'])
    expect(linkMediaClasses('SFP+专用堆叠电缆', c)).toEqual(['copper_cable'])
  })
})

describe('link color conditions', () => {
  it('maps space types to the three-state cross-room condition', () => {
    expect(linkCrossRoomClass('cross_room')).toBe('yes')
    expect(linkCrossRoomClass('intra_cabinet')).toBe('no')
    expect(linkCrossRoomClass('cross_cabinet')).toBe('no')
    expect(linkCrossRoomClass('unknown')).toBe('unknown')
    expect(linkColorConditionMatches({ type: 'cross_room', value: 'no' }, link({ space_type: 'cross_cabinet' }), ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'cross_room', value: 'no' }, link({ space_type: 'unknown' }), ctx())).toBe(false)
  })

  it('matches link-owned tags with any / all / none', () => {
    const l = link({ tags: ['核心', 'WAN'] })
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'any', tags: ['核心'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'all', tags: ['核心', 'wan'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'all', tags: ['核心', 'missing'] }, l, ctx())).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'none', tags: ['missing'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'none', tags: ['核心'] }, l, ctx())).toBe(false)
  })

  it('treats __untagged__ as 未打标签 for link_tag any / all / none', () => {
    const untagged = link({ tags: [] })
    const tagged = link({ tags: ['核心'] })
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'any', tags: ['__untagged__'] }, untagged, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'any', tags: ['__untagged__'] }, tagged, ctx())).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'any', tags: ['__untagged__', '核心'] }, tagged, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'all', tags: ['__untagged__'] }, untagged, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'all', tags: ['__untagged__'] }, tagged, ctx())).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'none', tags: ['__untagged__'] }, tagged, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_tag', mode: 'none', tags: ['__untagged__'] }, untagged, ctx())).toBe(false)
  })

  it('matches link usage, bandwidth and multi-label link type', () => {
    const l = link({ link_usage: 'mgmt', src_port_rate: '10G', fiber_type: '单模单芯光纤' })
    expect(linkColorConditionMatches({ type: 'link_usage', values: ['mgmt', 'console'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_usage', values: ['normal'] }, l, ctx())).toBe(false)
    expect(linkColorConditionMatches({ type: 'bandwidth', values: ['10g'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'bandwidth', values: ['25G'] }, l, ctx())).toBe(false)
    expect(linkColorConditionMatches({ type: 'link_type', values: ['single_core'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_type', values: ['sm_fiber'] }, l, ctx())).toBe(true)
    expect(linkColorConditionMatches({ type: 'link_type', values: ['multi_core'] }, l, ctx())).toBe(false)
  })

  it('device_tag OR colors every cable of matching devices (either endpoint)', () => {
    const c = ctx([{ id: 'd1', tags: ['MGMT-A'] }, { id: 'd2', tags: ['MGMT-A'] }, { id: 'd3', tags: ['OTHER'] }])
    const cond: LinkColorCondition = { type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'any' }
    expect(linkColorConditionMatches(cond, link({ src_device_id: 'd1', dst_device_id: 'd3' }), c)).toBe(true)
    expect(linkColorConditionMatches(cond, link({ src_device_id: 'd1', dst_device_id: 'd2' }), c)).toBe(true)
    expect(linkColorConditionMatches(cond, link({ src_device_id: 'd2', dst_device_id: 'd3' }), c)).toBe(true)
    expect(linkColorConditionMatches(cond, link({ src_device_id: 'd3', dst_device_id: 'd4' }), c)).toBe(false)
  })

  it('device_tag AND (both endpoints) matches only links among the matched device set', () => {
    const c = ctx([
      { id: 'd1', tags: ['MGMT-A'] }, { id: 'd2', tags: ['MGMT-A'] },
      { id: 'd3', tags: ['MGMT-B'] }, { id: 'd4', tags: [] }
    ])
    const both: LinkColorCondition = { type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'both' }
    expect(linkColorConditionMatches(both, link({ src_device_id: 'd1', dst_device_id: 'd2' }), c)).toBe(true)
    expect(linkColorConditionMatches(both, link({ src_device_id: 'd1', dst_device_id: 'd3' }), c)).toBe(false)
    const anyTagBoth: LinkColorCondition = { type: 'device_tag', tags: ['MGMT-A', 'MGMT-B'], tag_mode: 'any', endpoint: 'both' }
    expect(linkColorConditionMatches(anyTagBoth, link({ src_device_id: 'd1', dst_device_id: 'd3' }), c)).toBe(true)
    const allTagsBoth: LinkColorCondition = { type: 'device_tag', tags: ['MGMT-A', 'MGMT-B'], tag_mode: 'all', endpoint: 'both' }
    expect(linkColorConditionMatches(allTagsBoth, link({ src_device_id: 'd1', dst_device_id: 'd3' }), c)).toBe(false)
  })

  it('supports selecting concrete devices with any/both endpoints', () => {
    const any: LinkColorCondition = { type: 'device', device_ids: ['d1', 'd2'], endpoint: 'any' }
    const both: LinkColorCondition = { type: 'device', device_ids: ['d1', 'd2'], endpoint: 'both' }
    const c = ctx()
    expect(linkColorConditionMatches(any, link({ src_device_id: 'd1', dst_device_id: 'd9' }), c)).toBe(true)
    expect(linkColorConditionMatches(both, link({ src_device_id: 'd1', dst_device_id: 'd2' }), c)).toBe(true)
    expect(linkColorConditionMatches(both, link({ src_device_id: 'd1', dst_device_id: 'd9' }), c)).toBe(false)
  })
})

describe('rule priority and effective colors', () => {
  const devices = [{ id: 'd1', tags: ['MGMT-A'] }, { id: 'd2', tags: [] }, { id: 'd3', tags: [] }]
  const links = [
    link({ id: 'mgmt', link_usage: 'mgmt', tags: ['核心'] }),
    link({ id: 'tagged', link_usage: 'normal', tags: ['核心'] }),
    link({ id: 'plain', link_usage: 'normal' }),
  ]
  const config: LinkColorRulesConfig = {
    schema_version: 1,
    rules: [
      rule({ id: 'off', enabled: false, color: '#000000', conditions: [{ type: 'link_usage', values: ['mgmt'] }] }),
      rule({ id: 'mgmt', color: '#16a34a', legend_label: 'MGMT' }),
      rule({ id: 'tag', color: '#2563eb', legend_label: '核心', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] }),
    ],
    legend: { only_matched: true }
  }

  it('evaluates top-down and returns the first enabled full match', () => {
    const result = resolveEffectiveLinkRules(links, config, ctx(devices))
    expect(result.get('mgmt')?.id).toBe('mgmt')
    expect(result.get('tagged')?.id).toBe('tag')
    expect(result.has('plain')).toBe(false)
  })

  it('ANDs conditions inside one rule and ORs values inside one condition', () => {
    const narrowed: LinkColorRulesConfig = {
      schema_version: 1, legend: { only_matched: true },
      rules: [rule({ id: 'combo', color: '#f59e0b', conditions: [
        { type: 'link_usage', values: ['normal', 'mgmt'] },
        { type: 'bandwidth', values: ['10G'] },
        { type: 'link_type', values: ['copper_cable'] },
      ] })],
    }
    const list = [link({ id: 'copper', link_usage: 'mgmt', fiber_type: '网线' }), link({ id: 'fiber', fiber_type: '单模单芯光纤' })]
    const result = resolveEffectiveLinkRules(list, narrowed, ctx(devices))
    expect(result.has('copper')).toBe(true)
    expect(result.has('fiber')).toBe(false)
  })
})

describe('legend builder', () => {
  const rules: LinkColorRule[] = [
    rule({ id: 'a', color: '#16a34a', legend_label: 'MGMT' }),
    rule({ id: 'b', color: '#2563eb', legend_label: '核心', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] }),
    rule({ id: 'c', color: '#f59e0b', legend_label: '未命中', conditions: [{ type: 'link_usage', values: ['dad'] }] }),
    rule({ id: 'd', color: '#16a34a', legend_label: 'MGMT', conditions: [{ type: 'link_usage', values: ['mgmt'] }] }),
    rule({ id: 'e', color: '#ef4444', legend_label: '', conditions: [{ type: 'link_usage', values: ['mgmt'] }] }),
    rule({ id: 'f', enabled: false, color: '#000000', legend_label: '已停用' }),
  ]
  const effective = new Map([['l1', rules[0]], ['l2', rules[1]], ['l3', rules[3]]])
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
    expect(normalizeLinkColorRulesConfig({ rules: [], legend: { only_matched: false } }).legend.only_matched).toBe(false)
  })
})
