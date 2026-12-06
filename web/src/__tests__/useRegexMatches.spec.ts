import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref, type EffectScope } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { useRegexMatches } from '@/composables/useRegexMatches'
import type { KeywordField } from '@/utils/keyword_fields'

const mocks = vi.hoisted(() => ({ filterMatches: vi.fn() }))
vi.mock('@/api/client', () => ({ api: mocks }))
const scopes: EffectScope[] = []
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (error: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
const result = (ids: string[]) => ({ scope: 'devices' as const, keyword_mode: 'regex' as const, ids })
function open() {
  const keyword = ref(''), enabled = ref(false), active = ref(true), project = ref('A'), epoch = ref(1)
  const keywordField = ref<KeywordField>('all')
  const resources = ref([{ id: 'a', name: 'old' }])
  const invalidate = vi.fn(), commit = vi.fn()
  const scope = effectScope(); scopes.push(scope)
  const query = scope.run(() => useRegexMatches({ scope: 'devices', keyword, enabled, keywordField,
    active: () => active.value, projectId: () => project.value, projectEpoch: () => epoch.value,
    resources: () => resources.value, onInvalidate: invalidate, onCommit: commit }))!
  return { keyword, enabled, keywordField, active, project, epoch, resources, invalidate, commit, query, scope }
}
beforeEach(() => { vi.useFakeTimers(); mocks.filterMatches.mockReset().mockResolvedValue(result([])) })
afterEach(() => { scopes.splice(0).forEach((scope) => scope.stop()); vi.useRealTimers() })

describe('authoritative regex matching lifecycle', () => {
  it('immediately rechecks the same keyword on field switch and scopes both loading and ready deduplication', async () => {
    const old = deferred<ReturnType<typeof result>>(), current = deferred<ReturnType<typeof result>>()
    const s = open(); s.keywordField.value = 'hostname'; s.keyword.value = 'B$'
    mocks.filterMatches.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    s.enabled.value = true
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'devices', 'B$', 'regex', expect.any(AbortSignal), 'hostname')
    s.query.onEnter()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
    const oldSignal = mocks.filterMatches.mock.calls[0]![4] as AbortSignal
    s.keywordField.value = 'cabinet'
    expect(oldSignal.aborted).toBe(true)
    expect(mocks.filterMatches).toHaveBeenCalledTimes(2)
    expect(mocks.filterMatches).toHaveBeenLastCalledWith('A', 'devices', 'B$', 'regex', expect.any(AbortSignal), 'cabinet')
    s.query.onEnter()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(2)
    old.resolve(result(['stale'])); await flushPromises()
    expect(s.query.status.value).toBe('loading')
    expect(s.query.matchedIds.value).toBeNull()
    current.resolve(result(['rack-b'])); await flushPromises()
    expect([...s.query.matchedIds.value!]).toEqual(['rack-b'])
    expect(s.query.appliedQuery.value).toEqual({ keyword: 'B$', keywordMode: 'regex', keywordField: 'cabinet' })
    s.query.onEnter()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(2)
    s.keywordField.value = 'hostname'; await flushPromises()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(3)
    expect(s.query.appliedQuery.value.keywordField).toBe('hostname')
  })

  it('invalidates field changes even in text mode, keeps field/mode on clear and restores all on reset/project changes', async () => {
    const s = open(); s.keyword.value = 'Rack B'
    expect(s.invalidate).not.toHaveBeenCalled()
    s.keywordField.value = 'cabinet'
    expect(s.invalidate).toHaveBeenCalledTimes(1)
    expect(s.query.appliedQuery.value).toEqual({ keyword: 'Rack B', keywordMode: 'text', keywordField: 'cabinet' })
    s.enabled.value = true; await flushPromises()
    s.keyword.value = ''
    expect(s.keywordField.value).toBe('cabinet'); expect(s.enabled.value).toBe(true)
    expect(s.query.blocked.value).toBe(false)
    s.query.reset()
    expect(s.keywordField.value).toBe('all'); expect(s.enabled.value).toBe(false)
    s.keywordField.value = 'hostname'; s.epoch.value++
    expect(s.keywordField.value).toBe('all')
    s.keywordField.value = 'room'; s.project.value = 'B'
    expect(s.keywordField.value).toBe('all')
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })

  it('reports an invalid field as a parameter error and preserves the last applied field and results', async () => {
    const s = open(); s.keyword.value = 'B$'; s.enabled.value = true; await flushPromises()
    const applied = s.query.appliedQuery.value
    mocks.filterMatches.mockRejectedValueOnce(Object.assign(new Error('invalid field'), { data: { kind: 'invalid_keyword_field' } }))
    s.keywordField.value = 'hostname'; await flushPromises()
    expect(s.query.status.value).toBe('invalid'); expect(s.query.blocked.value).toBe(true)
    expect(s.query.error.value).toContain('匹配字段参数错误')
    expect(s.query.error.value).not.toContain('正则')
    expect(s.query.appliedQuery.value).toBe(applied)
  })

  it('keeps text and empty regex local, while toggling a nonempty query submits immediately', async () => {
    const s = open(); s.keyword.value = 'SW.1'
    expect(s.invalidate).not.toHaveBeenCalled() // Ordinary search retains existing row selection.
    expect(mocks.filterMatches).not.toHaveBeenCalled()
    expect(s.query.appliedQuery.value).toEqual({ keyword: 'SW.1', keywordMode: 'text', keywordField: 'all' })
    s.enabled.value = true
    expect(mocks.filterMatches).toHaveBeenCalledWith('A', 'devices', 'SW.1', 'regex', expect.any(AbortSignal))
    await flushPromises(); s.keyword.value = ''
    expect(s.enabled.value).toBe(true)
    expect(s.query.status.value).toBe('idle'); expect(s.query.blocked.value).toBe(false)
    expect(s.query.matchedIds.value).toBeNull()
  })
  it('blocks as soon as draft changes, debounces, preserves raw regex, and deduplicates Enter', async () => {
    const pending = deferred<ReturnType<typeof result>>()
    mocks.filterMatches.mockReturnValue(pending.promise)
    const s = open(); s.enabled.value = true; s.keyword.value = String.raw` \D+&中文# `
    expect(s.query.blocked.value).toBe(true); expect(mocks.filterMatches).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(199); expect(mocks.filterMatches).not.toHaveBeenCalled()
    s.query.onEnter(); s.query.onEnter()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
    expect(mocks.filterMatches.mock.calls[0]?.[2]).toBe(String.raw` \D+&中文# `)
    pending.resolve(result(['a'])); await flushPromises(); s.query.submit()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
    expect(s.query.blocked.value).toBe(false)
  })
  it('ignores late success, late failure, and old finally after a newer request', async () => {
    const a = deferred<ReturnType<typeof result>>(), b = deferred<ReturnType<typeof result>>()
    mocks.filterMatches.mockReturnValueOnce(a.promise).mockReturnValueOnce(b.promise)
    const s = open(); s.keyword.value = '^a'; s.enabled.value = true
    s.keyword.value = '^b'; s.query.submit()
    expect(mocks.filterMatches.mock.calls[0]?.[4].aborted).toBe(true)
    a.reject(new Error('old failure')); await flushPromises()
    expect(s.query.status.value).toBe('loading'); expect(s.query.error.value).toBe('')
    b.resolve(result(['b'])); await flushPromises()
    expect([...s.query.matchedIds.value!]).toEqual(['b'])
    expect(s.query.appliedQuery.value.keyword).toBe('^b')
  })
  it('retains last valid query and ID set on invalid syntax and can retry', async () => {
    const s = open(); mocks.filterMatches.mockResolvedValueOnce(result(['a']))
    s.keyword.value = '^a'; s.enabled.value = true; await flushPromises()
    mocks.filterMatches.mockRejectedValueOnce(Object.assign(new Error('正则表达式有误：missing )'), { data: { kind: 'invalid_regex' } }))
    s.keyword.value = '('; s.query.submit(); await flushPromises()
    expect(s.query.status.value).toBe('invalid'); expect(s.query.blocked.value).toBe(true)
    expect(s.query.error.value).toContain('正则表达式有误')
    expect([...s.query.matchedIds.value!]).toEqual(['a'])
    expect(s.query.appliedQuery.value.keyword).toBe('^a')
    mocks.filterMatches.mockResolvedValueOnce(result([])); s.query.submit(); await flushPromises()
    expect(s.query.status.value).toBe('ready'); expect(s.query.matchedIds.value?.size).toBe(0)
  })
  it('distinguishes service failure from validation and never falls back to text', async () => {
    const s = open(); mocks.filterMatches.mockRejectedValue(new Error('timeout'))
    s.keyword.value = '^a'; s.enabled.value = true; await flushPromises()
    expect(s.query.status.value).toBe('error'); expect(s.query.error.value).toBe('筛选失败，请重试')
    expect(s.enabled.value).toBe(true); expect(s.query.blocked.value).toBe(true)
  })
  it('reports a server query timeout as retryable without presenting partial results', async () => {
    const s = open(); s.keyword.value = '^a'; s.enabled.value = true; await flushPromises()
    const applied = s.query.appliedQuery.value
    mocks.filterMatches.mockRejectedValueOnce(Object.assign(new Error('query deadline'), { data: { kind: 'keyword_query_timeout' } }))
    s.keyword.value = '.*'; s.query.submit(); await flushPromises()
    expect(s.query.status.value).toBe('error'); expect(s.query.blocked.value).toBe(true)
    expect(s.query.error.value).toBe('筛选超时，请缩小筛选范围后重试')
    expect(s.query.appliedQuery.value).toBe(applied)
  })
  it('enforces the UTF-8 byte limit without normalizing source', async () => {
    const s = open(); s.enabled.value = true; s.keyword.value = '汉'.repeat(171); s.query.submit()
    expect(mocks.filterMatches).not.toHaveBeenCalled(); expect(s.query.status.value).toBe('invalid')
    s.keyword.value = 'a'.repeat(512); s.query.submit(); await flushPromises()
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })
  it('does not submit IME intermediate text or candidate-selection Enter', async () => {
    const s = open(); s.enabled.value = true; s.query.onCompositionStart(); s.keyword.value = '业务网'
    s.query.onEnter({ isComposing: true } as KeyboardEvent)
    await vi.advanceTimersByTimeAsync(300); expect(mocks.filterMatches).not.toHaveBeenCalled()
    s.query.onCompositionEnd(); await vi.advanceTimersByTimeAsync(200)
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })
  it('cancels on disable, clear, reset and project epoch changes', async () => {
    const late = deferred<ReturnType<typeof result>>(); mocks.filterMatches.mockReturnValue(late.promise)
    const s = open(); s.keyword.value = '^a'; s.enabled.value = true
    const signal = mocks.filterMatches.mock.calls[0]?.[4]
    s.enabled.value = false; expect(signal.aborted).toBe(true)
    expect(s.query.appliedQuery.value.keywordMode).toBe('text')
    s.enabled.value = true; s.epoch.value++
    expect(s.enabled.value).toBe(false); expect(s.keyword.value).toBe('')
    late.resolve(result(['old'])); await flushPromises()
    expect(s.query.matchedIds.value).toBeNull(); expect(s.query.status.value).toBe('idle')
  })
  it('invalidates on same-project searchable data edits and rechecks', async () => {
    const s = open(); s.keyword.value = '^a'; s.enabled.value = true; await flushPromises()
    s.resources.value[0]!.name = 'new'
    expect(s.query.blocked.value).toBe(true)
    await vi.advanceTimersByTimeAsync(200)
    expect(mocks.filterMatches).toHaveBeenCalledTimes(2)
    expect(s.query.blocked.value).toBe(false)
  })
  it('cancels while hidden, preserves input, and rechecks on activation', async () => {
    const s = open(); s.enabled.value = true; s.keyword.value = '^a'; s.active.value = false
    await vi.advanceTimersByTimeAsync(250); expect(mocks.filterMatches).not.toHaveBeenCalled()
    expect(s.keyword.value).toBe('^a'); expect(s.enabled.value).toBe(true)
    s.active.value = true; await vi.advanceTimersByTimeAsync(200)
    expect(mocks.filterMatches).toHaveBeenCalledTimes(1)
  })
  it('cancels timers and requests on disposal', async () => {
    const s = open(); s.keyword.value = '^a'; s.enabled.value = true
    const signal = mocks.filterMatches.mock.calls[0]?.[4]; s.scope.stop()
    expect(signal.aborted).toBe(true)
  })
})
