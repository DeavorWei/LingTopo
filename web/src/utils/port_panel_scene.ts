import type { DeviceInterface, ProjectDevice } from '@/types/models'
import {
  shortPortIndex,
  shortPortRate,
  type PortPanelLayout,
  type PortPanelRow,
  type PortPanelSection
} from './port_panel_layout'
import type { PortPanelTheme } from './port_panel_naming'

export interface PortPanelPalette {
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

export const LIGHT_PALETTE: PortPanelPalette = {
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

export const DARK_PALETTE: PortPanelPalette = {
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

export const FONT_FAMILY =
  "-apple-system, BlinkMacSystemFont, 'Segoe UI', 'PingFang SC', 'Microsoft YaHei', sans-serif"
export const MONO_FONT_FAMILY =
  "ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Microsoft YaHei', monospace"

export const OUTER_PAD = 18
export const HEADER_HEIGHT = 50
export const FACEPLATE_PAD = 14
export const ROW_PAD_X = 14
export const ROW_PAD_TOP = 10
export const ROW_PAD_BOTTOM = 12
export const ROW_GAP = 12
export const SLOT_HDR_HEIGHT = 22
export const SECTION_HDR_HEIGHT = 18
export const SECTION_DIVIDER_GAP = 16
export const CELL_W = 36
export const CELL_H = 40
export const CELL_GAP_X = 5
export const CELL_GAP_Y = 5

export function getPortPanelPalette(theme: PortPanelTheme): PortPanelPalette {
  return theme === 'dark' ? DARK_PALETTE : LIGHT_PALETTE
}

/** Approximates pixel width for CJK + ASCII mixed strings so sizing never clips titles. */
export function estimateTextWidth(text: string, fontSize: number): number {
  let units = 0
  for (const ch of text || '') {
    units += ch.charCodeAt(0) > 127 ? 1.05 : 0.6
  }
  return Math.ceil(units * fontSize)
}

export function measureSectionWidth(section: PortPanelSection): number {
  const cols = Math.max(1, section.columnCount)
  const matrixW = cols * CELL_W + (cols - 1) * CELL_GAP_X
  const hdrW = estimateTextWidth(`${section.title} (${section.total}口)`, 10.5) + 8
  return Math.max(matrixW, hdrW)
}

export function measureRowInnerWidth(row: PortPanelRow): number {
  if (row.sections.length === 0) return 240
  let total = 0
  row.sections.forEach((sec, idx) => {
    total += measureSectionWidth(sec)
    if (idx > 0) total += SECTION_DIVIDER_GAP
  })
  return total
}

export function measureRowHeight(row: PortPanelRow): number {
  const hasBottomRow = row.sections.some((s) => s.rows[1].length > 0)
  const matrixH = hasBottomRow ? CELL_H * 2 + CELL_GAP_Y : CELL_H
  const slotTitleH = row.isChassisSlot || row.isOobRow ? SLOT_HDR_HEIGHT : 0
  const showSecHdr = row.sections.length > 1 || (!row.isChassisSlot && !row.isOobRow)
  const secHdrH = showSecHdr ? SECTION_HDR_HEIGHT : 0
  return ROW_PAD_TOP + slotTitleH + secHdrH + matrixH + ROW_PAD_BOTTOM
}

export interface RenderPortPanelSceneOptions {
  device: Pick<ProjectDevice, 'category' | 'hostname' | 'vendor' | 'model'>
  layout: PortPanelLayout
  title: string
  theme?: PortPanelTheme
}

export interface PortPanelCellScene {
  x: number
  y: number
  width: number
  height: number
  isOccupied: boolean
  isRj45: boolean
  numText: string
  rateText: string
  socketX: number
  socketY: number
  socketW: number
  socketH: number
  notchX: number
  notchY: number
  notchW: number
  notchH: number
  notchRx: number
}

export interface PortPanelSectionScene {
  x: number
  width: number
  isOob: boolean
  divider: { x: number; y1: number; y2: number; dashed: boolean } | null
  header: { x: number; y: number; text: string } | null
  cells: PortPanelCellScene[]
}

export interface PortPanelRowScene {
  x: number
  y: number
  width: number
  height: number
  slotHeader: {
    titleX: number
    subX: number
    y: number
    title: string
    subText: string
  } | null
  sections: PortPanelSectionScene[]
}

export interface PortPanelScene {
  theme: PortPanelTheme
  palette: PortPanelPalette
  width: number
  height: number
  headerCenterY: number
  badge: { x: number; y: number; width: number; height: number; text: string; textX: number; textY: number }
  title: { x: number; y: number; text: string }
  usage: { x: number; y: number; text: string }
  legendFree: { rectX: number; rectY: number; textX: number; textY: number }
  legendOccupied: { rectX: number; rectY: number; textX: number; textY: number }
  headerDivider: { x1: number; y: number; x2: number }
  faceplate: { x: number; y: number; width: number; height: number }
  rows: PortPanelRowScene[]
}

function buildPortCellScene(p: DeviceInterface, x: number, y: number): PortPanelCellScene {
  const isOccupied = Boolean(p.occupied_link_id)
  const isRj45 = (p.connector || '').toUpperCase() === 'RJ45'
  const socketX = x + 7
  const socketY = y + 14
  const socketW = 22
  const socketH = 13

  return {
    x,
    y,
    width: CELL_W,
    height: CELL_H,
    isOccupied,
    isRj45,
    numText: shortPortIndex(p.port_name),
    rateText: shortPortRate(p.port_rate),
    socketX,
    socketY,
    socketW,
    socketH,
    notchX: isRj45 ? socketX + 6 : socketX + 4,
    notchY: isRj45 ? socketY + 1 : socketY + 2,
    notchW: isRj45 ? 10 : 14,
    notchH: isRj45 ? 3 : 2.2,
    notchRx: isRj45 ? 0.8 : 0.6
  }
}

/**
 * Single source of truth for port panel geometry, colors, and typography.
 * Shared by both the vector SVG exporter and the OffscreenCanvas/Canvas2D renderer
 * so exported PNGs and SVGs stay pixel-aligned without style drift.
 */
export function buildPortPanelScene(opts: RenderPortPanelSceneOptions): PortPanelScene {
  const { device, layout, title } = opts
  const theme: PortPanelTheme = opts.theme === 'dark' ? 'dark' : 'light'
  const palette = getPortPanelPalette(theme)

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
  const width = Math.max(640, headerMinW, faceplateMinW)

  const rowHeights = layout.rows.map((r) => measureRowHeight(r))
  const faceplateInnerH =
    rowHeights.length > 0
      ? rowHeights.reduce((sum, h) => sum + h, 0) + ROW_GAP * (rowHeights.length - 1)
      : 64
  const faceplateH = FACEPLATE_PAD * 2 + faceplateInnerH
  const height = OUTER_PAD + HEADER_HEIGHT + 10 + faceplateH + OUTER_PAD

  const headerCenterY = OUTER_PAD + HEADER_HEIGHT / 2
  const badgeX = OUTER_PAD
  const badgeY = headerCenterY - 11

  const rightEdge = width - OUTER_PAD
  const legendOccupiedX = rightEdge - 56
  const legendFreeX = legendOccupiedX - 66
  const usageRightX = legendFreeX - 18

  const dividerY = OUTER_PAD + HEADER_HEIGHT + 2
  const fpX = OUTER_PAD
  const fpY = OUTER_PAD + HEADER_HEIGHT + 10
  const fpW = width - OUTER_PAD * 2

  let curY = fpY + FACEPLATE_PAD
  const rowX = fpX + FACEPLATE_PAD
  const rowW = fpW - FACEPLATE_PAD * 2

  const rows: PortPanelRowScene[] = layout.rows.map((row, rIdx) => {
    const rowH = rowHeights[rIdx]
    let innerY = curY + ROW_PAD_TOP
    let slotHeader: PortPanelRowScene['slotHeader'] = null
    if (row.isChassisSlot || row.isOobRow) {
      slotHeader = {
        titleX: rowX + ROW_PAD_X,
        subX: rowX + rowW - ROW_PAD_X,
        y: innerY + 13,
        title: row.title,
        subText: `${row.free} 空闲 / ${row.total} 口`
      }
      innerY += SLOT_HDR_HEIGHT
    }

    const showSecHdr = row.sections.length > 1 || (!row.isChassisSlot && !row.isOobRow)
    const hasBottomRow = row.sections.some((s) => s.rows[1].length > 0)
    const matrixHeight = hasBottomRow ? CELL_H * 2 + CELL_GAP_Y : CELL_H
    let secX = rowX + ROW_PAD_X

    const sections: PortPanelSectionScene[] = row.sections.map((sec, sIdx) => {
      const divider =
        sIdx > 0
          ? {
              x: secX - SECTION_DIVIDER_GAP / 2,
              y1: innerY + 2,
              y2: innerY + (showSecHdr ? SECTION_HDR_HEIGHT : 0) + matrixHeight,
              dashed: sec.isOob
            }
          : null

      const secW = measureSectionWidth(sec)
      let cellStartY = innerY
      let header: PortPanelSectionScene['header'] = null
      if (showSecHdr) {
        header = {
          x: secX,
          y: innerY + 11,
          text: `${sec.title} (${sec.total}口)`
        }
        cellStartY += SECTION_HDR_HEIGHT
      }

      const cells: PortPanelCellScene[] = []
      sec.rows[0].forEach((p, colIdx) => {
        const cx = secX + colIdx * (CELL_W + CELL_GAP_X)
        cells.push(buildPortCellScene(p, cx, cellStartY))
      })
      sec.rows[1].forEach((p, colIdx) => {
        const cx = secX + colIdx * (CELL_W + CELL_GAP_X)
        cells.push(buildPortCellScene(p, cx, cellStartY + CELL_H + CELL_GAP_Y))
      })

      const secScene: PortPanelSectionScene = {
        x: secX,
        width: secW,
        isOob: sec.isOob,
        divider,
        header,
        cells
      }
      secX += secW + SECTION_DIVIDER_GAP
      return secScene
    })

    const rowScene: PortPanelRowScene = {
      x: rowX,
      y: curY,
      width: rowW,
      height: rowH,
      slotHeader,
      sections
    }
    curY += rowH + ROW_GAP
    return rowScene
  })

  return {
    theme,
    palette,
    width,
    height,
    headerCenterY,
    badge: {
      x: badgeX,
      y: badgeY,
      width: badgeW,
      height: 22,
      text: badgeText,
      textX: badgeX + badgeW / 2,
      textY: headerCenterY + 4
    },
    title: {
      x: badgeX + badgeW + 10,
      y: headerCenterY + 5,
      text: title
    },
    usage: {
      x: usageRightX,
      y: headerCenterY + 4,
      text: usageText
    },
    legendFree: {
      rectX: legendFreeX,
      rectY: headerCenterY - 5,
      textX: legendFreeX + 18,
      textY: headerCenterY + 3.5
    },
    legendOccupied: {
      rectX: legendOccupiedX,
      rectY: headerCenterY - 5,
      textX: legendOccupiedX + 18,
      textY: headerCenterY + 3.5
    },
    headerDivider: {
      x1: OUTER_PAD,
      y: dividerY,
      x2: width - OUTER_PAD
    },
    faceplate: {
      x: fpX,
      y: fpY,
      width: fpW,
      height: faceplateH
    },
    rows
  }
}
