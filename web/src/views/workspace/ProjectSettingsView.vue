<template>
  <div class="settings-view">
    <!-- 44px Header Bar -->
    <header class="st-toolbar">
      <div class="st-pills">
        <button
          v-for="tab in subTabs"
          :key="tab.key"
          class="st-pill"
          :class="{ active: activeTab === tab.key }"
          @click="activeTab = tab.key"
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="st-actions">
        <n-button size="small" secondary :disabled="saving" @click="loadSettingsData">刷新同步</n-button>
        <n-button size="small" type="primary" :loading="saving" :disabled="loadingData || saving || !settingsReady" @click="saveAllSettings">
          保存本项目配置
        </n-button>
      </div>
    </header>

    <n-spin :show="loadingData" class="st-spin-wrap">
      <div class="st-body">
        <!-- Tab 1: Project Meta & Integrated Title Block -->
        <div v-if="activeTab === 'meta'" class="st-stack">
          <section class="cfg-card">
            <div class="cfg-head">
              <strong>工程项目基础信息</strong>
              <span class="preset-lbl">同步展示于工作台顶栏与 LLD 封面</span>
            </div>
            <n-form :model="metaForm" label-placement="top" size="small">
              <n-grid :cols="2" :x-gap="16">
                <n-form-item-gi label="项目名称" required :span="2">
                  <n-input v-model:value="metaForm.name" placeholder="工程项目名称" />
                </n-form-item-gi>
                <n-form-item-gi label="项目编号">
                  <n-input v-model:value="metaForm.project_code" placeholder="如 PRJ-2026-001" />
                </n-form-item-gi>
                <n-form-item-gi label="文档版本">
                  <n-input v-model:value="metaForm.version" placeholder="v2.0" />
                </n-form-item-gi>
                <n-form-item-gi label="客户 / 单位">
                  <n-input v-model:value="metaForm.customer" placeholder="选填，输出至 LLD 封皮" />
                </n-form-item-gi>
                <n-form-item-gi label="设计人">
                  <n-input v-model:value="metaForm.author" placeholder="选填" />
                </n-form-item-gi>
                <n-form-item-gi label="项目备注" :span="2" :show-feedback="false">
                  <n-input v-model:value="metaForm.description" type="textarea" :rows="2" placeholder="选填项目背景说明" />
                </n-form-item-gi>
              </n-grid>
            </n-form>
          </section>

          <section class="cfg-card">
            <div class="cfg-head">
              <strong>工程出图图签与单位 Logo（自动应用至拓扑图及机柜立面 PDF/SVG）</strong>
              <div class="tb-quick-btns">
                <n-button size="tiny" secondary :loading="busyTb === 'load'" :disabled="loadingData || saving || !!busyTb || !settingsReady" @click="loadGlobalTitleBlock">
                  载入全局默认
                </n-button>
                <n-button size="tiny" secondary :loading="busyTb === 'save_global'" :disabled="loadingData || saving || !!busyTb || !settingsReady" @click="saveAsGlobalTitleBlock">
                  存为全局默认
                </n-button>
                <n-button size="tiny" type="primary" :loading="saving" :disabled="loadingData || saving || !settingsReady" @click="saveAllSettings">
                  保存本项目配置
                </n-button>
              </div>
            </div>

            <n-form :model="tbForm" label-placement="top" size="small">
              <n-grid :cols="2" :x-gap="16">
                <n-form-item-gi label="承建/设计单位名称">
                  <n-input v-model:value="tbForm.company" placeholder="如：某某系统集成有限公司" />
                </n-form-item-gi>
                <n-form-item-gi label="图纸默认标题">
                  <n-input v-model:value="tbForm.drawing_title" placeholder="如：核心网物理拓扑图" />
                </n-form-item-gi>
                <n-form-item-gi label="图号 (Drawing No.)">
                  <n-input v-model:value="tbForm.drawing_no" placeholder="如：NET-LLD-001" />
                </n-form-item-gi>
                <n-form-item-gi label="出图日期（留空则自动使用当天）">
                  <n-input v-model:value="tbForm.date" placeholder="YYYY-MM-DD" />
                </n-form-item-gi>
                <n-form-item-gi label="设计人 (Designer)">
                  <n-input v-model:value="tbForm.designer" placeholder="姓名" />
                </n-form-item-gi>
                <n-form-item-gi label="校核人 (Reviewer)">
                  <n-input v-model:value="tbForm.reviewer" placeholder="姓名" />
                </n-form-item-gi>
                <n-form-item-gi label="审核/批准人 (Approver)">
                  <n-input v-model:value="tbForm.approver" placeholder="姓名" />
                </n-form-item-gi>
                <n-form-item-gi label="单位 Logo 图片（≤ 512KB PNG/JPG/WebP）">
                  <div class="logo-row">
                    <n-button size="small" secondary @click="logoInputRef?.click()">上传 Logo</n-button>
                    <n-button v-if="tbForm.logo_data_url" size="small" text type="error" @click="removeLogo">
                      清除
                    </n-button>
                    <img v-if="tbForm.logo_data_url" :src="tbForm.logo_data_url" class="logo-preview" alt="logo" />
                    <input
                      ref="logoInputRef"
                      type="file"
                      accept="image/png,image/jpeg,image/webp"
                      style="display: none"
                      @change="onLogoFileChange"
                    />
                  </div>
                </n-form-item-gi>
              </n-grid>
            </n-form>
          </section>
        </div>

        <!-- Tab 2: Regions, Rooms & Default Rack U -->
        <div v-else-if="activeTab === 'space'" class="st-stack">
          <section class="cfg-card">
            <div class="cfg-head">
              <strong>1. 项目区域 (Region · 修改名称自动级联迁出区域内机柜与设备)</strong>
              <div class="preset-row">
                <span class="preset-lbl">快捷添加：</span>
                <n-button
                  v-for="preset in regionPresets"
                  :key="preset"
                  size="tiny"
                  secondary
                  :disabled="hasRegion(preset)"
                  @click="quickAddRegion(preset)"
                >
                  + {{ preset }}
                </n-button>
              </div>
            </div>

            <div class="add-row">
              <n-input
                v-model:value="newRegionInput"
                size="small"
                placeholder="输入自定义区域名称，如 生产核心区、办公接入区、DMZ区..."
                clearable
                @keyup.enter="addRegion"
              />
              <n-button size="small" type="primary" @click="addRegion">添加区域</n-button>
            </div>

            <div v-if="regionItems.length === 0" class="empty-hint">
              暂未配置区域，可使用上方快捷按钮或输入框添加。
            </div>
            <div v-else class="region-list">
              <div v-for="(item, idx) in regionItems" :key="item.uid" class="region-row">
                <n-input
                  v-model:value="item.name"
                  :disabled="saving || loadingData"
                  size="small"
                  placeholder="区域名称"
                  style="flex: 1"
                  @update:value="() => onRegionNameEdited(item)"
                />
                <n-button
                  size="tiny"
                  :type="defaultRegion === item.name.trim() ? 'success' : 'default'"
                  secondary
                  @click="toggleDefaultRegion(item.name.trim())"
                >
                  {{ defaultRegion === item.name.trim() ? '★ 默认区域' : '设为默认' }}
                </n-button>
                <n-button size="tiny" type="error" text @click="removeRegion(idx)">删除</n-button>
              </div>
            </div>
          </section>

          <section class="cfg-card">
            <div class="cfg-head">
              <strong>2. 机房规划 (Room · 修改机房名称自动重算连线跨机房标签)</strong>
            </div>

            <div class="add-row">
              <n-input
                v-model:value="newRoomName"
                size="small"
                placeholder="机房名称，如 3F-A机房、1F弱电间..."
                style="flex: 1.2"
                clearable
                @keyup.enter="addRoom"
              />
              <n-select
                v-model:value="newRoomRegion"
                :options="regionSelectOptions"
                size="small"
                clearable
                filterable
                tag
                placeholder="关联区域 (选填)"
                style="flex: 1"
              />
              <n-input
                v-model:value="newRoomRemark"
                size="small"
                placeholder="备注 (选填)"
                style="flex: 0.9"
                clearable
                @keyup.enter="addRoom"
              />
              <n-button size="small" type="primary" @click="addRoom">添加机房</n-button>
            </div>

            <n-data-table
              v-if="roomItems.length > 0"
              :columns="roomColumns"
              :data="roomItems"
              :row-key="(r: EditableRoom) => r.uid"
              size="small"
              :bordered="true"
              :max-height="260"
              style="margin-top: 10px"
            />
            <div v-else class="empty-hint">
              暂未配置机房，请填写机房名称后点击「添加机房」。
            </div>
          </section>

          <section class="cfg-card">
            <div class="cfg-head">
              <strong>3. 项目默认机柜 U 高 (Rack U Height)</strong>
              <span class="preset-lbl">更改默认 U 高时仅同步原默认机柜，保留单独定制机柜</span>
            </div>
            <RackUHeightPicker v-model="defaultRackU" />
            <div class="rack-u-sync-row">
              <n-checkbox v-model:checked="applyRackUToAll">
                同时强制覆盖已单独定制过 U 高的机柜（统一重置为 {{ defaultRackU }}U）
              </n-checkbox>
            </div>
          </section>

          <section class="default-strip">
            <span class="def-lbl">新建设备默认位置：</span>
            <n-select
              v-model:value="defaultRegion"
              :options="regionSelectOptions"
              size="small"
              clearable
              placeholder="不预设默认区域"
              style="width: 210px"
            />
            <n-select
              v-model:value="defaultRoom"
              :options="roomSelectOptions"
              size="small"
              clearable
              placeholder="不预设默认机房"
              style="width: 210px"
            />
          </section>
        </div>

        <!-- Tab: Allowed Device Models & Optic Modules -->
        <div v-else-if="activeTab === 'catalog'" class="st-stack">
          <ProjectCatalogSettingsPanel
            v-model:selected-template-ids="selectedTemplateIds"
            v-model:selected-optic-models="selectedOpticModels"
            :template-restricted="templateScopeRestricted && !resetTemplateScope"
            :optic-restricted="opticScopeRestricted && !resetOpticScope"
            :used-template-counts="usedTemplateCounts"
            @touch-templates="onTouchTemplates"
            @touch-optics="onTouchOptics"
            @reset-template-scope="onResetTemplateScope"
            @reset-optic-scope="onResetOpticScope"
          />
        </div>

        <!-- Tab 3: Management Subnet, Cable Standards & Hostname Regex -->
        <div v-else-if="activeTab === 'rules'" class="st-stack">
          <section class="cfg-card">
            <div class="cfg-head">
              <strong>管理网段规划</strong>
              <span class="preset-lbl">用于 R-16 网段核查；批量自动分配管理 IP 请在「设备管理 (Alt+2)」中预览执行</span>
            </div>
            <div class="add-row">
              <n-input
                v-model:value="mgmtSubnetCIDR"
                size="small"
                clearable
                placeholder="例如：10.10.0.0/24"
                style="flex: 1"
              />
              <n-button size="small" secondary @click="void store.navigateToView('devices')">
                前往设备管理分配 IP →
              </n-button>
            </div>
          </section>

          <section class="cfg-card">
            <div class="cfg-head">
              <strong>线缆采购标准长度归整</strong>
              <n-switch v-model:value="autoRoundCableLength" size="small">
                <template #checked>BOM 自动向上归整至标准规格</template>
                <template #unchecked>按规划实际长度汇总</template>
              </n-switch>
            </div>
            <n-grid :cols="3" :x-gap="12" :y-gap="8">
              <n-form-item-gi label="DAC 高速铜缆 (m)" :show-feedback="false">
                <n-input v-model:value="stdLengthsText.dac" size="small" placeholder="1,2,3,5,7" />
              </n-form-item-gi>
              <n-form-item-gi label="AOC 有源光缆 (m)" :show-feedback="false">
                <n-input v-model:value="stdLengthsText.aoc" size="small" placeholder="3,5,7,10,15,20,30" />
              </n-form-item-gi>
              <n-form-item-gi label="专用堆叠线 (m)" :show-feedback="false">
                <n-input v-model:value="stdLengthsText.stack_cable" size="small" placeholder="1,2,3,5" />
              </n-form-item-gi>
              <n-form-item-gi label="光纤跳线 (m)" :show-feedback="false">
                <n-input v-model:value="stdLengthsText.fiber" size="small" placeholder="1,2,3,5,7,10,15,20,30,50,80,100" />
              </n-form-item-gi>
              <n-form-item-gi label="网线 / Console (m)" :span="2" :show-feedback="false">
                <n-input v-model:value="stdLengthsText.copper" size="small" placeholder="1,2,3,5,10,15,20,30,50" />
              </n-form-item-gi>
            </n-grid>
          </section>

          <section class="cfg-card">
            <div class="cfg-head">
              <strong>设备主机名命名规范正则 (R-18)</strong>
              <span class="preset-lbl">留空则不校验主机名格式</span>
            </div>
            <n-input
              v-model:value="hostnameRegex"
              size="small"
              clearable
              placeholder="例如：^[A-Z0-9]+-[A-Za-z0-9-]+$"
            />
          </section>
        </div>

        <!-- Tab 4: Health Check Rule Toggles -->
        <div v-else class="st-stack">
          <section class="cfg-card">
            <div class="cfg-head">
              <strong>设计合规自检规则开关（{{ healthRuleCatalog.length }} 项交付体检）</strong>
              <n-button size="tiny" secondary type="primary" @click="void store.openHealthPanel()">
                打开右侧自检侧栏 (Alt+H) →
              </n-button>
            </div>
            <div class="rule-hint">取消勾选即在当前工程项目中关闭对应规则的实时扫描告警；修改后点击右上角「保存本项目配置」生效。</div>
            <div class="rule-grid">
              <label v-for="rule in healthRuleCatalog" :key="rule.id" class="rule-check-item">
                <n-checkbox
                  :checked="!disabledHealthRules.includes(rule.id)"
                  @update:checked="(checked: boolean) => toggleHealthRule(rule.id, checked)"
                >
                  <span class="rule-id-code">{{ rule.id }}</span>
                  <span>{{ rule.label }}</span>
                  <span class="rule-sev" :class="rule.severity">{{ rule.sevLabel }}</span>
                </n-checkbox>
              </label>
            </div>
          </section>
        </div>
      </div>
    </n-spin>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, h } from 'vue'
import {
  NSpin,
  NButton,
  NInput,
  NSelect,
  NDataTable,
  NForm,
  NFormItemGi,
  NGrid,
  NCheckbox,
  NSwitch,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import RackUHeightPicker from '@/components/RackUHeightPicker.vue'
import ProjectCatalogSettingsPanel from '@/components/ProjectCatalogSettingsPanel.vue'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import type { TitleBlockConfig } from '@/types/models'
import { healthRuleCatalog } from '@/utils/health_rules'

interface EditableRegion {
  uid: number
  originalName: string
  prevName: string
  name: string
}

interface EditableRoom {
  uid: number
  originalName: string
  prevName: string
  name: string
  region: string | null
  remark: string
}

const store = useWorkspaceStore()
const message = useMessage()

const subTabs = [
  { key: 'meta' as const, label: '基础信息与工程图签' },
  { key: 'space' as const, label: '区域、机房与默认机柜' },
  { key: 'catalog' as const, label: '设备与光模块' },
  { key: 'rules' as const, label: '网段、线缆规格与命名正则' },
  { key: 'health' as const, label: '自检规则开关' }
]
const { settingsTab: activeTab } = storeToRefs(useNavigationStore())

const loadingData = ref(false)
const saving = ref(false)
let loadSeq = 0
let logoSeq = 0
const loadedPid = ref('')
const settingsReady = computed(() => !!loadedPid.value && loadedPid.value === store.currentProject?.id)
const busyTb = ref('')
const logoInputRef = ref<HTMLInputElement | null>(null)
let uidSeq = 1

const regionPresets = ['生产核心区', '业务汇聚区', '办公接入区', 'DMZ区', '灾备区']

const metaForm = reactive({
  name: '',
  project_code: '',
  customer: '',
  author: '',
  version: 'v2.0',
  description: ''
})

const tbForm = reactive<TitleBlockConfig>({
  company: '',
  designer: '',
  reviewer: '',
  approver: '',
  drawing_title: '',
  drawing_no: '',
  date: '',
  logo_data_url: ''
})

const regionItems = ref<EditableRegion[]>([])
const roomItems = ref<EditableRoom[]>([])
const defaultRegion = ref<string | null>(null)
const defaultRoom = ref<string | null>(null)
const defaultRackU = ref<number>(42)
const applyRackUToAll = ref<boolean>(false)

const newRegionInput = ref('')
const newRoomName = ref('')
const newRoomRegion = ref<string | null>(null)
const newRoomRemark = ref('')

const disabledHealthRules = ref<string[]>([])
const hostnameRegex = ref('')
const mgmtSubnetCIDR = ref('')
const autoRoundCableLength = ref(false)
const selectedTemplateIds = ref<string[]>([])
const selectedOpticModels = ref<string[]>([])
const templateScopeRestricted = ref(false)
const opticScopeRestricted = ref(false)
const catalogTemplatesTouched = ref(false)
const catalogOpticsTouched = ref(false)
const resetTemplateScope = ref(false)
const resetOpticScope = ref(false)

const usedTemplateCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const d of store.devices) {
    if (!d.template_id) continue
    counts[d.template_id] = (counts[d.template_id] || 0) + 1
  }
  return counts
})

function onTouchTemplates() {
  catalogTemplatesTouched.value = true
  resetTemplateScope.value = false
  templateScopeRestricted.value = true
}
function onTouchOptics() {
  catalogOpticsTouched.value = true
  resetOpticScope.value = false
  opticScopeRestricted.value = true
}
function onResetTemplateScope() {
  resetTemplateScope.value = true
  catalogTemplatesTouched.value = false
  templateScopeRestricted.value = false
  selectedTemplateIds.value = store.templates.filter((t) => t.is_builtin).map((t) => t.id)
}
function onResetOpticScope() {
  resetOpticScope.value = true
  catalogOpticsTouched.value = false
  opticScopeRestricted.value = false
  selectedOpticModels.value = store.opticModules.filter((om) => om.is_builtin).map((om) => om.model)
}
const stdLengthsText = reactive<Record<string, string>>({
  dac: '1,2,3,5,7',
  aoc: '3,5,7,10,15,20,30',
  stack_cable: '1,2,3,5',
  fiber: '1,2,3,5,7,10,15,20,30,50,80,100',
  copper: '1,2,3,5,10,15,20,30,50'
})

function parseLengthNums(raw: string): number[] {
  return raw
    .split(/[,，\s]+/)
    .map((x) => Number(x.trim()))
    .filter((n) => !Number.isNaN(n) && n > 0)
    .sort((a, b) => a - b)
}

function toggleHealthRule(ruleId: string, enabled: boolean) {
  const idx = disabledHealthRules.value.indexOf(ruleId)
  if (enabled && idx >= 0) disabledHealthRules.value.splice(idx, 1)
  else if (!enabled && idx < 0) disabledHealthRules.value.push(ruleId)
}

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

const regionSelectOptions = computed(() => currentRegionNames.value.map((r) => ({ label: r, value: r })))
const roomSelectOptions = computed(() => currentRoomNames.value.map((rm) => ({ label: rm, value: rm })))

function hasRegion(name: string): boolean {
  return currentRegionNames.value.includes(name)
}

function quickAddRegion(name: string) {
  if (hasRegion(name)) return
  regionItems.value.push({ uid: uidSeq++, originalName: '', prevName: name, name })
}

function addRegion() {
  const val = newRegionInput.value.trim()
  if (!val) return
  if (hasRegion(val)) {
    message.warning(`区域 [${val}] 已存在`)
    return
  }
  regionItems.value.push({ uid: uidSeq++, originalName: '', prevName: val, name: val })
  newRegionInput.value = ''
}

function onRegionNameEdited(item: EditableRegion) {
  const trimmed = item.name.trim()
  if (!trimmed) return
  if (item.prevName && item.prevName !== trimmed) {
    for (const rm of roomItems.value) {
      if (rm.region === item.prevName) rm.region = trimmed
    }
    if (defaultRegion.value === item.prevName) defaultRegion.value = trimmed
  }
  item.prevName = trimmed
}

function removeRegion(idx: number) {
  const [removed] = regionItems.value.splice(idx, 1)
  if (removed && defaultRegion.value === removed.name.trim()) defaultRegion.value = null
}

function toggleDefaultRegion(name: string) {
  if (!name) return
  defaultRegion.value = defaultRegion.value === name ? null : name
}

function addRoom() {
  const name = newRoomName.value.trim()
  if (!name) {
    message.warning('请输入机房名称')
    return
  }
  if (currentRoomNames.value.includes(name)) {
    message.warning(`机房 [${name}] 已存在`)
    return
  }
  const reg = (newRoomRegion.value || '').trim()
  if (reg && !hasRegion(reg)) {
    regionItems.value.push({ uid: uidSeq++, originalName: '', prevName: reg, name: reg })
  }
  roomItems.value.push({
    uid: uidSeq++,
    originalName: '',
    prevName: name,
    name,
    region: reg || null,
    remark: newRoomRemark.value.trim()
  })
  newRoomName.value = ''
  newRoomRemark.value = ''
}

function removeRoom(idx: number) {
  const [removed] = roomItems.value.splice(idx, 1)
  if (removed && defaultRoom.value === removed.name.trim()) defaultRoom.value = null
}

function toggleDefaultRoom(name: string) {
  if (!name) return
  defaultRoom.value = defaultRoom.value === name ? null : name
}

const roomColumns = computed<DataTableColumns<EditableRoom>>(() => [
  {
    title: '机房名称',
    key: 'name',
    minWidth: 165,
    render: (row) =>
      h(NInput, {
        value: row.name,
        disabled: saving.value || loadingData.value,
        size: 'small',
        placeholder: '机房名称',
        'onUpdate:value': (v: string) => {
          row.name = v
        }
      })
  },
  {
    title: '所属区域',
    key: 'region',
    minWidth: 165,
    render: (row) =>
      h(NSelect, {
        value: row.region,
        options: regionSelectOptions.value,
        size: 'small',
        clearable: true,
        filterable: true,
        tag: true,
        placeholder: '未指定',
        'onUpdate:value': (v: string | null) => {
          row.region = v
        }
      })
  },
  {
    title: '备注',
    key: 'remark',
    minWidth: 140,
    render: (row) =>
      h(NInput, {
        value: row.remark,
        size: 'small',
        placeholder: '选填',
        'onUpdate:value': (v: string) => {
          row.remark = v
        }
      })
  },
  {
    title: '操作',
    key: 'actions',
    width: 145,
    align: 'center',
    render: (row, index) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(
          NButton,
          {
            text: true,
            size: 'small',
            type: defaultRoom.value === row.name.trim() ? 'success' : 'primary',
            onClick: () => toggleDefaultRoom(row.name.trim())
          },
          { default: () => (defaultRoom.value === row.name.trim() ? '★默认' : '设默认') }
        ),
        h(
          NButton,
          {
            text: true,
            size: 'small',
            type: 'error',
            onClick: () => removeRoom(index)
          },
          { default: () => '删除' }
        )
      ])
  }
])

function removeLogo() {
  ++logoSeq
  tbForm.logo_data_url = ''
}

function onLogoFileChange(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  const seq = ++logoSeq
  const pid = store.currentProject?.id
  const session = loadSeq
  if (!file || loadingData.value || !settingsReady.value) return
  const isCurrent = () => pid === store.currentProject?.id && session === loadSeq && seq === logoSeq
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) {
    message.warning('Logo 仅支持 PNG、JPG 或 WebP 图片')
    return
  }
  if (file.size > 512 * 1024) {
    message.warning('Logo 图片体积不能超过 512KB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    if (!isCurrent()) return
    if (typeof reader.result !== 'string' || !/^data:image\/(png|jpeg|webp);base64,/i.test(reader.result)) {
      message.warning('Logo 图片格式无效')
      return
    }
    tbForm.logo_data_url = reader.result
  }
  reader.onerror = () => {
    if (isCurrent()) message.error('读取 Logo 图片失败，请重试')
  }
  reader.readAsDataURL(file)
}

async function loadGlobalTitleBlock() {
  if (loadingData.value || saving.value || busyTb.value || !settingsReady.value) return
  const logoRequest = ++logoSeq
  const pid = store.currentProject?.id
  const seq = loadSeq
  const isCurrent = () => pid === store.currentProject?.id && seq === loadSeq
  busyTb.value = 'load'
  try {
    const cfg = await api.getGlobalTitleBlock()
    if (!isCurrent()) return
    tbForm.company = cfg.company || ''
    tbForm.designer = cfg.designer || ''
    tbForm.reviewer = cfg.reviewer || ''
    tbForm.approver = cfg.approver || ''
    tbForm.drawing_title = cfg.drawing_title || ''
    tbForm.drawing_no = cfg.drawing_no || ''
    tbForm.date = cfg.date || ''
    if (logoRequest === logoSeq) tbForm.logo_data_url = cfg.logo_data_url || ''
    message.success('已载入全局默认工程图签')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '读取全局默认图签失败')
  } finally {
    busyTb.value = ''
  }
}

async function saveAsGlobalTitleBlock() {
  if (loadingData.value || saving.value || busyTb.value || !settingsReady.value) return
  const pid = store.currentProject?.id
  const seq = loadSeq
  const isCurrent = () => pid === store.currentProject?.id && seq === loadSeq
  busyTb.value = 'save_global'
  try {
    await api.saveGlobalTitleBlock({ ...tbForm })
    if (!isCurrent()) return
    message.success('当前图签已保存为全局默认（新建工程将自动继承）')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '保存全局默认图签失败')
  } finally {
    busyTb.value = ''
  }
}

async function loadSettingsData() {
  const pid = store.currentProject?.id
  const seq = ++loadSeq
  loadedPid.value = ''
  loadingData.value = !!pid
  if (!pid) return
  const isCurrent = () => pid === store.currentProject?.id && seq === loadSeq
  try {
    const [settings, proj] = await Promise.all([api.getProjectSettings(pid), api.getProject(pid, false)])
    if (!isCurrent()) return
    regionItems.value = (settings.regions || []).map((r) => ({ uid: uidSeq++, originalName: r, prevName: r, name: r }))
    roomItems.value = (settings.rooms || []).map((rm) => ({
      uid: uidSeq++,
      originalName: rm.name,
      prevName: rm.name,
      name: rm.name,
      region: rm.region || null,
      remark: rm.remark || ''
    }))
    defaultRegion.value = settings.default_region || null
    defaultRoom.value = settings.default_room || null
    defaultRackU.value = settings.default_rack_u || 42
    applyRackUToAll.value = false
    disabledHealthRules.value = [...(settings.health_disabled_rules || [])]
    hostnameRegex.value = settings.hostname_regex || ''
    mgmtSubnetCIDR.value = settings.mgmt_subnet_cidr || ''
    autoRoundCableLength.value = !!settings.auto_round_cable_length
    templateScopeRestricted.value = Boolean(settings.template_scope_restricted)
    opticScopeRestricted.value = Boolean(settings.optic_scope_restricted)
    selectedTemplateIds.value = settings.allowed_template_ids?.length
      ? [...settings.allowed_template_ids]
      : settings.template_scope_restricted
        ? []
        : store.templates.filter((t) => t.is_builtin).map((t) => t.id)
    selectedOpticModels.value = settings.allowed_optic_models?.length
      ? [...settings.allowed_optic_models]
      : settings.optic_scope_restricted
        ? []
        : store.opticModules.filter((om) => om.is_builtin).map((om) => om.model)
    catalogTemplatesTouched.value = false
    catalogOpticsTouched.value = false
    resetTemplateScope.value = false
    resetOpticScope.value = false

    const std = settings.standard_cable_lengths || {}
    stdLengthsText.dac = (std.dac?.length ? std.dac : [1, 2, 3, 5, 7]).join(',')
    stdLengthsText.aoc = (std.aoc?.length ? std.aoc : [3, 5, 7, 10, 15, 20, 30]).join(',')
    stdLengthsText.stack_cable = (std.stack_cable?.length ? std.stack_cable : [1, 2, 3, 5]).join(',')
    stdLengthsText.fiber = (std.fiber?.length ? std.fiber : [1, 2, 3, 5, 7, 10, 15, 20, 30, 50, 80, 100]).join(',')
    stdLengthsText.copper = (std.copper?.length ? std.copper : [1, 2, 3, 5, 10, 15, 20, 30, 50]).join(',')

    const tb = settings.title_block
    tbForm.company = tb?.company || ''
    tbForm.designer = tb?.designer || proj?.author || ''
    tbForm.reviewer = tb?.reviewer || ''
    tbForm.approver = tb?.approver || ''
    tbForm.drawing_title = tb?.drawing_title || ''
    tbForm.drawing_no = tb?.drawing_no || ''
    tbForm.date = tb?.date || ''
    tbForm.logo_data_url = tb?.logo_data_url || ''

    if (proj) {
      metaForm.name = proj.name
      metaForm.project_code = proj.project_code
      metaForm.customer = proj.customer
      metaForm.author = proj.author
      metaForm.version = proj.version
      metaForm.description = proj.description
    }
    loadedPid.value = pid
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '加载项目设置失败')
  } finally {
    if (isCurrent()) loadingData.value = false
  }
}

function buildRenames() {
  const regionRenames: Record<string, string> = {}
  for (const r of regionItems.value) {
    const cur = r.name.trim()
    if (r.originalName && cur && r.originalName !== cur) regionRenames[r.originalName] = cur
  }
  const roomRenames: Record<string, string> = {}
  for (const rm of roomItems.value) {
    const cur = rm.name.trim()
    if (rm.originalName && cur && rm.originalName !== cur) roomRenames[rm.originalName] = cur
  }
  return { regionRenames, roomRenames }
}

async function saveAllSettings() {
  if (loadingData.value || saving.value) return
  const pid = store.currentProject?.id
  if (!pid || !settingsReady.value) return
  const seq = loadSeq
  const isCurrent = () => pid === store.currentProject?.id && seq === loadSeq
  if (!metaForm.name.trim()) {
    message.warning('项目名称不能为空')
    activeTab.value = 'meta'
    return
  }

  if (newRegionInput.value.trim()) addRegion()
  if (newRoomName.value.trim()) addRoom()

  const regions = currentRegionNames.value
  const seenRoom = new Set<string>()
  const rooms = roomItems.value
    .map((rm) => ({ name: rm.name.trim(), region: (rm.region || '').trim(), remark: rm.remark.trim() }))
    .filter((rm) => {
      if (!rm.name || seenRoom.has(rm.name)) return false
      seenRoom.add(rm.name)
      return true
    })

  const { regionRenames, roomRenames } = buildRenames()
  const regionBaseline = regionItems.value.map((item) => ({ item, name: item.name.trim() }))
  const roomBaseline = roomItems.value.map((item) => ({ item, name: item.name.trim() }))
  const meta = { ...metaForm, name: metaForm.name.trim() }
  saving.value = true
  try {
    const saved = await api.updateProjectSettings(pid, {
      regions,
      rooms,
      default_region: defaultRegion.value || '',
      default_room: defaultRoom.value || '',
      default_rack_u: defaultRackU.value,
      apply_rack_u_to_all: applyRackUToAll.value,
      setup_completed: true,
      region_renames: regionRenames,
      room_renames: roomRenames,
      health_disabled_rules: disabledHealthRules.value,
      hostname_regex: hostnameRegex.value.trim(),
      mgmt_subnet_cidr: mgmtSubnetCIDR.value.trim(),
      auto_round_cable_length: autoRoundCableLength.value,
      standard_cable_lengths: {
        dac: parseLengthNums(stdLengthsText.dac),
        aoc: parseLengthNums(stdLengthsText.aoc),
        stack_cable: parseLengthNums(stdLengthsText.stack_cable),
        fiber: parseLengthNums(stdLengthsText.fiber),
        copper: parseLengthNums(stdLengthsText.copper)
      },
      title_block: { ...tbForm },
      ...(resetTemplateScope.value
        ? { reset_template_scope: true }
        : catalogTemplatesTouched.value || templateScopeRestricted.value
          ? { allowed_template_ids: [...selectedTemplateIds.value] }
          : {}),
      ...(resetOpticScope.value
        ? { reset_optic_scope: true }
        : catalogOpticsTouched.value || opticScopeRestricted.value
          ? { allowed_optic_models: [...selectedOpticModels.value] }
          : {})
    })
    if (!isCurrent()) return
    for (const { item, name } of [...regionBaseline, ...roomBaseline]) {
      item.originalName = name
      if (item.name.trim() === name) item.prevName = name
    }
    await api.updateProject(pid, meta)
    if (!isCurrent()) return
    store.projectSettings = saved
    await Promise.all([store.reloadProjectAll(pid), store.refreshCurrentProjectMeta()])
    if (!isCurrent()) return
    message.success('项目设置与工程图签已保存并同步')
  } catch (e: any) {
    if (isCurrent()) message.error(e?.message || '保存项目设置失败')
  } finally {
    saving.value = false
  }
}

function applyIntentNow() {
  if (store.activeView !== 'settings' || !store.pendingIntent) return
  const intent = store.consumeViewIntent()
  if (intent?.settingsTab) {
    activeTab.value = intent.settingsTab
  }
}

watch(() => [store.activeView, store.pendingIntent] as const, () => applyIntentNow(), { immediate: true })
watch(
  () => store.currentProject?.id,
  () => { void loadSettingsData() },
  { flush: 'sync' }
)

onBeforeUnmount(() => { ++loadSeq })

onMounted(() => {
  applyIntentNow()
  void loadSettingsData()
})
</script>

<style scoped>
.settings-view {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #f8fafc;
  overflow: hidden;
}
.st-toolbar {
  height: 44px;
  min-height: 44px;
  padding: 0 12px;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.st-pills {
  display: flex;
  align-items: center;
  gap: 6px;
}
.st-pill {
  height: 28px;
  padding: 0 12px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #334155;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}
.st-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.st-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.st-spin-wrap {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}
.st-body {
  max-width: 1020px;
  margin: 0 auto;
  padding: 14px 16px 28px;
}
.st-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.cfg-card {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 12px 14px;
}
.cfg-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 13px;
  color: #0f172a;
}
.preset-lbl {
  font-size: 11.5px;
  color: #64748b;
  font-weight: 400;
}
.preset-row {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}
.tb-quick-btns {
  display: flex;
  align-items: center;
  gap: 6px;
}
.add-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.empty-hint {
  margin-top: 10px;
  font-size: 12px;
  color: #94a3b8;
  text-align: center;
  padding: 12px 0;
}
.region-list {
  margin-top: 10px;
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 8px;
}
.region-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.rack-u-sync-row {
  margin-top: 8px;
}
.default-strip {
  background: #ffffff;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  gap: 10px;
}
.def-lbl {
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}
.logo-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.logo-preview {
  height: 28px;
  max-width: 110px;
  object-fit: contain;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  padding: 2px;
}
.rule-hint {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 10px;
}
.rule-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(270px, 1fr));
  gap: 8px;
}
.rule-check-item {
  border: 1px solid #f1f5f9;
  background: #f8fafc;
  border-radius: 6px;
  padding: 6px 8px;
  font-size: 12px;
}
.rule-id-code {
  font-family: var(--lt-font);
  font-weight: 700;
  color: #1e293b;
  margin-right: 4px;
}
.rule-sev {
  margin-left: 6px;
  font-size: 10.5px;
  padding: 0 4px;
  border-radius: 4px;
}
.rule-sev.error { background: #fee2e2; color: #b91c1c; }
.rule-sev.warning { background: #fef3c7; color: #b45309; }
.rule-sev.info { background: #dbeafe; color: #1d4ed8; }
</style>
