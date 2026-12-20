import type { DeviceInterface, ProjectDevice } from '@/types/models'
import {
  shortPortIndex,
  shortPortRate,
  type PortPanelLayout,
  type PortPanelRow,
  type PortPanelSection
} from './port_panel_layout'
import type { PortPanelTheme } from './port_panel_naming'

interface PortPanelPalette {
  cardBg: string
  cardBorder: string
  badgeBg: string
  badgeText: string
  titleText: string
  usageText: string
  legendText: string
  headerDivider: string
  faceplateBg: string
  faceplateBorder: string
  rowBg: string
  rowBorder: string
  slotTitle: string
  slotSub: string
  sectionTitle: string
  sectionOobTitle: string
  sectionDivider: string
  cellBg: string
  cellBorder: string
  portNum: string
  portRate: string
  socketFree: string
  socketOccupied: string
  notchFree: string
  notchOccupied: string
}

const LIGHT_PALETTE: PortPanelPalette = {
  cardBg: '#ffffff',
  cardBorder: '#cbd5e1',
  badgeBg: '#dbeafe',
  badgeText: '#1d4ed8',
  titleText: '#0f172a',
  usageText: '#334155',
  legendText: '#475569',
  headerDivider: '#e2e8f0',
  faceplateBg: '#f1f5f9',
  faceplateBorder: '#cbd5e1',
  rowBg: '#ffffff',
  rowBorder: '#cbd5e1',
  slotTitle: '#0f172a',
  slotSub: '#64748b',
  sectionTitle: '#334155',
  sectionOobTitle: '#1d4ed8',
  sectionDivider: '#cbd5e1',
  cellBg: '#f8fafc',
  cellBorder: '#cbd5e1',
  portNum: '#334155',
  portRate: '#64748b',
  socketFree: '#94a3b8',
  socketOccupied: '#2563eb',
  notchFree: 'rgba(15,23,42,0.28)',
  notchOccupied: 'rgba(15,23,42,0.45)'
}

const DARK_PALETTE: PortPanelPalette = {
  cardBg: '#0f172a',
  cardBorder: '#334155',
  badgeBg: '#1e3a8a',
  badgeText: '#93c5fd',
  titleText: '#f8fafc',
  usageText: '#cbd5e1',
  legendText: '#94a3b8',
  headerDivider: '#1e293b',
  faceplateBg: '#1e293b',
  faceplateBorder: '#334155',
  rowBg: '#0f172a',
  rowBorder: '#334155',
  slotTitle: '#e2e8f0',
  slotSub: '#94a3b8',
  sectionTitle: '#cbd5e1',
  sectionOobTitle: '#93c5fd',
  sectionDivider: '#334155',
  cellBg: '#1e293b',
  cellBorder: '#334155',
  portNum: '#cbd5e1',
  portRate: '#94a3b8',
  socketFree: '#334155',
  socketOccupied: '#2563eb',
  notchFree: 'rgba(15,23,42,0.55)',
  notchOccupied: 'rgba(15,23,42,0.55)'
}

const FONT_FAMILY =
  "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif"
const MONO_FONT_FAMILY =
  "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Microsoft YaHei', monospace"

function escapeXml(text: string): string {
  return String(text || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

/** Approximates pixel width for CJK + ASCII mixed strings so SVG sizing never clips titles. */
function estimateTextWidth(text: string, fontSize: number): number {
  let units = 0
  for (const ch of text || '') {
    units += ch.charCodeAt(0) > 127 ? 1.05 : 0.6
  }
  return Math.ceil(units * fontSize)
}

const OUTER_PAD = 18
const HEADER_HEIGHT = 50
const FACEPLATE_PAD = 14
const ROW_PAD_X = 14
const ROW_PAD_TOP = 10
const ROW_PAD_BOTTOM = 12
const ROW_GAP = 12
const SLOT_HDR_HEIGHT = 22
const SECTION_HDR_HEIGHT = 18
const SECTION_DIVIDER_GAP = 16
const CELL_W = 36
const CELL_H = 40
const CELL_GAP_X = 5
const CELL_GAP_Y = 5

function measureSectionWidth(section: PortPanelSection): number {
  const cols = Math.max(1, section.columnCount)
  const matrixW = cols * CELL_W + (cols - 1) * CELL_GAP_X
  const hdrW = estimateTextWidth(`${section.title} (${section.total}口)`, 10.5) + 8
  return Math.max(matrixW, hdrW)
}

function measureRowInnerWidth(row: PortPanelRow): number {
  if (row.sections.length === 0) return 240
  let total = 0
  row.sections.forEach((sec, idx) => {
    total += measureSectionWidth(sec)
    if (idx > 0) total += SECTION_DIVIDER_GAP
  })
  return total
}

function measureRowHeight(row: PortPanelRow): number {
  const hasBottomRow = row.sections.some((s) => s.rows[1].length > 0)
  const matrixH = hasBottomRow ? CELL_H * 2 + CELL_GAP_Y : CELL_H
  const slotTitleH = row.isChassisSlot || row.isOobRow ? SLOT_HDR_HEIGHT : 0
  const showSecHdr = row.sections.length > 1 || (!row.isChassisSlot && !row.isOobRow)
  const secHdrH = showSecHdr ? SECTION_HDR_HEIGHT : 0
  return ROW_PAD_TOP + slotTitleH + secHdrH + matrixH + ROW_PAD_BOTTOM
}

function renderPortCellSvg(p: DeviceInterface, x: number, y: number, pal: PortPanelPalette): string {
  const isOccupied = Boolean(p.occupied_link_id)
  const socketFill = isOccupied ? pal.socketOccupied : pal.socketFree
  const notchFill = isOccupied ? pal.notchOccupied : pal.notchFree
  const numText = escapeXml(shortPortIndex(p.port_name))
  const rateText = escapeXml(shortPortRate(p.port_rate))
  const isRj45 = (p.connector || '').toUpperCase() === 'RJ45'

  const sx = x + 7
  const sy = y + 14
  const sw = 22
  const sh = 13

  const notch = isRj45
    ? `<rect x="${sx + 6}" y="${sy + 1}" width="10" height="3" rx="0.8" fill="${notchFill}" />`
    : `<rect x="${sx + 4}" y="${sy + 2}" width="14" height="2.2" rx="0.6" fill="${notchFill}" />`

  return [
    `<g class="port-cell ${isOccupied ? 'st-occupied' : 'st-free'}">`,
    `<rect x="${x}" y="${y}" width="${CELL_W}" height="${CELL_H}" rx="4" fill="${pal.cellBg}" stroke="${pal.cellBorder}" stroke-width="1.2" />`,
    `<text x="${x + CELL_W / 2}" y="${y + 10}" text-anchor="middle" font-family="${MONO_FONT_FAMILY}" font-size="8.5" fill="${pal.portNum}">${numText}</text>`,
    `<rect class="port-socket" x="${sx}" y="${sy}" width="${sw}" height="${sh}" rx="2" fill="${socketFill}" />`,
    notch,
    `<text x="${x + CELL_W / 2}" y="${y + 36}" text-anchor="middle" font-family="${MONO_FONT_FAMILY}" font-size="7.5" fill="${pal.portRate}">${rateText}</text>`,
    `</g>`
  ].join('')
}

export interface RenderPortPanelSvgOptions {
  device: Pick<ProjectDevice, 'category' | 'hostname' | 'vendor' | 'model'>
  layout: PortPanelLayout
  title: string
  theme?: PortPanelTheme
}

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
  const { device, layout, title } = opts
  const theme: PortPanelTheme = opts.theme === 'dark' ? 'dark' : 'light'
  const pal = theme === 'dark' ? DARK_PALETTE : LIGHT_PALETTE
  const badgeText = device.category || 'Device'
  const badgeW = Math.max(46, estimateTextWidth(badgeText, 11) + 16)
  const titleW = estimateTextWidth(title, 15)
  const usageText = `端口占用 ${layout.occupiedPorts} / ${layout.totalPorts}`
  const rightMetaW = estimateTextWidth(usageText, 12) + 136
  const headerMinW = OUTER_PAD * 2 + badgeW + 10 + titleW + 24 + rightMetaW

  let maxRowInnerW = 320
  for (const row of layout.rows) {
    maxRowInnerW = Math.max(maxRowInnerW, measureRowInnerWidth(row))
  }
  const faceplateMinW = OUTER_PAD * 2 + FACEPLATE_PAD * 2 + ROW_PAD_X * 2 + maxRowInnerW
  const svgWidth = Math.max(640, headerMinW, faceplateMinW)

  const rowHeights = layout.rows.map((r) => measureRowHeight(r))
  const faceplateInnerH =
    rowHeights.length > 0
      ? rowHeights.reduce((sum, h) => sum + h, 0) + ROW_GAP * (rowHeights.length - 1)
      : 64
  const faceplateH = FACEPLATE_PAD * 2 + faceplateInnerH
  const svgHeight = OUTER_PAD + HEADER_HEIGHT + 10 + faceplateH + OUTER_PAD

  const parts: string[] = []
  parts.push(
    `<svg xmlns="http://www.w3.org/2000/svg" data-theme="${theme}" width="${svgWidth}" height="${svgHeight}" viewBox="0 0 ${svgWidth} ${svgHeight}">`
  )

  // Outer card background
  parts.push(
    `<rect x="0.5" y="0.5" width="${svgWidth - 1}" height="${svgHeight - 1}" rx="10" fill="${pal.cardBg}" stroke="${pal.cardBorder}" stroke-width="1" />`
  )

  // Header bar
  const headerCenterY = OUTER_PAD + HEADER_HEIGHT / 2
  const badgeX = OUTER_PAD
  const badgeY = headerCenterY - 11
  parts.push(
    `<rect x="${badgeX}" y="${badgeY}" width="${badgeW}" height="22" rx="4" fill="${pal.badgeBg}" />`,
    `<text x="${badgeX + badgeW / 2}" y="${headerCenterY + 4}" text-anchor="middle" font-family="${FONT_FAMILY}" font-size="11" font-weight="700" fill="${pal.badgeText}">${escapeXml(badgeText)}</text>`,
    `<text x="${badgeX + badgeW + 10}" y="${headerCenterY + 5}" font-family="${FONT_FAMILY}" font-size="15" font-weight="700" fill="${pal.titleText}">${escapeXml(title)}</text>`
  )

  // Right header: 2-color legend + port usage count
  const rightEdge = svgWidth - OUTER_PAD
  const legendOccupiedX = rightEdge - 56
  const legendFreeX = legendOccupiedX - 66
  const usageRightX = legendFreeX - 18

  parts.push(
    `<text x="${usageRightX}" y="${headerCenterY + 4}" text-anchor="end" font-family="${FONT_FAMILY}" font-size="12" font-weight="600" fill="${pal.usageText}">${escapeXml(usageText)}</text>`,
    `<rect x="${legendFreeX}" y="${headerCenterY - 5}" width="14" height="9" rx="2" fill="${pal.socketFree}" />`,
    `<text x="${legendFreeX + 18}" y="${headerCenterY + 3.5}" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.legendText}">未插线</text>`,
    `<rect x="${legendOccupiedX}" y="${headerCenterY - 5}" width="14" height="9" rx="2" fill="${pal.socketOccupied}" />`,
    `<text x="${legendOccupiedX + 18}" y="${headerCenterY + 3.5}" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.legendText}">已插线</text>`
  )

  // Header divider
  const dividerY = OUTER_PAD + HEADER_HEIGHT + 2
  parts.push(
    `<line x1="${OUTER_PAD}" y1="${dividerY}" x2="${svgWidth - OUTER_PAD}" y2="${dividerY}" stroke="${pal.headerDivider}" stroke-width="1" />`
  )

  // Faceplate container
  const fpX = OUTER_PAD
  const fpY = OUTER_PAD + HEADER_HEIGHT + 10
  const fpW = svgWidth - OUTER_PAD * 2
  parts.push(
    `<rect x="${fpX}" y="${fpY}" width="${fpW}" height="${faceplateH}" rx="8" fill="${pal.faceplateBg}" stroke="${pal.faceplateBorder}" stroke-width="1" />`
  )

  // Rows
  let curY = fpY + FACEPLATE_PAD
  const rowX = fpX + FACEPLATE_PAD
  const rowW = fpW - FACEPLATE_PAD * 2

  layout.rows.forEach((row, rIdx) => {
    const rowH = rowHeights[rIdx]
    parts.push(
      `<rect x="${rowX}" y="${curY}" width="${rowW}" height="${rowH}" rx="6" fill="${pal.rowBg}" stroke="${pal.rowBorder}" stroke-width="1" />`
    )

    let innerY = curY + ROW_PAD_TOP
    if (row.isChassisSlot || row.isOobRow) {
      parts.push(
        `<text x="${rowX + ROW_PAD_X}" y="${innerY + 13}" font-family="${FONT_FAMILY}" font-size="12" font-weight="700" fill="${pal.slotTitle}">${escapeXml(row.title)}</text>`,
        `<text x="${rowX + rowW - ROW_PAD_X}" y="${innerY + 13}" text-anchor="end" font-family="${FONT_FAMILY}" font-size="11" fill="${pal.slotSub}">${row.free} 空闲 / ${row.total} 口</text>`
      )
      innerY += SLOT_HDR_HEIGHT
    }

    const showSecHdr = row.sections.length > 1 || (!row.isChassisSlot && !row.isOobRow)
    const hasBottomRow = row.sections.some((s) => s.rows[1].length > 0)
    const matrixHeight = hasBottomRow ? CELL_H * 2 + CELL_GAP_Y : CELL_H
    let secX = rowX + ROW_PAD_X

    row.sections.forEach((sec, sIdx) => {
      if (sIdx > 0) {
        const divX = secX - SECTION_DIVIDER_GAP / 2
        const divTop = innerY + 2
        const divBottom = innerY + (showSecHdr ? SECTION_HDR_HEIGHT : 0) + matrixHeight
        parts.push(
          `<line x1="${divX}" y1="${divTop}" x2="${divX}" y2="${divBottom}" stroke="${pal.sectionDivider}" stroke-width="1" stroke-dasharray="${sec.isOob ? '3 3' : ''}" />`
        )
      }

      const secW = measureSectionWidth(sec)
      let cellStartY = innerY
      if (showSecHdr) {
        const secLabel = `${sec.title} (${sec.total}口)`
        parts.push(
          `<text x="${secX}" y="${innerY + 11}" font-family="${FONT_FAMILY}" font-size="10.5" font-weight="600" fill="${sec.isOob ? pal.sectionOobTitle : pal.sectionTitle}">${escapeXml(secLabel)}</text>`
        )
        cellStartY += SECTION_HDR_HEIGHT
      }

      sec.rows[0].forEach((p, colIdx) => {
        const cx = secX + colIdx * (CELL_W + CELL_GAP_X)
        parts.push(renderPortCellSvg(p, cx, cellStartY, pal))
      })
      sec.rows[1].forEach((p, colIdx) => {
        const cx = secX + colIdx * (CELL_W + CELL_GAP_X)
        parts.push(renderPortCellSvg(p, cx, cellStartY + CELL_H + CELL_GAP_Y, pal))
      })

      secX += secW + SECTION_DIVIDER_GAP
    })

    curY += rowH + ROW_GAP
  })

  parts.push('</svg>')
  return {
    svg: parts.join(''),
    width: svgWidth,
    height: svgHeight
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

export function svgToPngDataUrl(
  svg: string,
  width: number,
  height: number,
  scale = 2,
  theme: PortPanelTheme = 'light'
): Promise<string> {
  return new Promise((resolve, reject) => {
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const img = new Image()
    img.onload = () => {
      try {
        const canvas = document.createElement('canvas')
        canvas.width = Math.max(1, Math.round(width * scale))
        canvas.height = Math.max(1, Math.round(height * scale))
        const ctx = canvas.getContext('2d')
        if (!ctx) {
          reject(new Error('浏览器不支持 Canvas 2D 渲染'))
          return
        }
        ctx.fillStyle = theme === 'dark' ? DARK_PALETTE.cardBg : LIGHT_PALETTE.cardBg
        ctx.fillRect(0, 0, canvas.width, canvas.height)
        ctx.scale(scale, scale)
        ctx.drawImage(img, 0, 0, width, height)
        resolve(canvas.toDataURL('image/png'))
      } catch (err) {
        reject(err)
      } finally {
        URL.revokeObjectURL(url)
      }
    }
    img.onerror = () => {
      URL.revokeObjectURL(url)
      reject(new Error('端口面板 SVG 转 PNG 失败'))
    }
    img.src = url
  })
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
