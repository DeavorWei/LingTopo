import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { NRadioGroup, NSelect, NTag } from 'naive-ui'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import DeviceTagInput from '@/components/common/DeviceTagInput.vue'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice } from '@/types/models'

const wrappers: VueWrapper[] = []
beforeEach(() => setActivePinia(createPinia()))
afterEach(() => { wrappers.splice(0).forEach((wrapper) => wrapper.unmount()) })

function keep<T extends VueWrapper>(wrapper: T): T { wrappers.push(wrapper); return wrapper }

describe('shared device tag components', () => {
  it('renders three colored badges plus overflow by default and tolerates old devices without tags', async () => {
    const store = useWorkspaceStore()
    store.projectSettings.tag_colors = { LAN: '#f00' }
    const wrapper = keep(mount(DeviceTagBadges, { props: { tags: ['LAN', 'WAN', 'MGMT', 'CORE'] } }))
    expect(wrapper.text()).toContain('LAN')
    expect(wrapper.text()).toContain('WAN')
    expect(wrapper.text()).toContain('MGMT')
    expect(wrapper.text()).toContain('+1')
    expect(wrapper.findAllComponents(NTag)).toHaveLength(4)
    expect(wrapper.findComponent(NTag).props('color')?.textColor).toBe('#ff0000')
    await wrapper.setProps({ tags: undefined })
    expect(wrapper.text()).toBe('—')
    await wrapper.setProps({ tags: ['LAN', 'lan', 'WAN'], max: 1 })
    expect(wrapper.text()).toContain('+1')
  })

  it('accepts existing or newly typed values, normalizes duplicates and rejects invalid updates', async () => {
    const store = useWorkspaceStore()
    store.projectSettings.tag_colors = { LAN: '#f00' }
    const wrapper = keep(mount(DeviceTagInput, { props: { modelValue: ['LAN'], options: [{ label: 'WAN', value: 'WAN' }] } }))
    expect(wrapper.findComponent(NTag).props('color')?.textColor).toBe('#ff0000')
    const select = wrapper.findComponent(NSelect)
    expect(select.props('options')).toEqual([{ label: 'WAN', value: 'WAN' }])
    select.vm.$emit('update:value', ['LAN', ' lan ', 'WAN'])
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['LAN', 'WAN']])
    select.vm.$emit('update:value', ['LAN', 'a'.repeat(33)])
    await wrapper.vm.$nextTick()
    expect(wrapper.find('[role="alert"]').text()).toContain('32')
    expect(wrapper.emitted('update:modelValue')).toHaveLength(1)
    const create = select.props('onCreate')!
    const newOption = create(' new-tag ')
    select.vm.$emit('update:value', ['LAN', newOption.value])
    expect(wrapper.emitted('update:modelValue')?.[1]).toEqual([['LAN', 'new-tag']])
    const invalid = create('LAN\n')
    select.vm.$emit('update:value', ['LAN', invalid.value])
    await wrapper.vm.$nextTick()
    expect(wrapper.find('[role="alert"]').text()).toContain('控制字符')
    expect(wrapper.emitted('update:modelValue')).toHaveLength(2)
    const reserved = create(' __UnTaGgEd__ ')
    select.vm.$emit('update:value', ['LAN', reserved.value])
    await wrapper.vm.$nextTick()
    expect(wrapper.find('[role="alert"]').text()).toContain('保留标识')
    expect(wrapper.emitted('update:modelValue')).toHaveLength(2)
  })

  it('provides the untagged option, device counts, and any/all/exclude updates', () => {
    const store = useWorkspaceStore()
    store.devices = [{ tags: [] }, {}, { tags: ['LAN'] }] as ProjectDevice[]
    const wrapper = keep(mount(DeviceTagFilter, { props: { modelValue: [], mode: 'any', options: [{ label: 'LAN', value: 'LAN', count: 1 }] } }))
    const select = wrapper.findComponent(NSelect)
    expect(select.props('options')).toEqual([
      { label: '🏷️ 未打标签 (2)', value: '__untagged__' }, { label: 'LAN (1)', value: 'LAN' }
    ])
    select.vm.$emit('update:value', ['__untagged__'])
    expect(wrapper.emitted('update:modelValue')?.[0]).toEqual([['__untagged__']])
    const radios = wrapper.findComponent(NRadioGroup)
    // The radio group is rendered inside the select dropdown; invoke the shared callback directly.
    if (radios.exists()) radios.vm.$emit('update:value', 'all')
    else (wrapper.vm as any).$.setupState.updateMode('all')
    ;(wrapper.vm as any).$.setupState.updateMode('exclude')
    expect(wrapper.emitted('update:mode')).toEqual([['all'], ['exclude']])
  })
})
