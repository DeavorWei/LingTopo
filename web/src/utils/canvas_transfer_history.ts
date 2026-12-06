import { api } from '@/api/client'
import type { CanvasAnnotation } from '@/types/models'

export interface TransferHistoryViewport {
  tx: number
  ty: number
  zoom: number
}

/** Dependencies are captured per transfer; the factory has no component or graph dependency. */
export interface TransferHistoryEffectOptions<TPrefs> {
  pid: string
  initialClones: CanvasAnnotation[]
  clonePayloads: Partial<CanvasAnnotation>[]
  beforeColors: Map<string, string>
  afterColors: Map<string, string>
  beforePrefs: TPrefs | null
  afterPrefs: TPrefs | null
  beforeViewport: TransferHistoryViewport | null
  getAfterViewport: () => TransferHistoryViewport | null | undefined
  getAnnotations: () => CanvasAnnotation[]
  replaceAnnotations: (annotations: CanvasAnnotation[]) => void
  getDisplayPrefs: () => TPrefs | null
  applyDisplayPrefs: (prefs: TPrefs | null) => void
  getViewport: () => TransferHistoryViewport | null
  applyViewport: (viewport: TransferHistoryViewport | null | undefined) => void
  ownsProject: () => boolean
  persistColors: (colors: Map<string, string>, current?: () => boolean) => Promise<void>
  setColors: (colors: Map<string, string>) => void
  suppressSync: () => void
  /** Rebuild the graph while preserving native undo/redo history. */
  rebuild: () => void
  flush: () => Promise<void>
  cancelled: unknown
  reportFailure: (label: string, error: unknown) => void
}

/** Replay remote/local view effects alongside one native X6 history item. */
export function createTransferHistoryEffect<TPrefs>(options: TransferHistoryEffectOptions<TPrefs>) {
  const o = options
  let cloned = [...o.initialClones]
  return async (forward: boolean, ownsView: () => boolean): Promise<void> => {
    const current = () => o.ownsProject() && ownsView()
    const assertCurrent = () => { if (!current()) throw o.cancelled }
    assertCurrent()
    const colors = forward ? o.afterColors : o.beforeColors
    const rollbackColors = forward ? o.beforeColors : o.afterColors
    const previousClones = [...cloned]
    const created: CanvasAnnotation[] = [], deleted: CanvasAnnotation[] = []
    const previousPrefs = o.getDisplayPrefs()
    const previousViewport = o.getViewport()
    const previousIndices = new Map(o.getAnnotations().map((annotation, index) => [annotation.id, index]))
    let localCommitted = false
    try {
      await o.persistColors(colors, current)
      if (forward) {
        for (const values of o.clonePayloads) {
          assertCurrent()
          created.push(await api.createAnnotation(o.pid, values))
          assertCurrent()
        }
      } else {
        for (const annotation of previousClones) {
          assertCurrent()
          await api.deleteAnnotation(o.pid, annotation.id)
          deleted.push(annotation)
          assertCurrent()
        }
      }
      assertCurrent()
      o.suppressSync()
      if (forward) { cloned = created; o.getAnnotations().push(...created) }
      else {
        const ids = new Set(previousClones.map((annotation) => annotation.id))
        o.replaceAnnotations(o.getAnnotations().filter((annotation) => !ids.has(annotation.id)))
      }
      o.setColors(colors)
      if (o.afterPrefs) o.applyDisplayPrefs(forward ? o.afterPrefs : o.beforePrefs)
      const afterViewport = o.getAfterViewport()
      if (afterViewport) o.applyViewport(forward ? afterViewport : o.beforeViewport)
      localCommitted = true
      o.rebuild()
      await o.flush()
      assertCurrent()
    } catch (error) {
      // Complete remote compensation before the caller restores the native history item.
      for (const annotation of created) await api.deleteAnnotation(o.pid, annotation.id)
        .catch((rollback) => o.reportFailure('布局备注回滚', rollback))
      const replacements = new Map<string, CanvasAnnotation>()
      for (const annotation of deleted) {
        const { id, created_at, updated_at, ...values } = annotation
        await api.createAnnotation(o.pid, values).then((restored) => replacements.set(id, restored))
          .catch((rollback) => o.reportFailure('布局备注回滚', rollback))
      }
      await o.persistColors(rollbackColors).catch((rollback) => o.reportFailure('布局颜色回滚', rollback))
      cloned = previousClones.map((annotation) => replacements.get(annotation.id) || annotation)
      if (o.ownsProject()) {
        const createdIds = new Set(created.map((annotation) => annotation.id))
        if (localCommitted || replacements.size) {
          o.suppressSync()
          o.replaceAnnotations(o.getAnnotations().filter((annotation) => !createdIds.has(annotation.id))
            .map((annotation) => replacements.get(annotation.id) || annotation))
          if (!forward && localCommitted && current()) {
            for (const annotation of cloned) if (!o.getAnnotations().some((row) => row.id === annotation.id)) {
              const original = previousClones.find((row) => (replacements.get(row.id)?.id || row.id) === annotation.id)!
              const rows = o.getAnnotations()
              rows.splice(Math.min(previousIndices.get(original.id) ?? rows.length, rows.length), 0, annotation)
            }
          }
        }
        if ((localCommitted || replacements.size) && current()) {
          // Fresh server IDs change the graph fingerprint even before the local commit.
          o.setColors(rollbackColors)
          if (o.afterPrefs) o.applyDisplayPrefs(previousPrefs)
          if (o.getAfterViewport()) o.applyViewport(previousViewport)
          o.rebuild()
        }
      }
      throw error
    }
  }
}
