<template>
  <div class="hub-page">
    <!-- Sleek Hero Header -->
    <header class="hub-header">
      <div class="hub-header-inner">
        <div class="brand">
          <div class="brand-logo">
            <Network :size="22" :stroke-width="2.2" />
          </div>
          <div>
            <div class="brand-title-row">
              <h1>LingTopo</h1>
              <span class="version-pill">{{ displayVersion }}</span>
            </div>
            <p class="subtitle">
              网络拓扑与 LLD 自动化设计系统 · 物理隔离工程 (<code>*.ltopo</code>) · 数据目录：
              <code>{{ store.systemInfo?.data_root || './lingTopoData' }}</code>
            </p>
          </div>
        </div>

        <div class="header-actions">
          <n-button quaternary class="hub-header-btn accent" @click="$emit('open-device-center')">
            <template #icon><Cpu :size="16" /></template>
            全局设备中心{{ store.globalLoaded ? ` (${store.templates.length})` : '' }}
          </n-button>
          <n-button quaternary class="hub-header-btn" @click="globalTitleBlockVisible = true">
            <template #icon><Stamp :size="16" /></template>
            全局默认图签
          </n-button>
          <n-button quaternary class="hub-header-btn" @click="triggerImportFile">
            <template #icon><Upload :size="16" /></template>
            导入 .ltopo
          </n-button>
          <input
            ref="importInputRef"
            type="file"
            accept=".ltopo,.db,.sqlite"
            style="display: none"
            @change="onImportFileSelected"
          />
          <n-button type="primary" @click="openCreateDialog">
            <template #icon><Plus :size="16" /></template>
            新建工程项目
          </n-button>
          <n-tooltip trigger="hover">
            <template #trigger>
              <n-button quaternary circle class="hub-exit-btn" @click="handleShutdown">
                <template #icon><Power :size="16" /></template>
              </n-button>
            </template>
            安全退出本地服务
          </n-tooltip>
        </div>
      </div>
    </header>

    <main class="hub-main">
      <Transition name="hub-fade" mode="out-in">
        <!-- Initial Loading State (prevents flashing empty welcome screen before projects arrive) -->
        <div v-if="store.globalLoading && !store.globalLoaded" key="loading" class="hub-loading-wrap">
          <div class="hub-loading-hero">
            <div class="hub-spinner" aria-hidden="true">
              <div class="hub-spinner-ring"></div>
              <div class="hub-spinner-core"></div>
            </div>
            <div class="hub-loading-copy">
              <h2>正在加载工程项目...</h2>
              <p>正在读取本地工程列表与全局设备库，请稍候</p>
            </div>
          </div>
          <div class="project-grid skeleton-grid" aria-hidden="true">
            <div v-for="idx in 3" :key="idx" class="project-card skeleton-card">
              <div class="sk-row">
                <div class="sk-block sk-title"></div>
                <div class="sk-block sk-pill"></div>
              </div>
              <div class="sk-block sk-sub"></div>
              <div class="sk-block sk-desc"></div>
              <div class="sk-block sk-metrics"></div>
              <div class="sk-row sk-footer">
                <div class="sk-block sk-btn"></div>
                <div class="sk-block sk-icons"></div>
              </div>
            </div>
          </div>
        </div>

        <!-- Load Error State -->
        <div v-else-if="store.globalLoadError && !store.globalLoaded" key="error" class="empty-state error-state">
          <div class="empty-icon-wrap error">
            <AlertTriangle :size="36" :stroke-width="1.6" />
          </div>
          <h2>加载本地工程列表失败</h2>
          <p>{{ store.globalLoadError }}</p>
          <div class="empty-actions">
            <n-button type="primary" size="large" :loading="store.globalLoading" @click="retryInitGlobal">
              <template #icon><RefreshCw :size="18" /></template>
              重新加载
            </n-button>
          </div>
        </div>

        <!-- Empty Welcome State -->
        <div v-else-if="store.projects.length === 0" key="empty" class="empty-state">
          <div class="empty-icon-wrap">
            <FolderKanban :size="36" :stroke-width="1.6" />
          </div>
          <h2>欢迎使用 LingTopo 工程设计工作台</h2>
          <p>
            每个工程项目在 <code>lingTopoData/projects/</code> 下拥有独立的 SQLite 数据库实例，互不干扰；在全局设备中心自定义的交换机、防火墙与服务器型号可在所有项目中直接复用。
          </p>
          <div class="empty-actions">
            <n-button type="primary" size="large" @click="openCreateDialog">
              <template #icon><Plus :size="18" /></template>
              创建第一个网络工程项目
            </n-button>
            <n-button size="large" secondary @click="$emit('open-device-center')">
              <template #icon><Cpu :size="18" /></template>
              浏览 / 自定义设备中心
            </n-button>
          </div>
        </div>

        <!-- Project Workspace List -->
        <div v-else key="list">
          <div class="hub-toolbar">
            <div class="hub-stats">
              <div class="stat-chip">
                <FolderKanban :size="15" />
                <span>共 <strong class="tabular-nums">{{ store.projects.length }}</strong> 个工程项目</span>
              </div>
              <div class="stat-chip">
                <Server :size="15" />
                <span>累计 <strong class="tabular-nums">{{ totalDevices }}</strong> 台设备</span>
              </div>
              <div class="stat-chip">
                <Cable :size="15" />
                <span>累计 <strong class="tabular-nums">{{ totalLinks }}</strong> 条连线</span>
              </div>
            </div>

            <div class="hub-filters">
              <n-input
                v-model:value="searchKw"
                placeholder="搜索项目名称、编号或客户单位..."
                clearable
                style="width: 280px"
              >
                <template #prefix><Search :size="15" class="text-muted" /></template>
              </n-input>
              <n-select
                v-model:value="sortBy"
                :options="sortOptions"
                style="width: 148px"
              />
            </div>
          </div>

          <div v-if="filteredProjects.length === 0" class="filter-empty">
            未找到匹配「{{ searchKw }}」的工程项目
          </div>

          <div v-else class="project-grid">
            <div
              v-for="p in filteredProjects"
              :key="p.id"
              class="project-card"
              :class="{ 'is-opening': store.openingProjectId === p.id }"
              @dblclick="!store.loadingProject && handleOpenProject(p.id)"
            >
              <div class="card-body">
                <div class="card-top">
                  <div class="card-title-block">
                    <h3 class="proj-title">{{ p.name }}</h3>
                    <div class="proj-code mono">
                      {{ p.project_code || '未设编号' }} · {{ p.version || 'v1.0' }}
                    </div>
                  </div>
                  <n-tag size="small" :bordered="false" type="info">
                    {{ p.customer || '通用项目' }}
                  </n-tag>
                </div>

                <p class="proj-desc">
                  {{ p.description || '双击卡片或点击「进入工作台」开始物理拓扑连线、机柜 U 位排布与 6-Sheet LLD 导出。' }}
                </p>

                <div class="proj-metrics">
                  <div class="metric-item">
                    <span class="metric-num tabular-nums">{{ p.device_count }}</span>
                    <span class="metric-lbl">台设备</span>
                  </div>
                  <div class="metric-divider"></div>
                  <div class="metric-item">
                    <span class="metric-num tabular-nums">{{ p.link_count }}</span>
                    <span class="metric-lbl">条物理连线</span>
                  </div>
                  <div class="metric-meta">
                    <div>设计：{{ p.author || '-' }}</div>
                    <div class="tabular-nums">更新：{{ formatShortTime(p.updated_at || p.created_at) }}</div>
                  </div>
                </div>
              </div>

              <div class="card-footer">
                <n-button
                  type="primary"
                  size="small"
                  :loading="store.openingProjectId === p.id"
                  :disabled="store.loadingProject && store.openingProjectId !== p.id"
                  @click="handleOpenProject(p.id)"
                >
                  {{ store.openingProjectId === p.id ? '加载工作台...' : '进入工作台' }}
                  <template #icon><ArrowRight :size="14" /></template>
                </n-button>

                <div class="card-icon-actions">
                  <n-tooltip trigger="hover">
                    <template #trigger>
                      <n-button size="small" quaternary @click="openProjectSettings(p)">
                        <template #icon><MapPin :size="15" /></template>
                      </n-button>
                    </template>
                    区域与机房规划
                  </n-tooltip>

                  <n-tooltip trigger="hover">
                    <template #trigger>
                      <n-button size="small" quaternary @click="openEditDialog(p)">
                        <template #icon><Pencil :size="15" /></template>
                      </n-button>
                    </template>
                    编辑项目信息
                  </n-tooltip>

                  <n-tooltip trigger="hover">
                    <template #trigger>
                      <n-button size="small" quaternary @click="handleClone(p)">
                        <template #icon><Copy :size="15" /></template>
                      </n-button>
                    </template>
                    克隆独立副本
                  </n-tooltip>

                  <n-tooltip trigger="hover">
                    <template #trigger>
                      <n-button size="small" quaternary type="info" @click="handleDownloadProject(p.id)">
                        <template #icon><Download :size="15" /></template>
                      </n-button>
                    </template>
                    导出 .ltopo 工程包
                  </n-tooltip>

                  <n-tooltip trigger="hover">
                    <template #trigger>
                      <n-button size="small" quaternary type="error" @click="handleDelete(p)">
                        <template #icon><Trash2 :size="15" /></template>
                      </n-button>
                    </template>
                    永久删除项目
                  </n-tooltip>
                </div>
              </div>
            </div>
          </div>
        </div>
      </Transition>
    </main>

    <!-- Centered Create / Edit Project Modal -->
    <n-modal
      v-model:show="projDialogVisible"
      preset="card"
      :title="editingId ? '编辑项目信息' : '新建独立工程项目'"
      style="width: min(640px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="projForm" label-placement="top" @submit.prevent="submitProject">
        <n-form-item v-if="!editingId && starterTemplates.length > 0" label="工程起点模板">
          <div class="starter-grid">
            <div
              class="starter-card"
              :class="{ active: !selectedStarterId }"
              @click="selectStarter('')"
            >
              <div class="sc-title">空白工程</div>
              <div class="sc-desc">从零开始规划区域、机房与设备连线</div>
            </div>
            <div
              v-for="st in starterTemplates"
              :key="st.id"
              class="starter-card"
              :class="{ active: selectedStarterId === st.id }"
              @click="selectStarter(st.id)"
            >
              <div class="sc-title">{{ st.name }}</div>
              <div class="sc-meta">{{ st.device_count }} 台设备 · {{ st.link_count }} 条连线</div>
              <div class="sc-desc">{{ st.description }}</div>
            </div>
          </div>
        </n-form-item>

        <n-form-item label="项目名称" required>
          <n-input
            v-model:value="projForm.name"
            placeholder="如：某数据中心一期核心网络建设"
            autofocus
          />
        </n-form-item>

        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi label="项目编号">
            <n-input v-model:value="projForm.project_code" placeholder="如：PRJ-2026-001" />
          </n-form-item-gi>
          <n-form-item-gi label="文档版本">
            <n-input v-model:value="projForm.version" placeholder="v1.0" />
          </n-form-item-gi>
          <n-form-item-gi label="客户 / 单位">
            <n-input v-model:value="projForm.customer" placeholder="选填，输出至 LLD 封皮" />
          </n-form-item-gi>
          <n-form-item-gi label="设计人">
            <n-input v-model:value="projForm.author" placeholder="选填" />
          </n-form-item-gi>
        </n-grid>

        <n-form-item label="项目备注" :show-feedback="false">
          <n-input
            v-model:value="projForm.description"
            type="textarea"
            :rows="2"
            placeholder="选填项目背景或架构范围说明"
          />
        </n-form-item>
      </n-form>

      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="projDialogVisible = false">取消</n-button>
          <n-button type="primary" :loading="submitting" @click="submitProject">
            {{ editingId ? '保存修改' : '创建并进入工作台' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <ProjectSettingsModal
      v-model="settingsModalVisible"
      :target-project-id="settingsTargetId"
      @saved="store.refreshProjects()"
    />
    <GlobalTitleBlockModal v-model="globalTitleBlockVisible" />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed } from 'vue'
import {
  NButton,
  NTag,
  NTooltip,
  NInput,
  NSelect,
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  useMessage,
  useDialog
} from 'naive-ui'
import {
  Network,
  Cpu,
  Upload,
  Plus,
  Power,
  FolderKanban,
  Server,
  Cable,
  Search,
  ArrowRight,
  MapPin,
  Pencil,
  Copy,
  Download,
  Trash2,
  Stamp,
  AlertTriangle,
  RefreshCw
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { usePromptDialog } from '@/composables/usePromptDialog'
import ProjectSettingsModal from '@/components/ProjectSettingsModal.vue'
import GlobalTitleBlockModal from '@/components/common/GlobalTitleBlockModal.vue'
import type { ProjectRegistry, StarterTemplateInfo } from '@/types/models'

defineEmits<{ (e: 'open-device-center'): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const { prompt } = usePromptDialog()

const importInputRef = ref<HTMLInputElement | null>(null)
const projDialogVisible = ref(false)
const submitting = ref(false)
const importing = ref(false)
const editingId = ref<string | null>(null)
const starterTemplates = ref<StarterTemplateInfo[]>([])
const selectedStarterId = ref('')
const settingsModalVisible = ref(false)
const settingsTargetId = ref('')
const globalTitleBlockVisible = ref(false)
const searchKw = ref('')
const sortBy = ref<'updated' | 'name'>('updated')

const sortOptions = [
  { label: '按更新时间排序', value: 'updated' },
  { label: '按项目名称排序', value: 'name' }
]

const totalDevices = computed(() => store.projects.reduce((s, p) => s + (p.device_count || 0), 0))
const totalLinks = computed(() => store.projects.reduce((s, p) => s + (p.link_count || 0), 0))
const displayVersion = computed(() => {
  const v = store.systemInfo?.version || 'v2.0.0'
  return v.startsWith('v') ? v : `v${v}`
})

const filteredProjects = computed(() => {
  const kw = searchKw.value.trim().toLowerCase()
  const list = kw
    ? store.projects.filter(
        (p) =>
          p.name.toLowerCase().includes(kw) ||
          (p.project_code || '').toLowerCase().includes(kw) ||
          (p.customer || '').toLowerCase().includes(kw)
      )
    : [...store.projects]
  if (sortBy.value === 'name') {
    list.sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'))
  } else {
    // "按更新时间排序" must actually sort: newest updated_at first, falling back to
    // last_opened_at, instead of keeping the backend's last_opened_at arrival order.
    list.sort((a, b) => {
      const ta = a.updated_at || a.last_opened_at || ''
      const tb = b.updated_at || b.last_opened_at || ''
      if (ta !== tb) return tb > ta ? 1 : -1
      return a.name.localeCompare(b.name, 'zh-CN')
    })
  }
  return list
})

function formatShortTime(t?: string) {
  if (!t) return '-'
  return t.replace('T', ' ').slice(0, 16)
}

async function retryInitGlobal() {
  try {
    await store.initGlobalData()
  } catch (e: any) {
    message.error(`重新加载失败: ${e?.message || '未知错误'}`)
  }
}

async function handleDownloadProject(projectId: string) {
  try { await api.downloadProjectFile(projectId) } catch (e: any) { message.error(e?.message || '下载工程失败') }
}

async function handleOpenProject(projectId: string) {
  try {
    await store.openProject(projectId)
  } catch (e: any) {
    message.error(`打开工程项目失败: ${e?.message || '未知错误'}`)
  }
}

function openProjectSettings(p: ProjectRegistry) {
  settingsTargetId.value = p.id
  settingsModalVisible.value = true
}

const projForm = reactive({
  name: '',
  project_code: '',
  customer: '',
  author: '',
  version: 'v1.0',
  description: ''
})

function selectStarter(id: string) {
  selectedStarterId.value = id
  if (id && !projForm.name.trim()) {
    const found = starterTemplates.value.find((s) => s.id === id)
    if (found) projForm.name = found.name
  }
}

async function openCreateDialog() {
  editingId.value = null
  selectedStarterId.value = ''
  projForm.name = ''
  projForm.project_code = ''
  projForm.customer = ''
  projForm.author = ''
  projForm.version = 'v1.0'
  projForm.description = ''
  projDialogVisible.value = true
  if (starterTemplates.value.length === 0) {
    try {
      starterTemplates.value = await api.listStarterTemplates()
    } catch {
      starterTemplates.value = []
    }
  }
}

function openEditDialog(p: ProjectRegistry) {
  editingId.value = p.id
  selectedStarterId.value = ''
  projForm.name = p.name
  projForm.project_code = p.project_code
  projForm.customer = p.customer
  projForm.author = p.author
  projForm.version = p.version
  projForm.description = p.description
  projDialogVisible.value = true
}

async function submitProject() {
  if (submitting.value) return
  if (!projForm.name.trim()) {
    message.warning('请填写项目名称')
    return
  }
  submitting.value = true
  try {
    if (editingId.value) {
      await api.updateProject(editingId.value, projForm)
      await store.refreshProjects()
      projDialogVisible.value = false
      message.success('项目信息已更新')
    } else {
      const created = selectedStarterId.value
        ? await api.createProjectFromStarter({ starter_id: selectedStarterId.value, ...projForm })
        : await api.createProject(projForm)
      await store.refreshProjects()
      projDialogVisible.value = false
      await store.openProject(created.id)
    }
  } catch (e: any) {
    message.error(e.message)
  } finally {
    submitting.value = false
  }
}

async function handleClone(p: ProjectRegistry) {
  const newName = await prompt({
    title: '克隆独立工程项目',
    label: '请输入克隆后的新项目名称：',
    defaultValue: `${p.name} (副本)`,
    confirmText: '确认克隆'
  })
  if (!newName) return
  try {
    await api.cloneProject(p.id, newName)
    await store.refreshProjects()
    message.success('项目已克隆')
  } catch (e: any) {
    message.error(e.message)
  }
}

function handleDelete(p: ProjectRegistry) {
  dialog.warning({
    title: '删除项目警告',
    content: `确定永久删除项目 [${p.name}] 及其独立数据库文件 (${p.db_filename}) 吗？此操作不可恢复！`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.deleteProject(p.id)
        await store.refreshProjects()
        message.success('项目已删除')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

function triggerImportFile() {
  importInputRef.value?.click()
}

async function onImportFileSelected(ev: Event) {
  if (importing.value) return
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  importing.value = true
  try {
    const res = await api.importProjectFile(file, '', true)
    await store.refreshProjects()
    await store.refreshDeviceCenter()
    const syncMsg =
      res.synced_custom_templates > 0
        ? `（已自动同步 ${res.synced_custom_templates} 款自定义设备型号至本机设备中心）`
        : ''
    message.success(`成功导入项目 [${res.project.name}]${syncMsg}`)
  } catch (e: any) {
    message.error(e.message)
  } finally {
    importing.value = false
  }
}

function handleShutdown() {
  dialog.info({
    title: '安全退出服务',
    content: '确定关闭本地 LingTopo 服务进程吗？所有数据已实时保存在本地 SQLite 中。',
    positiveText: '确认退出',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.shutdownSystem()
        message.success('本地服务已安全关闭，现在可以关闭此浏览器标签页。')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}
</script>

<style scoped>
.hub-page {
  min-height: 100vh;
  background: var(--lt-bg);
  display: flex;
  flex-direction: column;
}

.hub-header {
  background: linear-gradient(135deg, #0f172a 0%, #1e293b 100%);
  color: #f8fafc;
  border-bottom: 1px solid #1e293b;
  box-shadow: 0 4px 20px rgba(15, 23, 42, 0.14);
}

.hub-header-inner {
  max-width: 1400px;
  margin: 0 auto;
  padding: 16px 32px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 20px;
  flex-wrap: wrap;
}

.brand {
  display: flex;
  align-items: center;
  gap: 14px;
}

.brand-logo {
  width: 44px;
  height: 44px;
  border-radius: 12px;
  background: linear-gradient(135deg, #3b82f6 0%, #06b6d4 100%);
  color: #ffffff;
  display: flex;
  align-items: center;
  justify-content: center;
  box-shadow: 0 6px 16px rgba(37, 99, 235, 0.35);
  flex-shrink: 0;
}

.brand-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.brand h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
  letter-spacing: -0.02em;
}

.version-pill {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(56, 189, 248, 0.16);
  color: #7dd3fc;
  border: 1px solid rgba(56, 189, 248, 0.3);
}

.subtitle {
  margin: 4px 0 0;
  font-size: 12.5px;
  color: #94a3b8;
}

.subtitle code {
  color: #38bdf8;
  background: rgba(15, 23, 42, 0.5);
  padding: 1px 5px;
  border-radius: 4px;
}

.header-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.hub-header-btn {
  color: #e2e8f0 !important;
  background: rgba(255, 255, 255, 0.08) !important;
  border: 1px solid rgba(148, 163, 184, 0.22) !important;
}

.hub-header-btn:hover {
  color: #ffffff !important;
  background: rgba(255, 255, 255, 0.16) !important;
}

.hub-header-btn.accent {
  color: #93c5fd !important;
  background: rgba(59, 130, 246, 0.16) !important;
  border-color: rgba(96, 165, 250, 0.35) !important;
}

.hub-exit-btn {
  color: #f87171 !important;
  background: rgba(239, 68, 68, 0.12) !important;
}

.hub-exit-btn:hover {
  background: rgba(239, 68, 68, 0.24) !important;
}

.hub-main {
  flex: 1;
  max-width: 1400px;
  width: 100%;
  margin: 0 auto;
  padding: 26px 32px 40px;
}

.empty-state {
  background: #ffffff;
  border-radius: 16px;
  padding: 64px 32px;
  text-align: center;
  border: 1px solid #e2e8f0;
  box-shadow: 0 4px 20px rgba(15, 23, 42, 0.04);
  margin-top: 24px;
}

.empty-icon-wrap {
  width: 72px;
  height: 72px;
  margin: 0 auto 18px;
  border-radius: 18px;
  background: #eff6ff;
  color: #2563eb;
  display: flex;
  align-items: center;
  justify-content: center;
}

.empty-state h2 {
  margin: 0 0 10px;
  font-size: 20px;
  color: #0f172a;
}

.empty-state p {
  color: #475569;
  max-width: 640px;
  margin: 0 auto;
  line-height: 1.65;
  font-size: 14px;
}

.empty-actions {
  margin-top: 26px;
  display: flex;
  gap: 12px;
  justify-content: center;
}

.hub-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  margin-bottom: 20px;
  flex-wrap: wrap;
}

.hub-stats {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.stat-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 12px;
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 999px;
  font-size: 12.5px;
  color: #475569;
}

.stat-chip strong {
  color: #0f172a;
}

.hub-filters {
  display: flex;
  align-items: center;
  gap: 10px;
}

.text-muted {
  color: #94a3b8;
}

.filter-empty {
  padding: 48px;
  text-align: center;
  color: #64748b;
  background: #ffffff;
  border-radius: 12px;
  border: 1px dashed #cbd5e1;
}

.project-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(370px, 1fr));
  gap: 18px;
}

.project-card {
  background: #ffffff;
  border-radius: 14px;
  border: 1px solid #e2e8f0;
  padding: 20px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  transition: transform 0.18s ease, box-shadow 0.18s ease, border-color 0.18s ease;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.04);
}

.project-card:hover {
  border-color: #93c5fd;
  box-shadow: 0 12px 28px -6px rgba(37, 99, 235, 0.12);
  transform: translateY(-2px);
}

.card-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 10px;
}

.card-title-block {
  min-width: 0;
}

.proj-title {
  margin: 0;
  font-size: 16.5px;
  font-weight: 650;
  color: #0f172a;
  line-height: 1.35;
}

.proj-code {
  margin-top: 3px;
  font-size: 12px;
  color: #64748b;
}

.proj-desc {
  font-size: 13px;
  color: #475569;
  margin: 12px 0 14px;
  min-height: 38px;
  line-height: 1.5;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.proj-metrics {
  display: flex;
  align-items: center;
  gap: 12px;
  background: #f8fafc;
  border: 1px solid #f1f5f9;
  padding: 10px 12px;
  border-radius: 10px;
  margin-bottom: 14px;
}

.metric-item {
  display: flex;
  align-items: baseline;
  gap: 4px;
}

.metric-num {
  font-size: 18px;
  font-weight: 700;
  color: #2563eb;
}

.metric-lbl {
  font-size: 12px;
  color: #64748b;
}

.metric-divider {
  width: 1px;
  height: 22px;
  background: #e2e8f0;
}

.metric-meta {
  margin-left: auto;
  text-align: right;
  font-size: 11.5px;
  color: #64748b;
  line-height: 1.4;
}

.card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-top: 12px;
  border-top: 1px solid #f1f5f9;
}

.card-icon-actions {
  display: flex;
  align-items: center;
  gap: 2px;
}

.starter-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 10px;
  width: 100%;
}

.starter-card {
  border: 1.5px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px 12px;
  cursor: pointer;
  background: #f8fafc;
  transition: all 0.14s ease;
}

.starter-card:hover {
  border-color: #93c5fd;
  background: #eff6ff;
}

.starter-card.active {
  border-color: #2563eb;
  background: #eff6ff;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.12);
}

.sc-title {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
}

.sc-meta {
  font-size: 11px;
  color: #2563eb;
  font-weight: 600;
  margin-top: 2px;
}

.sc-desc {
  font-size: 11px;
  color: #64748b;
  margin-top: 4px;
  line-height: 1.4;
}

.hub-fade-enter-active,
.hub-fade-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}

.hub-fade-enter-from,
.hub-fade-leave-to {
  opacity: 0;
  transform: translateY(4px);
}

.hub-loading-wrap {
  display: flex;
  flex-direction: column;
  gap: 20px;
}

.hub-loading-hero {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 14px;
  padding: 20px 24px;
  display: flex;
  align-items: center;
  gap: 16px;
  box-shadow: 0 2px 10px rgba(15, 23, 42, 0.04);
}

.hub-spinner {
  position: relative;
  width: 38px;
  height: 38px;
  flex-shrink: 0;
}

.hub-spinner-ring {
  position: absolute;
  inset: 0;
  border-radius: 50%;
  border: 3px solid #dbeafe;
  border-top-color: #2563eb;
  animation: hub-spin 0.85s linear infinite;
}

.hub-spinner-core {
  position: absolute;
  inset: 9px;
  border-radius: 50%;
  border: 2.5px solid transparent;
  border-bottom-color: #06b6d4;
  animation: hub-spin 1.15s linear infinite reverse;
}

@keyframes hub-spin {
  to {
    transform: rotate(360deg);
  }
}

.hub-loading-copy h2 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
  color: #0f172a;
}

.hub-loading-copy p {
  margin: 4px 0 0;
  font-size: 13px;
  color: #64748b;
}

.skeleton-card {
  pointer-events: none;
  gap: 12px;
}

.sk-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
}

.sk-block {
  border-radius: 8px;
  background: linear-gradient(90deg, #f1f5f9 25%, #e2e8f0 50%, #f1f5f9 75%);
  background-size: 200% 100%;
  animation: hub-shimmer 1.4s ease-in-out infinite;
}

.sk-title {
  width: 56%;
  height: 20px;
}

.sk-pill {
  width: 68px;
  height: 20px;
  border-radius: 999px;
}

.sk-sub {
  width: 40%;
  height: 13px;
}

.sk-desc {
  width: 100%;
  height: 36px;
}

.sk-metrics {
  width: 100%;
  height: 46px;
  border-radius: 10px;
}

.sk-footer {
  padding-top: 10px;
  border-top: 1px solid #f1f5f9;
}

.sk-btn {
  width: 98px;
  height: 28px;
}

.sk-icons {
  width: 124px;
  height: 24px;
}

@keyframes hub-shimmer {
  0% {
    background-position: 200% 0;
  }
  100% {
    background-position: -200% 0;
  }
}

.empty-icon-wrap.error {
  background: #fef2f2;
  color: #dc2626;
}

.project-card.is-opening {
  border-color: #60a5fa;
  box-shadow: 0 10px 26px -6px rgba(37, 99, 235, 0.22);
}
</style>
