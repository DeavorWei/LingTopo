import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import DeviceInspectorPanel from '@/components/common/DeviceInspectorPanel.vue'
import DevicePortPanelModal from '@/components/common/DevicePortPanelModal.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import {
  computeDirtyFields,
  extractInspectorSnapshot,
  reconcileRemoteDeviceUpdate
} from '@/utils/device_inspector_diff'
import { api } from '@/api/client'
import type { ProjectDevice } from '@/types/models'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn(),
    updateDevice: vi.fn(),
    deleteDevice: vi.fn(),
    restoreRecycleBinItem: vi.fn(),
    configureChassisCards: vi.fn(),
    listDeviceInterfaces: vi.fn().mockResolvedValue([]),
    switchInterfaceRate: vi.fn(),
    patchPositions: vi.fn()
  }
}))

function makeDevice(overrides: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id: 'dev_1',
    hostname: 'SW-CORE-01',
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6881',
    role: '核心交换机',
    tier: '核心',
    status: 'new',
    serial_no: 'SN1001',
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
    canvas_x: 100,
    canvas_y: 200,
    canvas_color: '',
    remark: 'core note',
    total_ports: 48,
    used_ports: 2,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '2026-01-01 00:00:00',
    updated_at: '2026-01-01 00:00:00',
    ...overrides
  }
}

describe('15-field 3-way diff logic (device_inspector_diff)', () => {
  it('ignores updated_at, canvas_x, canvas_y, on_canvas, used_ports when local draft is dirty', () => {
    const dev1 = makeDevice()
    const base = extractInspectorSnapshot(dev1)
    const draft = { ...base, hostname: 'SW-CORE-01-RENAMED' }

    expect(computeDirtyFields(base, draft)).toEqual(['hostname'])

    // Simulate dragging canvas node -> updates canvas_x, canvas_y, on_canvas, used_ports, updated_at
    const remoteAfterDrag = makeDevice({
      canvas_x: 520,
      canvas_y: 680,
      on_canvas: true,
      used_ports: 6,
      updated_at: '2026-12-05 12:00:01'
    })

    const res = reconcileRemoteDeviceUpdate(base, draft, remoteAfterDrag)
    expect(res.conflictFields).toEqual([])
    expect(res.silentUpdatedFields).toEqual([])
    expect(res.nextDraft.hostname).toBe('SW-CORE-01-RENAMED')
  })

  it('silently updates untouched fields while reporting concurrent conflict on same edited field', () => {
    const dev1 = makeDevice()
    const base = extractInspectorSnapshot(dev1)
    const draft = { ...base, mgmt_ip: '10.0.0.99' } // user edited mgmt_ip

    // Remote edited canvas_color (untouched locally -> silent update) AND mgmt_ip (concurrent edit -> conflict)
    const remote = makeDevice({
      canvas_color: '#1d4ed8',
      mgmt_ip: '10.0.0.88',
      updated_at: '2026-12-05 12:00:02'
    })

    const res = reconcileRemoteDeviceUpdate(base, draft, remote)
    expect(res.silentUpdatedFields).toEqual(['canvas_color'])
    expect(res.nextDraft.canvas_color).toBe('#1d4ed8')
    expect(res.conflictFields).toEqual(['mgmt_ip'])
    expect(res.nextDraft.mgmt_ip).toBe('10.0.0.99')
    expect(res.nextBase.mgmt_ip).toBe('10.0.0.88')
  })
})

describe('DeviceInspectorPanel.vue integration', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  function mountInspectorWithProviders() {
    const Wrapper = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () =>
              h(NDialogProvider, null, {
                default: () =>
                  h(NNotificationProvider, null, {
                    default: () => h(DeviceInspectorPanel, { mode: 'docked' })
                  })
              })
          })
      }
    })
    return mount(Wrapper)
  }

  it('shows conflict banner only on real concurrent business-field edits and guards dirty device switches', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'Test Project',
      db_filename: 'test.ltopo',
      project_code: 'P001',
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
    const devA = makeDevice({ id: 'dev_a', hostname: 'DEV-A' })
    const devB = makeDevice({ id: 'dev_b', hostname: 'DEV-B' })
    store.devices = [devA, devB]
    await store.openInspector('dev_a', 'info')

    const wrapper = mountInspectorWithProviders()
    await flushPromises()

    expect(wrapper.find('.insp-title-host').text()).toBe('DEV-A')

    // Edit hostname input locally
    const hostnameInput = wrapper.find('input[placeholder="唯一主机名"]')
    await hostnameInput.setValue('DEV-A-EDITED')
    await flushPromises()
    expect(wrapper.text()).toContain('未保存')

    // WS drag update changes canvas_x & updated_at -> ZERO conflict banner!
    store.devices = [
      makeDevice({ id: 'dev_a', hostname: 'DEV-A', canvas_x: 420, updated_at: '2026-12-05 12:05:00' }),
      devB
    ]
    await flushPromises()
    expect(wrapper.find('.conflict-banner').exists()).toBe(false)

    // Real concurrent update on hostname from remote -> shows conflict banner
    store.devices = [
      makeDevice({ id: 'dev_a', hostname: 'DEV-A-REMOTE', updated_at: '2026-12-05 12:05:05' }),
      devB
    ]
    await flushPromises()
    expect(wrapper.find('.conflict-banner').exists()).toBe(true)
    expect(wrapper.find('.conflict-banner').text()).toContain('设备名称')

    // Clicking "采用远端最新" resolves conflict and clears dirty state
    const adoptBtn = wrapper.findAll('button').find((b) => b.text().includes('采用远端最新'))
    expect(adoptBtn).toBeDefined()
    await adoptBtn!.trigger('click')
    await flushPromises()
    expect(wrapper.find('.conflict-banner').exists()).toBe(false)

    // Make draft dirty again and verify leave guard prompts 3 choices & blocks switching until chosen
    await wrapper.find('input[placeholder="唯一主机名"]').setValue('DEV-A-DIRTY-AGAIN')
    await flushPromises()
    const switchPromise = store.openInspector('dev_b', 'info')
    await flushPromises()

    // Teleport modal renders into document.body; verify modal buttons exist and click "放弃修改"
    const discardBtn = Array.from(document.body.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('放弃修改')
    )
    expect(discardBtn).toBeDefined()
    discardBtn!.click()
    await flushPromises()

    const switched = await switchPromise
    expect(switched).toBe(true)
    expect(store.inspectorDeviceId).toBe('dev_b')
    expect(api.updateDevice).not.toHaveBeenCalled()

    wrapper.unmount()
  })

  it('renames tab to 设备详细信息, removes ports tab, and opens centered port modal with only grey/blue port classes', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'Test Project',
      db_filename: 'test.ltopo',
      project_code: 'P001',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 4,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const devA = makeDevice({ id: 'dev_a', hostname: 'DEV-A', used_ports: 4, total_ports: 6 })
    store.devices = [devA]
    store.links = [
      { id: 'lnk_normal', src_device_id: 'dev_a', src_hostname: 'DEV-A', src_interface_id: 'p2', src_port_name: 'GE0/0/2', dst_device_id: 'dev_b', dst_hostname: 'DEV-B', dst_interface_id: 'pb2', dst_port_name: 'GE0/0/2', link_usage: 'normal', fiber_type: 'Cat6', speed: '1G', logic_group: '', remark: '', tags: [], length_m: 3, src_optic_model: '', dst_optic_model: '', is_cross_room: false, is_cross_cabinet: false, media_warning: '', created_at: '', updated_at: '' },
      { id: 'lnk_peer', src_device_id: 'dev_a', src_hostname: 'DEV-A', src_interface_id: 'p3', src_port_name: 'GE0/0/3', dst_device_id: 'dev_b', dst_hostname: 'DEV-B', dst_interface_id: 'pb3', dst_port_name: 'GE0/0/3', link_usage: 'peer-link', fiber_type: 'OM3', speed: '10G', logic_group: '', remark: '', tags: [], length_m: 3, src_optic_model: '', dst_optic_model: '', is_cross_room: false, is_cross_cabinet: false, media_warning: '', created_at: '', updated_at: '' },
      { id: 'lnk_dad', src_device_id: 'dev_a', src_hostname: 'DEV-A', src_interface_id: 'p4', src_port_name: 'GE0/0/4', dst_device_id: 'dev_b', dst_hostname: 'DEV-B', dst_interface_id: 'pb4', dst_port_name: 'GE0/0/4', link_usage: 'dad', fiber_type: 'OM3', speed: '10G', logic_group: '', remark: '', tags: [], length_m: 3, src_optic_model: '', dst_optic_model: '', is_cross_room: false, is_cross_cabinet: false, media_warning: '', created_at: '', updated_at: '' },
      { id: 'lnk_mgmt', src_device_id: 'dev_a', src_hostname: 'DEV-A', src_interface_id: 'p5', src_port_name: 'MEth0/0/1', dst_device_id: 'dev_b', dst_hostname: 'DEV-B', dst_interface_id: 'pb5', dst_port_name: 'GE0/0/5', link_usage: 'mgmt', fiber_type: 'Cat6', speed: '1G', logic_group: '', remark: '', tags: [], length_m: 3, src_optic_model: '', dst_optic_model: '', is_cross_room: false, is_cross_cabinet: false, media_warning: '', created_at: '', updated_at: '' }
    ] as any
    vi.mocked(api.listDeviceInterfaces).mockResolvedValueOnce([
      { id: 'p1', device_id: 'dev_a', slot_no: '', interface_spec_code: 'GE', port_name: 'GE0/0/1', port_index: 1, connector: 'RJ45', port_rate: '1G', supported_rates: ['1G'], port_role: '', occupied_link_id: null, peer_summary: '' },
      { id: 'p2', device_id: 'dev_a', slot_no: '', interface_spec_code: 'GE', port_name: 'GE0/0/2', port_index: 2, connector: 'RJ45', port_rate: '1G', supported_rates: ['1G'], port_role: '', occupied_link_id: 'lnk_normal', peer_summary: 'DEV-B:GE0/0/2' },
      { id: 'p3', device_id: 'dev_a', slot_no: '', interface_spec_code: 'GE', port_name: 'GE0/0/3', port_index: 3, connector: 'SFP+', port_rate: '10G', supported_rates: ['10G'], port_role: '', occupied_link_id: 'lnk_peer', peer_summary: 'DEV-B:GE0/0/3' },
      { id: 'p4', device_id: 'dev_a', slot_no: '', interface_spec_code: 'GE', port_name: 'GE0/0/4', port_index: 4, connector: 'SFP+', port_rate: '10G', supported_rates: ['10G'], port_role: '', occupied_link_id: 'lnk_dad', peer_summary: 'DEV-B:GE0/0/4' },
      { id: 'p5', device_id: 'dev_a', slot_no: '', interface_spec_code: 'GE', port_name: 'MEth0/0/1', port_index: 5, connector: 'RJ45', port_rate: '1G', supported_rates: ['1G'], port_role: '', occupied_link_id: 'lnk_mgmt', peer_summary: 'DEV-B:GE0/0/5' }
    ])

    await store.openInspector('dev_a', 'info')

    const Host = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () =>
              h(NDialogProvider, null, {
                default: () =>
                  h(NNotificationProvider, null, {
                    default: () => [
                      h(DeviceInspectorPanel, { mode: 'docked' }),
                      h(DevicePortPanelModal)
                    ]
                  })
              })
          })
      }
    })
    const wrapper = mount(Host, { attachTo: document.body })
    await flushPromises()

    const tabTexts = wrapper.findAll('.n-tabs-tab__label').map((el) => el.text().trim())
    expect(tabTexts).toEqual(['设备详细信息', '二三层配置'])
    expect(wrapper.text()).not.toContain('属性与位置')

    const portPanelBtn = wrapper.find('.insp-port-panel-btn')
    expect(portPanelBtn.exists()).toBe(true)
    expect(portPanelBtn.text()).toContain('端口面板')
    await portPanelBtn.trigger('click')
    await flushPromises()

    expect(store.portPanelVisible).toBe(true)
    expect(store.portPanelDeviceId).toBe('dev_a')
    expect(store.inspectorVisible).toBe(true)

    // By default, mgmt/console port (MEth0/0/1) is hidden -> 4 business ports shown in one single horizontal row
    let cells = Array.from(document.body.querySelectorAll('.device-port-panel-modal .port-cell'))
    expect(cells.length).toBe(4)
    expect(cells[0].classList.contains('st-free')).toBe(true)
    for (const occupiedCell of cells.slice(1)) {
      expect(occupiedCell.classList.contains('st-occupied')).toBe(true)
      expect(occupiedCell.classList.contains('st-peer')).toBe(false)
      expect(occupiedCell.classList.contains('st-dad')).toBe(false)
      expect(occupiedCell.classList.contains('st-stack')).toBe(false)
      expect(occupiedCell.classList.contains('st-mgmt')).toBe(false)
    }

    // Toggling "显示管理/Console口" reveals the 5th port at the rightmost section, also strictly blue when occupied
    const oobToggle = document.body.querySelector('.device-port-panel-modal .ppm-oob-toggle') as HTMLElement | null
    expect(oobToggle).not.toBeNull()
    oobToggle!.click()
    await flushPromises()
    cells = Array.from(document.body.querySelectorAll('.device-port-panel-modal .port-cell'))
    expect(cells.length).toBe(5)
    expect(cells[4].classList.contains('st-occupied')).toBe(true)
    expect(cells[4].classList.contains('st-mgmt')).toBe(false)

    store.closePortPanel()
    await flushPromises()
    wrapper.unmount()
  })

  it('auto-collapses on outside click when unpinned, stays open when pinned, and still switches or manually closes', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'Test Project',
      db_filename: 'test.ltopo',
      project_code: 'P001',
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
    store.devices = [
      makeDevice({ id: 'dev_a', hostname: 'DEV-A' }),
      makeDevice({ id: 'dev_b', hostname: 'DEV-B' })
    ]
    await store.openInspector('dev_a', 'info')

    const wrapper = mount(
      defineComponent({
        setup() {
          return () =>
            h(NMessageProvider, null, {
              default: () =>
                h(NDialogProvider, null, {
                  default: () =>
                    h(NNotificationProvider, null, {
                      default: () => h(DeviceInspectorPanel, { mode: 'overlay' })
                    })
                })
            })
        }
      }),
      { attachTo: document.body }
    )
    await flushPromises()
    expect(store.inspectorVisible).toBe(true)
    expect(store.inspectorPinned).toBe(false)

    // Clicking inside the panel keeps it open
    await wrapper.find('.insp-summary-card').trigger('click')
    await flushPromises()
    expect(store.inspectorVisible).toBe(true)

    // Clicking outside auto-collapses when unpinned
    const outsideEl = document.createElement('div')
    document.body.appendChild(outsideEl)
    outsideEl.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flushPromises()
    expect(store.inspectorVisible).toBe(false)

    // Reopen and click pin button -> outside click no longer collapses
    await store.openInspector('dev_a', 'info')
    await flushPromises()
    const pinBtn = wrapper.find('.insp-pin-btn')
    expect(pinBtn.exists()).toBe(true)
    await pinBtn.trigger('click')
    await flushPromises()
    expect(store.inspectorPinned).toBe(true)

    outsideEl.dispatchEvent(new MouseEvent('click', { bubbles: true }))
    await flushPromises()
    expect(store.inspectorVisible).toBe(true)

    // Switching to another device while pinned updates the panel and stays pinned
    await store.openInspector('dev_b', 'info')
    await flushPromises()
    expect(store.inspectorVisible).toBe(true)
    expect(store.inspectorDeviceId).toBe('dev_b')
    expect(store.inspectorPinned).toBe(true)

    // Manual close button still closes even when pinned
    const closeBtn = wrapper.find('button[title="关闭面板 (Esc)"]')
    await closeBtn.trigger('click')
    await flushPromises()
    expect(store.inspectorVisible).toBe(false)

    outsideEl.remove()
    wrapper.unmount()
  })
})
