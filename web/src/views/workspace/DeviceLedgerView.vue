<template>
  <div class="ledger-shell">
    <!-- Toolbar Row 1: 44px KPI Quick Pills + Primary Actions -->
    <div class="ledger-row1">
      <div class="kpi-pills">
        <button
          v-for="pill in kpiPills"
          :key="pill.key"
          class="kpi-pill"
          :class="{ active: kpiFilter === pill.key, warn: pill.warn && pill.count > 0 }"
          @click="kpiFilter = pill.key"
        >
          <span>{{ pill.label }}</span>
          <span class="kpi-count tabular-nums">{{ pill.count }}</span>
        </button>
      </div>

      <div class="row1-actions">
        <n-button size="small" secondary @click="tagManagerVisible = true">标签管理</n-button>
        <n-button size="small" type="primary" @click="$emit('create-device')">
          <template #icon><Plus :size="14" /></template>
          新增设备
        </n-button>
        <n-button size="small" secondary @click="$emit('batch-create')">
          批量创建
        </n-button>
        <n-dropdown trigger="click" :options="ioMenuOptions" @select="handleIOCommand">
          <n-button size="small" secondary :loading="exporting">
            导入 / 导出
            <ChevronDown :size="13" style="margin-left: 4px" />
          </n-button>
        </n-dropdown>
        <n-button size="small" secondary @click="$emit('export-port-panels', selectedRowKeys.length > 0 ? [...selectedRowKeys] : [])">
          导出端口图
        </n-button>
        <n-button size="small" secondary @click="openMgmtIPModal(false)">
          分配 IP
        </n-button>
        <n-button size="small" secondary data-testid="open-column-settings" @click="columnSettingsVisible = true">
          <template #icon><Settings2 :size="14" /></template>
          列设置
        </n-button>
      </div>
    </div>

    <!-- Toolbar Row 2: 40px Search/Filter Bar <-> In-Place Batch Action Bar -->
    <div v-if="selectedRowKeys.length === 0" class="ledger-row2">
      <div class="filter-controls">
        <div class="keyword-filter-group">
          <KeywordFieldSelect v-model:value="keywordField" scope="devices" />
          <n-input
            ref="searchInputRef"
            v-model:value="filters.keyword"
            size="small" clearable
            :placeholder="keywordPlaceholder('devices', keywordField, regexEnabled)"
            :status="keywordError ? 'error' : undefined"
            :aria-invalid="!!keywordError" aria-describedby="device-keyword-status"
            class="keyword-input"
            @compositionstart="onCompositionStart" @compositionend="onCompositionEnd"
            @keydown.enter="onEnter"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <RegexFilterButton v-model:enabled="regexEnabled" />
        </div>
        <n-select
          v-model:value="filters.region"
          :options="regionOptions"
          size="small"
          clearable
          placeholder="区域"
          style="width: 112px"
        />
        <n-select
          v-model:value="filters.room"
          :options="roomOptions"
          size="small"
          clearable
          placeholder="机房"
          style="width: 120px"
        />
        <n-select
          v-model:value="filters.category"
          :options="categoryOptions"
          size="small"
          clearable
          placeholder="设备分类"
          style="width: 112px"
        />
        <n-select
          v-model:value="filters.form_factor"
          :options="formFactorOptions"
          size="small"
          clearable
          placeholder="硬件形态"
          style="width: 108px"
        />
        <DeviceTagFilter v-model="filters.tags" v-model:mode="filters.tagMode" :options="tagOptions" style="width: 200px" />
        <n-popover trigger="click" placement="bottom-end" :width="260">
          <template #trigger>
            <n-button size="small" secondary :type="hasMoreFilters ? 'primary' : 'default'">
              更多筛选{{ hasMoreFilters ? ' ●' : '' }}
            </n-button>
          </template>
          <div class="more-filter-pop">
            <div class="mf-lbl">网络层级</div>
            <n-select v-model:value="filters.tier" :options="tierOptions" size="small" clearable placeholder="全部层级" />
            <div class="mf-lbl">机柜编号</div>
            <n-select v-model:value="filters.cabinet" :options="cabinetOptions" size="small" clearable filterable placeholder="全部机柜" />
            <div class="mf-lbl">设备状态</div>
            <n-select v-model:value="filters.status" :options="statusOptions" size="small" clearable placeholder="全部状态" />
          </div>
        </n-popover>
        <n-button v-if="hasAnyFilter" size="small" quaternary @click="resetFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        匹配 {{ filteredDevices.length }} / {{ store.devices.length }} 台
      </div>
    </div>

    <div v-if="keywordBlocked" id="device-keyword-status" class="keyword-status" :class="{ error: keywordError }" role="status" aria-live="polite">
      {{ keywordError ? keywordError + '；本次筛选未生效，当前显示上次有效结果' : '筛选中，当前结果尚未更新' }}
      <n-button v-if="keywordError" size="tiny" text type="primary" @click="submitKeyword">重试</n-button>
    </div>

    <!-- In-Place Batch Action Bar -->
    <div v-if="selectedRowKeys.length > 0" class="ledger-row2 batch-active">
      <div class="batch-left">
        <strong class="batch-count tabular-nums">已选 {{ selectedRowKeys.length }} 台</strong>
        <n-button
          v-if="selectedRowKeys.length < filteredDevices.length"
          size="tiny"
          quaternary
          type="primary"
          @click="selectAllFilteredDevices"
        >
          全选当前筛选 ({{ filteredDevices.length }})
        </n-button>
        <n-button size="tiny" quaternary @click="selectedRowKeys = []">取消选择</n-button>
      </div>
      <div class="batch-right">
        <n-button size="tiny" secondary type="primary" @click="openBatchAttrModal">
          批量修改属性
        </n-button>
        <n-dropdown trigger="click" :options="batchCanvasOptions" @select="handleBatchCanvasAction">
          <n-button size="tiny" secondary>
            放入/移出画布 <ChevronDown :size="12" style="margin-left: 2px" />
          </n-button>
        </n-dropdown>
        <n-button size="tiny" secondary @click="openMgmtIPModal(true)">
          分配管理 IP
        </n-button>
        <n-tooltip trigger="hover" :disabled="canBatchChassisCards">
          <template #trigger>
            <n-button
              size="tiny"
              secondary
              :disabled="!canBatchChassisCards"
              @click="openBatchChassisModal"
            >
              批量配板卡
            </n-button>
          </template>
          请仅勾选同型号模板的框式设备后再使用批量配板卡
        </n-tooltip>
        <n-button size="tiny" secondary @click="openBatchCloneModal">
          批量克隆
        </n-button>
        <n-button size="tiny" secondary type="info" @click="$emit('export-port-panels', [...selectedRowKeys])">
          导出端口图
        </n-button>
        <n-button size="tiny" secondary type="error" :loading="batchDeleting" @click="confirmBatchDelete">
          批量删除
        </n-button>
      </div>
    </div>

    <!-- Active Column Filter & Sort Chips Bar -->
    <ActiveColumnFilterBar
      :chips="deviceHeaderFilter.activeFilterChips.value"
      :sort-label="deviceHeaderFilter.activeSortLabel.value"
      :sort-order="deviceHeaderFilter.sortState.value?.order"
      :disabled="keywordBlocked"
      @clear-column="deviceHeaderFilter.clearColumnFilter"
      @clear-sort="deviceHeaderFilter.clearSort"
      @clear-all="deviceHeaderFilter.clearAllColumnFilters"
    />

    <!-- Main Full-Viewport Data Table -->
    <div class="ledger-table-wrap">
      <n-data-table
        :checked-row-keys="selectedRowKeys"
        @update:checked-row-keys="updateSelection"
        :columns="columns"
        :data="pagedDevices"
        :row-key="(r: ProjectDevice) => r.id"
        :row-props="rowProps"
        size="small"
        striped
        :bordered="true"
        :scroll-x="tableScrollX"
        flex-height
        style="height: 100%"
      />
    </div>

    <!-- Compact 32px Footer -->
    <div class="ledger-footer">
      <span class="footer-note tabular-nums">
        共 {{ store.devices.length }} 台设备，当前筛选命中 {{ filteredDevices.length }} 台 · 双击或点击行在右侧查看完整属性/板卡/端口
      </span>
      <n-pagination
        v-model:page="page"
        v-model:page-size="pageSize"
        :item-count="filteredDevices.length"
        :page-sizes="[50, 100, 200]"
        show-size-picker
        size="small"
      />
    </div>

    <!-- 1. Extended Batch Update Modal -->
    <n-modal
      v-model:show="batchAttrVisible"
      preset="card"
      :title="`批量修改选中的 ${selectedRowKeys.length} 台设备属性`"
      style="width: min(640px, 94vw)"
      :mask-closable="false"
    >
      <n-form label-placement="top" size="small">
        <div class="modal-sec-tip">仅勾选修改的字段才会更新；空机柜/下架选项可单独或随迁移动作生效。</div>
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="区域">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyRegion" />
              <n-select v-model:value="batchAttr.region" :disabled="!batchAttr.applyRegion" :options="regionOptions" filterable tag clearable style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="机房">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyRoom" />
              <n-select v-model:value="batchAttr.room" :disabled="!batchAttr.applyRoom" :options="roomOptions" filterable tag clearable style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="机柜">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyCabinet" :disabled="batchAttr.clearRack" />
              <n-select v-model:value="batchAttr.cabinet" :disabled="!batchAttr.applyCabinet || batchAttr.clearRack" :options="cabinetOptions" filterable tag clearable style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="网络层级">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyTier" />
              <n-select v-model:value="batchAttr.tier" :disabled="!batchAttr.applyTier" :options="tierOptions" filterable tag clearable style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="设备角色">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyRole" />
              <n-input v-model:value="batchAttr.role" :disabled="!batchAttr.applyRole" placeholder="新角色" style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="设备状态">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyStatus" />
              <n-select v-model:value="batchAttr.status" :disabled="!batchAttr.applyStatus" :options="statusOptions" style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="占用 U 高">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyUHeight" />
              <n-input-number v-model:value="batchAttr.uHeight" :disabled="!batchAttr.applyUHeight" :min="1" :max="48" style="flex: 1" />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="安装槽位">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyRackSlot" />
              <n-select
                v-model:value="batchAttr.rackSlot"
                :disabled="!batchAttr.applyRackSlot"
                :options="[
                  { label: '整槽 (full)', value: 'full' },
                  { label: '左半槽 (left)', value: 'left' },
                  { label: '右半槽 (right)', value: 'right' }
                ]"
                style="flex: 1"
              />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="功耗 (W) / 重量 (kg)">
            <div class="chk-field">
              <n-checkbox v-model:checked="batchAttr.applyPower" />
              <n-input-number v-model:value="batchAttr.powerW" :disabled="!batchAttr.applyPower" :min="0" placeholder="W" style="width: 92px" />
              <n-checkbox v-model:checked="batchAttr.applyWeight" style="margin-left: 6px" />
              <n-input-number v-model:value="batchAttr.weightKg" :disabled="!batchAttr.applyWeight" :min="0" :step="0.5" placeholder="kg" style="width: 92px" />
            </div>
          </n-form-item-gi>
        </n-grid>

        <n-form-item label="设备标签">
          <div class="batch-tags-field">
            <n-checkbox v-model:checked="batchAttr.applyTags">修改标签</n-checkbox>
            <template v-if="batchAttr.applyTags">
              <n-select v-model:value="batchAttr.tagOp" :options="tagOpOptions" style="width: 130px" />
              <DeviceTagInput v-model="batchAttr.tags" :options="tagOptions" style="flex: 1; min-width: 180px" />
              <span class="batch-tags-hint">{{ batchAttr.tagOp === 'replace' ? '替换会覆盖现有标签；留空将清空所选设备标签' : '输入要追加或移除的标签' }}</span>
            </template>
          </div>
        </n-form-item>

        <n-form-item label="画布节点底色">
          <div class="chk-field">
            <n-checkbox v-model:checked="batchAttr.applyColor" />
            <div class="color-dots-row" :class="{ disabled: !batchAttr.applyColor }">
              <button
                v-for="p in NODE_COLOR_PRESETS"
                :key="p.label"
                type="button"
                class="c-dot"
                :class="{ active: batchAttr.canvasColor === p.value }"
                :style="{ background: p.preview }"
                :disabled="!batchAttr.applyColor"
                @click="batchAttr.canvasColor = p.value"
              />
            </div>
          </div>
        </n-form-item>

        <div class="rack-flags-box">
          <n-checkbox v-model:checked="batchAttr.clearRack">下架（清空所属机柜并清除起始 U 位）</n-checkbox>
          <n-checkbox v-model:checked="batchAttr.clearUStart" :disabled="batchAttr.clearRack">仅清空起始 U 位（保留机柜编号）</n-checkbox>
          <n-checkbox v-model:checked="batchAttr.clearUStartOnMove">跨机房/机柜迁移若原 U 位冲突，自动清空 U 位避免中断</n-checkbox>
        </div>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button size="small" @click="batchAttrVisible = false">取消</n-button>
          <n-button size="small" type="primary" :loading="savingBatchAttr" @click="submitBatchAttr">确认批量修改</n-button>
        </div>
      </template>
    </n-modal>

    <!-- 2. Management IP Allocation Modal with Dry-Run Preview -->
    <n-modal
      v-model:show="ipModalVisible"
      preset="card"
      :title="ipForm.useSelection ? `为已选 ${selectedRowKeys.length} 台设备分配管理 IP` : '自动顺序分配设备管理 IP'"
      style="width: min(740px, 95vw)"
      :mask-closable="false"
    >
      <n-form label-placement="top" size="small">
        <n-grid :cols="3" :x-gap="12">
          <n-form-item-gi label="管理网段 CIDR" required>
            <n-input v-model:value="ipForm.cidr" placeholder="如 10.10.0.0/24" />
          </n-form-item-gi>
          <n-form-item-gi label="起始可用 IP（选填）">
            <n-input v-model:value="ipForm.startIp" placeholder="留空从首地址开始" />
          </n-form-item-gi>
          <n-form-item-gi label="覆盖策略">
            <div style="display: flex; flex-direction: column; gap: 6px; padding-top: 4px">
              <n-checkbox v-model:checked="ipForm.overwrite">覆盖已有管理 IP</n-checkbox>
              <n-checkbox v-if="selectedRowKeys.length > 0" v-model:checked="ipForm.useSelection" :disabled="committingIP">仅针对勾选的 {{ selectedRowKeys.length }} 台设备</n-checkbox>
            </div>
          </n-form-item-gi>
        </n-grid>
      </n-form>

      <div class="ip-preview-bar">
        <n-button size="small" secondary type="primary" :loading="loadingIpPreview" @click="runIPDryRun">
          生成分配预览 (Dry-Run)
        </n-button>
        <span v-if="ipPreviewResult" class="tabular-nums" style="font-size: 12px; color: #334155">
          拟分配 <strong style="color: #16a34a">{{ ipPreviewResult.assigned_count }}</strong> 台，跳过 <strong>{{ ipPreviewResult.skipped_count }}</strong> 台
        </span>
      </div>

      <n-data-table
        v-if="ipPreviewResult"
        :columns="ipPreviewColumns"
        :data="ipPreviewResult.items || ipPreviewResult.assignments"
        :row-key="(r: AllocateMgmtIPItem) => r.device_id"
        size="small"
        striped
        :bordered="true"
        :max-height="260"
        style="margin-top: 8px"
      />

      <template #footer>
        <div class="modal-footer-end">
          <n-button size="small" @click="ipModalVisible = false">取消</n-button>
          <n-button
            size="small"
            type="primary"
            :loading="committingIP"
            :disabled="!ipForm.cidr.trim()"
            @click="commitIPAllocation"
          >
            {{ ipPreviewResult ? `确认写入 ${ipPreviewResult.assigned_count} 台 IP` : '确认顺序分配' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 3. Batch Chassis Cards Modal -->
    <n-modal
      v-model:show="batchChassisVisible"
      preset="card"
      :title="`批量配置框式板卡（已选 ${selectedRowKeys.length} 台 · ${batchChassisSample?.model || ''}）`"
      style="width: min(680px, 94vw)"
      :mask-closable="false"
    >
      <div class="chassis-batch-head">
        <n-select v-model:value="batchFillCardId" :options="linecardOptions" placeholder="选择板卡型号" size="small" style="flex: 1" />
        <n-button size="small" type="primary" secondary :disabled="!batchFillCardId" @click="fillAllBatchSlots">
          应用至全部槽位
        </n-button>
      </div>
      <div class="chassis-slot-grid">
        <div v-for="sr in batchSlotRows" :key="sr.slot_no" class="chassis-slot-cell">
          <strong class="mono">Slot {{ sr.slot_no }}</strong>
          <n-select
            v-model:value="sr.card_template_id"
            :options="linecardOptions"
            clearable
            size="small"
            placeholder="-- 空槽位 --"
            style="flex: 1"
          />
        </div>
      </div>
      <template #footer>
        <div class="modal-footer-end">
          <n-button size="small" @click="batchChassisVisible = false">取消</n-button>
          <n-button size="small" type="primary" :loading="savingBatchChassis" @click="submitBatchChassis">
            保存至所选 {{ selectedRowKeys.length }} 台设备
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- 4. Batch Clone Modal -->
    <n-modal
      v-model:show="batchCloneVisible"
      preset="card"
      :title="`批量克隆选中的 ${selectedRowKeys.length} 台设备`"
      style="width: min(440px, 92vw)"
      :mask-closable="false"
    >
      <n-form label-placement="top" size="small">
        <n-form-item label="每台克隆份数 (1~20，单次总量 ≤ 100 台)">
          <n-input-number v-model:value="cloneForm.countPerDevice" :min="1" :max="Math.min(20, Math.max(1, Math.floor(100 / Math.max(1, selectedRowKeys.length))))" style="width: 100%" />
        </n-form-item>
        <n-checkbox v-model:checked="cloneForm.placeOnCanvas">克隆后自动放入拓扑画布（已清空 SN、管理 IP 与 U 位）</n-checkbox>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button size="small" @click="batchCloneVisible = false">取消</n-button>
          <n-button size="small" type="primary" :loading="savingBatchClone" :disabled="selectedRowKeys.length * normalizedCloneCount > 100" @click="submitBatchClone">
            确认克隆 {{ selectedRowKeys.length * normalizedCloneCount }} 台设备
          </n-button>
        </div>
      </template>
    </n-modal>
    <ProjectTagManager v-model:show="tagManagerVisible" />
    <TableColumnSettingsModal
      v-model:show="columnSettingsVisible"
      table-label="设备管理"
      :columns="columnDefinitions"
      :setting="columnSetting"
      @update:setting="updateColumnSetting"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, onActivated, h, toRef } from 'vue'
import {
  NButton,
  NInput,
  NInputNumber,
  NSelect,
  NDataTable,
  NPagination,
  NDropdown,
  NPopover,
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NCheckbox,
  NTag,
  NTooltip,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import { Plus, Search, ChevronDown, Settings2 } from 'lucide-vue-next'
import { useWorkspaceStore, type WorkspaceProjectContext } from '@/stores/workspace'
import { api } from '@/api/client'
import { NODE_COLOR_PRESETS } from '@/utils/canvas_theme'
import { matchesDeviceTags, projectTagOptions } from '@/utils/device_tags'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import DeviceTagInput from '@/components/common/DeviceTagInput.vue'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import TableColumnSettingsModal from '@/components/common/TableColumnSettingsModal.vue'
import ProjectTagManager from '@/components/common/ProjectTagManager.vue'
import RegexFilterButton from '@/components/common/RegexFilterButton.vue'
import KeywordFieldSelect from '@/components/common/KeywordFieldSelect.vue'
import ActiveColumnFilterBar from '@/components/common/ActiveColumnFilterBar.vue'
import { useTableHeaderFilter } from '@/composables/useTableHeaderFilter'
import { naturalCompare, type ColumnFilterSpec } from '@/utils/table_column_filter'
import { keywordPlaceholder, matchesKeywordText, type DeviceKeywordField } from '@/utils/keyword_fields'
import { useRegexMatches } from '@/composables/useRegexMatches'
import type {
  AllocateMgmtIPItem,
  AllocateMgmtIPResult,
  DeviceStatus,
  BatchUpdateDevicesRequest,
  TagFilterMode,
  ProjectDevice
} from '@/types/models'
import {
  applyTableColumnSettings,
  computeAdaptiveColumnWidths,
  loadTableColumnSetting,
  normalizeTableColumnSetting,
  saveTableColumnSetting,
  sumTableColumnWidths,
  tableColumnDefinitions,
  type TableColumnSetting
} from '@/utils/table_column_settings'

const emit = defineEmits<{
  (e: 'create-device'): void
  (e: 'batch-create'): void
  (e: 'import-excel'): void
  (e: 'change-template', dev: ProjectDevice): void
  (e: 'locate-canvas', dev: ProjectDevice): void
  (e: 'locate-rack', dev: ProjectDevice): void
  (e: 'export-port-panels', deviceIds: string[]): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const searchInputRef = ref<any>(null)
const selectedRowKeys = ref<string[]>([])
const selectedRowKeySet = computed(() => new Set(selectedRowKeys.value))
const columnSettingsVisible = ref(false)
const columnSetting = ref<TableColumnSetting>(loadTableColumnSetting('devices'))
function updateColumnSetting(next: TableColumnSetting) {
  const normalized = normalizeTableColumnSetting(next)
  columnSetting.value = normalized
  saveTableColumnSetting('devices', normalized)
}
let batchSelectionGeneration = 0
let batchDisposed = false
interface BatchSelectionContext {
  project: WorkspaceProjectContext
  generation: number
  ids: string[]
}
function captureBatchSelection(): BatchSelectionContext | null {
  const project = store.captureProjectContext()
  if (!project || keywordBlocked.value || !selectedRowKeys.value.length) return null
  return { project, generation: batchSelectionGeneration, ids: [...selectedRowKeys.value] }
}
function isBatchProjectCurrent(context: BatchSelectionContext): boolean {
  return !batchDisposed && store.isProjectContextCurrent(context.project)
}
function isBatchSelectionCurrent(context: BatchSelectionContext | null): context is BatchSelectionContext {
  return !!context && isBatchProjectCurrent(context) && !keywordBlocked.value
    && context.generation === batchSelectionGeneration
}
const page = ref(1)
const pageSize = ref(100)
const exporting = ref(false)
const batchDeleting = ref(false)
const tagManagerVisible = ref(false)
const tagOptions = computed(() => projectTagOptions(store.devices))

type KPIKey = 'all' | 'new' | 'reused_relocated' | 'chassis_unready' | 'unracked' | 'u_conflict' | 'off_canvas'
const kpiFilter = ref<KPIKey>('all')

const filters = reactive({
  keyword: '',
  region: null as string | null,
  room: null as string | null,
  category: null as string | null,
  form_factor: null as string | null,
  tier: null as string | null,
  cabinet: null as string | null,
  status: null as DeviceStatus | null,
  tags: [] as string[],
  tagMode: 'any' as TagFilterMode
})

const regexEnabled = ref(false)
const keywordField = ref<DeviceKeywordField>('all')
const {
  matchedIds, appliedQuery, blocked: keywordBlocked, error: keywordError,
  submit: submitKeyword, reset: resetKeyword, onCompositionStart, onCompositionEnd, onEnter
} = useRegexMatches({
  scope: 'devices', keyword: toRef(filters, 'keyword'), enabled: regexEnabled, keywordField,
  active: () => store.activeView === 'devices',
  projectId: () => store.currentProject?.id, projectEpoch: () => store.projectEpoch,
  resources: () => store.devices.map((d) => [d.id, d.hostname, d.model, d.mgmt_ip, d.serial_no,
    d.region, d.room, d.cabinet, d.role, d.tier, d.tags]),
  onInvalidate: () => { selectedRowKeys.value = []; page.value = 1 },
  onCommit: () => { page.value = 1 }
})
function updateSelection(keys: Array<string | number>) {
  if (!keywordBlocked.value) selectedRowKeys.value = keys.map(String)
}

const kpiPills = computed(() => {
  const devs = store.devices
  return [
    { key: 'all' as KPIKey, label: '全部', count: devs.length, warn: false },
    { key: 'new' as KPIKey, label: '新增', count: devs.filter((d) => d.status === 'new').length, warn: false },
    {
      key: 'reused_relocated' as KPIKey,
      label: '利旧/搬迁',
      count: devs.filter((d) => d.status === 'reused' || d.status === 'relocated').length,
      warn: false
    },
    {
      key: 'chassis_unready' as KPIKey,
      label: '待配卡',
      count: devs.filter((d) => d.form_factor === 'chassis' && !d.chassis_ready).length,
      warn: true
    },
    {
      key: 'unracked' as KPIKey,
      label: '未落柜',
      count: devs.filter((d) => !d.cabinet?.trim() || d.u_start == null || d.u_start <= 0).length,
      warn: true
    },
    { key: 'u_conflict' as KPIKey, label: 'U冲突', count: devs.filter((d) => d.u_conflict).length, warn: true },
    { key: 'off_canvas' as KPIKey, label: '未入图', count: devs.filter((d) => !d.on_canvas).length, warn: false }
  ]
})

const categoryOptions = [
  { label: 'Switch (交换机)', value: 'Switch' },
  { label: 'Firewall (防火墙)', value: 'Firewall' },
  { label: 'Router (路由器)', value: 'Router' },
  { label: 'Server (服务器)', value: 'Server' },
  { label: 'Storage (存储)', value: 'Storage' },
  { label: 'Accessory (附件)', value: 'Accessory' },
  { label: 'Other (其他)', value: 'Other' }
]
const formFactorOptions = [
  { label: '盒式设备', value: 'fixed' },
  { label: '框式机框', value: 'chassis' }
]
const statusOptions: { label: string; value: DeviceStatus }[] = [
  { label: '新增 (新购)', value: 'new' },
  { label: '利旧 (现有)', value: 'reused' },
  { label: '搬迁', value: 'relocated' },
  { label: '替换退网', value: 'retired' }
]
const tierOptions = [
  { label: '出口', value: '出口' },
  { label: '防火墙', value: '防火墙' },
  { label: '路由器', value: '路由器' },
  { label: '核心', value: '核心' },
  { label: '汇聚', value: '汇聚' },
  { label: '接入', value: '接入' },
  { label: 'TOR', value: 'TOR' },
  { label: '服务器', value: '服务器' },
  { label: '存储', value: '存储' }
]

const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const cabinetOptions = computed(() => store.uniqueCabinets.map((c) => ({ label: c, value: c })))

const hasMoreFilters = computed(() => Boolean(filters.tier || filters.cabinet || filters.status))
const hasAnyFilter = computed(
  () =>
    regexEnabled.value || keywordField.value !== 'all' || kpiFilter.value !== 'all' ||
    deviceHeaderFilter.hasColumnFilters.value ||
    deviceHeaderFilter.hasSort.value ||
    Boolean(
      filters.keyword.trim() ||
        filters.region ||
        filters.room ||
        filters.category ||
        filters.form_factor ||
        filters.tags.length ||
        hasMoreFilters.value
    )
)

function resetFilters() {
  resetKeyword()
  kpiFilter.value = 'all'
  filters.keyword = ''
  filters.region = null
  filters.room = null
  filters.category = null
  filters.form_factor = null
  filters.tier = null
  filters.cabinet = null
  filters.status = null
  filters.tags = []
  filters.tagMode = 'any'
  deviceHeaderFilter.resetAll()
  page.value = 1
}

const deviceStatusOrder: Record<string, number> = { new: 0, reused: 1, relocated: 2, retired: 3 }
const deviceStatusTextMap: Record<string, string> = { new: '新增', reused: '利旧', relocated: '搬迁', retired: '退网' }
const deviceCanvasOrder: Record<string, number> = { on_canvas: 0, chassis_unready: 1, off_canvas: 2 }
const deviceCanvasLabelMap: Record<string, string> = { on_canvas: '已入图', chassis_unready: '待配卡', off_canvas: '未入图' }

function deviceLocationDisplay(row: ProjectDevice): string {
  const loc = [row.room, row.cabinet].filter(Boolean).join(' / ') || '未设机房'
  const u = row.u_range_text || '未填U'
  return `${loc} · ${u}`
}

function deviceCanvasStateValue(row: ProjectDevice): string {
  if (row.on_canvas) return 'on_canvas'
  if (row.form_factor === 'chassis' && !row.chassis_ready) return 'chassis_unready'
  return 'off_canvas'
}

function compareDeviceLocation(a: ProjectDevice, b: ProjectDevice): number {
  const roomCmp = naturalCompare(a.room?.trim() || '', b.room?.trim() || '')
  if (roomCmp !== 0) return roomCmp
  const cabCmp = naturalCompare(a.cabinet?.trim() || '', b.cabinet?.trim() || '')
  if (cabCmp !== 0) return cabCmp
  const ua = a.u_start != null && a.u_start > 0 ? a.u_start : Number.MAX_SAFE_INTEGER
  const ub = b.u_start != null && b.u_start > 0 ? b.u_start : Number.MAX_SAFE_INTEGER
  return ua - ub
}

const deviceColumnSpecs: Record<string, ColumnFilterSpec<ProjectDevice>> = {
  hostname: {
    key: 'hostname',
    label: '设备名称',
    sortKind: 'text',
    getFilterValues: (d) => [d.hostname]
  },
  category: {
    key: 'category',
    label: '分类 / 形态',
    sortKind: 'text',
    getFilterValues: (d) => [`${d.category}·${d.form_factor === 'chassis' ? '框式' : '盒式'}`]
  },
  vendor: {
    key: 'vendor',
    label: '厂商',
    sortKind: 'text',
    getFilterValues: (d) => [d.vendor]
  },
  model: {
    key: 'model',
    label: '设备型号',
    sortKind: 'text',
    getFilterValues: (d) => [d.model]
  },
  tags: {
    key: 'tags',
    label: '标签',
    emptyLabel: '(无标签)',
    sortKind: 'text',
    getFilterValues: (d) => d.tags || [],
    getSortValue: (d) => {
      const list = (d.tags || []).map((t) => t.trim()).filter(Boolean)
      if (!list.length) return null
      list.sort(naturalCompare)
      return list[0]
    }
  },
  tier: {
    key: 'tier',
    label: '层级 / 角色',
    sortKind: 'text',
    getFilterValues: (d) => [[d.tier, d.role].filter(Boolean).join(' · ')]
  },
  status: {
    key: 'status',
    label: '状态',
    sortKind: 'custom',
    getFilterValues: (d) => [d.status || 'new'],
    formatValue: (v) => deviceStatusTextMap[v] || v,
    compare: (a, b) => (deviceStatusOrder[a.status] ?? 99) - (deviceStatusOrder[b.status] ?? 99),
    compareOptionValues: (a, b) => (deviceStatusOrder[a] ?? 99) - (deviceStatusOrder[b] ?? 99)
  },
  location: {
    key: 'location',
    label: '机房 / 机柜 / U位',
    sortKind: 'custom',
    getFilterValues: (d) => [deviceLocationDisplay(d)],
    isEmptySortRow: (d) => !d.room?.trim() && !d.cabinet?.trim() && (d.u_start == null || d.u_start <= 0),
    compare: compareDeviceLocation
  },
  u_height: {
    key: 'u_height',
    label: 'U高',
    sortKind: 'number',
    getFilterValues: (d) => [d.u_height],
    formatValue: (v) => `${v}U`,
    getSortValue: (d) => d.u_height
  },
  mgmt_ip: {
    key: 'mgmt_ip',
    label: '管理 IP',
    sortKind: 'ip',
    getFilterValues: (d) => [d.mgmt_ip]
  },
  ports: {
    key: 'ports',
    label: '端口占用',
    sortKind: 'custom',
    getFilterValues: (d) => [`${d.used_ports}/${d.total_ports}`],
    compare: (a, b) => (a.used_ports - b.used_ports) || (a.total_ports - b.total_ports),
    compareOptionValues: (a, b) => {
      const [au = 0, at = 0] = a.split('/').map(Number)
      const [bu = 0, bt = 0] = b.split('/').map(Number)
      return (au - bu) || (at - bt)
    }
  },
  on_canvas: {
    key: 'on_canvas',
    label: '画布',
    sortKind: 'custom',
    getFilterValues: (d) => [deviceCanvasStateValue(d)],
    formatValue: (v) => deviceCanvasLabelMap[v] || v,
    compare: (a, b) => (deviceCanvasOrder[deviceCanvasStateValue(a)] ?? 99) - (deviceCanvasOrder[deviceCanvasStateValue(b)] ?? 99),
    compareOptionValues: (a, b) => (deviceCanvasOrder[a] ?? 99) - (deviceCanvasOrder[b] ?? 99)
  }
}

const baseFilteredDevices = computed(() => {
  const query = appliedQuery.value
  return store.devices.filter((d) => {
    if (kpiFilter.value === 'new' && d.status !== 'new') return false
    if (kpiFilter.value === 'reused_relocated' && d.status !== 'reused' && d.status !== 'relocated') return false
    if (kpiFilter.value === 'chassis_unready' && !(d.form_factor === 'chassis' && !d.chassis_ready)) return false
    if (kpiFilter.value === 'unracked' && Boolean(d.cabinet?.trim() && d.u_start != null && d.u_start > 0)) return false
    if (kpiFilter.value === 'u_conflict' && !d.u_conflict) return false
    if (kpiFilter.value === 'off_canvas' && d.on_canvas) return false

    if (filters.region && (d.region.trim() || '默认区域') !== filters.region) return false
    if (filters.room && d.room.trim() !== filters.room) return false
    if (filters.category && d.category !== filters.category) return false
    if (filters.form_factor && d.form_factor !== filters.form_factor) return false
    if (filters.tier && d.tier !== filters.tier) return false
    if (filters.cabinet && d.cabinet.trim() !== filters.cabinet) return false
    if (filters.status && d.status !== filters.status) return false
    if (!matchesDeviceTags(d.tags, filters.tags, filters.tagMode)) return false

    if (query.keywordMode === 'regex' && query.keyword !== '') return matchedIds.value?.has(d.id) ?? false
    return matchesKeywordText('devices', d, query.keyword, query.keywordField)
  })
})

const deviceHeaderFilter = useTableHeaderFilter<ProjectDevice>(baseFilteredDevices, deviceColumnSpecs, {
  onFilterChange: () => {
    page.value = 1
    const visible = new Set(deviceHeaderFilter.filteredRows.value.map((d) => d.id))
    selectedRowKeys.value = selectedRowKeys.value.filter((id) => visible.has(id))
  },
  onSortChange: () => {
    page.value = 1
  }
})

const filteredDevices = deviceHeaderFilter.sortedRows

watch(filteredDevices, () => {
  const maxPage = Math.max(1, Math.ceil(filteredDevices.value.length / pageSize.value))
  if (page.value > maxPage) page.value = maxPage
})

watch(
  () => store.devices,
  (list) => {
    const valid = new Set(list.map((d) => d.id))
    selectedRowKeys.value = selectedRowKeys.value.filter((id) => valid.has(id))
  }
)

const pagedDevices = computed(() => {
  const start = (page.value - 1) * pageSize.value
  return filteredDevices.value.slice(start, start + pageSize.value)
})

const filteredDeviceIdSet = computed(() => new Set(filteredDevices.value.map((d) => d.id)))
const selectedFilteredDeviceCount = computed(() => {
  const selected = new Set(selectedRowKeys.value)
  return filteredDevices.value.reduce((count, device) => count + (selected.has(device.id) ? 1 : 0), 0)
})
const allFilteredDevicesSelected = computed(() =>
  filteredDevices.value.length > 0 && selectedFilteredDeviceCount.value === filteredDevices.value.length
)
const someFilteredDevicesSelected = computed(() =>
  selectedFilteredDeviceCount.value > 0 && !allFilteredDevicesSelected.value
)
function selectAllFilteredDevices() {
  if (keywordBlocked.value || !filteredDevices.value.length) return
  selectedRowKeys.value = filteredDevices.value.map((device) => device.id)
}
function toggleAllFilteredDevices(checked: boolean) {
  if (keywordBlocked.value) return
  if (checked) {
    selectAllFilteredDevices()
    return
  }
  const visible = filteredDeviceIdSet.value
  selectedRowKeys.value = selectedRowKeys.value.filter((id) => !visible.has(id))
}
function toggleDeviceSelection(id: string, checked: boolean) {
  if (keywordBlocked.value) return
  if (checked) {
    if (!selectedRowKeySet.value.has(id)) selectedRowKeys.value = [...selectedRowKeys.value, id]
    return
  }
  selectedRowKeys.value = selectedRowKeys.value.filter((key) => key !== id)
}

function consumeIncomingIntent() {
  if (store.activeView !== 'devices') return
  const intent = store.consumeViewIntent()
  if (!intent) return
  if (intent.deviceFilterPreset) {
    const p = intent.deviceFilterPreset
    if (p.keyword !== undefined) {
      regexEnabled.value = false
      keywordField.value = 'all'
      filters.keyword = p.keyword
    }
    if (p.kpi !== undefined) kpiFilter.value = (p.kpi as KPIKey) || 'all'
    if (p.room !== undefined) filters.room = p.room || null
    if (p.cabinet !== undefined) filters.cabinet = p.cabinet || null
  }
  if (intent.openInspectorDeviceId) {
    void store.openInspector(intent.openInspectorDeviceId, intent.inspectorTab || 'info')
  }
}

watch(() => store.activeView, consumeIncomingIntent)
onActivated(consumeIncomingIntent)

function onCtrlF(ev: KeyboardEvent) {
  if (store.activeView !== 'devices') return
  if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 'f') {
    ev.preventDefault()
    searchInputRef.value?.focus?.()
  }
}

onMounted(() => {
  consumeIncomingIntent()
  window.addEventListener('keydown', onCtrlF)
})
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onCtrlF)
})

// --- Row Menu & Single Direct Delete ---
function rowProps(row: ProjectDevice) {
  return {
    style: 'cursor: pointer',
    onClick: (ev: MouseEvent) => {
      const target = ev.target as HTMLElement | null
      if (target?.closest('.n-checkbox, button, .n-button, .n-dropdown')) return
      void store.openInspector(row.id, 'info')
    }
  }
}

async function placeSingleOrListToCanvas(devs: ProjectDevice[]) {
  const pid = store.currentProject?.id
  if (!pid || devs.length === 0) return
  const ready = devs.filter((d) => d.form_factor !== 'chassis' || d.chassis_ready)
  const skipped = devs.length - ready.length
  if (ready.length === 0) {
    message.warning('所选均为未配置板卡的框式设备，请先配板卡后再放入画布')
    return
  }
  const existingOnCanvas = store.devices.filter((d) => d.on_canvas).length
  const patches = ready.map((d, i) => {
    const idx = existingOnCanvas + i
    return {
      id: d.id,
      on_canvas: true,
      canvas_x: d.canvas_x > 0 ? d.canvas_x : 120 + (idx % 6) * 210,
      canvas_y: d.canvas_y > 0 ? d.canvas_y : 120 + Math.floor(idx / 6) * 145
    }
  })
  try {
    await api.patchPositions(pid, patches)
    await store.reloadProjectAll()
    message.success(
      skipped > 0
        ? `已将 ${ready.length} 台设备放入画布（自动跳过 ${skipped} 台未配板卡框式设备）`
        : `已将 ${ready.length} 台设备放入画布`
    )
  } catch (e: any) {
    message.error(e.message)
  }
}

async function removeFromCanvasWithUndo(devs: ProjectDevice[]) {
  const context = store.captureProjectContext()
  const pid = context?.projectId
  const onCanvasDevs = devs.filter((d) => d.on_canvas)
  if (!context || !pid || onCanvasDevs.length === 0) {
    message.info('所选设备当前均不在画布上')
    return
  }
  const removePatches = onCanvasDevs.map((d) => ({ id: d.id, on_canvas: false, canvas_x: d.canvas_x, canvas_y: d.canvas_y }))
  const undoPatches = onCanvasDevs.map((d) => ({ id: d.id, on_canvas: true, canvas_x: d.canvas_x, canvas_y: d.canvas_y }))
  try {
    await api.patchPositions(pid, removePatches)
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(pid)
    if (!store.isProjectContextCurrent(context)) return
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
    return
  }
  const notif = notification.info({
    title: '已移出画布（台账与连线保留）',
    content: `已将 ${onCanvasDevs.length} 台设备移出画布。`,
    duration: 6000,
    keepAliveOnHover: true,
    action: () =>
      h(
        NButton,
        {
          text: true,
          type: 'primary',
          onClick: async () => {
            notif.destroy()
            if (!store.isProjectContextCurrent(context)) return
            try {
              await api.patchPositions(pid, undoPatches)
              if (!store.isProjectContextCurrent(context)) return
              await store.reloadProjectAll(pid)
              if (store.isProjectContextCurrent(context)) message.success('已撤销移出画布')
            } catch (e: any) {
              if (store.isProjectContextCurrent(context)) message.error(e.message)
            }
          }
        },
        { default: () => '撤销移出' }
      )
  })
}

async function cloneSingleDevice(dev: ProjectDevice) {
  if (!store.currentProject) return
  try {
    const cloned = await api.cloneDevice(store.currentProject.id, dev.id, 40, 40)
    await store.reloadProjectAll()
    message.success(`已克隆设备 [${cloned.hostname}]`)
    void store.openInspector(cloned.id, 'info')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function deleteSingleDeviceDirect(dev: ProjectDevice) {
  const context = store.captureProjectContext()
  if (!context) return
  const pid = context.projectId
  try {
    const res = await api.deleteDevice(pid, dev.id)
    if (!store.isProjectContextCurrent(context)) return
    selectedRowKeys.value = selectedRowKeys.value.filter((id) => id !== dev.id)
    if (store.inspectorDeviceId === dev.id) void store.closeInspector(true)
    await store.reloadProjectAll(pid)
    if (!store.isProjectContextCurrent(context)) return
    const notif = notification.success({
      title: `已删除 ${res.hostname || dev.hostname}`,
      content: res.deleted_link_count > 0 ? `同步清理 ${res.deleted_link_count} 条关联连线，移入回收站。` : '已移入回收站。',
      duration: 6000,
      keepAliveOnHover: true,
      action: res.recycle_id
        ? () =>
            h(
              NButton,
              {
                text: true,
                type: 'primary',
                onClick: async () => {
                  notif.destroy()
                  if (!store.isProjectContextCurrent(context)) return
                  try {
                    await api.restoreRecycleBinItem(pid, res.recycle_id)
                    if (!store.isProjectContextCurrent(context)) return
                    await store.reloadProjectAll(pid)
                    if (store.isProjectContextCurrent(context)) message.success(`已撤销删除并恢复 [${dev.hostname}]`)
                  } catch (e: any) {
                    if (store.isProjectContextCurrent(context)) message.error(e.message)
                  }
                }
              },
              { default: () => '立即撤销' }
            )
        : undefined
    })
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
  }
}

function rowMoreOptions(row: ProjectDevice) {
  const opts: { label: string; key: string; type?: string }[] = []
  if (row.on_canvas) {
    opts.push({ label: '在拓扑画布定位', key: 'locate_canvas' })
    opts.push({ label: '移出画布 (保留台账)', key: 'remove_canvas' })
  } else {
    opts.push({ label: '智能放入拓扑画布', key: 'place_canvas' })
  }
  opts.push({ label: '定位至机柜立面', key: 'locate_rack' })
  if (row.form_factor === 'chassis') {
    opts.push({ label: '配置槽位板卡', key: 'config_chassis' })
  }
  opts.push({ label: '更换机型 (端口迁移)', key: 'change_template' })
  opts.push({ label: '克隆此设备', key: 'clone' })
  opts.push({ type: 'divider', key: 'd1', label: '' })
  opts.push({ label: '删除设备 (入回收站)', key: 'delete_direct' })
  return opts
}

function handleRowMoreSelect(row: ProjectDevice, key: string) {
  if (key === 'locate_canvas') emit('locate-canvas', row)
  else if (key === 'place_canvas') void placeSingleOrListToCanvas([row])
  else if (key === 'remove_canvas') void removeFromCanvasWithUndo([row])
  else if (key === 'locate_rack') emit('locate-rack', row)
  else if (key === 'config_chassis') void store.openInspector(row.id, 'chassis')
  else if (key === 'change_template') emit('change-template', row)
  else if (key === 'clone') void cloneSingleDevice(row)
  else if (key === 'delete_direct') void deleteSingleDeviceDirect(row)
}

const statusLabelMap: Record<DeviceStatus, { label: string; type: 'info' | 'default' | 'warning' | 'error' }> = {
  new: { label: '新增', type: 'info' },
  reused: { label: '利旧', type: 'default' },
  relocated: { label: '搬迁', type: 'warning' },
  retired: { label: '退网', type: 'error' }
}

const baseColumns: DataTableColumns<ProjectDevice> = [
  {
    title: '设备名称',
    key: 'hostname',
    width: 175,
    fixed: 'left',
    ellipsis: { tooltip: true },
    render: (row) => h('strong', { class: 'mono' }, row.hostname)
  },
  {
    title: '分类 / 形态',
    key: 'category',
    width: 108,
    render: (row) => `${row.category}·${row.form_factor === 'chassis' ? '框式' : '盒式'}`
  },
  { title: '厂商', key: 'vendor', width: 78, ellipsis: { tooltip: true } },
  { title: '设备型号', key: 'model', width: 145, ellipsis: { tooltip: true } },
  { title: '标签', key: 'tags', width: 150, render: (row) => h(DeviceTagBadges, { tags: row.tags }) },
  { title: '层级 / 角色', key: 'tier', width: 120, ellipsis: { tooltip: true }, render: (r) => [r.tier, r.role].filter(Boolean).join(' · ') || '-' },
  {
    title: '状态',
    key: 'status',
    width: 68,
    align: 'center',
    render: (row) => {
      const m = statusLabelMap[row.status] || statusLabelMap.new
      return h(NTag, { size: 'tiny', type: m.type, bordered: false }, { default: () => m.label })
    }
  },
  {
    title: '机房 / 机柜 / U位',
    key: 'location',
    width: 195,
    render: (row) => {
      const loc = [row.room, row.cabinet].filter(Boolean).join(' / ') || '未设机房'
      const u = row.u_range_text || '未填U'
      return h('span', { class: row.u_conflict ? 'u-bad-text' : '' }, `${loc} · ${u}${row.u_conflict ? ' ⚠' : ''}`)
    }
  },
  { title: 'U高', key: 'u_height', width: 52, align: 'center', render: (r) => `${r.u_height}U` },
  { title: '管理 IP', key: 'mgmt_ip', width: 122, render: (r) => h('span', { class: 'mono' }, r.mgmt_ip || '-') },
  {
    title: '端口占用',
    key: 'ports',
    width: 82,
    align: 'center',
    render: (r) => `${r.used_ports}/${r.total_ports}`
  },
  {
    title: '画布',
    key: 'on_canvas',
    width: 72,
    align: 'center',
    render: (r) =>
      r.on_canvas
        ? h(NTag, { size: 'tiny', type: 'success', bordered: false }, { default: () => '已入图' })
        : r.form_factor === 'chassis' && !r.chassis_ready
          ? h(NTag, { size: 'tiny', type: 'warning', bordered: false }, { default: () => '待配卡' })
          : h('span', { style: 'color:#94a3b8;font-size:11.5px' }, '未入图')
  },
  {
    title: '操作',
    key: 'actions',
    width: 145,
    fixed: 'right',
    align: 'center',
    render: (row) => {
      const needsCards = row.form_factor === 'chassis' && !row.chassis_ready
      return h('div', { class: 'row-ops-cell', onClick: (e: MouseEvent) => e.stopPropagation() }, [
        needsCards
          ? h(NButton, { text: true, size: 'tiny', type: 'warning', onClick: () => void store.openInspector(row.id, 'chassis') }, { default: () => '配板卡' })
          : h(NButton, { text: true, size: 'tiny', type: 'primary', onClick: () => void store.openInspector(row.id, 'info') }, { default: () => '编辑' }),
        needsCards
          ? h(NButton, { text: true, size: 'tiny', type: 'primary', onClick: () => void store.openInspector(row.id, 'info') }, { default: () => '编辑' })
          : h(NButton, { text: true, size: 'tiny', type: 'info', onClick: () => store.openPortPanel(row.id) }, { default: () => '端口' }),
        h(
          NDropdown,
          { trigger: 'click', options: rowMoreOptions(row), onSelect: (k: string) => handleRowMoreSelect(row, k) },
          { default: () => h(NButton, { text: true, size: 'tiny' }, { default: () => '更多▾' }) }
        )
      ])
    }
  }
]

const selectionColumn: DataTableColumns<ProjectDevice>[number] & { disabled: () => boolean } = {
  key: '__selection__',
  width: 40,
  fixed: 'left',
  align: 'center',
  disabled: () => keywordBlocked.value,
  title: () =>
    h(NCheckbox, {
      checked: allFilteredDevicesSelected.value,
      indeterminate: someFilteredDevicesSelected.value,
      disabled: keywordBlocked.value || filteredDevices.value.length === 0,
      'aria-label': '全选当前筛选设备',
      'onUpdate:checked': (checked: boolean) => toggleAllFilteredDevices(checked)
    }),
  render: (row) =>
    h(NCheckbox, {
      checked: selectedRowKeySet.value.has(row.id),
      disabled: keywordBlocked.value,
      'aria-label': `选择设备 ${row.hostname}`,
      'onUpdate:checked': (checked: boolean) => toggleDeviceSelection(row.id, checked)
    })
}
const columnDefinitions = computed(() => tableColumnDefinitions(baseColumns))
const deviceContentWidths = computed(() => computeAdaptiveColumnWidths(baseColumns, store.devices))
const columns = computed<DataTableColumns<ProjectDevice>>(() => [
  selectionColumn,
  ...deviceHeaderFilter.enhanceColumns(
    applyTableColumnSettings(baseColumns, columnSetting.value, deviceContentWidths.value),
    columnSetting.value,
    keywordBlocked.value
  )
])
const tableScrollX = computed(() => sumTableColumnWidths(columns.value))

// --- I/O Menu (Template / Import / Filtered Export) ---
const ioMenuOptions = computed(() => [
  { label: '下载设备 Excel 标准导入模板', key: 'template' },
  { label: '上传 Excel 增量合并导入', key: 'import' },
  { type: 'divider' as const, key: 'd1', label: '' },
  { label: '导出当前筛选结果 (.xlsx)', key: 'export_xlsx', disabled: keywordBlocked.value },
  { label: '导出设备端口面板图 (.zip)', key: 'export_port_panels' }
])

async function handleIOCommand(key: string) {
  if (!store.currentProject) return
  if (key === 'template') {
    try {
      await api.downloadExcelTemplate(store.currentProject.id)
    } catch (e: any) {
      message.error(e?.message || '下载导入模板失败')
    }
  } else if (key === 'import') {
    emit('import-excel')
  } else if (key === 'export_port_panels') {
    emit('export-port-panels', selectedRowKeys.value.length > 0 ? [...selectedRowKeys.value] : [])
  } else if (key === 'export_xlsx') {
    if (keywordBlocked.value) return
    exporting.value = true
    try {
      const query = appliedQuery.value
      await api.exportTableXLSX(store.currentProject.id, 'devices', {
        keyword: (query.keywordMode === 'regex' ? query.keyword : query.keyword.trim()) || undefined,
        keyword_mode: query.keywordMode === 'regex' ? 'regex' : undefined,
        keyword_field: query.keywordField !== 'all' ? query.keywordField : undefined,
        region: filters.region || undefined,
        room: filters.room || undefined,
        cabinet: filters.cabinet || undefined,
        category: filters.category || undefined,
        form_factor: filters.form_factor || undefined,
        tier: filters.tier || undefined,
        status: filters.status || undefined,
        kpi_preset: kpiFilter.value !== 'all' ? kpiFilter.value : undefined,
        tags: filters.tags.length ? [...filters.tags] : undefined,
        tag_mode: filters.tags.length ? filters.tagMode : undefined,
        ...(deviceHeaderFilter.serializedColumnFilters.value ? { col_filters: deviceHeaderFilter.serializedColumnFilters.value } : {}),
        ...(deviceHeaderFilter.sortState.value
          ? { sort_by: deviceHeaderFilter.sortState.value.key, sort_order: deviceHeaderFilter.sortState.value.order }
          : {})
      })
      message.success('已按当前筛选条件导出设备台账 .xlsx')
    } catch (e: any) {
      message.error(e.message)
    } finally {
      exporting.value = false
    }
  }
}

// --- 6 Batch Loops ---
const batchCanvasOptions = [
  { label: '批量智能放入拓扑画布', key: 'place' },
  { label: '批量移出拓扑画布 (保留台账)', key: 'remove' }
]
function handleBatchCanvasAction(key: string) {
  if (keywordBlocked.value || !selectedRowKeys.value.length) return
  const devs = store.devices.filter((d) => selectedRowKeySet.value.has(d.id))
  if (key === 'place') void placeSingleOrListToCanvas(devs)
  else if (key === 'remove') void removeFromCanvasWithUndo(devs)
}

// 1. Batch Delete with preview + 6s undo
let batchDeleteRequest = 0
let batchDeleteDialog: ReturnType<typeof dialog.warning> | null = null
async function confirmBatchDelete() {
  const context = captureBatchSelection()
  if (!context || batchDeleting.value) return
  const pid = context.project.projectId
  const ids = context.ids
  const request = ++batchDeleteRequest
  batchDeleteDialog?.destroy()
  batchDeleteDialog = null
  const isCurrent = () => request === batchDeleteRequest && isBatchSelectionCurrent(context)
  batchDeleting.value = true
  try {
    const prev = await api.previewBatchDeleteDevices(pid, ids)
    if (!isCurrent()) return
    batchDeleteDialog = dialog.warning({
      title: `确认批量删除 ${prev.device_count} 台设备？`,
      content: `其中 ${prev.devices_with_links} 台存在连线，共将清理 ${prev.affected_link_count} 条关联连线并一起移入同一回收站批次。`,
      positiveText: `确认删除 (${prev.device_count} 台)`,
      negativeText: '取消',
      onPositiveClick: async () => {
        if (!isCurrent() || batchDeleting.value) return false
        batchDeleting.value = true
        try {
          const res = await api.batchDeleteDevices(pid, ids)
          if (!isBatchProjectCurrent(context)) return
          if (isCurrent()) selectedRowKeys.value = []
          await store.reloadProjectAll(pid)
          if (!isBatchProjectCurrent(context)) return
          const notif = notification.success({
            title: '批量删除完成', content: res.summary, duration: 6000, keepAliveOnHover: true,
            action: () => h(NButton, { text: true, type: 'primary', onClick: async () => {
              if (!isBatchProjectCurrent(context)) return
              notif.destroy()
              try {
                const rest = await api.restoreRecycleBatch(pid, res.batch_id)
                if (!isBatchProjectCurrent(context)) return
                await store.reloadProjectAll(pid)
                if (isBatchProjectCurrent(context)) message.success(rest.message || '已撤销整批删除')
              } catch (e: any) {
                if (isBatchProjectCurrent(context)) message.error(e.message)
              }
            } }, { default: () => '立即撤销整批' })
          })
        } catch (err: any) {
          if (isCurrent()) message.error(err?.message || '批量删除设备失败')
        } finally {
          if (request === batchDeleteRequest) batchDeleting.value = false
        }
      }
    })
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (request === batchDeleteRequest) batchDeleting.value = false
  }
}

// 2. Batch Update Attributes
const batchAttrVisible = ref(false)
const savingBatchAttr = ref(false)
let batchAttrRequest = 0
let batchAttrSession = 0
let batchAttrContext: BatchSelectionContext | null = null
watch(
  batchAttrVisible,
  () => {
    ++batchAttrSession
    ++batchAttrRequest
    savingBatchAttr.value = false
    if (!batchAttrVisible.value) batchAttrContext = null
  },
  { flush: 'sync' }
)
onBeforeUnmount(() => {
  ++batchAttrSession
  ++batchAttrRequest
})
const tagOpOptions = [
  { label: '追加', value: 'append' },
  { label: '移除', value: 'remove' },
  { label: '替换', value: 'replace' }
]
const batchAttr = reactive({
  applyTags: false,
  tags: [] as string[],
  tagOp: 'append' as 'append' | 'remove' | 'replace',
  applyRegion: false,
  region: null as string | null,
  applyRoom: false,
  room: null as string | null,
  applyCabinet: false,
  cabinet: null as string | null,
  applyTier: false,
  tier: null as string | null,
  applyRole: false,
  role: '',
  applyStatus: false,
  status: 'new' as DeviceStatus,
  applyUHeight: false,
  uHeight: 1,
  applyRackSlot: false,
  rackSlot: 'full' as 'full' | 'left' | 'right',
  applyPower: false,
  powerW: 0,
  applyWeight: false,
  weightKg: 0,
  applyColor: false,
  canvasColor: '',
  clearRack: false,
  clearUStart: false,
  clearUStartOnMove: true
})

function openBatchAttrModal() {
  const context = captureBatchSelection()
  if (!context) return
  batchAttrContext = context
  batchAttr.applyTags = false
  batchAttr.tags = []
  batchAttr.tagOp = 'append'
  batchAttr.applyRegion = false
  batchAttr.applyRoom = false
  batchAttr.applyCabinet = false
  batchAttr.applyTier = false
  batchAttr.applyRole = false
  batchAttr.applyStatus = false
  batchAttr.applyUHeight = false
  batchAttr.applyRackSlot = false
  batchAttr.rackSlot = 'full'
  batchAttr.applyPower = false
  batchAttr.applyWeight = false
  batchAttr.applyColor = false
  batchAttr.clearRack = false
  batchAttr.clearUStart = false
  batchAttr.clearUStartOnMove = true
  batchAttrVisible.value = true
}

async function submitBatchAttr() {
  const selection = batchAttrContext
  if (!isBatchSelectionCurrent(selection)) return
  const context = selection.project
  if (
    !context ||
    !batchAttrVisible.value ||
    savingBatchAttr.value ||
    !selectedRowKeys.value.length
  ) return
  if (batchAttr.applyTags && batchAttr.tagOp !== 'replace' && !batchAttr.tags.length) {
    message.warning('请选择要追加或移除的标签')
    return
  }
  const request = ++batchAttrRequest
  const session = batchAttrSession
  const isCurrentSession = () =>
    request === batchAttrRequest &&
    session === batchAttrSession &&
    batchAttrVisible.value &&
    isBatchSelectionCurrent(selection)
  const payload: BatchUpdateDevicesRequest = {
    device_ids: selection.ids,
    clear_rack: batchAttr.clearRack,
    clear_u_start: batchAttr.clearUStart,
    clear_u_start_on_move: batchAttr.clearUStartOnMove
  }
  if (batchAttr.applyRegion) payload.region = batchAttr.region || ''
  if (batchAttr.applyRoom) payload.room = batchAttr.room || ''
  if (batchAttr.applyCabinet && !batchAttr.clearRack) payload.cabinet = batchAttr.cabinet || ''
  if (batchAttr.applyTier) payload.tier = batchAttr.tier || ''
  if (batchAttr.applyRole) payload.role = batchAttr.role || ''
  if (batchAttr.applyStatus) payload.status = batchAttr.status
  if (batchAttr.applyUHeight) payload.u_height = batchAttr.uHeight || 1
  if (batchAttr.applyRackSlot) payload.rack_slot = batchAttr.rackSlot
  if (batchAttr.applyPower) payload.power_w = batchAttr.powerW || 0
  if (batchAttr.applyWeight) payload.weight_kg = batchAttr.weightKg || 0
  if (batchAttr.applyColor) payload.canvas_color = batchAttr.canvasColor || ''
  if (batchAttr.applyTags) {
    payload.tag_op = batchAttr.tagOp
    payload.tags = [...batchAttr.tags]
  }

  savingBatchAttr.value = true
  try {
    const res = await api.batchUpdateDevices(context.projectId, payload)
    if (!isCurrentSession()) return
    await store.reloadProjectAll(context.projectId)
    if (!isCurrentSession()) return
    batchAttrVisible.value = false
    message.success(`已批量更新 ${res.updated_count} 台设备`)
    if (res.media_warnings?.length) {
      notification.warning({ title: '跨机房介质提示', content: res.media_warnings.join('；'), duration: 8000 })
    }
  } catch (e: any) {
    if (isCurrentSession()) message.error(e.message)
  } finally {
    if (isCurrentSession()) savingBatchAttr.value = false
  }
}

watch([() => store.currentProject?.id, () => store.projectEpoch], () => {
  filters.tags = []
  filters.tagMode = 'any'
  deviceHeaderFilter.resetAll()
  tagManagerVisible.value = false
  selectedRowKeys.value = []
  batchAttrVisible.value = false
  ++batchAttrRequest
  savingBatchAttr.value = false
})

// 3. Allocate Mgmt IP with Dry-Run Preview
const ipModalVisible = ref(false)
const loadingIpPreview = ref(false)
const committingIP = ref(false)
const ipPreviewResult = ref<AllocateMgmtIPResult | null>(null)
const ipForm = reactive({
  cidr: '',
  startIp: '',
  overwrite: false,
  useSelection: false
})
let ipProjectContext: WorkspaceProjectContext | null = null
let ipSelectionContext: BatchSelectionContext | null = null
let ipModalSession = 0
let ipPreviewRequest = 0
watch(ipModalVisible, () => {
  ++ipModalSession
  ++ipPreviewRequest
  loadingIpPreview.value = false
  committingIP.value = false
  if (!ipModalVisible.value) { ipProjectContext = null; ipSelectionContext = null; ipPreviewResult.value = null }
}, { flush: 'sync' })
watch(() => ipForm.useSelection, (useSelection) => {
  ++ipModalSession
  ++ipPreviewRequest
  ipPreviewResult.value = null
  loadingIpPreview.value = false
  ipSelectionContext = useSelection ? captureBatchSelection() : null
  if (useSelection && !ipSelectionContext) ipModalVisible.value = false
}, { flush: 'sync' })
function isIPSessionCurrent(project: WorkspaceProjectContext, session: number, selection: BatchSelectionContext | null) {
  return !batchDisposed && ipModalVisible.value && session === ipModalSession
    && store.isProjectContextCurrent(project) && ipForm.useSelection === !!selection
    && (!selection || isBatchSelectionCurrent(selection))
}

const ipPreviewColumns: DataTableColumns<AllocateMgmtIPItem> = [
  { title: '设备名称', key: 'hostname', width: 170, render: (r) => h('strong', { class: 'mono' }, r.hostname) },
  { title: '原管理 IP', key: 'old_mgmt_ip', width: 130, render: (r) => r.old_mgmt_ip || '-' },
  {
    title: '操作',
    key: 'action',
    width: 85,
    render: (r) =>
      r.action === 'skip'
        ? h(NTag, { size: 'tiny', type: 'default', bordered: false }, { default: () => '跳过' })
        : h(NTag, { size: 'tiny', type: 'success', bordered: false }, { default: () => '拟分配' })
  },
  {
    title: '拟分配 IP / 跳过原因',
    key: 'result',
    render: (r) => (r.action === 'skip' ? h('span', { style: 'color:#64748b' }, r.reason || '跳过') : h('strong', { class: 'mono', style: 'color:#15803d' }, r.mgmt_ip))
  }
]

function openMgmtIPModal(fromSelection: boolean) {
  const project = store.captureProjectContext()
  const selection = fromSelection ? captureBatchSelection() : null
  if (!project || (fromSelection && !selection)) return
  ipProjectContext = project
  ipSelectionContext = selection
  ipForm.cidr = store.projectSettings.mgmt_subnet_cidr || '10.10.0.0/24'
  ipForm.startIp = ''
  ipForm.overwrite = false
  ipForm.useSelection = fromSelection
  ipPreviewResult.value = null
  ipModalVisible.value = true
}

async function runIPDryRun() {
  const project = ipProjectContext
  const selection = ipForm.useSelection ? ipSelectionContext : null
  const session = ipModalSession
  if (!project || !isIPSessionCurrent(project, session, selection) || loadingIpPreview.value || committingIP.value) return
  const request = ++ipPreviewRequest
  const isCurrent = () => request === ipPreviewRequest && isIPSessionCurrent(project, session, selection)
  loadingIpPreview.value = true
  try {
    const result = await api.allocateMgmtIP(project.projectId, {
      cidr: ipForm.cidr.trim(), start_ip: ipForm.startIp.trim(),
      device_ids: selection?.ids, overwrite: ipForm.overwrite, dry_run: true
    })
    if (isCurrent()) ipPreviewResult.value = result
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) loadingIpPreview.value = false
  }
}

async function commitIPAllocation() {
  const project = ipProjectContext
  const selection = ipForm.useSelection ? ipSelectionContext : null
  const session = ipModalSession
  if (!project || !isIPSessionCurrent(project, session, selection) || committingIP.value) return
  committingIP.value = true
  try {
    const res = await api.allocateMgmtIP(project.projectId, {
      cidr: ipForm.cidr.trim(), start_ip: ipForm.startIp.trim(),
      device_ids: selection?.ids, overwrite: ipForm.overwrite, dry_run: false
    })
    if (!isIPSessionCurrent(project, session, selection)) return
    ipModalVisible.value = false
    const completedSession = ipModalSession
    await store.reloadProjectAll(project.projectId)
    if (!batchDisposed && completedSession === ipModalSession && store.isProjectContextCurrent(project)) {
      message.success(`已成功分配 ${res.assigned_count} 台管理 IP（跳过 ${res.skipped_count} 台）`)
    }
  } catch (e: any) {
    if (isIPSessionCurrent(project, session, selection)) message.error(e.message)
  } finally {
    if (isIPSessionCurrent(project, session, selection)) committingIP.value = false
  }
}

// 4. Batch Chassis Cards (same-template chassis devices)
const selectedDevicesList = computed(() => store.devices.filter((d) => selectedRowKeySet.value.has(d.id)))
const canBatchChassisCards = computed(() => {
  const list = selectedDevicesList.value
  if (list.length === 0) return false
  const tpl0 = list[0].template_id
  return list.every((d) => d.form_factor === 'chassis' && d.template_id === tpl0)
})
const batchChassisSample = computed(() => selectedDevicesList.value[0] || null)
const batchChassisVisible = ref(false)
const savingBatchChassis = ref(false)
let batchChassisContext: BatchSelectionContext | null = null
let batchChassisSession = 0
watch(batchChassisVisible, () => {
  ++batchChassisSession
  savingBatchChassis.value = false
  if (!batchChassisVisible.value) batchChassisContext = null
}, { flush: 'sync' })
const batchFillCardId = ref<string | null>(null)
const batchSlotRows = ref<{ slot_no: string; card_template_id: string | null }[]>([])
const linecardOptions = computed(() =>
  store.linecards.map((c) => ({ label: `${c.card_model} (${c.total_ports}口)`, value: c.id }))
)

function openBatchChassisModal() {
  const context = captureBatchSelection()
  if (!context) return
  const sample = batchChassisSample.value
  if (!sample) return
  const slots = sample.lpu_slots?.length ? sample.lpu_slots : ['1', '2', '3', '4']
  const existingMap: Record<string, string> = {}
  for (const cc of sample.chassis_cards || []) existingMap[cc.slot_no] = cc.card_template_id
  batchSlotRows.value = slots.map((s) => ({ slot_no: s, card_template_id: existingMap[s] || null }))
  batchFillCardId.value = store.linecards[0]?.id || null
  batchChassisContext = context
  batchChassisVisible.value = true
}

function fillAllBatchSlots() {
  if (!batchFillCardId.value) return
  for (const r of batchSlotRows.value) r.card_template_id = batchFillCardId.value
}

async function submitBatchChassis() {
  const context = batchChassisContext
  const session = batchChassisSession
  if (!batchChassisVisible.value || !isBatchSelectionCurrent(context) || savingBatchChassis.value) return
  const isCurrent = () => session === batchChassisSession && batchChassisVisible.value && isBatchSelectionCurrent(context)
  savingBatchChassis.value = true
  try {
    const slots = batchSlotRows.value.filter((r) => Boolean(r.card_template_id))
      .map((r) => ({ slot_no: r.slot_no, card_template_id: r.card_template_id! }))
    const res = await api.batchConfigureChassisCards(context.project.projectId, { device_ids: context.ids, slots })
    if (!isCurrent()) return
    batchChassisVisible.value = false
    const completedSession = batchChassisSession
    await store.reloadProjectAll(context.project.projectId)
    if (completedSession === batchChassisSession && isBatchProjectCurrent(context)) {
      message.success(`已为 ${res.updated_count} 台框式设备统一配置板卡并展开端口`)
    }
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) savingBatchChassis.value = false
  }
}


// 5. Batch Clone
const batchCloneVisible = ref(false)
const savingBatchClone = ref(false)
let batchCloneContext: BatchSelectionContext | null = null
let batchCloneSession = 0
watch(batchCloneVisible, () => {
  ++batchCloneSession
  savingBatchClone.value = false
  if (!batchCloneVisible.value) batchCloneContext = null
}, { flush: 'sync' })
const cloneForm = reactive<{ countPerDevice: number | null; placeOnCanvas: boolean }>({ countPerDevice: 1, placeOnCanvas: false })
const normalizedCloneCount = computed(() => Number.isFinite(cloneForm.countPerDevice)
  ? Math.max(1, Math.floor(cloneForm.countPerDevice || 1)) : 1)
function openBatchCloneModal() {
  const context = captureBatchSelection()
  if (!context) return
  batchCloneContext = context
  cloneForm.countPerDevice = 1
  cloneForm.placeOnCanvas = false
  batchCloneVisible.value = true
}
async function submitBatchClone() {
  const context = batchCloneContext
  const session = batchCloneSession
  if (!batchCloneVisible.value || !isBatchSelectionCurrent(context) || savingBatchClone.value) return
  const isCurrent = () => session === batchCloneSession && batchCloneVisible.value && isBatchSelectionCurrent(context)
  const count = normalizedCloneCount.value
  if (count > 20 || context.ids.length * count > 100) {
    message.error('每次最多克隆 100 台设备，每台最多克隆 20 份')
    return
  }
  savingBatchClone.value = true
  try {
    const res = await api.batchCloneDevices(context.project.projectId, {
      device_ids: context.ids, count_per_device: count, place_on_canvas: cloneForm.placeOnCanvas
    })
    if (!isCurrent()) return
    batchCloneVisible.value = false
    const completedSession = batchCloneSession
    await store.reloadProjectAll(context.project.projectId)
    if (completedSession === batchCloneSession && isBatchProjectCurrent(context)) {
      message.success(`已批量克隆生成 ${res.cloned_count} 台设备`)
    }
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) savingBatchClone.value = false
  }
}

// Closing stale dialogs also prevents them from becoming usable when a newer query is ready.
function invalidateBatchOperations() {
  ++batchSelectionGeneration
  ++batchDeleteRequest
  batchDeleteDialog?.destroy()
  batchDeleteDialog = null
  batchDeleting.value = false
  batchAttrVisible.value = false
  batchChassisVisible.value = false
  batchCloneVisible.value = false
  if (ipForm.useSelection) ipModalVisible.value = false
}
watch(selectedRowKeys, invalidateBatchOperations, { deep: true, flush: 'sync' })
watch([() => store.currentProject?.id, () => store.projectEpoch, () => store.activeView], () => {
  invalidateBatchOperations()
  ipModalVisible.value = false
}, { flush: 'sync' })
onBeforeUnmount(() => {
  batchDisposed = true
  invalidateBatchOperations()
  ipModalVisible.value = false
})


</script>

<style scoped>
.ledger-shell {
  height: 100%;
  width: 100%;
  display: flex;
  flex-direction: column;
  background: #ffffff;
  overflow: hidden;
}
.ledger-row1 {
  min-height: 44px;
  padding: 6px 12px;
  flex-wrap: wrap;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.kpi-pills {
  display: flex;
  align-items: center;
  gap: 6px;
  overflow-x: auto;
}
.kpi-pill {
  height: 28px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid #cbd5e1;
  background: #f8fafc;
  color: #334155;
  font-size: 12px;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  white-space: nowrap;
}
.kpi-pill:hover {
  background: #eff6ff;
  border-color: #93c5fd;
}
.kpi-pill.active {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
  font-weight: 600;
}
.kpi-pill.warn:not(.active) {
  border-color: #fca5a5;
  background: #fef2f2;
  color: #b91c1c;
}
.kpi-count {
  font-size: 11px;
  opacity: 0.9;
}
.row1-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.ledger-row2 {
  min-height: 40px;
  padding: 6px 12px;
  flex-wrap: wrap;
  border-bottom: 1px solid #e2e8f0;
  background: #f8fafc;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.ledger-row2.batch-active {
  background: #eff6ff;
  border-bottom-color: #93c5fd;
}
.filter-controls,
.batch-left,
.batch-right {
  display: flex;
  align-items: center;
  gap: 6px;
}
.filter-controls {
  flex-wrap: wrap;
  flex: 1;
  min-width: 0;
}
.keyword-filter-group { display: flex; align-items: center; gap: 6px; flex: 1 1 420px; max-width: 520px; min-width: 0; }
.keyword-input { flex: 1; min-width: 0; }
.keyword-status { padding: 4px 12px; color: #b45309; background: #fffbeb; font-size: 12px; display: flex; gap: 8px; align-items: center; }
.keyword-status.error { color: #b91c1c; background: #fef2f2; }
.batch-tags-field {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  width: 100%;
}
.batch-tags-hint {
  width: 100%;
  color: #64748b;
  font-size: 12px;
}
.row2-stat {
  font-size: 12px;
  color: #64748b;
  white-space: nowrap;
}
.batch-count {
  font-size: 12.5px;
  color: #1e3a8a;
}
.more-filter-pop {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.mf-lbl {
  font-size: 11.5px;
  font-weight: 600;
  color: #475569;
  margin-top: 2px;
}
.ledger-table-wrap {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.ledger-table-wrap :deep(.n-data-table-th) {
  height: 36px;
  padding: 6px 8px;
  font-size: 12px;
}
.ledger-table-wrap :deep(.n-data-table-td) {
  height: 36px;
  padding: 4px 8px;
  font-size: 12px;
}
.ledger-table-wrap :deep(.row-ops-cell) {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
}
.ledger-table-wrap :deep(.u-bad-text) {
  color: #dc2626;
  font-weight: 600;
}
.ledger-footer {
  height: 32px;
  min-height: 32px;
  padding: 0 12px;
  border-top: 1px solid #e2e8f0;
  background: #f8fafc;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.footer-note {
  font-size: 11.5px;
  color: #64748b;
}
.modal-sec-tip {
  font-size: 12px;
  color: #64748b;
  margin-bottom: 10px;
}
.chk-field {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.color-dots-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 2px;
}
.color-dots-row.disabled {
  opacity: 0.45;
  pointer-events: none;
}
.c-dot {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 1.5px solid #cbd5e1;
  cursor: pointer;
}
.c-dot.active {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.25);
}
.rack-flags-box {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.ip-preview-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 4px;
}
.chassis-batch-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}
.chassis-slot-grid {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 340px;
  overflow-y: auto;
}
.chassis-slot-cell {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 6px 10px;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
}
.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
