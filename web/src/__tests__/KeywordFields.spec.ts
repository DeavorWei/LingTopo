import { describe, expect, it } from 'vitest'
import { mount, shallowMount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { NSelect } from 'naive-ui'
import KeywordFieldSelect from '@/components/common/KeywordFieldSelect.vue'
import { keywordFieldOptions, keywordPlaceholder, keywordTextValues, matchesKeywordText } from '@/utils/keyword_fields'

describe('shared keyword fields', () => {
  it.each([
    { scope: 'devices', keys: 'all hostname mgmt_ip model serial_no region room cabinet role tier tags' },
    { scope: 'links', keys: 'all src_hostname dst_hostname src_port_name dst_port_name src_room dst_room src_optic_type dst_optic_type link_usage link_group' },
    { scope: 'ports', keys: 'all hostname device_model room port_name port_rate connector peer_hostname peer_port_name' },
    { scope: 'oob', keys: 'all hostname mgmt_ip room' }
  ] as const)('uses the approved $scope keys in one non-clearable accessible selector', ({ scope, keys }) => {
    expect(keywordFieldOptions[scope].map(option => option.value)).toEqual(keys.split(' '))
    const wrapper = shallowMount(KeywordFieldSelect, { props: { scope, value: 'all' }, global: { stubs: { Tooltip: { template: '<div><slot name="trigger" /><slot /></div>' } } } })
    const selector = wrapper.findComponent(NSelect)
    expect(selector.props('clearable')).toBe(false)
    expect(selector.props('filterable')).toBe(true)
    expect(selector.props('showOnFocus')).toBe(true)
    expect(selector.props('inputProps')).toMatchObject({ 'aria-label': '匹配字段', role: 'combobox' })
    expect(wrapper.text()).toContain('OR')
    expect(wrapper.text()).toContain('^ 和 $')
    wrapper.unmount()
  })

  it.each(['devices', 'links', 'ports', 'oob'] as const)('names the real $scope Tab focus target and preserves keyboard selection', async (scope) => {
    const host = document.createElement('div')
    document.body.append(host)
    const wrapper = mount(KeywordFieldSelect, { props: { scope, value: 'all' }, attachTo: host })
    try {
      await nextTick()
      // Happy DOM does not synthesize Tab traversal: focus its actual tab stop.
      const tabStop = wrapper.get<HTMLElement>('[tabindex="0"]')
      tabStop.element.focus()
      await nextTick()
      const input = wrapper.get<HTMLInputElement>('input[role="combobox"]')
      expect(document.activeElement).toBe(input.element)
      expect(input.attributes('aria-label')).toBe('匹配字段')
      expect(input.attributes('aria-expanded')).toBe('true')
      const menuId = input.attributes('aria-controls')
      expect(menuId).toBeTruthy()
      expect(document.getElementById(menuId || '')?.getAttribute('role')).toBe('listbox')
      expect(wrapper.findComponent(NSelect).props('clearable')).toBe(false)
      await input.trigger('keydown', { key: 'ArrowDown' })
      await input.trigger('keydown', { key: 'Enter' })
      expect(wrapper.emitted('update:value')?.at(-1)).toEqual([keywordFieldOptions[scope][1].value])
      expect(input.attributes('aria-expanded')).toBe('false')
    } finally {
      wrapper.unmount()
      host.remove()
    }
  })

  it.each(['devices', 'links', 'oob'] as const)('extracts independent raw values for every $scope field, never display labels or joined tags', (scope) => {
    for (const { value: field } of keywordFieldOptions[scope]) {
      if (field === 'all') continue
      const row = field === 'tags' ? { tags: ['业务', '网络'] } : { [field]: 'Raw Value' }
      expect(keywordTextValues(scope, row, field)).toEqual(field === 'tags' ? ['业务', '网络'] : ['Raw Value'])
      expect(keywordTextValues(scope, row, 'all')).toEqual(field === 'tags' ? ['业务', '网络'] : ['Raw Value'])
      for (const { value: other } of keywordFieldOptions[scope]) {
        if (other !== 'all' && other !== field) expect(keywordTextValues(scope, row, other)).toEqual([])
      }
    }
    expect(matchesKeywordText(scope, { room: ' DC-A ' }, '', 'hostname')).toBe(true)
  })

  it('keeps legacy text normalization, literal regex characters and per-tag matching', () => {
    const row = { hostname: 'DEV-A', cabinet: 'Rack B', tags: ['业务', '网络'] }
    expect(matchesKeywordText('devices', row, ' b ', 'all')).toBe(true)
    expect(matchesKeywordText('devices', row, ' b ', 'hostname')).toBe(false)
    expect(matchesKeywordText('devices', row, ' b ', 'cabinet')).toBe(true)
    expect(matchesKeywordText('devices', row, 'B$', 'cabinet')).toBe(false)
    expect(matchesKeywordText('devices', row, '业务网络', 'tags')).toBe(false)
    expect(matchesKeywordText('devices', { region: '' }, '默认区域', 'region')).toBe(false)
    expect(keywordTextValues('devices', { hostname: '', cabinet: null }, 'all')).toEqual([])
    expect(keywordPlaceholder('devices', 'hostname', true)).toContain('主机名')
    expect(keywordPlaceholder('ports', 'peer_hostname', false)).toContain('对端设备名')
  })
})
