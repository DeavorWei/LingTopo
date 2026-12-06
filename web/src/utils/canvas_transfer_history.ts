import { api } from '@/api/client'
import type { CanvasAnnotation } from '@/types/models'
import type { Graph } from '@antv/x6'
import type { History } from '@antv/x6-plugin-history'

type HistoryEntry = History.Command | HistoryEntry[]
interface HistoryStacks { undo: HistoryEntry[]; redo: HistoryEntry[] }
interface RuntimeHistory {
  undoStack: HistoryEntry[]
  redoStack: HistoryEntry[]
  applyCommand: (command: History.Commands) => void
  revertCommand: (command: History.Commands) => void
}

function historyCommands(entry: HistoryEntry): History.Command[] {
  return Array.isArray(entry) ? entry.flatMap(historyCommands) : [entry]
}

/** X6 emits after moving the original command between stacks. Capture synchronously. */
export function createTransferHistoryController(graph: Graph) {
  // X6 exposes these protected members at runtime. Its standard change executor
  // resolves data.id directly, so options.executeCommand cannot redirect it.
  const history = graph.getPlugin('history') as unknown as RuntimeHistory
  const captures = new Set<{ command: HistoryEntry; stacks: HistoryStacks }>()
  const checkpoint = (): HistoryStacks => ({ undo: [...history.undoStack], redo: [...history.redoStack] })
  return {
    graph,
    checkpoint,
    remapAnnotations(ids: ReadonlyMap<string, string>) {
      const visited = new Set<History.Command>()
      const entries = [...history.undoStack, ...history.redoStack]
      for (const capture of captures) entries.push(capture.command, ...capture.stacks.undo, ...capture.stacks.redo)
      for (const entry of entries) for (const command of historyCommands(entry)) {
        if (visited.has(command)) continue
        visited.add(command)
        const id = command.data.id
        if (!id) continue
        for (const prefix of ['ann_node_', 'ann_edge_']) {
          if (id.startsWith(prefix)) {
            const replacement = ids.get(id.slice(prefix.length))
            if (replacement) command.data.id = prefix + replacement
          }
        }
      }
    },
    capture(forward: boolean) {
      const stacks = checkpoint()
      const command = (forward ? stacks.undo : stacks.redo).at(-1)
      if (!command) throw new Error('Missing native layout history command')
      const capture = { command, stacks }
      captures.add(capture)
      return {
        release: () => { captures.delete(capture) },
        rollback(discard?: HistoryStacks) {
          const newer = history.undoStack.filter((entry) => entry !== command && !stacks.undo.includes(entry))
          // Standard changes can share the hidden view token as well as a
          // position. Rebase by (cell, key), never replay add/remove commands.
          const baseline = new Map<string, unknown>()
          for (const item of historyCommands(command)) {
            const data = item.data as History.ChangingData
            if (item.event?.startsWith('cell:change:')) baseline.set(JSON.stringify([data.id, data.key]), (forward ? data.prev : data.next)?.[data.key])
          }
          const rebased = new Set<string>()
          const changes: History.Command[] = []
          for (const entry of newer) for (const item of historyCommands(entry)) {
            const data = item.data as History.ChangingData
            if (!item.event?.startsWith('cell:change:')) continue
            const key = JSON.stringify([data.id, data.key])
            if (baseline.has(key) && !rebased.has(key)) {
              data.prev[data.key] = structuredClone(baseline.get(key))
              rebased.add(key)
            }
            changes.push(item)
          }
          const commands = historyCommands(command)
          if (forward) history.revertCommand(commands)
          else history.applyCommand(commands)
          if (changes.length) history.applyCommand(changes)
          const undo = history.undoStack.filter((entry) => entry !== command)
          const redo = history.redoStack.filter((entry) => entry !== command)
          if (discard) {
            history.undoStack = undo
            history.redoStack = newer.length ? redo : [...discard.redo]
          } else if (forward) {
            history.undoStack = undo
            history.redoStack = [...(newer.length ? redo : stacks.redo.filter((entry) => entry !== command)), command]
          } else {
            const index = undo.findIndex((entry) => newer.includes(entry))
            undo.splice(index < 0 ? undo.length : index, 0, command)
            history.undoStack = undo
            history.redoStack = newer.length ? redo : stacks.redo.filter((entry) => entry !== command)
          }
        }
      }
    }
  }
}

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
  remapAnnotations: (ids: ReadonlyMap<string, string>) => void
}

/** Restore only preference fields not superseded by a newer user edit. */
export function transferPrefsRollback<T>(before: T | null, applied: T | null, current: T | null): T | null {
  if (!before || !applied || !current) return null
  return Object.fromEntries(Object.keys(before).filter((key) => JSON.stringify(current[key as keyof T]) === JSON.stringify(applied[key as keyof T]))
    .map((key) => [key, before[key as keyof T]])) as T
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
    let appliedPrefs: TPrefs | null = null
    let appliedViewport: TransferHistoryViewport | null = null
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
      if (forward) {
        o.remapAnnotations(new Map(previousClones.map((annotation, index) => [annotation.id, created[index]!.id])))
        cloned = created
        o.getAnnotations().push(...created)
      }
      else {
        const ids = new Set(previousClones.map((annotation) => annotation.id))
        o.replaceAnnotations(o.getAnnotations().filter((annotation) => !ids.has(annotation.id)))
      }
      o.setColors(colors)
      if (o.afterPrefs) o.applyDisplayPrefs(forward ? o.afterPrefs : o.beforePrefs)
      const afterViewport = o.getAfterViewport()
      if (afterViewport) o.applyViewport(forward ? afterViewport : o.beforeViewport)
      appliedPrefs = o.getDisplayPrefs()
      appliedViewport = o.getViewport()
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
      if (forward) o.remapAnnotations(new Map(created.map((annotation, index) => [annotation.id, previousClones[index]!.id])))
      // A compensation can recreate only part of a deleted batch. Remap every
      // surviving native command, including the detached in-flight command.
      o.remapAnnotations(new Map([...replacements].map(([id, annotation]) => [id, annotation.id])))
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
          // Compensate only fields still owned by this replay; later user
          // preference/viewport edits are not part of the failed transaction.
          if (o.afterPrefs && localCommitted) o.applyDisplayPrefs(transferPrefsRollback(previousPrefs, appliedPrefs, o.getDisplayPrefs()))
          if (o.getAfterViewport() && JSON.stringify(o.getViewport()) === JSON.stringify(appliedViewport)) o.applyViewport(previousViewport)
          o.rebuild()
        }
      }
      throw error
    }
  }
}
