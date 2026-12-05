import type { History } from '@antv/x6-plugin-history'

/** Only user movement of persisted canvas nodes belongs in undo/redo. */
export function createCanvasHistoryOptions(isSyncing: () => boolean): History.Options {
  return {
    enabled: true,
    ignoreAdd: true,
    ignoreRemove: true,
    beforeAddCommand: (event, args) => {
      if (isSyncing() || event !== 'cell:change:*') return false
      const change = args as { key?: string; cell?: { getData?: () => Record<string, unknown> } }
      if (change.key !== 'position') return false
      const data = change.cell?.getData?.()
      return Boolean(data?.deviceId || data?.annotationId)
    }
  }
}
