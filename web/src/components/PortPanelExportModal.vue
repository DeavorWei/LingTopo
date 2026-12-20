<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="导出设备端口面板图"
    class="port-panel-export-modal"
    style="width: min(1040px, 95vw)"
    :segmented="{ content: true, footer: true }"
    @update:show="onUpdateShow"
  >
    <div class="ppe-body">
      <!-- 1. Visual Drag-and-Drop Naming Builder -->
      <DeviceNamingBuilder
        v-model="exportConfig.tokens"
        :preview-devices="namingPreviewDevices"
        :format="exportConfig.format"
        :oob-mode="exportConfig.oobMode"
      />

      <!-- 2. Format, Theme & Management/Console Port Settings -->
      <div class="ppe-settings-row">
        <div class="ppe-setting-group">
          <span class="ppe-setting-lbl">导出格式</span>
          <n-radio-group v-model:value="exportConfig.format" size="small">
            <n-radio-button value="png2x">高清 PNG (2x)</n-radio-button>
            <n-radio-button value="png3x">超清 PNG (3x)</n-radio-button>
            <n-radio-button value="svg">矢量 SVG</n-radio-button>
          </n-radio-group>
        </div>

        <div class="ppe-setting-group">
          <span class="ppe-setting-lbl">面板主题</span>
          <n-radio-group v-model:value="exportConfig.theme" size="small">
            <n-radio-button value="light">亮色</n-radio-button>
            <n-radio-button value="dark">暗色</n-radio-button>
          </n-radio-group>
        </div>

        <div class="ppe-setting-group">
          <span class="ppe-setting-lbl">管理/Console口</span>
          <n-radio-group v-model:value="exportConfig.oobMode" size="small">
            <n-radio-button value="hide">不显示</n-radio-button>
            <n-radio-button value="append_right">跟随主图 (排最右)</n-radio-button>
            <n-radio-button value="separate">单独导出 (_管理口)</n-radio-button>
          </n-radio-group>
        </div>
      </div>

      <!-- 3. Device Scope Filter + Selection + Live Faceplate Preview -->
      <div class="ppe-split">
        <div class="ppe-device-pane">
          <div class="ppe-filter-bar">
            <n-select
              v-model:value="roomFilter"
              :options="roomOptions"
              size="small"
              clearable
              placeholder="全部机房"
              style="width: 120px"
            />
            <n-select
              v-model:value="roleFilter"
              :options="roleOptions"
              size="small"
              clearable
              placeholder="全部角色"
              style="width: 120px"
            />
            <n-input
              v-model:value="keyword"
              size="small"
              clearable
              placeholder="搜索主机名/型号/机柜…"
              style="flex: 1; min-width: 120px"
            />
          </div>

          <div class="ppe-select-toolbar">
            <span class="ppe-select-summary tabular-nums">
              已选 <strong>{{ selectedExportableDevices.length }}</strong> / {{ filteredDevices.length }} 台
              <span v-if="skippedEmptyCount > 0" class="ppe-skipped-hint">
                （{{ skippedEmptyCount }} 台无可用端口已自动跳过）
              </span>
            </span>
            <div class="ppe-select-btns">
              <n-button size="tiny" quaternary @click="selectAllFiltered">全选当前</n-button>
              <n-button size="tiny" quaternary @click="clearSelection">清空选择</n-button>
            </div>
          </div>

          <div v-if="loadingPorts" class="ppe-empty">正在读取工程端口数据…</div>
          <div v-else-if="filteredDevices.length === 0" class="ppe-empty">当前筛选条件下暂无设备</div>
          <div v-else class="ppe-device-list">
            <label
              v-for="item in filteredDeviceItems"
              :key="item.device.id"
              class="ppe-device-row"
              :class="{
                'is-disabled': !item.exportable,
                'is-previewing': previewDeviceId === item.device.id
              }"
              @click="previewDeviceId = item.device.id"
            >
              <n-checkbox
                :checked="selectedIds.has(item.device.id)"
                :disabled="!item.exportable"
                @update:checked="(v) => toggleDeviceSelect(item.device.id, v)"
                @click.stop
              />
              <div class="ppe-dev-info">
                <div class="ppe-dev-line1">
                  <strong class="mono">{{ item.device.hostname }}</strong>
                  <span class="ppe-dev-model">{{ item.device.model }}</span>
                </div>
                <div class="ppe-dev-line2">
                  <span>{{ [item.device.room, item.device.cabinet].filter(Boolean).join(' / ') || '未分配位置' }}</span>
                  <span class="tabular-nums">
                    业务 {{ item.businessCount }}口
                    <template v-if="item.oobCount > 0"> · 管理/Con {{ item.oobCount }}口</template>
                  </span>
                </div>
              </div>
              <n-tag v-if="!item.exportable" size="tiny" :bordered="false" type="default">无端口</n-tag>
              <n-tag v-else size="tiny" :bordered="false" type="info">{{ item.imageCount }} 张</n-tag>
            </label>
          </div>
        </div>

        <!-- Live Export Faceplate Preview -->
        <div class="ppe-preview-pane">
          <div class="ppe-preview-hdr">
            <span class="ppe-preview-hdr-title">成图实时预览</span>
            <div class="ppe-preview-hdr-right">
              <n-radio-group
                v-if="exportConfig.oobMode === 'separate' && activePreviewOobSvg"
                v-model:value="previewSubMode"
                size="small"
              >
                <n-radio-button value="main">主图</n-radio-button>
                <n-radio-button value="oob">管理口图</n-radio-button>
              </n-radio-group>
              <span v-if="activePreviewFilename" class="ppe-preview-fname mono" :title="activePreviewFilename">
                {{ activePreviewFilename }}
              </span>
            </div>
          </div>
          <div v-if="loadingPorts" class="ppe-svg-empty">加载中…</div>
          <div v-else-if="!activePreviewSvg" class="ppe-svg-empty">
            {{ previewDevice ? '该设备在当前选项下无可导出的端口' : '请点击左侧任意设备查看成图预览' }}
          </div>
          <div v-else class="ppe-svg-stage" v-html="activePreviewSvg" />
        </div>
      </div>
    </div>

    <template #footer>
      <div class="ppe-footer">
        <div class="ppe-footer-meta tabular-nums">
          <template v-if="exporting">
            <span class="ppe-progress-text">{{ exportProgressText }}</span>
          </template>
          <template v-else>
            共 <strong>{{ selectedExportableDevices.length }}</strong> 台设备，预计生成
            <strong>{{ estimatedImageCount }}</strong> 张
            {{ exportConfig.format === 'svg' ? 'SVG' : 'PNG' }}，打包为 ZIP 下载
          </template>
        </div>
        <div class="ppe-footer-btns">
          <n-button size="small" :disabled="exporting" @click="onUpdateShow(false)">取消</n-button>
          <n-button
            size="small"
            type="primary"
            :loading="exporting"
            :disabled="loadingPorts || estimatedImageCount === 0"
            @click="handleBatchExport"
          >
            打包导出 ZIP ({{ estimatedImageCount }} 张)
          </n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import {
  NModal,
  NRadioGroup,
  NRadioButton,
  NSelect,
  NInput,
  NCheckbox,
  NButton,
  NTag,
  useMessage
} from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import DeviceNamingBuilder from '@/components/common/DeviceNamingBuilder.vue'
import type { DeviceInterface, ProjectDevice } from '@/types/models'
import { buildPortPanelLayout, isManagementOrConsolePort } from '@/utils/port_panel_layout'
import {
  createFilenameDeduplicator,
  loadPortPanelExportConfig,
  renderDeviceNaming,
  savePortPanelExportConfig,
  type PortPanelExportConfig
} from '@/utils/port_panel_naming'
import { renderPortPanelSVG, svgToPngDataUrl, utf8ToBase64 } from '@/utils/port_panel_svg'

const props = withDefaults(
  defineProps<{
    modelValue: boolean
    initialSelectedIds?: string[]
  }>(),
  {
    initialSelectedIds: () => []
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', visible: boolean): void
  (e: 'exported'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const loadedCfg = loadPortPanelExportConfig()
const exportConfig = reactive<PortPanelExportConfig>({
  tokens: loadedCfg.tokens,
  format: loadedCfg.format,
  oobMode: loadedCfg.oobMode,
  theme: loadedCfg.theme
})

watch(
  exportConfig,
  (val) => {
    savePortPanelExportConfig({
      tokens: val.tokens,
      format: val.format,
      oobMode: val.oobMode,
      theme: val.theme
    })
  },
  { deep: true }
)

const loadingPorts = ref(false)
const exporting = ref(false)
const exportProgressText = ref('')
const portsByDevice = ref<Record<string, DeviceInterface[]>>({})
const roomFilter = ref<string | null>(null)
const roleFilter = ref<string | null>(null)
const keyword = ref('')
const selectedIds = ref<Set<string>>(new Set())
const previewDeviceId = ref<string>('')
const previewSubMode = ref<'main' | 'oob'>('main')
let loadSequence = 0

function onUpdateShow(visible: boolean) {
  if (exporting.value && !visible) return
  emit('update:modelValue', visible)
}

function getDevicePorts(deviceId: string): DeviceInterface[] {
  return portsByDevice.value[deviceId] || []
}

function computeDeviceImageInfo(dev: ProjectDevice) {
  const all = getDevicePorts(dev.id)
  let businessCount = 0
  let oobCount = 0
  for (const p of all) {
    if (isManagementOrConsolePort(p)) oobCount++
    else businessCount++
  }
  const mainMode = exportConfig.oobMode === 'append_right' ? 'with_oob_right' : 'business_only'
  const hasMain = mainMode === 'with_oob_right' ? businessCount + oobCount > 0 : businessCount > 0
  const hasSeparateOob = exportConfig.oobMode === 'separate' && oobCount > 0
  const imageCount = (hasMain ? 1 : 0) + (hasSeparateOob ? 1 : 0)
  return {
    businessCount,
    oobCount,
    hasMain,
    hasSeparateOob,
    imageCount,
    exportable: imageCount > 0
  }
}

watch(
  () => props.modelValue,
  async (open) => {
    if (!open || !store.currentProject) return
    const saved = loadPortPanelExportConfig()
    exportConfig.tokens = saved.tokens
    exportConfig.format = saved.format
    exportConfig.oobMode = saved.oobMode
    exportConfig.theme = saved.theme
    roomFilter.value = null
    roleFilter.value = null
    keyword.value = ''
    previewSubMode.value = 'main'

    const seq = ++loadSequence
    const pid = store.currentProject.id
    loadingPorts.value = true
    portsByDevice.value = {}
    selectedIds.value = new Set()
    try {
      const grouped = await api.listAllDeviceInterfaces(pid)
      if (seq !== loadSequence || !props.modelValue || store.currentProject?.id !== pid) return
      portsByDevice.value = grouped || {}
      initSelection()
    } catch (e: any) {
      if (seq === loadSequence) message.error(`加载设备端口失败: ${e?.message || e}`)
    } finally {
      if (seq === loadSequence) loadingPorts.value = false
    }
  },
  { immediate: true }
)

function initSelection() {
  const initialSet = new Set(props.initialSelectedIds || [])
  const next = new Set<string>()
  for (const dev of store.devices) {
    const info = computeDeviceImageInfo(dev)
    if (!info.exportable) continue
    if (initialSet.size === 0 || initialSet.has(dev.id)) {
      next.add(dev.id)
    }
  }
  selectedIds.value = next
  const firstSelected = store.devices.find((d) => next.has(d.id)) || store.devices[0]
  previewDeviceId.value = firstSelected?.id || ''
}

const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const roleOptions = computed(() => {
  const set = new Set<string>()
  for (const d of store.devices) {
    if (d.role?.trim()) set.add(d.role.trim())
  }
  return Array.from(set)
    .sort()
    .map((r) => ({ label: r, value: r }))
})

const filteredDevices = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return store.devices.filter((d) => {
    if (roomFilter.value && d.room !== roomFilter.value) return false
    if (roleFilter.value && d.role !== roleFilter.value) return false
    if (!kw) return true
    return (
      d.hostname.toLowerCase().includes(kw) ||
      d.model.toLowerCase().includes(kw) ||
      (d.cabinet || '').toLowerCase().includes(kw) ||
      (d.room || '').toLowerCase().includes(kw)
    )
  })
})

const filteredDeviceItems = computed(() =>
  filteredDevices.value.map((device) => ({
    device,
    ...computeDeviceImageInfo(device)
  }))
)

const skippedEmptyCount = computed(() =>
  filteredDeviceItems.value.filter((item) => !item.exportable).length
)

const selectedExportableDevices = computed(() =>
  store.devices.filter((d) => selectedIds.value.has(d.id) && computeDeviceImageInfo(d).exportable)
)

const estimatedImageCount = computed(() =>
  selectedExportableDevices.value.reduce((sum, d) => sum + computeDeviceImageInfo(d).imageCount, 0)
)

const namingPreviewDevices = computed(() => {
  if (selectedExportableDevices.value.length > 0) return selectedExportableDevices.value.slice(0, 2)
  return store.devices.slice(0, 2)
})

function toggleDeviceSelect(deviceId: string, checked: boolean) {
  const next = new Set(selectedIds.value)
  if (checked) next.add(deviceId)
  else next.delete(deviceId)
  selectedIds.value = next
}

function selectAllFiltered() {
  const next = new Set(selectedIds.value)
  for (const item of filteredDeviceItems.value) {
    if (item.exportable) next.add(item.device.id)
  }
  selectedIds.value = next
}

function clearSelection() {
  selectedIds.value = new Set()
}

const previewDevice = computed(
  () => store.devices.find((d) => d.id === previewDeviceId.value) || selectedExportableDevices.value[0] || null
)

watch(
  () => [previewDeviceId.value, exportConfig.oobMode],
  () => {
    previewSubMode.value = 'main'
  }
)

const activePreviewBundle = computed(() => {
  const dev = previewDevice.value
  if (!dev) return null
  const ports = getDevicePorts(dev.id)
  const ext = exportConfig.format === 'svg' ? 'svg' : 'png'
  const mainMode = exportConfig.oobMode === 'append_right' ? 'with_oob_right' : 'business_only'
  const mainLayout = buildPortPanelLayout(dev, ports, mainMode)
  const mainNaming = renderDeviceNaming(exportConfig.tokens, dev, {
    used: mainLayout.occupiedPorts,
    total: mainLayout.totalPorts
  })
  const mainSvg =
    mainLayout.totalPorts > 0
      ? renderPortPanelSVG({
          device: dev,
          layout: mainLayout,
          title: mainNaming.title,
          theme: exportConfig.theme
        }).svg
      : ''

  let oobSvg = ''
  let oobFilename = ''
  if (exportConfig.oobMode === 'separate') {
    const oobLayout = buildPortPanelLayout(dev, ports, 'oob_only')
    if (oobLayout.totalPorts > 0) {
      const oobNaming = renderDeviceNaming(exportConfig.tokens, dev, {
        used: oobLayout.occupiedPorts,
        total: oobLayout.totalPorts
      })
      oobSvg = renderPortPanelSVG({
        device: dev,
        layout: oobLayout,
        title: `${oobNaming.title}（管理/Console口）`,
        theme: exportConfig.theme
      }).svg
      oobFilename = `${mainNaming.filenameStem}_管理口.${ext}`
    }
  }
  return {
    mainSvg,
    mainFilename: `${mainNaming.filenameStem}.${ext}`,
    oobSvg,
    oobFilename
  }
})

const activePreviewOobSvg = computed(() => activePreviewBundle.value?.oobSvg || '')
const activePreviewSvg = computed(() => {
  const b = activePreviewBundle.value
  if (!b) return ''
  if (exportConfig.oobMode === 'separate' && previewSubMode.value === 'oob' && b.oobSvg) {
    return b.oobSvg
  }
  return b.mainSvg || b.oobSvg
})
const activePreviewFilename = computed(() => {
  const b = activePreviewBundle.value
  if (!b) return ''
  if (exportConfig.oobMode === 'separate' && previewSubMode.value === 'oob' && b.oobSvg) {
    return b.oobFilename
  }
  return b.mainSvg ? b.mainFilename : b.oobFilename
})

async function handleBatchExport() {
  const proj = store.currentProject
  if (!proj || exporting.value) return
  const targets = selectedExportableDevices.value
  if (targets.length === 0) {
    message.warning('请至少选择一台有可导出端口的设备')
    return
  }

  exporting.value = true
  const ext: 'png' | 'svg' = exportConfig.format === 'svg' ? 'svg' : 'png'
  const pngScale = exportConfig.format === 'png3x' ? 3 : 2
  const dedupe = createFilenameDeduplicator()
  const files: { filename: string; content_base64: string }[] = []

  try {
    const totalExpected = estimatedImageCount.value
    let done = 0
    for (const dev of targets) {
      const ports = getDevicePorts(dev.id)
      const mainMode = exportConfig.oobMode === 'append_right' ? 'with_oob_right' : 'business_only'
      const mainLayout = buildPortPanelLayout(dev, ports, mainMode)
      const mainNaming = renderDeviceNaming(exportConfig.tokens, dev, {
        used: mainLayout.occupiedPorts,
        total: mainLayout.totalPorts
      })

      let mainBaseStem = mainNaming.filenameStem
      if (mainLayout.totalPorts > 0) {
        done++
        exportProgressText.value = `正在渲染第 ${done} / ${totalExpected} 张：${dev.hostname}`
        const rendered = renderPortPanelSVG({
          device: dev,
          layout: mainLayout,
          title: mainNaming.title,
          theme: exportConfig.theme
        })
        const finalName = dedupe(mainNaming.filenameStem, ext)
        mainBaseStem = finalName.replace(new RegExp(`\\.${ext}$`, 'i'), '')
        const contentBase64 =
          ext === 'svg'
            ? utf8ToBase64(rendered.svg)
            : await svgToPngDataUrl(rendered.svg, rendered.width, rendered.height, pngScale, exportConfig.theme)
        files.push({ filename: finalName, content_base64: contentBase64 })
      }

      if (exportConfig.oobMode === 'separate') {
        const oobLayout = buildPortPanelLayout(dev, ports, 'oob_only')
        if (oobLayout.totalPorts > 0) {
          done++
          exportProgressText.value = `正在渲染第 ${done} / ${totalExpected} 张：${dev.hostname}（管理口）`
          const oobNaming = renderDeviceNaming(exportConfig.tokens, dev, {
            used: oobLayout.occupiedPorts,
            total: oobLayout.totalPorts
          })
          const rendered = renderPortPanelSVG({
            device: dev,
            layout: oobLayout,
            title: `${oobNaming.title}（管理/Console口）`,
            theme: exportConfig.theme
          })
          const oobName = dedupe(`${mainBaseStem}_管理口`, ext)
          const contentBase64 =
            ext === 'svg'
              ? utf8ToBase64(rendered.svg)
              : await svgToPngDataUrl(rendered.svg, rendered.width, rendered.height, pngScale, exportConfig.theme)
          files.push({ filename: oobName, content_base64: contentBase64 })
        }
      }
    }

    if (files.length === 0) {
      message.warning('没有生成任何端口面板图片')
      return
    }

    exportProgressText.value = `正在打包 ${files.length} 张图片为 ZIP…`
    await api.exportPortPanelsZip(proj.id, { files })
    const totalSkipped = store.devices.filter((d) => !computeDeviceImageInfo(d).exportable).length
    const skipNote = totalSkipped > 0 ? `（已自动跳过 ${totalSkipped} 台无端口设备）` : ''
    message.success(`已打包导出 ${files.length} 张设备端口面板图 (.zip)${skipNote}`)
    emit('exported')
    emit('update:modelValue', false)
  } catch (e: any) {
    message.error(`导出端口面板图失败: ${e?.message || e}`)
  } finally {
    exporting.value = false
    exportProgressText.value = ''
  }
}
</script>

<style scoped>
.ppe-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.ppe-settings-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}
.ppe-setting-group {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.ppe-setting-lbl {
  font-size: 12px;
  font-weight: 700;
  color: #334155;
}
.ppe-split {
  display: grid;
  grid-template-columns: 360px 1fr;
  gap: 14px;
  min-height: 290px;
}
@media (max-width: 860px) {
  .ppe-split {
    grid-template-columns: 1fr;
  }
}
.ppe-device-pane {
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px;
  background: #ffffff;
  min-width: 0;
}
.ppe-filter-bar {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}
.ppe-select-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11.5px;
  color: #475569;
}
.ppe-skipped-hint {
  color: #94a3b8;
}
.ppe-select-btns {
  display: flex;
  gap: 4px;
}
.ppe-device-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 250px;
  overflow-y: auto;
  padding-right: 2px;
}
.ppe-device-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 8px;
  border-radius: 6px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  cursor: pointer;
  transition: border-color 0.12s ease, background-color 0.12s ease;
}
.ppe-device-row:hover {
  border-color: #93c5fd;
  background: #f8fafc;
}
.ppe-device-row.is-previewing {
  border-color: #2563eb;
  background: #eff6ff;
}
.ppe-device-row.is-disabled {
  opacity: 0.55;
}
.ppe-dev-info {
  flex: 1;
  min-width: 0;
}
.ppe-dev-line1 {
  display: flex;
  align-items: baseline;
  gap: 6px;
  font-size: 12px;
  color: #0f172a;
}
.ppe-dev-model {
  font-size: 11px;
  color: #64748b;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ppe-dev-line2 {
  display: flex;
  justify-content: space-between;
  gap: 6px;
  font-size: 11px;
  color: #64748b;
  margin-top: 1px;
}
.ppe-preview-pane {
  display: flex;
  flex-direction: column;
  gap: 8px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 10px;
  background: #f8fafc;
  min-width: 0;
}
.ppe-preview-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.ppe-preview-hdr-title {
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
}
.ppe-preview-hdr-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.ppe-preview-fname {
  font-size: 11px;
  color: #2563eb;
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ppe-svg-stage {
  flex: 1;
  overflow: auto;
  background: #e2e8f0;
  border-radius: 6px;
  padding: 10px;
  max-height: 290px;
}
.ppe-svg-stage :deep(svg) {
  display: block;
  max-height: 255px;
  width: auto;
  height: auto;
}
.ppe-empty,
.ppe-svg-empty {
  padding: 36px 12px;
  text-align: center;
  font-size: 12px;
  color: #64748b;
}
.ppe-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.ppe-footer-meta {
  font-size: 12.5px;
  color: #334155;
}
.ppe-progress-text {
  color: #2563eb;
  font-weight: 600;
}
.ppe-footer-btns {
  display: flex;
  gap: 8px;
}
</style>
