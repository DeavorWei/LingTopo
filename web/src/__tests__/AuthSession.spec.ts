import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { canSendSessionRequest, checkSessionResponse, sessionWriteHeaders, setAuthSession } from '@/api/auth_session'
import { feLogger } from '@/utils/fe_logger'

beforeEach(() => {
  vi.useFakeTimers()
  setAuthSession({ enabled: true, authenticated: false })
})
afterEach(() => {
  vi.clearAllTimers()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('memory-only authentication and native request expiry', () => {
  it('keeps CSRF material in memory and clears it with the session', () => {
    const localWrite = vi.spyOn(localStorage, 'setItem')
    const sessionWrite = vi.spyOn(sessionStorage, 'setItem')
    expect(canSendSessionRequest()).toBe(false)
    setAuthSession({ enabled: true, authenticated: true, csrf_token: 'synthetic-csrf' })
    expect(canSendSessionRequest()).toBe(true)
    expect(sessionWriteHeaders()).toEqual({ 'X-LingTopo-CSRF': 'synthetic-csrf' })
    setAuthSession({ enabled: true, authenticated: false })
    expect(sessionWriteHeaders()).toEqual({})
    expect(localWrite).not.toHaveBeenCalled()
    expect(sessionWrite).not.toHaveBeenCalled()
  })

  it('revokes local session state on native 401 without treating a 403 as expiry', () => {
    const required = vi.fn()
    window.addEventListener('lingtopo:auth-required', required)
    try {
      setAuthSession({ enabled: true, authenticated: true, csrf_token: 'synthetic-csrf' })
      checkSessionResponse({ status: 403 })
      expect(canSendSessionRequest()).toBe(true)
      expect(required).not.toHaveBeenCalled()
      checkSessionResponse({ status: 401 })
      expect(canSendSessionRequest()).toBe(false)
      expect(sessionWriteHeaders()).toEqual({})
      expect(required).toHaveBeenCalledOnce()
    } finally { window.removeEventListener('lingtopo:auth-required', required) }
  })

  it('sends native logs with CSRF and returns to login when their session expires', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ status: 401 })
    vi.stubGlobal('fetch', fetchMock)
    const required = vi.fn()
    window.addEventListener('lingtopo:auth-required', required)
    try {
      setAuthSession({ enabled: true, authenticated: true, csrf_token: 'synthetic-csrf' })
      feLogger.error('auth-regression', 'synthetic log message')
      await vi.advanceTimersByTimeAsync(0)
      expect(fetchMock).toHaveBeenCalledOnce()
      const [url, request] = fetchMock.mock.calls[0]
      expect(url).toBe('/api/v1/logs')
      expect(request).toMatchObject({ method: 'POST', credentials: 'same-origin', keepalive: true, headers: { 'X-LingTopo-CSRF': 'synthetic-csrf' } })
      expect(request.body).not.toContain('synthetic-csrf')
      expect(required).toHaveBeenCalledOnce()
      expect(canSendSessionRequest()).toBe(false)
      feLogger.error('auth-regression', 'discard unauthenticated log')
      expect(fetchMock).toHaveBeenCalledOnce()
    } finally { window.removeEventListener('lingtopo:auth-required', required) }
  })

  it('preserves the default local session mode', () => {
    setAuthSession({ enabled: false, authenticated: false })
    expect(canSendSessionRequest()).toBe(true)
    expect(sessionWriteHeaders()).toEqual({})
  })
})
