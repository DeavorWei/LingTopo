import type { ProjectDevice, TagFilterMode } from '@/types/models'

export const UNTAGGED_TAG = '__untagged__'
export const MAX_DEVICE_TAGS = 20
export const MAX_DEVICE_TAG_LENGTH = 32

export interface DeviceTagOption {
  label: string
  value: string
  count?: number
}

/** Matches the backend normalization; preserve the first spelling and input order. */
export function normalizeDeviceTags(raw: readonly string[] | undefined): string[] {
  const seen = new Set<string>()
  const tags: string[] = []
  for (const value of raw || []) {
    if (/[\u0000-\u001f\u007f-\u009f]/u.test(value)) throw new Error('标签不能包含换行、制表符或控制字符')
    const tag = value.trim()
    if (!tag) continue
    if (Array.from(tag).length > MAX_DEVICE_TAG_LENGTH) throw new Error('每个标签最多 32 个字符')
    const key = tag.toLowerCase()
    if (key === UNTAGGED_TAG) throw new Error('__untagged__ 是未打标签筛选的保留标识，不能作为设备标签')
    if (seen.has(key)) continue
    seen.add(key)
    tags.push(tag)
  }
  if (tags.length > MAX_DEVICE_TAGS) throw new Error('每台设备最多设置 20 个标签')
  return tags
}

/** Case-insensitive, exact tag matching, including the built-in untagged option. */
export function matchesDeviceTags(
  deviceTags: readonly string[] | undefined,
  selected: readonly string[],
  mode: TagFilterMode = 'any',
  includeUntagged = false
): boolean {
  const tags = new Set((deviceTags || []).map((tag) => tag.trim().toLowerCase()).filter(Boolean))
  const wanted = new Set(selected.map((tag) => tag.trim().toLowerCase()).filter(Boolean))
  const selectedUntagged = wanted.delete(UNTAGGED_TAG)
  const untagged = includeUntagged || selectedUntagged
  if (wanted.size === 0) return untagged ? tags.size === 0 : true
  if (tags.size === 0) return untagged || mode === 'exclude'
  if (mode === 'exclude') return [...wanted].every((tag) => !tags.has(tag))
  if (mode === 'all') return [...wanted].every((tag) => tags.has(tag))
  return [...wanted].some((tag) => tags.has(tag))
}

/** Count each tag once per device, merging case variants without changing the display label. */
export function projectTagOptions(devices: ProjectDevice[]): { label: string; value: string; count: number }[] {
  const options = new Map<string, { label: string; value: string; count: number }>()
  for (const device of devices) {
    const seen = new Set<string>()
    for (const raw of device.tags || []) {
      const tag = raw.trim()
      const key = tag.toLowerCase()
      if (!key || seen.has(key)) continue
      seen.add(key)
      const option = options.get(key)
      if (option) option.count++
      else options.set(key, { label: tag, value: tag, count: 1 })
    }
  }
  return [...options.values()].sort((a, b) => a.label.localeCompare(b.label, 'zh-CN'))
}
