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
    { id: 'mgmt', name: '管理网链路', enabled: true, color: '#16a34a', legend_label: 'MGMT', conditions: [{ type: 'link_usage', values: ['mgmt'] }] },
  ]
}

function setupStore() {
  const store = useWorkspaceStore()
  store.currentProject = { id: 'p1', name: 'P' } as any
  store.devices = [{ id: 'd1', hostname: 'SW1', room: 'R1', tags: ['MGMT-A'] } as any, { id: 'd2', hostname: 'SW2', room: 'R2', tags: [] } as any]
  store.links = [{
    id: 'l1', src_device_id: 'd1', dst_device_id: 'd2', src_port_rate: '10G', fiber_type: '单模单芯光纤',
    link_usage: 'mgmt', tags: ['Core'], src_hostname: 'SW1', src_port_name: 'GE1', dst_hostname: 'SW2', dst_port_name: 'GE2'
  } as any]
  store.projectSettings = { ...store.projectSettings, link_color_rules: structuredClone(config) as any }
  return store
}

describe('LinkColorRulesModal', () => {
  beforeEach(() => { setActivePinia(createPinia()); document.body.innerHTML = '' })
  afterEach(() => { document.body.innerHTML = ''; vi.restoreAllMocks() })

  it('renders the draft, previews condition hits, adds a condition and saves the config', async () => {
    const store = setupStore()
    const show = ref(true)
    const wrapper = mount(defineComponent({
      setup: () => () => h(NMessageProvider, null, { default: () => h(LinkColorRulesModal, { show: show.value, 'onUpdate:show': (value: boolean) => { show.value = value } }) })
    }), { attachTo: document.body })
    await flushPromises()
    const modal = wrapper.findComponent(LinkColorRulesModal)
    // Popups live inside a scrolling rule list; teleporting to body keeps long option lists from being clipped.
    const selects = modal.findAllComponents(NSelect)
    expect(selects.length).toBeGreaterThan(0)
    expect(selects.every((select) => select.props('to') === 'body')).toBe(true)
    expect(modal.findComponent(NColorPicker).props('to')).toBe('body')
    const state = (modal.vm as any).$.setupState
    expect(state.draft.rules).toHaveLength(1)
    const inputValues = Array.from(document.body.querySelectorAll('input')).map((input) => (input as HTMLInputElement).value)
    expect(inputValues).toContain('管理网链路')
    expect(inputValues).toContain('MGMT')
    expect(state.rulePreview.mgmt.count).toBe(1)

    state.addRule()
    await flushPromises()
    expect(state.draft.rules).toHaveLength(2)
    state.changeConditionType(state.draft.rules[1], 0, 'link_type')
    expect(state.draft.rules[1].conditions[0]).toEqual({ type: 'link_type', values: [] })
    state.draft.rules[1].conditions[0].values = ['single_core']
    await flushPromises()
    expect(state.rulePreview[state.draft.rules[1].id].count).toBe(1)
    state.removeRule(1)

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
    expect((saveSpy.mock.calls[0][1] as any).link_color_rules.rules[0].id).toBe('mgmt')
    // Saving must close the dialog and keep its draft (previously a same-id currentProject replacement
    // re-initialised the session, reset the draft and skipped the close emit).
    expect(show.value).toBe(false)
    expect(state.draft.rules).toHaveLength(1)
    wrapper.unmount()
  })

  it('rejects a condition without values before calling the API', async () => {
    setupStore()
    const wrapper = mount(defineComponent({
      setup: () => () => h(NMessageProvider, null, { default: () => h(LinkColorRulesModal, { show: true }) })
    }), { attachTo: document.body })
    await flushPromises()
    const state = (wrapper.findComponent(LinkColorRulesModal).vm as any).$.setupState
    const saveSpy = vi.spyOn(api, 'updateProjectSettings').mockResolvedValue({} as any)
    state.addRule()
    await state.save()
    expect(saveSpy).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
