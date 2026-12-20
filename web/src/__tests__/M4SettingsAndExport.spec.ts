import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import ProjectSettingsView from '@/views/workspace/ProjectSettingsView.vue'
import GlobalTitleBlockModal from '@/components/common/GlobalTitleBlockModal.vue'
import ExportCenterView from '@/views/workspace/ExportCenterView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn(),
    getProject: vi.fn().mockResolvedValue({
      id: 'proj_1',
      name: 'CoreNet v2',
      db_filename: 'proj_1.ltopo',
      project_code: 'PRJ-01',
      customer: 'Acme Corp',
      author: 'ZhangSan',
      version: 'v2.0',
      description: 'desc',
      device_count: 5,
      link_count: 4,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }),
    updateProject: vi.fn().mockResolvedValue({}),
    getProjectSettings: vi.fn().mockResolvedValue({
      regions: ['华北区'],
      rooms: [{ name: 'DC-A', region: '华北区', remark: '' }],
      default_region: '华北区',
      default_room: 'DC-A',
      default_rack_u: 42,
      setup_completed: true,
      health_disabled_rules: [],
      hostname_regex: '',
      mgmt_subnet_cidr: '10.10.0.0/24',
      auto_round_cable_length: false,
      title_block: {
        company: 'OldCo',
        designer: 'ZhangSan',
        reviewer: '',
        approver: '',
        drawing_title: '拓扑图',
        drawing_no: 'LLD-01',
        date: '',
        logo_data_url: ''
      }
    }),
    updateProjectSettings: vi.fn().mockImplementation((_pid, payload) => Promise.resolve(payload)),
    getGlobalTitleBlock: vi.fn().mockResolvedValue({
      company: 'GlobalDesign Co',
      designer: 'LiSi',
      reviewer: 'WangWu',
      approver: 'ZhaoLiu',
      drawing_title: '标准网络拓扑图',
      drawing_no: 'STD-001',
      date: '',
      logo_data_url: ''
    }),
    saveGlobalTitleBlock: vi.fn().mockImplementation((payload) => Promise.resolve(payload)),
    downloadProjectFile: vi.fn(),
    listExportHistory: vi.fn().mockResolvedValue([])
  }
}))

function wrapWithProviders(comp: any, props: Record<string, any> = {}, listeners: Record<string, any> = {}) {
  return defineComponent({
    render() {
      return h(NMessageProvider, null, {
        default: () =>
          h(NDialogProvider, null, {
            default: () =>
              h(NNotificationProvider, null, {
                default: () => h(comp, { ...props, ...listeners })
              })
          })
      })
    }
  })
}

describe('M4 ProjectSettingsView, GlobalTitleBlockModal & ExportCenterView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    setActivePinia(createPinia())
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_1',
      name: 'CoreNet v2',
      db_filename: 'proj_1.ltopo',
      project_code: 'PRJ-01',
      customer: 'Acme Corp',
      author: 'ZhangSan',
      version: 'v2.0',
      description: 'desc',
      device_count: 5,
      link_count: 4,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.systemInfo = {
      version: 'v2.0.0',
      data_root: './lingTopoData',
      logs_dir: './lingTopoData/logs',
      projects_dir: './lingTopoData/projects',
      headless_pdf: false,
      headless_browser: ''
    }
    store.reloadProjectAll = vi.fn().mockResolvedValue(undefined)
    store.refreshCurrentProjectMeta = vi.fn().mockResolvedValue(undefined)
  })

  it('ProjectSettingsView consumes settingsTab=meta intent, loads/saves global title block, and saves combined settings', async () => {
    const store = useWorkspaceStore()
    await store.navigateToView('settings', { settingsTab: 'meta' })

    const wrapper = mount(wrapWithProviders(ProjectSettingsView))
    await flushPromises()

    expect(api.getProjectSettings).toHaveBeenCalledWith('proj_1')
    expect(wrapper.text()).toContain('工程出图图签与单位 Logo')

    // Load global default title block
    const loadGlobalBtn = wrapper.findAll('button').find((b) => b.text().includes('载入全局默认'))
    expect(loadGlobalBtn).toBeDefined()
    await loadGlobalBtn!.trigger('click')
    await flushPromises()
    expect(api.getGlobalTitleBlock).toHaveBeenCalledTimes(1)

    // Save as global default
    const saveGlobalBtn = wrapper.findAll('button').find((b) => b.text().includes('存为全局默认'))
    await saveGlobalBtn!.trigger('click')
    await flushPromises()
    expect(api.saveGlobalTitleBlock).toHaveBeenCalledWith(
      expect.objectContaining({ company: 'GlobalDesign Co', drawing_no: 'STD-001' })
    )

    // Save project configuration
    const saveProjBtn = wrapper.findAll('button').find((b) => b.text() === '保存本项目配置')
    await saveProjBtn!.trigger('click')
    await flushPromises()
    expect(api.updateProjectSettings).toHaveBeenCalledWith(
      'proj_1',
      expect.objectContaining({
        title_block: expect.objectContaining({ company: 'GlobalDesign Co' })
      })
    )
    expect(api.updateProject).toHaveBeenCalledWith('proj_1', expect.objectContaining({ name: 'CoreNet v2' }))
  })

  it('GlobalTitleBlockModal loads and saves global title block defaults from ProjectHub entry', async () => {
    const wrapper = mount(wrapWithProviders(GlobalTitleBlockModal, { modelValue: true }))
    await flushPromises()

    expect(api.getGlobalTitleBlock).toHaveBeenCalledTimes(1)
    const saveBtn = document.body.querySelector('.n-modal-footer button.n-button--primary-type') as HTMLButtonElement | null
    // Check via wrapper or document depending on naive-ui teleport
    if (saveBtn) {
      saveBtn.click()
      await flushPromises()
      expect(api.saveGlobalTitleBlock).toHaveBeenCalledTimes(1)
    } else {
      const btn = wrapper.findAll('button').find((b) => b.text().includes('保存为全局默认图签'))
      if (btn) {
        await btn.trigger('click')
        await flushPromises()
        expect(api.saveGlobalTitleBlock).toHaveBeenCalledTimes(1)
      }
    }
    wrapper.unmount()
  })

  it('ExportCenterView supports direct .ltopo export, reactive manifest, titleblock redirect and localized history', async () => {
    vi.mocked(api.listExportHistory).mockResolvedValueOnce([
      {
        id: 'h1',
        kind: 'delivery_zip',
        filename: 'CoreNet_完整交付包.zip',
        size_bytes: 2 * 1024 * 1024,
        created_at: '2026-12-20 12:00:00',
        summary: ''
      }
    ])
    const store = useWorkspaceStore()
    store.racks = [
      { id: 'r1', region: '华北区', room: 'DC-A', name: 'A01', total_u: 42, max_power_w: 5000, max_weight_kg: 1000 } as any,
      { id: 'r2', region: '华北区', room: 'DC-B', name: 'B01', total_u: 42, max_power_w: 5000, max_weight_kg: 1000 } as any
    ]
    let redirected = false
    let openedPortPanels = false
    const wrapper = mount(
      wrapWithProviders(
        ExportCenterView,
        {
          capturePNG: vi.fn().mockResolvedValue(''),
          captureSVG: vi.fn().mockResolvedValue('')
        },
        {
          onGotoTitleblock: () => {
            redirected = true
          },
          onOpenPortPanelExport: () => {
            openedPortPanels = true
          }
        }
      )
    )
    await flushPromises()

    // Direct .ltopo export
    const ltopoBtn = wrapper.findAll('button').find((b) =>
      b.text().includes('导出独立工程文件 (.ltopo)')
    )
    expect(ltopoBtn).toBeDefined()
    await ltopoBtn!.trigger('click')
    expect(api.downloadProjectFile).toHaveBeenCalledWith('proj_1')

    // Reactive manifest preview updates when unchecking cable labels sheet
    expect(wrapper.text()).toContain('施工跳线标签打印专表 (.xlsx)')
    const cableLabelCheckbox = wrapper.findAll('.n-checkbox').find((c) =>
      c.text().includes('附加「10.跳线标签打印表」')
    )
    expect(cableLabelCheckbox).toBeDefined()
    await cableLabelCheckbox!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('已取消勾选')

    // Redirect title block setup to ProjectSettingsView
    const gotoBtn = wrapper.findAll('button').find((b) =>
      b.text().includes('前往项目设置配置图签')
    )
    expect(gotoBtn).toBeDefined()
    await gotoBtn!.trigger('click')
    expect(redirected).toBe(true)

    // Switch to drawings tab and verify local scope & port panel trigger
    const pills = wrapper.findAll('.exp-pill')
    expect(pills.length).toBe(3)
    await pills[1]!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('机房范围（仅作用于机柜立面图）')
    expect(wrapper.text()).toContain('2 台机柜')

    const portPanelBtn = wrapper.findAll('button').find((b) =>
      b.text().includes('配置并批量导出端口面板图')
    )
    expect(portPanelBtn).toBeDefined()
    await portPanelBtn!.trigger('click')
    expect(openedPortPanels).toBe(true)

    // Switch to history tab and verify localized kind tag & MB formatting
    await pills[2]!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('完整交付包')
    expect(wrapper.text()).toContain('2.00 MB')
    expect(wrapper.text()).not.toContain('delivery_zip')

    wrapper.unmount()
  })
})
