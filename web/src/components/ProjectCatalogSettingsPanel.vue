<template>
  <div class="catalog-scope-panel">
    <!-- Section 1: Allowed Device Models -->
    <section class="cfg-card">
      <div class="cfg-head">
        <div class="head-left">
          <strong>1. 本项目允许使用的设备型号</strong>
          <n-tag v-if="templateRestricted" type="info" size="small" :bordered="false">
            已限定 {{ selectedTemplateIds.length }} 款机型
          </n-tag>
          <n-tag v-else type="success" size="small" :bordered="false">
            默认：全部内置机型（未限制自定义）
          </n-tag>
        </div>
        <div class="head-actions">
          <n-button size="tiny" secondary @click="selectAllTemplates">全选全部</n-button>
          <n-button size="tiny" secondary @click="selectBuiltinTemplates">仅选全部内置</n-button>
          <n-button size="tiny" secondary @click="checkFilteredTemplates">勾选当前筛选</n-button>
          <n-button size="tiny" secondary @click="uncheckFilteredTemplates">取消当前筛选</n-button>
          <n-button v-if="usedTemplateIdList.length > 0" size="tiny" secondary @click="selectUsedTemplates">
            仅选项目已用 ({{ usedTemplateIdList.length }})
          </n-button>
          <n-button size="tiny" secondary @click="clearTemplates">清空</n-button>
          <n-button v-if="templateRestricted" size="tiny" text type="primary" @click="emit('reset-template-scope')">
            恢复默认（全部内置）
          </n-button>
        </div>
      </div>
      <div class="scope-hint">
        设定并保存后，本项目新建设备、批量创建、设备换型、克隆及 Excel 导入新增设备仅可选用已勾选的型号（不影响项目内已有历史设备的属性编辑）。
      </div>

      <div class="filter-bar">
        <n-input v-model:value="tplKeyword" size="small" clearable placeholder="搜索型号、厂商、说明..." style="flex: 1.4; min-width: 170px" />
        <n-select v-model:value="tplCategory" size="small" clearable :options="categoryOptions" placeholder="全部分类" style="width: 120px" />
        <n-select v-model:value="tplFormFactor" size="small" clearable :options="formFactorOptions" placeholder="全部形态" style="width: 110px" />
        <n-select v-model:value="tplVendor" size="small" clearable filterable :options="vendorOptions" placeholder="全部厂商" style="width: 130px" />
        <n-checkbox v-model:checked="tplOnlySelected" size="small">仅看已选</n-checkbox>
        <span class="match-stat tabular-nums">{{ filteredTemplates.length }} / {{ store.templates.length }}</span>
      </div>

      <div class="check-list">
        <div v-if="visibleTemplates.length === 0" class="list-empty">当前筛选条件下无匹配设备型号</div>
        <label
          v-for="tpl in visibleTemplates"
          :key="tpl.id"
          class="check-row"
          :class="{ checked: selectedTplSet.has(tpl.id) }"
        >
          <n-checkbox
            :checked="selectedTplSet.has(tpl.id)"
            @update:checked="(v: boolean) => toggleTemplate(tpl.id, v)"
          />
          <span class="row-model mono">{{ tpl.model }}</span>
          <span class="row-vendor">{{ tpl.vendor }}</span>
          <n-tag size="tiny" :bordered="false" type="default">{{ tpl.category }}</n-tag>
          <n-tag v-if="tpl.form_factor === 'chassis'" size="tiny" :bordered="false" type="warning">框式</n-tag>
          <span class="row-meta tabular-nums">{{ tpl.u_height }}U · {{ tpl.total_ports }}口</span>
          <n-tag v-if="!tpl.is_builtin" size="tiny" :bordered="false" type="info">自定义</n-tag>
          <n-tag v-if="(usedTemplateCounts?.[tpl.id] || 0) > 0" size="tiny" :bordered="false" type="success">
            已用 {{ usedTemplateCounts?.[tpl.id] }} 台
          </n-tag>
        </label>
        <div v-if="visibleTemplates.length < filteredTemplates.length" class="load-more-row">
          <n-button size="tiny" secondary @click="tplVisibleLimit += 120">
            显示更多（剩余 {{ filteredTemplates.length - visibleTemplates.length }} 款）
          </n-button>
          <n-button size="tiny" text type="primary" @click="tplVisibleLimit = filteredTemplates.length">
            展开全部
          </n-button>
        </div>
      </div>
    </section>

    <!-- Section 2: Allowed Optic Modules -->
    <section class="cfg-card">
      <div class="cfg-head">
        <div class="head-left">
          <strong>2. 本项目允许使用的光模块类型</strong>
          <n-tag v-if="opticRestricted" type="info" size="small" :bordered="false">
            已限定 {{ selectedOpticModels.length }} 款光模块
          </n-tag>
          <n-tag v-else type="success" size="small" :bordered="false">
            默认：全部内置光模块（未限制自定义）
          </n-tag>
        </div>
        <div class="head-actions">
          <n-button size="tiny" secondary @click="selectAllOptics">全选全部</n-button>
          <n-button size="tiny" secondary @click="selectBuiltinOptics">仅选全部内置</n-button>
          <n-button size="tiny" secondary @click="checkFilteredOptics">勾选当前筛选</n-button>
          <n-button size="tiny" secondary @click="uncheckFilteredOptics">取消当前筛选</n-button>
          <n-button size="tiny" secondary @click="clearOptics">清空</n-button>
          <n-button v-if="opticRestricted" size="tiny" text type="primary" @click="emit('reset-optic-scope')">
            恢复默认（全部内置）
          </n-button>
        </div>
      </div>
      <div class="scope-hint">
        设定后，本项目光纤连线仅可选用已勾选的光模块及对应兼容光纤类型；<strong>网线、DAC 高速铜缆、AOC 有源光缆、专用堆叠线、Console 串口线等电缆不受限制</strong>。
      </div>

      <div class="filter-bar">
        <n-input v-model:value="optKeyword" size="small" clearable placeholder="搜索光模块型号、封装、距离..." style="flex: 1.4; min-width: 170px" />
        <n-select v-model:value="optRate" size="small" clearable :options="rateOptions" placeholder="全部速率" style="width: 110px" />
        <n-select v-model:value="optMode" size="small" clearable :options="modeOptions" placeholder="全部模式" style="width: 130px" />
        <n-checkbox v-model:checked="optOnlySelected" size="small">仅看已选</n-checkbox>
        <span class="match-stat tabular-nums">{{ filteredOptics.length }} / {{ store.opticModules.length }}</span>
      </div>

      <div class="check-list">
        <div v-if="filteredOptics.length === 0" class="list-empty">当前筛选条件下无匹配光模块</div>
        <label
          v-for="om in filteredOptics"
          :key="om.model"
          class="check-row"
          :class="{ checked: selectedOptSet.has(om.model) }"
        >
          <n-checkbox
            :checked="selectedOptSet.has(om.model)"
            @update:checked="(v: boolean) => toggleOptic(om.model, v)"
          />
          <span class="row-model mono">{{ om.model }}</span>
          <n-tag size="tiny" :bordered="false" type="info">{{ om.rate }}</n-tag>
          <span class="row-vendor">{{ om.connector }}</span>
          <n-tag size="tiny" :bordered="false" :type="modeTagType(om.fiber_mode)">{{ om.fiber_mode }}</n-tag>
          <span class="row-meta">{{ om.optical_interface }}<template v-if="om.nominal_distance"> · {{ om.nominal_distance }}</template></span>
          <n-tag v-if="!om.is_builtin" size="tiny" :bordered="false" type="warning">自定义</n-tag>
        </label>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { NButton, NInput, NSelect, NCheckbox, NTag } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'

const props = defineProps<{
  selectedTemplateIds: string[]
  selectedOpticModels: string[]
  templateRestricted: boolean
  opticRestricted: boolean
  usedTemplateCounts?: Record<string, number>
}>()

const emit = defineEmits<{
  (e: 'update:selectedTemplateIds', ids: string[]): void
  (e: 'update:selectedOpticModels', models: string[]): void
  (e: 'touch-templates'): void
  (e: 'touch-optics'): void
  (e: 'reset-template-scope'): void
  (e: 'reset-optic-scope'): void
}>()

const store = useWorkspaceStore()

// Template filters
const tplKeyword = ref('')
const tplCategory = ref<string | null>(null)
const tplFormFactor = ref<string | null>(null)
const tplVendor = ref<string | null>(null)
const tplOnlySelected = ref(false)
const tplVisibleLimit = ref(120)

watch([tplKeyword, tplCategory, tplFormFactor, tplVendor, tplOnlySelected], () => {
  tplVisibleLimit.value = 120
})

const categoryOptions = [
  { label: '交换机 (Switch)', value: 'Switch' },
  { label: '防火墙 (Firewall)', value: 'Firewall' },
  { label: '路由器 (Router)', value: 'Router' },
  { label: '存储 (Storage)', value: 'Storage' },
  { label: '服务器 (Server)', value: 'Server' },
  { label: '附件 (Accessory)', value: 'Accessory' },
  { label: '其他 (Other)', value: 'Other' }
]
const formFactorOptions = [
  { label: '盒式固定', value: 'fixed' },
  { label: '框式插卡', value: 'chassis' }
]
const vendorOptions = computed(() => {
  const s = new Set<string>()
  for (const t of store.templates) if (t.vendor) s.add(t.vendor)
  return Array.from(s).sort().map((v) => ({ label: v, value: v }))
})

const selectedTplSet = computed(() => new Set(props.selectedTemplateIds))
const usedTemplateIdList = computed(() =>
  Object.entries(props.usedTemplateCounts || {})
    .filter(([, count]) => count > 0)
    .map(([id]) => id)
)

const filteredTemplates = computed(() => {
  const kw = tplKeyword.value.trim().toLowerCase()
  return store.templates.filter((t) => {
    if (tplCategory.value && t.category !== tplCategory.value) return false
    if (tplFormFactor.value && t.form_factor !== tplFormFactor.value) return false
    if (tplVendor.value && t.vendor !== tplVendor.value) return false
    if (tplOnlySelected.value && !selectedTplSet.value.has(t.id)) return false
    if (!kw) return true
    return (
      t.model.toLowerCase().includes(kw) ||
      (t.display_name || '').toLowerCase().includes(kw) ||
      (t.vendor || '').toLowerCase().includes(kw) ||
      (t.category || '').toLowerCase().includes(kw)
    )
  })
})

const visibleTemplates = computed(() => filteredTemplates.value.slice(0, tplVisibleLimit.value))

function updateTemplates(ids: string[]) {
  emit('touch-templates')
  emit('update:selectedTemplateIds', Array.from(new Set(ids)))
}

function toggleTemplate(id: string, checked: boolean) {
  const next = new Set(props.selectedTemplateIds)
  if (checked) next.add(id)
  else next.delete(id)
  updateTemplates(Array.from(next))
}
function selectAllTemplates() {
  updateTemplates(store.templates.map((t) => t.id))
}
function selectBuiltinTemplates() {
  updateTemplates(store.templates.filter((t) => t.is_builtin).map((t) => t.id))
}
function checkFilteredTemplates() {
  const next = new Set(props.selectedTemplateIds)
  for (const t of filteredTemplates.value) next.add(t.id)
  updateTemplates(Array.from(next))
}
function uncheckFilteredTemplates() {
  const removeSet = new Set(filteredTemplates.value.map((t) => t.id))
  updateTemplates(props.selectedTemplateIds.filter((id) => !removeSet.has(id)))
}
function selectUsedTemplates() {
  updateTemplates(usedTemplateIdList.value)
}
function clearTemplates() {
  updateTemplates([])
}

// Optic filters
const optKeyword = ref('')
const optRate = ref<string | null>(null)
const optMode = ref<string | null>(null)
const optOnlySelected = ref(false)

const rateOptions = ['1G', '2.5G', '10G', '25G', '40G', '50G', '100G', '200G', '400G', '800G'].map((r) => ({
  label: r,
  value: r
}))
const modeOptions = [
  { label: 'MM (多模)', value: 'MM' },
  { label: 'SM (单模)', value: 'SM' },
  { label: 'BiDi (单纤双向)', value: 'BiDi' },
  { label: 'Copper (光电模块)', value: 'Copper' }
]

const selectedOptSet = computed(() => new Set(props.selectedOpticModels))

const filteredOptics = computed(() => {
  const kw = optKeyword.value.trim().toLowerCase()
  return store.opticModules.filter((om) => {
    if (optRate.value && om.rate !== optRate.value) return false
    if (optMode.value && om.fiber_mode !== optMode.value) return false
    if (optOnlySelected.value && !selectedOptSet.value.has(om.model)) return false
    if (!kw) return true
    return (
      om.model.toLowerCase().includes(kw) ||
      (om.connector || '').toLowerCase().includes(kw) ||
      (om.optical_interface || '').toLowerCase().includes(kw) ||
      (om.nominal_distance || '').toLowerCase().includes(kw) ||
      (om.remark || '').toLowerCase().includes(kw)
    )
  })
})

function modeTagType(mode: string): 'info' | 'warning' | 'success' | 'default' {
  if (mode === 'SM') return 'warning'
  if (mode === 'MM') return 'info'
  if (mode === 'BiDi') return 'success'
  return 'default'
}

function updateOptics(models: string[]) {
  emit('touch-optics')
  emit('update:selectedOpticModels', Array.from(new Set(models)))
}

function toggleOptic(model: string, checked: boolean) {
  const next = new Set(props.selectedOpticModels)
  if (checked) next.add(model)
  else next.delete(model)
  updateOptics(Array.from(next))
}
function selectAllOptics() {
  updateOptics(store.opticModules.map((om) => om.model))
}
function selectBuiltinOptics() {
  updateOptics(store.opticModules.filter((om) => om.is_builtin).map((om) => om.model))
}
function checkFilteredOptics() {
  const next = new Set(props.selectedOpticModels)
  for (const om of filteredOptics.value) next.add(om.model)
  updateOptics(Array.from(next))
}
function uncheckFilteredOptics() {
  const removeSet = new Set(filteredOptics.value.map((om) => om.model))
  updateOptics(props.selectedOpticModels.filter((m) => !removeSet.has(m)))
}
function clearOptics() {
  updateOptics([])
}
</script>

<style scoped>
.catalog-scope-panel {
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
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 6px;
  font-size: 13px;
  color: #0f172a;
}
.head-left {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.head-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}
.scope-hint {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 10px;
  line-height: 1.5;
}
.filter-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}
.match-stat {
  font-size: 11.5px;
  color: #64748b;
  margin-left: auto;
}
.check-list {
  max-height: 280px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  background: #f8fafc;
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.check-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 5px;
  background: #ffffff;
  border: 1px solid transparent;
  cursor: pointer;
  font-size: 12px;
  color: #1e293b;
}
.check-row:hover {
  background: #f1f5f9;
}
.check-row.checked {
  border-color: #bfdbfe;
  background: #eff6ff;
}
.row-model {
  font-weight: 600;
  color: #0f172a;
  min-width: 140px;
}
.row-vendor {
  color: #475569;
  font-size: 11.5px;
}
.row-meta {
  color: #64748b;
  font-size: 11.5px;
  margin-left: auto;
  white-space: nowrap;
}
.list-empty {
  text-align: center;
  color: #94a3b8;
  font-size: 12px;
  padding: 20px 0;
}
.load-more-row {
  display: flex;
  justify-content: center;
  align-items: center;
  gap: 10px;
  padding: 8px 0 4px;
}
</style>
