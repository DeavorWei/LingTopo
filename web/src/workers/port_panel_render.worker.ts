import type { DeviceInterface } from '@/types/models'
import { buildPortPanelLayout, type PortPanelViewMode } from '@/utils/port_panel_layout'
import type { PortPanelTheme } from '@/utils/port_panel_naming'
import { isOffscreenCanvas2DSupported, renderPortPanelPngBlobOffscreen } from '@/utils/port_panel_canvas'
import { renderPortPanelSVG } from '@/utils/port_panel_svg'

export interface PortPanelDeviceSnapshot {
  id: string
  category: string
  hostname: string
  vendor: string
  model: string
  form_factor: 'fixed' | 'chassis'
}

export interface PortPanelWorkerRenderRequest {
  type: 'render'
  taskId: number
  device: PortPanelDeviceSnapshot
  ports: DeviceInterface[]
  mode: PortPanelViewMode
  title: string
  theme: PortPanelTheme
  format: 'png' | 'svg'
  scale: number
}

export type PortPanelWorkerRenderResponse =
  | {
      type: 'result'
      taskId: number
      mimeType: 'image/png' | 'image/svg+xml'
      buffer: ArrayBuffer
    }
  | {
      type: 'error'
      taskId: number
      code: 'OFFSCREEN_UNSUPPORTED' | 'RENDER_ERROR'
      error: string
    }

interface WorkerScopeMinimal {
  onmessage: ((event: MessageEvent<PortPanelWorkerRenderRequest>) => void) | null
  postMessage(message: PortPanelWorkerRenderResponse, transfer?: Transferable[]): void
}

const workerScope = self as unknown as WorkerScopeMinimal
const textEncoder = new TextEncoder()
let offscreenSupportedCache: boolean | null = null

function checkOffscreenSupported(): boolean {
  if (offscreenSupportedCache === null) {
    offscreenSupportedCache = isOffscreenCanvas2DSupported()
  }
  return offscreenSupportedCache
}

function toExactArrayBuffer(view: Uint8Array): ArrayBuffer {
  if (view.byteOffset === 0 && view.byteLength === view.buffer.byteLength && view.buffer instanceof ArrayBuffer) {
    return view.buffer
  }
  return view.slice().buffer
}

async function handleRenderRequest(req: PortPanelWorkerRenderRequest): Promise<void> {
  try {
    const layout = buildPortPanelLayout(req.device, req.ports, req.mode)
    if (req.format === 'svg') {
      const rendered = renderPortPanelSVG({
        device: req.device,
        layout,
        title: req.title,
        theme: req.theme
      })
      const buffer = toExactArrayBuffer(textEncoder.encode(rendered.svg))
      workerScope.postMessage(
        {
          type: 'result',
          taskId: req.taskId,
          mimeType: 'image/svg+xml',
          buffer
        },
        [buffer]
      )
      return
    }

    if (!checkOffscreenSupported()) {
      workerScope.postMessage({
        type: 'error',
        taskId: req.taskId,
        code: 'OFFSCREEN_UNSUPPORTED',
        error: '当前浏览器环境不支持 OffscreenCanvas 2D 渲染'
      })
      return
    }

    const blob = await renderPortPanelPngBlobOffscreen(
      {
        device: req.device,
        layout,
        title: req.title,
        theme: req.theme
      },
      req.scale
    )
    const buffer = await blob.arrayBuffer()
    workerScope.postMessage(
      {
        type: 'result',
        taskId: req.taskId,
        mimeType: 'image/png',
        buffer
      },
      [buffer]
    )
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err || '端口面板渲染失败')
    workerScope.postMessage({
      type: 'error',
      taskId: req.taskId,
      code: 'RENDER_ERROR',
      error: message
    })
  }
}

workerScope.onmessage = (event) => {
  const req = event.data
  if (!req || req.type !== 'render') return
  void handleRenderRequest(req)
}
