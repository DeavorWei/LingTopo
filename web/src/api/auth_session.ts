// Authentication material is memory-only. HttpOnly cookies are managed by the
// browser; this module never reads, stores or serializes their values.
export interface AuthStatus {
  enabled: boolean
  authenticated: boolean
  csrf_token?: string
  expires_at?: string
}

let ready = false
let enabled = false
let authenticated = false
let csrfToken = ''

export function setAuthSession(status: AuthStatus) {
  ready = true
  enabled = status.enabled
  authenticated = status.authenticated
  csrfToken = authenticated ? status.csrf_token || '' : ''
}

export function sessionWriteHeaders(): Record<string, string> {
  return csrfToken ? { 'X-LingTopo-CSRF': csrfToken } : {}
}

export function canSendSessionRequest() {
  return ready && (!enabled || authenticated)
}

// Native keepalive requests bypass axios interceptors but share session expiry.
export function checkSessionResponse(response: { status: number }) {
  if (response.status === 401) requireAuthentication()
}

export function requireAuthentication() {
  setAuthSession({ enabled: true, authenticated: false })
  window.dispatchEvent(new Event('lingtopo:auth-required'))
}
