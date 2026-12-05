import { describe, expect, it } from 'vitest'
import type { ProjectDevice, TagFilterMode } from '@/types/models'
import { matchesDeviceTags, normalizeDeviceTags, projectTagOptions, UNTAGGED_TAG } from '@/utils/device_tags'
import { getTagColor, TAG_PALETTE, tagHash } from '@/utils/tag_palette'
import { cloneInspectorSnapshot, computeDirtyFields, extractInspectorSnapshot, reconcileRemoteDeviceUpdate } from '@/utils/device_inspector_diff'

const device = (tags?: string[]) => ({ id: 'device', tags } as ProjectDevice)

describe('device tag normalization and matching', () => {
  it('trims and deduplicates case-insensitively while preserving spelling and order', () => {
    expect(normalizeDeviceTags([' LAN ', 'lan', '', 'WAN', 'wan', '设计网'])).toEqual(['LAN', 'WAN', '设计网'])
    expect(normalizeDeviceTags(undefined)).toEqual([])
    expect(normalizeDeviceTags(['İ', 'i\u0307', 'ΟΣ', 'ος'])).toEqual(['İ', 'ΟΣ'])
  })

  it('counts Unicode codepoints, rejects controls before trimming and limits normalized tags', () => {
    expect(normalizeDeviceTags(['😀'.repeat(32)])).toHaveLength(1)
    expect(() => normalizeDeviceTags(['😀'.repeat(33)])).toThrow('32')
    for (const tag of ['LAN\n', '\tLAN', 'LAN\u0000', 'LAN\u0085']) {
      expect(() => normalizeDeviceTags([tag])).toThrow('控制字符')
    }
    expect(normalizeDeviceTags(Array(21).fill('same'))).toEqual(['same'])
    expect(() => normalizeDeviceTags(Array.from({ length: 21 }, (_, i) => String(i)))).toThrow('20')
  })

  it('reserves the untagged filter identifier for device tag writes only', () => {
    for (const tag of ['__untagged__', '  __UNTAGGED__  ']) {
      expect(() => normalizeDeviceTags([tag])).toThrow('保留标识')
    }
    expect(matchesDeviceTags(undefined, ['__UNTAGGED__'])).toBe(true)
    expect(matchesDeviceTags(['LAN'], ['__UNTAGGED__'])).toBe(false)
  })

  it('matches exact case-insensitive values in any/all/exclude modes', () => {
    expect(matchesDeviceTags(['LAN'], ['lan'])).toBe(true)
    expect(matchesDeviceTags(['LAN2'], ['LAN'])).toBe(false)
    expect(matchesDeviceTags(['LAN'], ['LAN', 'WAN'], 'any')).toBe(true)
    expect(matchesDeviceTags(['LAN'], ['LAN', 'WAN'], 'all')).toBe(false)
    expect(matchesDeviceTags(['LAN', 'WAN'], ['lan', 'wan'], 'all')).toBe(true)
    expect(matchesDeviceTags(['WAN'], ['LAN'], 'exclude')).toBe(true)
    expect(matchesDeviceTags(['WAN', 'LAN'], ['lan'], 'exclude')).toBe(false)
  })

  it.each<TagFilterMode>(['any', 'all', 'exclude'])('handles empty and untagged selections in %s mode', (mode) => {
    expect(matchesDeviceTags(undefined, [], mode)).toBe(true)
    expect(matchesDeviceTags(['LAN'], [], mode)).toBe(true)
    expect(matchesDeviceTags(undefined, [], mode, true)).toBe(true)
    expect(matchesDeviceTags(['LAN'], [], mode, true)).toBe(false)
    expect(matchesDeviceTags(undefined, [UNTAGGED_TAG], mode)).toBe(true)
    expect(matchesDeviceTags(['LAN'], [UNTAGGED_TAG], mode)).toBe(false)
    expect(matchesDeviceTags(undefined, [UNTAGGED_TAG, 'LAN'], mode)).toBe(true)
    expect(matchesDeviceTags(['WAN'], [UNTAGGED_TAG, 'LAN'], mode)).toBe(mode === 'exclude')
    expect(matchesDeviceTags(['LAN'], [UNTAGGED_TAG, 'LAN'], mode, true)).toBe(mode !== 'exclude')
  })

  it('counts a tag once per device and merges case variants', () => {
    expect(projectTagOptions([device(['LAN', 'lan', 'WAN']), device(['lan']), device(), device(['  WAN '])])).toEqual([
      { label: 'LAN', value: 'LAN', count: 2 },
      { label: 'WAN', value: 'WAN', count: 2 }
    ])
  })
})

describe('stable tag colors', () => {
  it('uses FNV-1a and exactly ten accents', () => {
    expect(tagHash('hello')).toBe(0x4f9f2cab)
    expect(TAG_PALETTE).toHaveLength(10)
    expect(getTagColor('LAN')).toBe(getTagColor(' lan '))
    expect(TAG_PALETTE).toContain(getTagColor('中文标签'))
  })
  it('applies valid case-insensitive overrides and expands shorthand hex', () => {
    expect(getTagColor('LAN', { lan: '#AbC' })).toBe('#aabbcc')
    expect(getTagColor('LAN', { LAN: '#123456' })).toBe('#123456')
    expect(getTagColor('LAN', { LAN: 'invalid' })).toBe(getTagColor('LAN'))
  })
})

describe('inspector tag snapshots and three-way conflicts', () => {
  it('deep-clones arrays and regards tag membership as case-insensitive and unordered', () => {
    const input = device(['LAN', 'WAN'])
    const base = extractInspectorSnapshot(input)
    const draft = cloneInspectorSnapshot(base)
    draft.tags.push('TEST')
    expect(input.tags).toEqual(['LAN', 'WAN'])
    expect(base.tags).toEqual(['LAN', 'WAN'])
    expect(computeDirtyFields(base, draft)).toEqual(['tags'])
    expect(computeDirtyFields(base, { ...base, tags: ['wan', 'lan'] })).toEqual([])
  })
  it('silently adopts unedited remote tags without sharing mutable arrays', () => {
    const base = extractInspectorSnapshot(device(['LAN']))
    const result = reconcileRemoteDeviceUpdate(base, cloneInspectorSnapshot(base), device(['WAN']))
    expect(result.silentUpdatedFields).toEqual(['tags'])
    expect(result.conflictFields).toEqual([])
    result.nextDraft.tags.push('OTHER')
    expect(result.nextBase.tags).toEqual(['WAN'])
  })
  it('keeps local edits and flags competing remote changes', () => {
    const base = extractInspectorSnapshot(device(['LAN']))
    const draft = { ...cloneInspectorSnapshot(base), tags: ['MGMT'] }
    const result = reconcileRemoteDeviceUpdate(base, draft, device(['WAN']))
    expect(result.conflictFields).toEqual(['tags'])
    expect(result.nextDraft.tags).toEqual(['MGMT'])
    expect(result.nextBase.tags).toEqual(['WAN'])
    expect(reconcileRemoteDeviceUpdate(base, draft, device(['MGMT'])).conflictFields).toEqual([])
  })
})
