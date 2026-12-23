<template>
  <div class="lm-shell">
    <!-- Toolbar Row 1 (44px): Subview Switcher Pills + Primary Actions -->
    <div class="lm-row1">
      <div class="subview-pills">
        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'links' }"
          @click="activeSubTab = 'links'"
        >
          <Cable :size="13" />
          <span>物理连线台账</span>
          <span class="sub-count tabular-nums">{{ store.links.length }}</span>
          <span v-if="store.bom.missing_length_count > 0" class="sub-warn tabular-nums">
            缺线长 {{ store.bom.missing_length_count }}
          </span>
        </button>

        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'ports' }"
          @click="activeSubTab = 'ports'"
        >
          <Cpu :size="13" />
          <span>全量端口矩阵</span>
          <span class="sub-count tabular-nums">{{ totalPortSummary }}</span>
        </button>

        <button
          class="sub-pill"
          :class="{ active: activeSubTab === 'oob' }"
          @click="activeSubTab = 'oob'"
        >
          <ShieldAlert :size="13" />
          <span>OOB 管理矩阵</span>
          <span class="sub-count tabular-nums">{{ oobCoveredCount }}/{{ store.devices.length }}</span>
        </button>
      </div>

      <div class="row1-actions">
        <n-button size="small" type="primary" @click="$emit('create-link')">
          <template #icon><Plus :size="14" /></template>
          新增连线
        </n-button>
        <n-button size="small" secondary @click="$emit('restore-topology')">
          <template #icon><Network :size="14" /></template>
          连线表还原
        </n-button>
        <n-button size="small" secondary @click="linkColorRulesVisible = true">
          <template #icon><Palette :size="13" /></template>
          链路染色
        </n-button>
        <n-button
          size="small"
          secondary
          :loading="exportingTab"
          :disabled="currentQueryBlocked"
          @click="exportCurrentTabXLSX"
        >
          <template #icon><Download :size="13" /></template>
          导出 .xlsx
        </n-button>
        <n-button size="small" secondary data-testid="open-column-settings" @click="columnSettingsVisible = true">
          <template #icon><Settings2 :size="13" /></template>
          列设置
        </n-button>
      </div>
    </div>

    <!-- Toolbar Row 2 (40px): Filters OR In-Place Batch Action Bar -->
    <div v-if="activeSubTab === 'links' && selectedLinkIds.length > 0" class="lm-row2 batch-active">
      <div class="batch-left">
        <strong class="batch-count tabular-nums">已选 {{ selectedLinkIds.length }} 条连线</strong>
        <n-button
          v-if="selectedLinkIds.length < filteredLinks.length"
          size="tiny"
          quaternary
          type="primary"
          :disabled="linkQueryBlocked" @click="selectAllFilteredLinks"
        >
          全选当前筛选 ({{ filteredLinks.length }})
        </n-button>
        <n-button size="tiny" quaternary @click="selectedLinkIds = []">取消选择</n-button>
      </div>
      <div class="batch-right">
        <n-button
          size="tiny"
          secondary
          type="primary"
          :disabled="linkQueryBlocked"
          @click="openLinkBatchAttrModal"
        >
          批量修改属性
        </n-button>
        <n-button
          size="tiny"
          secondary
          type="error"
          :loading="batchDeletingLinks"
          :disabled="linkQueryBlocked"
          @click="confirmBatchDeleteLinks"
        >
          批量删除
        </n-button>
      </div>
    </div>

    <!-- Links Filters -->
    <div v-else-if="activeSubTab === 'links'" class="lm-row2">
      <div class="filter-controls">
        <div class="keyword-filter">
          <KeywordFieldSelect v-model:value="linkKeywordField" scope="links" />
          <n-input
            v-model:value="linkFilters.keyword"
            size="small"
            clearable
            :placeholder="keywordPlaceholder('links', linkKeywordField, linkRegexEnabled)"
            :status="linkQueryStatus === 'invalid' ? 'error' : undefined"
            class="keyword-input"
            @compositionstart="onLinkCompositionStart"
            @compositionend="onLinkCompositionEnd"
            @keydown.enter="onLinkEnter"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <RegexFilterButton v-model:enabled="linkRegexEnabled" />
        </div>
        <n-select
          v-model:value="linkFilters.usage"
          :options="linkUsageFilterOptions"
          size="small"
          clearable
          placeholder="链路用途"
          style="width: 128px"
        />
        <n-select
          v-model:value="linkFilters.spaceType"
          :options="spaceTypeOptions"
          size="small"
          clearable
          placeholder="空间场景"
          style="width: 118px"
        />
        <DeviceTagFilter v-model="linkFilters.tags" v-model:mode="linkFilters.tagMode" :options="tagOptions" placeholder="端点设备标签" style="width: 200px" />
        <n-select v-model:value="linkFilters.tagScope" :options="linkTagScopeOptions" size="small" style="width: 126px" />
        <n-select v-model:value="linkFilters.linkTags" :options="linkOwnTagOptions" multiple filterable clearable :max-tag-count="1" size="small" placeholder="链路标签" style="width: 150px" />
        <n-select v-model:value="linkFilters.linkTagMode" :options="linkOwnTagModeOptions" size="small" style="width: 80px" />
        <n-checkbox v-model:checked="linkFilters.onlyMissingLength" size="small">仅缺线长</n-checkbox>
        <n-checkbox v-model:checked="linkFilters.onlyMediaWarning" size="small">仅媒体告警</n-checkbox>
        <n-button v-if="hasLinkFilters" size="small" quaternary @click="resetLinkFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        <template v-if="!linkQueryBlocked">匹配 {{ filteredLinks.length }} / {{ store.links.length }} 条</template>
        <template v-else>当前结果尚未更新</template>
      </div>
    </div>

    <!-- Ports Filters (Server-side Paginated 15k Matrix) -->
    <div v-else-if="activeSubTab === 'ports'" class="lm-row2">
      <div class="filter-controls">
        <div class="keyword-filter">
          <KeywordFieldSelect v-model:value="portKeywordField" scope="ports" />
          <n-input
            v-model:value="portKeywordInput"
            size="small"
            clearable
            :placeholder="keywordPlaceholder('ports', portKeywordField, portRegexEnabled)"
            :status="portQueryStatus === 'invalid' ? 'error' : undefined"
            class="keyword-input"
            @compositionstart="onPortCompositionStart"
            @compositionend="onPortCompositionEnd"
            @keydown.enter="onPortEnter"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <RegexFilterButton v-model:enabled="portRegexEnabled" />
        </div>
        <n-select
          v-model:value="portFilters.device_id"
          :options="deviceSelectOptions"
          size="small"
          clearable
          filterable
          placeholder="设备筛选"
          style="width: 140px"
        />
        <n-select
          v-model:value="portFilters.room"
          :options="roomOptions"
          size="small"
          clearable
          placeholder="机房"
          style="width: 112px"
        />
        <n-select
          v-model:value="portFilters.port_rate"
          :options="portRateOptions"
          size="small"
          clearable
          placeholder="速率"
          style="width: 96px"
        />
        <n-select
          v-model:value="portFilters.connector"
          :options="portConnectorOptions"
          size="small"
          clearable
          placeholder="封装"
          style="width: 102px"
        />
        <n-select
          v-model:value="portFilters.occupied"
          :options="occupiedOptions"
          size="small"
          clearable
          placeholder="占用状态"
          style="width: 100px"
        />
        <DeviceTagFilter v-model="portFilters.tags" v-model:mode="portFilters.tagMode" :options="tagOptions" style="width: 200px" />
        <n-button v-if="hasPortFilters" size="small" quaternary @click="resetPortFilters()">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        <template v-if="!portQueryBlocked">匹配 {{ portPage.total }} · 空闲 {{ portPage.free_count }}</template>
        <template v-else>当前结果尚未更新</template>
      </div>
    </div>

    <!-- OOB Filters -->
    <div v-else class="lm-row2">
      <div class="filter-controls">
        <div class="keyword-filter">
          <KeywordFieldSelect v-model:value="oobKeywordField" scope="oob" />
          <n-input
            v-model:value="oobKeyword"
            size="small"
            clearable
            :placeholder="keywordPlaceholder('oob', oobKeywordField, oobRegexEnabled)"
            :status="oobQueryStatus === 'invalid' ? 'error' : undefined"
            class="keyword-input"
            @compositionstart="onOOBCompositionStart"
            @compositionend="onOOBCompositionEnd"
            @keydown.enter="onOOBEnter"
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <RegexFilterButton v-model:enabled="oobRegexEnabled" />
        </div>
        <DeviceTagFilter v-model="oobTags" v-model:mode="oobTagMode" :options="tagOptions" style="width: 200px" />
        <n-checkbox v-model:checked="oobOnlyMissing" size="small">仅显示未接入带外</n-checkbox>
        <n-checkbox v-model:checked="oobOnlyMissingIP" size="small">仅缺管理 IP</n-checkbox>
        <n-button v-if="hasOOBFilters" size="small" quaternary @click="resetOOBFilters">重置</n-button>
      </div>
      <div class="row2-stat tabular-nums">
        <template v-if="!oobQueryBlocked">匹配 {{ filteredOOBRows.length }} / {{ store.devices.length }} 台 · 已覆盖 {{ oobCoveredCount }} 台</template>
        <template v-else>当前结果尚未更新</template>
      </div>
    </div>

    <div v-if="currentQueryNotice" class="query-notice" :class="{ 'query-error': currentQueryError }" role="status" aria-live="polite">
      {{ currentQueryNotice }}
      <n-button v-if="currentQueryError" size="tiny" quaternary @click="retryCurrentQuery">重试</n-button>
    </div>

    <!-- Active Column Filter & Sort Chips Bar -->
    <ActiveColumnFilterBar
      :chips="activeHeaderFilterChips"
      :sort-label="activeHeaderSortLabel"
      :sort-order="activeHeaderSortOrder"
      :disabled="currentQueryBlocked"
      @clear-column="clearActiveColumnFilter"
      @clear-sort="clearActiveColumnSort"
      @clear-all="clearAllActiveColumnFilters"
    />

    <!-- Main Full-Viewport Data Table -->
    <div class="lm-table-wrap">
      <n-data-table
        v-if="activeSubTab === 'links'"
        :columns="linkColumns"
        :data="pagedLinks"
        :loading="linkQueryPending"
        :row-key="(r: ProjectLink) => r.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="linkTableScrollX"
        flex-height
        class="lm-table"
      >
        <template #empty>
          {{ currentQueryBlocked ? (currentQueryError ? '本次筛选未生效，请修正条件或重试' : '筛选中，当前结果尚未更新') : '没有匹配结果' }}
        </template>
      </n-data-table>

      <n-data-table
        v-else-if="activeSubTab === 'ports'"
        :columns="portColumns"
        :data="portPage.items"
        :loading="loadingPorts"
        :row-key="(r: ProjectInterfaceRow) => r.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="portTableScrollX"
        flex-height
        class="lm-table"
      >
        <template #empty>
          {{ currentQueryBlocked ? (currentQueryError ? '本次筛选未生效，请修正条件或重试' : '筛选中，当前结果尚未更新') : '没有匹配结果' }}
        </template>
      </n-data-table>

      <n-data-table
        v-else
        :columns="oobColumns"
        :data="pagedOOBRows"
        :loading="oobQueryPending"
        :row-key="(r: OOBRow) => r.device.id"
        size="small"
        striped
        :bordered="false"
        :scroll-x="oobTableScrollX"
        flex-height
        class="lm-table"
      >
        <template #empty>
          {{ currentQueryBlocked ? (currentQueryError ? '本次筛选未生效，请修正条件或重试' : '筛选中，当前结果尚未更新') : '没有匹配结果' }}
        </template>
      </n-data-table>
    </div>

    <!-- Compact 32px Pagination Footer -->
    <div class="lm-footer">
      <template v-if="activeSubTab === 'links'">
        <div class="footer-info tabular-nums">
          <template v-if="!linkQueryBlocked">显示 {{ pagedLinks.length }} 条 · 缺线长 {{ store.bom.missing_length_count }} 条 · 媒体告警 {{ store.bom.media_warning_count }} 条</template>
          <template v-else>当前显示上次有效结果，尚未更新</template>
        </div>
        <n-pagination
          v-model:page="linkPagination.page"
          v-model:page-size="linkPagination.pageSize"
          :item-count="filteredLinks.length"
          :page-sizes="[25, 50, 100]"
          size="small"
          show-size-picker
        />
      </template>

      <template v-else-if="activeSubTab === 'ports'">
        <div class="footer-info tabular-nums">
          <template v-if="!portQueryBlocked">全工程服务端分页 · 当前第 {{ portPage.page }} 页（共 {{ portPage.total }} 个端口，空闲 {{ portPage.free_count }} 个）</template>
          <template v-else>端口筛选结果尚未更新</template>
        </div>
        <n-pagination
          :page="portFilters.page"
          :disabled="portQueryBlocked"
          :page-size="portFilters.page_size"
          :item-count="portPage.total"
          :page-sizes="[50, 100, 200]"
          size="small"
          show-size-picker
          @update:page="onPortPageChange"
          @update:page-size="onPortPageSizeChange"
        />
      </template>

      <template v-else>
        <div class="footer-info tabular-nums">
          <template v-if="!oobQueryBlocked">显示 {{ pagedOOBRows.length }} / {{ filteredOOBRows.length }} 台设备</template>
          <template v-else>当前显示上次有效结果，尚未更新</template>
        </div>
        <n-pagination
          v-model:page="oobPagination.page"
          v-model:page-size="oobPagination.pageSize"
          :item-count="filteredOOBRows.length"
          :page-sizes="[25, 50, 100]"
          size="small"
          show-size-picker
        />
      </template>
    </div>
    <LinkColorRulesModal v-model:show="linkColorRulesVisible" />
    <LinkBatchAttrModal v-model="linkBatchAttrVisible" :link-ids="linkBatchAttrIds" />
    <TableColumnSettingsModal
      v-model:show="columnSettingsVisible"
      :table-label="activeColumnTableLabel"
      :columns="columnDefinitions"
      :setting="activeColumnSetting"
      @update:setting="updateColumnSetting"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, onMounted, onBeforeUnmount, h, defineAsyncComponent } from 'vue'
import {
  NButton,
  NInput,
  NSelect,
  NCheckbox,
  NDataTable,
  NTag,
  NPagination,
  NDropdown,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import { Cable, Cpu, ShieldAlert, Search, Plus, Network, Download, Palette, Settings2 } from 'lucide-vue-next'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import { matchesDeviceTags, projectTagOptions } from '@/utils/device_tags'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import RegexFilterButton from '@/components/common/RegexFilterButton.vue'
import KeywordFieldSelect from '@/components/common/KeywordFieldSelect.vue'
import LinkBatchAttrModal from '@/components/LinkBatchAttrModal.vue'
import TableColumnSettingsModal from '@/components/common/TableColumnSettingsModal.vue'
import ActiveColumnFilterBar from '@/components/common/ActiveColumnFilterBar.vue'
import { enhanceColumnWithHeader, useTableHeaderFilter } from '@/composables/useTableHeaderFilter'
import {
  buildActiveFilterChips,
  formatFilterOptionValue,
  hasActiveColumnFilters as checkHasActiveColumnFilters,
  naturalCompare,
  serializeColumnFilters,
  type ColumnFilterMap,
  type ColumnFilterSpec,
  type ColumnSortKind,
  type SortDirection,
  type TableSortState
} from '@/utils/table_column_filter'
const LinkColorRulesModal = defineAsyncComponent(() => import('@/components/LinkColorRulesModal.vue'))
const linkColorRulesVisible = ref(false)
import { keywordPlaceholder, matchesKeywordText, type LinkKeywordField, type PortKeywordField, type OOBKeywordField } from '@/utils/keyword_fields'
import { keywordQueryError, useRegexMatches, type AppliedKeywordQuery, type KeywordQueryStatus } from '@/composables/useRegexMatches'
import type {
  ProjectDevice,
  ProjectInterfaceRow,
  ProjectInterfacesPage,
  ProjectInterfacesFilter,
  TagFilterMode,
  TableExportQuery,
  ProjectLink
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
  (e: 'create-link'): void
  (e: 'create-mgmt-link', devId: string): void
  (e: 'create-link-from-port', payload: { deviceId: string; interfaceId: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'restore-topology'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const { linkTab: activeSubTab } = storeToRefs(useNavigationStore())
const exportingTab = ref(false)
type LinkColumnTable = 'links' | 'ports' | 'oob'
const columnSettingsVisible = ref(false)
const columnSettings = reactive<Record<LinkColumnTable, TableColumnSetting>>({
  links: loadTableColumnSetting('links'),
  ports: loadTableColumnSetting('ports'),
  oob: loadTableColumnSetting('oob')
})
const activeColumnTable = computed<LinkColumnTable>(() =>
  activeSubTab.value === 'ports' ? 'ports' : activeSubTab.value === 'oob' ? 'oob' : 'links'
)
const activeColumnTableLabel = computed(() =>
  activeColumnTable.value === 'links' ? '物理连线台账' : activeColumnTable.value === 'ports' ? '全量端口矩阵' : 'OOB 管理矩阵'
)
const activeColumnSetting = computed(() => columnSettings[activeColumnTable.value])
function updateColumnSetting(next: TableColumnSetting) {
  const tableId = activeColumnTable.value
  const normalized = normalizeTableColumnSetting(next)
  columnSettings[tableId] = normalized
  saveTableColumnSetting(tableId, normalized)
}
watch(activeSubTab, () => { columnSettingsVisible.value = false })
const tagOptions = computed(() => projectTagOptions(store.devices))
const linkOwnTagOptions = computed(() => {
  const counts = new Map<string, { label: string; count: number }>()
  for (const link of store.links) {
    const seen = new Set<string>()
    for (const raw of link.tags || []) {
      const tag = raw.trim()
      const key = tag.toLowerCase()
      if (!key || seen.has(key)) continue
      seen.add(key)
      const entry = counts.get(key)
      if (entry) entry.count++
      else counts.set(key, { label: tag, count: 1 })
    }
  }
  return [...counts.values()].sort((a, b) => a.label.localeCompare(b.label, 'zh-CN')).map((entry) => ({ label: entry.label + ' (' + entry.count + ')', value: entry.label }))
})
const linkOwnTagModeOptions = [
  { label: '任一', value: 'any' },
  { label: '同时', value: 'all' },
  { label: '排除', value: 'exclude' }
]
const devicesById = computed(() => new Map(store.devices.map((device) => [device.id, device])))
const linkTagScopeOptions = [
  { label: '任一端匹配', value: 'either' },
  { label: '双端均匹配', value: 'both' }
]

// ===================== Subview 1: Links Ledger =====================
const selectedLinkIds = ref<string[]>([])
const selectedLinkIdSet = computed(() => new Set(selectedLinkIds.value))
const linkBatchAttrVisible = ref(false)
const linkBatchAttrIds = ref<string[]>([])
const batchDeletingLinks = ref(false)
let batchDeleteLinkRequest = 0
let batchDeleteLinkDialog: ReturnType<typeof dialog.warning> | null = null
const linkFilters = reactive<{
  keyword: string
  usage: string | null
  spaceType: string | null
  onlyMissingLength: boolean
  onlyMediaWarning: boolean
  tags: string[]
  tagMode: TagFilterMode
  tagScope: 'either' | 'both'
  linkTags: string[]
  linkTagMode: TagFilterMode
}>({
  keyword: '',
  usage: null,
  spaceType: null,
  onlyMissingLength: false,
  onlyMediaWarning: false,
  tags: [],
  tagMode: 'any',
  tagScope: 'either',
  linkTags: [],
  linkTagMode: 'any'
})
const linkPagination = reactive({ page: 1, pageSize: 50 })
const linkRegexEnabled = ref(false)
const linkKeywordField = ref<LinkKeywordField>('all')
let linkFilterGeneration = 0
const linkKeyword = computed({ get: () => linkFilters.keyword, set: (value: string) => { linkFilters.keyword = value } })
const {
  matchedIds: linkMatchedIds,
  appliedQuery: linkAppliedQuery,
  status: linkQueryStatus,
  error: linkQueryError,
  blocked: linkQueryBlocked,
  pending: linkQueryPending,
  submit: submitLinkQuery,
  reset: resetLinkQuery,
  onCompositionStart: onLinkCompositionStart,
  onCompositionEnd: onLinkCompositionEnd,
  onEnter: onLinkEnter
} = useRegexMatches({
  scope: 'links',
  keyword: linkKeyword,
  enabled: linkRegexEnabled,
  keywordField: linkKeywordField,
  active: () => activeSubTab.value === 'links' && !store.loadingProject,
  projectId: () => store.currentProject?.id,
  projectEpoch: () => store.projectEpoch,
  resources: () => [store.devices, store.links, store.loadingProject],
  onInvalidate: () => {
    ++linkFilterGeneration
    selectedLinkIds.value = []
    linkPagination.page = 1
  },
  onCommit: () => { linkPagination.page = 1 }
})

const linkUsageFilterOptions = [
  { label: 'normal (业务)', value: 'normal' },
  { label: 'mgmt (带外管理)', value: 'mgmt' },
  { label: 'console (串口)', value: 'console' },
  { label: 'peer-link', value: 'peer-link' },
  { label: 'dad', value: 'dad' },
  { label: 'stack-link', value: 'stack-link' }
]
const spaceTypeOptions = [
  { label: '同机柜', value: 'intra_cabinet' },
  { label: '跨机柜', value: 'cross_cabinet' },
  { label: '跨机房', value: 'cross_room' }
]

const hasLinkFilters = computed(
  () =>
    Boolean(
      linkRegexEnabled.value || linkKeywordField.value !== 'all' || linkFilters.keyword.trim() ||
        linkFilters.usage ||
        linkFilters.spaceType ||
        linkFilters.onlyMissingLength ||
        linkFilters.onlyMediaWarning ||
        linkFilters.tags.length ||
        linkFilters.tagScope !== 'either' ||
        linkFilters.linkTags.length ||
        linkFilters.linkTagMode !== 'any' ||
        linkHeaderFilter.hasColumnFilters.value ||
        linkHeaderFilter.hasSort.value
    )
)

function resetLinkFilters() {
  resetLinkQuery()
  linkPagination.page = 1
  linkFilters.usage = null
  linkFilters.spaceType = null
  linkFilters.onlyMissingLength = false
  linkFilters.onlyMediaWarning = false
  linkFilters.tags = []
  linkFilters.tagMode = 'any'
  linkFilters.tagScope = 'either'
  linkFilters.linkTags = []
  linkFilters.linkTagMode = 'any'
  linkHeaderFilter.resetAll()
}

function linkSrcLocDisplay(row: ProjectLink): string {
  return `${row.src_room || '-'} / ${row.src_cabinet || '-'} ${row.src_u_text || ''}`.trim()
}

function linkDstLocDisplay(row: ProjectLink): string {
  return `${row.dst_room || '-'} / ${row.dst_cabinet || '-'} ${row.dst_u_text || ''}`.trim()
}

const linkColumnSpecs: Record<string, ColumnFilterSpec<ProjectLink>> = {
  src_loc: {
    key: 'src_loc',
    label: '源机房/机柜/U位',
    sortKind: 'text',
    getFilterValues: (r) => [linkSrcLocDisplay(r)]
  },
  src_hostname: {
    key: 'src_hostname',
    label: '源设备',
    sortKind: 'text',
    getFilterValues: (r) => [r.src_hostname]
  },
  src_port_name: {
    key: 'src_port_name',
    label: '源接口',
    sortKind: 'text',
    getFilterValues: (r) => [r.src_port_name]
  },
  src_optic_type: {
    key: 'src_optic_type',
    label: '源模块',
    sortKind: 'text',
    getFilterValues: (r) => [r.src_optic_type]
  },
  dst_loc: {
    key: 'dst_loc',
    label: '目机房/机柜/U位',
    sortKind: 'text',
    getFilterValues: (r) => [linkDstLocDisplay(r)]
  },
  dst_hostname: {
    key: 'dst_hostname',
    label: '目的设备',
    sortKind: 'text',
    getFilterValues: (r) => [r.dst_hostname]
  },
  dst_port_name: {
    key: 'dst_port_name',
    label: '目的接口',
    sortKind: 'text',
    getFilterValues: (r) => [r.dst_port_name]
  },
  dst_optic_type: {
    key: 'dst_optic_type',
    label: '目模块',
    sortKind: 'text',
    getFilterValues: (r) => [r.dst_optic_type]
  },
  link_group: {
    key: 'link_group',
    label: '逻辑组',
    sortKind: 'text',
    getFilterValues: (r) => [r.link_group]
  },
  link_usage: {
    key: 'link_usage',
    label: '用途',
    sortKind: 'text',
    getFilterValues: (r) => [r.link_usage]
  },
  fiber_type: {
    key: 'fiber_type',
    label: '光纤/线缆类型',
    sortKind: 'text',
    getFilterValues: (r) => [r.fiber_type]
  },
  link_tags: {
    key: 'link_tags',
    label: '链路标签',
    emptyLabel: '(无标签)',
    sortKind: 'text',
    getFilterValues: (r) => r.tags || [],
    getSortValue: (r) => {
      const list = (r.tags || []).map((t) => t.trim()).filter(Boolean)
      if (!list.length) return null
      list.sort(naturalCompare)
      return list[0]
    }
  },
  cable_length: {
    key: 'cable_length',
    label: '长度(m)',
    sortKind: 'number',
    getFilterValues: (r) => (r.cable_length !== null && r.cable_length !== undefined ? [r.cable_length] : []),
    getSortValue: (r) => r.cable_length
  },
  is_cross_cabinet: {
    key: 'is_cross_cabinet',
    label: '跨机柜',
    sortKind: 'text',
    getFilterValues: (r) => [r.is_cross_cabinet]
  },
  is_cross_room: {
    key: 'is_cross_room',
    label: '跨机房',
    sortKind: 'text',
    getFilterValues: (r) => [r.is_cross_room]
  }
}

const baseFilteredLinks = computed(() => {
  const query = linkAppliedQuery.value
  return store.links.filter((l) => {
    if (linkFilters.usage && l.link_usage !== linkFilters.usage) return false
    if (linkFilters.spaceType && l.space_type !== linkFilters.spaceType) return false
    if (linkFilters.onlyMissingLength && l.cable_length !== null) return false
    if (linkFilters.onlyMediaWarning && !l.media_warning) return false
    if (linkFilters.tags.length) {
      const srcMatches = matchesDeviceTags(devicesById.value.get(l.src_device_id)?.tags, linkFilters.tags, linkFilters.tagMode)
      const dstMatches = matchesDeviceTags(devicesById.value.get(l.dst_device_id)?.tags, linkFilters.tags, linkFilters.tagMode)
      if (linkFilters.tagScope === 'both' ? !(srcMatches && dstMatches) : !(srcMatches || dstMatches)) return false
    }
    if (linkFilters.linkTags.length && !matchesDeviceTags(l.tags, linkFilters.linkTags, linkFilters.linkTagMode)) return false
    if (query.keywordMode === 'regex' && query.keyword !== '') return linkMatchedIds.value?.has(l.id) ?? false
    return matchesKeywordText('links', l, query.keyword, query.keywordField)
  })
})

const linkHeaderFilter = useTableHeaderFilter<ProjectLink>(baseFilteredLinks, linkColumnSpecs, {
  onFilterChange: () => {
    ++linkFilterGeneration
    linkPagination.page = 1
    const visible = new Set(linkHeaderFilter.filteredRows.value.map((l) => l.id))
    selectedLinkIds.value = selectedLinkIds.value.filter((id) => visible.has(id))
  },
  onSortChange: () => {
    linkPagination.page = 1
  }
})

const filteredLinks = linkHeaderFilter.sortedRows

const pagedLinks = computed(() => {
  const start = (linkPagination.page - 1) * linkPagination.pageSize
  return filteredLinks.value.slice(start, start + linkPagination.pageSize)
})

const filteredLinkIdSet = computed(() => new Set(filteredLinks.value.map((link) => link.id)))
const selectedFilteredLinkCount = computed(() => {
  const selected = new Set(selectedLinkIds.value)
  return filteredLinks.value.reduce((count, link) => count + (selected.has(link.id) ? 1 : 0), 0)
})
const allFilteredLinksSelected = computed(() =>
  filteredLinks.value.length > 0 && selectedFilteredLinkCount.value === filteredLinks.value.length
)
const someFilteredLinksSelected = computed(() =>
  selectedFilteredLinkCount.value > 0 && !allFilteredLinksSelected.value
)
function toggleLinkSelection(id: string, checked: boolean) {
  if (linkQueryBlocked.value) return
  if (checked) {
    if (!selectedLinkIdSet.value.has(id)) selectedLinkIds.value = [...selectedLinkIds.value, id]
    return
  }
  selectedLinkIds.value = selectedLinkIds.value.filter((key) => key !== id)
}
function toggleAllFilteredLinks(checked: boolean) {
  if (linkQueryBlocked.value) return
  if (checked) {
    selectAllFilteredLinks()
    return
  }
  const visible = filteredLinkIdSet.value
  selectedLinkIds.value = selectedLinkIds.value.filter((id) => !visible.has(id))
}
const linkSelectionColumn: DataTableColumns<ProjectLink>[number] & { disabled: () => boolean } = {
  key: '__selection__',
  width: 40,
  fixed: 'left',
  align: 'center',
  disabled: () => linkQueryBlocked.value,
  title: () =>
    h(NCheckbox, {
      checked: allFilteredLinksSelected.value,
      indeterminate: someFilteredLinksSelected.value,
      disabled: linkQueryBlocked.value || filteredLinks.value.length === 0,
      'aria-label': '全选当前筛选连线',
      'onUpdate:checked': (checked: boolean) => toggleAllFilteredLinks(checked)
    }),
  render: (row) =>
    h(NCheckbox, {
      checked: selectedLinkIdSet.value.has(row.id),
      disabled: linkQueryBlocked.value,
      'aria-label': `选择连线 ${row.src_hostname} ↔ ${row.dst_hostname}`,
      'onUpdate:checked': (checked: boolean) => toggleLinkSelection(row.id, checked)
    })
}

watch(
  () => [filteredLinks.value.length, linkPagination.pageSize],
  () => {
    const maxPage = Math.max(1, Math.ceil(filteredLinks.value.length / linkPagination.pageSize))
    if (linkPagination.page > maxPage) linkPagination.page = maxPage
  }
)

watch(
  () => store.links,
  (list) => {
    const idSet = new Set(list.map((l) => l.id))
    selectedLinkIds.value = selectedLinkIds.value.filter((id) => idSet.has(id))
  }
)

function usageTagType(u: string): 'error' | 'warning' | 'success' | 'default' {
  if (u === 'peer-link') return 'error'
  if (u === 'dad') return 'warning'
  if (u === 'stack-link') return 'success'
  return 'default'
}

const baseLinkColumns: DataTableColumns<ProjectLink> = [
  {
    title: '#',
    key: 'seq',
    width: 44,
    align: 'center',
    render: (_row, index) => (linkPagination.page - 1) * linkPagination.pageSize + index + 1
  },
  {
    title: '源机房/机柜/U位',
    key: 'src_loc',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => linkSrcLocDisplay(row)
  },
  {
    title: '源设备',
    key: 'src_hostname',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(row.src_device_id, 'info')
        },
        row.src_hostname
      )
  },
  { title: '源接口', key: 'src_port_name', width: 112, className: 'mono' },
  {
    title: '源模块',
    key: 'src_optic_type',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) => row.src_optic_type || '-'
  },
  {
    title: '目机房/机柜/U位',
    key: 'dst_loc',
    width: 145,
    ellipsis: { tooltip: true },
    render: (row) => linkDstLocDisplay(row)
  },
  {
    title: '目的设备',
    key: 'dst_hostname',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(row.dst_device_id, 'info')
        },
        row.dst_hostname
      )
  },
  { title: '目的接口', key: 'dst_port_name', width: 112, className: 'mono' },
  {
    title: '目模块',
    key: 'dst_optic_type',
    width: 138,
    ellipsis: { tooltip: true },
    render: (row) => row.dst_optic_type || '-'
  },
  { title: '逻辑组', key: 'link_group', width: 105, ellipsis: { tooltip: true } },
  {
    title: '用途',
    key: 'link_usage',
    width: 96,
    align: 'center',
    render: (row) =>
      h(NTag, { type: usageTagType(row.link_usage), size: 'small', bordered: false }, { default: () => row.link_usage })
  },
  { title: '光纤/线缆类型', key: 'fiber_type', minWidth: 148, ellipsis: { tooltip: true } },
  {
    title: '链路标签',
    key: 'link_tags',
    width: 156,
    render: (row) => h(DeviceTagBadges, { tags: row.tags || [], useProjectColors: false })
  },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 96,
    align: 'center',
    render: (row) =>
      h('input', {
        class: ['inline-len-input', { empty: row.cable_length === null }],
        value: row.cable_length ?? '',
        placeholder: '手填米数',
        onChange: (e: Event) => quickSaveLength(row, e.target as HTMLInputElement)
      })
  },
  {
    title: '跨机柜',
    key: 'is_cross_cabinet',
    width: 68,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-cab': row.is_cross_cabinet === '是' } }, row.is_cross_cabinet)
  },
  {
    title: '跨机房',
    key: 'is_cross_room',
    width: 68,
    align: 'center',
    render: (row) => h('span', { class: { 'yes-room': row.is_cross_room === '是' } }, row.is_cross_room)
  },
  {
    title: '操作',
    key: 'actions',
    width: 104,
    align: 'center',
    fixed: 'right',
    render: (row) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(
          NButton,
          { text: true, type: 'primary', size: 'small', onClick: () => emit('edit-link', row) },
          { default: () => '编辑' }
        ),
        h(
          NButton,
          { text: true, type: 'error', size: 'small', onClick: () => softDeleteSingleLink(row.id) },
          { default: () => '删除' }
        )
      ])
  }
]
const linkContentWidths = computed(() => computeAdaptiveColumnWidths(baseLinkColumns, store.links))
const linkColumns = computed<DataTableColumns<ProjectLink>>(() => [
  linkSelectionColumn,
  ...linkHeaderFilter.enhanceColumns(
    applyTableColumnSettings(baseLinkColumns, columnSettings.links, linkContentWidths.value),
    columnSettings.links,
    linkQueryBlocked.value
  )
])
const linkTableScrollX = computed(() => sumTableColumnWidths(linkColumns.value))

async function quickSaveLength(row: ProjectLink, input: HTMLInputElement) {
  if (!store.currentProject) return
  const trimmed = input.value.trim()
  let lenVal: number | null = null
  if (trimmed !== '') {
    const n = Number(trimmed)
    if (!Number.isFinite(n) || n <= 0) {
      input.value = row.cable_length == null ? '' : String(row.cable_length)
      message.error('线缆长度须为大于 0 的数值')
      return
    }
    lenVal = n
  }
  try {
    await api.updateLink(store.currentProject.id, row.id, {
      src_device_id: row.src_device_id,
      src_interface_id: row.src_interface_id,
      dst_device_id: row.dst_device_id,
      dst_interface_id: row.dst_interface_id,
      part_category: row.part_category,
      src_optic_type: row.src_optic_type,
      dst_optic_type: row.dst_optic_type,
      fiber_type: row.fiber_type,
      cable_length: lenVal,
      link_group: row.link_group,
      link_usage: row.link_usage,
      remark: row.remark
    })
    await store.reloadProjectAll()
    message.success('线缆长度已更新并同步 BOM')
  } catch (e: any) {
    message.error(e.message)
  }
}

// L2-Single: direct soft delete without confirmation modal, backed by 6s undo notification
async function softDeleteSingleLink(linkID: string) {
  const context = store.captureProjectContext()
  if (!context) return
  const pid = context.projectId
  try {
    const res = await api.deleteLink(pid, linkID)
    if (!store.isProjectContextCurrent(context)) return
    await Promise.all([store.reloadProjectAll(pid), activeSubTab.value === 'ports' ? fetchProjectPorts() : Promise.resolve()])
    if (!store.isProjectContextCurrent(context)) return
    if (res.recycle_id) {
      const nRef = notification.info({
        title: '连线已软删除',
        content: `${res.summary || '物理连线'} 已移入回收站，两端端口已释放。`,
        duration: 6000,
        keepAliveOnHover: true,
        action: () =>
          h(
            NButton,
            {
              text: true,
              type: 'primary',
              size: 'small',
              onClick: async () => {
                nRef.destroy()
                if (!store.isProjectContextCurrent(context)) return
                try {
                  const restored = await api.restoreRecycleBinItem(pid, res.recycle_id)
                  if (!store.isProjectContextCurrent(context)) return
                  await Promise.all([
                    store.reloadProjectAll(pid),
                    activeSubTab.value === 'ports' ? fetchProjectPorts() : Promise.resolve()
                  ])
                  if (store.isProjectContextCurrent(context)) message.success(restored.message)
                } catch (err2: any) {
                  if (store.isProjectContextCurrent(context)) message.error(err2?.message || '撤销删除失败')
                }
              }
            },
            { default: () => '撤销删除' }
          )
      })
    } else {
      message.success('连线已删除，两端端口已释放')
    }
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '删除连线失败')
  }
}

function openLinkBatchAttrModal() {
  if (linkQueryBlocked.value || selectedLinkIds.value.length === 0) return
  linkBatchAttrIds.value = [...selectedLinkIds.value]
  linkBatchAttrVisible.value = true
}

function selectAllFilteredLinks() {
  if (!linkQueryBlocked.value) selectedLinkIds.value = filteredLinks.value.map((link) => link.id)
}

async function confirmBatchDeleteLinks() {
  const context = store.captureProjectContext()
  if (!context || linkQueryBlocked.value || selectedLinkIds.value.length === 0 || batchDeletingLinks.value) return
  const generation = linkFilterGeneration
  const request = ++batchDeleteLinkRequest
  const isCurrent = () => request === batchDeleteLinkRequest && generation === linkFilterGeneration && !linkQueryBlocked.value && store.isProjectContextCurrent(context)
  const pid = context.projectId
  const ids = [...selectedLinkIds.value]
  batchDeletingLinks.value = true
  let confirming = false
  const unlock = () => {
    if (request === batchDeleteLinkRequest) batchDeletingLinks.value = false
  }
  try {
    const prev = await api.previewBatchDeleteLinks(pid, ids)
    if (!isCurrent()) return
    if (prev.link_count === 0) {
      selectedLinkIds.value = []
      return
    }
    confirming = true
    batchDeleteLinkDialog = dialog.warning({
      title: '批量删除物理连线确认',
      content: `即将删除选中的 ${prev.link_count} 条物理连线，涉及 ${prev.affected_device_count} 台设备并释放 ${prev.freed_port_count} 个端口。删除后将作为同一批次存入回收站，支持一键整批恢复。`,
      positiveText: `确认删除 (${prev.link_count} 条)`,
      negativeText: '取消',
      maskClosable: false,
      closeOnEsc: false,
      closable: false,
      onNegativeClick: unlock,
      onClose: unlock,
      onMaskClick: unlock,
      onPositiveClick: async () => {
        if (!isCurrent()) { unlock(); return }
        try {
          const res = await api.batchDeleteLinks(pid, ids)
          if (!store.isProjectContextCurrent(context)) return
          selectedLinkIds.value = []
          await store.reloadProjectAll(pid)
          if (!store.isProjectContextCurrent(context)) return
          const nRef = notification.info({
            title: '连线批量删除完成',
            content: `${res.summary}，已暂存至回收站。`,
            duration: 6000,
            keepAliveOnHover: true,
            action: () =>
              h(
                NButton,
                {
                  text: true,
                  type: 'primary',
                  size: 'small',
                  onClick: async () => {
                    nRef.destroy()
                    if (!store.isProjectContextCurrent(context)) return
                    try {
                      const restored = await api.restoreRecycleBatch(pid, res.batch_id)
                      if (!store.isProjectContextCurrent(context)) return
                      await store.reloadProjectAll(pid)
                      if (store.isProjectContextCurrent(context)) message.success(restored.message)
                    } catch (err2: any) {
                      if (store.isProjectContextCurrent(context)) message.error(err2?.message || '撤销恢复失败')
                    }
                  }
                },
                { default: () => '立即撤销整批' }
              )
          })
        } catch (err: any) {
          if (store.isProjectContextCurrent(context)) message.error(err?.message || '批量删除连线失败')
        } finally {
          unlock()
        }
      }
    })
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '获取批量删除连线预览失败')
  } finally {
    if (!confirming) unlock()
  }
}

// ===================== Subview 2: Server-Side 15k Port Matrix =====================
const portKeywordInput = ref('')
const portRegexEnabled = ref(false)
const portKeywordField = ref<PortKeywordField>('all')
const portComposing = ref(false)
const portQueryStatus = ref<KeywordQueryStatus>('idle')
const portQueryError = ref('')
const appliedPortQuery = ref<ProjectInterfacesFilter | null>(null)
let portSearchTimer: ReturnType<typeof setTimeout> | null = null
let portController: AbortController | null = null
let portRequest = 0
let portResourceGeneration = 0
let portInFlightKey = ''
let resettingPortFilters = false
let committingPortKeyword = false
let portsDisposed = false
const portFilters = reactive<{
  keyword: string
  device_id: string | null
  room: string | null
  port_rate: string | null
  connector: string | null
  occupied: '' | 'free' | 'used' | null
  tags: string[]
  tagMode: TagFilterMode
  page: number
  page_size: number
}>({
  keyword: '',
  device_id: null,
  room: null,
  port_rate: null,
  connector: null,
  occupied: null,
  tags: [],
  tagMode: 'any',
  page: 1,
  page_size: 50
})

const portColFilters = ref<ColumnFilterMap>({})
const portSort = ref<TableSortState | null>(null)

interface PortColumnMeta {
  label: string
  sortKind: ColumnSortKind
  formatValue?: (value: string) => string
}
const portColumnMeta: Record<string, PortColumnMeta> = {
  hostname: { label: '设备主机名', sortKind: 'text' },
  loc: { label: '机房 / 机柜', sortKind: 'text' },
  slot_no: { label: '槽位', sortKind: 'number' },
  port_name: { label: '端口名称', sortKind: 'text' },
  port_rate: { label: '速率 / 切换', sortKind: 'rate' },
  connector: { label: '封装', sortKind: 'text' },
  port_role: { label: '端口角色', sortKind: 'text' },
  status: {
    label: '占用状态',
    sortKind: 'custom',
    formatValue: (v) => (v === 'used' ? '已占用' : v === 'free' ? '空闲' : v)
  },
  peer_summary: { label: '对端设备与端口', sortKind: 'text' },
  link_usage: { label: '用途', sortKind: 'text' }
}

const portFilterChips = computed(() => buildActiveFilterChips(portColumnMeta, portColFilters.value))
const portActiveSortLabel = computed(() => (portSort.value ? portColumnMeta[portSort.value.key]?.label || portSort.value.key : ''))

function portSelectedSummary(key: string): string {
  const values = portColFilters.value[key]
  if (!values || values.length === 0) return ''
  const meta = portColumnMeta[key]
  const labels = values.map((v) => formatFilterOptionValue(meta, v))
  const preview = labels.length <= 3 ? labels.join('、') : `${labels.slice(0, 3).join('、')} 等 ${labels.length} 项`
  return `已筛选 ${values.length} 项：${preview}`
}

function applyPortColumnFilter(key: string, values: string[]) {
  const next = { ...portColFilters.value }
  if (!values || values.length === 0) delete next[key]
  else next[key] = Array.from(new Set(values))
  portColFilters.value = next
}

function clearPortColumnFilter(key: string) {
  if (!(key in portColFilters.value)) return
  const next = { ...portColFilters.value }
  delete next[key]
  portColFilters.value = next
}

function clearAllPortColumnFilters() {
  if (!checkHasActiveColumnFilters(portColFilters.value)) return
  portColFilters.value = {}
}

function setPortSort(key: string, order: SortDirection | null) {
  portSort.value = order ? { key, order } : null
}

function togglePortSort(key: string) {
  const cur = portSort.value
  if (!cur || cur.key !== key) portSort.value = { key, order: 'asc' }
  else if (cur.order === 'asc') portSort.value = { key, order: 'desc' }
  else portSort.value = null
}

function clearPortSort() {
  portSort.value = null
}

async function loadPortColumnOptions(columnKey: string, search: string, signal: AbortSignal) {
  const pid = store.currentProject?.id
  if (!pid) return { items: [], totalDistinct: 0, truncated: false }
  const res = await api.listProjectInterfaceColumnValues(pid, columnKey, currentPortQuery(), search, signal)
  return {
    items: res.items || [],
    totalDistinct: res.total_distinct || 0,
    truncated: Boolean(res.truncated)
  }
}

const loadingPorts = ref(false)
const portPage = ref<ProjectInterfacesPage>({
  items: [],
  total: 0,
  free_count: 0,
  page: 1,
  page_size: 50,
  available_rates: [],
  available_connectors: []
})

const totalPortSummary = computed(() => {
  if (portPage.value.total > 0 && !hasPortFilters.value) return portPage.value.total
  return store.devices.reduce((sum, d) => sum + (d.total_ports || 0), 0)
})

const deviceSelectOptions = computed(() =>
  store.devices.map((d) => ({
    label: `${d.hostname} (${d.room || '未设机房'})`,
    value: d.id
  }))
)
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const portRateOptions = computed(() => portPage.value.available_rates.map((r) => ({ label: r, value: r })))
const portConnectorOptions = computed(() => portPage.value.available_connectors.map((c) => ({ label: c, value: c })))
const occupiedOptions = [
  { label: '仅空闲端口', value: 'free' },
  { label: '仅已占用端口', value: 'used' }
]

const hasPortFilters = computed(
  () =>
    Boolean(
      portRegexEnabled.value || portKeywordField.value !== 'all' || portKeywordInput.value.trim() ||
        portFilters.device_id ||
        portFilters.room ||
        portFilters.port_rate ||
        portFilters.connector ||
        portFilters.occupied ||
        portFilters.tags.length ||
        checkHasActiveColumnFilters(portColFilters.value) ||
        portSort.value !== null
    )
)

function currentPortQuery(): ProjectInterfacesFilter {
  const keyword = portRegexEnabled.value ? portKeywordInput.value : portKeywordInput.value.trim()
  const serializedCols = serializeColumnFilters(portColFilters.value)
  return {
    keyword: keyword || undefined,
    keyword_mode: portRegexEnabled.value ? 'regex' : undefined,
    keyword_field: portKeywordField.value !== 'all' ? portKeywordField.value : undefined,
    device_id: portFilters.device_id || undefined,
    room: portFilters.room || undefined,
    port_rate: portFilters.port_rate || undefined,
    connector: portFilters.connector || undefined,
    occupied: portFilters.occupied || undefined,
    tags: portFilters.tags.length ? [...portFilters.tags] : undefined,
    tag_mode: portFilters.tags.length ? portFilters.tagMode : undefined,
    ...(serializedCols ? { col_filters: serializedCols } : {}),
    ...(portSort.value ? { sort_by: portSort.value.key, sort_order: portSort.value.order } : {}),
    page: portFilters.page,
    page_size: portFilters.page_size
  }
}

const portQueryPending = computed(() => portQueryStatus.value === 'debouncing' || portQueryStatus.value === 'loading')
const portQueryBlocked = computed(() => portComposing.value || portQueryPending.value
  || portQueryStatus.value === 'invalid' || portQueryStatus.value === 'error'
  || !appliedPortQuery.value || store.loadingProject
  || JSON.stringify(currentPortQuery()) !== JSON.stringify(appliedPortQuery.value))

// Invalidating is synchronous: neither export nor an old response can use the debounce window.
function invalidatePortQuery() {
  ++portRequest
  if (portSearchTimer) clearTimeout(portSearchTimer)
  portSearchTimer = null
  portController?.abort()
  portController = null
  portInFlightKey = ''
  loadingPorts.value = false
  portQueryError.value = ''
  portQueryStatus.value = 'debouncing'
}

function queuePortQuery() {
  const request = portRequest
  void Promise.resolve().then(() => {
    if (request === portRequest && !portsDisposed && activeSubTab.value === 'ports' && !store.loadingProject) submitPortQuery()
  })
}

function resetPortFilters(reload = true) {
  invalidatePortQuery()
  resettingPortFilters = true
  portKeywordInput.value = ''
  portRegexEnabled.value = false
  portKeywordField.value = 'all'
  portComposing.value = false
  portFilters.keyword = ''
  portFilters.device_id = null
  portFilters.room = null
  portFilters.port_rate = null
  portFilters.connector = null
  portFilters.occupied = null
  portFilters.tags = []
  portFilters.tagMode = 'any'
  portColFilters.value = {}
  portSort.value = null
  portFilters.page = 1
  resettingPortFilters = false
  if (reload) queuePortQuery()
}

function schedulePortKeyword() {
  if (resettingPortFilters) return
  invalidatePortQuery()
  portFilters.page = 1
  if (portComposing.value || activeSubTab.value !== 'ports' || store.loadingProject) return
  const keyword = portRegexEnabled.value ? portKeywordInput.value : portKeywordInput.value.trim()
  if (keyword === '') submitPortQuery()
  else portSearchTimer = setTimeout(() => { portSearchTimer = null; submitPortQuery() }, 200)
}
watch(portKeywordInput, schedulePortKeyword, { flush: 'sync' })
watch([portRegexEnabled, portKeywordField], () => {
  if (resettingPortFilters) return
  invalidatePortQuery()
  portFilters.page = 1
  if (activeSubTab.value === 'ports' && !store.loadingProject) submitPortQuery()
}, { flush: 'sync' })

// Preserve the existing applied-keyword field for callers that set filters programmatically.
watch(() => portFilters.keyword, (keyword) => {
  if (committingPortKeyword || resettingPortFilters) return
  portKeywordInput.value = keyword
  if (activeSubTab.value === 'ports' && !store.loadingProject) submitPortQuery()
}, { flush: 'sync' })

watch(
  () => [
    portFilters.device_id,
    portFilters.room,
    portFilters.port_rate,
    portFilters.connector,
    portFilters.occupied,
    portFilters.tags.slice(),
    portFilters.tagMode,
    portColFilters.value,
    portSort.value
  ],
  () => {
    if (resettingPortFilters) return
    invalidatePortQuery()
    portFilters.page = 1
    queuePortQuery()
  },
  { deep: true, flush: 'sync' }
)

watch(activeSubTab, (tab, previous) => {
  if (tab !== 'ports' && previous !== 'ports') return
  invalidatePortQuery()
  appliedPortQuery.value = null
  if (tab === 'ports') queuePortQuery()
}, { flush: 'sync' })

watch(() => [store.devices, store.links, store.loadingProject], () => {
  ++portResourceGeneration
  invalidatePortQuery()
  if (!store.loadingProject) queuePortQuery()
}, { deep: true, flush: 'sync' })

onBeforeUnmount(() => {
  portsDisposed = true
  invalidatePortQuery()
})

function onPortCompositionStart() {
  portComposing.value = true
  invalidatePortQuery()
}
function onPortCompositionEnd() {
  portComposing.value = false
  schedulePortKeyword()
}
function onPortEnter(event?: KeyboardEvent) {
  if (portComposing.value || event?.isComposing || event?.keyCode === 229) return
  submitPortQuery()
}
function submitPortQuery() {
  if (portComposing.value || portsDisposed) return
  if (portSearchTimer) clearTimeout(portSearchTimer)
  portSearchTimer = null
  committingPortKeyword = true
  portFilters.keyword = portRegexEnabled.value ? portKeywordInput.value : portKeywordInput.value.trim()
  committingPortKeyword = false
  const query = currentPortQuery()
  if (!portQueryBlocked.value && JSON.stringify(query) === JSON.stringify(appliedPortQuery.value)) return
  void fetchProjectPorts()
}

async function fetchProjectPorts() {
  const context = store.captureProjectContext()
  if (!context || portsDisposed || portComposing.value || activeSubTab.value !== 'ports') return
  const query = currentPortQuery()
  const queryKey = JSON.stringify(query)
  const resourceGeneration = portResourceGeneration
  const key = JSON.stringify([context, resourceGeneration, query])
  if (portController && portInFlightKey === key) return
  invalidatePortQuery()
  const request = portRequest
  if (query.keyword_mode === 'regex' && new TextEncoder().encode(query.keyword || '').length > 512) {
    portQueryStatus.value = 'invalid'
    portQueryError.value = '正则表达式最多为 512 个 UTF-8 字节'
    return
  }
  const controller = new AbortController()
  portController = controller
  portInFlightKey = key
  loadingPorts.value = true
  portQueryStatus.value = 'loading'
  const isCurrent = () => !portsDisposed && request === portRequest && !controller.signal.aborted
    && activeSubTab.value === 'ports' && resourceGeneration === portResourceGeneration
    && store.isProjectContextCurrent(context) && queryKey === JSON.stringify(currentPortQuery())
  try {
    const result = await api.listProjectInterfaces(context.projectId, query, controller.signal)
    if (!isCurrent()) return
    portPage.value = result
    appliedPortQuery.value = query
    portQueryStatus.value = query.keyword ? 'ready' : 'idle'
    portQueryError.value = ''
  } catch (failure) {
    if (!isCurrent()) return
    const detail = keywordQueryError(failure)
    portQueryStatus.value = detail.invalid ? 'invalid' : 'error'
    portQueryError.value = detail.message
  } finally {
    if (request === portRequest) {
      loadingPorts.value = false
      portController = null
      portInFlightKey = ''
    }
  }
}

function onPortPageChange(page: number) {
  if (portQueryBlocked.value) return
  portFilters.page = page
  void fetchProjectPorts()
}

function onPortPageSizeChange(pageSize: number) {
  if (portQueryBlocked.value) return
  portFilters.page_size = pageSize
  portFilters.page = 1
  void fetchProjectPorts()
}

async function handlePortRowSwitchRate(row: ProjectInterfaceRow, rate: string) {
  const pid = store.currentProject?.id
  if (!pid || rate === row.port_rate) return
  const runSwitch = async (confirmLinked: boolean) => {
    const res = await api.switchInterfaceRate(pid, row.id, rate, confirmLinked)
    await Promise.all([fetchProjectPorts(), store.reloadProjectAll()])
    message.success(`${row.hostname} ${row.port_name} 已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (e?.status === 409 && e?.data?.requires_confirm) {
      dialog.warning({
        title: '已连线端口速率切换保护',
        content: e.message,
        positiveText: '确认切换并复核链路',
        negativeText: '取消',
        onPositiveClick: async () => {
          try {
            await runSwitch(true)
          } catch (err2: any) {
            message.error(err2.message)
          }
        }
      })
      return
    }
    message.error(e?.message || '切换端口速率失败')
  }
}

const basePortColumns: DataTableColumns<ProjectInterfaceRow> = [
  {
    title: '设备主机名',
    key: 'hostname',
    width: 155,
    ellipsis: { tooltip: true },
    render: (row) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => store.openPortPanel(row.device_id)
        },
        row.hostname
      )
  },
  {
    title: '机房 / 机柜',
    key: 'loc',
    width: 135,
    ellipsis: { tooltip: true },
    render: (row) => `${row.room || '-'} / ${row.cabinet || '-'}`
  },
  {
    title: '槽位',
    key: 'slot_no',
    width: 68,
    align: 'center',
    render: (row) => row.slot_no || '-'
  },
  { title: '端口名称', key: 'port_name', width: 130, className: 'mono' },
  {
    title: '速率 / 切换',
    key: 'port_rate',
    width: 120,
    align: 'center',
    render: (row) => {
      const multi = row.supported_rates && row.supported_rates.length > 1
      if (!multi) return h(NTag, { size: 'tiny', bordered: false }, { default: () => row.port_rate || '-' })
      return h(
        NDropdown,
        {
          trigger: 'click',
          options: row.supported_rates.map((r) => ({ label: `${r}${r === row.port_rate ? ' (当前)' : ''}`, key: r })),
          onSelect: (r: string) => void handlePortRowSwitchRate(row, r)
        },
        {
          default: () =>
            h(
              NButton,
              { size: 'tiny', secondary: true, type: 'info' },
              { default: () => `${row.port_rate} ▾` }
            )
        }
      )
    }
  },
  { title: '封装', key: 'connector', width: 88, align: 'center' },
  {
    title: '端口角色',
    key: 'port_role',
    width: 88,
    align: 'center',
    render: (row) => row.port_role || '-'
  },
  {
    title: '占用状态',
    key: 'status',
    width: 92,
    align: 'center',
    render: (row) =>
      row.occupied_link_id
        ? h(NTag, { type: 'info', size: 'tiny', bordered: false }, { default: () => '已占用' })
        : h(NTag, { type: 'success', size: 'tiny', bordered: false }, { default: () => '空闲' })
  },
  {
    title: '对端设备与端口',
    key: 'peer_summary',
    minWidth: 220,
    ellipsis: { tooltip: true },
    render: (row) => {
      if (!row.peer_summary) return '-'
      if (row.peer_device_id) {
        return h(
          'button',
          {
            class: 'host-link mono',
            onClick: () => void store.openInspector(row.peer_device_id, 'info')
          },
          row.peer_summary
        )
      }
      return row.peer_summary
    }
  },
  {
    title: '用途',
    key: 'link_usage',
    width: 92,
    align: 'center',
    render: (row) =>
      row.link_usage
        ? h(NTag, { type: usageTagType(row.link_usage), size: 'tiny', bordered: false }, { default: () => row.link_usage })
        : '-'
  },
  {
    title: '操作',
    key: 'actions',
    width: 108,
    align: 'center',
    fixed: 'right',
    render: (row) =>
      row.occupied_link_id
        ? h(
            NButton,
            {
              text: true,
              type: 'error',
              size: 'small',
              onClick: () => softDeleteSingleLink(row.occupied_link_id!)
            },
            { default: () => '断开连线' }
          )
        : h(
            NButton,
            {
              text: true,
              type: 'primary',
              size: 'small',
              onClick: () => emit('create-link-from-port', { deviceId: row.device_id, interfaceId: row.id })
            },
            { default: () => '发起连线' }
          )
  }
]
const portContentWidths = computed(() => computeAdaptiveColumnWidths(basePortColumns, portPage.value.items))
const portColumns = computed<DataTableColumns<ProjectInterfaceRow>>(() =>
  applyTableColumnSettings(basePortColumns, columnSettings.ports, portContentWidths.value).map((col) => {
    const raw = col as Record<string, any>
    const key = raw.key === undefined || raw.key === null ? '' : String(raw.key)
    const meta = key ? portColumnMeta[key] : undefined
    if (!meta) return col
    const selected = portColFilters.value[key] || []
    const order = portSort.value?.key === key ? portSort.value.order : null
    return enhanceColumnWithHeader(col, columnSettings.ports.widths[key], {
      columnKey: key,
      title: typeof raw.title === 'string' ? raw.title : meta.label,
      sortKind: meta.sortKind,
      sortable: true,
      filterable: true,
      sortOrder: order,
      selectedValues: selected,
      selectedSummary: portSelectedSummary(key),
      loadOptions: (search: string, signal: AbortSignal) => loadPortColumnOptions(key, search, signal),
      disabled: portQueryBlocked.value,
      onApplyFilter: (vals: string[]) => applyPortColumnFilter(key, vals),
      onClearFilter: () => clearPortColumnFilter(key),
      onToggleSort: () => togglePortSort(key),
      onSetSort: (nextOrder: SortDirection | null) => setPortSort(key, nextOrder)
    })
  })
)
const portTableScrollX = computed(() => sumTableColumnWidths(portColumns.value))

// ===================== Subview 3: OOB Management Matrix =====================
interface OOBRow {
  device: ProjectDevice
  mgmtCount: number
  peersSummary: string
}
const oobKeyword = ref('')
const oobRegexEnabled = ref(false)
const oobKeywordField = ref<OOBKeywordField>('all')
const oobTags = ref<string[]>([])
const oobTagMode = ref<TagFilterMode>('any')
const oobOnlyMissing = ref(false)
const oobOnlyMissingIP = ref(false)
const oobPagination = reactive({ page: 1, pageSize: 50 })
const {
  matchedIds: oobMatchedIds,
  appliedQuery: oobAppliedQuery,
  status: oobQueryStatus,
  error: oobQueryError,
  blocked: oobQueryBlocked,
  pending: oobQueryPending,
  submit: submitOOBQuery,
  reset: resetOOBQuery,
  onCompositionStart: onOOBCompositionStart,
  onCompositionEnd: onOOBCompositionEnd,
  onEnter: onOOBEnter
} = useRegexMatches({
  scope: 'oob',
  keyword: oobKeyword,
  enabled: oobRegexEnabled,
  keywordField: oobKeywordField,
  active: () => activeSubTab.value === 'oob' && !store.loadingProject,
  projectId: () => store.currentProject?.id,
  projectEpoch: () => store.projectEpoch,
  resources: () => [store.devices, store.links, store.loadingProject],
  onInvalidate: () => { oobPagination.page = 1 },
  onCommit: () => { oobPagination.page = 1 }
})
const hasOOBFilters = computed(() =>
  Boolean(
    oobRegexEnabled.value ||
      oobKeywordField.value !== 'all' ||
      oobKeyword.value.trim() ||
      oobOnlyMissing.value ||
      oobOnlyMissingIP.value ||
      oobTags.value.length ||
      oobHeaderFilter.hasColumnFilters.value ||
      oobHeaderFilter.hasSort.value
  )
)
function resetOOBFilters() {
  resetOOBQuery()
  oobOnlyMissing.value = false
  oobOnlyMissingIP.value = false
  oobTags.value = []
  oobTagMode.value = 'any'
  oobHeaderFilter.resetAll()
  oobPagination.page = 1
}

function oobCoveredDisplay(r: OOBRow): string {
  return r.mgmtCount > 0 ? `已覆盖 (${r.mgmtCount})` : '未接入带外'
}

function parseOOBCoveredCount(label: string): number {
  if (label === '未接入带外') return 0
  const m = label.match(/\((\d+)\)/)
  return m ? Number(m[1]) : 1
}

const oobColumnSpecs: Record<string, ColumnFilterSpec<OOBRow>> = {
  hostname: {
    key: 'hostname',
    label: '设备名称',
    sortKind: 'text',
    getFilterValues: (r) => [r.device.hostname]
  },
  loc: {
    key: 'loc',
    label: '机房 / 机柜',
    sortKind: 'text',
    getFilterValues: (r) => [`${r.device.room || '-'} / ${r.device.cabinet || '-'}`]
  },
  tier: {
    key: 'tier',
    label: '网络层级',
    sortKind: 'text',
    getFilterValues: (r) => [r.device.tier]
  },
  mgmt_ip: {
    key: 'mgmt_ip',
    label: '管理 IP',
    sortKind: 'ip',
    getFilterValues: (r) => [r.device.mgmt_ip]
  },
  covered: {
    key: 'covered',
    label: '带外覆盖状态',
    sortKind: 'custom',
    getFilterValues: (r) => [oobCoveredDisplay(r)],
    compare: (a, b) => a.mgmtCount - b.mgmtCount,
    compareOptionValues: (a, b) => parseOOBCoveredCount(a) - parseOOBCoveredCount(b)
  },
  peersSummary: {
    key: 'peersSummary',
    label: '带外接入对端详情',
    sortKind: 'text',
    getFilterValues: (r) => [r.peersSummary]
  }
}

const oobRows = computed<OOBRow[]>(() => {
  const peerMap = new Map<string, string[]>()
  for (const l of store.links) {
    if (l.link_usage !== 'mgmt' && l.link_usage !== 'console') continue
    const sList = peerMap.get(l.src_device_id) || []
    sList.push(`[${l.link_usage}] ${l.src_port_name}→${l.dst_hostname}:${l.dst_port_name}`)
    peerMap.set(l.src_device_id, sList)

    const dList = peerMap.get(l.dst_device_id) || []
    dList.push(`[${l.link_usage}] ${l.dst_port_name}→${l.src_hostname}:${l.src_port_name}`)
    peerMap.set(l.dst_device_id, dList)
  }
  return store.devices.map((d) => {
    const peers = peerMap.get(d.id) || []
    return {
      device: d,
      mgmtCount: peers.length,
      peersSummary: peers.join('；')
    }
  })
})

const oobCoveredCount = computed(() => oobRows.value.filter((r) => r.mgmtCount > 0).length)
const baseFilteredOOBRows = computed(() => {
  const query = oobAppliedQuery.value
  return oobRows.value.filter((r) => {
    if (oobOnlyMissing.value && r.mgmtCount > 0) return false
    if (oobOnlyMissingIP.value && r.device.mgmt_ip.trim() !== '') return false
    if (!matchesDeviceTags(r.device.tags, oobTags.value, oobTagMode.value)) return false
    if (query.keywordMode === 'regex' && query.keyword !== '') return oobMatchedIds.value?.has(r.device.id) ?? false
    return matchesKeywordText('oob', r.device, query.keyword, query.keywordField)
  })
})

const oobHeaderFilter = useTableHeaderFilter<OOBRow>(baseFilteredOOBRows, oobColumnSpecs, {
  onFilterChange: () => { oobPagination.page = 1 },
  onSortChange: () => { oobPagination.page = 1 }
})

const filteredOOBRows = oobHeaderFilter.sortedRows

const pagedOOBRows = computed(() => {
  const start = (oobPagination.page - 1) * oobPagination.pageSize
  return filteredOOBRows.value.slice(start, start + oobPagination.pageSize)
})

watch(() => [filteredOOBRows.value.length, oobPagination.pageSize], () => {
  const maxPage = Math.max(1, Math.ceil(filteredOOBRows.value.length / oobPagination.pageSize))
  if (oobPagination.page > maxPage) oobPagination.page = maxPage
})

watch([() => store.currentProject?.id, () => store.projectEpoch], () => {
  ++batchDeleteLinkRequest
  batchDeleteLinkDialog?.destroy()
  batchDeleteLinkDialog = null
  batchDeletingLinks.value = false
  resetPortFilters(false)
  appliedPortQuery.value = null
  linkFilters.tags = []
  linkFilters.tagMode = 'any'
  linkFilters.tagScope = 'either'
  linkFilters.linkTags = []
  linkFilters.linkTagMode = 'any'
  linkFilters.usage = null
  linkFilters.spaceType = null
  linkFilters.onlyMissingLength = false
  linkFilters.onlyMediaWarning = false
  linkBatchAttrVisible.value = false
  linkBatchAttrIds.value = []
  linkHeaderFilter.resetAll()
  selectedLinkIds.value = []
  oobTags.value = []
  oobTagMode.value = 'any'
  oobHeaderFilter.resetAll()
  loadingPorts.value = false
  portPage.value = {
    items: [],
    total: 0,
    free_count: 0,
    page: 1,
    page_size: portFilters.page_size,
    available_rates: [],
    available_connectors: []
  }
  queuePortQuery()
}, { flush: 'sync' })

const baseOobColumns: DataTableColumns<OOBRow> = [
  {
    title: '设备名称',
    key: 'hostname',
    minWidth: 155,
    render: (r) =>
      h(
        'button',
        {
          class: 'host-link mono',
          onClick: () => void store.openInspector(r.device.id, 'info')
        },
        r.device.hostname
      )
  },
  {
    title: '机房 / 机柜',
    key: 'loc',
    width: 145,
    render: (r) => `${r.device.room || '-'} / ${r.device.cabinet || '-'}`
  },
  { title: '网络层级', key: 'tier', width: 95, align: 'center', render: (r) => r.device.tier || '-' },
  { title: '管理 IP', key: 'mgmt_ip', width: 138, className: 'mono', render: (r) => r.device.mgmt_ip || '-' },
  {
    title: '带外覆盖状态',
    key: 'covered',
    width: 115,
    align: 'center',
    render: (r) =>
      r.mgmtCount > 0
        ? h(NTag, { type: 'success', size: 'small', bordered: false }, { default: () => `已覆盖 (${r.mgmtCount})` })
        : h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => '未接入带外' })
  },
  { title: '带外接入对端详情', key: 'peersSummary', minWidth: 240, ellipsis: { tooltip: true }, render: (r) => r.peersSummary || '-' },
  {
    title: '快捷操作',
    key: 'action',
    width: 115,
    align: 'center',
    render: (r) =>
      h(
        NButton,
        { text: true, type: 'primary', size: 'small', onClick: () => emit('create-mgmt-link', r.device.id) },
        { default: () => '建管理连线' }
      )
  }
]
const oobContentWidths = computed(() => computeAdaptiveColumnWidths(baseOobColumns, oobRows.value))
const oobColumns = computed<DataTableColumns<OOBRow>>(() =>
  oobHeaderFilter.enhanceColumns(
    applyTableColumnSettings(baseOobColumns, columnSettings.oob, oobContentWidths.value),
    columnSettings.oob,
    oobQueryBlocked.value
  )
)
const oobTableScrollX = computed(() => sumTableColumnWidths(oobColumns.value))

const activeHeaderFilterChips = computed(() => {
  if (activeSubTab.value === 'links') return linkHeaderFilter.activeFilterChips.value
  if (activeSubTab.value === 'ports') return portFilterChips.value
  if (activeSubTab.value === 'oob') return oobHeaderFilter.activeFilterChips.value
  return []
})
const activeHeaderSortLabel = computed(() => {
  if (activeSubTab.value === 'links') return linkHeaderFilter.activeSortLabel.value
  if (activeSubTab.value === 'ports') return portActiveSortLabel.value
  if (activeSubTab.value === 'oob') return oobHeaderFilter.activeSortLabel.value
  return ''
})
const activeHeaderSortOrder = computed(() => {
  if (activeSubTab.value === 'links') return linkHeaderFilter.sortState.value?.order ?? null
  if (activeSubTab.value === 'ports') return portSort.value?.order ?? null
  if (activeSubTab.value === 'oob') return oobHeaderFilter.sortState.value?.order ?? null
  return null
})
function clearActiveColumnFilter(key: string) {
  if (activeSubTab.value === 'links') linkHeaderFilter.clearColumnFilter(key)
  else if (activeSubTab.value === 'ports') clearPortColumnFilter(key)
  else if (activeSubTab.value === 'oob') oobHeaderFilter.clearColumnFilter(key)
}
function clearActiveColumnSort() {
  if (activeSubTab.value === 'links') linkHeaderFilter.clearSort()
  else if (activeSubTab.value === 'ports') clearPortSort()
  else if (activeSubTab.value === 'oob') oobHeaderFilter.clearSort()
}
function clearAllActiveColumnFilters() {
  if (activeSubTab.value === 'links') linkHeaderFilter.clearAllColumnFilters()
  else if (activeSubTab.value === 'ports') clearAllPortColumnFilters()
  else if (activeSubTab.value === 'oob') oobHeaderFilter.clearAllColumnFilters()
}
const columnDefinitions = computed(() => {
  if (activeColumnTable.value === 'ports') return tableColumnDefinitions(basePortColumns)
  if (activeColumnTable.value === 'oob') return tableColumnDefinitions(baseOobColumns)
  return tableColumnDefinitions(baseLinkColumns)
})

const currentQueryBlocked = computed(() => activeSubTab.value === 'links' ? linkQueryBlocked.value
  : activeSubTab.value === 'ports' ? portQueryBlocked.value : oobQueryBlocked.value)
const currentQueryError = computed(() => activeSubTab.value === 'links' ? linkQueryError.value
  : activeSubTab.value === 'ports' ? portQueryError.value : oobQueryError.value)
const currentQueryPending = computed(() => activeSubTab.value === 'links' ? linkQueryPending.value
  : activeSubTab.value === 'ports' ? portQueryPending.value : oobQueryPending.value)
const currentQueryNotice = computed(() => {
  if (currentQueryPending.value) return '筛选中，当前结果尚未更新'
  if (currentQueryError.value) return currentQueryError.value + '；本次筛选未生效，当前结果尚未更新'
  return ''
})
function retryCurrentQuery() {
  if (activeSubTab.value === 'links') submitLinkQuery()
  else if (activeSubTab.value === 'ports') submitPortQuery()
  else submitOOBQuery()
}
function appendKeywordFilter(filter: TableExportQuery, query: AppliedKeywordQuery) {
  const keyword = query.keywordMode === 'regex' ? query.keyword : query.keyword.trim()
  if (keyword !== '') filter.keyword = keyword
  if (query.keywordMode === 'regex') filter.keyword_mode = 'regex'
  if (query.keywordField !== 'all') filter.keyword_field = query.keywordField
}

// ===================== Export & Intent Consumption =====================
async function exportCurrentTabXLSX() {
  const projectId = store.currentProject?.id
  const tab = activeSubTab.value
  if (!projectId || exportingTab.value || currentQueryBlocked.value) return
  exportingTab.value = true
  try {
    const flt: TableExportQuery = {}
    if (tab === 'links') {
      appendKeywordFilter(flt, linkAppliedQuery.value)
      if (linkFilters.usage) flt.usage = linkFilters.usage
      if (linkFilters.spaceType) flt.space_type = linkFilters.spaceType
      if (linkFilters.onlyMissingLength) flt.only_missing_length = true
      if (linkFilters.onlyMediaWarning) flt.only_media_warning = true
      if (linkFilters.tags.length) {
        flt.tags = [...linkFilters.tags]
        flt.tag_mode = linkFilters.tagMode
        flt.link_tag_scope = linkFilters.tagScope
      }
      if (linkHeaderFilter.serializedColumnFilters.value) flt.col_filters = linkHeaderFilter.serializedColumnFilters.value
      if (linkHeaderFilter.sortState.value) {
        flt.sort_by = linkHeaderFilter.sortState.value.key
        flt.sort_order = linkHeaderFilter.sortState.value.order
      }
    } else if (tab === 'ports') {
      const query = appliedPortQuery.value!
      appendKeywordFilter(flt, { keyword: query.keyword || '', keywordMode: query.keyword_mode || 'text', keywordField: query.keyword_field || 'all' })
      if (query.device_id) flt.device_id = query.device_id
      if (query.room) flt.room = query.room
      if (query.port_rate) flt.port_rate = query.port_rate
      if (query.connector) flt.connector = query.connector
      if (query.occupied) flt.occupied = query.occupied
      if (query.tags?.length) {
        flt.tags = [...query.tags]
        flt.tag_mode = query.tag_mode
      }
      if (query.col_filters) flt.col_filters = query.col_filters
      if (query.sort_by) {
        flt.sort_by = query.sort_by
        flt.sort_order = query.sort_order
      }
    } else if (tab === 'oob') {
      if (oobOnlyMissing.value) flt.oob_only_missing = true
      if (oobOnlyMissingIP.value) flt.oob_only_missing_ip = true
      if (oobTags.value.length) {
        flt.tags = [...oobTags.value]
        flt.tag_mode = oobTagMode.value
      }
      appendKeywordFilter(flt, oobAppliedQuery.value)
      if (oobHeaderFilter.serializedColumnFilters.value) flt.col_filters = oobHeaderFilter.serializedColumnFilters.value
      if (oobHeaderFilter.sortState.value) {
        flt.sort_by = oobHeaderFilter.sortState.value.key
        flt.sort_order = oobHeaderFilter.sortState.value.order
      }
    }
    await api.exportTableXLSX(projectId, tab, flt)
    message.success('当前台账页签已导出为 .xlsx 文件')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    exportingTab.value = false
  }
}

function applyIntentNow() {
  if (store.activeView !== 'links' || !store.pendingIntent) return
  const intent = store.consumeViewIntent()
  if (!intent) return

  if (intent.linkSubTab) {
    activeSubTab.value = intent.linkSubTab
  }
  if (intent.onlyMissingLength) {
    activeSubTab.value = 'links'
    linkFilters.onlyMissingLength = true
  }
  if (intent.onlyMediaWarning) {
    activeSubTab.value = 'links'
    linkFilters.onlyMediaWarning = true
  }
  if (intent.deviceFilterId) {
    if (activeSubTab.value === 'ports') {
      portFilters.device_id = intent.deviceFilterId
      portFilters.page = 1
      void fetchProjectPorts()
    } else if (activeSubTab.value === 'oob') {
      const dev = store.devices.find((d) => d.id === intent.deviceFilterId)
      if (dev) {
        oobRegexEnabled.value = false
        oobKeywordField.value = 'hostname'
        oobKeyword.value = dev.hostname
      }
    }
  }
  if (intent.focusDeviceId) {
    const dev = store.devices.find((d) => d.id === intent.focusDeviceId)
    if (dev) {
      if (activeSubTab.value === 'oob') {
        oobRegexEnabled.value = false
        oobKeywordField.value = 'hostname'
        oobKeyword.value = dev.hostname
      } else if (activeSubTab.value === 'ports') {
        portFilters.device_id = dev.id
        portFilters.page = 1
        void fetchProjectPorts()
      } else {
        linkRegexEnabled.value = false
        linkKeywordField.value = 'all'
        linkFilters.keyword = dev.hostname
      }
    }
  }
  if (intent.openEditLinkId) {
    const lnk = store.links.find((l) => l.id === intent.openEditLinkId)
    if (lnk) emit('edit-link', lnk)
  }
  if (intent.openBatchLinkModal) {
    emit('create-link')
  }
}

watch(
  () => [store.activeView, store.pendingIntent] as const,
  () => applyIntentNow(),
  { immediate: true }
)

onMounted(() => {
  applyIntentNow()
})
</script>

<style scoped>
.lm-shell {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #ffffff;
  overflow: hidden;
}
.lm-row1 {
  min-height: 44px;
  padding: 6px 12px;
  flex-wrap: wrap;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.subview-pills {
  display: flex;
  align-items: center;
  gap: 6px;
}
.sub-pill {
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #334155;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  transition: all 0.14s;
}
.sub-pill:hover {
  border-color: #cbd5e1;
  background: #f1f5f9;
}
.sub-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.sub-count {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
  color: #475569;
}
.sub-pill.active .sub-count {
  background: #dbeafe;
  color: #1d4ed8;
}
.sub-warn {
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 999px;
  background: #fef3c7;
  color: #b45309;
  font-weight: 600;
}
.row1-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.lm-row2 {
  min-height: 40px;
  padding: 6px 12px;
  flex-wrap: wrap;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.lm-row2.batch-active {
  background: #eff6ff;
  border-bottom-color: #bfdbfe;
}
.filter-controls,
.batch-left,
.batch-right {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.filter-controls {
  flex-wrap: wrap;
  flex: 1;
}
.keyword-filter {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: 1 1 280px;
  max-width: 520px;
  min-width: 0;
}
.keyword-input { flex: 1; min-width: 0; }
.query-notice {
  padding: 4px 12px;
  color: #64748b;
  font-size: 12px;
  background: #f8fafc;
}
.query-notice.query-error {
  color: #b91c1c;
  background: #fef2f2;
}
.batch-count {
  color: #1d4ed8;
  font-size: 12.5px;
}
.row2-stat {
  font-size: 12px;
  color: #64748b;
  flex-shrink: 0;
}
.lm-table-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.lm-table {
  height: 100%;
}
.lm-table :deep(.n-data-table-thead .n-data-table-th) {
  height: 36px;
  padding: 6px 8px;
  font-size: 12px;
  background: #f8fafc;
}
.lm-table :deep(.n-data-table-tbody .n-data-table-td) {
  height: 36px;
  padding: 5px 8px;
  font-size: 12px;
}
.lm-footer {
  height: 32px;
  min-height: 32px;
  padding: 0 12px;
  background: #f8fafc;
  border-top: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.footer-info {
  font-size: 11.5px;
  color: #64748b;
}
:deep(.host-link) {
  background: transparent;
  border: none;
  padding: 0;
  color: #2563eb;
  font-weight: 600;
  font-size: 12px;
  cursor: pointer;
  text-align: left;
}
:deep(.host-link:hover) {
  text-decoration: underline;
}
:deep(.inline-len-input) {
  width: 72px;
  height: 24px;
  border: 1px solid #cbd5e1;
  border-radius: 4px;
  padding: 0 6px;
  font-size: 12px;
  text-align: center;
  background: #ffffff;
}
:deep(.inline-len-input.empty) {
  border-color: #f59e0b;
  background: #fffbeb;
}
:deep(.yes-cab) {
  color: #0284c7;
  font-weight: 600;
}
:deep(.yes-room) {
  color: #d97706;
  font-weight: 700;
}
</style>
