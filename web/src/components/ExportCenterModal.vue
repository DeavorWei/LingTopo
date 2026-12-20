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
      <n-tab-pane name="package" tab="一键交付与台账">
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
              附加「9.全量端口分配表」
            </n-checkbox>
            <n-checkbox v-model:checked="lldForm.includeCableLabelsSheet">
              附加「10.跳线标签打印表」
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
          <n-button secondary @click="handleExportLtopo">
            导出独立工程文件 (.ltopo)
          </n-button>
        </div>
      </n-tab-pane>

      <!-- Tab 2: Vector Drawings & Rack Elevations -->
      <n-tab-pane name="drawings" tab="图纸与机柜独立出图">
        <div class="tb-redirect-strip">
          <span>拓扑图及机柜立面图将自动套用当前工程的单位图签与 Logo（图签配置已收口至项目设置）。</span>
          <n-button size="tiny" type="primary" secondary @click="$emit('goto-titleblock')">
            前往项目设置配置图签 →
          </n-button>
        </div>
        <n-form label-placement="top" size="small">
          <n-grid :cols="2" :x-gap="16">
            <n-form-item-gi label="PDF 工程图框纸张规格">
              <n-select v-model:value="paperSize" :options="paperOptions" />
            </n-form-item-gi>
            <n-form-item-gi label="机柜立面出图机房范围">
              <n-select v-model:value="rackRoom" :options="roomOptions" clearable placeholder="全部机房" />
            </n-form-item-gi>
          </n-grid>
        </n-form>

        <div class="drawing-cards">
          <div class="drawing-card">
            <div class="dc-title">物理拓扑架构图</div>
            <div class="dc-desc">自动套用工程图签与所选纸张幅面 ({{ paperSize }} 横版)，支持矢量 SVG 与多倍率白底 PNG。</div>
            <div class="dc-btns">
              <!-- Align with WorkspaceView: hide PDF actions entirely when no headless browser
                   is available instead of showing a disabled button with a tooltip. -->
              <n-button
                v-if="hasHeadlessPDF"
                size="small"
                type="primary"
                :loading="busy === 'topo_pdf'"
                @click="handleTopoPDF"
              >
                导出拓扑 PDF ({{ paperSize }})
              </n-button>
              <n-button size="small" secondary @click="handleTopoSVG">导出矢量 SVG</n-button>
              <n-button size="small" secondary @click="handleTopoPNG(2)">导出 2x PNG</n-button>
              <n-button size="small" secondary @click="handleTopoPNG(4)">导出 4x PNG</n-button>
            </div>
          </div>

          <div class="drawing-card">
            <div class="dc-title">机柜立面安装布置图</div>
            <div class="dc-desc">独立生成 U 位标尺、色标设备块、功耗与承重汇总及工程图签的矢量安装立面图。</div>
            <div class="dc-btns">
              <n-button
                v-if="hasHeadlessPDF"
                size="small"
                type="primary"
                :loading="busy === 'rack_pdf'"
                @click="handleRackPDF"
              >
                导出机柜立面 PDF ({{ paperSize }})
              </n-button>
              <n-button size="small" secondary :loading="busy === 'rack_svg'" @click="handleRackSVG">
                导出机柜立面 SVG
              </n-button>
            </div>
          </div>

          <div class="drawing-card drawing-card--full">
            <div class="dc-title">设备端口面板图（批量自定义命名）</div>
            <div class="dc-desc">
              支持拖拽可视化自定义命名（同时作用于文件名与图片标题）、盒式业务口一排横置、管理/Console口可选隐藏/右置/单独导出，并打包导出高清 PNG 或矢量 SVG 压缩包 (.zip)。
            </div>
            <div class="dc-btns">
              <n-button size="small" type="primary" @click="$emit('open-port-panel-export')">
                配置并批量导出端口面板图 (.zip)
              </n-button>
            </div>
          </div>
        </div>
      </n-tab-pane>

      <!-- Tab 3: Export History -->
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
  NInputNumber,
  NSelect,
  NCheckbox,
  NButton,
  NDivider,
  NDataTable,
  NTag,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import type { ExportHistoryItem } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  capturePNG: (scale?: number) => Promise<string>
  captureSVG: () => Promise<string>
}>()

defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'goto-titleblock'): void
  (e: 'open-port-panel-export'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const { exportTab: activeTab } = storeToRefs(useNavigationStore())
const busy = ref('')
const paperSize = ref('A3')
const rackRoom = ref<string | null>(null)
const historyList = ref<ExportHistoryItem[]>([])
const hasHeadlessPDF = computed(() => Boolean(store.systemInfo?.headless_pdf))

const lldForm = reactive({
  includeHealthSheet: true,
  includePortAllocSheet: true,
  includeCableLabelsSheet: true,
  opticSparePct: 0,
  cableSparePct: 0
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
    void loadHistory()
  },
  { immediate: true }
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

async function handleExportLtopo() {
  if (!store.currentProject) return
  try {
    await api.downloadProjectFile(store.currentProject.id)
    message.success('独立工程文件 (.ltopo) 已开始下载')
  } catch (e: any) { message.error(e?.message || '下载工程失败') }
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
  try {
    const svg = await props.captureSVG()
    if (!svg) {
      message.warning('当前拓扑画布为空')
      return
    }
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    triggerUri(url, `${store.currentProject.name}_物理拓扑矢量图.svg`)
    setTimeout(() => URL.revokeObjectURL(url), 2000)
  } catch (e: any) {
    message.error(e?.message || '导出矢量 SVG 失败')
  }
}

async function handleTopoPNG(scale: number) {
  if (!store.currentProject) return
  try {
    const uri = await props.capturePNG(scale)
    if (!uri) {
      message.warning('当前拓扑画布为空')
      return
    }
    triggerUri(uri, `${store.currentProject.name}_物理拓扑图_${scale}x.png`)
  } catch (e: any) {
    message.error(e?.message || `导出 ${scale}x PNG 失败`)
  }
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
defineExpose({
  loadHistory
})
</script>

<style scoped>
.exp-section {
  margin-top: 4px;
}
.tb-redirect-strip {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 8px 12px;
  margin-bottom: 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  font-size: 12px;
  color: #475569;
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

.drawing-card--full {
  grid-column: 1 / -1;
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
