<template>
  <div class="export-view">
    <!-- 44px Top Subview Header -->
    <header class="exp-toolbar">
      <div class="exp-pills" role="tablist" aria-label="交付与工程出图模块">
        <button
          type="button"
          class="exp-pill"
          :class="{ active: activeTab === 'package' }"
          @click="activeTab = 'package'"
        >
          <PackageCheck :size="13" />
          <span>一键交付与台账</span>
        </button>

        <button
          type="button"
          class="exp-pill"
          :class="{ active: activeTab === 'drawings' }"
          @click="activeTab = 'drawings'"
        >
          <Compass :size="13" />
          <span>工程图纸独立出图</span>
        </button>

        <button
          type="button"
          class="exp-pill"
          :class="{ active: activeTab === 'history' }"
          @click="activeTab = 'history'"
        >
          <History :size="13" />
          <span>导出记录档案</span>
          <span class="exp-cnt tabular-nums">{{ historyList.length }}</span>
        </button>
      </div>

      <div class="exp-toolbar-right">
        <button
          type="button"
          class="status-pill"
          :class="healthBadgeClass"
          title="点击打开或收起设计自检面板"
          @click="void store.toggleHealthPanel()"
        >
          <AlertTriangle v-if="store.healthErrorCount > 0 || store.healthWarningCount > 0" :size="12" />
          <CheckCircle2 v-else :size="12" />
          <span v-if="store.healthErrorCount > 0" class="tabular-nums">自检 {{ store.healthErrorCount }} 错误</span>
          <span v-else-if="store.healthWarningCount > 0" class="tabular-nums">自检 {{ store.healthWarningCount }} 告警</span>
          <span v-else>自检通过</span>
        </button>

        <n-tooltip trigger="hover" placement="bottom-end">
          <template #trigger>
            <span class="status-pill is-static" :class="hasHeadlessPDF ? 'is-ready' : 'is-muted'">
              <CheckCircle2 v-if="hasHeadlessPDF" :size="12" />
              <ShieldCheck v-else :size="12" />
              <span>{{ hasHeadlessPDF ? 'PDF 引擎就绪' : 'PDF 引擎未就绪' }}</span>
            </span>
          </template>
          <template v-if="hasHeadlessPDF">
            当前使用 {{ store.systemInfo?.headless_browser || 'Edge / Chrome' }} 渲染工程图框 PDF
          </template>
          <template v-else>
            本机未检测到 Chrome/Edge，当前仅支持 SVG / PNG / Excel 出图；安装后重启服务即可启用工程图框 PDF
          </template>
        </n-tooltip>
      </div>
    </header>

    <!-- Main Full-Viewport Scrollable Area -->
    <div class="exp-body" :class="{ 'is-history-tab': activeTab === 'history' }">
      <div class="exp-container" :class="{ 'is-full-height': activeTab === 'history' }">
        <!-- Unified Engineering Context & Title Block Summary Strip -->
        <section class="exp-context-bar">
          <div class="ctx-left">
            <div class="ctx-title-row">
              <strong class="ctx-proj-name">{{ store.currentProject?.name || '未选择工程' }}</strong>
              <span v-if="projectCodeVersion" class="ctx-meta-chip tabular-nums">{{ projectCodeVersion }}</span>
            </div>
            <div class="ctx-metrics tabular-nums">
              <span class="ctx-metric">设备 <strong>{{ store.devices.length }}</strong> 台 · 画布 <strong>{{ onCanvasDeviceCount }}</strong></span>
              <span class="ctx-sep">·</span>
              <span class="ctx-metric">链路 <strong>{{ store.links.length }}</strong> 条</span>
              <span class="ctx-sep">·</span>
              <span class="ctx-metric">机柜 <strong>{{ store.racks.length }}</strong> 个</span>
              <button
                v-if="store.bom.missing_length_count > 0"
                type="button"
                class="ctx-warn-chip"
                @click="void store.navigateToView('links', { onlyMissingLength: true })"
              >
                缺线长 {{ store.bom.missing_length_count }}
              </button>
            </div>
          </div>

          <div class="ctx-right">
            <div class="tb-summary">
              <img
                v-if="titleBlock?.logo_data_url"
                :src="titleBlock.logo_data_url"
                alt="单位 Logo"
                class="tb-logo-thumb"
              />
              <div class="tb-summary-text">
                <span class="tb-summary-label">当前图签</span>
                <span class="tb-summary-val" :title="titleBlockSummaryText">
                  {{ titleBlockSummaryText }}
                </span>
              </div>
            </div>
            <n-button size="tiny" type="primary" secondary @click="$emit('goto-titleblock')">
              前往项目设置配置图签 →
            </n-button>
          </div>
        </section>

        <!-- Tab 1: Delivery Package & Spreadsheets -->
        <div v-if="activeTab === 'package'" class="exp-tab-stack">
          <div class="pkg-top-grid">
            <!-- Left: Shared Delivery Options -->
            <section class="exp-card">
              <div class="card-head">
                <div class="card-head-title">
                  <SlidersHorizontal :size="14" class="head-ico" />
                  <strong>共享交付参数</strong>
                </div>
                <span class="scope-tag is-blue">作用于：完整交付包 &amp; LLD 台账</span>
              </div>

              <div class="param-group">
                <div class="param-group-title">LLD 附加工作表</div>
                <div class="check-stack">
                  <n-checkbox v-model:checked="lldForm.includeHealthSheet" size="small">
                    附加「8.设计自检报告」
                  </n-checkbox>
                  <n-checkbox v-model:checked="lldForm.includePortAllocSheet" size="small">
                    附加「9.全量端口分配表」
                  </n-checkbox>
                  <n-checkbox v-model:checked="lldForm.includeCableLabelsSheet" size="small">
                    附加「10.跳线标签打印表」（打包时同步附带施工专表）
                  </n-checkbox>
                </div>
              </div>

              <n-divider style="margin: 12px 0" />

              <div class="param-group">
                <div class="param-group-title">BOM 备品冗余比例</div>
                <n-form label-placement="top" size="small">
                  <n-grid :cols="2" :x-gap="12">
                    <n-form-item-gi label="光模块备品比例 (%)" :show-feedback="false">
                      <n-input-number
                        v-model:value="lldForm.opticSparePct"
                        :min="0"
                        :max="100"
                        :precision="0"
                        style="width: 100%"
                      />
                    </n-form-item-gi>
                    <n-form-item-gi label="线缆备品比例 (%)" :show-feedback="false">
                      <n-input-number
                        v-model:value="lldForm.cableSparePct"
                        :min="0"
                        :max="100"
                        :precision="0"
                        style="width: 100%"
                      />
                    </n-form-item-gi>
                  </n-grid>
                </n-form>
              </div>

              <n-divider style="margin: 12px 0" />

              <div class="param-group">
                <div class="param-group-title">交付包图纸与 PDF 规格</div>
                <n-form label-placement="top" size="small">
                  <n-form-item label="PDF 工程图框幅面（与出图页联动同步）" :show-feedback="false">
                    <n-select v-model:value="paperSize" :options="paperOptions" />
                  </n-form-item>
                </n-form>
                <div class="pdf-toggle-row">
                  <n-checkbox
                    v-model:checked="includePdfInZip"
                    size="small"
                    :disabled="!hasHeadlessPDF"
                    @update:checked="userToggledPdf = true"
                  >
                    打包包含工程图框 PDF（拓扑图 + 机柜立面图）
                  </n-checkbox>
                  <span v-if="!hasHeadlessPDF" class="inline-hint">
                    未检测到本机 Chrome/Edge，当前仅打包矢量 SVG 与 PNG。
                  </span>
                </div>
              </div>
            </section>

            <!-- Right: One-Click Delivery Zip Hero Card + Real-time Manifest -->
            <section class="exp-hero-card">
              <div class="card-head">
                <div class="card-head-title">
                  <FileArchive :size="15" class="head-ico is-primary" />
                  <strong>完整工程交付压缩包 (.zip)</strong>
                </div>
                <n-tag size="small" type="success" :bordered="false">推荐交付</n-tag>
              </div>

              <p class="hero-desc">
                下方清单随左侧参数实时联动，一键生成可直接发送客户或施工方的标准交付包：
              </p>

              <ul class="manifest-list" aria-label="交付包实时文件清单">
                <li
                  v-for="item in manifestItems"
                  :key="item.seq"
                  class="manifest-item"
                  :class="{ 'is-excluded': !item.included, 'is-warn': item.included && item.noteType === 'warn' }"
                >
                  <span class="manifest-seq tabular-nums">{{ item.seq }}</span>
                  <div class="manifest-content">
                    <span class="manifest-name">{{ item.title }}</span>
                    <span class="manifest-meta">{{ item.meta }}</span>
                  </div>
                  <span class="manifest-state" :class="item.included ? (item.noteType === 'warn' ? 'is-warn' : 'is-on') : 'is-off'">
                    {{ item.stateLabel }}
                  </span>
                </li>
              </ul>

              <div class="hero-footer">
                <n-button
                  type="primary"
                  size="medium"
                  block
                  :loading="busy === 'zip'"
                  :disabled="isAnyBusy && busy !== 'zip'"
                  @click="handleDeliveryZip"
                >
                  <template #icon><Download :size="15" /></template>
                  立即打包下载交付 ZIP
                </n-button>
              </div>
            </section>
          </div>

          <!-- Bottom: Independent Single-File Exports -->
          <section class="single-export-section">
            <div class="section-label">
              <Table2 :size="13" />
              <span>单项台账与工程文件独立导出</span>
            </div>

            <div class="single-export-grid">
              <article class="exp-card single-card">
                <div class="single-head">
                  <div class="card-head-title">
                    <FileSpreadsheet :size="14" class="head-ico is-primary" />
                    <strong>完整 LLD 工程台账 (.xlsx)</strong>
                  </div>
                  <span class="scope-tag is-blue">应用上方参数</span>
                </div>
                <p class="card-desc">
                  导出 7 个基础工程表及所选附加工作表，并自动嵌入物理拓扑高清图与备品比例。
                </p>
                <div class="single-footer">
                  <n-button
                    type="primary"
                    secondary
                    size="small"
                    block
                    :loading="busy === 'lld'"
                    :disabled="isAnyBusy && busy !== 'lld'"
                    @click="handleExportLLD"
                  >
                    导出完整 LLD 台账 (.xlsx)
                  </n-button>
                </div>
              </article>

              <article class="exp-card single-card">
                <div class="single-head">
                  <div class="card-head-title">
                    <Table2 :size="14" class="head-ico" />
                    <strong>全量端口分配表 (.xlsx)</strong>
                  </div>
                  <span class="scope-tag is-neutral">独立专表</span>
                </div>
                <p class="card-desc">
                  单独导出所有设备端口使用状态、对端连接与规划备注，不受上方台账选项影响。
                </p>
                <div class="single-footer">
                  <n-button
                    secondary
                    size="small"
                    block
                    :loading="busy === 'ports'"
                    :disabled="isAnyBusy && busy !== 'ports'"
                    @click="handleExportPorts"
                  >
                    导出全量端口分配表 (.xlsx)
                  </n-button>
                </div>
              </article>

              <article class="exp-card single-card">
                <div class="single-head">
                  <div class="card-head-title">
                    <Tag :size="14" class="head-ico" />
                    <strong>A-B 跳线标签打印表 (.xlsx)</strong>
                  </div>
                  <span class="scope-tag is-neutral">独立专表</span>
                </div>
                <p class="card-desc">
                  按施工现场标签机格式单独输出双端跳线标识表，便于打印粘贴与链路核对。
                </p>
                <div class="single-footer">
                  <n-button
                    secondary
                    size="small"
                    block
                    :loading="busy === 'labels'"
                    :disabled="isAnyBusy && busy !== 'labels'"
                    @click="handleExportLabels"
                  >
                    导出 A-B 跳线标签打印表 (.xlsx)
                  </n-button>
                </div>
              </article>

              <article class="exp-card single-card">
                <div class="single-head">
                  <div class="card-head-title">
                    <Archive :size="14" class="head-ico is-amber" />
                    <strong>独立工程源文件 (.ltopo)</strong>
                  </div>
                  <span class="scope-tag is-amber">工程归档</span>
                </div>
                <p class="card-desc">
                  下载当前项目完整 SQLite 工程文件，用于本地备份、版本存档或跨电脑离线交接。
                </p>
                <div class="single-footer">
                  <n-button
                    secondary
                    size="small"
                    block
                    :loading="busy === 'ltopo'"
                    :disabled="isAnyBusy && busy !== 'ltopo'"
                    @click="handleExportLtopo"
                  >
                    导出独立工程文件 (.ltopo)
                  </n-button>
                </div>
              </article>
            </div>
          </section>
        </div>

        <!-- Tab 2: Vector Drawings & Rack Elevations -->
        <div v-else-if="activeTab === 'drawings'" class="exp-tab-stack">
          <!-- Global Drawing Spec Bar -->
          <section class="drawing-spec-bar">
            <div class="spec-left">
              <span class="spec-label">PDF 工程图框纸张规格</span>
              <n-select v-model:value="paperSize" :options="paperOptions" size="small" style="width: 280px" />
              <span class="spec-hint">作用于物理拓扑 PDF、机柜立面 PDF 及一键交付包</span>
            </div>
            <div v-if="!hasHeadlessPDF" class="spec-warn">
              <AlertTriangle :size="13" />
              <span>未检测到本机 Chrome/Edge，PDF 按钮已隐藏，可使用 SVG / PNG 出图</span>
            </div>
          </section>

          <div class="drawing-cards">
            <!-- Card 1: Physical Topology Drawing -->
            <article class="exp-card drawing-card">
              <div class="card-head">
                <div class="card-head-title">
                  <Network :size="15" class="head-ico is-primary" />
                  <strong>物理拓扑架构图</strong>
                </div>
                <span class="count-pill tabular-nums">画布 {{ onCanvasDeviceCount }} 节点 · {{ store.links.length }} 链路</span>
              </div>

              <p class="card-desc">
                自动套用工程图签与所选纸张幅面（{{ paperSize }} 横版），支持矢量 SVG 与多倍率白底高清 PNG。
              </p>

              <div v-if="onCanvasDeviceCount === 0" class="soft-notice">
                <AlertTriangle :size="13" />
                <span>当前拓扑画布暂无节点，导出可能为空图；可先在拓扑画布放置设备。</span>
              </div>

              <div class="drawing-actions">
                <n-button
                  v-if="hasHeadlessPDF"
                  size="small"
                  type="primary"
                  :loading="busy === 'topo_pdf'"
                  :disabled="isAnyBusy && busy !== 'topo_pdf'"
                  @click="handleTopoPDF"
                >
                  导出拓扑 PDF ({{ paperSize }})
                </n-button>
                <n-button
                  size="small"
                  secondary
                  :loading="busy === 'topo_svg'"
                  :disabled="isAnyBusy && busy !== 'topo_svg'"
                  @click="handleTopoSVG"
                >
                  导出矢量 SVG
                </n-button>
                <n-button
                  size="small"
                  secondary
                  :loading="busy === 'topo_png_2'"
                  :disabled="isAnyBusy && busy !== 'topo_png_2'"
                  @click="handleTopoPNG(2)"
                >
                  导出 2x PNG
                </n-button>
                <n-button
                  size="small"
                  secondary
                  :loading="busy === 'topo_png_4'"
                  :disabled="isAnyBusy && busy !== 'topo_png_4'"
                  @click="handleTopoPNG(4)"
                >
                  导出 4x PNG
                </n-button>
              </div>
            </article>

            <!-- Card 2: Rack Elevation Drawing (with local room filter) -->
            <article class="exp-card drawing-card">
              <div class="card-head">
                <div class="card-head-title">
                  <Server :size="15" class="head-ico is-primary" />
                  <strong>机柜立面安装布置图</strong>
                </div>
                <span class="count-pill tabular-nums">{{ filteredRackCount }} 台机柜</span>
              </div>

              <div class="local-scope-box">
                <span class="local-scope-label">机房范围（仅作用于机柜立面图）</span>
                <n-select
                  v-model:value="rackRoom"
                  :options="roomOptions"
                  size="small"
                  clearable
                  placeholder="全部机房"
                />
              </div>

              <p class="card-desc">
                独立生成带 U 位标尺、色标设备块、功耗与承重汇总及工程图签的矢量安装立面图。
              </p>

              <div v-if="store.racks.length === 0" class="soft-notice">
                <AlertTriangle :size="13" />
                <span>当前项目暂无机柜数据，请先在机柜排布视图规划机柜与设备 U 位。</span>
              </div>

              <div class="drawing-actions">
                <n-button
                  v-if="hasHeadlessPDF"
                  size="small"
                  type="primary"
                  :loading="busy === 'rack_pdf'"
                  :disabled="filteredRackCount === 0 || (isAnyBusy && busy !== 'rack_pdf')"
                  @click="handleRackPDF"
                >
                  导出机柜立面 PDF ({{ paperSize }})
                </n-button>
                <n-button
                  size="small"
                  secondary
                  :loading="busy === 'rack_svg'"
                  :disabled="filteredRackCount === 0 || (isAnyBusy && busy !== 'rack_svg')"
                  @click="handleRackSVG"
                >
                  导出机柜立面 SVG
                </n-button>
              </div>
            </article>

            <!-- Card 3: Full-width Port Panel Export Banner -->
            <article class="exp-card drawing-banner">
              <div class="banner-left">
                <div class="card-head-title">
                  <LayoutGrid :size="16" class="head-ico is-primary" />
                  <strong>设备端口面板图（批量自定义命名）</strong>
                  <span class="count-pill tabular-nums">{{ store.devices.length }} 台设备</span>
                </div>
                <p class="card-desc" style="margin: 6px 0 8px">
                  打开独立配置与实时面板预览器，批量生成高清 PNG 或矢量 SVG 端口面板图压缩包 (.zip)。
                </p>
                <div class="feature-chips">
                  <span class="feature-chip">拖拽自定义命名</span>
                  <span class="feature-chip">盒式业务口一排横置</span>
                  <span class="feature-chip">管理 / Console 口分拆</span>
                  <span class="feature-chip">实时预览打包 ZIP</span>
                </div>
              </div>
              <div class="banner-right">
                <n-button
                  type="primary"
                  secondary
                  size="medium"
                  :disabled="isAnyBusy"
                  @click="$emit('open-port-panel-export')"
                >
                  配置并批量导出端口面板图 (.zip) →
                </n-button>
              </div>
            </article>
          </div>
        </div>

        <!-- Tab 3: Export History Archive -->
        <section v-else class="exp-card history-card">
          <div class="history-toolbar">
            <div class="filter-pills">
              <button
                v-for="f in historyFilters"
                :key="f.key"
                type="button"
                class="filter-pill"
                :class="{ active: historyFilter === f.key }"
                @click="historyFilter = f.key"
              >
                <span>{{ f.label }}</span>
                <span class="filter-cnt tabular-nums">{{ f.count }}</span>
              </button>
            </div>

            <div class="history-toolbar-right">
              <span class="history-hint">保留最近 20 次服务端导出归档（前端直出的 SVG / PNG / .ltopo 不计入）</span>
              <n-button size="small" secondary :loading="loadingHistory" @click="loadHistory">
                <template #icon><RefreshCw :size="13" /></template>
                刷新列表
              </n-button>
            </div>
          </div>

          <div v-if="filteredHistoryList.length === 0 && !loadingHistory" class="history-empty">
            <FileText :size="32" class="empty-ico" />
            <div class="empty-title">
              {{ historyList.length === 0 ? '暂无服务端导出归档记录' : '当前分类下暂无导出记录' }}
            </div>
            <div class="empty-desc">
              {{
                historyList.length === 0
                  ? '生成完整交付包、LLD 台账、PDF 或机柜立面 SVG 后，系统会自动在此留档便于重复下载。'
                  : '可切换上方分类查看其他类型的导出记录。'
              }}
            </div>
            <n-button
              v-if="historyList.length === 0"
              size="small"
              type="primary"
              secondary
              @click="activeTab = 'package'"
            >
              前往一键交付打包 →
            </n-button>
            <n-button v-else size="small" secondary @click="historyFilter = 'all'">
              查看全部记录
            </n-button>
          </div>

          <n-data-table
            v-else
            :columns="historyColumns"
            :data="filteredHistoryList"
            :loading="loadingHistory"
            :row-key="(r: ExportHistoryItem) => r.id"
            size="small"
            striped
            :bordered="true"
            flex-height
            style="flex: 1; min-height: 220px"
          />
        </section>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, h } from 'vue'
import {
  NButton,
  NCheckbox,
  NDataTable,
  NDivider,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NInputNumber,
  NPopconfirm,
  NSelect,
  NTag,
  NTooltip,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import {
  AlertTriangle,
  Archive,
  CheckCircle2,
  Compass,
  Download,
  FileArchive,
  FileSpreadsheet,
  FileText,
  History,
  LayoutGrid,
  Network,
  PackageCheck,
  RefreshCw,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  Table2,
  Tag,
  Trash2
} from 'lucide-vue-next'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import type { ExportHistoryItem } from '@/types/models'

const props = defineProps<{
  capturePNG: (scale?: number) => Promise<string>
  captureSVG: () => Promise<string>
}>()

defineEmits<{
  (e: 'goto-titleblock'): void
  (e: 'open-port-panel-export'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const { exportTab: activeTab } = storeToRefs(useNavigationStore())

type HistoryFilterKey = 'all' | 'zip' | 'excel' | 'drawing'

const busy = ref('')
const isAnyBusy = computed(() => Boolean(busy.value))
const loadingHistory = ref(false)
const paperSize = ref('A3')
const rackRoom = ref<string | null>(null)
const historyList = ref<ExportHistoryItem[]>([])
const historyLoadedOnce = ref(false)
const historyFilter = ref<HistoryFilterKey>('all')

const hasHeadlessPDF = computed(() => Boolean(store.systemInfo?.headless_pdf))
const userToggledPdf = ref(false)
const includePdfInZip = ref(hasHeadlessPDF.value)

watch(hasHeadlessPDF, (ready) => {
  if (!userToggledPdf.value) {
    includePdfInZip.value = ready
  }
})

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

const onCanvasDeviceCount = computed(() => store.devices.filter((d) => d.on_canvas).length)

const filteredRackCount = computed(() => {
  if (!rackRoom.value) return store.racks.length
  return store.racks.filter((r) => r.room === rackRoom.value).length
})

const projectCodeVersion = computed(() => {
  const p = store.currentProject
  if (!p) return ''
  return [p.project_code, p.version].filter(Boolean).join(' · ')
})

const titleBlock = computed(() => store.projectSettings?.title_block)

const titleBlockSummaryText = computed(() => {
  const tb = titleBlock.value
  if (!tb || (!tb.company && !tb.drawing_no && !tb.drawing_title && !tb.logo_data_url)) {
    return '未配置（使用默认工程名）'
  }
  const parts = [tb.company || '未设单位']
  if (tb.drawing_no) parts.push(tb.drawing_no)
  return parts.join(' · ')
})

const healthBadgeClass = computed(() => {
  if (store.healthErrorCount > 0) return 'is-error'
  if (store.healthWarningCount > 0) return 'is-warning'
  return 'is-ready'
})

const manifestItems = computed(() => {
  const sheets = ['7 个基础表']
  if (lldForm.includeHealthSheet) sheets.push('8.自检报告')
  if (lldForm.includePortAllocSheet) sheets.push('9.端口分配')
  if (lldForm.includeCableLabelsSheet) sheets.push('10.跳线标签')

  const spareParts: string[] = []
  if ((lldForm.opticSparePct || 0) > 0) spareParts.push(`光模块备品 ${lldForm.opticSparePct}%`)
  if ((lldForm.cableSparePct || 0) > 0) spareParts.push(`线缆备品 ${lldForm.cableSparePct}%`)
  const lldMeta = [sheets.join(' + '), ...spareParts].join(' · ')

  const pdfEnabled = hasHeadlessPDF.value && includePdfInZip.value
  const pdfState = !hasHeadlessPDF.value
    ? '需 Chrome/Edge'
    : includePdfInZip.value
      ? '已包含'
      : '已取消勾选'

  return [
    {
      seq: '01',
      title: 'LLD 全量台账 (.xlsx)',
      meta: lldMeta,
      included: true,
      noteType: 'ok' as const,
      stateLabel: '已包含'
    },
    {
      seq: '02',
      title: '施工跳线标签打印专表 (.xlsx)',
      meta: lldForm.includeCableLabelsSheet ? '与「10.跳线标签打印表」联动附带' : '勾选左侧第 10 表后自动打包',
      included: lldForm.includeCableLabelsSheet,
      noteType: 'ok' as const,
      stateLabel: lldForm.includeCableLabelsSheet ? '已包含' : '已取消勾选'
    },
    {
      seq: '03 / 04',
      title: '物理拓扑图 (2x PNG + 矢量 SVG)',
      meta: onCanvasDeviceCount.value > 0
        ? `当前画布 ${onCanvasDeviceCount.value} 个节点 · ${store.links.length} 条链路`
        : '当前画布为空，打包时将自动跳过',
      included: onCanvasDeviceCount.value > 0,
      noteType: onCanvasDeviceCount.value > 0 ? 'ok' as const : 'warn' as const,
      stateLabel: onCanvasDeviceCount.value > 0 ? '已包含' : '画布为空'
    },
    {
      seq: '05',
      title: '全项目机柜立面布置图 (.svg)',
      meta: store.racks.length > 0 ? `覆盖全部 ${store.racks.length} 个机柜` : '当前暂无机柜数据',
      included: store.racks.length > 0,
      noteType: store.racks.length > 0 ? 'ok' as const : 'warn' as const,
      stateLabel: store.racks.length > 0 ? '已包含' : '无机柜'
    },
    {
      seq: '06 / 07',
      title: `工程图框 PDF（拓扑 + 机柜 · ${paperSize.value} 横版）`,
      meta: pdfEnabled
        ? `自动套用图签，纸张 ${paperSize.value}`
        : !hasHeadlessPDF.value
          ? '本机未检测到 Chrome/Edge 渲染引擎'
          : '已在左侧取消包含 PDF',
      included: pdfEnabled,
      noteType: 'ok' as const,
      stateLabel: pdfState
    },
    {
      seq: '08',
      title: '独立工程存档 (.ltopo) & MANIFEST.txt',
      meta: '完整 SQLite 工程存档及交付物文件校验清单',
      included: true,
      noteType: 'ok' as const,
      stateLabel: '已包含'
    }
  ]
})

function historyCategory(kind: string): Exclude<HistoryFilterKey, 'all'> {
  if (kind === 'delivery_zip') return 'zip'
  if (kind.endsWith('_xlsx')) return 'excel'
  return 'drawing'
}

const historyFilters = computed(() => {
  const counts = { all: historyList.value.length, zip: 0, excel: 0, drawing: 0 }
  for (const item of historyList.value) {
    counts[historyCategory(item.kind)]++
  }
  return [
    { key: 'all' as HistoryFilterKey, label: '全部', count: counts.all },
    { key: 'zip' as HistoryFilterKey, label: '完整交付包', count: counts.zip },
    { key: 'excel' as HistoryFilterKey, label: 'Excel 台账', count: counts.excel },
    { key: 'drawing' as HistoryFilterKey, label: '工程图纸', count: counts.drawing }
  ]
})

const filteredHistoryList = computed(() => {
  if (historyFilter.value === 'all') return historyList.value
  return historyList.value.filter((item) => historyCategory(item.kind) === historyFilter.value)
})

function kindMeta(kind: string): { label: string; type: 'success' | 'info' | 'warning' | 'primary' | 'default' } {
  switch (kind) {
    case 'delivery_zip':
      return { label: '完整交付包', type: 'success' }
    case 'lld_xlsx':
      return { label: 'LLD 台账', type: 'info' }
    case 'port_alloc_xlsx':
      return { label: '端口分配表', type: 'info' }
    case 'cable_labels_xlsx':
      return { label: '跳线标签表', type: 'info' }
    case 'topology_pdf':
      return { label: '拓扑 PDF', type: 'warning' }
    case 'rack_pdf':
      return { label: '机柜 PDF', type: 'warning' }
    case 'rack_svg':
      return { label: '机柜 SVG', type: 'default' }
    case 'port_panels_zip':
      return { label: '端口面板包', type: 'primary' }
    default:
      return { label: kind, type: 'default' }
  }
}

function formatBytes(size: number): string {
  if (!Number.isFinite(size) || size <= 0) return '0 B'
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(2)} MB`
}

onMounted(() => {
  void loadHistory()
})

watch(
  [() => store.currentProject?.id, () => store.projectEpoch],
  () => {
    ++historyRequest
    historyLoadedOnce.value = false
    rackRoom.value = ''
    historyList.value = []
    loadingHistory.value = false
    if (store.currentProject) {
      void loadHistory()
    } else {
      historyList.value = []
    }
  },
  { flush: 'sync' }
)

watch(activeTab, (tab) => {
  if (tab === 'history' && !historyLoadedOnce.value) {
    void loadHistory()
  }
})

let historyRequest = 0
async function loadHistory() {
  const request = ++historyRequest
  const context = store.captureProjectContext()
  if (!context) {
    historyList.value = []
    loadingHistory.value = false
    return
  }
  const isCurrent = () => request === historyRequest && store.isProjectContextCurrent(context)
  loadingHistory.value = true
  try {
    const history = await api.listExportHistory(context.projectId)
    if (!isCurrent()) return
    historyList.value = history || []
    historyLoadedOnce.value = true
  } catch (e: any) {
    if (!isCurrent()) return
    historyList.value = []
    message.error(e?.message || '加载导出历史失败')
  } finally {
    if (isCurrent()) loadingHistory.value = false
  }
}

async function handleDeliveryZip() {
  const context = store.captureProjectContext()
  if (!context) return
  busy.value = 'zip'
  try {
    const png = await props.capturePNG(2)
    if (!store.isProjectContextCurrent(context)) return
    const svg = await props.captureSVG()
    if (!store.isProjectContextCurrent(context)) return
    await api.exportDeliveryPackage(context.projectId, {
      topology_png_data_url: png,
      topology_svg_markup: svg,
      paper_size: paperSize.value,
      include_pdf: hasHeadlessPDF.value && includePdfInZip.value,
      include_health_sheet: lldForm.includeHealthSheet,
      include_port_alloc_sheet: lldForm.includePortAllocSheet,
      include_cable_labels_sheet: lldForm.includeCableLabelsSheet,
      include_network_sheets: store.hasL2L3Data,
      optic_spare_ratio: (lldForm.opticSparePct || 0) / 100,
      cable_spare_ratio: (lldForm.cableSparePct || 0) / 100
    })
    if (!store.isProjectContextCurrent(context)) return
    message.success('完整交付压缩包 (.zip) 已生成并开始下载')
    await loadHistory()
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '打包交付包失败')
  } finally {
    busy.value = ''
  }
}

async function handleExportLLD() {
  const context = store.captureProjectContext()
  if (!context) return
  busy.value = 'lld'
  try {
    const png = await props.capturePNG(2)
    if (!store.isProjectContextCurrent(context)) return
    await api.exportLLDWorkbook(context.projectId, {
      topology_png_data_url: png,
      include_health_sheet: lldForm.includeHealthSheet,
      include_port_alloc_sheet: lldForm.includePortAllocSheet,
      include_cable_labels_sheet: lldForm.includeCableLabelsSheet,
      include_network_sheets: store.hasL2L3Data,
      optic_spare_ratio: (lldForm.opticSparePct || 0) / 100,
      cable_spare_ratio: (lldForm.cableSparePct || 0) / 100
    })
    if (!store.isProjectContextCurrent(context)) return
    message.success('LLD Excel 台账导出成功')
    await loadHistory()
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '导出 LLD 台账失败')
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
    message.error(e?.message || '导出端口分配表失败')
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
    message.error(e?.message || '导出跳线标签表失败')
  } finally {
    busy.value = ''
  }
}

async function handleExportLtopo() {
  if (!store.currentProject) return
  busy.value = 'ltopo'
  try {
    await api.downloadProjectFile(store.currentProject.id)
    message.success('独立工程文件 (.ltopo) 已开始下载')
  } catch (e: any) {
    message.error(e?.message || '下载工程失败')
  } finally {
    busy.value = ''
  }
}

async function handleTopoPDF() {
  const context = store.captureProjectContext()
  if (!context) return
  busy.value = 'topo_pdf'
  try {
    const svg = await props.captureSVG()
    if (!store.isProjectContextCurrent(context)) return
    const png = await props.capturePNG(2)
    if (!store.isProjectContextCurrent(context)) return
    if (!svg && !png) {
      message.warning('当前拓扑画布为空')
      return
    }
    await api.exportTopologyPDF(context.projectId, {
      svg_markup: svg,
      image_data_url: png,
      paper_size: paperSize.value
    })
    if (!store.isProjectContextCurrent(context)) return
    message.success(`${paperSize.value} 工程图框拓扑 PDF 已导出`)
    await loadHistory()
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '导出拓扑 PDF 失败')
  } finally {
    busy.value = ''
  }
}

async function handleTopoSVG() {
  const context = store.captureProjectContext()
  if (!context) return
  const projectName = store.currentProject?.name || ''
  busy.value = 'topo_svg'
  try {
    const svg = await props.captureSVG()
    if (!store.isProjectContextCurrent(context)) return
    if (!svg) {
      message.warning('当前拓扑画布为空')
      return
    }
    const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    triggerUri(url, `${projectName}_物理拓扑矢量图.svg`)
    setTimeout(() => URL.revokeObjectURL(url), 2000)
    message.success('矢量 SVG 拓扑图已开始下载')
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '导出矢量 SVG 失败')
  } finally {
    busy.value = ''
  }
}

async function handleTopoPNG(scale: number) {
  const context = store.captureProjectContext()
  if (!context) return
  const projectName = store.currentProject?.name || ''
  busy.value = `topo_png_${scale}`
  try {
    const uri = await props.capturePNG(scale)
    if (!store.isProjectContextCurrent(context)) return
    if (!uri) {
      message.warning('当前拓扑画布为空')
      return
    }
    triggerUri(uri, `${projectName}_物理拓扑图_${scale}x.png`)
    message.success(`${scale}x PNG 拓扑图已开始下载`)
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || `导出 ${scale}x PNG 失败`)
  } finally {
    busy.value = ''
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
    message.error(e?.message || '导出机柜立面 SVG 失败')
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
    message.error(e?.message || '导出机柜立面 PDF 失败')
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

async function handleDeleteHistory(id: string) {
  if (!store.currentProject) return
  try {
    await api.deleteExportHistory(store.currentProject.id, id)
    message.success('已删除导出记录')
    await loadHistory()
  } catch (e: any) {
    message.error(e?.message || '删除导出记录失败')
  }
}

const historyColumns: DataTableColumns<ExportHistoryItem> = [
  {
    title: '类型',
    key: 'kind',
    width: 118,
    render: (r) => {
      const meta = kindMeta(r.kind)
      return h(NTag, { size: 'small', bordered: false, type: meta.type }, { default: () => meta.label })
    }
  },
  { title: '文件名', key: 'filename', minWidth: 260, ellipsis: { tooltip: true }, className: 'mono' },
  {
    title: '大小',
    key: 'size_bytes',
    width: 100,
    align: 'right',
    className: 'tabular-nums',
    render: (r) => formatBytes(r.size_bytes)
  },
  { title: '导出时间', key: 'created_at', width: 165, className: 'tabular-nums' },
  {
    title: '操作',
    key: 'actions',
    width: 130,
    align: 'center',
    render: (r) =>
      h('div', { style: 'display:flex;gap:12px;justify-content:center;align-items:center;' }, [
        h(
          NButton,
          {
            text: true,
            size: 'small',
            type: 'primary',
            onClick: async () => {
              const context = store.captureProjectContext()
              if (!context) return
              try {
                await api.downloadExportHistory(context.projectId, r.id, r.filename)
              } catch (e: any) {
                if (store.isProjectContextCurrent(context)) message.error(e?.message || '下载历史导出文件失败')
              }
            }
          },
          { icon: () => h(Download, { size: 13 }), default: () => '下载' }
        ),
        h(
          NPopconfirm,
          {
            positiveText: '删除',
            negativeText: '取消',
            positiveButtonProps: { type: 'error', size: 'tiny' },
            onPositiveClick: () => handleDeleteHistory(r.id)
          },
          {
            trigger: () =>
              h(
                NButton,
                { text: true, size: 'small', type: 'error' },
                { icon: () => h(Trash2, { size: 13 }), default: () => '删除' }
              ),
            default: () => '确认删除这条导出归档记录？删除后无法恢复。'
          }
        )
      ])
  }
]

defineExpose({
  loadHistory
})
</script>

<style scoped>
.export-view {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--lt-bg);
  overflow: hidden;
}

.exp-toolbar {
  height: 44px;
  min-height: 44px;
  padding: 0 14px;
  background: var(--lt-surface);
  border-bottom: 1px solid var(--lt-border);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.exp-pills {
  display: flex;
  align-items: center;
  gap: 6px;
}

.exp-pill {
  height: 28px;
  padding: 0 11px;
  border: 1px solid var(--lt-border);
  background: var(--lt-surface);
  color: var(--lt-text-secondary);
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  transition: all 0.14s ease;
}

.exp-pill:hover {
  border-color: var(--lt-border-strong);
  color: var(--lt-text);
}

.exp-pill.active {
  background: var(--lt-primary-soft);
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}

.exp-cnt {
  font-size: 11px;
  padding: 0 6px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  line-height: 16px;
}

.exp-pill.active .exp-cnt {
  background: rgba(37, 99, 235, 0.14);
  color: #1d4ed8;
}

.exp-toolbar-right {
  display: flex;
  align-items: center;
  gap: 8px;
}

.status-pill {
  height: 24px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid transparent;
  font-size: 11.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
  transition: opacity 0.14s ease;
}

.status-pill.is-static {
  cursor: default;
}

.status-pill:not(.is-static):hover {
  opacity: 0.85;
}

.status-pill.is-ready {
  background: #ecfdf5;
  border-color: #a7f3d0;
  color: #047857;
}

.status-pill.is-warning {
  background: #fffbeb;
  border-color: #fde68a;
  color: #b45309;
}

.status-pill.is-error {
  background: #fef2f2;
  border-color: #fecaca;
  color: #b91c1c;
}

.status-pill.is-muted {
  background: #f1f5f9;
  border-color: #e2e8f0;
  color: #64748b;
}

.exp-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 16px 20px 24px;
  display: flex;
  flex-direction: column;
}

.exp-body.is-history-tab {
  overflow: hidden;
  padding-bottom: 16px;
}

.exp-container {
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.exp-container.is-full-height {
  flex: 1;
  min-height: 0;
}

.exp-context-bar {
  background: var(--lt-surface);
  border: 1px solid var(--lt-border);
  border-radius: 10px;
  padding: 11px 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.ctx-left {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.ctx-title-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.ctx-proj-name {
  font-size: 14px;
  font-weight: 600;
  color: var(--lt-text);
}

.ctx-meta-chip {
  font-size: 11px;
  color: var(--lt-text-secondary);
  background: var(--lt-surface-muted);
  border: 1px solid var(--lt-border);
  border-radius: 4px;
  padding: 0 6px;
  line-height: 18px;
}

.ctx-metrics {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
  color: var(--lt-text-muted);
}

.ctx-metric strong {
  color: var(--lt-text-secondary);
  font-weight: 600;
}

.ctx-sep {
  opacity: 0.5;
}

.ctx-warn-chip {
  border: 1px solid #fde68a;
  background: #fffbeb;
  color: #b45309;
  font-size: 11px;
  font-weight: 600;
  padding: 0 7px;
  border-radius: 999px;
  line-height: 18px;
  cursor: pointer;
}

.ctx-warn-chip:hover {
  background: #fef3c7;
}

.ctx-right {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.tb-summary {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-right: 12px;
  border-right: 1px solid var(--lt-border);
}

.tb-logo-thumb {
  height: 24px;
  max-width: 72px;
  object-fit: contain;
  border: 1px solid var(--lt-border);
  border-radius: 4px;
  padding: 1px 3px;
  background: #ffffff;
}

.tb-summary-text {
  display: flex;
  flex-direction: column;
  line-height: 1.25;
}

.tb-summary-label {
  font-size: 10.5px;
  color: var(--lt-text-muted);
}

.tb-summary-val {
  font-size: 12px;
  font-weight: 500;
  color: var(--lt-text-secondary);
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.exp-tab-stack {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.pkg-top-grid {
  display: grid;
  grid-template-columns: minmax(340px, 1fr) minmax(400px, 1.15fr);
  gap: 14px;
  align-items: stretch;
}

@media (max-width: 960px) {
  .pkg-top-grid {
    grid-template-columns: 1fr;
  }
}

.exp-card,
.exp-hero-card {
  background: var(--lt-surface);
  border: 1px solid var(--lt-border);
  border-radius: 10px;
  padding: 16px;
  display: flex;
  flex-direction: column;
}

.exp-hero-card {
  background: linear-gradient(180deg, #f8fbff 0%, #ffffff 68%);
  border-color: #bfdbfe;
}

.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.card-head-title {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13.5px;
  color: var(--lt-text);
  min-width: 0;
}

.head-ico {
  color: var(--lt-text-secondary);
  flex-shrink: 0;
}

.head-ico.is-primary {
  color: var(--lt-primary);
}

.head-ico.is-amber {
  color: #b45309;
}

.scope-tag {
  font-size: 11px;
  font-weight: 500;
  padding: 1px 7px;
  border-radius: 999px;
  white-space: nowrap;
  flex-shrink: 0;
}

.scope-tag.is-blue {
  background: var(--lt-primary-soft);
  color: #1d4ed8;
  border: 1px solid #bfdbfe;
}

.scope-tag.is-neutral {
  background: var(--lt-surface-muted);
  color: var(--lt-text-muted);
  border: 1px solid var(--lt-border);
}

.scope-tag.is-amber {
  background: #fffbeb;
  color: #b45309;
  border: 1px solid #fde68a;
}

.param-group-title {
  font-size: 12px;
  font-weight: 600;
  color: var(--lt-text-secondary);
  margin-bottom: 8px;
}

.check-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.pdf-toggle-row {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.inline-hint {
  font-size: 11.5px;
  color: var(--lt-text-muted);
  padding-left: 22px;
}

.hero-desc {
  margin: 0 0 10px;
  font-size: 12px;
  color: var(--lt-text-secondary);
  line-height: 1.5;
}

.manifest-list {
  list-style: none;
  padding: 0;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: 7px;
  flex: 1;
}

.manifest-item {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 7px;
  background: #ffffff;
  border: 1px solid var(--lt-border);
  transition: opacity 0.14s ease, border-color 0.14s ease;
}

.manifest-item.is-excluded {
  background: var(--lt-surface-muted);
  border-style: dashed;
  opacity: 0.72;
}

.manifest-item.is-warn {
  background: #fffbeb;
  border-color: #fde68a;
}

.manifest-seq {
  font-size: 11px;
  font-weight: 600;
  color: var(--lt-primary);
  background: var(--lt-primary-soft);
  border-radius: 5px;
  padding: 2px 6px;
  min-width: 44px;
  text-align: center;
  flex-shrink: 0;
}

.manifest-item.is-excluded .manifest-seq {
  color: var(--lt-text-muted);
  background: #e2e8f0;
}

.manifest-item.is-warn .manifest-seq {
  color: #b45309;
  background: #fef3c7;
}

.manifest-content {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.manifest-name {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--lt-text);
}

.manifest-item.is-excluded .manifest-name {
  color: var(--lt-text-secondary);
}

.manifest-meta {
  font-size: 11.5px;
  color: var(--lt-text-muted);
}

.manifest-state {
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}

.manifest-state.is-on {
  color: #059669;
}

.manifest-state.is-off {
  color: var(--lt-text-muted);
}

.manifest-state.is-warn {
  color: #b45309;
}

.hero-footer {
  margin-top: 14px;
}

.single-export-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.section-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--lt-text-secondary);
  padding-left: 2px;
}

.single-export-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(235px, 1fr));
  gap: 12px;
  align-items: stretch;
}

.single-card {
  padding: 14px;
  gap: 8px;
}

.single-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 6px;
  flex-wrap: wrap;
}

.card-desc {
  margin: 0;
  font-size: 12px;
  color: var(--lt-text-muted);
  line-height: 1.55;
}

.single-footer {
  margin-top: auto;
  padding-top: 6px;
}

.drawing-spec-bar {
  background: var(--lt-surface);
  border: 1px solid var(--lt-border);
  border-radius: 10px;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.spec-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.spec-label {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--lt-text);
}

.spec-hint {
  font-size: 12px;
  color: var(--lt-text-muted);
}

.spec-warn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  color: #b45309;
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 6px;
  padding: 4px 9px;
}

.drawing-cards {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
  align-items: stretch;
}

@media (max-width: 860px) {
  .drawing-cards {
    grid-template-columns: 1fr;
  }
}

.drawing-card {
  gap: 10px;
  min-height: 215px;
}

.count-pill {
  font-size: 11px;
  font-weight: 500;
  color: var(--lt-text-secondary);
  background: var(--lt-surface-muted);
  border: 1px solid var(--lt-border);
  border-radius: 999px;
  padding: 1px 8px;
  white-space: nowrap;
}

.local-scope-box {
  background: var(--lt-surface-muted);
  border: 1px solid var(--lt-border);
  border-radius: 7px;
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.local-scope-label {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--lt-text-secondary);
}

.soft-notice {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: #b45309;
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 6px;
  padding: 6px 9px;
}

.drawing-actions {
  margin-top: auto;
  padding-top: 6px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.drawing-banner {
  grid-column: 1 / -1;
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
  flex-wrap: wrap;
}

.banner-left {
  flex: 1;
  min-width: 260px;
}

.feature-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.feature-chip {
  font-size: 11px;
  color: var(--lt-text-secondary);
  background: var(--lt-surface-muted);
  border: 1px solid var(--lt-border);
  border-radius: 999px;
  padding: 2px 8px;
}

.banner-right {
  flex-shrink: 0;
}

.history-card {
  flex: 1;
  min-height: 0;
  gap: 12px;
  overflow: hidden;
}

.history-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.filter-pills {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.filter-pill {
  height: 26px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid var(--lt-border);
  background: var(--lt-surface);
  color: var(--lt-text-secondary);
  font-size: 12px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
}

.filter-pill:hover {
  border-color: var(--lt-border-strong);
}

.filter-pill.active {
  background: var(--lt-primary-soft);
  border-color: #93c5fd;
  color: #1d4ed8;
  font-weight: 600;
}

.filter-cnt {
  font-size: 11px;
  color: var(--lt-text-muted);
}

.filter-pill.active .filter-cnt {
  color: #1d4ed8;
}

.history-toolbar-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.history-hint {
  font-size: 12px;
  color: var(--lt-text-muted);
}

.history-empty {
  flex: 1;
  min-height: 260px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  text-align: center;
  padding: 32px 16px;
  background: var(--lt-surface-muted);
  border: 1px dashed var(--lt-border-strong);
  border-radius: 8px;
}

.empty-ico {
  color: var(--lt-text-muted);
  opacity: 0.65;
}

.empty-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--lt-text);
}

.empty-desc {
  font-size: 12.5px;
  color: var(--lt-text-muted);
  max-width: 420px;
  line-height: 1.5;
  margin-bottom: 4px;
}
</style>
