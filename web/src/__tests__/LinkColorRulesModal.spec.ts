import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { NColorPicker, NMessageProvider, NSelect } from 'naive-ui'
import LinkColorRulesModal from '@/components/LinkColorRulesModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'

const config = {
  schema_version: 1,
  legend: { only_matched: true },
  rules: [
    { id: 'core', name: '核心链路', enabled: true, color: '#16a34a', legend_label: '核心', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] },
  ]
}

function makeLink(id: string, tags: string[]) {
  return {
    id, src_device_id: 'd1', dst_device_id: 'd2', src_port_rate: '10G', fiber_type: 'LC-LC OS2单模单芯光纤(BiDi)',
    link_usage: 'normal', tags, src_hostname: 'SW1', src_port_name: 'GE1', dst_hostname: 'SW2', dst_port_name: 'GE2',
  }
}

function setupStore() {
  const store = useWorkspaceStore()
  store.currentProject = { id: 'p1', name: 'P' } as any
  store.devices = [{ id: 'd1', hostname: 'SW1', room: 'R1', tags: ['MGMT-A'] } as any, { id: 'd2', hostname: 'SW2', room: 'R2', tags: [] } as any]
  store.links = [
    makeLink('l1', ['核心']),
    makeLink('l2', ['核心', '备份']),
    makeLink('l3', ['备份']),
    makeLink('l4', []),
  ] as any
  store.projectSettings = { ...store.projectSettings, link_color_rules: JSON.parse(JSON.stringify(config)) as any }
  return store
}

function mountModal(showRef = ref(true)) {
  const wrapper = mount(defineComponent({
    setup: () => () => h(NMessageProvider, null, { default: () => h(LinkColorRulesModal, { show: showRef.value, 'onUpdate:show': (value: boolean) => { showRef.value = value } }) })
  }), { attachTo: document.body })
  const modal = wrapper.findComponent(LinkColorRulesModal)
  const state = (modal.vm as any).$.setupState
  return { wrapper, modal, state, show: showRef }
}

describe('LinkColorRulesModal', () => {
  beforeEach(() => { setActivePinia(createPinia()); document.body.innerHTML = '' })
  afterEach(() => { document.body.innerHTML = ''; vi.restoreAllMocks() })

  it('renders the tag-only draft, previews tag hits, edits mode/tags and saves while surviving a same-id project reload', async () => {
    const store = setupStore()
    const { wrapper, modal, state, show } = mountModal()
    await flushPromises()

    // Popups live inside a scrolling rule list; teleporting to body keeps long option lists from being clipped.
    const selects = modal.findAllComponents(NSelect)
    expect(selects.length).toBeGreaterThan(0)
    expect(selects.every((select) => select.props('to') === 'body')).toBe(true)
    expect(modal.findComponent(NColorPicker).props('to')).toBe('body')

    expect(state.draft.rules).toHaveLength(1)
    expect(state.draft.rules[0].conditions).toEqual([{ type: 'link_tag', mode: 'any', tags: ['核心'] }])
    const inputValues = Array.from(document.body.querySelectorAll('input')).map((input) => (input as HTMLInputElement).value)
    expect(inputValues).toContain('核心链路')
    expect(inputValues).toContain('核心')
    expect(state.rulePreview.core.count).toBe(2)
    expect(document.body.textContent).not.toContain('当前工程还没有链路标签')

    // Existing link tags are deduped case-insensitively, sorted zh-CN and never include the removed sentinel.
    expect(state.linkTagOptions.map((option: any) => option.value)).toEqual(['备份', '核心'].sort((a, b) => a.localeCompare(b, 'zh-CN')))
    expect(state.linkTagOptions.some((option: any) => option.value === '__untagged__')).toBe(false)

    // Preview table follows the tag condition and shows one row per matched link.
    state.togglePreview('core')
    await flushPromises()
    expect(document.body.textContent).toContain('标签命中预览（前 30 条）')
    expect(document.body.querySelectorAll('.lcr-preview-table tbody tr').length).toBe(2)
    expect(document.body.querySelector('.lcr-preview-table')?.textContent).toContain('标签')
    state.togglePreview('core')

    state.addRule()
    await flushPromises()
    expect(state.draft.rules).toHaveLength(2)
    const added = state.draft.rules[1]
    expect(added.conditions).toEqual([{ type: 'link_tag', mode: 'any', tags: [] }])
    expect(state.rulePreview[added.id].count).toBe(0)

    state.setTagSelection(added, ['备份'])
    await flushPromises()
    expect(state.rulePreview[added.id].count).toBe(2)
    state.setTagMode(added, 'all')
    state.setTagSelection(added, ['核心', '备份'])
    await flushPromises()
    expect(state.rulePreview[added.id].count).toBe(1)
    state.setTagSelection(added, ['核心'])
    await flushPromises()
    // The first rule (any 核心) also matches l1 and l2; per-rule preview counts independent hits.
    expect(state.rulePreview[added.id].count).toBe(2)
    state.removeRule(1)
    await flushPromises()
    expect(state.draft.rules).toHaveLength(1)

    const saveSpy = vi.spyOn(api, 'updateProjectSettings').mockResolvedValue({} as any)
    // Mirror reloadByScopes: replacing currentProject with a same-id object must not re-init the dialog mid-save.
    vi.spyOn(store, 'reloadByScopes').mockImplementation(async () => {
      store.currentProject = { ...store.currentProject } as any
      await Promise.resolve()
    })
    await state.save()
    await flushPromises()
    expect(saveSpy).toHaveBeenCalledTimes(1)
    expect(saveSpy.mock.calls[0][0]).toBe('p1')
    const payload = (saveSpy.mock.calls[0][1] as any).link_color_rules
    expect(payload.rules[0].id).toBe('core')
    expect(payload.rules[0].conditions).toEqual([{ type: 'link_tag', mode: 'any', tags: ['核心'] }])
    expect(payload.legend.only_matched).toBe(true)
    // Saving must close the dialog and keep its draft (previously a same-id currentProject replacement
    // re-initialised the session, reset the draft and skipped the close emit).
    expect(show.value).toBe(false)
    expect(state.draft.rules).toHaveLength(1)
    wrapper.unmount()
  })

  it('shows a hint when the project has no link tags yet and never offers __untagged__', async () => {
    const store = setupStore()
    store.links = [makeLink('l1', []), makeLink('l2', ['__untagged__', ' 核心 ', '备份', '核心', ''])] as any
    const { wrapper, state } = mountModal()
    await flushPromises()
    expect(state.hasProjectLinkTags).toBe(true)
    expect(state.linkTagOptions.map((option: any) => option.value)).toEqual(['备份', '核心'].sort((a, b) => a.localeCompare(b, 'zh-CN')))
    expect(document.body.textContent).not.toContain('当前工程还没有链路标签')
    wrapper.unmount()

    document.body.innerHTML = ''
    setActivePinia(createPinia())
    const emptyStore = setupStore()
    emptyStore.links = [makeLink('l1', []), makeLink('l2', [])] as any
    const second = mountModal()
    await flushPromises()
    expect(second.state.hasProjectLinkTags).toBe(false)
    expect(document.body.textContent).toContain('当前工程还没有链路标签，请先在连线台账为连线打标签')
    second.wrapper.unmount()
  })

  it('rejects empty or invalid tag conditions before calling the API, then saves a valid one', async () => {
    const store = setupStore()
    const { wrapper, state, show } = mountModal()
    await flushPromises()
    const saveSpy = vi.spyOn(api, 'updateProjectSettings').mockResolvedValue({} as any)
    vi.spyOn(store, 'reloadByScopes').mockResolvedValue(undefined as any)

    state.addRule()
    await flushPromises()
    const added = state.draft.rules[1]
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()

    added.conditions[0].tags = ['  ', '']
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()

    added.conditions[0].tags = ['__untagged__']
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()

    added.conditions[0] = { type: 'link_tag', mode: 'none', tags: ['备份'] }
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()

    added.conditions[0] = { type: 'link_tag', mode: 'any', tags: [] }
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()

    // Rule-level validation: name, color, legend length and exactly one link_tag condition.
    added.conditions[0] = { type: 'link_tag', mode: 'any', tags: ['备份'] }
    added.name = '   '
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()
    added.name = '备份链路'
    added.color = 'red'
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()
    added.color = '#f59e0b'
    added.legend_label = '图'.repeat(33)
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()
    added.legend_label = '备份'
    added.conditions.push({ type: 'link_tag', mode: 'all', tags: ['核心'] })
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()
    added.conditions = [{ type: 'link_tag', mode: 'any', tags: [] }]
    added.conditions[0].tags = ['备份']
    await flushPromises()
    await state.save()
    await flushPromises()
    expect(saveSpy).toHaveBeenCalledTimes(1)
    const payload = (saveSpy.mock.calls[0][1] as any).link_color_rules
    expect(payload.rules).toHaveLength(2)
    expect(payload.rules[1].conditions).toEqual([{ type: 'link_tag', mode: 'any', tags: ['备份'] }])
    expect(show.value).toBe(false)
    wrapper.unmount()
  })
})
