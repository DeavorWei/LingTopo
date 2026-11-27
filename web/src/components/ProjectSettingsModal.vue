<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="onDialogVisibilityChange"
    :title="initMode ? '项目初始化设置 — 规划区域与机房' : '项目设置'"
    width="760px"
    top="6vh"
    :close-on-click-modal="!initMode"
    destroy-on-close
  >
    <div v-if="initMode" class="init-banner">
      <strong>欢迎进入新项目！</strong>
      <span>
        建议先设置本项目的【区域】和【机房】（如 生产核心区 / 1F核心机房），后续上架设备、机柜规划与拓扑分组可直接选用。您也可以点击「跳过，稍后设置」，随时在工作台顶部「项目设置」中维护。
      </span>
    </div>

    <div v-loading="loadingData" class="settings-body">
      <el-tabs v-if="!initMode" v-model="activeTab" class="settings-tabs">
        <el-tab-pane label="区域与机房设置" name="space" />
        <el-tab-pane label="项目基础信息" name="meta" />
      </el-tabs>

      <!-- Tab 1: Regions & Rooms -->
      <div v-show="initMode || activeTab === 'space'" class="space-panel">
        <!-- Regions Section -->
        <section class="cfg-card">
          <div class="cfg-head">
            <div>
              <strong>1. 项目区域 (Region)</strong>
              <span class="cfg-sub">用于逻辑分区规划与跨区域主干统计</span>
            </div>
            <div class="preset-row">
              <span class="preset-lbl">快捷添加：</span>
              <el-button
                v-for="preset in regionPresets"
                :key="preset"
                size="small"
                plain
                :disabled="hasRegion(preset)"
                @click="quickAddRegion(preset)"
              >
                + {{ preset }}
              </el-button>
            </div>
          </div>

          <div class="add-row">
            <el-input
              v-model="newRegionInput"
              size="small"
              placeholder="输入自定义区域名称，如 生产核心区、办公接入区、DMZ区..."
              clearable
              @keyup.enter="addRegion"
            />
            <el-button size="small" type="primary" @click="addRegion">添加区域</el-button>
          </div>

          <div v-if="regionItems.length === 0" class="empty-hint">
            暂未配置区域，可使用上方快捷按钮或输入框添加。
          </div>
          <div v-else class="region-list">
            <div v-for="(item, idx) in regionItems" :key="item.uid" class="region-row">
              <el-input
                v-model="item.name"
                size="small"
                placeholder="区域名称"
                style="flex: 1"
                @change="onRegionNameEdited(item)"
              />
              <el-button
                size="small"
                :type="defaultRegion === item.name.trim() ? 'success' : 'default'"
                plain
                @click="toggleDefaultRegion(item.name.trim())"
              >
                {{ defaultRegion === item.name.trim() ? '★ 默认区域' : '设为默认' }}
              </el-button>
              <el-button size="small" type="danger" link @click="removeRegion(idx)">删除</el-button>
            </div>
          </div>
        </section>

        <!-- Rooms Section -->
        <section class="cfg-card">
          <div class="cfg-head">
            <div>
              <strong>2. 机房规划 (Room)</strong>
              <span class="cfg-sub">支持关联所属区域；重命名后自动同步到设备、机柜与连线</span>
            </div>
          </div>

          <div class="add-row">
            <el-input
              v-model="newRoomName"
              size="small"
              placeholder="机房名称，如 3F-A机房、1F弱电间..."
              style="flex: 1.2"
              clearable
              @keyup.enter="addRoom"
            />
            <el-select
              v-model="newRoomRegion"
              size="small"
              clearable
              filterable
              allow-create
              placeholder="关联区域 (选填)"
              style="flex: 1"
            >
              <el-option v-for="r in currentRegionNames" :key="r" :label="r" :value="r" />
            </el-select>
            <el-input
              v-model="newRoomRemark"
              size="small"
              placeholder="备注 (选填)"
              style="flex: 0.9"
              clearable
              @keyup.enter="addRoom"
            />
            <el-button size="small" type="primary" @click="addRoom">添加机房</el-button>
          </div>

          <el-table v-if="roomItems.length > 0" :data="roomItems" border size="small" max-height="220" style="margin-top: 8px">
            <el-table-column label="机房名称" min-width="170">
              <template #default="{ row }">
                <el-input v-model="row.name" size="small" placeholder="机房名称" />
              </template>
            </el-table-column>
            <el-table-column label="所属区域" min-width="160">
              <template #default="{ row }">
                <el-select
                  v-model="row.region"
                  size="small"
                  clearable
                  filterable
                  allow-create
                  placeholder="未指定"
                  style="width: 100%"
                >
                  <el-option v-for="r in currentRegionNames" :key="r" :label="r" :value="r" />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column label="备注" min-width="140">
              <template #default="{ row }">
                <el-input v-model="row.remark" size="small" placeholder="选填" />
              </template>
            </el-table-column>
            <el-table-column label="操作" width="145" align="center">
              <template #default="{ row, $index }">
                <el-button
                  link
                  size="small"
                  :type="defaultRoom === row.name.trim() ? 'success' : 'primary'"
                  @click="toggleDefaultRoom(row.name.trim())"
                >
                  {{ defaultRoom === row.name.trim() ? '★默认' : '设默认' }}
                </el-button>
                <el-button link size="small" type="danger" @click="removeRoom($index)">删除</el-button>
              </template>
            </el-table-column>
          </el-table>
          <div v-else class="empty-hint">
            暂未配置机房，请填写机房名称后点击「添加机房」。
          </div>
        </section>

        <!-- Default location summary -->
        <section class="default-strip">
          <span class="def-lbl">新建设备默认位置：</span>
          <el-select v-model="defaultRegion" size="small" clearable placeholder="不预设默认区域" style="width: 185px">
            <el-option v-for="r in currentRegionNames" :key="r" :label="r" :value="r" />
          </el-select>
          <el-select v-model="defaultRoom" size="small" clearable placeholder="不预设默认机房" style="width: 185px">
            <el-option v-for="rm in currentRoomNames" :key="rm" :label="rm" :value="rm" />
          </el-select>
        </section>
      </div>

      <!-- Tab 2: Project Basic Meta -->
      <div v-if="!initMode && activeTab === 'meta'" class="meta-panel">
        <el-form :model="metaForm" label-width="95px" @submit.prevent>
          <el-form-item label="项目名称" required>
            <el-input v-model="metaForm.name" placeholder="工程项目名称" />
          </el-form-item>
          <el-row :gutter="12">
            <el-col :span="12">
              <el-form-item label="项目编号">
                <el-input v-model="metaForm.project_code" placeholder="如 PRJ-2026-001" />
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="文档版本">
                <el-input v-model="metaForm.version" placeholder="v1.0" />
              </el-form-item>
            </el-col>
          </el-row>
          <el-row :gutter="12">
            <el-col :span="12">
              <el-form-item label="客户/单位">
                <el-input v-model="metaForm.customer" placeholder="选填，输出至 LLD 封皮" />
              </el-form-item>
            </el-col>
            <el-col :span="12">
              <el-form-item label="设计人">
                <el-input v-model="metaForm.author" placeholder="选填" />
              </el-form-item>
            </el-col>
          </el-row>
          <el-form-item label="项目备注">
            <el-input v-model="metaForm.description" type="textarea" :rows="3" placeholder="选填项目背景说明" />
          </el-form-item>
        </el-form>
      </div>
    </div>

    <template #footer>
      <template v-if="initMode">
        <el-button :loading="saving" @click="skipInitSetup">跳过，稍后设置</el-button>
        <el-button type="primary" :loading="saving" @click="saveSettings">保存并开始设计</el-button>
      </template>
      <template v-else>
        <el-button @click="$emit('update:modelValue', false)">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveSettings">保存项目设置</el-button>
      </template>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectSettings } from '@/types/models'

interface EditableRegion {
  uid: number
  originalName: string
  name: string
}

interface EditableRoom {
  uid: number
  originalName: string
  name: string
  region: string
  remark: string
}

const props = defineProps<{
  modelValue: boolean
  initMode?: boolean
  targetProjectId?: string
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved'): void
}>()

const store = useWorkspaceStore()
const activeTab = ref<'space' | 'meta'>('space')
const loadingData = ref(false)
const saving = ref(false)
let uidSeq = 1
let actionTakenInInit = false

const regionPresets = ['生产核心区', '业务汇聚区', '办公接入区', 'DMZ区', '灾备区']

const regionItems = ref<EditableRegion[]>([])
const roomItems = ref<EditableRoom[]>([])
const defaultRegion = ref('')
const defaultRoom = ref('')
const loadedSnapshot = ref<ProjectSettings | null>(null)

const newRegionInput = ref('')
const newRoomName = ref('')
const newRoomRegion = ref('')
const newRoomRemark = ref('')

const metaForm = reactive({
  name: '',
  project_code: '',
  customer: '',
  author: '',
  version: 'v1.0',
  description: ''
})

const effectivePid = computed(() => props.targetProjectId || store.currentProject?.id || '')

const currentRegionNames = computed(() => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const r of regionItems.value) {
    const n = r.name.trim()
    if (n && !seen.has(n)) {
      seen.add(n)
      out.push(n)
    }
  }
  return out
})

const currentRoomNames = computed(() => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const rm of roomItems.value) {
    const n = rm.name.trim()
    if (n && !seen.has(n)) {
      seen.add(n)
      out.push(n)
    }
  }
  return out
})

function hasRegion(name: string): boolean {
  return currentRegionNames.value.includes(name)
}

function quickAddRegion(name: string) {
  if (hasRegion(name)) return
  regionItems.value.push({ uid: uidSeq++, originalName: '', name })
}

function addRegion() {
  const val = newRegionInput.value.trim()
  if (!val) return
  if (hasRegion(val)) {
    ElMessage.warning(`区域 [${val}] 已存在`)
    return
  }
  regionItems.value.push({ uid: uidSeq++, originalName: '', name: val })
  newRegionInput.value = ''
}

function onRegionNameEdited(item: EditableRegion) {
  const trimmed = item.name.trim()
  if (!trimmed) return
  if (item.originalName && item.originalName !== trimmed) {
    // Also update room region dropdown bindings if they referenced the old name
    for (const rm of roomItems.value) {
      if (rm.region === item.originalName) {
        rm.region = trimmed
      }
    }
    if (defaultRegion.value === item.originalName) {
      defaultRegion.value = trimmed
    }
  }
}

function removeRegion(idx: number) {
  const [removed] = regionItems.value.splice(idx, 1)
  if (removed && defaultRegion.value === removed.name.trim()) {
    defaultRegion.value = ''
  }
}

function toggleDefaultRegion(name: string) {
  if (!name) return
  defaultRegion.value = defaultRegion.value === name ? '' : name
}

function addRoom() {
  const name = newRoomName.value.trim()
  if (!name) {
    ElMessage.warning('请输入机房名称')
    return
  }
  if (currentRoomNames.value.includes(name)) {
    ElMessage.warning(`机房 [${name}] 已存在`)
    return
  }
  const reg = newRoomRegion.value.trim()
  if (reg && !hasRegion(reg)) {
    regionItems.value.push({ uid: uidSeq++, originalName: '', name: reg })
  }
  roomItems.value.push({
    uid: uidSeq++,
    originalName: '',
    name,
    region: reg,
    remark: newRoomRemark.value.trim()
  })
  newRoomName.value = ''
  newRoomRemark.value = ''
}

function removeRoom(idx: number) {
  const [removed] = roomItems.value.splice(idx, 1)
  if (removed && defaultRoom.value === removed.name.trim()) {
    defaultRoom.value = ''
  }
}

function toggleDefaultRoom(name: string) {
  if (!name) return
  defaultRoom.value = defaultRoom.value === name ? '' : name
}

watch(
  () => props.modelValue,
  async (visible) => {
    if (!visible || !effectivePid.value) return
    actionTakenInInit = false
    activeTab.value = 'space'
    newRegionInput.value = ''
    newRoomName.value = ''
    newRoomRegion.value = ''
    newRoomRemark.value = ''
    loadingData.value = true
    try {
      const pid = effectivePid.value
      const [settings, proj] = await Promise.all([
        api.getProjectSettings(pid),
        props.initMode ? Promise.resolve(store.currentProject) : api.getProject(pid, false)
      ])
      loadedSnapshot.value = settings
      regionItems.value = (settings.regions || []).map((r) => ({
        uid: uidSeq++,
        originalName: r,
        name: r
      }))
      roomItems.value = (settings.rooms || []).map((rm) => ({
        uid: uidSeq++,
        originalName: rm.name,
        name: rm.name,
        region: rm.region || '',
        remark: rm.remark || ''
      }))
      defaultRegion.value = settings.default_region || ''
      defaultRoom.value = settings.default_room || ''

      if (proj) {
        metaForm.name = proj.name
        metaForm.project_code = proj.project_code
        metaForm.customer = proj.customer
        metaForm.author = proj.author
        metaForm.version = proj.version
        metaForm.description = proj.description
      }
    } catch (e: any) {
      ElMessage.error(`读取项目设置失败: ${e.message}`)
    } finally {
      loadingData.value = false
    }
  }
)

function buildRenames() {
  const regionRenames: Record<string, string> = {}
  for (const r of regionItems.value) {
    const cur = r.name.trim()
    if (r.originalName && cur && r.originalName !== cur) {
      regionRenames[r.originalName] = cur
    }
  }
  const roomRenames: Record<string, string> = {}
  for (const rm of roomItems.value) {
    const cur = rm.name.trim()
    if (rm.originalName && cur && rm.originalName !== cur) {
      roomRenames[rm.originalName] = cur
    }
  }
  return { regionRenames, roomRenames }
}

async function saveSettings() {
  if (!effectivePid.value) return
  if (!props.initMode && activeTab.value === 'meta' && !metaForm.name.trim()) {
    ElMessage.warning('项目名称不能为空')
    return
  }

  // Include any un-submitted text typed in the add inputs so user doesn't lose it on direct Save
  if (newRegionInput.value.trim()) {
    addRegion()
  }
  if (newRoomName.value.trim()) {
    addRoom()
  }

  const regions = currentRegionNames.value
  const seenRoom = new Set<string>()
  const rooms = roomItems.value
    .map((rm) => ({
      name: rm.name.trim(),
      region: rm.region.trim(),
      remark: rm.remark.trim()
    }))
    .filter((rm) => {
      if (!rm.name || seenRoom.has(rm.name)) return false
      seenRoom.add(rm.name)
      return true
    })

  const { regionRenames, roomRenames } = buildRenames()

  saving.value = true
  try {
    const pid = effectivePid.value
    const savedSettings = await api.updateProjectSettings(pid, {
      regions,
      rooms,
      default_region: defaultRegion.value,
      default_room: defaultRoom.value,
      setup_completed: true,
      region_renames: regionRenames,
      room_renames: roomRenames
    })
    if (!props.initMode && metaForm.name.trim()) {
      await api.updateProject(pid, {
        name: metaForm.name,
        project_code: metaForm.project_code,
        customer: metaForm.customer,
        author: metaForm.author,
        version: metaForm.version,
        description: metaForm.description
      })
    }
    if (store.currentProject?.id === pid) {
      store.projectSettings = savedSettings
      await Promise.all([store.reloadProjectAll(pid), store.refreshCurrentProjectMeta()])
    } else {
      await store.refreshProjects()
    }
    actionTakenInInit = true
    emit('saved')
    emit('update:modelValue', false)
    ElMessage.success(props.initMode ? '项目区域与机房初始化完成' : '项目设置已保存并同步')
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

async function skipInitSetup() {
  if (!effectivePid.value) {
    emit('update:modelValue', false)
    return
  }
  saving.value = true
  try {
    const pid = effectivePid.value
    const base = loadedSnapshot.value || {
      regions: [],
      rooms: [],
      default_region: '',
      default_room: '',
      setup_completed: true
    }
    const saved = await api.updateProjectSettings(pid, {
      ...base,
      setup_completed: true
    })
    if (store.currentProject?.id === pid) {
      store.projectSettings = saved
    }
    actionTakenInInit = true
    emit('update:modelValue', false)
    ElMessage.info('已跳过初始化设置，可随时在顶部「项目设置」中配置区域与机房')
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

function onDialogVisibilityChange(val: boolean) {
  if (!val && props.initMode && !actionTakenInInit) {
    void skipInitSetup()
    return
  }
  emit('update:modelValue', val)
}
</script>

<style scoped>
.init-banner {
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  border-radius: 6px;
  padding: 10px 14px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #1e3a8a;
  line-height: 1.5;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.settings-tabs {
  margin-bottom: 8px;
}
.space-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.cfg-card {
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 12px;
  background: #f8fafc;
}
.cfg-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 13.5px;
  color: #0f172a;
}
.cfg-sub {
  font-size: 11.5px;
  color: #64748b;
  margin-left: 8px;
}
.preset-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}
.preset-lbl {
  font-size: 11.5px;
  color: #64748b;
}
.add-row {
  display: flex;
  gap: 8px;
  align-items: center;
}
.empty-hint {
  margin-top: 8px;
  font-size: 12px;
  color: #94a3b8;
  text-align: center;
  padding: 10px;
  background: #ffffff;
  border-radius: 4px;
  border: 1px dashed #cbd5e1;
}
.region-list {
  margin-top: 8px;
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
  max-height: 165px;
  overflow-y: auto;
}
.region-row {
  display: flex;
  align-items: center;
  gap: 6px;
  background: #ffffff;
  padding: 5px 8px;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
}
.default-strip {
  display: flex;
  align-items: center;
  gap: 10px;
  background: #f1f5f9;
  padding: 8px 12px;
  border-radius: 6px;
}
.def-lbl {
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}
.meta-panel {
  padding: 6px 4px;
}
</style>
