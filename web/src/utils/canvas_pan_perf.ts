import type { Graph } from '@antv/x6'
import type { CanvasGridMode } from '@/utils/canvas_theme'

export const GRID_BASE_SIZE = 16
export const GRID_OVERSCAN_PX = 64

export function formatSvgMatrix(
  a: number,
  b: number,
  c: number,
  d: number,
  e: number,
  f: number
): string {
  return `matrix(${a},${b},${c},${d},${e},${f})`
}

export function computeOverscanMargin(stageW: number, stageH: number, dpr = 1): number {
  if (stageW <= 0 || stageH <= 0 || !Number.isFinite(stageW) || !Number.isFinite(stageH)) {
    return 0
  }
  const safeDpr = Math.max(1, Number.isFinite(dpr) ? dpr : 1)
  const maxX = Math.max(0, Math.floor((6144 / safeDpr - stageW) / 2))
  const maxY = Math.max(0, Math.floor((6144 / safeDpr - stageH) / 2))
  return Math.max(0, Math.min(256, maxX, maxY))
}

export interface MiniMapNodeBounds {
  count: number
  minX: number
  minY: number
  maxX: number
  maxY: number
}

export interface MiniMapViewportResult {
  viewBox: string
  vpRect: { x: number; y: number; w: number; h: number } | null
  bounds: { vx: number; vy: number; vw: number; vh: number } | null
}

/**
 * Pure-arithmetic minimap viewBox & viewport rectangle calculation.
 * Avoids getBoundingClientRect() and clientToLocal()/getScreenCTM() during pan frames.
 */
export function computeMiniMapViewport(
  nodeBounds: MiniMapNodeBounds,
  stageW: number,
  stageH: number,
  tx: number,
  ty: number,
  zoom: number
): MiniMapViewportResult {
  if (nodeBounds.count === 0 || !Number.isFinite(nodeBounds.minX)) {
    return { viewBox: '0 0 400 300', vpRect: null, bounds: null }
  }

  let minX = nodeBounds.minX
  let minY = nodeBounds.minY
  let maxX = nodeBounds.maxX
  let maxY = nodeBounds.maxY
  let vpRect: { x: number; y: number; w: number; h: number } | null = null

  if (stageW > 0 && stageH > 0 && Number.isFinite(zoom) && zoom > 0) {
    const safeTx = Number.isFinite(tx) ? tx : 0
    const safeTy = Number.isFinite(ty) ? ty : 0
    vpRect = {
      x: (-safeTx / zoom) || 0,
      y: (-safeTy / zoom) || 0,
      w: Math.max(40, stageW / zoom),
      h: Math.max(40, stageH / zoom)
    }
    minX = Math.min(minX, vpRect.x)
    minY = Math.min(minY, vpRect.y)
    maxX = Math.max(maxX, vpRect.x + vpRect.w)
    maxY = Math.max(maxY, vpRect.y + vpRect.h)
  }

  const pad = 120
  const vx = Math.round(minX - pad)
  const vy = Math.round(minY - pad)
  const vw = Math.max(400, Math.round(maxX - minX + pad * 2))
  const vh = Math.max(260, Math.round(maxY - minY + pad * 2))

  return {
    viewBox: `${vx} ${vy} ${vw} ${vh}`,
    vpRect,
    bounds: { vx, vy, vw, vh }
  }
}

export interface MiniMapOverlayRect {
  x: number
  y: number
  w: number
  h: number
  scale: number
  padX: number
  padY: number
}

/**
 * Maps a model-space viewport rectangle into HTML pixel coordinates inside a
 * `preserveAspectRatio="xMidYMid meet"` MiniMap SVG container.
 */
export function computeMiniMapOverlayRect(
  bounds: { vx: number; vy: number; vw: number; vh: number },
  vpRect: { x: number; y: number; w: number; h: number },
  mapW: number,
  mapH: number
): MiniMapOverlayRect | null {
  if (bounds.vw <= 0 || bounds.vh <= 0 || mapW <= 0 || mapH <= 0) {
    return null
  }
  const scale = Math.min(mapW / bounds.vw, mapH / bounds.vh)
  const padX = (mapW - bounds.vw * scale) / 2
  const padY = (mapH - bounds.vh * scale) / 2
  return {
    x: padX + (vpRect.x - bounds.vx) * scale,
    y: padY + (vpRect.y - bounds.vy) * scale,
    w: Math.max(6, vpRect.w * scale),
    h: Math.max(6, vpRect.h * scale),
    scale,
    padX,
    padY
  }
}

export interface CssGridUpdateOptions {
  mode: CanvasGridMode
  color: string
  tx: number
  ty: number
  zoom: number
  forceStyle?: boolean
}

export interface CssGridController {
  update(opts: CssGridUpdateOptions): void
  updatePosition(tx: number, ty: number, zoom: number): void
  clear(): void
  dispose(): void
}

/**
 * Pure CSS grid background controller for X6's `.x6-graph-grid` layer.
 * Replaces X6 GridManager's per-mousemove XMLSerializer + btoa SVG data-URI rebuild.
 */
export function createCssGridController(getGridElement: () => HTMLElement | null): CssGridController {
  let currentMode: CanvasGridMode = 'none'
  let currentColor = ''
  let lastStyleKey = ''
  let usingOverscan = false

  function clear() {
    const el = getGridElement()
    if (el) {
      el.style.backgroundImage = ''
      el.style.backgroundSize = ''
      el.style.backgroundPosition = ''
      el.style.backgroundRepeat = ''
      el.style.transform = ''
      el.style.willChange = ''
      el.style.top = ''
      el.style.right = ''
      el.style.bottom = ''
      el.style.left = ''
      el.style.pointerEvents = ''
    }
    currentMode = 'none'
    currentColor = ''
    lastStyleKey = ''
    usingOverscan = false
  }

  function applyOffset(el: HTMLElement, tx: number, ty: number, step: number) {
    const safeTx = Number.isFinite(tx) ? tx : 0
    const safeTy = Number.isFinite(ty) ? ty : 0
    if (step <= GRID_OVERSCAN_PX) {
      if (!usingOverscan) {
        const offset = `-${GRID_OVERSCAN_PX}px`
        el.style.top = offset
        el.style.right = offset
        el.style.bottom = offset
        el.style.left = offset
        el.style.backgroundPosition = '0px 0px'
        el.style.willChange = 'transform'
        usingOverscan = true
      }
      const modX = (((safeTx + GRID_OVERSCAN_PX) % step) + step) % step
      const modY = (((safeTy + GRID_OVERSCAN_PX) % step) + step) % step
      el.style.transform = `translate3d(${modX}px, ${modY}px, 0)`
    } else {
      if (usingOverscan) {
        el.style.top = '0px'
        el.style.right = '0px'
        el.style.bottom = '0px'
        el.style.left = '0px'
        el.style.transform = ''
        el.style.willChange = ''
        usingOverscan = false
      }
      const modX = ((safeTx % step) + step) % step
      const modY = ((safeTy % step) + step) % step
      el.style.backgroundPosition = `${modX}px ${modY}px`
    }
  }

  function update(opts: CssGridUpdateOptions) {
    if (opts.mode === 'none') {
      clear()
      return
    }
    const el = getGridElement()
    if (!el) return
    const safeZoom = Number.isFinite(opts.zoom) && opts.zoom > 0 ? opts.zoom : 1
    const step = Math.max(2, GRID_BASE_SIZE * safeZoom)
    const styleKey = `${opts.mode}|${opts.color}|${step.toFixed(3)}`

    if (opts.forceStyle || styleKey !== lastStyleKey) {
      if (opts.mode === 'dot') {
        const r = Math.max(0.75, Math.min(2, safeZoom * 0.85))
        el.style.backgroundImage = `radial-gradient(circle at ${r}px ${r}px, ${opts.color} ${r}px, transparent ${(r + 0.35).toFixed(2)}px)`
      } else {
        el.style.backgroundImage = `linear-gradient(to right, ${opts.color} 1px, transparent 1px), linear-gradient(to bottom, ${opts.color} 1px, transparent 1px)`
      }
      el.style.backgroundSize = `${step}px ${step}px`
      el.style.backgroundRepeat = 'repeat'
      el.style.pointerEvents = 'none'
    }

    currentMode = opts.mode
    currentColor = opts.color
    lastStyleKey = styleKey
    applyOffset(el, opts.tx, opts.ty, step)
  }

  function updatePosition(tx: number, ty: number, zoom: number) {
    if (currentMode === 'none') return
    const el = getGridElement()
    if (!el) return
    const safeZoom = Number.isFinite(zoom) && zoom > 0 ? zoom : 1
    const step = Math.max(2, GRID_BASE_SIZE * safeZoom)
    // Preserve last color/mode state without rewriting backgroundImage
    void currentColor
    applyOffset(el, tx, ty, step)
  }

  function dispose() {
    clear()
  }

  return {
    update,
    updatePosition,
    clear,
    dispose
  }
}

export interface CanvasPanControllerCallbacks {
  getStageSize: () => { width: number; height: number }
  onPanDragStart?: () => void
  onPanFrame?: (tx: number, ty: number, zoom: number) => void
  onPanEnd?: (committed: boolean) => void
}

export interface CanvasPanController {
  isTracking(): boolean
  isDragging(): boolean
  flushIfActive(): void
  dispose(): void
}

function extractClientPoint(evt: any): { x: number; y: number } {
  const touch =
    evt?.touches?.[0] ??
    evt?.changedTouches?.[0] ??
    evt?.originalEvent?.touches?.[0] ??
    evt?.originalEvent?.changedTouches?.[0]
  if (touch && Number.isFinite(touch.clientX) && Number.isFinite(touch.clientY)) {
    return { x: touch.clientX, y: touch.clientY }
  }
  const clientX = evt?.clientX ?? evt?.originalEvent?.clientX
  const clientY = evt?.clientY ?? evt?.originalEvent?.clientY
  return {
    x: Number.isFinite(clientX) ? clientX : 0,
    y: Number.isFinite(clientY) ? clientY : 0
  }
}

/**
 * Intercepts X6 panning so drag moves are coalesced per animation frame and rendered
 * on an overscanned GPU-composited layer (`translate3d`) without per-frame SVG
 * re-rasterization or `getScreenCTM()` layout thrashing.
 */
export function attachCanvasPanController(
  graph: Graph,
  callbacks: CanvasPanControllerCallbacks
): CanvasPanController {
  const panningMgr = (graph as any).panning
  const graphView = (graph as any).view

  if (
    !panningMgr ||
    typeof panningMgr.startPanning !== 'function' ||
    !graphView?.svg ||
    !graphView?.viewport ||
    !graphView?.container
  ) {
    return {
      isTracking: () => false,
      isDragging: () => false,
      flushIfActive: () => {},
      dispose: () => {}
    }
  }

  const containerEl = graphView.container as HTMLElement
  const svgEl = graphView.svg as SVGSVGElement
  const viewportEl = graphView.viewport as SVGGElement

  const origStartPanning = panningMgr.startPanning
  const origViewOnMouseMove = graphView.onMouseMove

  let tracking = false
  let dragging = false
  let startClientX = 0
  let startClientY = 0
  let lastClientX = 0
  let lastClientY = 0

  let mA = 1
  let mB = 0
  let mC = 0
  let mD = 1
  let startTx = 0
  let startTy = 0
  let tileBaseTx = 0
  let tileBaseTy = 0
  let zoom = 1
  let overscanMargin = 0

  let originalViewportTransform: string | null = null
  let selectionEl: HTMLElement | null = null
  let shieldEl: HTMLDivElement | null = null
  let frameId: number | null = null

  function cancelScheduledFrame() {
    if (frameId !== null) {
      if (typeof cancelAnimationFrame === 'function') {
        cancelAnimationFrame(frameId)
      }
      frameId = null
    }
  }

  function showDragShield() {
    if (typeof document === 'undefined' || !document.body) return
    if (!shieldEl) {
      shieldEl = document.createElement('div')
      shieldEl.className = 'x6-pan-drag-shield'
    }
    let cursor = 'grabbing'
    if (typeof window !== 'undefined' && typeof window.getComputedStyle === 'function') {
      try {
        const computed = window.getComputedStyle(containerEl).cursor
        if (computed && computed !== 'auto') cursor = computed
      } catch {}
    }
    shieldEl.style.cssText =
      `position:fixed;inset:0;z-index:99999;background:transparent;pointer-events:auto;will-change:transform;cursor:${cursor};`
    if (!shieldEl.parentNode) {
      document.body.appendChild(shieldEl)
    }
  }

  function hideDragShield() {
    if (shieldEl) {
      shieldEl.remove()
      shieldEl = null
    }
  }

  function applyFrame() {
    frameId = null
    if (!dragging) return

    const totalDx = lastClientX - startClientX
    const totalDy = lastClientY - startClientY
    const currentTx = startTx + totalDx
    const currentTy = startTy + totalDy

    if (overscanMargin > 0) {
      let tileDx = currentTx - tileBaseTx
      let tileDy = currentTy - tileBaseTy
      const recenterLimit = Math.max(0, overscanMargin - 16)
      if (Math.abs(tileDx) > recenterLimit || Math.abs(tileDy) > recenterLimit) {
        tileBaseTx = currentTx
        tileBaseTy = currentTy
        tileDx = 0
        tileDy = 0
        viewportEl.setAttribute(
          'transform',
          formatSvgMatrix(mA, mB, mC, mD, tileBaseTx + overscanMargin, tileBaseTy + overscanMargin)
        )
      }
      svgEl.style.transform = `translate3d(${tileDx}px, ${tileDy}px, 0)`
    } else {
      viewportEl.setAttribute(
        'transform',
        formatSvgMatrix(mA, mB, mC, mD, currentTx, currentTy)
      )
    }

    if (selectionEl) {
      selectionEl.style.transform = `translate3d(${totalDx}px, ${totalDy}px, 0)`
    }

    callbacks.onPanFrame?.(currentTx, currentTy, zoom)
  }

  function scheduleFrame() {
    if (typeof requestAnimationFrame === 'function') {
      if (frameId !== null) return
      frameId = requestAnimationFrame(applyFrame)
    } else {
      applyFrame()
    }
  }

  function enterDragMode() {
    callbacks.onPanDragStart?.()

    const m = graph.matrix()
    mA = Number.isFinite(m.a) ? m.a : 1
    mB = Number.isFinite(m.b) ? m.b : 0
    mC = Number.isFinite(m.c) ? m.c : 0
    mD = Number.isFinite(m.d) ? m.d : 1
    startTx = Number.isFinite(m.e) ? m.e : 0
    startTy = Number.isFinite(m.f) ? m.f : 0
    tileBaseTx = startTx
    tileBaseTy = startTy
    zoom = mA || 1

    originalViewportTransform = viewportEl.getAttribute('transform')

    const size = callbacks.getStageSize()
    const stageW = size.width > 0 ? size.width : containerEl.clientWidth
    const stageH = size.height > 0 ? size.height : containerEl.clientHeight
    const dpr = typeof window !== 'undefined' ? window.devicePixelRatio : 1
    overscanMargin = computeOverscanMargin(stageW, stageH, dpr)

    if (overscanMargin > 0) {
      svgEl.style.left = `${-overscanMargin}px`
      svgEl.style.top = `${-overscanMargin}px`
      svgEl.style.right = 'auto'
      svgEl.style.bottom = 'auto'
      svgEl.style.width = `${stageW + 2 * overscanMargin}px`
      svgEl.style.height = `${stageH + 2 * overscanMargin}px`
      svgEl.style.willChange = 'transform'
      svgEl.style.transform = 'translate3d(0px, 0px, 0px)'
      viewportEl.setAttribute(
        'transform',
        formatSvgMatrix(mA, mB, mC, mD, tileBaseTx + overscanMargin, tileBaseTy + overscanMargin)
      )
    }

    selectionEl = containerEl.querySelector('.x6-widget-selection') as HTMLElement | null
    if (selectionEl) {
      selectionEl.style.willChange = 'transform'
    }

    containerEl.classList.add('x6-graph-panning')
    dragging = true
    showDragShield()
  }

  function onPointerMove(evt: Event) {
    if (!tracking) return
    const pt = extractClientPoint(evt)
    lastClientX = pt.x
    lastClientY = pt.y

    if (!dragging) {
      const totalDx = lastClientX - startClientX
      const totalDy = lastClientY - startClientY
      if (Math.abs(totalDx) < 2 && Math.abs(totalDy) < 2) {
        return
      }
      enterDragMode()
    }

    scheduleFrame()
  }

  function onPointerEnd(evt: Event) {
    endPan(evt)
  }

  function onWindowBlurEnd() {
    endPan()
  }

  function detachWindowListeners() {
    if (typeof window === 'undefined') return
    window.removeEventListener('mousemove', onPointerMove)
    window.removeEventListener('touchmove', onPointerMove)
    window.removeEventListener('mouseup', onPointerEnd, true)
    window.removeEventListener('touchend', onPointerEnd, true)
    window.removeEventListener('touchcancel', onPointerEnd, true)
    window.removeEventListener('blur', onWindowBlurEnd)
  }

  function endPan(evt?: Event) {
    if (!tracking) return

    cancelScheduledFrame()
    detachWindowListeners()

    const wasDragging = dragging
    const finalTx = startTx + (lastClientX - startClientX)
    const finalTy = startTy + (lastClientY - startClientY)

    tracking = false
    dragging = false
    hideDragShield()
    panningMgr.panning = false
    panningMgr.updateClassName?.(evt)

    if (wasDragging) {
      if (overscanMargin > 0) {
        svgEl.style.left = ''
        svgEl.style.top = ''
        svgEl.style.right = ''
        svgEl.style.bottom = ''
        svgEl.style.width = ''
        svgEl.style.height = ''
        svgEl.style.transform = ''
        svgEl.style.willChange = ''
      }

      if (originalViewportTransform === null) {
        viewportEl.removeAttribute('transform')
      } else {
        viewportEl.setAttribute('transform', originalViewportTransform)
      }

      if (selectionEl) {
        selectionEl.style.transform = ''
        selectionEl.style.willChange = ''
        selectionEl = null
      }

      graph.translate(finalTx, finalTy)
      callbacks.onPanEnd?.(true)
    } else {
      callbacks.onPanEnd?.(false)
    }
  }

  function beginPan(evt: any) {
    if (tracking) {
      endPan()
    }
    const normalized = graphView.normalizeEvent ? graphView.normalizeEvent(evt) : evt
    const pt = extractClientPoint(normalized)
    startClientX = pt.x
    startClientY = pt.y
    lastClientX = pt.x
    lastClientY = pt.y
    tracking = true
    dragging = false
    panningMgr.panning = true
    panningMgr.updateClassName?.(evt)

    if (typeof window !== 'undefined') {
      window.addEventListener('mousemove', onPointerMove, { passive: true })
      window.addEventListener('touchmove', onPointerMove, { passive: true })
      window.addEventListener('mouseup', onPointerEnd, true)
      window.addEventListener('touchend', onPointerEnd, true)
      window.addEventListener('touchcancel', onPointerEnd, true)
      window.addEventListener('blur', onWindowBlurEnd)
    }
  }

  graphView.onMouseMove = function (evt: any) {
    if (tracking) {
      const data = graphView.getEventData?.(evt)
      const sp = data?.startPosition
      const pt = extractClientPoint(evt)
      if (data && sp && (sp.x !== pt.x || sp.y !== pt.y)) {
        data.mouseMovedCount = (data.mouseMovedCount || 0) + 1
      }
      return
    }
    return origViewOnMouseMove.call(this, evt)
  }

  panningMgr.startPanning = function (evt: any) {
    beginPan(evt)
  }

  const onWheelCapture = () => {
    flushIfActive()
  }
  containerEl.addEventListener('wheel', onWheelCapture, { capture: true, passive: true })

  function flushIfActive() {
    if (tracking) {
      endPan()
    }
  }

  function dispose() {
    endPan()
    hideDragShield()
    containerEl.removeEventListener('wheel', onWheelCapture, true)
    panningMgr.startPanning = origStartPanning
    graphView.onMouseMove = origViewOnMouseMove
  }

  return {
    isTracking: () => tracking,
    isDragging: () => dragging,
    flushIfActive,
    dispose
  }
}
