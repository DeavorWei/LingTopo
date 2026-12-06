import 'elkjs/lib/elk-worker.min.js'
import type { ElkNode } from 'elkjs/lib/elk-api'
import type { ElkLayoutWorkerRequest, ElkLayoutWorkerResponse } from '../utils/canvas_elk_layout'

// The native ELK worker entry installs its dispatcher on self. Importing the
// bundled Node facade here would attempt to construct its unavailable fake worker.
// Bridge the native protocol to our context-aware envelope within this one worker.
// Vite embeds the engine in a local asynchronous asset; no URL or CDN is used.
interface EngineRequest {
  id: number
  cmd: 'register' | 'layout'
  algorithms?: string[]
  graph?: ElkNode
  layoutOptions?: Record<string, string>
  options?: { logging: boolean; measureExecutionTime: boolean }
}
interface EngineReply { id: number; data?: ElkNode; error?: unknown }
const scope = self as unknown as {
  onmessage: ((event: { data: unknown }) => void) | null
  postMessage(message: unknown): void
}
const dispatch = scope.onmessage
if (!dispatch) throw new Error('Local ELK worker dispatcher did not initialize')
const send = scope.postMessage.bind(scope) as (message: ElkLayoutWorkerResponse) => void
const requests = new Map<number, ElkLayoutWorkerRequest>()
let initializationError: unknown
const errorMessage = (error: unknown): string => error instanceof Error ? error.message
  : error && typeof error === 'object' && 'message' in error ? String(error.message) : String(error)

scope.postMessage = (value) => {
  const reply = value as EngineReply
  if (reply.id === -1) { initializationError = reply.error; return }
  const request = requests.get(reply.id)
  if (!request) return
  requests.delete(reply.id)
  if (reply.error || !reply.data) send({ type: 'error', requestId: request.requestId, contextKey: request.contextKey,
    error: errorMessage(reply.error || 'ELK worker returned no graph') })
  else send({ type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph: reply.data })
}
const callEngine = (data: EngineRequest) => dispatch.call(scope, { data })
callEngine({ cmd: 'register', id: -1, algorithms: ['layered'] })
scope.onmessage = (event) => {
  const request = event.data as ElkLayoutWorkerRequest
  if (!request || request.type !== 'layout') return
  requests.set(request.requestId, request)
  try {
    if (initializationError) throw initializationError
    callEngine({ cmd: 'layout', id: request.requestId, graph: request.graph, layoutOptions: {},
      options: { logging: false, measureExecutionTime: false } })
  } catch (error) {
    requests.delete(request.requestId)
    send({ type: 'error', requestId: request.requestId, contextKey: request.contextKey, error: errorMessage(error) })
  }
}
