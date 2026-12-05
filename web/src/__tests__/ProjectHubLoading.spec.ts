import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h } from 'vue'
import { NDialogProvider, NMessageProvider } from 'naive-ui'
import ProjectHubView from '@/views/ProjectHubView.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectRegistry } from '@/types/models'

vi.mock('@/api/client', () => ({
  CLIENT_ID: 'test-client',
  api: {
    getSystemInfo: vi.fn(),
    listProjects: vi.fn(),
    listInterfaceTypes: vi.fn().mockResolvedValue([]),
    listTemplates: vi.fn().mockResolvedValue([]),
    listLinecards: vi.fn().mockResolvedValue([]),
    listOpticModules: vi.fn().mockResolvedValue([]),
    listFiberTypes: vi.fn().mockResolvedValue([]),
    listPortAliases: vi.fn().mockResolvedValue([]),
    listStarterTemplates: vi.fn().mockResolvedValue([])
  }
}))

function makeProject(id: string, name: string): ProjectRegistry {
  return {
    id,
    name,
    db_filename: `${id}.ltopo`,
    project_code: 'P01',
    customer: 'TestCo',
    author: 'Tester',
    version: 'v1.0',
    description: '',
    device_count: 10,
    link_count: 12,
    last_opened_at: '2026-12-05 10:00:00',
    created_at: '2026-12-01 10:00:00',
    updated_at: '2026-12-05 10:00:00'
  }
}

function mountHub() {
  const Wrapper = defineComponent({
    setup() {
      return () =>
        h(NMessageProvider, null, {
          default: () =>
            h(NDialogProvider, null, {
              default: () => h(ProjectHubView)
            })
        })
    }
  })
  return mount(Wrapper)
}

describe('ProjectHubView startup loading & flicker prevention', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('shows spinner & skeletons while initial loading and never flashes empty welcome state', async () => {
    const store = useWorkspaceStore()
    store.globalLoading = true
    store.globalLoaded = false
    store.projects = []

    const wrapper = mountHub()
    await flushPromises()

    expect(wrapper.find('.hub-loading-hero').exists()).toBe(true)
    expect(wrapper.find('.hub-spinner').exists()).toBe(true)
    expect(wrapper.findAll('.skeleton-card').length).toBe(3)
    expect(wrapper.text()).not.toContain('创建第一个网络工程项目')

    // Complete load with existing projects -> transitions directly to project grid
    store.projects = [makeProject('p1', '核心网一期')]
    store.globalLoaded = true
    store.globalLoading = false
    await flushPromises()

    expect(wrapper.find('.hub-loading-hero').exists()).toBe(false)
    expect(wrapper.find('.project-grid').exists()).toBe(true)
    expect(wrapper.text()).toContain('核心网一期')
    expect(wrapper.text()).not.toContain('创建第一个网络工程项目')

    wrapper.unmount()
  })

  it('shows empty welcome screen only after globalLoaded=true with zero projects', async () => {
    const store = useWorkspaceStore()
    store.globalLoading = false
    store.globalLoaded = true
    store.projects = []

    const wrapper = mountHub()
    await flushPromises()

    expect(wrapper.find('.hub-loading-hero').exists()).toBe(false)
    expect(wrapper.text()).toContain('创建第一个网络工程项目')
    wrapper.unmount()
  })

  it('shows retry error state when initial load fails and retries cleanly', async () => {
    const store = useWorkspaceStore()
    store.globalLoading = false
    store.globalLoaded = false
    store.globalLoadError = '本地服务连接超时'

    vi.mocked(api.getSystemInfo).mockResolvedValue({
      version: 'v2.0.0',
      data_root: './lingTopoData',
      logs_dir: './lingTopoData/logs',
      projects_dir: './lingTopoData/projects',
      backups_dir: './lingTopoData/backups',
      headless_pdf: false,
      headless_browser: '',
      listen_host: '127.0.0.1',
      is_non_loopback: false
    })
    vi.mocked(api.listProjects).mockResolvedValue([makeProject('p2', '重试恢复工程')])

    const wrapper = mountHub()
    await flushPromises()

    expect(wrapper.find('.error-state').exists()).toBe(true)
    expect(wrapper.text()).toContain('本地服务连接超时')

    await wrapper.find('.error-state button').trigger('click')
    await flushPromises()

    expect(store.globalLoaded).toBe(true)
    expect(wrapper.text()).toContain('重试恢复工程')
    wrapper.unmount()
  })
})
