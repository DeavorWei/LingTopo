import type { LinkLegendItem } from './link_color'
import { SYSTEM_FONT_FAMILY } from './system_font'

export interface LinkLegendBox { x: number; y: number; width: number; height: number }

export interface LinkLegendPalette {
  background: string
  border: string
  text: string
  title: string
}

export interface LinkLegendExportPlan {
  viewBox: LinkLegendBox
  legendBox: LinkLegendBox
  markup: string
  elements: LinkLegendElement[]
}

interface LinkLegendElement {
  tag: 'rect' | 'line' | 'text'
  attributes: Record<string, string | number>
  text?: string
}

export const LINK_LEGEND_FONT_FAMILY = SYSTEM_FONT_FAMILY
export const LINK_LEGEND_TITLE = '链路图例'

const PAD = 12
const TITLE_HEIGHT = 22
const ROW_HEIGHT = 22
const SAMPLE_WIDTH = 18
const SAMPLE_GAP = 8
const COLUMN_GAP = 18
const MAX_ROWS_PER_COLUMN = 12
const DIAGRAM_GAP = 16
const RIGHT_MARGIN = 8
const TOP_MARGIN = 8

export function escapeLinkLegendXML(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function estimateFontWidth(text: string, fontSize: number): number {
  let width = 0
  for (const ch of text) {
    const cp = ch.codePointAt(0) || 0
    width += cp >= 0x2e80 ? fontSize : fontSize * 0.6
  }
  return width
}

export function legendPaletteForTheme(theme: { isDark: boolean; textPrimary: string; textSecondary: string }): LinkLegendPalette {
  return {
    background: theme.isDark ? '#0f172a' : '#ffffff',
    border: theme.isDark ? '#334155' : '#cbd5e1',
    text: theme.isDark ? theme.textPrimary : '#0f172a',
    title: theme.isDark ? theme.textPrimary : '#0f172a'
  }
}

/**
 * Pure export layout: reserve a column to the right of the topology and render the
 * legend inline SVG at its top-right. The base viewBox may be fractional; all output
 * coordinates are in model/svg user units. Returns null when there is nothing to show.
 */
export function planLinkLegendExport(
  base: LinkLegendBox,
  items: readonly LinkLegendItem[],
  palette: LinkLegendPalette
): LinkLegendExportPlan | null {
  if (!items.length) return null
  const columns: LinkLegendItem[][] = []
  for (let i = 0; i < items.length; i += MAX_ROWS_PER_COLUMN) columns.push(items.slice(i, i + MAX_ROWS_PER_COLUMN))
  const columnWidths = columns.map((column) => {
    let width = 0
    for (const item of column) width = Math.max(width, SAMPLE_WIDTH + SAMPLE_GAP + estimateFontWidth(item.label, 12) + 4)
    return Math.ceil(width)
  })
  const contentWidth = columnWidths.reduce((sum, width) => sum + width, 0) + COLUMN_GAP * Math.max(0, columns.length - 1)
  const titleWidth = Math.ceil(estimateFontWidth(LINK_LEGEND_TITLE, 12) + 6)
  const legendWidth = Math.max(titleWidth, contentWidth) + PAD * 2
  const rowCount = Math.min(MAX_ROWS_PER_COLUMN, items.length)
  const legendHeight = PAD * 2 + TITLE_HEIGHT + rowCount * ROW_HEIGHT

  const legendX = base.x + base.width + DIAGRAM_GAP
  const legendY = base.y + TOP_MARGIN
  const viewBox: LinkLegendBox = {
    x: base.x,
    y: base.y,
    width: base.width + DIAGRAM_GAP + legendWidth + RIGHT_MARGIN,
    height: Math.max(base.height, TOP_MARGIN + legendHeight + TOP_MARGIN)
  }
  const legendBox: LinkLegendBox = { x: legendX, y: legendY, width: legendWidth, height: legendHeight }
  const elements: LinkLegendElement[] = [
    { tag: 'rect', attributes: { x: legendX, y: legendY, width: legendWidth, height: legendHeight, rx: 10, ry: 10, fill: palette.background, stroke: palette.border, 'stroke-width': 1 } },
    { tag: 'text', attributes: { x: legendX + PAD, y: legendY + PAD + 15, 'font-size': 12, 'font-weight': 700, fill: palette.title }, text: LINK_LEGEND_TITLE }
  ]
  let columnX = legendX + PAD
  columns.forEach((column, columnIndex) => {
    const rowsTop = legendY + PAD + TITLE_HEIGHT
    column.forEach((item, rowIndex) => {
      const cy = rowsTop + rowIndex * ROW_HEIGHT + ROW_HEIGHT / 2
      const lineX1 = columnX
      const lineX2 = columnX + SAMPLE_WIDTH
      const textX = lineX2 + SAMPLE_GAP
      elements.push({ tag: 'line', attributes: { 'data-lt-legend-item': item.key, x1: lineX1, y1: cy, x2: lineX2, y2: cy, stroke: item.color, 'stroke-width': 3, 'stroke-linecap': 'round' } })
      elements.push({ tag: 'text', attributes: { x: textX, y: cy, 'font-size': 12, fill: palette.text, 'dominant-baseline': 'central' }, text: item.label })
    })
    columnX += columnWidths[columnIndex] + COLUMN_GAP
  })
  const content = elements.map(({ tag, attributes, text }) => {
    const attrs = Object.entries(attributes).map(([name, value]) => `${name}="${escapeLinkLegendXML(String(value))}"`).join(' ')
    return text === undefined ? `<${tag} ${attrs} />` : `<${tag} ${attrs}>${escapeLinkLegendXML(text)}</${tag}>`
  }).join('')
  const markup = `<g data-lt-link-legend="1" font-family="${escapeLinkLegendXML(LINK_LEGEND_FONT_FAMILY)}">${content}</g>`
  return { viewBox, legendBox, markup, elements }
}

const SVG_NS = 'http://www.w3.org/2000/svg'

/** Inject the precomputed inline legend group into an exported SVG clone. */
export function injectLinkLegendIntoSVG(svg: SVGSVGElement, plan: LinkLegendExportPlan | null): void {
  if (!plan) return
  svg.querySelector('[data-lt-link-legend="1"]')?.remove()
  const doc = svg.ownerDocument || document
  const legend = doc.createElementNS(SVG_NS, 'g')
  legend.setAttribute('data-lt-link-legend', '1')
  legend.setAttribute('font-family', LINK_LEGEND_FONT_FAMILY)
  for (const { tag, attributes, text } of plan.elements) {
    const element = doc.createElementNS(SVG_NS, tag)
    for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, String(value))
    if (text !== undefined) element.textContent = text
    legend.appendChild(element)
  }
  svg.appendChild(legend)
}
