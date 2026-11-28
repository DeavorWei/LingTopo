<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="交付物与工程出图中心"
    style="width: min(860px, 94vw)"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-tabs v-model:value="activeTab" type="line">
      <!-- Tab 1: Delivery Package & Spreadsheets -->
      <n-tab-pane name="package" tab="一键交付与台账 (A5/A10/A12)">
        <div class="exp-section">
          <div class="exp-banner">
            <div>
              <strong>一键打包工程完整交付压缩包 (.zip)</strong>
              <div class="exp-sub">
                自动包含：全量 LLD Excel 台账、施工跳线标签表、高清拓扑图、矢量机柜立面图、工程图框 PDF（若本机已安装 Edge/Chrome）、.ltopo 存档及交付清单 MANIFEST。
              </div>
            </div>
            <n-button type="primary" :loading="busy === 'zip'" @click="handleDeliveryZip">
              立即打包下载交付 ZIP
            </n-button>
          </div>
        </div>

        <n-divider style="margin: 14px 0" />

        <n-form label-placement="top" size="small">
          <div class="exp-subtitle">自定义 LLD Excel 台账选项</div>
          <div class="check-row">
            <n-checkbox v-model:checked="lldForm.includeHealthSheet">
              附加「8.设计自检报告」
            </n-checkbox>
            <n-checkbox v-model:checked="lldForm.includePortAllocSheet">
              附加「9.全量端口分配表 (A5)」
            </n-checkbox>
            <n-checkbox v-model:checked="lldForm.includeCableLabelsSheet">
              附加「10.跳线标签打印表 (A12)」
            </n-checkbox>
          </div>
          <n-grid :cols="2" :x-gap="16" style="margin-top: 10px">
            <n-form-item-gi label="光模块备品比例 (%)">
              <n-input-number v-model:value="lldForm.opticSparePct" :min="0" :max="100" :precision="0" style="width: 100%" />
            </n-form-item-gi>
            <n-form-item-gi label="线缆备品比例 (%)">
              <n-input-number v-model:value="lldForm.cableSparePct" :min="0" :max="100" :precision="0" style="width: 100%" />
            </n-form-item-gi>
          </n-grid>
        </n-form>

        <div class="btn-grid">
          <n-button type="success" :loading="busy === 'lld'" @click="handleExportLLD">
            导出完整 LLD 台账 (.xlsx)
          </n-button>
          <n-button secondary type="info" :loading="busy === 'ports'" @click="handleExportPorts">
            单独导出全量端口分配表 (.xlsx)
          </n-button>
          <n-button secondary type="info" :loading="busy === 'labels'" @click="handleExportLabels">
            单独导出 A-B 跳线标签打印表 (.xlsx)
          </n-button>
        </div>
      </n-tab-pane>

      <!-- Tab 2: Vector Drawings & Rack Elevations -->
      <n-tab-pane name="drawings" tab="图纸与机柜独立出图 (A9/A11)">
        <n-form label-placement="top" size="small">
          <n-grid :cols="2" :x-gap="16">
            <n-form-item-gi label="PDF 工程图框大幅面纸张规格 (A9)">
              <n-select v-model:value="paperSize" :options="paperOptions" />
            </n-form-item-gi>
            <n-form-item-gi label="机柜立面出图机房范围 (A11)">
              <n-select v-model:value="rackRoom" :options="roomOptions" clearable placeholder="全部机房" />
            </n-form-item-gi>
          </n-grid>
        </n-form>

        <div class="drawing-cards">
          <div class="drawing-card">
            <div class="dc-title">物理拓扑架构图</div>
            <div class="dc-desc">自动套用 A6 工程图签与所选纸张幅面 ({{ paperSize }} 横版)，支持矢量 SVG 与多倍率白底 PNG。</div>
            <div class="dc-btns">
              <n-tooltip :disabled="hasHeadlessPDF" trigger="hover">
                <template #trigger>
                  <n-button
                    size="small"
                    type="primary"
                    :disabled="!hasHeadlessPDF"
                    :loading="busy === 'topo_pdf'"
                    @click="handleTopoPDF"
                  >
                    导出拓扑 PDF ({{ paperSize }})
                  </n-button>
                </template>
                未检测到本机 Chrome/Edge，无法导出 PDF，请使用矢量 SVG 或 PNG
              </n-tooltip>
              <n-button size="small" secondary @click="handleTopoSVG">导出矢量 SVG</n-button>
              <n-button size="small" secondary @click="handleTopoPNG(2)">导出 2x PNG</n-button>
              <n-button size="small" secondary @click="handleTopoPNG(4)">导出 4x PNG</n-button>
            </div>
          </div>

          <div class="drawing-card">
            <div class="dc-title">机柜立面安装布置图 (A11)</div>
            <div class="dc-desc">独立生成 U 位标尺、色标设备块、功耗与承重汇总及工程图签的矢量安装立面图。</div>
            <div class="dc-btns">
              <n-tooltip :disabled="hasHeadlessPDF" trigger="hover">
                <template #trigger>
                  <n-button
                    size="small"
                    type="primary"
                    :disabled="!hasHeadlessPDF"
                    :loading="busy === 'rack_pdf'"
                    @click="handleRackPDF"
                  >
                    导出机柜立面 PDF ({{ paperSize }})
                  </n-button>
                </template>
                未检测到本机 Chrome/Edge，无法导出 PDF，请使用矢量 SVG
              </n-tooltip>
              <n-button size="small" secondary :loading="busy === 'rack_svg'" @click="handleRackSVG">
                导出机柜立面 SVG
              </n-button>
            </div>
          </div>
        </div>
      </n-tab-pane>

      <!-- Tab 3: Title Block Settings (A6) -->
      <n-tab-pane name="titleblock" tab="工程图签设置 (A6)">
        <n-form :model="tbForm" label-placement="top" size="small">
          <n-grid :cols="2" :x-gap="14">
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
            <n-form-item-gi label="单位 Logo 图片（≤ 512KB PNG/JPG）">
              <div class="logo-row">
                <n-button size="small" secondary @click="logoInputRef?.click()">上传 Logo</n-button>
                <n-button v-if="tbForm.logo_data_url" size="small" text type="error" @click="tbForm.logo_data_url = ''">
                  清除
                </n-button>
                <img v-if="tbForm.logo_data_url" :src="tbForm.logo_data_url" class="logo-preview" alt="logo" />
                <input ref="logoInputRef" type="file" accept="image/png,image/jpeg,image/webp" style="display: none" @change="onLogoSelected" />
              </div>
            </n-form-item-gi>
          </n-grid>
        </n-form>

        <div class="tb-actions">
          <n-button size="small" secondary :loading="busy === 'save_global_tb'" @click="saveGlobalTitleBlock">
            保存为全局默认图签（供后续新建项目继承）
          </n-button>
          <n-button size="small" type="primary" :loading="busy === 'save_proj_tb'" @click="saveProjectTitleBlock">
            保存到当前项目配置
          </n-button>
        </div>
      </n-tab-pane>

      <!-- Tab 4: Export History (A10) -->
      <n-tab-pane name="history" tab="导出记录档案">
        <div style="display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px">
          <span class="exp-sub">最近 20 次交付包、Excel、PDF 与 SVG 导出留档</span>
          <n-button size="tiny" secondary @click="loadHistory">刷新列表</n-button>
        </div>
        <n-data-table
          :columns="historyColumns"
          :data="historyList"
          :row-key="(r: ExportHistoryItem) => r.id"
          size="small"
          :max-height="340"
        />
      </n-tab-pane>
    </n-tabs>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, h } from 'vue'
import {
  NModal,
  NTabs,
  NTabPane,
  NForm,
  NFormItemGi,
  NGrid,
  NInput,
  NInputNumber,
  NSelect,
  NCheckbox,
  NButton,
  NDivider,
  NDataTable,
  NTag,
  NTooltip,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ExportHistoryItem, TitleBlockConfig } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  capturePNG: (scale?: number) => Promise<string>
  captureSVG: () => Promise<string>
}>()

defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()

const activeTab = ref('package')
const busy = ref('')
const paperSize = ref('A3')
const rackRoom = ref<string | null>(null)
const logoInputRef = ref<HTMLInputElement | null>(null)
const historyList = ref<ExportHistoryItem[]>([])
const hasHeadlessPDF = computed(() => Boolean(store.systemInfo?.headless_pdf))

const lldForm = reactive({
  includeHealthSheet: true,
  includePortAllocSheet: true,
  includeCableLabelsSheet: true,
  opticSparePct: 0,
  cableSparePct: 0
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

const paperOptions = [
  { label: 'A4 横版 (297×210mm)', value: 'A4' },
  { label: 'A3 横版 (420×297mm)', value: 'A3' },
  { label: 'A2 横版 (594×420mm · 推荐中大型拓扑)', value: 'A2' },
  { label: 'A1 横版 (841×594mm · 大型核心架构)', value: 'A1' },
  { label: 'A0 横版 (1189×841mm · 超大规模园区)', value: 'A0' }
]

const roomOptions = computed(() => {
  const s = new Set<string>()
  for (const r of store.racks) {
    if (r.room) s.add(r.room)
  }
  return Array.from(s).map((rm) => ({ label: rm, value: rm }))
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const tb = store.projectSettings.title_block
    tbForm.company = tb?.company || ''
    tbForm.designer = tb?.designer || store.currentProject?.author || ''
    tbForm.reviewer = tb?.reviewer || ''
    tbForm.approver = tb?.approver || ''
    tbForm.drawing_title = tb?.drawing_title || ''
    tbForm.drawing_no = tb?.drawing_no || ''
    tbForm.date = tb?.date || ''
    tbForm.logo_data_url = tb?.logo_data_url || ''
    void loadHistory()
  }
)

async function loadHistory() {
  if (!store.currentProject) return
  try {
    historyList.value = await api.listExportHistory(store.currentProject.id)
  } catch {
    historyList.value = []
  }
}

async function handleDeliveryZip() {
  if (!store.currentProject) return
  busy.value = 'zip'
  try {
    const png = await props.capturePNG(2)
    const svg = await props.captureSVG()
    await api.exportDeliveryPackage(store.currentProject.id, {
      topology_png_data_url: png,
      topology_svg_markup: svg,
      paper_size: paperSize.value,
      include_pdf: hasHeadlessPDF.value,
      include_health_sheet: lldForm.includeHealthSheet,
      include_port_alloc_sheet: lldForm.includePortAllocSheet,
      include_cable_labels_sheet: lldForm.includeCableLabelsSheet,
      optic_spare_ratio: (lldForm.opticSparePct || 0) / 100,
      cable_spare_ratio: (lldForm.cableSparePct || 0) / 100
    })
    message.success('完整交付压缩包 (.zip) 已生成并开始下载')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleExportLLD() {
  if (!store.currentProject) return
  busy.value = 'lld'
  try {
    const png = await props.capturePNG(2)
    await api.exportLLDWorkbook(store.currentProject.id, {
      topology_png_data_url: png,
      include_health_sheet: lldForm.includeHealthSheet,
      include_port_alloc_sheet: lldForm.includePortAllocSheet,
      include_cable_labels_sheet: lldForm.includeCableLabelsSheet,
      optic_spare_ratio: (lldForm.opticSparePct || 0) / 100,
      cable_spare_ratio: (lldForm.cableSparePct || 0) / 100
    })
    message.success('LLD Excel 台账导出成功')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleExportPorts() {
  if (!store.currentProject) return
  busy.value = 'ports'
  try {
    await api.exportPortAllocationXLSX(store.currentProject.id)
    message.success('全量端口分配表 (.xlsx) 已导出')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleExportLabels() {
  if (!store.currentProject) return
  busy.value = 'labels'
  try {
    await api.exportCableLabelsXLSX(store.currentProject.id)
    message.success('跳线标签打印表 (.xlsx) 已导出')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleTopoPDF() {
  if (!store.currentProject) return
  busy.value = 'topo_pdf'
  try {
    const svg = await props.captureSVG()
    const png = await props.capturePNG(2)
    if (!svg && !png) {
      message.warning('当前拓扑画布为空')
      return
    }
    await api.exportTopologyPDF(store.currentProject.id, {
      svg_markup: svg,
      image_data_url: png,
      paper_size: paperSize.value
    })
    message.success(`${paperSize.value} 工程图框拓扑 PDF 已导出`)
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleTopoSVG() {
  if (!store.currentProject) return
  const svg = await props.captureSVG()
  if (!svg) {
    message.warning('当前拓扑画布为空')
    return
  }
  const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  triggerUri(url, `${store.currentProject.name}_物理拓扑矢量图.svg`)
  setTimeout(() => URL.revokeObjectURL(url), 2000)
}

async function handleTopoPNG(scale: number) {
  if (!store.currentProject) return
  const uri = await props.capturePNG(scale)
  if (!uri) {
    message.warning('当前拓扑画布为空')
    return
  }
  triggerUri(uri, `${store.currentProject.name}_物理拓扑图_${scale}x.png`)
}

async function handleRackSVG() {
  if (!store.currentProject) return
  busy.value = 'rack_svg'
  try {
    await api.exportRackElevationSVG(store.currentProject.id, rackRoom.value || '')
    message.success('机柜立面安装图 (.svg) 已导出')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function handleRackPDF() {
  if (!store.currentProject) return
  busy.value = 'rack_pdf'
  try {
    await api.exportRackElevationPDF(store.currentProject.id, {
      room_filter: rackRoom.value || '',
      paper_size: paperSize.value
    })
    message.success('机柜立面安装图 PDF 已导出')
    await loadHistory()
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

function triggerUri(uri: string, filename: string) {
  const a = document.createElement('a')
  a.href = uri
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

function onLogoSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > 512 * 1024) {
    message.warning('Logo 图片体积不能超过 512KB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    if (typeof reader.result === 'string') {
      tbForm.logo_data_url = reader.result
    }
  }
  reader.readAsDataURL(file)
}

async function saveGlobalTitleBlock() {
  busy.value = 'save_global_tb'
  try {
    await api.saveGlobalTitleBlock({ ...tbForm })
    message.success('已保存为全局默认图签（新建工程时自动继承）')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function saveProjectTitleBlock() {
  if (!store.currentProject) return
  busy.value = 'save_proj_tb'
  try {
    await api.updateProjectSettings(store.currentProject.id, {
      ...store.projectSettings,
      title_block: { ...tbForm }
    })
    await store.reloadProjectAll()
    message.success('当前项目图签配置已保存')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    busy.value = ''
  }
}

const historyColumns: DataTableColumns<ExportHistoryItem> = [
  {
    title: '类型',
    key: 'kind',
    width: 110,
    render: (r) => h(NTag, { size: 'small', bordered: false, type: r.kind === 'delivery_zip' ? 'success' : 'info' }, { default: () => r.kind })
  },
  { title: '文件名', key: 'filename', minWidth: 230, ellipsis: { tooltip: true }, className: 'mono' },
  {
    title: '大小',
    key: 'size_bytes',
    width: 90,
    align: 'right',
    render: (r) => `${Math.max(1, Math.round(r.size_bytes / 1024))} KB`
  },
  { title: '导出时间', key: 'created_at', width: 155, className: 'tabular-nums' },
  {
    title: '操作',
    key: 'actions',
    width: 115,
    align: 'center',
    render: (r) =>
      h('div', { style: 'display:flex;gap:10px;justify-content:center;' }, [
        h(
          NButton,
          {
            text: true,
            size: 'small',
            type: 'primary',
            onClick: () => store.currentProject && api.downloadExportHistory(store.currentProject.id, r.id, r.filename)
          },
          { default: () => '下载' }
        ),
        h(
          NButton,
          {
            text: true,
            size: 'small',
            type: 'error',
            onClick: async () => {
              if (!store.currentProject) return
              await api.deleteExportHistory(store.currentProject.id, r.id)
              await loadHistory()
            }
          },
          { default: () => '删除' }
        )
      ])
  }
]
</script>

<style scoped>
.exp-section {
  margin-top: 4px;
}

.exp-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  padding: 14px 16px;
  border-radius: 8px;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
}

.exp-sub {
  font-size: 12px;
  color: #475569;
  margin-top: 4px;
}

.exp-subtitle {
  font-size: 13px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 8px;
}

.check-row {
  display: flex;
  flex-wrap: wrap;
  gap: 16px;
}

.btn-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 8px;
}

.drawing-cards {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 14px;
}

.drawing-card {
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 14px;
  background: #f8fafc;
}

.dc-title {
  font-size: 13.5px;
  font-weight: 700;
  color: #0f172a;
}

.dc-desc {
  font-size: 12px;
  color: #64748b;
  margin: 6px 0 12px;
  line-height: 1.5;
}

.dc-btns {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.logo-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.logo-preview {
  max-height: 36px;
  max-width: 110px;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  padding: 2px;
  background: #ffffff;
}

.tb-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 6px;
}
</style>
