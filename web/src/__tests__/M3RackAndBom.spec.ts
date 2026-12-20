import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import RackStudioView from '@/views/workspace/RackStudioView.vue'
import BomCenterView from '@/views/workspace/BomCenterView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectCabinet, ProjectDevice, RackDeviceSlot } from '@/types/models'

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

function makeRackSlot(dev: ProjectDevice): RackDeviceSlot {
  if (dev.u_start == null) throw new Error('Rack fixture device must have u_start')
  return {
    device_id: dev.id,
    hostname: dev.hostname,
    model: dev.model,
    category: dev.category,
    form_factor: dev.form_factor,
    role: dev.role,
    u_start: dev.u_start,
    u_end: dev.u_start + dev.u_height - 1,
    u_height: dev.u_height,
    rack_slot: dev.rack_slot,
    mgmt_ip: dev.mgmt_ip,
    has_conflict: false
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

  it('maps rack canvas wheel scrolling to horizontal scrolling', async () => {
    const store = useWorkspaceStore()
    store.devices = []
    store.racks = [
      makeCabinet({ id: 'cab_1', cabinet: 'A01' }),
      makeCabinet({ id: 'cab_2', cabinet: 'A02' })
    ]

    const wrapper = mount(wrapWithProviders(RackStudioView))
    await flushPromises()

    const area = wrapper.find('.rack-canvas-area').element as HTMLElement
    Object.defineProperty(area, 'clientWidth', { configurable: true, value: 600 })
    Object.defineProperty(area, 'scrollWidth', { configurable: true, value: 1800 })
    area.scrollLeft = 0

    const verticalWheel = new WheelEvent('wheel', { deltaY: 120, bubbles: true, cancelable: true })
    area.dispatchEvent(verticalWheel)
    expect(area.scrollLeft).toBe(120)
    expect(verticalWheel.defaultPrevented).toBe(true)

    const horizontalTrackpad = new WheelEvent('wheel', { deltaX: -40, deltaY: 10, bubbles: true, cancelable: true })
    area.dispatchEvent(horizontalTrackpad)
    expect(area.scrollLeft).toBe(80)
    expect(horizontalTrackpad.defaultPrevented).toBe(true)

    const lineModeWheel = new WheelEvent('wheel', { deltaY: 3, deltaMode: 1, bubbles: true, cancelable: true })
    area.dispatchEvent(lineModeWheel)
    expect(area.scrollLeft).toBe(128)

    const pinchZoom = new WheelEvent('wheel', { deltaY: 100, ctrlKey: true, bubbles: true, cancelable: true })
    // happy-dom 的 WheelEvent 构造器暂不透传 ctrlKey，这里显式补齐事件字段。
    Object.defineProperty(pinchZoom, 'ctrlKey', { configurable: true, value: true })
    area.dispatchEvent(pinchZoom)
    expect(area.scrollLeft).toBe(128)
    expect(pinchZoom.defaultPrevented).toBe(false)

    // 鼠标位于顶部工具栏等其他界面区域时，也驱动机柜画布横向滚动。
    const toolbarWheel = new WheelEvent('wheel', { deltaY: 100, bubbles: true, cancelable: true })
    wrapper.get('.rack-toolbar').element.dispatchEvent(toolbarWheel)
    expect(area.scrollLeft).toBe(228)
    expect(toolbarWheel.defaultPrevented).toBe(true)

    // 左侧设备树/待落柜池仍保留原生纵向滚动，不被横向滚动拦截。
    const sidebarWheel = new WheelEvent('wheel', { deltaY: 100, bubbles: true, cancelable: true })
    wrapper.get('.tree-scroll').element.dispatchEvent(sidebarWheel)
    expect(area.scrollLeft).toBe(228)
    expect(sidebarWheel.defaultPrevented).toBe(false)
  })

  it('shows device name, model and remark on rack device hover', async () => {
    const store = useWorkspaceStore()
    const devices = [
      makeDevice({ id: 'd_full', hostname: 'CORE-01', model: 'CE12804', cabinet: 'A01', u_start: 40, u_height: 2, remark: '核心交换机' }),
      makeDevice({ id: 'd_plain', hostname: 'SRV-01', model: 'RH2288', cabinet: 'A01', u_start: 20, u_height: 1, remark: '' }),
      makeDevice({ id: 'd_left', hostname: 'LEAF-L', model: 'CE6881', cabinet: 'A01', u_start: 35, u_height: 1, rack_slot: 'left', remark: '左半槽交换机' }),
      makeDevice({ id: 'd_right', hostname: 'LEAF-R', model: 'CE6881', cabinet: 'A01', u_start: 35, u_height: 1, rack_slot: 'right', remark: '  右半槽交换机  ' }),
      makeDevice({ id: 'd_oob', hostname: 'OOB-01', model: 'S5735', cabinet: 'A01', u_start: 50, u_height: 1, remark: '越界设备' })
    ]
    store.devices = devices
    store.racks = [makeCabinet({ id: 'cab_1', cabinet: 'A01', devices: devices.map(makeRackSlot) })]

    const wrapper = mount(wrapWithProviders(RackStudioView))
    await flushPromises()

    const titleOf = (hostname: string) =>
      wrapper.findAll('.u-device').find((el) => el.attributes('title')?.includes(`设备名：${hostname}\n`))?.attributes('title')

    expect(titleOf('CORE-01')).toBe('设备名：CORE-01\n设备型号：CE12804\n备注：核心交换机')
    expect(titleOf('SRV-01')).toBe('设备名：SRV-01\n设备型号：RH2288\n备注：无')
    expect(titleOf('LEAF-L')).toBe('设备名：LEAF-L\n设备型号：CE6881\n备注：左半槽交换机')
    expect(titleOf('LEAF-R')).toBe('设备名：LEAF-R\n设备型号：CE6881\n备注：右半槽交换机')
    expect(wrapper.find('.oob-chip').attributes('title')).toBe('设备名：OOB-01\n设备型号：S5735\n备注：越界设备')
  })

  it('wraps multi-U rack device names within their slot height while keeping 1U ellipsis', async () => {
    const store = useWorkspaceStore()
    const devices = [
      makeDevice({ id: 'd_1u', hostname: 'ONE-U-LONG-HOSTNAME', model: 'M1', cabinet: 'A01', u_start: 40, u_height: 1 }),
      makeDevice({ id: 'd_2u', hostname: 'TWO-U-LONG-HOSTNAME', model: 'M2', cabinet: 'A01', u_start: 30, u_height: 2 }),
      makeDevice({ id: 'd_3u', hostname: 'THREE-U-LONG-HOSTNAME', model: 'M3', cabinet: 'A01', u_start: 20, u_height: 3 }),
      makeDevice({ id: 'd_half_2u', hostname: 'HALF-2U-LONG-HOSTNAME', model: 'M4', cabinet: 'A01', u_start: 10, u_height: 2, rack_slot: 'left' })
    ]
    store.devices = devices
    store.racks = [makeCabinet({ id: 'cab_1', cabinet: 'A01', devices: devices.map(makeRackSlot) })]

    const wrapper = mount(wrapWithProviders(RackStudioView))
    await flushPromises()

    const hostLabel = (hostname: string) => {
      const label = wrapper.findAll('.dv-host').find((el) => el.text() === hostname)
      expect(label).toBeDefined()
      return label!
    }
    const slotOf = (hostname: string) => hostLabel(hostname).element.closest('.u-device') as HTMLElement

    const oneU = slotOf('ONE-U-LONG-HOSTNAME')
    expect(oneU.classList.contains('single-u')).toBe(true)
    expect(oneU.classList.contains('multi-u')).toBe(false)
    expect(hostLabel('ONE-U-LONG-HOSTNAME').attributes('style')).toBeUndefined()

    const twoU = slotOf('TWO-U-LONG-HOSTNAME')
    expect(twoU.classList.contains('multi-u')).toBe(true)
    expect(hostLabel('TWO-U-LONG-HOSTNAME').attributes('style')).toContain('--rack-host-lines: 2')

    const threeU = slotOf('THREE-U-LONG-HOSTNAME')
    expect(threeU.classList.contains('multi-u')).toBe(true)
    expect(hostLabel('THREE-U-LONG-HOSTNAME').attributes('style')).toContain('--rack-host-lines: 4')

    const halfCells = wrapper.findAll('.u-device.half-width')
      .filter((el) => el.attributes('title')?.includes('HALF-2U-LONG-HOSTNAME'))
    expect(halfCells).toHaveLength(2)
    expect(halfCells[0]!.classes()).toContain('multi-u')
    expect(halfCells[1]!.classes()).not.toContain('multi-u')
    expect(hostLabel('HALF-2U-LONG-HOSTNAME').attributes('style')).toContain('--rack-host-lines: 2')
  })

  it('supports single and multi room selection from the room picker', async () => {
    const store = useWorkspaceStore()
    const rooms = ['DC-A', 'DC-B', 'DC-C', 'DC-D', 'DC-E', 'DC-F', 'DC-G', 'DC-H', 'DC-I']
    store.devices = []
    store.racks = rooms.map((room, index) => makeCabinet({ id: `cab_${index}`, room, cabinet: `A0${index + 1}` }))

    const wrapper = mount(wrapWithProviders(RackStudioView), { attachTo: document.body })
    await flushPromises()

    const activeRoomTabs = () => wrapper.findAll('.room-pills-scroll .rm-room-pill.active').map((tab) => tab.text())
    const rackRooms = () => wrapper.findAll('.rack-column .cab-title-block strong').map((title) => title.text())
    const pickerPanel = () => document.body.querySelector<HTMLElement>('[data-testid="room-picker-panel"]')
    const clickRoomCheckbox = async (room: string) => {
      const row = Array.from(pickerPanel()!.querySelectorAll<HTMLElement>('.rpp-row'))
        .find((item) => item.querySelector('.rpp-room-name')?.textContent?.trim() === room)
      expect(row).toBeDefined()
      row!.querySelector<HTMLElement>('.n-checkbox')!.click()
      await flushPromises()
    }

    // 所有机房标签都保留在横向滚动条中，不因超出 7 个而从 DOM 删除。
    expect(wrapper.findAll('.room-pills-scroll .rm-room-pill')).toHaveLength(9)
    expect(wrapper.get('.rm-pill.active').text()).toContain('全部机房')
    expect(wrapper.findAll('.rack-column')).toHaveLength(9)

    const roomStrip = wrapper.get('.room-pills-scroll').element as HTMLElement
    Object.defineProperty(roomStrip, 'clientWidth', { configurable: true, value: 646 })
    Object.defineProperty(roomStrip, 'scrollWidth', { configurable: true, value: 900 })
    roomStrip.scrollLeft = 0
    roomStrip.dispatchEvent(new WheelEvent('wheel', { deltaY: 60, bubbles: true, cancelable: true }))
    expect(roomStrip.scrollLeft).toBe(60)

    await wrapper.get('.room-picker-trigger').trigger('click')
    await flushPromises()
    expect(pickerPanel()).not.toBeNull()
    expect(pickerPanel()!.querySelector('.rpp-all-btn')!.classList.contains('active')).toBe(true)

    await clickRoomCheckbox('DC-B')
    expect(rackRooms()).toEqual(['DC-B · A02'])
    expect(activeRoomTabs()).toEqual(['DC-B'])
    expect(wrapper.get('.room-picker-trigger').text()).toContain('1')

    await clickRoomCheckbox('DC-D')
    expect(rackRooms()).toEqual(['DC-B · A02', 'DC-D · A04'])
    expect(activeRoomTabs()).toEqual(['DC-B', 'DC-D'])
    expect(wrapper.get('.room-picker-trigger').text()).toContain('2')

    await clickRoomCheckbox('DC-B')
    expect(rackRooms()).toEqual(['DC-D · A04'])
    expect(activeRoomTabs()).toEqual(['DC-D'])

    pickerPanel()!.querySelector<HTMLButtonElement>('.rpp-all-btn')!.click()
    await flushPromises()
    expect(wrapper.findAll('.rack-column')).toHaveLength(9)
    expect(wrapper.get('.rm-pill.active').text()).toContain('全部机房')

    // 点击单个顶部机房标签仍保持原有的单选行为。
    await wrapper.findAll('.room-pills-scroll .rm-room-pill').find((tab) => tab.text() === 'DC-C')!.trigger('click')
    expect(rackRooms()).toEqual(['DC-C · A03'])
    expect(activeRoomTabs()).toEqual(['DC-C'])
    wrapper.unmount()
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

  it('renders room-level summary tables 4-2 and 5-2 and renumbers subsequent tables in BomCenterView', async () => {
    const store = useWorkspaceStore()
    store.activeView = 'bom'
    store.bom = {
      optics_totals: [
        {
          optic_type: '10G-SR',
          module_class: '光模块',
          rate: '10G',
          connector: 'LC',
          total_count: 4,
          rooms_summary: 'RM-A'
        }
      ],
      optics_by_room: [
        { room: 'RM-A', optic_type: '10G-SR', count: 4 },
        { room: 'RM-B', optic_type: '10G-LR', count: 2 }
      ],
      optics_by_device: [
        { room: 'RM-A', hostname: 'SW-A1', model: 'CE6881', optic_type: '10G-SR', count: 4 }
      ],
      cable_purchase: [],
      cable_by_room: [
        { room: 'RM-A', fiber_type: 'OM3-LC', count: 2, total_meters: 8, has_length: true },
        { room: '跨机房', fiber_type: 'OS2-LC', count: 1, total_meters: 0, has_length: false }
      ],
      cross_room_routes: [],
      cross_cabinet_routes: [],
      total_optics_count: 6,
      total_cables_count: 3,
      missing_length_count: 1,
      media_warning_count: 0
    }

    const wrapper = mount(wrapWithProviders(BomCenterView))
    await flushPromises()

    const opticsPill = wrapper.findAll('.bom-pill').find((b) => b.text().includes('光模块 BOM'))
    expect(opticsPill).toBeDefined()
    await opticsPill!.trigger('click')
    await flushPromises()

    const opticsTxt = wrapper.text()
    expect(opticsTxt).toContain('表 4-1：光模块 / 光电模块总需求汇总')
    expect(opticsTxt).toContain('表 4-2：按机房光模块种类数量统计')
    expect(opticsTxt).toContain('表 4-3：按机房与设备领料明细')
    expect(opticsTxt).toContain('RM-A')
    expect(opticsTxt).toContain('10G-SR')
    expect(opticsTxt).toContain('RM-B')
    expect(opticsTxt).toContain('10G-LR')

    const cablesPill = wrapper.findAll('.bom-pill').find((b) => b.text().includes('线缆与跨机房统计'))
    expect(cablesPill).toBeDefined()
    await cablesPill!.trigger('click')
    await flushPromises()

    const cablesTxt = wrapper.text()
    expect(cablesTxt).toContain('表 5-1：线缆采购汇总表')
    expect(cablesTxt).toContain('表 5-2：按机房线缆类型与数量统计（跨机房单列）')
    expect(cablesTxt).toContain('表 5-3：跨区域 / 跨机房主干布线路由')
    expect(cablesTxt).toContain('表 5-4：同机房跨机柜布线统计')
    expect(cablesTxt).toContain('OM3-LC')
    expect(cablesTxt).toContain('8')
    expect(cablesTxt).toContain('跨机房')
    expect(cablesTxt).toContain('OS2-LC')
    expect(cablesTxt).toContain('-')

    wrapper.unmount()
  })
})
