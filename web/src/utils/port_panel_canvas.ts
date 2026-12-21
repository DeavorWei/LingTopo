import {
  FONT_FAMILY,
  MONO_FONT_FAMILY,
  buildPortPanelScene,
  type PortPanelCellScene,
  type PortPanelPalette,
  type PortPanelScene,
  type RenderPortPanelSceneOptions
} from './port_panel_scene'

export const MAX_CANVAS_DIMENSION = 16384
export const MAX_CANVAS_PIXELS = 67_108_864 // 64M pixels safety ceiling across Chromium/Firefox/WebKit

/** Minimal 2D drawing context surface shared by HTMLCanvasElement, OffscreenCanvas, and unit-test mocks. */
export interface PortPanelCanvas2DContext {
  fillStyle: string | CanvasGradient | CanvasPattern
  strokeStyle: string | CanvasGradient | CanvasPattern
  lineWidth: number
  font: string
  textAlign: CanvasTextAlign
  textBaseline: CanvasTextBaseline
  save(): void
  restore(): void
  scale(x: number, y: number): void
  beginPath(): void
  closePath(): void
  moveTo(x: number, y: number): void
  lineTo(x: number, y: number): void
  arcTo(x1: number, y1: number, x2: number, y2: number, radius: number): void
  fillRect(x: number, y: number, w: number, h: number): void
  fill(): void
  stroke(): void
  setLineDash(segments: number[]): void
  fillText(text: string, x: number, y: number): void
}

/** Clamps requested DPR scale so ultra-wide/tall panels never exceed browser canvas limits. */
export function computeSafeCanvasScale(width: number, height: number, requestedScale: number): number {
  const safeW = Math.max(1, width)
  const safeH = Math.max(1, height)
  let scale = Number.isFinite(requestedScale) && requestedScale > 0 ? requestedScale : 2
  const dimLimit = Math.min(MAX_CANVAS_DIMENSION / safeW, MAX_CANVAS_DIMENSION / safeH)
  if (scale > dimLimit) scale = dimLimit
  const pixelLimit = Math.sqrt(MAX_CANVAS_PIXELS / (safeW * safeH))
  if (scale > pixelLimit) scale = pixelLimit
  return Math.max(0.25, scale)
}

function traceRoundedRect(
  ctx: PortPanelCanvas2DContext,
  x: number,
  y: number,
  width: number,
  height: number,
  radius: number
): void {
  const r = Math.max(0, Math.min(radius, width / 2, height / 2))
  ctx.beginPath()
  if (r === 0) {
    ctx.moveTo(x, y)
    ctx.lineTo(x + width, y)
    ctx.lineTo(x + width, y + height)
    ctx.lineTo(x, y + height)
    ctx.closePath()
    return
  }
  ctx.moveTo(x + r, y)
  ctx.arcTo(x + width, y, x + width, y + height, r)
  ctx.arcTo(x + width, y + height, x, y + height, r)
  ctx.arcTo(x, y + height, x, y, r)
  ctx.arcTo(x, y, x + width, y, r)
  ctx.closePath()
}

function drawRoundedRect(
  ctx: PortPanelCanvas2DContext,
  x: number,
  y: number,
  width: number,
  height: number,
  radius: number,
  fill: string | null,
  stroke?: { color: string; width: number }
): void {
  traceRoundedRect(ctx, x, y, width, height, radius)
  if (fill) {
    ctx.fillStyle = fill
    ctx.fill()
  }
  if (stroke) {
    ctx.strokeStyle = stroke.color
    ctx.lineWidth = stroke.width
    ctx.stroke()
  }
}

function drawPortCell(ctx: PortPanelCanvas2DContext, cell: PortPanelCellScene, pal: PortPanelPalette): void {
  const socketFill = cell.isOccupied ? pal.socketOccupied : pal.socketFree
  const notchFill = cell.isOccupied ? pal.notchOccupied : pal.notchFree

  drawRoundedRect(ctx, cell.x, cell.y, cell.width, cell.height, 4, pal.cellBg, {
    color: pal.cellBorder,
    width: 1.2
  })

  // Port number
  ctx.font = `8.5px ${MONO_FONT_FAMILY}`
  ctx.fillStyle = pal.portNum
  ctx.textAlign = 'center'
  ctx.fillText(cell.numText, cell.x + cell.width / 2, cell.y + 10)

  // Socket body
  drawRoundedRect(ctx, cell.socketX, cell.socketY, cell.socketW, cell.socketH, 2, socketFill)

  // RJ45/SFP notch
  drawRoundedRect(ctx, cell.notchX, cell.notchY, cell.notchW, cell.notchH, cell.notchRx, notchFill)

  // Port rate
  ctx.font = `7.5px ${MONO_FONT_FAMILY}`
  ctx.fillStyle = pal.portRate
  ctx.textAlign = 'center'
  ctx.fillText(cell.rateText, cell.x + cell.width / 2, cell.y + 36)
}

/**
 * Directly paints a PortPanelScene onto a 2D canvas context (OffscreenCanvas in Web Workers
 * or HTMLCanvasElement on the main thread), bypassing SVG XML serialization and DOM parsing.
 */
export function drawPortPanelSceneToCanvas(
  ctx: PortPanelCanvas2DContext,
  scene: PortPanelScene,
  scale = 2
): void {
  const pal = scene.palette
  const pixelW = Math.max(1, Math.round(scene.width * scale))
  const pixelH = Math.max(1, Math.round(scene.height * scale))

  ctx.save()
  // Solid background across full backing store so PNG has no transparent edges
  ctx.fillStyle = pal.cardBg
  ctx.fillRect(0, 0, pixelW, pixelH)

  ctx.scale(scale, scale)
  ctx.textBaseline = 'alphabetic'
  ctx.setLineDash([])

  // Outer card frame
  drawRoundedRect(ctx, 0.5, 0.5, scene.width - 1, scene.height - 1, 10, pal.cardBg, {
    color: pal.cardBorder,
    width: 1
  })

  // Header badge
  drawRoundedRect(ctx, scene.badge.x, scene.badge.y, scene.badge.width, scene.badge.height, 4, pal.badgeBg)
  ctx.font = `700 11px ${FONT_FAMILY}`
  ctx.fillStyle = pal.badgeText
  ctx.textAlign = 'center'
  ctx.fillText(scene.badge.text, scene.badge.textX, scene.badge.textY)

  // Header title
  ctx.font = `700 15px ${FONT_FAMILY}`
  ctx.fillStyle = pal.titleText
  ctx.textAlign = 'left'
  ctx.fillText(scene.title.text, scene.title.x, scene.title.y)

  // Right header: port usage & 2-color legend
  ctx.font = `600 12px ${FONT_FAMILY}`
  ctx.fillStyle = pal.usageText
  ctx.textAlign = 'right'
  ctx.fillText(scene.usage.text, scene.usage.x, scene.usage.y)

  drawRoundedRect(ctx, scene.legendFree.rectX, scene.legendFree.rectY, 14, 9, 2, pal.socketFree)
  ctx.font = `11px ${FONT_FAMILY}`
  ctx.fillStyle = pal.legendText
  ctx.textAlign = 'left'
  ctx.fillText('未插线', scene.legendFree.textX, scene.legendFree.textY)

  drawRoundedRect(ctx, scene.legendOccupied.rectX, scene.legendOccupied.rectY, 14, 9, 2, pal.socketOccupied)
  ctx.fillStyle = pal.legendText
  ctx.fillText('已插线', scene.legendOccupied.textX, scene.legendOccupied.textY)

  // Header divider
  ctx.beginPath()
  ctx.moveTo(scene.headerDivider.x1, scene.headerDivider.y)
  ctx.lineTo(scene.headerDivider.x2, scene.headerDivider.y)
  ctx.strokeStyle = pal.headerDivider
  ctx.lineWidth = 1
  ctx.stroke()

  // Faceplate container
  drawRoundedRect(
    ctx,
    scene.faceplate.x,
    scene.faceplate.y,
    scene.faceplate.width,
    scene.faceplate.height,
    8,
    pal.faceplateBg,
    { color: pal.faceplateBorder, width: 1 }
  )

  // Rows
  for (const row of scene.rows) {
    drawRoundedRect(ctx, row.x, row.y, row.width, row.height, 6, pal.rowBg, {
      color: pal.rowBorder,
      width: 1
    })

    if (row.slotHeader) {
      ctx.font = `700 12px ${FONT_FAMILY}`
      ctx.fillStyle = pal.slotTitle
      ctx.textAlign = 'left'
      ctx.fillText(row.slotHeader.title, row.slotHeader.titleX, row.slotHeader.y)

      ctx.font = `11px ${FONT_FAMILY}`
      ctx.fillStyle = pal.slotSub
      ctx.textAlign = 'right'
      ctx.fillText(row.slotHeader.subText, row.slotHeader.subX, row.slotHeader.y)
    }

    for (const sec of row.sections) {
      if (sec.divider) {
        ctx.save()
        ctx.beginPath()
        if (sec.divider.dashed) ctx.setLineDash([3, 3])
        ctx.moveTo(sec.divider.x, sec.divider.y1)
        ctx.lineTo(sec.divider.x, sec.divider.y2)
        ctx.strokeStyle = pal.sectionDivider
        ctx.lineWidth = 1
        ctx.stroke()
        ctx.restore()
      }

      if (sec.header) {
        ctx.font = `600 10.5px ${FONT_FAMILY}`
        ctx.fillStyle = sec.isOob ? pal.sectionOobTitle : pal.sectionTitle
        ctx.textAlign = 'left'
        ctx.fillText(sec.header.text, sec.header.x, sec.header.y)
      }

      for (const cell of sec.cells) {
        drawPortCell(ctx, cell, pal)
      }
    }
  }

  ctx.restore()
}

export function isOffscreenCanvas2DSupported(): boolean {
  if (typeof OffscreenCanvas === 'undefined') return false
  try {
    const probe = new OffscreenCanvas(1, 1)
    const ctx = probe.getContext('2d')
    const ok = Boolean(ctx) && typeof probe.convertToBlob === 'function'
    probe.width = 0
    probe.height = 0
    return ok
  } catch {
    return false
  }
}

export async function renderPortPanelPngBlobOffscreen(
  opts: RenderPortPanelSceneOptions,
  scale = 2
): Promise<Blob> {
  const scene = buildPortPanelScene(opts)
  const effectiveScale = computeSafeCanvasScale(scene.width, scene.height, scale)
  const canvas = new OffscreenCanvas(
    Math.max(1, Math.round(scene.width * effectiveScale)),
    Math.max(1, Math.round(scene.height * effectiveScale))
  )
  try {
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      throw new Error('OffscreenCanvas 2D 上下文不可用')
    }
    drawPortPanelSceneToCanvas(ctx, scene, effectiveScale)
    return await canvas.convertToBlob({ type: 'image/png' })
  } finally {
    canvas.width = 0
    canvas.height = 0
  }
}

export async function renderPortPanelPngBlobMainCanvas(
  opts: RenderPortPanelSceneOptions,
  scale = 2
): Promise<Blob> {
  if (typeof document === 'undefined') {
    throw new Error('当前环境不支持 Canvas 2D 渲染')
  }
  const scene = buildPortPanelScene(opts)
  const effectiveScale = computeSafeCanvasScale(scene.width, scene.height, scale)
  const canvas = document.createElement('canvas')
  canvas.width = Math.max(1, Math.round(scene.width * effectiveScale))
  canvas.height = Math.max(1, Math.round(scene.height * effectiveScale))
  try {
    const ctx = canvas.getContext('2d')
    if (!ctx) {
      throw new Error('浏览器不支持 Canvas 2D 渲染')
    }
    drawPortPanelSceneToCanvas(ctx, scene, effectiveScale)
    return await canvasToPngBlob(canvas)
  } finally {
    canvas.width = 0
    canvas.height = 0
  }
}

export function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => {
    if (typeof canvas.toBlob === 'function') {
      canvas.toBlob((blob) => {
        if (blob && blob.size > 0) {
          resolve(blob)
          return
        }
        try {
          resolve(dataUrlToBlob(canvas.toDataURL('image/png')))
        } catch (err) {
          reject(err)
        }
      }, 'image/png')
      return
    }
    try {
      resolve(dataUrlToBlob(canvas.toDataURL('image/png')))
    } catch (err) {
      reject(err)
    }
  })
}

export function dataUrlToBlob(dataUrl: string): Blob {
  const commaIdx = dataUrl.indexOf(',')
  const header = commaIdx >= 0 ? dataUrl.slice(0, commaIdx) : ''
  const b64 = commaIdx >= 0 ? dataUrl.slice(commaIdx + 1) : dataUrl
  const mimeMatch = header.match(/data:([^;]+)/i)
  const mimeType = mimeMatch?.[1] || 'image/png'
  const binary = atob(b64)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i)
  }
  return new Blob([bytes], { type: mimeType })
}
