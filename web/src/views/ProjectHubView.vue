<template>
  <div class="hub-page">
    <header class="hub-header">
      <div class="brand">
        <div class="brand-logo">LT</div>
        <div>
          <h1>LingTopo 网络拓扑与 LLD 自动化设计系统</h1>
          <p class="subtitle">
            项目级物理隔离 (<code>*.ltopo</code>) · 全局设备中心跨项目复用 · 数据目录：
            <code>{{ store.systemInfo?.data_root || './lingTopoData' }}</code>
          </p>
        </div>
      </div>
      <div class="header-actions">
        <el-button type="primary" plain @click="$emit('open-device-center')">
          全局设备中心 ({{ store.templates.length }} 款机型)
        </el-button>
        <el-button @click="triggerImportFile">导入 .ltopo 工程包</el-button>
        <input ref="importInputRef" type="file" accept=".ltopo,.db,.sqlite" style="display: none" @change="onImportFileSelected" />
        <el-button type="primary" @click="openCreateDialog">+ 新建工程项目</el-button>
        <el-button type="danger" plain @click="handleShutdown">安全退出服务</el-button>
      </div>
    </header>

    <main class="hub-main">
      <div v-if="store.projects.length === 0" class="empty-state">
        <h2>欢迎使用 LingTopo</h2>
        <p>每个工程项目在 <code>lingTopoData/projects/</code> 下拥有独立的数据库实例，互不干扰；在全局设备中心自定义的交换机/服务器可在所有项目中直接调用。</p>
        <div style="margin-top: 20px; display: flex; gap: 12px; justify-content: center">
          <el-button type="primary" size="large" @click="openCreateDialog">+ 创建第一个网络工程项目</el-button>
          <el-button size="large" @click="$emit('open-device-center')">浏览 / 自定义设备中心</el-button>
        </div>
      </div>

      <div v-else class="project-grid">
        <div v-for="p in store.projects" :key="p.id" class="project-card" @dblclick="store.openProject(p.id)">
          <div class="card-top">
            <div>
              <h3 class="proj-title">{{ p.name }}</h3>
              <span class="proj-code">{{ p.project_code || '未设编号' }} · {{ p.version }}</span>
            </div>
            <el-tag size="small" effect="plain">{{ p.customer || '通用项目' }}</el-tag>
          </div>

          <p class="proj-desc">{{ p.description || '点击“进入工作台”进行物理拓扑连线、机柜U位排布与6-Sheet LLD生成。' }}</p>

          <div class="proj-metrics">
            <div class="metric-pill">
              <span class="num">{{ p.device_count }}</span>
              <span class="lbl">台设备</span>
            </div>
            <div class="metric-pill">
              <span class="num">{{ p.link_count }}</span>
              <span class="lbl">条物理连线</span>
            </div>
            <div class="metric-meta">
              <div>设计人：{{ p.author || '-' }}</div>
              <div>更新：{{ p.updated_at || p.created_at }}</div>
            </div>
          </div>

          <div class="card-footer">
            <el-button type="primary" size="small" @click="store.openProject(p.id)">进入拓扑工作台</el-button>
            <div class="card-links">
              <el-button link size="small" @click="openProjectSettings(p)">区域/机房</el-button>
              <el-button link size="small" @click="openEditDialog(p)">编辑信息</el-button>
              <el-button link size="small" @click="handleClone(p)">克隆</el-button>
              <el-button link size="small" type="primary" @click="api.downloadProjectFile(p.id)">导出.ltopo</el-button>
              <el-button link size="small" type="danger" @click="handleDelete(p)">删除</el-button>
            </div>
          </div>
        </div>
      </div>
    </main>

    <!-- Create / Edit Project Modal -->
    <el-dialog v-model="projDialogVisible" :title="editingId ? '编辑项目信息' : '新建独立工程项目'" width="min(720px, 90vw)" top="5vh">
      <el-form :model="projForm" label-width="95px" @submit.prevent>
        <el-form-item label="项目名称" required>
          <el-input v-model="projForm.name" placeholder="如：某数据中心一期核心网络建设" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="项目编号">
              <el-input v-model="projForm.project_code" placeholder="如：PRJ-2026-001" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="文档版本">
              <el-input v-model="projForm.version" placeholder="v1.0" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="客户/单位">
              <el-input v-model="projForm.customer" placeholder="选填，输出至LLD封皮" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="设计人">
              <el-input v-model="projForm.author" placeholder="选填" />
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item label="项目备注">
          <el-input v-model="projForm.description" type="textarea" :rows="2" placeholder="选填项目背景说明" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="projDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="submitting" @click="submitProject">
          {{ editingId ? '保存修改' : '创建并进入工作台' }}
        </el-button>
      </template>
    </el-dialog>

    <ProjectSettingsModal
      v-model="settingsModalVisible"
      :target-project-id="settingsTargetId"
      @saved="store.refreshProjects()"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import ProjectSettingsModal from '@/components/ProjectSettingsModal.vue'
import type { ProjectRegistry } from '@/types/models'

defineEmits<{ (e: 'open-device-center'): void }>()

const store = useWorkspaceStore()
const importInputRef = ref<HTMLInputElement | null>(null)
const projDialogVisible = ref(false)
const submitting = ref(false)
const editingId = ref<string | null>(null)
const settingsModalVisible = ref(false)
const settingsTargetId = ref('')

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

function openCreateDialog() {
  editingId.value = null
  projForm.name = ''
  projForm.project_code = ''
  projForm.customer = ''
  projForm.author = ''
  projForm.version = 'v1.0'
  projForm.description = ''
  projDialogVisible.value = true
}

function openEditDialog(p: ProjectRegistry) {
  editingId.value = p.id
  projForm.name = p.name
  projForm.project_code = p.project_code
  projForm.customer = p.customer
  projForm.author = p.author
  projForm.version = p.version
  projForm.description = p.description
  projDialogVisible.value = true
}

async function submitProject() {
  if (!projForm.name.trim()) {
    ElMessage.warning('请填写项目名称')
    return
  }
  submitting.value = true
  try {
    if (editingId.value) {
      await api.updateProject(editingId.value, projForm)
      await store.refreshProjects()
      projDialogVisible.value = false
      ElMessage.success('项目信息已更新')
    } else {
      const created = await api.createProject(projForm)
      await store.refreshProjects()
      projDialogVisible.value = false
      await store.openProject(created.id)
    }
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    submitting.value = false
  }
}

async function handleClone(p: ProjectRegistry) {
  try {
    const { value } = await ElMessageBox.prompt('请输入克隆后的新项目名称：', '克隆独立项目', {
      inputValue: `${p.name} (副本)`,
      confirmButtonText: '克隆',
      cancelButtonText: '取消'
    })
    await api.cloneProject(p.id, value)
    await store.refreshProjects()
    ElMessage.success('项目已克隆')
  } catch {
    // cancelled
  }
}

async function handleDelete(p: ProjectRegistry) {
  try {
    await ElMessageBox.confirm(
      `确定永久删除项目 [${p.name}] 及其独立数据库文件 (${p.db_filename}) 吗？此操作不可恢复！`,
      '删除项目警告',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
    )
    await api.deleteProject(p.id)
    await store.refreshProjects()
    ElMessage.success('项目已删除')
  } catch {
    // cancelled
  }
}

function triggerImportFile() {
  importInputRef.value?.click()
}

async function onImportFileSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    const res = await api.importProjectFile(file, '', true)
    await store.refreshProjects()
    await store.refreshDeviceCenter()
    const syncMsg = res.synced_custom_templates > 0 ? `（已自动同步 ${res.synced_custom_templates} 款自定义设备型号至本机设备中心）` : ''
    ElMessage.success(`成功导入项目 [${res.project.name}]${syncMsg}`)
  } catch (e: any) {
    ElMessage.error(e.message)
  }
}

async function handleShutdown() {
  try {
    await ElMessageBox.confirm('确定关闭本地 LingTopo 服务进程吗？所有数据已实时保存在本地 SQLite 中。', '安全退出服务', {
      type: 'info'
    })
    await api.shutdownSystem()
    ElMessage.success('本地服务已安全关闭，现在可以关闭此浏览器标签页。')
  } catch {
    // cancelled
  }
}
</script>

<style scoped>
.hub-page {
  min-height: 100vh;
  background: #f1f5f9;
  display: flex;
  flex-direction: column;
}
.hub-header {
  background: #0f172a;
  color: #f8fafc;
  padding: 18px 32px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.2);
}
.brand {
  display: flex;
  align-items: center;
  gap: 14px;
}
.brand-logo {
  width: 44px;
  height: 44px;
  border-radius: 10px;
  background: linear-gradient(135deg, #2563eb, #06b6d4);
  display: flex;
  align-items: center;
  justify-content: center;
  font-weight: 800;
  font-size: 18px;
  letter-spacing: 1px;
}
.brand h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 700;
}
.subtitle {
  margin: 4px 0 0;
  font-size: 12px;
  color: #94a3b8;
}
.subtitle code {
  color: #38bdf8;
}
.header-actions {
  display: flex;
  gap: 10px;
}
.hub-main {
  flex: 1;
  max-width: 1360px;
  width: 100%;
  margin: 0 auto;
  padding: 28px 32px;
}
.empty-state {
  background: #ffffff;
  border-radius: 12px;
  padding: 64px 32px;
  text-align: center;
  border: 1px dashed #cbd5e1;
  margin-top: 32px;
}
.empty-state h2 {
  margin: 0 0 12px;
  color: #0f172a;
}
.empty-state p {
  color: #475569;
  max-width: 680px;
  margin: 0 auto;
  line-height: 1.6;
}
.project-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(380px, 1fr));
  gap: 20px;
}
.project-card {
  background: #ffffff;
  border-radius: 10px;
  border: 1px solid #e2e8f0;
  padding: 20px;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  transition: all 0.2s ease;
}
.project-card:hover {
  border-color: #3b82f6;
  box-shadow: 0 8px 20px rgba(37, 99, 235, 0.08);
  transform: translateY(-2px);
}
.card-top {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 8px;
}
.proj-title {
  margin: 0;
  font-size: 17px;
  color: #0f172a;
}
.proj-code {
  font-size: 12px;
  color: #64748b;
}
.proj-desc {
  font-size: 13px;
  color: #475569;
  margin: 12px 0;
  min-height: 36px;
  line-height: 1.5;
}
.proj-metrics {
  display: flex;
  align-items: center;
  gap: 12px;
  background: #f8fafc;
  padding: 10px 12px;
  border-radius: 6px;
  margin-bottom: 14px;
}
.metric-pill {
  display: flex;
  align-items: baseline;
  gap: 4px;
  padding-right: 12px;
  border-right: 1px solid #e2e8f0;
}
.metric-pill .num {
  font-size: 18px;
  font-weight: 700;
  color: #1d4ed8;
}
.metric-pill .lbl {
  font-size: 12px;
  color: #64748b;
}
.metric-meta {
  font-size: 11px;
  color: #64748b;
  line-height: 1.4;
}
.card-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding-top: 10px;
  border-top: 1px solid #f1f5f9;
}
.card-links {
  display: flex;
  gap: 4px;
}
</style>
