import { describe, expect, it, vi } from 'vitest'
import type { InternalAxiosRequestConfig } from 'axios'
import { api, auth, http } from '@/api/client'
import { sessionWriteHeaders, setAuthSession } from '@/api/auth_session'
import { feLogger } from '@/utils/fe_logger'

vi.mock('@/utils/fe_logger', () => ({ feLogger: { warn: vi.fn(), error: vi.fn() } }))

let capturedHeaders: any
http.defaults.adapter = (async (config: InternalAxiosRequestConfig) => {
  capturedHeaders = config.headers
  const url = config.url || ''
  if (url.includes('http-unauthorized') || url === '/auth/login' || url === '/auth/logout') {
    return Promise.reject({ message: 'Request failed', config, response: { status: 401, data: { code: 401, message: '登录已失效' }, config } })
  }
  if (url.includes('maintenance')) {
    const warning = '恢复已完成，但保留临时文件：C:/证据 100% + backup'
    const data = config.responseType === 'blob'
      ? new Blob(['PK binary'], { type: 'application/octet-stream' })
      : { code: 0, data: { restored: true, maintenance_warnings: [warning] } }
    const header = url.includes('malformed') ? '%E0%A4%A' : encodeURIComponent(warning)
    return { data, status: 200, statusText: 'OK', headers: url.includes('body-only') ? {} : { 'x-lingtopo-warning': header }, config }
  }
  if (url.includes('http-blob-error')) {
    return Promise.reject({ message: 'Request failed', config, response: {
      status: 409, data: new Blob([JSON.stringify({ code: 409, message: '下载工程冲突', data: { project_id: 'A' } })], { type: 'application/json' }), config
    } })
  }
  if (url.includes('json-file') || url.includes('success-envelope') || url.includes('no-mime')) {
    const data = url.includes('json-file') ? { templates: [] } : url.includes('success-envelope') ? { code: 0, data: {} } : { code: 503, message: '导出不可用' }
    const blob = new Blob([JSON.stringify(data)], { type: url.includes('no-mime') ? '' : 'application/json' })
    return { data: blob, status: 200, statusText: 'OK', headers: { 'content-type': blob.type }, config }
  }
  if (url.includes('http-error')) {
    return Promise.reject({ message: 'Request failed', config, response: { status: 422, data: { code: 422, message: '参数无效', data: { field: 'name' } }, config } })
  }
  const blob = url.includes('binary')
    ? new Blob(['PK\x03\x04binary'], { type: 'application/octet-stream' })
    : new Blob([JSON.stringify({ code: 409, message: '工程冲突' })], { type: 'application/json' })
  return { data: blob, status: 200, statusText: 'OK', headers: { 'content-type': blob.type }, config }
}) as any

describe('api client download/error interceptor', () => {
  it('decodes successful JSON and Blob maintenance headers once and deduplicates body warnings', async () => {
    const warnings: string[] = []
    const onWarning = (event: Event) => warnings.push((event as CustomEvent<string>).detail)
    window.addEventListener('lingtopo:download-warning', onWarning)
    try {
      const result = await http.post('/maintenance-json', {})
      expect(result).toMatchObject({ restored: true })
      const response = await http.get('/maintenance-blob', { responseType: 'blob' })
      expect(response.data).toBeInstanceOf(Blob)
      expect(warnings).toEqual([
        '恢复已完成，但保留临时文件：C:/证据 100% + backup',
        '恢复已完成，但保留临时文件：C:/证据 100% + backup'
      ])
    } finally { window.removeEventListener('lingtopo:download-warning', onWarning) }
  })
  it('shows body-only warnings and preserves malformed encoded header text', async () => {
    const warnings: string[] = []
    const onWarning = (event: Event) => warnings.push((event as CustomEvent<string>).detail)
    window.addEventListener('lingtopo:download-warning', onWarning)
    try {
      await http.post('/maintenance-body-only', {})
      await http.get('/maintenance-malformed', { responseType: 'blob' })
      expect(warnings).toEqual(['恢复已完成，但保留临时文件：C:/证据 100% + backup', '%E0%A4%A'])
    } finally { window.removeEventListener('lingtopo:download-warning', onWarning) }
  })
  it('attaches CSRF only to same-origin writes', async () => {
    setAuthSession({ enabled: true, authenticated: true, csrf_token: 'synthetic-csrf' })
    try {
      await http.post('/binary', {})
      expect(capturedHeaders['X-LingTopo-CSRF']).toBe('synthetic-csrf')
      await http.get('/binary')
      expect(capturedHeaders['X-LingTopo-CSRF']).toBeUndefined()
      await http.post('https://outside.invalid/binary', {})
      expect(capturedHeaders['X-LingTopo-CSRF']).toBeUndefined()
    } finally { setAuthSession({ enabled: true, authenticated: false }) }
  })
  it('expires JSON and Blob sessions while preserving status/code for callers', async () => {
    const required = vi.fn()
    window.addEventListener('lingtopo:auth-required', required)
    try {
      for (const responseType of ['json', 'blob'] as const) {
        setAuthSession({ enabled: true, authenticated: true, csrf_token: 'synthetic-csrf' })
        await expect(http.get('/http-unauthorized', { responseType })).rejects.toMatchObject({ status: 401, code: 401 })
        expect(sessionWriteHeaders()).toEqual({})
      }
      expect(required).toHaveBeenCalledTimes(2)
    } finally { window.removeEventListener('lingtopo:auth-required', required) }
  })
  it('keeps invalid login on the form without logging credential material and expires logout', async () => {
    const required = vi.fn()
    const errorLog = vi.mocked(feLogger.error)
    errorLog.mockClear()
    window.addEventListener('lingtopo:auth-required', required)
    try {
      await expect(auth.login('synthetic-admin-credential')).rejects.toMatchObject({ status: 401 })
      expect(required).not.toHaveBeenCalled()
      expect(errorLog).not.toHaveBeenCalled()
      await expect(auth.logout()).rejects.toMatchObject({ status: 401 })
      expect(required).toHaveBeenCalledOnce()
      expect(errorLog).not.toHaveBeenCalled()
    } finally { window.removeEventListener('lingtopo:auth-required', required) }
  })
  it('sends native-client header and rejects JSON error returned as blob', async () => {
    await expect(http.get('/export', { responseType: 'blob' })).rejects.toThrow('工程冲突')
    expect(capturedHeaders['X-LingTopo-Client']).toBe('1')
  })
  it('keeps a real binary blob as a download response', async () => {
    const response = await http.get('/binary', { responseType: 'blob' })
    expect(response.data).toBeInstanceOf(Blob)
    expect(response.status).toBe(200)
  })
  it('normalizes HTTP JSON errors for callers', async () => {
    await expect(http.get('/http-error')).rejects.toMatchObject({ message: '参数无效', status: 422, code: 422 })
  })
  it('rejects a real download HTTP error blob before creating a download anchor', async () => {
    const createElement = vi.spyOn(document, 'createElement')
    await expect(api.downloadProjectFile('http-blob-error')).rejects.toMatchObject({ message: '下载工程冲突', status: 409, code: 409, data: { project_id: 'A' } })
    expect(createElement).not.toHaveBeenCalled()
    createElement.mockRestore()
  })
  it('recognizes an error envelope even when blob MIME is missing', async () => {
    await expect(http.get('/no-mime', { responseType: 'blob' })).rejects.toMatchObject({ message: '导出不可用', code: 503 })
  })
  it('preserves JSON files that are not API envelopes', async () => {
    const response = await http.get('/json-file', { responseType: 'blob' })
    expect(response.data).toBeInstanceOf(Blob)
    expect(JSON.parse(await response.data.text())).toEqual({ templates: [] })
  })
  it('rejects a success envelope returned where a download file was expected', async () => {
    await expect(http.get('/success-envelope', { responseType: 'blob' })).rejects.toThrow('下载接口未返回文件')
  })
})
