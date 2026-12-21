import type { PortPanelTheme } from './port_panel_naming'
import {
  FONT_FAMILY,
  MONO_FONT_FAMILY,
  buildPortPanelScene,
  getPortPanelPalette,
  type PortPanelCellScene,
  type PortPanelPalette,
  type RenderPortPanelSceneOptions
} from './port_panel_scene'
import { canvasToPngBlob, computeSafeCanvasScale } from './port_panel_canvas'

function escapeXml(text: string): string {
  return String(text || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

function renderPortCellSvg(cell: PortPanelCellScene, pal: PortPanelPalette): string {
  const socketFill = cell.isOccupied ? pal.socketOccupied : pal.socketFree
  const notchFill = cell.isOccupied ? pal.notchOccupied : pal.notchFree
  const numText = escapeXml(cell.numText)
  const rateText = escapeXml(cell.rateText)

  const notch = `<rect x="${cell.notchX}" y="${cell.notchY}" width="${cell.notchW}" height="${cell.notchH}" rx="${cell.notchRx}" fill="${notchFill}" />`

  return [
    `<g class="port-cell ${cell.isOccupied ? 'st-occupied' : 'st-free'}">`,
    `<rect x="${cell.x}" y="${cell.y}" width="${cell.width}" height="${cell.height}" rx="4" fill="${pal.cellBg}" stroke="${pal.cellBorder}" stroke-width="1.2" />`,
    `<text x="${cell.x + cell.width / 2}" y="${cell.y + 10}" text-anchor="middle" font-family="${MONO_FONT_FAMILY}" font-size="8.5" fill="${pal.portNum}">${numText}</text>`,
    `<rect class="port-socket" x="${cell.socketX}" y="${cell.socketY}" width="${cell.socketW}" height="${cell.socketH}" rx="2" fill="${socketFill}" />`,
    notch,
    `<text x="${cell.x + cell.width / 2}" y="${cell.y + 36}" text-anchor="middle" font-family="${MONO_FONT_FAMILY}" font-size="7.5" fill="${pal.portRate}">${rateText}</text>`,
    `</g>`
  ].join('')
}

export type RenderPortPanelSvgOptions = RenderPortPanelSceneOptions

export interface RenderedPortPanelSvg {
  svg: string
  width: number
  height: number
}

/**
 * Generates a crisp, self-contained vector SVG of the device's port faceplate.
 * Supports light (default) and dark themes while keeping strictly two port status colors:
 * grey for free and blue (#2563eb) for occupied.
 */
export function renderPortPanelSVG(opts: RenderPortPanelSvgOptions): RenderedPortPanelSvg {
  const scene = buildPortPanelScene(opts)
  const pal = scene.palette

  const parts: string[] = []
  parts.push(
    `<svg xmlns="http://www.w3.org/2000/svg" data-theme="${scene.theme}" width="${scene.width}" height="${scene.height}" viewBox="0 0 ${scene.width} ${scene.height}">`
  )

  // Outer card background
  parts.push(
    `<rect x="0.5" y="0.5" width="${scene.width - 1}" height="${scene.height - 1}" rx="10" fill="${pal.cardBg}" stroke="${pal.cardBorder}" stroke-width="1" />`
  )

  // Header bar
  parts.push(
    `<rect x="${scene.badge.x}" y="${scene.badge.y}" width="${scene.badge.width}" height="${scene.badge.height}" rx="4" fill="${pal.badgeBg}" />`,
    `<text x="${scene.badge.textX}" y="${scene.badge.textY}" text-anchor="middle" font-family="${FONT_FAMILY}" font-size="11" font-weight="700" fill="${pal.badgeText}">${escapeXml(scene.badge.text)}</text>`,
    `<text x="${scene.title.x}" y="${scene.title.y}" font-family="${FONT_FAMILY}" font-size="15" font-weight="700" fill="${pal.titleText}">${escapeXml(scene.title.text)}</text>`
  )

  // Right header: 2-color legend + port usage count
  parts.push(
    `<text x="${scene.usage.x}" y="${scene.usage.y}" text-anchor="end" font-family="${FONT_FAMILY}" font-size="12" font-weight="600" fill="${pal.usageText}">${escapeXml(scene.usage.text)}</text>`,
    `<rect x="${scene.legendFree.rectX}" y="${scene.legendFree.rectY}" width="14" height="9" rx="2" fill="${pal.socketFree}" />`,
    `<text x="${scene.legendFree.textX}" y="${scene.legendFree.textY}" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.legendText}">未插线</text>`,
    `<rect x="${scene.legendOccupied.rectX}" y="${scene.legendOccupied.rectY}" width="14" height="9" rx="2" fill="${pal.socketOccupied}" />`,
    `<text x="${scene.legendOccupied.textX}" y="${scene.legendOccupied.textY}" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.legendText}">已插线</text>`
  )

  // Header divider
  parts.push(
    `<line x1="${scene.headerDivider.x1}" y1="${scene.headerDivider.y}" x2="${scene.headerDivider.x2}" y2="${scene.headerDivider.y}" stroke="${pal.headerDivider}" stroke-width="1" />`
  )

  // Faceplate container
  parts.push(
    `<rect x="${scene.faceplate.x}" y="${scene.faceplate.y}" width="${scene.faceplate.width}" height="${scene.faceplate.height}" rx="8" fill="${pal.faceplateBg}" stroke="${pal.faceplateBorder}" stroke-width="1" />`
  )

  // Rows
  for (const row of scene.rows) {
    parts.push(
      `<rect x="${row.x}" y="${row.y}" width="${row.width}" height="${row.height}" rx="6" fill="${pal.rowBg}" stroke="${pal.rowBorder}" stroke-width="1" />`
    )

    if (row.slotHeader) {
      parts.push(
        `<text x="${row.slotHeader.titleX}" y="${row.slotHeader.y}" font-family="${FONT_FAMILY}" font-size="12" font-weight="700" fill="${pal.slotTitle}">${escapeXml(row.slotHeader.title)}</text>`,
        `<text x="${row.slotHeader.subX}" y="${row.slotHeader.y}" text-anchor="end" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.slotSub}">${escapeXml(row.slotHeader.subText)}</text>`
      )
    }

    for (const sec of row.sections) {
      if (sec.divider) {
        parts.push(
          `<line x1="${sec.divider.x}" y1="${sec.divider.y1}" x2="${sec.divider.x}" y2="${sec.divider.y2}" stroke="${pal.sectionDivider}" stroke-width="1" stroke-dasharray="${sec.divider.dashed ? '3 3' : ''}" />`
        )
      }

      if (sec.header) {
        parts.push(
          `<text x="${sec.header.x}" y="${sec.header.y}" font-family="${FONT_FAMILY}" font-size="10.5" font-weight="600" fill="${sec.isOob ? pal.sectionOobTitle : pal.sectionTitle}">${escapeXml(sec.header.text)}</text>`
        )
      }

      for (const cell of sec.cells) {
        parts.push(renderPortCellSvg(cell, pal))
      }
    }
  }

  parts.push('</svg>')
  return {
    svg: parts.join(''),
    width: scene.width,
    height: scene.height
  }
}

export function utf8ToBase64(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  const chunk = 0x8000
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk))
  }
  return btoa(binary)
}

function renderSvgImageToCanvas(
  svg: string,
  width: number,
  height: number,
  scale: number,
  theme: PortPanelTheme
): Promise<HTMLCanvasElement> {
  return new Promise((resolve, reject) => {
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const img = new Image()
    const pal = getPortPanelPalette(theme)
    const effectiveScale = computeSafeCanvasScale(width, height, scale)
    const paint = () => {
      const canvas = document.createElement('canvas')
      try {
        canvas.width = Math.max(1, Math.round(width * effectiveScale))
        canvas.height = Math.max(1, Math.round(height * effectiveScale))
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          canvas.width = 0
          canvas.height = 0
          reject(new Error('浏览器不支持 Canvas 2D 渲染'))
          return
        }
        ctx.fillStyle = pal.cardBg
        ctx.fillRect(0, 0, canvas.width, canvas.height)
        ctx.scale(effectiveScale, effectiveScale)
        ctx.drawImage(img, 0, 0, width, height)
        resolve(canvas)
      } catch (err) {
        canvas.width = 0
        canvas.height = 0
        reject(err)
      } finally {
        URL.revokeObjectURL(url)
      }
    }
    img.onload = () => {
      if (typeof img.decode === 'function') {
        img.decode().then(paint, paint)
      } else {
        paint()
      }
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('端口面板 SVG 转 PNG 失败'))
    }
    img.src = url
  })
}

export async function svgToPngBlob(
  svg: string,
  width: number,
  height: number,
  scale = 2,
  theme: PortPanelTheme = 'light'
): Promise<Blob> {
  const canvas = await renderSvgImageToCanvas(svg, width, height, scale, theme)
  try {
    return await canvasToPngBlob(canvas)
  } finally {
    canvas.width = 0
    canvas.height = 0
  }
}

export async function svgToPngDataUrl(
  svg: string,
  width: number,
  height: number,
  scale = 2,
  theme: PortPanelTheme = 'light'
): Promise<string> {
  const canvas = await renderSvgImageToCanvas(svg, width, height, scale, theme)
  try {
    return canvas.toDataURL('image/png')
  } finally {
    canvas.width = 0
    canvas.height = 0
  }
}

export function triggerDataDownload(urlOrBlob: string | Blob, filename: string): void {
  const isBlob = typeof urlOrBlob !== 'string'
  const url = isBlob ? URL.createObjectURL(urlOrBlob) : urlOrBlob
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  if (isBlob) {
    setTimeout(() => URL.revokeObjectURL(url), 2000)
  }
}
