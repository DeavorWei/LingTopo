import { canSendSessionRequest, checkSessionResponse, sessionWriteHeaders } from '@/api/auth_session'

interface LogRecord {
  level: 'DEBUG' | 'INFO' | 'WARN' | 'ERROR'
  module: string
  message: string
  client_time: string
}

const LOG_ENDPOINT = '/api/v1/logs'
const queue: LogRecord[] = []
let timer: ReturnType<typeof setTimeout> | null = null
let initialized = false

function formatNow(): string {
  const d = new Date()
  const pad = (n: number, w = 2) => String(n).padStart(w, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}_${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`
}

async function flushLogs() {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
  if (!canSendSessionRequest()) { queue.length = 0; return }
  if (queue.length === 0) return

  const batch = queue.splice(0, 50)
  const payload = JSON.stringify(batch)

  try {
    // sendBeacon cannot carry the per-session CSRF header. keepalive fetch can.
    const response = await fetch(LOG_ENDPOINT, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...sessionWriteHeaders() },
      credentials: 'same-origin',
      body: payload,
      keepalive: true
    })
    checkSessionResponse(response)
  } catch {
    // Avoid infinite error recursion if backend is shutting down
  }
}

function enqueue(level: LogRecord['level'], module: string, message: string) {
  if (!canSendSessionRequest()) return
  queue.push({
    level,
    module,
    message,
    client_time: formatNow()
  })

  if (level === 'ERROR' || queue.length >= 20) {
    void flushLogs()
  } else if (!timer) {
    timer = setTimeout(() => {
      void flushLogs()
    }, 500)
  }
}

export const feLogger = {
  info(module: string, message: string) {
    enqueue('INFO', module, message)
  },
  warn(module: string, message: string) {
    enqueue('WARN', module, message)
  },
  error(module: string, message: string) {
    enqueue('ERROR', module, message)
  },
  initGlobalHandlers() {
    if (initialized || typeof window === 'undefined') return
    initialized = true

    window.addEventListener('error', (ev) => {
      const loc = ev.filename ? ` (${ev.filename}:${ev.lineno}:${ev.colno})` : ''
      enqueue('ERROR', 'window_onerror', `${ev.message}${loc}`)
    })

    window.addEventListener('unhandledrejection', (ev) => {
      const reason = ev.reason instanceof Error ? `${ev.reason.message} | ${ev.reason.stack || ''}` : String(ev.reason)
      enqueue('ERROR', 'unhandled_rejection', reason)
    })

    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') {
        void flushLogs()
      }
    })

    enqueue('INFO', 'app_boot', `Frontend initialized (${navigator.userAgent})`)
  }
}
