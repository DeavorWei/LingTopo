import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AxiosError, isCancel, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios'
import { api, http } from '@/api/client'
import { feLogger } from '@/utils/fe_logger'

vi.mock('@/utils/fe_logger', () => ({ feLogger: { warn: vi.fn(), error: vi.fn() } }))

const originalAdapter = http.defaults.adapter
const rawRegex = String.raw`  ^(?:边界\w+\s?#\d+ & 测试)$  `
const exportFailure = { code: 422, message: '正则表达式有误', data: { kind: 'invalid_regex' } }
let captured: InternalAxiosRequestConfig

beforeEach(() => {
  vi.clearAllMocks()
  http.defaults.adapter = async (config) => {
    captured = config
    const data = config.responseType === 'blob'
      ? new Blob([JSON.stringify(exportFailure)], { type: 'application/json' })
      : { code: 0, data: { scope: config.params?.scope, keyword_mode: config.params?.keyword_mode, ids: ['device-1'], items: [], total: 0 } }
    return { data, status: 200, statusText: 'OK', headers: {}, config }
  }
})

afterEach(() => {
  http.defaults.adapter = originalAdapter
  vi.restoreAllMocks()
})

// Exercise the real client and axios serializer, not a mock of the API methods.
function sentURL(): URL {
  return new URL(http.getUri(captured), window.location.origin)
}

function assertRawKeyword(url: URL) {
  expect(url.searchParams.get('keyword')).toBe(rawRegex)
  expect(url.searchParams.getAll('keyword')).toHaveLength(1)
  expect(url.searchParams.get('keyword_mode')).toBe('regex')
  expect(url.hash).toBe('')
}

describe('regex filter axios serialization', () => {
  it.each([
    { scope: 'devices', field: 'hostname' },
    { scope: 'links', field: 'src_hostname' },
    { scope: 'oob', field: 'mgmt_ip' }
  ] as const)('serializes the selected $scope field without changing regex bytes or signal position', async ({ scope, field }) => {
    const signal = new AbortController().signal
    await api.filterMatches('project-a', scope, rawRegex, 'regex', signal, field)
    assertRawKeyword(sentURL())
    expect(sentURL().searchParams.get('keyword_field')).toBe(field)
    expect(sentURL().searchParams.getAll('keyword_field')).toHaveLength(1)
    expect(captured.signal).toBe(signal)
    expect(sentURL().searchParams.has('signal')).toBe(false)
    await api.filterMatches('project-a', scope, rawRegex, 'regex', signal, 'all')
    expect(sentURL().searchParams.has('keyword_field')).toBe(false)
  })

  it.each(['devices', 'links', 'oob'] as const)('preserves raw regex bytes for %s filter matches', async (scope) => {
    const result = await api.filterMatches('project-a', scope, rawRegex, 'regex')
    const url = sentURL()

    expect(captured.method).toBe('get')
    expect(url.pathname).toBe('/api/v1/projects/project-a/filter-matches')
    expect([...url.searchParams.entries()]).toEqual([
      ['scope', scope], ['keyword', rawRegex], ['keyword_mode', 'regex']
    ])
    assertRawKeyword(url)
    expect(result).toMatchObject({ scope, keyword_mode: 'regex', ids: ['device-1'] })
  })

  it('defaults filter-match queries to text and preserves an explicit text mode', async () => {
    const keyword = String.raw`普通\d+ & # 中文`
    await api.filterMatches('project-a', 'links', keyword)
    expect([...sentURL().searchParams.entries()]).toEqual([
      ['scope', 'links'], ['keyword', keyword], ['keyword_mode', 'text']
    ])
    await api.filterMatches('project-a', 'oob', keyword, 'text')
    expect(sentURL().searchParams.get('keyword_mode')).toBe('text')
    expect(sentURL().searchParams.get('keyword')).toBe(keyword)
    expect(captured.signal).toBeUndefined()
  })

  it('preserves regex, tags, paging, ordinary filters and the separate interface signal', async () => {
    const signal = new AbortController().signal
    const tags = ['研发,办公', '主干/核心 & 一网']
    await api.listProjectInterfaces('project-a', {
      keyword: rawRegex, keyword_mode: 'regex', keyword_field: 'peer_hostname', tags, tag_mode: 'all',
      device_id: '设备+1', room: 'A & B # 机房', occupied: 'free', page: 2, page_size: 50
    }, signal)
    const url = sentURL()

    expect(url.pathname).toBe('/api/v1/projects/project-a/interfaces')
    expect(url.searchParams.get('keyword_field')).toBe('peer_hostname')
    assertRawKeyword(url)
    expect(JSON.parse(url.searchParams.get('tags') || 'null')).toEqual(tags)
    expect(url.searchParams.get('tag_mode')).toBe('all')
    expect(url.searchParams.get('device_id')).toBe('设备+1')
    expect(url.searchParams.get('room')).toBe('A & B # 机房')
    expect(url.searchParams.get('occupied')).toBe('free')
    expect(url.searchParams.get('page')).toBe('2')
    expect(url.searchParams.get('page_size')).toBe('50')
    expect(captured.signal).toBe(signal)
    expect(url.searchParams.has('signal')).toBe(false)
  })

  it('keeps interface calls without keyword_mode or signal compatible', async () => {
    await api.listProjectInterfaces('project-a', {
      keyword: 'eth+1 & # 中文', tags: [], tag: 'legacy/核心', occupied: 'used', page: 1, page_size: 100
    })
    const url = sentURL()
    expect(url.pathname).toBe('/api/v1/projects/project-a/interfaces')
    expect(url.searchParams.get('keyword')).toBe('eth+1 & # 中文')
    expect(url.searchParams.get('tags')).toBe('[]')
    expect(url.searchParams.get('tag')).toBe('legacy/核心')
    expect(url.searchParams.get('occupied')).toBe('used')
    expect(url.searchParams.has('keyword_mode')).toBe(false)
    expect(captured.signal).toBeUndefined()
    expect(url.hash).toBe('')

    await api.listProjectInterfaces('project-a', { keyword: 'literal.*', keyword_mode: 'text' })
    expect(sentURL().searchParams.get('keyword')).toBe('literal.*')
    expect(sentURL().searchParams.get('keyword_mode')).toBe('text')
  })

  it.each(['matches', 'interfaces'] as const)('preserves axios cancellation for in-flight %s', async (endpoint) => {
    let finishAdapter!: (response: AxiosResponse) => void
    let markStarted!: () => void
    const started = new Promise<void>((resolve) => { markStarted = resolve })
    http.defaults.adapter = (config) => {
      captured = config
      return new Promise<AxiosResponse>((resolve) => {
        finishAdapter = resolve
        markStarted()
      })
    }

    const controller = new AbortController()
    const pending = endpoint === 'matches'
      ? api.filterMatches('project-a', 'devices', rawRegex, 'regex', controller.signal)
      : api.listProjectInterfaces('project-a', { keyword: rawRegex, keyword_mode: 'regex' }, controller.signal)
    const rejected = expect(pending).rejects.toMatchObject({ code: 'ERR_CANCELED', __CANCEL__: true })
    await started
    expect(captured.signal).toBe(controller.signal)
    expect(sentURL().searchParams.has('signal')).toBe(false)
    controller.abort()
    finishAdapter({ data: { code: 0, data: { ids: ['stale'] } }, status: 200, statusText: 'OK', headers: {}, config: captured })
    await rejected
    expect(isCancel(await pending.catch((error: unknown) => error))).toBe(true)
    expect(feLogger.error).not.toHaveBeenCalled()
  })

  it.each(['matches', 'interfaces'] as const)('does not dispatch already aborted %s', async (endpoint) => {
    const adapter = vi.fn()
    http.defaults.adapter = adapter
    const controller = new AbortController()
    controller.abort()
    const pending = endpoint === 'matches'
      ? api.filterMatches('project-a', 'devices', rawRegex, 'regex', controller.signal)
      : api.listProjectInterfaces('project-a', { keyword: rawRegex, keyword_mode: 'regex' }, controller.signal)
    await expect(pending).rejects.toMatchObject({ code: 'ERR_CANCELED', __CANCEL__: true })
    expect(adapter).not.toHaveBeenCalled()
    expect(feLogger.error).not.toHaveBeenCalled()
  })

  it.each([
    { tab: 'devices', field: 'cabinet' }, { tab: 'ports', field: 'peer_port_name' },
    { tab: 'links', field: 'dst_room' }, { tab: 'oob', field: 'mgmt_ip' }
  ] as const)('serializes the exact regex, mode and selected field in $tab exports', async ({ tab, field }) => {
    const createElement = vi.spyOn(document, 'createElement')
    await expect(api.exportTableXLSX('project-a', tab, {
      keyword: rawRegex, keyword_mode: 'regex', keyword_field: field, tags: ['研发,办公', '主干/核心'], tag_mode: 'exclude'
    })).rejects.toMatchObject({ ...exportFailure, status: 200 })
    const url = sentURL()
    expect(url.pathname).toBe('/api/v1/projects/project-a/export/table')
    expect(url.searchParams.get('tab')).toBe(tab)
    expect(url.searchParams.get('keyword_field')).toBe(field)
    assertRawKeyword(url)
    expect(JSON.parse(url.searchParams.get('tags') || 'null')).toEqual(['研发,办公', '主干/核心'])
    expect(url.searchParams.get('tag_mode')).toBe('exclude')
    expect(captured.responseType).toBe('blob')
    expect(createElement).not.toHaveBeenCalled()
  })

  it.each([
    { status: 200, mime: 'application/json' },
    { status: 200, mime: '' },
    { status: 422, mime: 'application/json' },
    { status: 422, mime: '' }
  ])('normalizes Blob regex errors without a download ($status, $mime)', async ({ status, mime }) => {
    http.defaults.adapter = async (config) => {
      captured = config
      const response: AxiosResponse = {
        data: new Blob([JSON.stringify(exportFailure)], { type: mime }),
        status, statusText: status === 200 ? 'OK' : 'Unprocessable Entity',
        headers: mime ? { 'content-type': mime } : {}, config
      }
      if (status !== 200) throw new AxiosError('Request failed with status code 422', 'ERR_BAD_REQUEST', config, undefined, response)
      return response
    }
    const createElement = vi.spyOn(document, 'createElement')
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click')
    await expect(api.exportTableXLSX('project-a', 'devices', {
      keyword: rawRegex, keyword_mode: 'regex'
    })).rejects.toMatchObject({ ...exportFailure, status })
    expect(createElement).not.toHaveBeenCalled()
    expect(click).not.toHaveBeenCalled()
  })

  it('does not add keyword_mode to legacy text exports', async () => {
    await expect(api.exportTableXLSX('project-a', 'links', {
      keyword: 'literal.* & # 中文', only_missing_length: true, only_media_warning: false, tags: []
    })).rejects.toThrow(exportFailure.message)
    const url = sentURL()
    expect(url.searchParams.get('keyword')).toBe('literal.* & # 中文')
    expect(url.searchParams.has('keyword_mode')).toBe(false)
    expect(url.searchParams.get('only_missing_length')).toBe('true')
    expect(url.searchParams.has('only_media_warning')).toBe(false)
    expect(url.searchParams.get('tags')).toBe('[]')
    expect(url.hash).toBe('')
  })
})
