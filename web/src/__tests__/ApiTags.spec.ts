import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { InternalAxiosRequestConfig } from 'axios'
import { api, http } from '@/api/client'

vi.mock('@/utils/fe_logger', () => ({ feLogger: { warn: vi.fn(), error: vi.fn() } }))

const originalAdapter = http.defaults.adapter
let captured: InternalAxiosRequestConfig

beforeEach(() => {
  http.defaults.adapter = async (config) => {
    captured = config
    const data = config.responseType === 'blob'
      ? new Blob([JSON.stringify({ code: 400, message: 'captured export' })], { type: 'application/json' })
      : { code: 0, data: { items: [], total: 0, updated_count: 1 } }
    return { data, status: 200, statusText: 'OK', headers: {}, config }
  }
})
afterEach(() => { http.defaults.adapter = originalAdapter })

function sentURL(): URL {
  return new URL(http.getUri(captured), window.location.origin)
}

describe('tag request encoding', () => {
  it('preserves commas, slashes and Unicode in paginated port filters', async () => {
    const tags = ['研发,办公', '厂区/一网', 'LAN']
    await api.listProjectInterfaces('project-a', { tags, tag_mode: 'all', page: 2, page_size: 50 })
    const url = sentURL()
    expect(url.pathname).toBe('/api/v1/projects/project-a/interfaces')
    expect(JSON.parse(url.searchParams.get('tags') || 'null')).toEqual(tags)
    expect(url.searchParams.get('tag_mode')).toBe('all')
    expect(url.searchParams.get('page')).toBe('2')
    expect(url.searchParams.get('page_size')).toBe('50')
  })

  it('preserves the same exact tag selection and endpoint scope in exports', async () => {
    const tags = ['研发,办公', '__untagged__']
    await expect(api.exportTableXLSX('project-a', 'links', { tags, tag_mode: 'exclude', link_tag_scope: 'both' })).rejects.toThrow('captured export')
    const url = sentURL()
    expect(url.pathname).toBe('/api/v1/projects/project-a/export/table')
    expect(JSON.parse(url.searchParams.get('tags') || 'null')).toEqual(tags)
    expect(url.searchParams.get('tab')).toBe('links')
    expect(url.searchParams.get('tag_mode')).toBe('exclude')
    expect(url.searchParams.get('link_tag_scope')).toBe('both')
  })

  it('sends an explicit empty tag filter array', async () => {
    await api.listProjectInterfaces('project-a', { tags: [] })
    const url = sentURL()
    expect(url.pathname).toBe('/api/v1/projects/project-a/interfaces')
    expect(url.searchParams.get('tags')).toBe('[]')
  })

  it.each(['.', '..', '%2E', '%2E%2E', '%2F', '/', '厂区/一网', '研发,办公', '核心🌐', '100%+?&#=研发', '网段;核心'])(
    'deletes the exact tag %j without changing the final URL path', async (tag) => {
      await api.removeProjectTag('project-a', tag)
      const url = sentURL()
      expect(captured.method).toBe('delete')
      expect(url.pathname).toBe('/api/v1/projects/project-a/tags')
      expect([...url.searchParams.entries()]).toEqual([['tag', tag]])
      expect(url.hash).toBe('')
    }
  )
})
