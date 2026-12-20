import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NMessageProvider } from 'naive-ui'
import DeviceNamingBuilder from '@/components/common/DeviceNamingBuilder.vue'
import PortPanelExportModal from '@/components/PortPanelExportModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { buildPortPanelLayout, isManagementOrConsolePort } from '@/utils/port_panel_layout'
import {
  createFilenameDeduplicator,
  createTokenId,
  instantiateNamingPreset,
  loadPortPanelExportConfig,
  renderDeviceNaming,
  savePortPanelExportConfig,
  type NamingToken
} from '@/utils/port_panel_naming'
import { renderPortPanelSVG } from '@/utils/port_panel_svg'
import type { DeviceInterface, ProjectDevice } from '@/types/models'

function makeDevice(overrides: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id: 'dev_1',
    hostname: 'SW-CORE-01',
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6820H-48S6CQ',
    role: '核心交换机',
    tier: '核心',
    status: 'new',
    serial_no: 'SN-1001',
    region: '北京区',
    room: 'A1机房',
    cabinet: 'C01',
    u_start: 10,
    u_height: 1,
    u_range_text: 'U10',
    power_w: 250,
    weight_kg: 8.5,
    mgmt_ip: '10.0.0.10',
    chassis_ready: true,
    on_canvas: true,
    canvas_x: 0,
    canvas_y: 0,
    remark: '',
    total_ports: 12,
    used_ports: 3,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: '',
    ...overrides
  }
}

function makePort(overrides: Partial<DeviceInterface>): DeviceInterface {
  return {
    id: 'p1',
    device_id: 'dev_1',
    slot_no: '',
    interface_spec_code: 'GE_RJ45',
    port_name: 'GE0/0/1',
    port_index: 1,
    connector: 'RJ45',
    port_rate: '1G',
    supported_rates: ['1G'],
    port_role: 'service',
    occupied_link_id: null,
    peer_summary: '',
    ...overrides
  }
}

describe('port_panel_naming', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('renders fields, collapses dangling separators on empty fields, and sanitizes filenames while preserving title', () => {
    const tokens: NamingToken[] = [
      { id: '1', kind: 'field', key: 'room' },
      { id: '2', kind: 'text', value: '_' },
      { id: '3', kind: 'field', key: 'cabinet' },
      { id: '4', kind: 'text', value: '_' },
      { id: '5', kind: 'field', key: 'hostname' },
      { id: '6', kind: 'text', value: '_' },
      { id: '7', kind: 'field', key: 'port_usage' }
    ]
    const dev = makeDevice({ room: 'A1机房', cabinet: '', hostname: 'SW/01:Core' })
    const res = renderDeviceNaming(tokens, dev, { used: 4, total: 24 })
    expect(res.title).toBe('A1机房_SW/01:Core_4/24')
    expect(res.filenameStem).toBe('A1机房_SW-01-Core_4-24')
  })

  it('falls back to hostname when all template fields resolve empty and deduplicates batch filenames', () => {
    const tokens: NamingToken[] = [{ id: '1', kind: 'field', key: 'serial_no' }]
    const dev = makeDevice({ serial_no: '', hostname: 'SW-FALLBACK' })
    expect(renderDeviceNaming(tokens, dev).title).toBe('SW-FALLBACK')

    const dedupe = createFilenameDeduplicator()
    expect(dedupe('CE6881', 'png')).toBe('CE6881.png')
    expect(dedupe('CE6881', 'png')).toBe('CE6881_2.png')
    expect(dedupe('ce6881', 'png')).toBe('ce6881_3.png')
  })

  it('persists and restores export config from localStorage', () => {
    expect(loadPortPanelExportConfig().theme).toBe('light')
    const custom: NamingToken[] = [
      { id: createTokenId(), kind: 'field', key: 'room' },
      { id: createTokenId(), kind: 'text', value: '-' },
      { id: createTokenId(), kind: 'field', key: 'hostname' }
    ]
    savePortPanelExportConfig({ tokens: custom, format: 'svg', oobMode: 'separate', theme: 'dark' })
    const loaded = loadPortPanelExportConfig()
    expect(loaded.format).toBe('svg')
    expect(loaded.oobMode).toBe('separate')
    expect(loaded.theme).toBe('dark')
    expect(loaded.tokens.map((t) => (t.kind === 'field' ? t.key : t.value))).toEqual(['room', '-', 'hostname'])
  })
})

describe('port_panel_layout & port_panel_svg', () => {
  const fixedPorts: DeviceInterface[] = [
    makePort({ id: 'g1', interface_spec_code: 'ETH_1G', port_name: 'GE0/0/1', port_index: 1, port_rate: '1G', connector: 'RJ45', port_role: 'service', occupied_link_id: 'lnk1' }),
    makePort({ id: 'g2', interface_spec_code: 'ETH_1G', port_name: 'GE0/0/2', port_index: 2, port_rate: '1G', connector: 'RJ45', port_role: 'service' }),
    makePort({ id: 'x1', interface_spec_code: 'OPTIC_10G', port_name: '10GE1/0/1', port_index: 3, port_rate: '10G', connector: 'SFP+', port_role: 'service', occupied_link_id: 'lnk2' }),
    makePort({ id: 'x2', interface_spec_code: 'OPTIC_10G', port_name: '10GE1/0/2', port_index: 4, port_rate: '10G', connector: 'SFP+', port_role: 'service' }),
    makePort({ id: 'q1', interface_spec_code: 'OPTIC_40G', port_name: '40GE1/0/1', port_index: 5, port_rate: '40G', connector: 'QSFP+', port_role: 'uplink' }),
    makePort({ id: 'q2', interface_spec_code: 'OPTIC_40G', port_name: '40GE1/0/2', port_index: 6, port_rate: '40G', connector: 'QSFP+', port_role: 'uplink' }),
    makePort({ id: 'm1', interface_spec_code: 'MGMT_ETH_RJ45', port_name: 'ETH', port_index: 7, port_rate: '1G', connector: 'RJ45', port_role: 'mgmt', occupied_link_id: 'lnk_mgmt' }),
    makePort({ id: 'c1', interface_spec_code: 'CONSOLE_RJ45', port_name: 'Console', port_index: 8, port_rate: 'Console', connector: 'RJ45', port_role: 'console' })
  ]

  it('places all fixed-device business rates (1G/10G/40G) in ONE single horizontal row with 2 ports per column and hides mgmt/console by default', () => {
    expect(isManagementOrConsolePort(fixedPorts[6])).toBe(true)
    expect(isManagementOrConsolePort(fixedPorts[7])).toBe(true)
    expect(isManagementOrConsolePort(fixedPorts[0])).toBe(false)

    const businessOnly = buildPortPanelLayout({ form_factor: 'fixed' }, fixedPorts, 'business_only')
    expect(businessOnly.rows).toHaveLength(1)
    expect(businessOnly.rows[0].sections).toHaveLength(3)
    expect(businessOnly.rows[0].sections.map((s) => s.columnCount)).toEqual([1, 1, 1])
    expect(businessOnly.totalPorts).toBe(6)
    expect(businessOnly.occupiedPorts).toBe(2)

    const withOob = buildPortPanelLayout({ form_factor: 'fixed' }, fixedPorts, 'with_oob_right')
    expect(withOob.rows).toHaveLength(1)
    expect(withOob.rows[0].sections).toHaveLength(4)
    expect(withOob.rows[0].sections[3].isOob).toBe(true)
    expect(withOob.rows[0].sections[3].total).toBe(2)
    expect(withOob.totalPorts).toBe(8)
    expect(withOob.occupiedPorts).toBe(3)

    const oobOnly = buildPortPanelLayout({ form_factor: 'fixed' }, fixedPorts, 'oob_only')
    expect(oobOnly.rows).toHaveLength(1)
    expect(oobOnly.totalPorts).toBe(2)
    expect(oobOnly.occupiedPorts).toBe(1)
  })

  it('groups chassis devices one row per slot and keeps mixed rates in each slot on one horizontal row', () => {
    const chassisPorts: DeviceInterface[] = [
      makePort({ id: 's1p1', slot_no: '1', interface_spec_code: '10G', port_name: '10GE1/0/1', port_index: 1, port_rate: '10G' }),
      makePort({ id: 's1p2', slot_no: '1', interface_spec_code: '100G', port_name: '100GE1/0/1', port_index: 2, port_rate: '100G' }),
      makePort({ id: 's2p1', slot_no: '2', interface_spec_code: '10G', port_name: '10GE2/0/1', port_index: 1, port_rate: '10G' }),
      makePort({ id: 'cm1', slot_no: '', interface_spec_code: 'MGMT_ETH_RJ45', port_name: 'ETH', port_index: 99, port_rate: '1G', port_role: 'mgmt' })
    ]
    const layout = buildPortPanelLayout({ form_factor: 'chassis' }, chassisPorts, 'with_oob_right')
    expect(layout.rows.map((r) => r.title)).toEqual(['Slot 1', 'Slot 2', '管理/Console'])
    expect(layout.rows[0].sections).toHaveLength(2)
  })

  it('renders deterministic SVG in light (default) and dark themes with strictly grey/blue socket colors', () => {
    const dev = makeDevice()
    const layout = buildPortPanelLayout(dev, fixedPorts, 'business_only')

    const light = renderPortPanelSVG({ device: dev, layout, title: 'A1机房_SW-CORE-01_CE6820H' })
    expect(light.svg).toContain('data-theme="light"')
    expect(light.svg).toContain('A1机房_SW-CORE-01_CE6820H')
    expect(light.svg).toContain('端口占用 2 / 6')
    expect(light.svg).toContain('fill="#94a3b8"')
    expect(light.svg).toContain('fill="#2563eb"')
    expect(light.svg).not.toContain('#7e22ce')
    expect(light.svg).not.toContain('#d97706')
    expect(light.svg).not.toContain('#059669')

    const dark = renderPortPanelSVG({ device: dev, layout, title: 'A1机房_SW-CORE-01_CE6820H', theme: 'dark' })
    expect(dark.svg).toContain('data-theme="dark"')
    expect(dark.svg).toContain('fill="#0f172a"')
    expect(dark.svg).toContain('fill="#334155"')
    expect(dark.svg).toContain('fill="#2563eb"')
  })
})

describe('DeviceNamingBuilder.vue', () => {
  it('supports clicking/dragging fields into the input box, removing chips, and live previewing', async () => {
    const dev = makeDevice({ room: 'A1机房', cabinet: 'C01', hostname: 'SW-01', model: 'S5735' })
    let tokens = instantiateNamingPreset('hostname_only')
    const wrapper = mount(DeviceNamingBuilder, {
      props: {
        modelValue: tokens,
        previewDevices: [dev],
        format: 'png2x',
        oobMode: 'hide',
        'onUpdate:modelValue': (next: NamingToken[]) => {
          tokens = next
          void wrapper.setProps({ modelValue: next })
        }
      }
    })
    await flushPromises()
    expect(wrapper.find('.dnb-preview-file').text()).toBe('SW-01.png')

    // Click "机房" palette chip -> appends with auto '_'
    await wrapper.find('button[data-source-field="room"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('.dnb-preview-file').text()).toBe('SW-01_A1机房.png')

    // Simulate drag & drop of "型号" into slot 0 (before first chip)
    const modelSource = wrapper.find('button[data-source-field="model"]')
    const firstSlot = wrapper.findAll('.dnb-text-slot')[0]
    await modelSource.trigger('dragstart')
    await firstSlot.trigger('drop')
    await flushPromises()
    expect(wrapper.find('.dnb-preview-file').text()).toBe('S5735_SW-01_A1机房.png')

    // Remove the first chip ("型号")
    await wrapper.findAll('.dnb-chip-remove')[0].trigger('click')
    await flushPromises()
    expect(wrapper.find('.dnb-preview-file').text()).toBe('SW-01_A1机房.png')

    wrapper.unmount()
  })
})

describe('PortPanelExportModal.vue lazy mount loading', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    localStorage.clear()
  })

  it('loads all device interfaces immediately when lazily mounted with modelValue=true', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'Demo',
      db_filename: 'demo.ltopo',
      project_code: '',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const dev = makeDevice({ id: 'dev_1', hostname: 'SW-CORE-01', total_ports: 2 })
    store.devices = [dev]
    const spy = vi.spyOn(api, 'listAllDeviceInterfaces').mockResolvedValueOnce({
      dev_1: [
        makePort({ id: 'p1', device_id: 'dev_1', port_name: 'GE0/0/1', port_index: 1 }),
        makePort({ id: 'p2', device_id: 'dev_1', port_name: 'GE0/0/2', port_index: 2, occupied_link_id: 'lnk1' })
      ]
    })

    const Host = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () => h(PortPanelExportModal, { modelValue: true })
          })
      }
    })
    const wrapper = mount(Host, { attachTo: document.body })
    await flushPromises()

    expect(spy).toHaveBeenCalledExactlyOnceWith('proj_1')
    const modalText = document.body.querySelector('.port-panel-export-modal')?.textContent || ''
    expect(modalText).toContain('已选 1 / 1 台')
    expect(modalText).toContain('业务 2口')
    const previewSvg = document.body.querySelector('.port-panel-export-modal .ppe-svg-stage svg')
    expect(previewSvg).not.toBeNull()
    expect(previewSvg?.getAttribute('data-theme')).toBe('light')

    spy.mockRestore()
    wrapper.unmount()
  })
})
