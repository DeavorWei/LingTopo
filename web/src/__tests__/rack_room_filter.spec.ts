import { describe, expect, it } from 'vitest'
import { decodeRackRoomFilter, encodeRackRoomFilter } from '@/utils/rack_room_filter'

describe('rack room filter encoding', () => {
  it('keeps empty and single-room values backward compatible', () => {
    expect(encodeRackRoomFilter([])).toBe('')
    expect(encodeRackRoomFilter(['DC-A'])).toBe('DC-A')
    expect(decodeRackRoomFilter('')).toEqual([])
    expect(decodeRackRoomFilter('DC-A')).toEqual(['DC-A'])
  })

  it('round-trips multiple rooms including commas and brackets', () => {
    const rooms = ['机房 A, B', '[特殊]机房', 'DC-C']
    expect(decodeRackRoomFilter(encodeRackRoomFilter(rooms))).toEqual(rooms)
  })

  it('deduplicates room names and falls back for malformed values', () => {
    expect(decodeRackRoomFilter('["DC-A","DC-A",""]')).toEqual(['DC-A'])
    expect(decodeRackRoomFilter('[broken')).toEqual(['[broken'])
  })
})
