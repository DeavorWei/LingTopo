import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import RackStudioView from '@/views/workspace/RackStudioView.vue'
import BomCenterView from '@/views/workspace/BomCenterView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectCabinet, ProjectDevice } from '@/types/models'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn(),
    createRack: vi.fn().mockResolvedValue({
      id: 'cab_new',
      region: '默认区域',
      room: 'DC-A',
      cabinet: 'A09',
      total_u: 42,
      sort_order: 0,
      remark: '',
      used_u: 0,
      device_count: 0,
      has_conflict: false,
      conflicts: [],
      devices: []
    }),
    updateRack: vi.fn().mockResolvedValue({ updated: true }),
    deleteRack: vi.fn().mockResolvedValue({ deleted: true, evicted_devices: 0, cabinet_label: 'DC-A / E01' }),
    batchUpdateRackU: vi.fn(),
    moveDeviceRackSlot: vi.fn().mockResolvedValue({}),
    batchUpdateDevices: vi.fn().mockResolvedValue({ updated_count: 1 }),
    exportTableXLSX: vi.fn().mockResolvedValue(undefined),
    exportRackElevationSVG: vi.fn().mockResolvedValue(undefined),
    exportRackElevationPDF: vi.fn().mockResolvedValue(undefined)
  }
}))

function wrapWithProviders(comp: any) {
  return defineComponent({
    render() {
      return h(NMessageProvider, null, {
        default: () =>
          h(NDialogProvider, null, {
            default: () =>
              h(NNotificationProvider, null, {
                default: () => h(comp)
              })
          })
      })
    }
  })
}

function makeDevice(overrides: Partial<ProjectDevice>): ProjectDevice {
  return {
    id: 'dev_1',
    hostname: 'SW-01',
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6881',
    role: '接入交换机',
    tier: '接入',
    status: 'new',
    serial_no: '',
    region: '默认区域',
    room: 'DC-A',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    power_w: 150,
    weight_kg: 6,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: false,
    canvas_x: 0,
    canvas_y: 0,
    canvas_color: '',
    remark: '',
    total_ports: 24,
    used_ports: 0,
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

function makeCabinet(overrides: Partial<ProjectCabinet>): ProjectCabinet {
  return {
    id: 'cab_1',
    region: '默认区域',
    room: 'DC-A',
    cabinet: 'A01',
    total_u: 42,
    sort_order: 0,
    remark: '',
    max_power_w: 5000,
    max_weight_kg: 800,
    total_power_w: 0,
    total_weight_kg: 0,
    used_u: 0,
    device_count: 0,
    has_conflict: false,
    conflicts: [],
    devices: [],
    ...overrides
  }
}

describe('M3 RackStudioView & BomCenterView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'M3 Test',
      db_filename: 'proj_1.ltopo',
      project_code: 'P-M3',
      customer: '',
      author: '',
      version: 'v2.0',
      description: '',
      device_count: 2,
      link_count: 1,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.reloadProjectAll = vi.fn().mockResolvedValue(undefined)
  })

  it('renders unmounted pool, space tree, deletes empty cabinet cleanly, and consumes rackRoom/highlight intent', async () => {
    const store = useWorkspaceStore()
    store.devices = [
      makeDevice({ id: 'd_mounted', hostname: 'CORE-01', cabinet: 'A01', u_start: 10, u_height: 2 }),
      makeDevice({ id: 'd_pool', hostname: 'TOR-POOL-01', cabinet: '', u_start: null })
    ]
    store.racks = [
      makeCabinet({
        id: 'cab_full',
        cabinet: 'A01',
        used_u: 2,
        device_count: 1,
        devices: [
          {
            device_id: 'd_mounted',
            hostname: 'CORE-01',
            model: 'CE12804',
            category: 'Switch',
            form_factor: 'chassis',
            role: '核心',
            u_start: 10,
            u_end: 11,
            u_height: 2,
            mgmt_ip: '',
            has_conflict: false
          }
        ]
      }),
      makeCabinet({ id: 'cab_empty', room: 'DC-B', cabinet: 'E01', device_count: 0 })
    ]

    await store.navigateToView('racks', { rackRoom: 'DC-B', highlightCabinetId: 'cab_empty' })

    const wrapper = mount(wrapWithProviders(RackStudioView))
    await flushPromises()

    expect(wrapper.text()).toContain('TOR-POOL-01')
    expect(wrapper.find('.rack-column.highlighted').exists()).toBe(true)

    // Delete empty cabinet calls DELETE /racks/cab_empty?evict_devices=false directly
    const delBtn = wrapper
      .findAll('.rack-column.highlighted .cab-head-btns button')
      .find((b) => b.text() === '删除')
    expect(delBtn).toBeDefined()
    await delBtn!.trigger('click')
    await flushPromises()

    expect(api.deleteRack).toHaveBeenCalledWith('proj_1', 'cab_empty', false)
  })

  it('renders online Sheet 7 procurement summary (devices, linecards, accessories), exports procurement, and jumps to missing lengths', async () => {
    const store = useWorkspaceStore()
    store.activeView = 'bom'
    store.bom = {
      optics_totals: [],
      optics_by_device: [],
      cable_purchase: [],
      cross_room_routes: [],
      cross_cabinet_routes: [],
      device_purchase: [
        {
          vendor: 'Huawei',
          category: 'Switch',
          form_factor: 'fixed',
          model: 'CE6881-48S6CQ',
          u_height: 1,
          total_count: 6,
          new_count: 4,
          reused_count: 2,
          relocated_count: 0,
          retired_count: 0,
          rooms_summary: 'DC-A、DC-B'
        }
      ],
      accessory_purchase: [
        {
          vendor: 'Custom',
          category: 'Accessory',
          form_factor: 'fixed',
          model: 'PDU-1U',
          u_height: 1,
          total_count: 2,
          new_count: 2,
          reused_count: 0,
          relocated_count: 0,
          retired_count: 0,
          rooms_summary: 'DC-A'
        }
      ],
      linecard_purchase: [
        {
          card_model: 'CE-L48XS-ED',
          total_count: 4,
          new_count: 4,
          old_count: 0,
          retired_count: 0,
          placements_summary: 'CORE-01(Slot1)'
        }
      ],
      total_devices_count: 6,
      total_linecards_count: 4,
      total_optics_count: 12,
      total_cables_count: 18,
      missing_length_count: 3,
      media_warning_count: 0
    }

    const wrapper = mount(wrapWithProviders(BomCenterView))
    await flushPromises()

    const txt = wrapper.text()
    expect(txt).toContain('CE6881-48S6CQ')
    expect(txt).toContain('CE-L48XS-ED')
    expect(txt).toContain('PDU-1U')
    expect(txt).toContain('6 台 / 4 块')

    const exportBtn = wrapper.findAll('button').find((b) => b.text().includes('导出当前表'))
    expect(exportBtn).toBeDefined()
    await exportBtn!.trigger('click')
    expect(api.exportTableXLSX).toHaveBeenCalledWith('proj_1', 'procurement', {})

    const missingBtn = wrapper.findAll('button').find((b) => b.text().includes('补齐缺线长'))
    expect(missingBtn).toBeDefined()
    await missingBtn!.trigger('click')
    await flushPromises()

    expect(store.activeView).toBe('links')
    expect(store.pendingIntent).toEqual({ linkSubTab: 'links', onlyMissingLength: true })
  })
})
