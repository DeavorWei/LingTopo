import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider, NSelect } from 'naive-ui'
import ProjectSettingsView from '@/views/workspace/ProjectSettingsView.vue'
import TopologyStudioView from '@/views/workspace/TopologyStudioView.vue'
import LinkCreatorModal from '@/components/LinkCreatorModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getProject: vi.fn().mockResolvedValue({
      id: 'proj_1',
      name: 'ScopeDemo',
      db_filename: 'proj_1.ltopo',
      project_code: 'P1',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }),
    updateProject: vi.fn().mockResolvedValue({}),
    getProjectSettings: vi.fn().mockResolvedValue({
      regions: [],
      rooms: [],
      default_region: '',
      default_room: '',
      default_rack_u: 42,
      setup_completed: true,
      health_disabled_rules: [],
      hostname_regex: '',
      allowed_template_ids: ['tpl_1', 'tpl_2'],
      allowed_optic_models: ['10G-SFP+-SR (多模)', '10G-SFP+-LR (单模10km)'],
      template_scope_restricted: false,
      optic_scope_restricted: false
    }),
    updateProjectSettings: vi.fn().mockImplementation((_pid, payload) => Promise.resolve(payload)),
    getGlobalTitleBlock: vi.fn().mockResolvedValue({}),
    saveGlobalTitleBlock: vi.fn().mockResolvedValue({}),
    listDeviceInterfaces: vi.fn().mockResolvedValue([
      {
        id: 'if_1',
        device_id: 'dev_1',
        slot_no: '',
        interface_spec_code: 'OPTIC_SFP_PLUS_10G',
        port_name: '10GE1/0/1',
        port_index: 1,
        connector: 'SFP+',
        port_rate: '10G',
        supported_rates: ['1G', '10G'],
        port_role: 'service',
        occupied_link_id: null,
        peer_summary: ''
      }
    ]),
    createLinks: vi.fn().mockResolvedValue([]),
    updateLink: vi.fn().mockResolvedValue({})
  }
}))

function wrapWithProviders(comp: any, props: Record<string, any> = {}) {
  return defineComponent({
    render() {
      return h(NMessageProvider, null, {
        default: () =>
          h(NDialogProvider, null, {
            default: () =>
              h(NNotificationProvider, null, {
                default: () => h(comp, props)
              })
          })
      })
    }
  })
}

function seedStore(store: ReturnType<typeof useWorkspaceStore>) {
  store.currentProject = {
    id: 'proj_1',
    name: 'ScopeDemo',
    db_filename: 'proj_1.ltopo',
    project_code: 'P1',
    customer: '',
    author: '',
    version: 'v1.0',
    description: '',
    device_count: 2,
    link_count: 0,
    last_opened_at: '',
    created_at: '',
    updated_at: ''
  }
  store.templates = [
    {
      id: 'tpl_1',
      vendor: 'Huawei',
      category: 'Switch',
      form_factor: 'fixed',
      model: 'S5735-Allowed',
      display_name: 'Allowed Switch',
      u_height: 1,
      icon_type: 'switch_fixed',
      port_groups: [],
      chassis_slots: { lpu_slots: [], mpu_slots: [] },
      total_ports: 28,
      remark: '',
      is_builtin: true,
      created_at: '',
      updated_at: ''
    },
    {
      id: 'tpl_2',
      vendor: 'Huawei',
      category: 'Switch',
      form_factor: 'fixed',
      model: 'S6730-Blocked',
      display_name: 'Blocked Switch',
      u_height: 1,
      icon_type: 'switch_fixed',
      port_groups: [],
      chassis_slots: { lpu_slots: [], mpu_slots: [] },
      total_ports: 56,
      remark: '',
      is_builtin: true,
      created_at: '',
      updated_at: ''
    }
  ]
  store.opticModules = [
    {
      model: '10G-SFP+-SR (多模)',
      rate: '10G',
      connector: 'SFP+',
      fiber_mode: 'MM',
      fiber_cores: 2,
      optical_interface: 'LC',
      nominal_distance: '300m',
      interop_group: '10G-SR',
      pair_group: '',
      is_builtin: true,
      remark: ''
    },
    {
      model: '10G-SFP+-LR (单模10km)',
      rate: '10G',
      connector: 'SFP+',
      fiber_mode: 'SM',
      fiber_cores: 2,
      optical_interface: 'LC',
      nominal_distance: '10km',
      interop_group: '10G-LR',
      pair_group: '',
      is_builtin: true,
      remark: ''
    }
  ]
  store.fiberTypes = [
    { name: 'LC-LC OM3多模双芯光纤', fiber_mode: 'MM', fiber_cores: 2, optical_interface: 'LC', is_builtin: true, remark: '' },
    { name: 'LC-LC OS2单模双芯光纤', fiber_mode: 'SM', fiber_cores: 2, optical_interface: 'LC', is_builtin: true, remark: '' },
    { name: 'SFP+高速电缆(DAC)', fiber_mode: 'DAC', fiber_cores: 0, optical_interface: 'DAC', is_builtin: true, remark: '' }
  ]
  store.interfaceTypes = [
    {
      code: 'OPTIC_SFP_PLUS_10G',
      name: '10GE SFP+',
      connector: 'SFP+',
      default_rate: '10G',
      supported_rates: ['1G', '10G'],
      port_role: 'service',
      default_prefix: '10GE1/0/',
      description: '',
      sort_order: 10,
      allowed_parts: [
        {
          part_category: 'optic_fiber',
          label: '10GE 光模块 + 光纤',
          rate: '10G',
          optic_models: ['10G-SFP+-SR (多模)', '10G-SFP+-LR (单模10km)'],
          cable_types: ['LC-LC OM3多模双芯光纤', 'LC-LC OS2单模双芯光纤']
        },
        {
          part_category: 'dac',
          label: 'SFP+ 高速电缆 (DAC)',
          rate: '10G',
          optic_models: null,
          cable_types: ['SFP+高速电缆(DAC)']
        }
      ]
    }
  ]
  store.devices = [
    {
      id: 'dev_1', hostname: 'SW-1', template_id: 'tpl_1', vendor: 'Huawei', category: 'Switch', form_factor: 'fixed',
      model: 'S5735-Allowed', role: '交换机', tier: '接入', status: 'new', serial_no: '', region: '', room: '',
      cabinet: '', u_start: null, u_height: 1, u_range_text: '', mgmt_ip: '', chassis_ready: true, on_canvas: true,
      canvas_x: 100, canvas_y: 100, canvas_color: '', remark: '', total_ports: 1, used_ports: 0, cards_summary: '',
      chassis_cards: [], lpu_slots: [], u_conflict: false, u_conflict_detail: '', tags: [], created_at: '', updated_at: ''
    },
    {
      id: 'dev_2', hostname: 'SW-2', template_id: 'tpl_1', vendor: 'Huawei', category: 'Switch', form_factor: 'fixed',
      model: 'S5735-Allowed', role: '交换机', tier: '接入', status: 'new', serial_no: '', region: '', room: '',
      cabinet: '', u_start: null, u_height: 1, u_range_text: '', mgmt_ip: '', chassis_ready: true, on_canvas: true,
      canvas_x: 300, canvas_y: 100, canvas_color: '', remark: '', total_ports: 1, used_ports: 0, cards_summary: '',
      chassis_cards: [], lpu_slots: [], u_conflict: false, u_conflict_detail: '', tags: [], created_at: '', updated_at: ''
    }
  ]
  store.reloadProjectAll = vi.fn().mockResolvedValue(undefined)
  store.refreshCurrentProjectMeta = vi.fn().mockResolvedValue(undefined)
}

describe('Project catalog scope (device models & optic modules)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('ProjectSettingsView catalog tab saves explicit allowed_template_ids and allowed_optic_models', async () => {
    const store = useWorkspaceStore()
    seedStore(store)
    await store.navigateToView('settings', { settingsTab: 'catalog' })

    const wrapper = mount(wrapWithProviders(ProjectSettingsView))
    await flushPromises()

    expect(wrapper.text()).toContain('1. 本项目允许使用的设备型号')
    expect(wrapper.text()).toContain('2. 本项目允许使用的光模块类型')
    expect(wrapper.text()).toContain('S5735-Allowed')
    expect(wrapper.text()).toContain('10G-SFP+-SR (多模)')

    // Click "清空" on devices section then save to verify payload is emitted only after touching
    const clearBtns = wrapper.findAll('button').filter((b) => b.text().trim() === '清空')
    expect(clearBtns.length).toBeGreaterThanOrEqual(2)
    await clearBtns[0]!.trigger('click')
    await flushPromises()

    const saveBtn = wrapper.findAll('button').find((b) => b.text().trim() === '保存本项目配置')
    expect(saveBtn).toBeDefined()
    await saveBtn!.trigger('click')
    await flushPromises()

    expect(api.updateProjectSettings).toHaveBeenCalledWith(
      'proj_1',
      expect.objectContaining({
        allowed_template_ids: []
      })
    )
    wrapper.unmount()
  })

  it('TopologyStudioView palette shows only allowed templates when restricted', async () => {
    const store = useWorkspaceStore()
    seedStore(store)
    store.projectSettings = {
      ...store.projectSettings,
      template_scope_restricted: true,
      allowed_template_ids: ['tpl_1']
    }

    const wrapper = mount(wrapWithProviders(TopologyStudioView, { active: false }))
    await flushPromises()

    expect(wrapper.text()).toContain('项目已限定 1 款机型')
    expect(wrapper.text()).toContain('S5735-Allowed')
    expect(wrapper.text()).not.toContain('S6730-Blocked')
    wrapper.unmount()
  })

  it('LinkCreatorModal restricts optics & fiber when optic_scope_restricted=true, but keeps cables free', async () => {
    const store = useWorkspaceStore()
    seedStore(store)
    store.projectSettings = {
      ...store.projectSettings,
      optic_scope_restricted: true,
      allowed_optic_models: ['10G-SFP+-SR (多模)']
    }

    const wrapper = mount(
      wrapWithProviders(LinkCreatorModal, {
        modelValue: true,
        initialSrcDeviceId: 'dev_1',
        initialDstDeviceId: 'dev_2',
        initialSrcInterfaceId: 'if_1',
        initialDstInterfaceId: 'if_1'
      }),
      { attachTo: document.body }
    )
    await flushPromises()

    const selects = wrapper.findAllComponents(NSelect)
    const srcOpticSelect = selects.find((s) =>
      ((s.props('options') as any[]) || []).some((o) => String(o.value).includes('10G-SFP+'))
    )
    expect(srcOpticSelect).toBeDefined()
    const opticVals = (srcOpticSelect!.props('options') as any[]).map((o) => o.value)
    expect(opticVals).toContain('10G-SFP+-SR (多模)')
    expect(opticVals).not.toContain('10G-SFP+-LR (单模10km)')
    expect(srcOpticSelect!.props('tag')).toBe(false)

    const fiberSelect = selects.find((s) =>
      ((s.props('options') as any[]) || []).some((o) => String(o.value).includes('LC-LC'))
    )
    expect(fiberSelect).toBeDefined()
    const fiberVals = (fiberSelect!.props('options') as any[]).map((o) => o.value)
    expect(fiberVals).toContain('LC-LC OM3多模双芯光纤')
    expect(fiberVals).not.toContain('LC-LC OS2单模双芯光纤')
    expect(fiberSelect!.props('tag')).toBe(false)

    // Switch part category to DAC cable (index 1) -> cable remains unrestricted with tag=true
    const partSelect = selects.find((s) =>
      ((s.props('options') as any[]) || []).some((o) => String(o.label).includes('DAC'))
    )
    expect(partSelect).toBeDefined()
    partSelect!.vm.$emit('update:value', 1)
    await flushPromises()

    const dacSelect = wrapper.findAllComponents(NSelect).find((s) =>
      ((s.props('options') as any[]) || []).some((o) => String(o.value).includes('DAC'))
    )
    expect(dacSelect).toBeDefined()
    expect(dacSelect!.props('tag')).toBe(true)
    wrapper.unmount()
  })
})
