import { computed, onScopeDispose, ref, shallowRef, watch, type Ref } from 'vue'
import { api } from '@/api/client'
import type { FilterMatchScope, KeywordMode } from '@/types/models'
import type { KeywordField } from '@/utils/keyword_fields'

export type KeywordQueryStatus = 'idle' | 'debouncing' | 'loading' | 'ready' | 'invalid' | 'error'
export interface AppliedKeywordQuery { keyword: string; keywordMode: KeywordMode; keywordField: KeywordField }

export function keywordQueryError(error: unknown): { invalid: boolean; message: string } {
  const failure = error as { data?: { kind?: string }; message?: string }
  const kind = failure?.data?.kind
  const invalid = ['invalid_regex', 'keyword_too_long', 'invalid_keyword_mode'].includes(kind || '')
  if (kind === 'invalid_keyword_field') return { invalid: true, message: '匹配字段参数错误，请重新选择字段或重置筛选' }
  if (kind === 'keyword_query_timeout') return { invalid: false, message: '筛选超时，请缩小筛选范围后重试' }
  return { invalid, message: invalid ? failure.message || '正则表达式有误' : '筛选失败，请重试' }
}

interface RegexMatchesOptions {
  scope: FilterMatchScope
  keyword: Ref<string>
  enabled: Ref<boolean>
  keywordField?: Ref<KeywordField>
  active: () => boolean
  projectId: () => string | undefined
  projectEpoch: () => number
  resources: () => unknown
  onInvalidate?: () => void
  onCommit?: () => void
}

/** Local tables keep their full source data; only the authoritative regex ID set is remote. */
export function useRegexMatches(options: RegexMatchesOptions) {
  const keywordField = options.keywordField ?? ref<KeywordField>('all')
  const matchedIds = shallowRef<Set<string> | null>(null)
  const appliedQuery = shallowRef<AppliedKeywordQuery>({ keyword: options.keyword.value, keywordMode: 'text', keywordField: keywordField.value })
  const status = ref<KeywordQueryStatus>('idle')
  const error = ref('')
  const composing = ref(false)
  const pending = computed(() => status.value === 'debouncing' || status.value === 'loading')
  const blocked = computed(() => pending.value || status.value === 'invalid' || status.value === 'error')
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined
  let sequence = 0
  let generation = 0
  let appliedGeneration = -1
  let disposed = false
  let loadingKeyword: string | undefined
  let loadingField: KeywordField | undefined
  let loadingGeneration = -1

  function cancel() {
    ++sequence
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    controller?.abort()
    controller = undefined
  }

  function applyLocal() {
    matchedIds.value = null
    appliedQuery.value = { keyword: options.keyword.value, keywordMode: options.enabled.value ? 'regex' : 'text', keywordField: keywordField.value }
    error.value = ''
    status.value = options.keyword.value.trim() ? 'ready' : 'idle'
    options.onCommit?.()
  }

  function schedule(immediate = false, fieldChanged = false) {
    cancel()
    if (fieldChanged || options.enabled.value || appliedQuery.value.keywordMode === 'regex') options.onInvalidate?.()
    error.value = ''
    if (!options.enabled.value || options.keyword.value === '') {
      applyLocal()
      return
    }
    status.value = 'debouncing'
    if (composing.value || !options.active()) return
    if (immediate) void execute()
    else timer = setTimeout(() => { timer = undefined; void execute() }, 200)
  }

  async function execute() {
    const projectId = options.projectId()
    if (disposed || !projectId || !options.active() || composing.value) return
    const keyword = options.keyword.value
    const field = keywordField.value
    const request = ++sequence
    const epoch = options.projectEpoch()
    const resourceGeneration = generation
    controller?.abort()
    const abort = new AbortController()
    controller = abort
    if (new TextEncoder().encode(keyword).length > 512) {
      status.value = 'invalid'
      error.value = '正则表达式最多为 512 个 UTF-8 字节'
      return
    }
    loadingKeyword = keyword
    loadingField = field
    loadingGeneration = resourceGeneration
    status.value = 'loading'
    const current = () => !disposed && request === sequence && !abort.signal.aborted && options.active()
      && projectId === options.projectId() && epoch === options.projectEpoch() && resourceGeneration === generation
      && options.enabled.value && keyword === options.keyword.value && field === keywordField.value
    try {
      const result = await (field === 'all'
        ? api.filterMatches(projectId, options.scope, keyword, 'regex', abort.signal)
        : api.filterMatches(projectId, options.scope, keyword, 'regex', abort.signal, field))
      if (!current()) return
      matchedIds.value = new Set(result.ids)
      appliedQuery.value = { keyword, keywordMode: 'regex', keywordField: field }
      appliedGeneration = resourceGeneration
      status.value = 'ready'
      error.value = ''
      options.onCommit?.()
    } catch (failure) {
      if (!current()) return
      const detail = keywordQueryError(failure)
      status.value = detail.invalid ? 'invalid' : 'error'
      error.value = detail.message
    } finally {
      // A superseded request must never change a newer request's state.
      if (request === sequence) controller = undefined
    }
  }

  function submit() {
    if (composing.value) return
    if (status.value === 'loading' && controller && loadingKeyword === options.keyword.value && loadingField === keywordField.value && loadingGeneration === generation) return
    if (status.value === 'ready' && appliedGeneration === generation && options.enabled.value
      && appliedQuery.value.keywordMode === 'regex' && appliedQuery.value.keyword === options.keyword.value
      && appliedQuery.value.keywordField === keywordField.value) return
    schedule(true)
  }
  function reset() {
    cancel()
    options.enabled.value = false
    options.keyword.value = ''
    keywordField.value = 'all'
    composing.value = false
    applyLocal()
  }
  function onCompositionStart() {
    composing.value = true
    if (options.enabled.value) {
      cancel()
      options.onInvalidate?.()
      status.value = 'debouncing'
    }
  }
  function onCompositionEnd() { composing.value = false; schedule() }
  function onEnter(event?: KeyboardEvent) {
    if (composing.value || event?.isComposing || event?.keyCode === 229) return
    submit()
  }

  watch([options.keyword, options.enabled, options.active, keywordField], ([, enabled, , field], [, previousEnabled, , previousField]) => {
    const fieldChanged = previousField !== undefined && field !== previousField
    schedule(enabled !== previousEnabled || fieldChanged, fieldChanged)
  }, { immediate: true, flush: 'sync' })
  watch([options.projectId, options.projectEpoch], reset, { flush: 'sync' })
  watch(options.resources, () => {
    ++generation
    if (options.enabled.value && options.keyword.value !== '') schedule()
  }, { deep: true, flush: 'sync' })
  onScopeDispose(() => { disposed = true; cancel() })

  return { matchedIds, appliedQuery, status, error, blocked, pending, composing,
    submit, reset, onCompositionStart, onCompositionEnd, onEnter }
}
