import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import DeviceInspectorPanel from '@/components/common/DeviceInspectorPanel.vue'
import HealthIssueSidePanel from '@/components/common/HealthIssueSidePanel.vue'
import LinkMatrixView from '@/views/workspace/LinkMatrixView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { HealthCheckIssue, ProjectDevice } from '@/types/models'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn(),
    updateDevice: vi.fn().mockResolvedValue({}),
    deleteDevice: vi.fn(),
    deleteLink: vi.fn(),
    restoreRecycleBinItem: vi.fn(),
    configureChassisCards: vi.fn(),
    listDeviceInterfaces: vi.fn().mockResolvedValue([]),
    listProjectInterfaces: vi.fn().mockResolvedValue({
      items: [
        {
          id: 'if_1',
          device_id: 'dev_1',
          hostname: 'SW-CORE-01',
          device_model: 'CE6881',
          device_role: 'core',
          region: '北京区',
          room: 'DC-A',
          cabinet: 'C01',
          slot_no: '',
          interface_spec_code: 'OPTIC_SFP28_25G',
          port_name: '25GE1/0/1',
          port_index: 1,
          connector: 'SFP28',
          port_rate: '25G',
          supported_rates: ['25G', '10G'],
          port_role: 'service',
          occupied_link_id: null,
          peer_summary: '',
          peer_device_id: '',
          link_usage: '',
          fiber_type: '',
          cable_length: null
        }
      ],
      total: 15000,
      free_count: 12400,
      page: 1,
      page_size: 50,
      available_rates: ['25G', '100G'],
      available_connectors: ['SFP28', 'QSFP28']
    }),
    switchInterfaceRate: vi.fn(),
    patchPositions: vi.fn(),
    runHealthCheck: vi.fn()
  }
}))

function wrapWithProviders(comp: any, propsFn: () => Record<string, any> = () => ({}), slotsFn?: () => any) {
  return defineComponent({
    render() {
      return h(NMessageProvider, null, {
        default: () =>
          h(NDialogProvider, null, {
            default: () =>
              h(NNotificationProvider, null, {
                default: () => h(comp, propsFn(), slotsFn ? slotsFn() : undefined)
              })
          })
      })
    }
  })
}

function makeDevice(id: string, hostname: string): ProjectDevice {
  return {
    id,
    hostname,
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6881',
    role: '核心交换机',
    tier: '核心',
    status: 'new',
    serial_no: '',
    region: '北京区',
    room: 'DC-A',
    cabinet: 'C01',
    u_start: 10,
    u_height: 1,
    u_range_text: 'U10',
    power_w: 250,
    weight_kg: 8,
    mgmt_ip: '10.0.0.10',
    chassis_ready: true,
    on_canvas: true,
    canvas_x: 100,
    canvas_y: 200,
    canvas_color: '',
    remark: '',
    total_ports: 48,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '2026-01-01 00:00:00',
    updated_at: '2026-01-01 00:00:00'
  }
}

const sampleIssues: HealthCheckIssue[] = [
  { rule_id: 'R-01', rule_name: 'U位冲突', severity: 'error', object_type: 'rack', object_id: 'rk_1', object_name: 'DC-A/C01', message: 'U位重叠', fix_action: 'open_racks', fix_label: '调整U位' },
  { rule_id: 'R-04', rule_name: '框式未配卡', severity: 'warning', object_type: 'device', object_id: 'dev_1', object_name: 'SW-CORE-01', message: '待配板卡', fix_action: 'config_chassis', fix_label: '配置板卡' },
  { rule_id: 'R-05', rule_name: '缺少位置', severity: 'warning', object_type: 'device', object_id: 'dev_1', object_name: 'SW-CORE-01', message: '未填机柜', fix_action: 'edit_device', fix_label: '完善台账' },
  { rule_id: 'R-18', rule_name: '缺少空间初始化', severity: 'info', object_type: 'project', object_id: 'proj_1', object_name: '默认工程', message: '未完成向导', fix_action: 'project_settings', fix_label: '空间设置' },
  { rule_id: 'R-15', rule_name: '未入拓扑图', severity: 'info', object_type: 'device', object_id: 'dev_2', object_name: 'SW-ACC-01', message: '未入图', fix_action: 'place_canvas', fix_label: '放入画布' },
  { rule_id: 'R-08', rule_name: '缺少线缆长度', severity: 'warning', object_type: 'link', object_id: 'lnk_1', object_name: 'L1', message: '缺长度', fix_action: 'filter_missing_length', fix_label: '查看缺线长' },
  { rule_id: 'R-14', rule_name: '单上联单点风险', severity: 'warning', object_type: 'device', object_id: 'dev_2', object_name: 'SW-ACC-01', message: '仅有1条上联', fix_action: 'edit_link', fix_label: '补充冗余链路' },
  { rule_id: 'R-06', rule_name: '光模块不兼容', severity: 'error', object_type: 'link', object_id: 'lnk_1', object_name: 'L1', message: '模块速率冲突', fix_action: 'edit_link', fix_label: '修正连线' },
  { rule_id: 'R-20', rule_name: '带外管理缺失', severity: 'info', object_type: 'device', object_id: 'dev_1', object_name: 'SW-CORE-01', message: '未接入带外', fix_action: 'manual', fix_label: '' }
]

describe('M2 Right Single Dock Slot & Health Cursor Flow', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'M2 Test Project',
      project_code: 'PRJ-M2',
      customer: '',
      author: '',
      version: 'v1.4',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      db_filename: 'proj_1.ltopo',
      created_at: '',
      updated_at: ''
    }
    store.devices = [makeDevice('dev_1', 'SW-CORE-01'), makeDevice('dev_2', 'SW-ACC-01')]
    store.healthReport = {
      error_count: 2,
      warning_count: 4,
      info_count: 3,
      passed: false,
      disabled_rules: [],
      issues: sampleIssues
    }
  })

  it('enforces strict mutual exclusion between healthPanelOpen and inspectorVisible with leave-guard check', async () => {
    const store = useWorkspaceStore()

    await store.openHealthPanel()
    expect(store.healthPanelOpen).toBe(true)
    expect(store.inspectorVisible).toBe(false)

    // Entering cursor edit closes healthPanelOpen and activates cursor
    store.setHealthCursor(sampleIssues, 2)
    await store.openInspector('dev_1', 'info', { fromHealthCursor: true })
    expect(store.healthPanelOpen).toBe(false)
    expect(store.inspectorVisible).toBe(true)
    expect(store.healthCursorActive).toBe(true)
    expect(store.currentHealthCursorIssue?.rule_id).toBe('R-05')

    // Leave guard blocks returning to health list if user cancels
    let guardAnswer = false
    store.registerInspectorLeaveGuard(async () => guardAnswer)
    const blocked = await store.returnToHealthList()
    expect(blocked).toBe(false)
    expect(store.inspectorVisible).toBe(true)
    expect(store.healthPanelOpen).toBe(false)

    // Allowing guard restores health panel and clears cursor
    guardAnswer = true
    const allowed = await store.returnToHealthList()
    expect(allowed).toBe(true)
    expect(store.inspectorVisible).toBe(false)
    expect(store.healthCursorActive).toBe(false)
    expect(store.healthPanelOpen).toBe(true)
  })

  it('mounts DeviceInspectorPanel docked at 400px with #top-banner during cursor mode (902px left clearance at 1366px)', async () => {
    const store = useWorkspaceStore()
    store.activeView = 'devices'
    store.setHealthCursor(sampleIssues, 2)
    await store.openInspector('dev_1', 'info', { fromHealthCursor: true })

    const wrapper = mount(
      wrapWithProviders(
        DeviceInspectorPanel,
        () => ({
          mode: store.healthCursorActive ? 'docked' : 'overlay',
          widthOverride: store.healthCursorActive ? 400 : undefined
        }),
        () => ({
          'top-banner': () => h('div', { class: 'health-cursor-banner' }, '问题 3/9 R-05')
        })
      )
    )
    await flushPromises()

    const panel = wrapper.find('.inspector-panel')
    expect(panel.exists()).toBe(true)
    expect(panel.classes()).toContain('is-docked')
    expect(panel.classes()).not.toContain('is-overlay')
    expect((panel.element as HTMLElement).style.width).toBe('400px')
    expect(wrapper.find('.health-cursor-banner').text()).toContain('问题 3/9')

    // Horizontal budget assertion at 1366px viewport: stage = 1366 - 64 = 1302px; left table = 1302 - 400 = 902px
    const unobstructedWidth = 1366 - 64 - parseInt((panel.element as HTMLElement).style.width, 10)
    expect(unobstructedWidth).toBe(902)
  })

  it('renders HealthIssueSidePanel (360px) with all 8 fix_action labels (manual -> 定位查看) and emits fix-issue', async () => {
    const store = useWorkspaceStore()
    await store.openHealthPanel()

    const fixedEvents: any[] = []
    const Comp = defineComponent({
      render() {
        return h(NMessageProvider, null, {
          default: () =>
            h(HealthIssueSidePanel, {
              onFixIssue: (issue: HealthCheckIssue, list: HealthCheckIssue[], index: number) => {
                fixedEvents.push({ rule_id: issue.rule_id, action: issue.fix_action, len: list.length, index })
              }
            })
        })
      }
    })
    const wrapper = mount(Comp)
    await flushPromises()

    const cards = wrapper.findAll('.issue-card')
    expect(cards.length).toBe(sampleIssues.length)
    // Verify R-20 (manual with empty fix_label) renders '定位查看'
    const lastCardText = cards[cards.length - 1].text()
    expect(lastCardText).toContain('R-20')
    expect(lastCardText).toContain('定位查看')
    const r08Card = cards.find((card) => card.text().includes('R-08'))
    expect(r08Card?.text()).toContain('查看缺线长')

    // Click primary action on R-14 (index 6)
    const r14Buttons = cards[6].findAll('button')
    await r14Buttons[1].trigger('click')
    expect(fixedEvents[0]).toEqual({ rule_id: 'R-14', action: 'edit_link', len: sampleIssues.length, index: 6 })
  })

  it('falls back to 查看缺线长 for filter_missing_length when the backend omits fix_label', async () => {
    const store = useWorkspaceStore()
    store.healthReport = {
      ...store.healthReport!,
      issues: [
        { rule_id: 'R-05', rule_name: '缺少线缆长度', severity: 'warning', object_type: 'link', object_id: 'lnk_1', object_name: 'L1', message: '缺长度', fix_action: 'filter_missing_length', fix_label: '' }
      ]
    }
    await store.openHealthPanel()

    const wrapper = mount(wrapWithProviders(HealthIssueSidePanel))
    await flushPromises()

    const card = wrapper.find('.issue-card')
    expect(card.exists()).toBe(true)
    expect(card.text()).toContain('查看缺线长')
  })

  it('consumes pendingIntent in LinkMatrixView to open server-paginated ports tab and fetch /interfaces', async () => {
    const store = useWorkspaceStore()
    await store.navigateToView('links', { linkSubTab: 'ports', deviceFilterId: 'dev_1' })

    const wrapper = mount(wrapWithProviders(LinkMatrixView))
    await flushPromises()

    expect(api.listProjectInterfaces).toHaveBeenCalledWith(
      'proj_1',
      expect.objectContaining({ device_id: 'dev_1', page: 1, page_size: 50 }),
      expect.any(AbortSignal)
    )
    expect(wrapper.text()).toContain('15000')
    expect(wrapper.text()).toContain('25GE1/0/1')
  })
})
