import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { NMessageProvider } from 'naive-ui'
import AuthGate from '@/components/AuthGate.vue'
import { canSendSessionRequest, checkSessionResponse, setAuthSession } from '@/api/auth_session'
import type { AuthStatus } from '@/api/auth_session'

const mocks = vi.hoisted(() => ({
  session: vi.fn(),
  login: vi.fn(),
  logout: vi.fn(),
  initGlobalHandlers: vi.fn()
}))

vi.mock('@/api/client', () => ({
  auth: { session: mocks.session, login: mocks.login, logout: mocks.logout }
}))
vi.mock('@/utils/fe_logger', () => ({
  feLogger: { initGlobalHandlers: mocks.initGlobalHandlers }
}))

const targetHash = '#/projects/p1/links?tab=oob&panel=export&panelTab=history'
let wrapper: VueWrapper | undefined
let previousURL: string
let targetURL: string

function mountGate() {
  const Host = defineComponent({
    setup: () => () => h(NMessageProvider, null, {
      default: () => h(AuthGate, null, {
        default: () => h('main', { 'data-testid': 'workspace' }, 'Target workspace')
      })
    })
  })
  wrapper = mount(Host)
  return wrapper
}

beforeEach(() => {
  vi.resetAllMocks()
  setAuthSession({ enabled: true, authenticated: false })
  previousURL = window.location.href
  window.history.replaceState(null, '', `/?entry=bookmark${targetHash}`)
  targetURL = window.location.href
})

afterEach(() => {
  wrapper?.unmount()
  wrapper = undefined
  vi.restoreAllMocks()
  vi.useRealTimers()
  setAuthSession({ enabled: true, authenticated: false })
  window.history.replaceState(null, '', previousURL)
})

describe('AuthGate navigation recovery', () => {
  it.each<{ name: string; status: AuthStatus }>([
    { name: 'an authenticated browser session', status: { enabled: true, authenticated: true } },
    { name: 'the default local mode', status: { enabled: false, authenticated: false } }
  ])('retains the cold-start target URL with $name', async ({ status }) => {
    mocks.session.mockResolvedValue(status)
    const gate = mountGate()

    expect(gate.get('[role="status"]').text()).toContain('正在连接')
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(false)
    expect(window.location.href).toBe(targetURL)
    await flushPromises()

    expect(mocks.session).toHaveBeenCalledOnce()
    expect(mocks.initGlobalHandlers).toHaveBeenCalledOnce()
    expect(gate.get('[data-testid="workspace"]').text()).toBe('Target workspace')
    expect(gate.find('form').exists()).toBe(false)
    expect(window.location.href).toBe(targetURL)
    expect(window.location.hash).toBe(targetHash)
  })

  it('keeps the target URL while unauthenticated and reveals the slot after login', async () => {
    mocks.session.mockResolvedValue({ enabled: true, authenticated: false })
    mocks.login.mockResolvedValue({ enabled: true, authenticated: true })
    const gate = mountGate()
    await flushPromises()

    expect(gate.get('h1').text()).toBe('登录 LingTopo')
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(false)
    expect(mocks.initGlobalHandlers).not.toHaveBeenCalled()
    expect(window.location.href).toBe(targetURL)

    await gate.get('input[type="password"]').setValue('regression-only')
    await gate.get('form').trigger('submit')
    await flushPromises()

    expect(mocks.login).toHaveBeenCalledOnce()
    expect(mocks.login).toHaveBeenCalledWith('regression-only')
    expect(mocks.initGlobalHandlers).toHaveBeenCalledOnce()
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(true)
    expect(gate.find('form').exists()).toBe(false)
    expect(window.location.href).toBe(targetURL)
    expect(window.location.hash).toBe(targetHash)
  })

  it('keeps the target URL through a network outage and a successful reconnect', async () => {
    mocks.session.mockRejectedValueOnce(new Error('Network Error'))
      .mockResolvedValueOnce({ enabled: true, authenticated: true })
    const gate = mountGate()
    await flushPromises()

    expect(gate.get('[role="alert"]').text()).toBe('Network Error')
    expect(gate.get('button').text()).toBe('重新连接')
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(false)
    expect(gate.find('form').exists()).toBe(false)
    expect(mocks.initGlobalHandlers).not.toHaveBeenCalled()
    expect(window.location.href).toBe(targetURL)

    await gate.get('button').trigger('click')
    await flushPromises()

    expect(mocks.session).toHaveBeenCalledTimes(2)
    expect(mocks.initGlobalHandlers).toHaveBeenCalledOnce()
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(true)
    expect(gate.find('[role="alert"]').exists()).toBe(false)
    expect(window.location.href).toBe(targetURL)
    expect(window.location.hash).toBe(targetHash)
  })

  it('reloads on a real 401 session event and retains the target across the new login', async () => {
    const reload = vi.spyOn(window.location, 'reload').mockImplementation(() => {})
    mocks.session.mockResolvedValueOnce({ enabled: true, authenticated: true })
    const gate = mountGate()
    await flushPromises()
    setAuthSession({ enabled: true, authenticated: true })
    expect(canSendSessionRequest()).toBe(true)
    expect(gate.find('[data-testid="workspace"]').exists()).toBe(true)

    checkSessionResponse({ status: 401 })

    expect(reload).toHaveBeenCalledOnce()
    expect(canSendSessionRequest()).toBe(false)
    expect(window.location.href).toBe(targetURL)

    // Happy DOM does not reload a document here. Remount the real gate to model
    // the new page bootstrapping against a backend that revoked the old session.
    gate.unmount()
    wrapper = undefined
    mocks.session.mockResolvedValueOnce({ enabled: true, authenticated: false })
    mocks.login.mockResolvedValueOnce({ enabled: true, authenticated: true })
    const restartedGate = mountGate()
    await flushPromises()

    expect(restartedGate.get('h1').text()).toBe('登录 LingTopo')
    expect(restartedGate.find('[data-testid="workspace"]').exists()).toBe(false)
    expect(window.location.href).toBe(targetURL)

    await restartedGate.get('input[type="password"]').setValue('regression-only')
    await restartedGate.get('form').trigger('submit')
    await flushPromises()

    expect(mocks.session).toHaveBeenCalledTimes(2)
    expect(mocks.login).toHaveBeenCalledOnce()
    expect(mocks.login).toHaveBeenCalledWith('regression-only')
    expect(restartedGate.find('[data-testid="workspace"]').exists()).toBe(true)
    expect(window.location.href).toBe(targetURL)
    expect(window.location.hash).toBe(targetHash)
  })

  it('reloads at session expiry without changing the current URL', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-06T00:00:00.000Z'))
    const reload = vi.spyOn(window.location, 'reload').mockImplementation(() => {})
    mocks.session.mockResolvedValue({
      enabled: true,
      authenticated: true,
      expires_at: new Date(Date.now() + 60_000).toISOString()
    })
    const gate = mountGate()
    await flushPromises()

    expect(gate.find('[data-testid="workspace"]').exists()).toBe(true)
    expect(window.location.href).toBe(targetURL)
    await vi.advanceTimersByTimeAsync(59_999)
    expect(reload).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(1)

    expect(reload).toHaveBeenCalledOnce()
    expect(window.location.href).toBe(targetURL)
    expect(window.location.hash).toBe(targetHash)
  })
})
