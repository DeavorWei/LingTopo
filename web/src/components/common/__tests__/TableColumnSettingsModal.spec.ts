import { afterEach, describe, expect, it } from 'vitest'
import { mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'
import { NButton, NCheckbox, NInputNumber } from 'naive-ui'
import TableColumnSettingsModal from '@/components/common/TableColumnSettingsModal.vue'

const columns = [
  { key: 'hostname', title: '设备名称' },
  { key: 'vendor', title: '厂商' }
]
const wrappers: VueWrapper[] = []
function mountModal(setting = { widths: {}, hidden: [] as string[] }) {
  const wrapper = mount(TableColumnSettingsModal, {
    props: { show: true, tableLabel: '设备管理', columns, setting },
    attachTo: document.body
  })
  wrappers.push(wrapper)
  return wrapper
}
afterEach(() => {
  wrappers.splice(0).forEach((wrapper) => wrapper.unmount())
  document.body.innerHTML = ''
})

describe('TableColumnSettingsModal', () => {
  it('shows all columns by default and emits immutable visibility/width updates', async () => {
    const wrapper = mountModal()
    await nextTick()
    expect(document.body.textContent).toContain('列设置 · 设备管理')
    expect(wrapper.findAllComponents(NCheckbox)).toHaveLength(2)
    expect(wrapper.findAllComponents(NCheckbox).every((checkbox) => checkbox.props('checked') === true)).toBe(true)

    wrapper.findAllComponents(NCheckbox)[1]!.vm.$emit('update:checked', false)
    await nextTick()
    expect(wrapper.emitted('update:setting')!.at(-1)![0]).toEqual({ widths: {}, hidden: ['vendor'] })

    wrapper.findAllComponents(NInputNumber)[0]!.vm.$emit('update:value', 260)
    await nextTick()
    expect(wrapper.emitted('update:setting')!.at(-1)![0]).toEqual({ widths: { hostname: 260 }, hidden: [] })

    const reset = wrapper.findAllComponents(NButton).find((button) => button.text() === '恢复默认')!
    await reset.trigger('click')
    expect(wrapper.emitted('update:setting')!.at(-1)![0]).toEqual({ widths: {}, hidden: [] })
  })

  it('shows a manual width and clears it back to adaptive', async () => {
    const wrapper = mountModal({ widths: { hostname: 260 }, hidden: [] })
    await nextTick()
    const input = wrapper.findAllComponents(NInputNumber)[0]!
    expect(input.props('value')).toBe(260)
    expect(document.body.textContent).toContain('自适应')
    await wrapper.findAllComponents(NButton).find((button) => button.text() === '自适应')!.trigger('click')
    expect(wrapper.emitted('update:setting')!.at(-1)![0]).toEqual({ widths: {}, hidden: [] })
  })
})
