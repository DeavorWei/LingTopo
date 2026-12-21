import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, reactive } from 'vue'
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
import { buildPortPanelScene } from '@/utils/port_panel_scene'
import {
  computeSafeCanvasScale,
  drawPortPanelSceneToCanvas,
  MAX_CANVAS_DIMENSION,
  MAX_CANVAS_PIXELS,
  type PortPanelCanvas2DContext
} from '@/utils/port_panel_canvas'
import {
  buildPortPanelExportTasks,
  renderPortPanelTasksBatch,
  type PortPanelBatchProgress,
  type PortPanelRenderWorker
} from '@/utils/port_panel_batch_exporter'
import type {
  PortPanelWorkerRenderRequest,
  PortPanelWorkerRenderResponse
} from '@/workers/port_panel_render.worker'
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

  it('exports SVG batch via concurrent exporter and multipart binary API without Base64 JSON upload', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_2',
      name: 'Demo2',
      db_filename: 'demo2.ltopo',
      project_code: '',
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
    const dev1 = makeDevice({ id: 'dev_1', hostname: 'SW-A', total_ports: 2 })
    const dev2 = makeDevice({ id: 'dev_2', hostname: 'SW-B', total_ports: 2 })
    store.devices = [dev1, dev2]
    savePortPanelExportConfig({
      tokens: instantiateNamingPreset('hostname_only'),
      format: 'svg',
      oobMode: 'hide',
      theme: 'light'
    })

    const listSpy = vi.spyOn(api, 'listAllDeviceInterfaces').mockResolvedValueOnce({
      dev_1: [makePort({ id: 'p1', device_id: 'dev_1', port_name: 'GE0/0/1', port_index: 1 })],
      dev_2: [makePort({ id: 'p2', device_id: 'dev_2', port_name: 'GE0/0/1', port_index: 1, occupied_link_id: 'lnk1' })]
    })
    const zipFilesSpy = vi.spyOn(api, 'exportPortPanelsZipFiles').mockResolvedValueOnce(undefined)
    const oldJsonSpy = vi.spyOn(api, 'exportPortPanelsZip')

    const onExported = vi.fn()
    const Host = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () => h(PortPanelExportModal, { modelValue: true, onExported })
          })
      }
    })
    const wrapper = mount(Host, { attachTo: document.body })
    await flushPromises()

    const exportBtn = Array.from(document.body.querySelectorAll('.port-panel-export-modal button')).find((b) =>
      (b.textContent || '').includes('打包导出 ZIP')
    ) as HTMLButtonElement | undefined
    expect(exportBtn).toBeDefined()
    exportBtn!.click()
    await flushPromises()
    await new Promise((r) => setTimeout(r, 30))
    await flushPromises()

    expect(oldJsonSpy).not.toHaveBeenCalled()
    expect(zipFilesSpy).toHaveBeenCalledTimes(1)
    const [pid, uploadedFiles] = zipFilesSpy.mock.calls[0]
    expect(pid).toBe('proj_2')
    expect(uploadedFiles.map((f) => f.filename)).toEqual(['SW-A.svg', 'SW-B.svg'])
    expect(uploadedFiles[0].blob).toBeInstanceOf(Blob)
    expect(await uploadedFiles[0].blob.text()).toContain('<svg')
    expect(onExported).toHaveBeenCalledTimes(1)

    listSpy.mockRestore()
    zipFilesSpy.mockRestore()
    oldJsonSpy.mockRestore()
    wrapper.unmount()
  })
})

function createMockCanvas2DContext() {
  const texts: Array<{ text: string; x: number; y: number; align: CanvasTextAlign; fill: string }> = []
  const fills: string[] = []
  const dashes: number[][] = []
  const scales: Array<[number, number]> = []
  const ctx: PortPanelCanvas2DContext = {
    fillStyle: '',
    strokeStyle: '',
    lineWidth: 1,
    font: '',
    textAlign: 'left',
    textBaseline: 'alphabetic',
    save: vi.fn(),
    restore: vi.fn(),
    scale: vi.fn((x: number, y: number) => scales.push([x, y])),
    beginPath: vi.fn(),
    closePath: vi.fn(),
    moveTo: vi.fn(),
    lineTo: vi.fn(),
    arcTo: vi.fn(),
    fillRect: vi.fn(() => {
      fills.push(String(ctx.fillStyle))
    }),
    fill: vi.fn(() => {
      fills.push(String(ctx.fillStyle))
    }),
    stroke: vi.fn(),
    setLineDash: vi.fn((seg: number[]) => dashes.push([...seg])),
    fillText: vi.fn((text: string, x: number, y: number) => {
      texts.push({ text, x, y, align: ctx.textAlign, fill: String(ctx.fillStyle) })
    })
  }
  return { ctx, texts, fills, dashes, scales }
}

describe('port_panel_scene & port_panel_canvas', () => {
  it('draws identical geometry, labels, dashed OOB divider, and strict grey/blue sockets in 2D canvas', () => {
    const dev = makeDevice({ form_factor: 'fixed' })
    const ports: DeviceInterface[] = [
      makePort({ id: 'p1', port_name: 'GE0/0/1', port_index: 1, occupied_link_id: 'lnk1' }),
      makePort({ id: 'p2', port_name: 'GE0/0/2', port_index: 2 }),
      makePort({ id: 'm1', interface_spec_code: 'MGMT', port_name: 'ETH', port_index: 3, port_role: 'mgmt' })
    ]
    const layout = buildPortPanelLayout(dev, ports, 'with_oob_right')
    const scene = buildPortPanelScene({
      device: dev,
      layout,
      title: 'A1机房_SW-CORE-01',
      theme: 'dark'
    })

    const mock = createMockCanvas2DContext()
    drawPortPanelSceneToCanvas(mock.ctx, scene, 3)

    expect(mock.scales).toEqual([[3, 3]])
    expect(mock.texts.map((t) => t.text)).toContain('A1机房_SW-CORE-01')
    expect(mock.texts.map((t) => t.text)).toContain('端口占用 1 / 3')
    expect(mock.texts.map((t) => t.text)).toContain('未插线')
    expect(mock.texts.map((t) => t.text)).toContain('已插线')
    expect(mock.texts.map((t) => t.text)).toContain('管理/Console (1口)')
    expect(mock.dashes).toContainEqual([3, 3])
    expect(mock.fills).toContain('#2563eb')
    expect(mock.fills).toContain('#334155')
    expect(mock.fills).toContain('#0f172a')
  })

  it('clamps canvas DPR scale safely for ultra-wide panels to avoid browser dimension/area overflows', () => {
    expect(computeSafeCanvasScale(1200, 300, 3)).toBe(3)
    const clampedDim = computeSafeCanvasScale(10000, 300, 3)
    expect(Math.round(10000 * clampedDim)).toBeLessThanOrEqual(MAX_CANVAS_DIMENSION)
    const clampedArea = computeSafeCanvasScale(12000, 12000, 3)
    expect(12000 * clampedArea * 12000 * clampedArea).toBeLessThanOrEqual(MAX_CANVAS_PIXELS + 1)
  })
})

describe('port_panel_batch_exporter (Worker pool & fallback)', () => {
  function makeBatchData(count: number) {
    const devices: ProjectDevice[] = []
    const portsByDevice: Record<string, DeviceInterface[]> = {}
    for (let i = 0; i < count; i++) {
      const id = `dev_${i + 1}`
      // Deliberately wrap in Vue reactive() to ensure Proxy stripping prevents DataCloneError
      devices.push(
        reactive(
          makeDevice({
            id,
            hostname: i < 2 ? 'DUP-SW' : `SW-${String(i + 1).padStart(2, '0')}`
          })
        )
      )
      portsByDevice[id] = reactive([
        makePort({ id: `${id}_p1`, device_id: id, port_name: 'GE0/0/1', port_index: 1, occupied_link_id: 'lnk' }),
        makePort({ id: `${id}_m1`, device_id: id, port_name: 'Console', port_index: 2, port_role: 'console', port_rate: 'Console' })
      ])
    }
    return { devices, portsByDevice }
  }

  it('pre-assigns deterministic deduplicated filenames and strips Vue Proxies for structuredClone', () => {
    const { devices, portsByDevice } = makeBatchData(3)
    const tasks = buildPortPanelExportTasks({
      devices,
      portsByDevice,
      tokens: instantiateNamingPreset('hostname_only'),
      format: 'png2x',
      oobMode: 'separate',
      theme: 'light'
    })
    expect(tasks.map((t) => t.filename)).toEqual([
      'DUP-SW.png',
      'DUP-SW_管理口.png',
      'DUP-SW_2.png',
      'DUP-SW_2_管理口.png',
      'SW-03.png',
      'SW-03_管理口.png'
    ])
    // Must succeed under structuredClone (same algorithm as Worker postMessage)
    expect(() => structuredClone(tasks)).not.toThrow()
  })

  it('executes across multiple workers concurrently, preserves order despite out-of-order completion, and terminates all workers', async () => {
    const { devices, portsByDevice } = makeBatchData(6)
    const tasks = buildPortPanelExportTasks({
      devices,
      portsByDevice,
      tokens: instantiateNamingPreset('hostname_only'),
      format: 'png2x',
      oobMode: 'hide',
      theme: 'light'
    })

    let inFlight = 0
    let maxObservedInFlight = 0
    const createdWorkers: Array<{ terminated: boolean }> = []

    const workerFactory = (): PortPanelRenderWorker => {
      const state = { terminated: false }
      createdWorkers.push(state)
      const worker: PortPanelRenderWorker = {
        onmessage: null,
        onerror: null,
        onmessageerror: null,
        postMessage(req: PortPanelWorkerRenderRequest) {
          inFlight++
          maxObservedInFlight = Math.max(maxObservedInFlight, inFlight)
          // Deliberately finish later tasks earlier so order preservation is strictly verified
          const delayMs = (tasks.length - req.taskId + 1) * 6
          setTimeout(() => {
            inFlight--
            if (state.terminated || !worker.onmessage) return
            const payload = new TextEncoder().encode(`\x89PNG\r\n\x1a\nTASK:${req.taskId}:${req.device.hostname}`)
            const resp: PortPanelWorkerRenderResponse = {
              type: 'result',
              taskId: req.taskId,
              mimeType: 'image/png',
              buffer: payload.buffer
            }
            worker.onmessage({ data: resp } as MessageEvent<PortPanelWorkerRenderResponse>)
          }, delayMs)
        },
        terminate() {
          state.terminated = true
        }
      }
      return worker
    }

    const progressEvents: PortPanelBatchProgress[] = []
    const res = await renderPortPanelTasksBatch(tasks, {
      concurrency: 3,
      workerFactory,
      onProgress: (p) => progressEvents.push(p)
    })

    expect(res.engine).toBe('worker-pool')
    expect(res.concurrency).toBe(3)
    expect(createdWorkers).toHaveLength(3)
    expect(maxObservedInFlight).toBe(3)
    expect(createdWorkers.every((w) => w.terminated)).toBe(true)
    expect(res.files.map((f) => f.filename)).toEqual(tasks.map((t) => t.filename))
    for (let i = 0; i < tasks.length; i++) {
      const content = new TextDecoder().decode(await res.files[i].blob.arrayBuffer())
      expect(content).toContain(`TASK:${tasks[i].taskId}:${tasks[i].device.hostname}`)
    }
    expect(progressEvents).toHaveLength(tasks.length)
    expect(progressEvents.map((p) => p.completed)).toEqual([1, 2, 3, 4, 5, 6])
  })

  it('automatically falls back to main-thread pool when workers report OFFSCREEN_UNSUPPORTED', async () => {
    const { devices, portsByDevice } = makeBatchData(3)
    const tasks = buildPortPanelExportTasks({
      devices,
      portsByDevice,
      tokens: instantiateNamingPreset('hostname_only'),
      format: 'png2x',
      oobMode: 'hide',
      theme: 'light'
    })

    const terminatedFlags: boolean[] = []
    const workerFactory = (): PortPanelRenderWorker => {
      const idx = terminatedFlags.length
      terminatedFlags.push(false)
      const worker: PortPanelRenderWorker = {
        onmessage: null,
        onerror: null,
        onmessageerror: null,
        postMessage(req) {
          setTimeout(() => {
            if (terminatedFlags[idx] || !worker.onmessage) return
            worker.onmessage({
              data: {
                type: 'error',
                taskId: req.taskId,
                code: 'OFFSCREEN_UNSUPPORTED',
                error: 'no offscreen'
              }
            } as MessageEvent<PortPanelWorkerRenderResponse>)
          }, 2)
        },
        terminate() {
          terminatedFlags[idx] = true
        }
      }
      return worker
    }

    const fallbackRenderer = vi.fn(async (task) => new Blob([`FALLBACK:${task.filename}`], { type: 'image/png' }))
    const res = await renderPortPanelTasksBatch(tasks, {
      concurrency: 2,
      workerFactory,
      mainThreadRenderer: fallbackRenderer
    })

    expect(res.engine).toBe('main-thread-pool')
    expect(terminatedFlags.every(Boolean)).toBe(true)
    expect(fallbackRenderer).toHaveBeenCalledTimes(3)
    expect(res.files.map((f) => f.filename)).toEqual(['DUP-SW.png', 'DUP-SW_2.png', 'SW-03.png'])
  })

  it('immediately terminates all workers and rejects with AbortError when cancelled mid-flight', async () => {
    const { devices, portsByDevice } = makeBatchData(4)
    const tasks = buildPortPanelExportTasks({
      devices,
      portsByDevice,
      tokens: instantiateNamingPreset('hostname_only'),
      format: 'png2x',
      oobMode: 'hide',
      theme: 'light'
    })

    const controller = new AbortController()
    const terminatedFlags: boolean[] = []
    const workerFactory = (): PortPanelRenderWorker => {
      const idx = terminatedFlags.length
      terminatedFlags.push(false)
      return {
        onmessage: null,
        onerror: null,
        onmessageerror: null,
        postMessage() {
          // Never resolves so abort must clean it up
        },
        terminate() {
          terminatedFlags[idx] = true
        }
      }
    }

    const promise = renderPortPanelTasksBatch(tasks, {
      concurrency: 2,
      signal: controller.signal,
      workerFactory
    })
    controller.abort()

    await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
    expect(terminatedFlags).toHaveLength(2)
    expect(terminatedFlags.every(Boolean)).toBe(true)
  })
})
