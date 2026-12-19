/**
 * 机柜视图的机房筛选值同时用于导航状态与 URL 的 room 参数：
 * - 空字符串：全部机房
 * - 单个机房：保留原始机房名，兼容已有链接
 * - 多个机房：JSON 数组，避免机房名中的逗号等字符造成歧义
 */
export function decodeRackRoomFilter(value: string): string[] {
  if (!value) return []
  if (value.startsWith('[')) {
    try {
      const parsed: unknown = JSON.parse(value)
      if (Array.isArray(parsed)) {
        return Array.from(new Set(parsed.filter((room): room is string => typeof room === 'string' && room.length > 0)))
      }
    } catch {
      // 非 JSON 时按普通机房名处理
    }
  }
  return [value]
}

export function encodeRackRoomFilter(rooms: readonly string[]): string {
  const unique = Array.from(new Set(rooms.filter((room) => room.length > 0)))
  if (unique.length <= 1) return unique[0] || ''
  return JSON.stringify(unique)
}
