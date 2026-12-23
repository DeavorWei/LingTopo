<template>
  <n-modal
    :show="modelValue"
    preset="card"
    :title="initMode ? '项目初始化设置 — 规划区域与机房' : '项目设置'"
    style="width: min(940px, 92vw)"
    :mask-closable="!initMode"
    @update:show="onDialogVisibilityChange"
  >
    <div v-if="initMode" class="init-banner">
      <strong>欢迎进入新项目</strong>
      <span>可预设本项目的区域与机房，或点击「跳过，稍后设置」。</span>
    </div>

    <n-spin :show="loadingData">
      <n-tabs v-if="!initMode" v-model:value="activeTab" type="line" style="margin-bottom: 12px">
        <n-tab name="space">区域与机房设置</n-tab>
        <n-tab name="meta">项目基础信息</n-tab>
        <n-tab name="catalog">设备与光模块</n-tab>
        <n-tab name="health">自检规则与命名规范</n-tab>
      </n-tabs>

      <!-- Tab 1: Regions & Rooms -->
      <div v-show="initMode || activeTab === 'space'" class="space-panel">
        <!-- Regions Section -->
        <section class="cfg-card">
          <div class="cfg-head">
            <strong>1. 项目区域 (Region)</strong>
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

        <!-- Rooms Section -->
        <section class="cfg-card">
          <div class="cfg-head">
            <strong>2. 机房规划 (Room)</strong>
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

        <!-- Rack U Height Section -->
        <section class="cfg-card">
          <div class="cfg-head">
            <strong>3. 项目机柜 U 高 (Rack U Height)</strong>
            <span class="preset-lbl">更改默认 U 高时仅同步原默认机柜，保留单独定制机柜</span>
          </div>

          <RackUHeightPicker v-model="defaultRackU" />

          <div v-if="!initMode" class="rack-u-sync-row">
            <n-checkbox v-model:checked="applyRackUToAll">
              同时强制覆盖已单独定制过 U 高的机柜（统一重置为 {{ defaultRackU }}U）
            </n-checkbox>
          </div>
        </section>

        <!-- Default location summary -->
        <section class="default-strip">
          <span class="def-lbl">新建设备默认位置：</span>
          <n-select
            v-model:value="defaultRegion"
            :options="regionSelectOptions"
            size="small"
            clearable
            placeholder="不预设默认区域"
            style="width: 195px"
          />
          <n-select
            v-model:value="defaultRoom"
            :options="roomSelectOptions"
            size="small"
            clearable
            placeholder="不预设默认机房"
            style="width: 195px"
          />
        </section>
      </div>

      <!-- Tab 2: Project Basic Meta -->
      <div v-if="!initMode && activeTab === 'meta'" class="meta-panel">
        <n-form :model="metaForm" label-placement="top" @submit.prevent>
          <n-form-item label="项目名称" required>
            <n-input v-model:value="metaForm.name" placeholder="工程项目名称" />
          </n-form-item>
          <n-grid :cols="2" :x-gap="16">
            <n-form-item-gi label="项目编号">
              <n-input v-model:value="metaForm.project_code" placeholder="如 PRJ-2026-001" />
            </n-form-item-gi>
            <n-form-item-gi label="文档版本">
              <n-input v-model:value="metaForm.version" placeholder="v1.0" />
            </n-form-item-gi>
            <n-form-item-gi label="客户 / 单位">
              <n-input v-model:value="metaForm.customer" placeholder="选填，输出至 LLD 封皮" />
            </n-form-item-gi>
            <n-form-item-gi label="设计人">
              <n-input v-model:value="metaForm.author" placeholder="选填" />
            </n-form-item-gi>
          </n-grid>
          <n-form-item label="项目备注" :show-feedback="false">
            <n-input v-model:value="metaForm.description" type="textarea" :rows="3" placeholder="选填项目背景说明" />
          </n-form-item>
        </n-form>
      </div>

      <!-- Tab: Allowed Device Models & Optic Modules -->
      <div v-if="!initMode && activeTab === 'catalog'" class="catalog-panel">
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

      <!-- Tab 3: Health Check Rules, Mgmt Subnet & Cable Rounding (A1 / B4 / B6) -->
      <div v-if="!initMode && activeTab === 'health'" class="health-panel">
        <section class="cfg-card" style="margin-bottom: 12px">
          <div class="cfg-head">
            <strong>管理网段规划</strong>
            <span class="preset-lbl">用于 R-16 网段核查与自动顺序分配设备管理 IP</span>
          </div>
          <div class="add-row">
            <n-input
              v-model:value="mgmtSubnetCIDR"
              size="small"
              clearable
              placeholder="例如：10.10.0.0/24（如需执行 IP 批量分配请前往「设备管理」视图）"
              style="flex: 1"
            />
          </div>
        </section>

        <section class="cfg-card" style="margin-bottom: 12px">
          <div class="cfg-head">
            <strong>线缆采购标准长度归整</strong>
            <n-switch v-model:value="autoRoundCableLength" size="small">
              <template #checked>BOM 自动向上归整至标准规格</template>
              <template #unchecked>按规划实际长度汇总</template>
            </n-switch>
          </div>
          <n-grid :cols="3" :x-gap="10" :y-gap="8">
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

        <section class="cfg-card" style="margin-bottom: 12px">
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

        <section class="cfg-card">
          <div class="cfg-head">
            <strong>设计自检规则开关</strong>
            <span class="preset-lbl">取消勾选即在当前项目中关闭该规则检查</span>
          </div>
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
    </n-spin>

    <template #footer>
      <div class="modal-footer-end">
        <template v-if="initMode">
          <n-button :loading="saving" :disabled="loadingData || saving || !settingsReady" @click="skipInitSetup">跳过，稍后设置</n-button>
          <n-button type="primary" :loading="saving" :disabled="loadingData || saving || !settingsReady" @click="saveSettings">保存并开始设计</n-button>
        </template>
        <template v-else>
          <n-button @click="$emit('update:modelValue', false)">取消</n-button>
          <n-button type="primary" :loading="saving" :disabled="loadingData || saving || !settingsReady" @click="saveSettings">保存项目设置</n-button>
        </template>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onBeforeUnmount, h } from 'vue'
import {
  NModal,
  NSpin,
  NTabs,
  NTab,
  NButton,
  NInput,
  NSelect,
  NDataTable,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NCheckbox,
  NSwitch,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import RackUHeightPicker from '@/components/RackUHeightPicker.vue'
import ProjectCatalogSettingsPanel from '@/components/ProjectCatalogSettingsPanel.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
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

const props = defineProps<{
  modelValue: boolean
  initMode?: boolean
  targetProjectId?: string
  initialTab?: 'space' | 'meta' | 'catalog' | 'health'
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const activeTab = ref<'space' | 'meta' | 'catalog' | 'health'>('space')
const loadingData = ref(false)
const saving = ref(false)
let loadSeq = 0
const loadedPid = ref('')
let uidSeq = 1
let actionTakenInInit = false

const regionPresets = ['生产核心区', '业务汇聚区', '办公接入区', 'DMZ区', '灾备区']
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
  if (store.currentProject?.id !== effectivePid.value) return {}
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
  if (enabled && idx >= 0) {
    disabledHealthRules.value.splice(idx, 1)
  } else if (!enabled && idx < 0) {
    disabledHealthRules.value.push(ruleId)
  }
}

const regionItems = ref<EditableRegion[]>([])
const roomItems = ref<EditableRoom[]>([])
const defaultRegion = ref<string | null>(null)
const defaultRoom = ref<string | null>(null)
const defaultRackU = ref<number>(42)
const loadedDefaultRackU = ref<number>(42)
const applyRackUToAll = ref<boolean>(false)

const newRegionInput = ref('')
const newRoomName = ref('')
const newRoomRegion = ref<string | null>(null)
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
const settingsReady = computed(() => props.modelValue && !!loadedPid.value && loadedPid.value === effectivePid.value)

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
      if (rm.region === item.prevName) {
        rm.region = trimmed
      }
    }
    if (defaultRegion.value === item.prevName) {
      defaultRegion.value = trimmed
    }
  }
  item.prevName = trimmed
}

function removeRegion(idx: number) {
  const [removed] = regionItems.value.splice(idx, 1)
  if (removed && defaultRegion.value === removed.name.trim()) {
    defaultRegion.value = null
  }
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
  if (removed && defaultRoom.value === removed.name.trim()) {
    defaultRoom.value = null
  }
}

function toggleDefaultRoom(name: string) {
  if (!name) return
  defaultRoom.value = defaultRoom.value === name ? null : name
}

async function loadSettingsData() {
  const pid = effectivePid.value
  const seq = ++loadSeq
  loadedPid.value = ''
  loadingData.value = props.modelValue && !!pid
  if (!props.modelValue || !pid) return
  const isCurrent = () => props.modelValue && pid === effectivePid.value && seq === loadSeq
  actionTakenInInit = false
  activeTab.value = props.initMode ? 'space' : props.initialTab || 'space'
  newRegionInput.value = ''
  newRoomName.value = ''
  newRoomRegion.value = null
  newRoomRemark.value = ''
  try {
    const [settings, proj] = await Promise.all([
      api.getProjectSettings(pid),
      api.getProject(pid, false)
    ])
    if (!isCurrent()) return
    regionItems.value = (settings.regions || []).map((r) => ({
      uid: uidSeq++,
      originalName: r,
      prevName: r,
      name: r
    }))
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
    loadedDefaultRackU.value = defaultRackU.value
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
    if (isCurrent()) message.error(`读取项目设置失败: ${e.message}`)
  } finally {
    if (isCurrent()) loadingData.value = false
  }
}

watch(
  () => [props.modelValue, effectivePid.value] as const,
  () => { void loadSettingsData() },
  { immediate: true, flush: 'sync' }
)

onBeforeUnmount(() => { ++loadSeq })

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
  if (loadingData.value || saving.value) return
  const pid = effectivePid.value
  if (!pid || !settingsReady.value) return
  const seq = loadSeq
  const isCurrent = () => props.modelValue && pid === effectivePid.value && seq === loadSeq
  if (!props.initMode && activeTab.value === 'meta' && !metaForm.name.trim()) {
    message.warning('项目名称不能为空')
    return
  }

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
      region: (rm.region || '').trim(),
      remark: rm.remark.trim()
    }))
    .filter((rm) => {
      if (!rm.name || seenRoom.has(rm.name)) return false
      seenRoom.add(rm.name)
      return true
    })

  const { regionRenames, roomRenames } = buildRenames()
  const baseline = [...regionItems.value, ...roomItems.value].map((item) => ({ item, name: item.name.trim() }))
  const meta = { ...metaForm }
  const initMode = props.initMode

  saving.value = true
  try {
    const stdPayload: Record<string, number[]> = {
      dac: parseLengthNums(stdLengthsText.dac),
      aoc: parseLengthNums(stdLengthsText.aoc),
      stack_cable: parseLengthNums(stdLengthsText.stack_cable),
      fiber: parseLengthNums(stdLengthsText.fiber),
      copper: parseLengthNums(stdLengthsText.copper)
    }
    const savedSettings = await api.updateProjectSettings(pid, {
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
      standard_cable_lengths: stdPayload,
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
    for (const { item, name } of baseline) {
      item.originalName = name
      if (item.name.trim() === name) item.prevName = name
    }
    if (!initMode && meta.name.trim()) {
      await api.updateProject(pid, meta)
    }
    if (!isCurrent()) return
    if (store.currentProject?.id === pid) {
      store.projectSettings = savedSettings
      await Promise.all([store.reloadProjectAll(pid), store.refreshCurrentProjectMeta()])
    } else {
      await store.refreshProjects()
    }
    if (!isCurrent()) return
    actionTakenInInit = true
    emit('saved')
    emit('update:modelValue', false)
    message.success(props.initMode ? '项目区域与机房初始化完成' : '项目设置已保存并同步')
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    saving.value = false
  }
}

async function skipInitSetup() {
  if (loadingData.value || saving.value) return
  const pid = effectivePid.value
  if (!pid || !settingsReady.value) return
  const seq = loadSeq
  const isCurrent = () => props.modelValue && pid === effectivePid.value && seq === loadSeq
  saving.value = true
  try {
    const saved = await api.updateProjectSettings(pid, {
      setup_completed: true
    })
    if (!isCurrent()) return
    if (store.currentProject?.id === pid) {
      store.projectSettings = saved
    }
    actionTakenInInit = true
    emit('update:modelValue', false)
    message.info('已跳过初始化设置，可随时在顶部「项目设置」中配置区域与机房')
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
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
  border-radius: 8px;
  padding: 10px 14px;
  margin-bottom: 14px;
  font-size: 13px;
  color: #1e3a8a;
  line-height: 1.5;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.space-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.cfg-card {
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 12px 14px;
  background: #f8fafc;
}

.cfg-head {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 10px;
  font-size: 13.5px;
  color: #0f172a;
}

.preset-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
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
  margin-top: 10px;
  font-size: 12px;
  color: #94a3b8;
  text-align: center;
  padding: 12px;
  background: #ffffff;
  border-radius: 6px;
  border: 1px dashed #cbd5e1;
}

.region-list {
  margin-top: 10px;
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
  max-height: 200px;
  overflow-y: auto;
}

.region-row {
  display: flex;
  align-items: center;
  gap: 6px;
  background: #ffffff;
  padding: 6px 10px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}

.default-strip {
  display: flex;
  align-items: center;
  gap: 10px;
  background: #f1f5f9;
  padding: 10px 14px;
  border-radius: 8px;
  flex-wrap: wrap;
}

.def-lbl {
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}

.rack-u-sync-row {
  margin-top: 10px;
  padding-top: 8px;
  border-top: 1px dashed #cbd5e1;
}

.meta-panel,
.health-panel {
  padding: 4px 2px;
}

.rule-grid {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px 14px;
}

.rule-check-item {
  display: flex;
  align-items: center;
  font-size: 12.5px;
}

.rule-id-code {
  font-family: var(--lt-mono);
  font-weight: 600;
  color: #334155;
  margin-right: 6px;
}

.rule-sev {
  margin-left: 6px;
  font-size: 11px;
  padding: 0 5px;
  border-radius: 4px;
}

.rule-sev.error {
  background: #fee2e2;
  color: #dc2626;
}

.rule-sev.warning {
  background: #fef3c7;
  color: #b45309;
}

.rule-sev.info {
  background: #eff6ff;
  color: #2563eb;
}
</style>
