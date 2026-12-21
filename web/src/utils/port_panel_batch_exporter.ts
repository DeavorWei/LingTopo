import type { DeviceInterface, ProjectDevice } from '@/types/models'
import { buildPortPanelLayout, type OobPortExportMode, type PortPanelViewMode } from './port_panel_layout'
import {
  createFilenameDeduplicator,
  renderDeviceNaming,
  type NamingToken,
  type PortPanelExportFormat,
  type PortPanelTheme
} from './port_panel_naming'
import { isOffscreenCanvas2DSupported, renderPortPanelPngBlobMainCanvas } from './port_panel_canvas'
import { renderPortPanelSVG, svgToPngBlob } from './port_panel_svg'
import type {
  PortPanelDeviceSnapshot,
  PortPanelWorkerRenderRequest,
  PortPanelWorkerRenderResponse
} from '@/workers/port_panel_render.worker'

export type PortPanelRenderEngine = 'worker-pool' | 'main-thread-pool'

/** Minimal Worker surface, injectable for deterministic unit tests. */
export interface PortPanelRenderWorker {
  postMessage(message: PortPanelWorkerRenderRequest): void
  terminate(): void
  onmessage: ((event: MessageEvent<PortPanelWorkerRenderResponse>) => void) | null
  onerror: ((event: ErrorEvent) => void) | null
  onmessageerror: ((event: MessageEvent) => void) | null
}

export interface PortPanelExportTask {
  taskId: number
  filename: string
  label: string
  device: PortPanelDeviceSnapshot
  ports: DeviceInterface[]
  mode: PortPanelViewMode
  title: string
  theme: PortPanelTheme
  format: 'png' | 'svg'
  scale: number
}

export interface PortPanelRenderedFile {
  filename: string
  blob: Blob
}

export interface PortPanelBatchProgress {
  completed: number
  total: number
  currentLabel: string
  engine: PortPanelRenderEngine
  concurrency: number
}

export interface BuildPortPanelExportTasksOptions {
  devices: readonly ProjectDevice[]
  portsByDevice: Record<string, DeviceInterface[]>
  tokens: NamingToken[]
  format: PortPanelExportFormat
  oobMode: OobPortExportMode
  theme: PortPanelTheme
}

export interface RenderPortPanelBatchOptions {
  concurrency?: number
  signal?: AbortSignal
  onProgress?: (progress: PortPanelBatchProgress) => void
  canUseWorkers?: boolean
  workerFactory?: () => PortPanelRenderWorker
  mainThreadRenderer?: (task: PortPanelExportTask) => Promise<Blob>
}

export interface RenderPortPanelBatchResult {
  files: PortPanelRenderedFile[]
  engine: PortPanelRenderEngine
  concurrency: number
  totalBytes: number
}

const MAX_WORKER_CONCURRENCY = 6
const DEFAULT_CONCURRENCY = 4

function createAbortError(message = '导出已取消'): Error {
  const err = new Error(message)
  err.name = 'AbortError'
  return err
}

function toPlainDeviceSnapshot(dev: ProjectDevice): PortPanelDeviceSnapshot {
  return {
    id: String(dev.id || ''),
    category: String(dev.category || ''),
    hostname: String(dev.hostname || ''),
    vendor: String(dev.vendor || ''),
    model: String(dev.model || ''),
    form_factor: dev.form_factor === 'chassis' ? 'chassis' : 'fixed'
  }
}

/** Strips Vue reactive Proxies so tasks cross Worker postMessage without DataCloneError. */
function toPlainPortsSnapshot(ports: readonly DeviceInterface[]): DeviceInterface[] {
  return ports.map((p) => ({
    id: String(p.id || ''),
    device_id: String(p.device_id || ''),
    slot_no: String(p.slot_no || ''),
    interface_spec_code: String(p.interface_spec_code || ''),
    port_name: String(p.port_name || ''),
    port_index: Number(p.port_index || 0),
    connector: String(p.connector || ''),
    port_rate: String(p.port_rate || ''),
    supported_rates: Array.isArray(p.supported_rates) ? p.supported_rates.map((r) => String(r)) : [],
    port_role: String(p.port_role || ''),
    occupied_link_id: p.occupied_link_id ?? null,
    peer_summary: String(p.peer_summary || '')
  }))
}

/**
 * Deterministically builds the ordered render task queue and pre-assigns deduplicated
 * filenames BEFORE concurrent workers run, preserving exact filename numbering and ZIP order.
 */
export function buildPortPanelExportTasks(opts: BuildPortPanelExportTasksOptions): PortPanelExportTask[] {
  const ext: 'png' | 'svg' = opts.format === 'svg' ? 'svg' : 'png'
  const scale = opts.format === 'png3x' ? 3 : 2
  const dedupe = createFilenameDeduplicator()
  const tasks: PortPanelExportTask[] = []
  let nextTaskId = 1

  for (const dev of opts.devices) {
    const rawPorts = opts.portsByDevice[dev.id] || []
    if (rawPorts.length === 0) continue

    const plainDevice = toPlainDeviceSnapshot(dev)
    const plainPorts = toPlainPortsSnapshot(rawPorts)
    const mainMode: PortPanelViewMode = opts.oobMode === 'append_right' ? 'with_oob_right' : 'business_only'
    const mainLayout = buildPortPanelLayout(plainDevice, plainPorts, mainMode)
    const mainNaming = renderDeviceNaming(opts.tokens, dev, {
      used: mainLayout.occupiedPorts,
      total: mainLayout.totalPorts
    })

    let mainBaseStem = mainNaming.filenameStem
    if (mainLayout.totalPorts > 0) {
      const finalName = dedupe(mainNaming.filenameStem, ext)
      mainBaseStem = finalName.replace(new RegExp(`\\.${ext}$`, 'i'), '')
      tasks.push({
        taskId: nextTaskId++,
        filename: finalName,
        label: dev.hostname,
        device: plainDevice,
        ports: plainPorts,
        mode: mainMode,
        title: mainNaming.title,
        theme: opts.theme,
        format: ext,
        scale
      })
    }

    if (opts.oobMode === 'separate') {
      const oobLayout = buildPortPanelLayout(plainDevice, plainPorts, 'oob_only')
      if (oobLayout.totalPorts > 0) {
        const oobNaming = renderDeviceNaming(opts.tokens, dev, {
          used: oobLayout.occupiedPorts,
          total: oobLayout.totalPorts
        })
        const oobName = dedupe(`${mainBaseStem}_管理口`, ext)
        tasks.push({
          taskId: nextTaskId++,
          filename: oobName,
          label: `${dev.hostname}（管理口）`,
          device: plainDevice,
          ports: plainPorts,
          mode: 'oob_only',
          title: `${oobNaming.title}（管理/Console口）`,
          theme: opts.theme,
          format: ext,
          scale
        })
      }
    }
  }

  return tasks
}

export function resolvePortPanelConcurrency(taskCount: number, requestedConcurrency?: number): number {
  if (taskCount <= 1) return Math.max(1, taskCount)
  if (typeof requestedConcurrency === 'number' && Number.isFinite(requestedConcurrency) && requestedConcurrency >= 1) {
    return Math.min(taskCount, Math.floor(requestedConcurrency))
  }
  const hw =
    typeof navigator !== 'undefined' && typeof navigator.hardwareConcurrency === 'number'
      ? navigator.hardwareConcurrency
      : DEFAULT_CONCURRENCY
  const bounded = Math.max(2, Math.min(MAX_WORKER_CONCURRENCY, Math.floor(hw || DEFAULT_CONCURRENCY)))
  return Math.min(taskCount, bounded)
}

function createLocalPortPanelWorker(): PortPanelRenderWorker {
  return new Worker(new URL('../workers/port_panel_render.worker.ts', import.meta.url), {
    type: 'module',
    name: 'lingtopo-port-panel-render'
  }) as unknown as PortPanelRenderWorker
}

function yieldToMainThread(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0))
}

async function defaultMainThreadRenderTask(task: PortPanelExportTask): Promise<Blob> {
  const layout = buildPortPanelLayout(task.device, task.ports, task.mode)
  const sceneOpts = {
    device: task.device,
    layout,
    title: task.title,
    theme: task.theme
  }
  if (task.format === 'svg') {
    const rendered = renderPortPanelSVG(sceneOpts)
    return new Blob([rendered.svg], { type: 'image/svg+xml;charset=utf-8' })
  }
  try {
    return await renderPortPanelPngBlobMainCanvas(sceneOpts, task.scale)
  } catch {
    const rendered = renderPortPanelSVG(sceneOpts)
    return await svgToPngBlob(rendered.svg, rendered.width, rendered.height, task.scale, task.theme)
  }
}

class WorkerFallbackSignal extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'WorkerFallbackSignal'
  }
}

async function runWithWorkerPool(
  tasks: readonly PortPanelExportTask[],
  results: Array<PortPanelRenderedFile | undefined>,
  concurrency: number,
  options: RenderPortPanelBatchOptions
): Promise<void> {
  const factory = options.workerFactory || createLocalPortPanelWorker
  const workers: PortPanelRenderWorker[] = []
  const queue: number[] = []
  for (let i = 0; i < tasks.length; i++) {
    if (!results[i]) queue.push(i)
  }
  if (queue.length === 0) return

  let completed = results.filter(Boolean).length
  const total = tasks.length
  const workerCount = Math.min(concurrency, queue.length)

  return new Promise<void>((resolve, reject) => {
    let settled = false
    let activeCount = 0
    let completedInWorkerPool = 0

    const cleanup = () => {
      options.signal?.removeEventListener('abort', onAbort)
      for (const w of workers) {
        w.onmessage = null
        w.onerror = null
        w.onmessageerror = null
        try {
          w.terminate()
        } catch {
          // Ignore double-terminate errors.
        }
      }
      workers.length = 0
    }

    const finish = (err?: unknown) => {
      if (settled) return
      settled = true
      cleanup()
      if (err) reject(err)
      else resolve()
    }

    const onAbort = () => finish(createAbortError())
    if (options.signal?.aborted) {
      finish(createAbortError())
      return
    }
    options.signal?.addEventListener('abort', onAbort, { once: true })

    const inFlightByWorker = new Map<PortPanelRenderWorker, number>()

    const dispatchNext = (worker: PortPanelRenderWorker) => {
      if (settled) return
      if (options.signal?.aborted) {
        finish(createAbortError())
        return
      }
      const nextIndex = queue.shift()
      if (nextIndex === undefined) {
        if (activeCount === 0) finish()
        return
      }
      const task = tasks[nextIndex]
      inFlightByWorker.set(worker, nextIndex)
      activeCount++
      try {
        worker.postMessage({
          type: 'render',
          taskId: task.taskId,
          device: task.device,
          ports: task.ports,
          mode: task.mode,
          title: task.title,
          theme: task.theme,
          format: task.format,
          scale: task.scale
        })
      } catch (err) {
        inFlightByWorker.delete(worker)
        activeCount--
        if (completedInWorkerPool === 0) {
          finish(new WorkerFallbackSignal(err instanceof Error ? err.message : String(err)))
        } else {
          finish(err)
        }
      }
    }

    for (let i = 0; i < workerCount; i++) {
      let worker: PortPanelRenderWorker
      try {
        worker = factory()
      } catch (err) {
        finish(new WorkerFallbackSignal(err instanceof Error ? err.message : String(err)))
        return
      }
      workers.push(worker)

      worker.onmessage = (event) => {
        if (settled) return
        const msg = event.data
        const idx = inFlightByWorker.get(worker)
        if (idx === undefined) return
        const task = tasks[idx]
        if (!msg || msg.taskId !== task.taskId) return

        inFlightByWorker.delete(worker)
        activeCount--

        if (msg.type === 'error') {
          if (msg.code === 'OFFSCREEN_UNSUPPORTED') {
            finish(new WorkerFallbackSignal(msg.error || 'OffscreenCanvas unsupported'))
            return
          }
          finish(new Error(msg.error || `渲染 ${task.filename} 失败`))
          return
        }

        const blob = new Blob([msg.buffer], { type: msg.mimeType })
        results[idx] = { filename: task.filename, blob }
        completed++
        completedInWorkerPool++
        options.onProgress?.({
          completed,
          total,
          currentLabel: task.label,
          engine: 'worker-pool',
          concurrency: workerCount
        })
        dispatchNext(worker)
      }

      worker.onerror = (event) => {
        event.preventDefault?.()
        const msg = event.message || '端口图渲染 Worker 异常'
        if (completedInWorkerPool === 0) {
          finish(new WorkerFallbackSignal(msg))
        } else {
          finish(new Error(msg))
        }
      }

      worker.onmessageerror = () => {
        finish(new Error('端口图渲染 Worker 返回了不可读取的消息'))
      }
    }

    for (const worker of workers) {
      if (settled) break
      dispatchNext(worker)
    }
  })
}

async function runWithMainThreadPool(
  tasks: readonly PortPanelExportTask[],
  results: Array<PortPanelRenderedFile | undefined>,
  concurrency: number,
  options: RenderPortPanelBatchOptions
): Promise<void> {
  const renderFn = options.mainThreadRenderer || defaultMainThreadRenderTask
  const pendingIndices: number[] = []
  for (let i = 0; i < tasks.length; i++) {
    if (!results[i]) pendingIndices.push(i)
  }
  if (pendingIndices.length === 0) return

  let completed = results.filter(Boolean).length
  const total = tasks.length
  const workerCount = Math.min(concurrency, pendingIndices.length)
  let cursor = 0
  let firstError: unknown = null

  const runSlot = async () => {
    while (!firstError) {
      if (options.signal?.aborted) {
        firstError = createAbortError()
        return
      }
      const pos = cursor++
      if (pos >= pendingIndices.length) return
      const idx = pendingIndices[pos]
      const task = tasks[idx]
      try {
        const blob = await renderFn(task)
        if (options.signal?.aborted) {
          firstError = createAbortError()
          return
        }
        results[idx] = { filename: task.filename, blob }
        completed++
        options.onProgress?.({
          completed,
          total,
          currentLabel: task.label,
          engine: 'main-thread-pool',
          concurrency: workerCount
        })
        // Yield periodically so progress updates paint smoothly on large SVG/Canvas batches.
        if (task.format === 'svg' || completed % workerCount === 0) {
          await yieldToMainThread()
        }
      } catch (err) {
        firstError = err
        return
      }
    }
  }

  await Promise.all(Array.from({ length: workerCount }, () => runSlot()))
  if (firstError) throw firstError
}

/**
 * Concurrently renders a batch of port panels using a multi-threaded Web Worker pool
 * with OffscreenCanvas 2D (for PNG) or Worker string generation (for SVG), automatically
 * falling back to a bounded main-thread async pool when Workers/OffscreenCanvas are unavailable.
 */
export async function renderPortPanelTasksBatch(
  tasks: readonly PortPanelExportTask[],
  options: RenderPortPanelBatchOptions = {}
): Promise<RenderPortPanelBatchResult> {
  if (tasks.length === 0) {
    return { files: [], engine: 'main-thread-pool', concurrency: 1, totalBytes: 0 }
  }
  if (options.signal?.aborted) {
    throw createAbortError()
  }

  const concurrency = resolvePortPanelConcurrency(tasks.length, options.concurrency)
  const results = new Array<PortPanelRenderedFile | undefined>(tasks.length)
  const needsPng = tasks.some((t) => t.format === 'png')

  const workerCapable =
    options.canUseWorkers !== false &&
    (Boolean(options.workerFactory) ||
      (typeof Worker !== 'undefined' && (!needsPng || isOffscreenCanvas2DSupported())))

  let engine: PortPanelRenderEngine = 'main-thread-pool'
  if (workerCapable) {
    try {
      engine = 'worker-pool'
      await runWithWorkerPool(tasks, results, concurrency, options)
    } catch (err) {
      if (err instanceof WorkerFallbackSignal) {
        engine = 'main-thread-pool'
        await runWithMainThreadPool(tasks, results, concurrency, options)
      } else {
        throw err
      }
    }
  } else {
    await runWithMainThreadPool(tasks, results, concurrency, options)
  }

  const files: PortPanelRenderedFile[] = []
  let totalBytes = 0
  for (let i = 0; i < results.length; i++) {
    const entry = results[i]
    if (!entry) {
      throw new Error(`第 ${i + 1} 张端口面板图渲染结果缺失`)
    }
    files.push(entry)
    totalBytes += entry.blob.size
  }

  return { files, engine, concurrency, totalBytes }
}
