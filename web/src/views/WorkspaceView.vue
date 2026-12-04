<template>
  <div class="workspace-shell">
    <!-- Top Studio Action Bar -->
    <header class="ws-topbar">
      <div class="ws-left">
        <n-tooltip trigger="hover">
          <template #trigger>
            <n-button size="small" quaternary class="top-ghost-btn" @click="store.closeCurrentProject()">
              <template #icon><ArrowLeft :size="15" /></template>
              项目列表
            </n-button>
          </template>
          返回工程项目中心
        </n-tooltip>

        <div class="top-divider"></div>

        <div class="proj-switcher">
          <FolderKanban :size="15" class="proj-icon" />
          <n-select
            :value="store.currentProject?.id"
            :options="projectOptions"
            filterable
            size="small"
            class="proj-select"
            @update:value="(pid: string) => store.openProject(pid)"
          />
        </div>

        <n-button size="small" quaternary class="top-ghost-btn" @click="openProjectSettingsModal(false)">
          <template #icon><SlidersHorizontal :size="14" /></template>
          项目设置 ({{ store.uniqueRegions.length }}区/{{ store.uniqueRooms.length }}房)
        </n-button>

        <n-button size="small" quaternary class="top-ghost-btn accent" @click="$emit('open-device-center')">
          <template #icon><Cpu :size="14" /></template>
          全局设备中心
        </n-button>
      </div>

      <div class="ws-right-group">
        <n-dropdown trigger="click" :options="excelMenuOptions" @select="handleExcelCommand">
          <n-button size="small" quaternary class="top-ghost-btn">
            <template #icon><FileUp :size="14" /></template>
            Excel 导入
            <ChevronDown :size="13" style="margin-left: 4px; opacity: 0.7" />
          </n-button>
        </n-dropdown>
        <input ref="excelInputRef" type="file" accept=".xlsx" style="display: none" @change="onExcelFileChosen" />

        <n-button size="small" quaternary class="top-ghost-btn accent" @click="topoRestoreVisible = true">
          <template #icon><Network :size="14" /></template>
          连线表还原拓扑
        </n-button>

        <n-button size="small" quaternary class="top-ghost-btn" @click="openBatchLength([])">
          <template #icon><Ruler :size="14" /></template>
          批量改连线
        </n-button>

        <n-badge :value="store.uConflictCount" :show="store.uConflictCount > 0" type="error" :offset="[-4, 2]">
          <n-button size="small" quaternary class="top-ghost-btn" @click="rackDrawerVisible = true">
            <template #icon><Server :size="14" /></template>
            机柜立面图 ({{ store.racks.length }})
          </n-button>
        </n-badge>

        <n-badge
          :value="store.healthErrorCount > 0 ? store.healthErrorCount : store.healthWarningCount"
          :show="store.healthErrorCount > 0 || store.healthWarningCount > 0"
          :type="store.healthErrorCount > 0 ? 'error' : 'warning'"
          :offset="[-4, 2]"
        >
          <n-button size="small" quaternary class="top-ghost-btn" @click="healthDrawerVisible = true">
            <template #icon><ShieldCheck :size="14" /></template>
            交付自检
          </n-button>
        </n-badge>

        <n-button size="small" quaternary class="top-ghost-btn" @click="backupModalVisible = true">
          <template #icon><Archive :size="14" /></template>
          备份/回收站
        </n-button>

        <div class="top-divider"></div>

        <n-button size="small" type="success" @click="exportCenterVisible = true">
          <template #icon><FileSpreadsheet :size="14" /></template>
          交付与导出中心
        </n-button>

        <n-dropdown trigger="click" :options="exportGraphicOptions" @select="handleExportGraphic">
          <n-button size="small" type="primary">
            <template #icon><ImageDown :size="14" /></template>
            导出拓扑图
            <ChevronDown :size="13" style="margin-left: 4px" />
          </n-button>
        </n-dropdown>

        <div class="top-divider"></div>

        <n-tooltip trigger="hover">
          <template #trigger>
            <n-button size="small" quaternary circle class="top-exit-btn" @click="handleShutdown">
              <template #icon><Power :size="15" /></template>
            </n-button>
          </template>
          安全退出本地服务
        </n-tooltip>
      </div>
    </header>

    <!-- Main 3-Column Body -->
    <div class="ws-body">
      <!-- Left Palette -->
      <aside class="left-palette">
        <div class="palette-tabs-bar">
          <button
            class="seg-tab"
            :class="{ active: leftTab === 'fixed' }"
            @click="leftTab = 'fixed'"
          >
            设备机型库
          </button>
          <button
            class="seg-tab"
            :class="{ active: leftTab === 'chassis' }"
            @click="leftTab = 'chassis'"
          >
            待入图 / 框式 ({{ pendingCanvasAndChassisDevices.length }})
          </button>
        </div>

        <!-- Tab 1: Fixed / Generic Templates -->
        <div v-if="leftTab === 'fixed'" class="palette-inner">
          <n-input
            v-model:value="paletteSearch"
            size="small"
            clearable
            placeholder="搜索型号、厂商..."
          >
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>

          <div class="cat-filter-row">
            <button
              v-for="cat in paletteCategories"
              :key="cat.value"
              class="cat-pill"
              :class="{ active: paletteCategory === cat.value }"
              @click="paletteCategory = cat.value"
            >
              {{ cat.label }}
            </button>
          </div>

          <div class="tpl-list">
            <div
              v-for="tpl in filteredPaletteTemplates"
              :key="tpl.id"
              class="tpl-card"
              :class="`cat-border-${tpl.category.toLowerCase()}`"
              draggable="true"
              title="拖拽至画布或双击快速添加"
              @dragstart="(e) => onDragStartTemplate(e, tpl)"
              @dblclick="openAddDeviceDialog(tpl, 0, 0, true, true)"
            >
              <div class="tpl-row1">
                <span class="cat-chip" :class="tpl.category.toLowerCase()">{{ tpl.category }}</span>
                <div class="tpl-right-meta">
                  <span class="u-chip tabular-nums">{{ tpl.u_height }}U · {{ tpl.total_ports }}口</span>
                  <button
                    class="tpl-quick-add"
                    title="快速添加到画布"
                    @click.stop="openAddDeviceDialog(tpl, 0, 0, true, true)"
                  >
                    <Plus :size="13" />
                  </button>
                </div>
              </div>
              <div class="tpl-model mono">{{ tpl.model }}</div>
              <div class="tpl-desc">{{ tpl.display_name || tpl.vendor }}</div>
            </div>
          </div>

          <div class="palette-footer" style="display: flex; flex-direction: column; gap: 6px">
            <n-button size="small" type="primary" secondary block @click="batchCreateVisible = true">
              <template #icon><Plus :size="14" /></template>
              批量规则创建设备
            </n-button>
            <n-button size="small" dashed block @click="$emit('open-device-center')">
              <template #icon><Plus :size="14" /></template>
              去设备中心新增自定义机型
            </n-button>
          </div>
        </div>

        <!-- Tab 2: Pending On-Canvas Devices & Project Chassis Pool -->
        <div v-else class="palette-inner">
          <div style="display: flex; gap: 6px">
            <n-button type="primary" size="small" style="flex: 1" @click="openNewChassisInstanceModal">
              <template #icon><Plus :size="14" /></template>
              新增框式设备
            </n-button>
            <n-button size="small" secondary @click="batchCreateVisible = true">
              批量创建
            </n-button>
          </div>

          <div class="tpl-list" style="margin-top: 10px">
            <div v-if="pendingCanvasAndChassisDevices.length === 0" class="empty-chassis">
              暂无待入图设备或框式交换机实例
            </div>
            <div
              v-for="cd in pendingCanvasAndChassisDevices"
              :key="cd.id"
              class="tpl-card"
              :class="[cd.form_factor === 'chassis' ? 'cat-border-chassis' : `cat-border-${cd.category.toLowerCase()}`, { locked: cd.form_factor === 'chassis' && !cd.chassis_ready }]"
              :draggable="(cd.form_factor !== 'chassis' || cd.chassis_ready) && !cd.on_canvas"
              @dragstart="(e) => onDragStartExistingDevice(e, cd)"
            >
              <div class="tpl-row1">
                <strong class="chassis-host">{{ cd.hostname }}</strong>
                <n-tag v-if="cd.form_factor === 'chassis' && !cd.chassis_ready" type="warning" size="tiny" :bordered="false">待配板卡</n-tag>
                <n-tag v-else-if="cd.on_canvas" type="success" size="tiny" :bordered="false">已入画布</n-tag>
                <n-tag v-else type="info" size="tiny" :bordered="false">待入画布</n-tag>
              </div>
              <div class="tpl-desc">{{ cd.category }} · {{ cd.model }} · {{ cd.total_ports }}口</div>
              <div class="chassis-btns">
                <n-button v-if="cd.form_factor === 'chassis'" text type="primary" size="tiny" @click="openChassisCardConfig(cd)">
                  配置板卡 ({{ cd.chassis_cards?.length || 0 }}槽)
                </n-button>
                <span v-else class="u-chip">{{ cd.room || '未设机房' }}{{ cd.cabinet ? ` / ${cd.cabinet}` : '' }}</span>
                <n-button
                  v-if="(cd.form_factor !== 'chassis' || cd.chassis_ready) && !cd.on_canvas"
                  text
                  type="success"
                  size="tiny"
                  @click="placeExistingDeviceSmart(cd)"
                >
                  放入画布 →
                </n-button>
              </div>
            </div>
          </div>
        </div>
      </aside>

      <!-- Center: Topology Canvas + Bottom Real-Time Tables -->
      <section class="center-workarea">
        <TopologyCanvas
          ref="canvasRef"
          @request-drop-template="onCanvasDropTemplate"
          @request-place-existing="({ deviceId, x, y }) => placeExistingDeviceToCanvas(deviceId, x, y)"
          @request-connect-devices="onCanvasRequestConnect"
          @edit-link="openEditLinkModal"
          @edit-device="openEditDeviceDialog"
          @open-port-panel="openPortPanelModal"
          @config-chassis="openChassisCardConfig"
        />

        <BottomTablesDrawer
          ref="tablesDrawerRef"
          @edit-device="openEditDeviceDialog"
          @change-template="openChangeTemplateModal"
          @config-chassis="openChassisCardConfig"
          @create-link="openCreateLinkModal('', '')"
          @create-mgmt-link="(did: string) => openCreateLinkModal(did, '')"
          @edit-link="openEditLinkModal"
          @batch-length-selected="openBatchLength"
          @restore-topology="topoRestoreVisible = true"
          @focus-device="(did: string) => canvasRef?.focusDevice(did)"
        />
      </section>

      <!-- Right Inspector Panel -->
      <aside v-if="store.selectedDevice" class="right-inspector">
        <div class="insp-header">
          <div class="insp-title-group">
            <span class="insp-badge">{{ store.selectedDevice.category }}</span>
            <strong>设备属性面板</strong>
          </div>
          <n-button quaternary circle size="tiny" @click="store.selectedDeviceId = null">
            <template #icon><X :size="15" /></template>
          </n-button>
        </div>

        <div class="insp-body">
          <!-- Summary Status Card -->
          <div class="insp-summary-card">
            <div class="insp-host mono">{{ store.selectedDevice.hostname }}</div>
            <div class="insp-model">{{ store.selectedDevice.model }}</div>

            <div class="insp-stat-row">
              <span class="insp-stat-lbl">端口占用</span>
              <span class="insp-stat-val tabular-nums">
                {{ store.selectedDevice.used_ports }} / {{ store.selectedDevice.total_ports }}
              </span>
            </div>
            <n-progress
              type="line"
              :percentage="portUsagePercent"
              :show-indicator="false"
              :height="5"
              :border-radius="4"
              color="#2563EB"
              rail-color="#E2E8F0"
            />

            <div v-if="store.selectedDevice.u_conflict" class="insp-conflict-alert">
              <AlertTriangle :size="14" />
              <span>{{ store.selectedDevice.u_conflict_detail || '检测到机柜 U 位冲突' }}</span>
            </div>
          </div>

          <n-form :model="inspForm" label-placement="top" size="small" class="insp-form">
            <div class="insp-section-title">基础标识</div>
            <n-form-item label="设备名称">
              <n-input v-model:value="inspForm.hostname" placeholder="唯一主机名" />
            </n-form-item>
            <n-grid :cols="2" :x-gap="10">
              <n-form-item-gi label="设备角色">
                <n-select
                  v-model:value="inspForm.role"
                  :options="roleOptions"
                  filterable
                  tag
                  clearable
                  placeholder="角色"
                />
              </n-form-item-gi>
              <n-form-item-gi label="网络层级">
                <n-select
                  v-model:value="inspForm.tier"
                  :options="tierOptions"
                  filterable
                  tag
                  clearable
                  placeholder="层级"
                />
              </n-form-item-gi>
            </n-grid>
            <n-form-item label="管理 IP">
              <n-input v-model:value="inspForm.mgmt_ip" placeholder="选填，如 10.0.0.1" />
            </n-form-item>
            <n-grid :cols="2" :x-gap="10">
              <n-form-item-gi label="设备状态">
                <n-select v-model:value="inspForm.status" :options="statusOptions" />
              </n-form-item-gi>
              <n-form-item-gi label="序列号 (SN)">
                <n-input v-model:value="inspForm.serial_no" placeholder="选填 SN" />
              </n-form-item-gi>
            </n-grid>
            <n-form-item label="节点画布底色">
              <div class="insp-color-row">
                <button
                  v-for="p in NODE_COLOR_PRESETS"
                  :key="p.label"
                  type="button"
                  class="insp-color-dot"
                  :class="{ active: (inspForm.canvas_color || '') === p.value }"
                  :style="{ background: p.preview }"
                  :title="p.label"
                  @click="inspForm.canvas_color = p.value"
                />
              </div>
            </n-form-item>

            <div class="insp-section-title">物理空间与 U 位</div>
            <n-form-item label="所属区域">
              <n-select
                v-model:value="inspForm.region"
                :options="regionOptions"
                filterable
                tag
                clearable
                placeholder="选择或输入区域"
              />
            </n-form-item>
            <n-form-item label="所属机房">
              <n-select
                v-model:value="inspForm.room"
                :options="roomOptions"
                filterable
                tag
                clearable
                placeholder="选择或输入机房"
              />
            </n-form-item>
            <n-form-item label="机柜编号">
              <n-select
                v-model:value="inspForm.cabinet"
                :options="cabinetOptions"
                filterable
                tag
                clearable
                placeholder="选择或输入机柜"
              />
            </n-form-item>

            <n-grid :cols="2" :x-gap="10">
              <n-form-item-gi label="起始 U 位">
                <n-input-number
                  v-model:value="inspForm.u_start"
                  :min="1"
                  :max="60"
                  placeholder="未填"
                  clearable
                  style="width: 100%"
                />
              </n-form-item-gi>
              <n-form-item-gi label="占用 U 高">
                <n-input-number
                  v-model:value="inspForm.u_height"
                  :min="1"
                  :max="48"
                  style="width: 100%"
                />
              </n-form-item-gi>
            </n-grid>

            <n-grid :cols="2" :x-gap="10">
              <n-form-item-gi label="功耗 (W)">
                <n-input-number
                  v-model:value="inspForm.power_w"
                  :min="0"
                  :max="50000"
                  style="width: 100%"
                />
              </n-form-item-gi>
              <n-form-item-gi label="重量 (kg)">
                <n-input-number
                  v-model:value="inspForm.weight_kg"
                  :min="0"
                  :max="2000"
                  :step="0.5"
                  style="width: 100%"
                />
              </n-form-item-gi>
            </n-grid>

            <n-form-item label="备注" :show-feedback="false">
              <n-input v-model:value="inspForm.remark" placeholder="选填设备说明" />
            </n-form-item>
          </n-form>
        </div>

        <div class="insp-footer">
          <n-button type="primary" block size="small" :loading="savingInsp" @click="saveInspectorDevice">
            <template #icon><Save :size="14" /></template>
            保存设备属性
          </n-button>
          <div class="insp-secondary-actions">
            <n-button size="tiny" secondary type="info" @click="openPortPanelModal(store.selectedDevice)">
              端口面板
            </n-button>
            <n-button size="tiny" secondary @click="openChangeTemplateModal(store.selectedDevice)">
              更换机型
            </n-button>
            <n-button
              v-if="store.selectedDevice.form_factor === 'chassis'"
              size="tiny"
              secondary
              type="warning"
              @click="openChassisCardConfig(store.selectedDevice)"
            >
              配置板卡
            </n-button>
            <n-button
              v-if="!store.selectedDevice.on_canvas && store.selectedDevice.chassis_ready"
              size="tiny"
              secondary
              type="success"
              @click="placeExistingDeviceSmart(store.selectedDevice)"
            >
              放入画布
            </n-button>
            <n-button size="tiny" quaternary type="error" @click="deleteSelectedDevice">
              删除设备
            </n-button>
          </div>
        </div>
      </aside>
    </div>

    <!-- Centered Add / Edit Device Instance Modal -->
    <n-modal
      v-model:show="devModalVisible"
      preset="card"
      :title="editingDevId ? '编辑设备位置与属性' : addDevForm.isChassis ? '新增框式交换机实例' : '上架新设备实例'"
      style="width: min(680px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="addDevForm" label-placement="top" @submit.prevent="submitAddOrEditDevice">
        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi v-if="!editingDevId" label="设备型号" required :span="2">
            <n-select
              v-model:value="addDevForm.template_id"
              :options="addTemplateOptions"
              filterable
              @update:value="onAddTemplateChanged"
            />
          </n-form-item-gi>

          <n-form-item-gi label="设备名称" required>
            <n-input v-model:value="addDevForm.hostname" placeholder="唯一主机名，如 DC1-Core-SW01" />
          </n-form-item-gi>
          <n-form-item-gi label="设备角色">
            <n-select
              v-model:value="addDevForm.role"
              :options="roleOptions"
              filterable
              tag
              clearable
              placeholder="如 核心交换机 / 服务器"
            />
          </n-form-item-gi>

          <n-form-item-gi label="所属区域">
            <n-select
              v-model:value="addDevForm.region"
              :options="regionOptions"
              filterable
              tag
              clearable
              placeholder="选择或输入区域"
            />
          </n-form-item-gi>
          <n-form-item-gi label="所属机房">
            <n-select
              v-model:value="addDevForm.room"
              :options="roomOptions"
              filterable
              tag
              clearable
              placeholder="选择或输入机房"
            />
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="3" :x-gap="16">
          <n-form-item-gi label="机柜编号">
            <n-select
              v-model:value="addDevForm.cabinet"
              :options="cabinetOptions"
              filterable
              tag
              clearable
              placeholder="如 A01"
            />
          </n-form-item-gi>
          <n-form-item-gi label="起始 U 位">
            <n-input-number v-model:value="addDevForm.u_start" :min="1" :max="60" clearable style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="占用 U 高">
            <n-input-number v-model:value="addDevForm.u_height" :min="1" :max="48" style="width: 100%" />
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi label="设备状态">
            <n-select v-model:value="addDevForm.status" :options="statusOptions" />
          </n-form-item-gi>
          <n-form-item-gi label="网络层级">
            <n-select
              v-model:value="addDevForm.tier"
              :options="tierOptions"
              filterable
              tag
              clearable
              placeholder="如 核心 / 汇聚 / 接入"
            />
          </n-form-item-gi>
          <n-form-item-gi label="功耗 (W)">
            <n-input-number v-model:value="addDevForm.power_w" :min="0" :max="50000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="重量 (kg)">
            <n-input-number v-model:value="addDevForm.weight_kg" :min="0" :max="2000" :step="0.5" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="序列号 (SN)">
            <n-input v-model:value="addDevForm.serial_no" placeholder="选填设备序列号" />
          </n-form-item-gi>
          <n-form-item-gi label="管理 IP">
            <n-input v-model:value="addDevForm.mgmt_ip" placeholder="选填，如 10.10.1.1" />
          </n-form-item-gi>
          <n-form-item-gi label="节点画布底色" :span="2">
            <div class="insp-color-row">
              <button
                v-for="p in NODE_COLOR_PRESETS"
                :key="p.label"
                type="button"
                class="insp-color-dot"
                :class="{ active: (addDevForm.canvas_color || '') === p.value }"
                :style="{ background: p.preview }"
                :title="p.label"
                @click="addDevForm.canvas_color = p.value"
              />
            </div>
          </n-form-item-gi>
          <n-form-item-gi label="备注" :span="2">
            <n-input v-model:value="addDevForm.remark" placeholder="选填备注" />
          </n-form-item-gi>
        </n-grid>
      </n-form>

      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="devModalVisible = false">取消</n-button>
          <n-button type="primary" @click="submitAddOrEditDevice">
            {{ editingDevId ? '保存修改' : addDevForm.isChassis ? '创建并去选配板卡' : '确认创建' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- Modals & Drawers -->
    <ProjectSettingsModal
      v-model="projectSettingsVisible"
      :init-mode="projectSettingsInitMode"
      :initial-tab="projectSettingsInitialTab"
    />
    <ChassisConfigModal v-model="chassisModalVisible" :device="chassisTargetDevice" />
    <LinkCreatorModal
      v-model="linkModalVisible"
      :initial-src-device-id="linkSrcDevId"
      :initial-src-interface-id="linkSrcIfId"
      :initial-dst-device-id="linkDstDevId"
      :initial-dst-interface-id="linkDstIfId"
      :edit-link="editingLink"
    />
    <BatchLengthModal
      v-model="batchLengthVisible"
      :preselected-ids="batchSelectedIds"
      @applied="onBatchLinksApplied"
    />
    <RackViewDrawer v-model="rackDrawerVisible" />
    <TopologyRestoreModal
      v-model="topoRestoreVisible"
      @restored="onTopologyRestored"
      @request-import-devices="excelInputRef?.click()"
      @config-chassis="openChassisCardConfig"
    />
    <HealthCheckDrawer
      v-model="healthDrawerVisible"
      @locate-issue="onLocateHealthIssue"
      @fix-issue="onFixHealthIssue"
      @open-rules-settings="openHealthRulesSettings"
    />
    <BackupRecycleModal v-model="backupModalVisible" />
    <BatchCreateDevicesModal v-model="batchCreateVisible" />
    <ExcelImportPreviewModal
      v-model="excelPreviewVisible"
      :preview="excelPreviewData"
      :committing="committingExcelImport"
      @confirm-import="confirmCommitExcelImport"
    />
    <DevicePortPanelModal
      v-model="portPanelVisible"
      :device="portPanelDevice"
      @connect-from-port="onConnectFromPortPanel"
      @edit-link="openEditLinkModal"
      @focus-device="(did: string) => canvasRef?.focusDevice(did)"
    />
    <ChangeDeviceTemplateModal v-model="changeTemplateVisible" :device="changeTemplateDevice" />
    <ExportCenterModal
      v-model="exportCenterVisible"
      :capture-p-n-g="captureCanvasPNG"
      :capture-s-v-g="captureCanvasSVG"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import {
  NButton,
  NSelect,
  NInput,
  NInputNumber,
  NTag,
  NBadge,
  NDropdown,
  NTooltip,
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NProgress,
  useMessage,
  useDialog,
  useNotification
} from 'naive-ui'
import {
  ArrowLeft,
  FolderKanban,
  SlidersHorizontal,
  Cpu,
  FileUp,
  ChevronDown,
  Ruler,
  Server,
  FileSpreadsheet,
  ImageDown,
  Power,
  Search,
  Plus,
  X,
  Save,
  AlertTriangle,
  Network,
  ShieldCheck,
  Archive
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import BottomTablesDrawer from '@/components/BottomTablesDrawer.vue'
import ProjectSettingsModal from '@/components/ProjectSettingsModal.vue'
import ChassisConfigModal from '@/components/ChassisConfigModal.vue'
import LinkCreatorModal from '@/components/LinkCreatorModal.vue'
import BatchLengthModal from '@/components/BatchLengthModal.vue'
import RackViewDrawer from '@/components/RackViewDrawer.vue'
import TopologyRestoreModal from '@/components/TopologyRestoreModal.vue'
import HealthCheckDrawer from '@/components/HealthCheckDrawer.vue'
import BackupRecycleModal from '@/components/BackupRecycleModal.vue'
import DevicePortPanelModal from '@/components/DevicePortPanelModal.vue'
import BatchCreateDevicesModal from '@/components/BatchCreateDevicesModal.vue'
import ExcelImportPreviewModal from '@/components/ExcelImportPreviewModal.vue'
import ChangeDeviceTemplateModal from '@/components/ChangeDeviceTemplateModal.vue'
import ExportCenterModal from '@/components/ExportCenterModal.vue'
import { NODE_COLOR_PRESETS } from '@/utils/canvas_theme'
import type {
  DeviceStatus,
  DeviceTemplate,
  ExcelImportPreviewResponse,
  HealthCheckIssue,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

defineEmits<{ (e: 'open-device-center'): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const canvasRef = ref<InstanceType<typeof TopologyCanvas> | null>(null)
const tablesDrawerRef = ref<InstanceType<typeof BottomTablesDrawer> | null>(null)
const excelInputRef = ref<HTMLInputElement | null>(null)

const leftTab = ref<'fixed' | 'chassis'>('fixed')
const paletteSearch = ref('')
const paletteCategory = ref('')
const savingInsp = ref(false)
const healthDrawerVisible = ref(false)
const backupModalVisible = ref(false)
const batchCreateVisible = ref(false)
const changeTemplateVisible = ref(false)
const changeTemplateDevice = ref<ProjectDevice | null>(null)

function openChangeTemplateModal(dev: ProjectDevice) {
  changeTemplateDevice.value = dev
  changeTemplateVisible.value = true
}
const excelPreviewVisible = ref(false)
const excelPreviewData = ref<ExcelImportPreviewResponse | null>(null)
const pendingExcelFile = ref<File | null>(null)
const committingExcelImport = ref(false)
const exportCenterVisible = ref(false)

function captureCanvasPNG(scale = 2): Promise<string> {
  return canvasRef.value ? canvasRef.value.exportPNGDataURL(scale) : Promise.resolve('')
}

function captureCanvasSVG(): Promise<string> {
  return canvasRef.value ? canvasRef.value.exportSVGString() : Promise.resolve('')
}

const statusOptions: { label: string; value: DeviceStatus }[] = [
  { label: '新增 (新购)', value: 'new' },
  { label: '利旧 (现有)', value: 'reused' },
  { label: '搬迁', value: 'relocated' },
  { label: '替换退网', value: 'retired' }
]

const paletteCategories = [
  { label: '全部', value: '' },
  { label: '交换', value: 'Switch' },
  { label: '防火', value: 'Firewall' },
  { label: '路由', value: 'Router' },
  { label: '存储', value: 'Storage' },
  { label: '服务', value: 'Server' },
  { label: '附件', value: 'Accessory' },
  { label: '其他', value: 'Other' }
]

const pendingCanvasAndChassisDevices = computed(() =>
  store.devices.filter((d) => !d.on_canvas || d.form_factor === 'chassis')
)

const projectOptions = computed(() =>
  store.projects.map((p) => ({ label: p.name, value: p.id }))
)

const roleOptions = [
  { label: '核心交换机', value: '核心交换机' },
  { label: '汇聚交换机', value: '汇聚交换机' },
  { label: '接入交换机', value: '接入交换机' },
  { label: '出口防火墙', value: '出口防火墙' },
  { label: '出口路由器', value: '出口路由器' },
  { label: '业务服务器', value: '业务服务器' }
]

const tierOptions = [
  { label: '出口 / 边界', value: '出口' },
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

const addTemplateOptions = computed(() =>
  (addDevForm.isChassis ? store.chassisTemplates : store.fixedTemplates).map((t) => ({
    label: `${t.model} (${t.u_height}U)`,
    value: t.id
  }))
)

const excelMenuOptions = [
  { label: '下载标准设备导入 Excel 模板', key: 'template' },
  { label: '上传 Excel 增量合并导入设备 (Upsert)', key: 'import' }
]

const exportGraphicOptions = computed(() => {
  const opts: { label: string; key: string; type?: string }[] = [
    { label: '导出 2x 高清白底 PNG', key: 'png2x' },
    { label: '导出 4x 超清印刷级 PNG', key: 'png4x' },
    { label: '导出纯矢量 SVG 图', key: 'svg' }
  ]
  if (store.systemInfo?.headless_pdf) {
    opts.push({ type: 'divider', key: 'd1', label: '' })
    opts.push({ label: '导出带标准图框 A3 横向矢量 PDF', key: 'pdf_a3' })
  }
  return opts
})

const filteredPaletteTemplates = computed(() => {
  const kw = paletteSearch.value.trim().toLowerCase()
  return store.fixedTemplates.filter((t) => {
    if (paletteCategory.value && t.category !== paletteCategory.value) return false
    if (!kw) return true
    return (
      t.model.toLowerCase().includes(kw) ||
      t.display_name.toLowerCase().includes(kw) ||
      t.vendor.toLowerCase().includes(kw) ||
      t.category.toLowerCase().includes(kw)
    )
  })
})

const portUsagePercent = computed(() => {
  const dev = store.selectedDevice
  if (!dev || !dev.total_ports) return 0
  return Math.min(100, Math.round((dev.used_ports / dev.total_ports) * 100))
})

// Right Inspector sync
const inspForm = reactive<{
  hostname: string
  role: string
  tier: string | null
  status: DeviceStatus
  serial_no: string
  canvas_color: string
  region: string | null
  room: string | null
  cabinet: string | null
  u_start: number | null
  u_height: number
  power_w: number
  weight_kg: number
  mgmt_ip: string
  remark: string
}>({
  hostname: '',
  role: '',
  tier: null,
  status: 'new',
  serial_no: '',
  canvas_color: '',
  region: null,
  room: null,
  cabinet: null,
  u_start: null,
  u_height: 1,
  power_w: 0,
  weight_kg: 0,
  mgmt_ip: '',
  remark: ''
})

watch(
  () => store.selectedDevice,
  (dev) => {
    if (!dev) return
    inspForm.hostname = dev.hostname
    inspForm.role = dev.role || ''
    inspForm.tier = dev.tier || null
    inspForm.status = dev.status || 'new'
    inspForm.serial_no = dev.serial_no || ''
    inspForm.canvas_color = dev.canvas_color || ''
    inspForm.region = dev.region || null
    inspForm.room = dev.room || null
    inspForm.cabinet = dev.cabinet || null
    inspForm.u_start = dev.u_start ?? null
    inspForm.u_height = dev.u_height
    inspForm.power_w = dev.power_w ?? 0
    inspForm.weight_kg = dev.weight_kg ?? 0
    inspForm.mgmt_ip = dev.mgmt_ip || ''
    inspForm.remark = dev.remark || ''
  },
  { immediate: true }
)

async function saveInspectorDevice() {
  if (!store.currentProject || !store.selectedDevice) return
  savingInsp.value = true
  try {
    const res = await api.updateDevice(store.currentProject.id, store.selectedDevice.id, {
      hostname: inspForm.hostname,
      role: inspForm.role || '',
      tier: inspForm.tier || '',
      status: inspForm.status,
      serial_no: inspForm.serial_no,
      canvas_color: inspForm.canvas_color || '',
      region: inspForm.region || '',
      room: inspForm.room || '',
      cabinet: inspForm.cabinet || '',
      u_start: inspForm.u_start ?? null,
      u_height: inspForm.u_height,
      power_w: inspForm.power_w ?? 0,
      weight_kg: inspForm.weight_kg ?? 0,
      mgmt_ip: inspForm.mgmt_ip,
      remark: inspForm.remark
    })
    await store.reloadProjectAll()
    message.success('设备信息已更新，关联连线空间属性与 BOM 已实时重算')
    if (res.media_warnings?.length) {
      notification.warning({
        title: '跨机房介质核查提醒',
        content: res.media_warnings.join('；'),
        duration: 8000
      })
    }
  } catch (e: any) {
    message.error(e.message)
  } finally {
    savingInsp.value = false
  }
}

function deleteSelectedDevice() {
  const dev = store.selectedDevice
  if (!store.currentProject || !dev) return
  dialog.warning({
    title: '删除设备',
    content: `确认删除设备 [${dev.hostname}] 及其关联的 ${dev.used_ports} 条连线吗？`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.deleteDevice(store.currentProject!.id, dev.id)
        store.selectedDeviceId = null
        await store.reloadProjectAll()
        message.success('设备已删除')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

// Drag & Drop from palette
function onDragStartTemplate(ev: DragEvent, tpl: DeviceTemplate) {
  ev.dataTransfer?.setData('application/lingtopo-template', tpl.id)
}

function onDragStartExistingDevice(ev: DragEvent, dev: ProjectDevice) {
  if (!dev.chassis_ready) {
    ev.preventDefault()
    return
  }
  ev.dataTransfer?.setData('application/lingtopo-device', dev.id)
}

function onCanvasDropTemplate({ templateId, x, y }: { templateId: string; x: number; y: number }) {
  const tpl = store.templates.find((t) => t.id === templateId)
  if (!tpl) return
  openAddDeviceDialog(tpl, x, y, true)
}

function computeSmartCanvasSpot(region: string, room: string): { x: number; y: number } {
  const placed = store.devices.filter((d) => d.on_canvas)
  if (placed.length === 0) {
    return { x: 120, y: 120 }
  }
  const cleanRoom = (room || '').trim()
  if (cleanRoom) {
    const sameRoom = placed.filter(
      (d) => (d.room || '').trim() === cleanRoom && (d.region || '').trim() === (region || '').trim()
    )
    if (sameRoom.length > 0) {
      const baseX = Math.min(...sameRoom.map((d) => d.canvas_x))
      const baseY = Math.min(...sameRoom.map((d) => d.canvas_y))
      const col = sameRoom.length % 2
      const row = Math.floor(sameRoom.length / 2)
      return { x: baseX + col * 240, y: baseY + row * 135 }
    }
  }
  const maxRight = Math.max(...placed.map((d) => d.canvas_x + 190))
  return { x: maxRight + 130, y: 120 }
}

async function placeExistingDeviceSmart(dev: ProjectDevice) {
  const spot = computeSmartCanvasSpot(dev.region, dev.room)
  await placeExistingDeviceToCanvas(dev.id, spot.x, spot.y)
}

async function placeExistingDeviceToCanvas(deviceId: string, x: number, y: number) {
  if (!store.currentProject) return
  try {
    await api.patchPositions(store.currentProject.id, [{ id: deviceId, on_canvas: true, canvas_x: x, canvas_y: y }])
    await store.reloadProjectAll()
    setTimeout(() => canvasRef.value?.fitView(), 80)
    message.success('设备已放入拓扑画布')
  } catch (e: any) {
    message.error(e.message)
  }
}

// Add / Edit Device Modal
const devModalVisible = ref(false)
const editingDevId = ref<string | null>(null)
const useAutoSpotOnCreate = ref(false)
const addDevForm = reactive<{
  isChassis: boolean
  template_id: string
  hostname: string
  role: string | null
  tier: string | null
  status: DeviceStatus
  serial_no: string
  region: string | null
  room: string | null
  cabinet: string | null
  u_start: number | null
  u_height: number
  power_w: number
  weight_kg: number
  canvas_color: string
  mgmt_ip: string
  remark: string
  on_canvas: boolean
  canvas_x: number
  canvas_y: number
}>({
  isChassis: false,
  template_id: '',
  hostname: '',
  role: null,
  tier: null,
  status: 'new',
  serial_no: '',
  region: null,
  room: null,
  cabinet: null,
  u_start: null,
  u_height: 1,
  power_w: 0,
  weight_kg: 0,
  canvas_color: '',
  mgmt_ip: '',
  remark: '',
  on_canvas: true,
  canvas_x: 200,
  canvas_y: 160
})

// Project Settings & Init Prompt
const projectSettingsVisible = ref(false)
const projectSettingsInitMode = ref(false)
const projectSettingsInitialTab = ref<'space' | 'meta' | 'health'>('space')

function openProjectSettingsModal(initMode = false, initialTab: 'space' | 'meta' | 'health' = 'space') {
  projectSettingsInitMode.value = initMode
  projectSettingsInitialTab.value = initialTab
  projectSettingsVisible.value = true
}

function openHealthRulesSettings() {
  healthDrawerVisible.value = false
  openProjectSettingsModal(false, 'health')
}

watch(
  [() => store.currentProject?.id, () => store.loadingProject],
  ([pid, loading]) => {
    if (!loading && pid && !store.projectSettings.setup_completed && !projectSettingsVisible.value) {
      openProjectSettingsModal(true)
    }
  },
  { immediate: true }
)

watch(
  () => addDevForm.room,
  (room) => {
    const mappedRegion = room ? store.roomRegionMap[room.trim()] : ''
    if (mappedRegion && !addDevForm.region?.trim()) {
      addDevForm.region = mappedRegion
    }
  }
)

watch(
  () => inspForm.room,
  (room) => {
    const mappedRegion = room ? store.roomRegionMap[room.trim()] : ''
    if (mappedRegion && !inspForm.region?.trim()) {
      inspForm.region = mappedRegion
    }
  }
)

function suggestHostname(category: string, isChassis: boolean): string {
  const prefix = isChassis
    ? 'Core-SW'
    : category === 'Firewall'
      ? 'FW'
      : category === 'Router'
        ? 'RT'
        : category === 'Server'
          ? 'SRV'
          : 'SW'
  const idx = store.devices.length + 1
  return `${prefix}-${String(idx).padStart(2, '0')}`
}

function openAddDeviceDialog(tpl: DeviceTemplate, x: number, y: number, onCanvas: boolean, autoSpot = false) {
  editingDevId.value = null
  useAutoSpotOnCreate.value = autoSpot
  addDevForm.isChassis = tpl.form_factor === 'chassis'
  addDevForm.template_id = tpl.id
  addDevForm.hostname = suggestHostname(tpl.category, tpl.form_factor === 'chassis')
  addDevForm.role = tpl.category === 'Server' ? '业务服务器' : tpl.category === 'Firewall' ? '安全防火墙' : '交换机'
  addDevForm.tier =
    tpl.form_factor === 'chassis'
      ? '核心'
      : tpl.category === 'Firewall'
        ? '防火墙'
        : tpl.category === 'Router'
          ? '路由器'
          : tpl.category === 'Server'
            ? '服务器'
            : null
  const defRoom = store.projectSettings.default_room || store.uniqueRooms[0] || ''
  const defRegion =
    store.projectSettings.default_region ||
    (defRoom ? store.roomRegionMap[defRoom] : '') ||
    store.uniqueRegions[0] ||
    ''
  addDevForm.region = defRegion || null
  addDevForm.room = defRoom || null
  addDevForm.cabinet = null
  addDevForm.u_start = null
  addDevForm.u_height = tpl.u_height
  addDevForm.power_w = tpl.power_w ?? 0
  addDevForm.weight_kg = tpl.weight_kg ?? 0
  addDevForm.canvas_color = ''
  addDevForm.status = 'new'
  addDevForm.serial_no = ''
  addDevForm.mgmt_ip = ''
  addDevForm.remark = ''
  addDevForm.on_canvas = onCanvas
  addDevForm.canvas_x = x
  addDevForm.canvas_y = y
  devModalVisible.value = true
}

function openNewChassisInstanceModal() {
  const firstChassis = store.chassisTemplates[0]
  if (!firstChassis) {
    message.warning('请先在全局设备中心添加框式机框模板')
    return
  }
  openAddDeviceDialog(firstChassis, 240, 180, false)
}

function onAddTemplateChanged() {
  const tpl = store.templates.find((t) => t.id === addDevForm.template_id)
  if (tpl) {
    addDevForm.u_height = tpl.u_height
    addDevForm.power_w = tpl.power_w ?? 0
    addDevForm.weight_kg = tpl.weight_kg ?? 0
  }
}

function openEditDeviceDialog(dev: ProjectDevice) {
  editingDevId.value = dev.id
  addDevForm.isChassis = dev.form_factor === 'chassis'
  addDevForm.template_id = dev.template_id
  addDevForm.hostname = dev.hostname
  addDevForm.role = dev.role || null
  addDevForm.tier = dev.tier || null
  addDevForm.region = dev.region || null
  addDevForm.room = dev.room || null
  addDevForm.cabinet = dev.cabinet || null
  addDevForm.u_start = dev.u_start ?? null
  addDevForm.u_height = dev.u_height
  addDevForm.power_w = dev.power_w ?? 0
  addDevForm.weight_kg = dev.weight_kg ?? 0
  addDevForm.canvas_color = dev.canvas_color || ''
  addDevForm.status = dev.status || 'new'
  addDevForm.serial_no = dev.serial_no || ''
  addDevForm.mgmt_ip = dev.mgmt_ip
  addDevForm.remark = dev.remark
  addDevForm.on_canvas = dev.on_canvas
  addDevForm.canvas_x = dev.canvas_x
  addDevForm.canvas_y = dev.canvas_y
  devModalVisible.value = true
}

async function submitAddOrEditDevice() {
  if (!store.currentProject) return
  if (!addDevForm.hostname.trim()) {
    message.warning('请输入设备名称')
    return
  }
  try {
    if (editingDevId.value) {
      const res = await api.updateDevice(store.currentProject.id, editingDevId.value, {
        hostname: addDevForm.hostname,
        role: addDevForm.role || '',
        tier: addDevForm.tier || '',
        status: addDevForm.status,
        serial_no: addDevForm.serial_no,
        region: addDevForm.region || '',
        room: addDevForm.room || '',
        cabinet: addDevForm.cabinet || '',
        u_start: addDevForm.u_start ?? null,
        u_height: addDevForm.u_height,
        power_w: addDevForm.power_w ?? 0,
        weight_kg: addDevForm.weight_kg ?? 0,
        canvas_color: addDevForm.canvas_color || '',
        mgmt_ip: addDevForm.mgmt_ip,
        remark: addDevForm.remark
      })
      await store.reloadProjectAll()
      devModalVisible.value = false
      message.success('设备信息已更新')
      if (res.media_warnings?.length) {
        notification.warning({
          title: '跨机房介质核查提醒',
          content: res.media_warnings.join('；'),
          duration: 8000
        })
      }
    } else {
      let cx = addDevForm.canvas_x
      let cy = addDevForm.canvas_y
      if (useAutoSpotOnCreate.value) {
        const spot = computeSmartCanvasSpot(addDevForm.region || '', addDevForm.room || '')
        cx = spot.x
        cy = spot.y
      }
      const created = await api.createDevice(store.currentProject.id, {
        hostname: addDevForm.hostname,
        template_id: addDevForm.template_id,
        role: addDevForm.role || '',
        tier: addDevForm.tier || '',
        status: addDevForm.status,
        serial_no: addDevForm.serial_no,
        region: addDevForm.region || '',
        room: addDevForm.room || '',
        cabinet: addDevForm.cabinet || '',
        u_start: addDevForm.u_start ?? null,
        u_height: addDevForm.u_height,
        power_w: addDevForm.power_w ?? 0,
        weight_kg: addDevForm.weight_kg ?? 0,
        canvas_color: addDevForm.canvas_color || '',
        mgmt_ip: addDevForm.mgmt_ip,
        on_canvas: addDevForm.on_canvas,
        canvas_x: cx,
        canvas_y: cy,
        remark: addDevForm.remark
      })
      await store.reloadProjectAll()
      devModalVisible.value = false
      if (created.form_factor === 'chassis') {
        openChassisCardConfig(created)
      } else {
        message.success(`已添加设备 [${created.hostname}]`)
      }
    }
  } catch (e: any) {
    message.error(e.message)
  }
}

// Chassis Configurator
const chassisModalVisible = ref(false)
const chassisTargetDevice = ref<ProjectDevice | null>(null)
function openChassisCardConfig(dev: ProjectDevice) {
  chassisTargetDevice.value = dev
  chassisModalVisible.value = true
}

// Link Creator / Editor
const linkModalVisible = ref(false)
const linkSrcDevId = ref('')
const linkSrcIfId = ref('')
const linkDstDevId = ref('')
const linkDstIfId = ref('')
const editingLink = ref<ProjectLink | null>(null)

function openCreateLinkModal(srcId: string, dstId: string, srcIfId = '', dstIfId = '') {
  if (store.devices.length < 2) {
    message.warning('项目中至少需要有 2 台设备才能创建互联连线')
    return
  }
  editingLink.value = null
  linkSrcDevId.value = srcId
  linkSrcIfId.value = srcIfId
  linkDstDevId.value = dstId
  linkDstIfId.value = dstIfId
  linkModalVisible.value = true
}

function onCanvasRequestConnect({
  srcDeviceId,
  srcInterfaceId = '',
  dstDeviceId,
  dstInterfaceId = ''
}: {
  srcDeviceId: string
  srcInterfaceId?: string
  dstDeviceId: string
  dstInterfaceId?: string
}) {
  openCreateLinkModal(srcDeviceId, dstDeviceId, srcInterfaceId, dstInterfaceId)
}

function openEditLinkModal(lnk: ProjectLink) {
  editingLink.value = lnk
  linkModalVisible.value = true
}

const portPanelVisible = ref(false)
const portPanelDevice = ref<ProjectDevice | null>(null)
function openPortPanelModal(dev: ProjectDevice) {
  portPanelDevice.value = dev
  portPanelVisible.value = true
}

function onConnectFromPortPanel({ deviceId, interfaceId }: { deviceId: string; interfaceId: string }) {
  portPanelVisible.value = false
  openCreateLinkModal(deviceId, '', interfaceId, '')
}

// Batch Cable Length, Rack Drawer & Topology Restore
const batchLengthVisible = ref(false)
const batchSelectedIds = ref<string[]>([])
const rackDrawerVisible = ref(false)
const topoRestoreVisible = ref(false)

function openBatchLength(ids: string[]) {
  batchSelectedIds.value = ids
  batchLengthVisible.value = true
}

function onBatchLinksApplied() {
  batchSelectedIds.value = []
  tablesDrawerRef.value?.clearLinkSelection?.()
}

function onTopologyRestored() {
  setTimeout(() => canvasRef.value?.fitView(), 120)
}

// Excel Import & Exports
async function handleExcelCommand(cmd: string) {
  if (!store.currentProject) return
  if (cmd === 'template') {
    await api.downloadExcelTemplate(store.currentProject.id)
  } else if (cmd === 'import') {
    excelInputRef.value?.click()
  }
}

async function onExcelFileChosen(ev: Event) {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !store.currentProject) return
  try {
    const prev = await api.previewDevicesExcel(store.currentProject.id, file)
    excelPreviewData.value = prev
    pendingExcelFile.value = file
    excelPreviewVisible.value = true
  } catch (e: any) {
    message.error(e.message)
  }
}

async function confirmCommitExcelImport() {
  if (!pendingExcelFile.value || !store.currentProject) return
  committingExcelImport.value = true
  try {
    const rep = await api.importDevicesExcel(store.currentProject.id, pendingExcelFile.value)
    excelPreviewVisible.value = false
    pendingExcelFile.value = null
    await store.reloadProjectAll()
    setTimeout(() => canvasRef.value?.fitView(), 120)
    const msgLines = [
      `新增设备 ${rep.created_count} 台（其中 ${rep.auto_placed_count ?? rep.created_count} 台已自动入画布），增量更新 ${rep.updated_count} 台。`,
      rep.u_conflict_count > 0 ? `检测到 ${rep.u_conflict_count} 台设备存在机柜 U 位冲突，请打开机柜立面图核查。` : '',
      rep.chassis_pending > 0 ? `提示：有 ${rep.chassis_pending} 台框式设备待选配板卡后入画布。` : '',
      rep.row_errors?.length ? `跳过/提示 (${rep.row_errors.length})：${rep.row_errors.slice(0, 3).join('；')}` : ''
    ].filter(Boolean)
    const hasWarn = Boolean(rep.row_errors?.length || rep.u_conflict_count > 0)
    if (hasWarn) {
      notification.warning({
        title: 'Excel 增量合并导入完成',
        content: msgLines.join('\n'),
        duration: 9000
      })
    } else {
      notification.success({
        title: 'Excel 增量合并导入完成',
        content: msgLines.join('\n'),
        duration: 6000
      })
    }
  } catch (e: any) {
    message.error(e.message)
  } finally {
    committingExcelImport.value = false
  }
}

function onLocateHealthIssue(issue: HealthCheckIssue) {
  if (issue.object_type === 'device') {
    const dev = store.devices.find((d) => d.id === issue.object_id)
    if (dev) {
      store.selectedDeviceId = dev.id
      if (dev.on_canvas) canvasRef.value?.focusDevice(dev.id)
      tablesDrawerRef.value?.focusDevice(dev.hostname)
    }
  } else if (issue.object_type === 'link') {
    const lnk = store.links.find((l) => l.id === issue.object_id)
    if (lnk) {
      tablesDrawerRef.value?.focusLink(lnk.src_hostname)
    }
  }
}

function onFixHealthIssue(issue: HealthCheckIssue) {
  healthDrawerVisible.value = false
  switch (issue.fix_action) {
    case 'open_racks':
      rackDrawerVisible.value = true
      break
    case 'config_chassis': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      if (dev) openChassisCardConfig(dev)
      break
    }
    case 'edit_device': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      if (dev) {
        openEditDeviceDialog(dev)
      } else {
        const lnk = store.links.find((l) => l.id === issue.object_id)
        if (lnk) {
          const srcDev = store.devices.find((d) => d.id === lnk.src_device_id)
          if (srcDev) openEditDeviceDialog(srcDev)
        }
      }
      break
    }
    case 'batch_length':
      openBatchLength([])
      break
    case 'edit_link': {
      const lnk = store.links.find((l) => l.id === issue.object_id)
      if (lnk) openEditLinkModal(lnk)
      break
    }
    case 'place_canvas': {
      const dev = store.devices.find((d) => d.id === issue.object_id)
      if (dev) void placeExistingDeviceSmart(dev)
      break
    }
    case 'project_settings':
      openProjectSettingsModal(false, 'space')
      break
  }
}

function downloadDataUri(dataUri: string, filename: string) {
  const a = document.createElement('a')
  a.href = dataUri
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
}

async function handleExportGraphic(cmd: string) {
  if (!store.currentProject || !canvasRef.value) return
  const pName = store.currentProject.name
  try {
    if (cmd === 'png2x' || cmd === 'png4x') {
      const scale = cmd === 'png4x' ? 4 : 2
      const uri = await canvasRef.value.exportPNGDataURL(scale)
      if (!uri) {
        message.warning('当前拓扑画布为空')
        return
      }
      downloadDataUri(uri, `${pName}_物理拓扑图_${scale}x.png`)
    } else if (cmd === 'svg') {
      const svg = await canvasRef.value.exportSVGString()
      if (!svg) {
        message.warning('当前拓扑画布为空')
        return
      }
      const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      downloadDataUri(url, `${pName}_物理拓扑矢量图.svg`)
      setTimeout(() => URL.revokeObjectURL(url), 2000)
    } else if (cmd === 'pdf_a3') {
      const svg = await canvasRef.value.exportSVGString()
      const png = await canvasRef.value.exportPNGDataURL(2)
      await api.exportTopologyPDF(store.currentProject.id, {
        svg_markup: svg,
        image_data_url: png,
        paper_size: 'A3'
      })
      message.success('带工程图框的矢量 PDF 已导出')
    }
  } catch (e: any) {
    message.error(e.message)
  }
}

function handleShutdown() {
  dialog.info({
    title: '安全退出服务',
    content: '确定安全关闭本地 LingTopo 服务进程吗？',
    positiveText: '确认退出',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.shutdownSystem()
        message.success('服务已安全退出')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}
</script>

<style scoped>
.workspace-shell {
  height: 100vh;
  width: 100vw;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--lt-bg);
}

.ws-topbar {
  height: 50px;
  min-height: 50px;
  background: #0f172a;
  color: #f8fafc;
  padding: 0 14px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  border-bottom: 1px solid #1e293b;
  z-index: 20;
}

.ws-left,
.ws-right-group {
  display: flex;
  align-items: center;
  gap: 6px;
}

.top-divider {
  width: 1px;
  height: 18px;
  background: rgba(148, 163, 184, 0.25);
  margin: 0 4px;
}

.top-ghost-btn {
  color: #e2e8f0 !important;
  font-size: 12.5px;
}

.top-ghost-btn:hover {
  background: rgba(255, 255, 255, 0.1) !important;
  color: #ffffff !important;
}

.top-ghost-btn.accent {
  color: #93c5fd !important;
}

.top-exit-btn {
  color: #f87171 !important;
}

.top-exit-btn:hover {
  background: rgba(239, 68, 68, 0.15) !important;
}

.proj-switcher {
  display: flex;
  align-items: center;
  gap: 6px;
  background: rgba(255, 255, 255, 0.08);
  padding: 2px 6px 2px 8px;
  border-radius: 8px;
  border: 1px solid rgba(148, 163, 184, 0.2);
}

.proj-icon {
  color: #60a5fa;
  flex-shrink: 0;
}

.proj-select {
  width: 210px;
}

.proj-select :deep(.n-base-selection) {
  background: transparent !important;
  --n-color: transparent !important;
  --n-color-active: transparent !important;
  --n-border: none !important;
  --n-border-hover: none !important;
  --n-border-active: none !important;
  --n-border-focus: none !important;
  --n-box-shadow-active: none !important;
  --n-box-shadow-focus: none !important;
  --n-text-color: #f8fafc !important;
  --n-placeholder-color: #94a3b8 !important;
  --n-arrow-color: #cbd5e1 !important;
}

.proj-select :deep(.n-base-selection-label) {
  background-color: transparent !important;
}

.proj-select :deep(.n-base-selection-input),
.proj-select :deep(.n-base-selection-label__render-label) {
  color: #f8fafc !important;
}

.ws-body {
  flex: 1;
  display: flex;
  overflow: hidden;
  min-height: 0;
}

.left-palette {
  width: 264px;
  min-width: 264px;
  background: #ffffff;
  border-right: 1px solid var(--lt-border);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.palette-tabs-bar {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 4px;
  padding: 8px 10px;
  background: #f8fafc;
  border-bottom: 1px solid var(--lt-border);
}

.seg-tab {
  border: none;
  background: transparent;
  color: #64748b;
  font-size: 12.5px;
  font-weight: 500;
  padding: 6px 8px;
  border-radius: 7px;
  cursor: pointer;
  transition: all 0.15s;
}

.seg-tab:hover {
  color: #0f172a;
}

.seg-tab.active {
  background: #ffffff;
  color: #2563eb;
  font-weight: 600;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08);
}

.palette-inner {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 10px;
  min-height: 0;
}

.text-muted {
  color: #94a3b8;
}

.cat-filter-row {
  display: flex;
  gap: 4px;
  margin: 8px 0;
}

.cat-pill {
  flex: 1;
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #64748b;
  font-size: 11px;
  font-weight: 500;
  padding: 4px 0;
  border-radius: 6px;
  cursor: pointer;
  transition: all 0.15s;
}

.cat-pill:hover {
  border-color: #cbd5e1;
  color: #0f172a;
}

.cat-pill.active {
  background: #eff6ff;
  border-color: #93c5fd;
  color: #2563eb;
  font-weight: 600;
}

.tpl-list {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding-right: 2px;
}

.tpl-card {
  position: relative;
  border: 1px solid #e2e8f0;
  border-left: 3px solid #3b82f6;
  border-radius: 8px;
  padding: 8px 10px;
  background: #ffffff;
  cursor: grab;
  transition: all 0.15s ease;
}

.tpl-card.cat-border-firewall {
  border-left-color: #ea580c;
}
.tpl-card.cat-border-router {
  border-left-color: #0d9488;
}
.tpl-card.cat-border-server {
  border-left-color: #64748b;
}
.tpl-card.cat-border-storage {
  border-left-color: #7c3aed;
}
.tpl-card.cat-border-accessory {
  border-left-color: #0284c7;
}
.tpl-card.cat-border-other {
  border-left-color: #94a3b8;
}
.tpl-card.cat-border-chassis {
  border-left-color: #4f46e5;
}

.tpl-card:hover {
  border-color: #93c5fd;
  background: #f8fafc;
  box-shadow: 0 2px 8px rgba(37, 99, 235, 0.08);
}

.tpl-card.locked {
  cursor: default;
  background: #fffbeb;
  border-color: #fde68a;
  border-left-color: #d97706;
}

.tpl-row1 {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 4px;
}

.tpl-right-meta {
  display: flex;
  align-items: center;
  gap: 5px;
}

.tpl-quick-add {
  width: 20px;
  height: 20px;
  border-radius: 5px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #475569;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  opacity: 0;
  transition: all 0.12s;
}

.tpl-card:hover .tpl-quick-add {
  opacity: 1;
}

.tpl-quick-add:hover {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}

.cat-chip {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  background: #eff6ff;
  color: #1d4ed8;
}

.cat-chip.firewall {
  background: #fff7ed;
  color: #c2410c;
}
.cat-chip.router {
  background: #f0fdfa;
  color: #0f766e;
}
.cat-chip.server {
  background: #f1f5f9;
  color: #334155;
}
.cat-chip.storage {
  background: #f5f3ff;
  color: #6d28d9;
}
.cat-chip.accessory {
  background: #e0f2fe;
  color: #0369a1;
}
.cat-chip.other {
  background: #f8fafc;
  color: #475569;
}

.u-chip {
  font-size: 11px;
  color: #64748b;
}

.tpl-model {
  font-size: 12.5px;
  font-weight: 600;
  color: #0f172a;
}

.tpl-desc {
  font-size: 11px;
  color: #64748b;
  margin-top: 2px;
  line-height: 1.35;
}

.chassis-host {
  font-size: 12.5px;
  color: #0f172a;
}

.chassis-btns {
  display: flex;
  justify-content: space-between;
  margin-top: 6px;
  padding-top: 5px;
  border-top: 1px dashed #e2e8f0;
}

.empty-chassis {
  text-align: center;
  color: #94a3b8;
  font-size: 12px;
  padding: 28px 0;
}

.palette-footer {
  padding-top: 8px;
  border-top: 1px solid #f1f5f9;
  margin-top: 6px;
}

.center-workarea {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  min-width: 0;
}

.right-inspector {
  width: 296px;
  min-width: 296px;
  background: #ffffff;
  border-left: 1px solid var(--lt-border);
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.insp-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 10px 14px;
  border-bottom: 1px solid var(--lt-border);
  background: #f8fafc;
  font-size: 13px;
}

.insp-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
}

.insp-badge {
  font-size: 10.5px;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 5px;
  background: #eff6ff;
  color: #2563eb;
}

.insp-body {
  flex: 1;
  overflow-y: auto;
  padding: 12px 14px;
}

.insp-summary-card {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 10px 12px;
  margin-bottom: 14px;
}

.insp-host {
  font-size: 13.5px;
  font-weight: 700;
  color: #0f172a;
}

.insp-model {
  font-size: 11.5px;
  color: #64748b;
  margin: 2px 0 8px;
}

.insp-stat-row {
  display: flex;
  justify-content: space-between;
  font-size: 11.5px;
  margin-bottom: 4px;
}

.insp-stat-lbl {
  color: #64748b;
}

.insp-stat-val {
  font-weight: 600;
  color: #0f172a;
}

.insp-conflict-alert {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin-top: 8px;
  padding: 6px 8px;
  border-radius: 6px;
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #dc2626;
  font-size: 11.5px;
  line-height: 1.4;
}

.insp-section-title {
  font-size: 11.5px;
  font-weight: 600;
  color: #64748b;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  margin: 8px 0 8px;
  padding-bottom: 4px;
  border-bottom: 1px solid #f1f5f9;
}

.insp-form :deep(.n-form-item) {
  margin-bottom: 6px;
}

.insp-form :deep(.n-form-item-label) {
  padding-bottom: 2px;
  font-size: 12px;
  min-height: 20px;
}

.insp-footer {
  padding: 10px 14px;
  border-top: 1px solid var(--lt-border);
  background: #f8fafc;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.insp-secondary-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}
.insp-color-row {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
}
.insp-color-dot {
  width: 20px;
  height: 20px;
  border-radius: 50%;
  border: 2px solid #cbd5e1;
  cursor: pointer;
  padding: 0;
  transition: transform 0.12s, border-color 0.12s;
}
.insp-color-dot:hover {
  transform: scale(1.12);
}
.insp-color-dot.active {
  border-color: #f59e0b;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.35);
}
</style>
