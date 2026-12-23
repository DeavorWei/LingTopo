<template>
  <div
    ref="wrapperRef"
    class="canvas-wrapper"
    :class="{
      'preview-mode': isPreviewMode,
      'connect-cursor': interactionMode === 'connect',
      'box-select-cursor': interactionMode === 'box_select' && !spacePanActive,
      'select-frame-drag': interactionMode === 'select' && !spacePanActive,
      'space-pan-active': spacePanActive,
      'dark-stage': themeColors.isDark
    }"
    @dragover.prevent
    @drop="onDropToCanvas"
    @mousemove="onWrapperMouseMove"
    @mouseleave="onWrapperMouseLeave"
  >
    <!-- Normal flow keeps the tools below the HUD, including when its controls wrap. -->
    <div class="canvas-controls" :class="{ 'has-multi-selection': store.selectedDeviceIds.length >= 2 && !isPreviewMode }">
      <div class="canvas-hud-top">
        <div class="canvas-hud-left">
        <div class="hud-pill">
          <!-- Node Style Quick Toggle (#6 + D7) -->
          <n-tooltip trigger="hover" placement="bottom">
            <template #trigger>
              <n-button
                size="tiny"
                :type="prefs.nodeStyle === 'compact' ? 'primary' : 'default'"
                secondary
                @click="toggleNodeStyle"
              >
                <template #icon><Monitor :size="13" /></template>
                {{ prefs.nodeStyle === 'compact' ? '紧凑图标' : '经典卡片' }}
              </n-button>
            </template>
            切换「紧凑图标(信息外置)」或「经典设备卡片」风格
          </n-tooltip>

          <!-- Display Fields & Layer Settings Popover (#6 + D7 + D4) -->
          <n-popover trigger="click" placement="bottom-start" :width="300">
            <template #trigger>
              <n-button size="tiny" secondary>
                <template #icon><SlidersHorizontal :size="13" /></template>
                显示设置
              </n-button>
            </template>
            <div class="pop-section">
              <div class="pop-title-row">
                <span>节点外置信息字段</span>
                <div class="pop-preset-btns">
                  <button type="button" class="mini-chip" @click="applyFieldPreset('minimal')">极简</button>
                  <button type="button" class="mini-chip" @click="applyFieldPreset('standard')">标准</button>
                  <button type="button" class="mini-chip" @click="applyFieldPreset('full')">全量</button>
                </div>
              </div>
              <div class="pop-check-grid">
                <n-checkbox v-model:checked="prefs.labelFields.hostname" size="small">设备名称</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.model" size="small">设备型号</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.location" size="small">机柜/U位</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.ports" size="small">端口占用条</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.mgmt_ip" size="small">管理 IP</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.role" size="small">设备角色</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.tier" size="small">网络层级</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.status" size="small">状态角标</n-checkbox>
                <n-checkbox v-model:checked="prefs.labelFields.tags" size="small">设备标签</n-checkbox>
              </div>
              <div class="pop-divider"></div>
              <div class="pop-title-row"><span>线缆端口标号</span></div>
              <n-radio-group v-model:value="prefs.portLabelMode" size="small" style="width: 100%" aria-label="线缆端口标号显示模式">
                <n-radio-button value="all">全部显示</n-radio-button>
                <n-radio-button value="focus">选中/悬停</n-radio-button>
                <n-radio-button value="hidden">隐藏</n-radio-button>
              </n-radio-group>
              <div class="pop-divider"></div>
              <div class="pop-title-row"><span>画布视图与辅助图层</span></div>
              <div class="pop-toggle-list">
                <div class="pop-toggle-item">
                  <span>聚合平行多线</span>
                  <n-switch v-model:value="store.aggregateLinksMode" size="small" />
                </div>
                <div class="pop-toggle-item">
                  <span>区域 / 机房 / 层级框</span>
                  <n-switch v-model:value="prefs.showRoomFrames" size="small" />
                </div>
                <div class="pop-toggle-item">
                  <span>M-LAG / 堆叠高可用域框</span>
                  <n-switch v-model:value="prefs.showDomainFrames" size="small" />
                </div>
                <div class="pop-toggle-item">
                  <span>选中设备高亮邻居</span>
                  <n-switch v-model:value="prefs.neighborHighlight" size="small" />
                </div>
                <div class="pop-toggle-item">
                  <span>右下角导航小地图</span>
                  <n-switch v-model:value="prefs.showMiniMap" size="small" />
                </div>
              </div>
            </div>
          </n-popover>

          <!-- Canvas Background Theme & Grid Popover (#6) -->
          <n-popover trigger="click" placement="bottom-start" :width="268">
            <template #trigger>
              <n-button size="tiny" secondary>
                <template #icon><Palette :size="13" /></template>
                画布样式
              </n-button>
            </template>
            <div class="pop-section">
              <div class="pop-title-row"><span>画布底色主题</span></div>
              <div class="theme-grid">
                <button
                  v-for="t in themeOptions"
                  :key="t.id"
                  type="button"
                  class="theme-card-btn"
                  :class="{ active: prefs.canvasTheme === t.id }"
                  @click="prefs.canvasTheme = t.id"
                >
                  <span class="theme-swatch" :style="{ background: t.bg, borderColor: t.gridColor }"></span>
                  <span>{{ t.label }}</span>
                </button>
              </div>
              <div class="custom-bg-row">
                <span>自定义底色：</span>
                <input
                  v-model="prefs.customBgColor"
                  type="color"
                  class="color-picker-native"
                  @input="prefs.canvasTheme = 'custom'"
                />
                <code class="hex-lbl">{{ prefs.canvasTheme === 'custom' ? prefs.customBgColor : themeColors.bg }}</code>
              </div>
              <div class="pop-divider"></div>
              <div class="pop-title-row"><span>网格样式</span></div>
              <n-radio-group v-model:value="prefs.gridMode" size="small" style="width: 100%">
                <n-radio-button value="dot">点阵</n-radio-button>
                <n-radio-button value="mesh">方格</n-radio-button>
                <n-radio-button value="none">无网格</n-radio-button>
              </n-radio-group>
              <div class="pop-divider"></div>
              <div class="pop-title-row"><span>连线路由</span></div>
              <n-select v-model:value="prefs.edgeRouting.routerMode" size="small" :options="edgeRouterOptions" aria-label="连线路由模式" />
              <n-select v-model:value="prefs.edgeRouting.connectorMode" size="small" style="margin-top: 8px" :options="edgeConnectorOptions" aria-label="连线转角样式" />
              <div class="pop-toggle-item" style="margin-top: 8px"><span>避让第三方机房</span><n-switch v-model:value="prefs.edgeRouting.avoidThirdPartyRooms" size="small" /></div>
              <div class="pop-toggle-item"><span>跨机房干线汇总</span><n-switch v-model:value="prefs.edgeRouting.crossRoomTrunkBundling" size="small" /></div>
              <div class="pop-toggle-item"><span>干线最少物理链路</span><input v-model.number="prefs.edgeRouting.trunkMinLinkCount" class="pop-num-input tabular-nums" aria-label="干线最少物理链路" type="number" min="2" max="50" @change="prefs.edgeRouting = normalizeCanvasEdgeRoutingPrefs(prefs.edgeRouting)" /></div>
              <n-button v-if="prefs.collapsedFrameKeys.length" size="tiny" secondary @click="expandAllFrames">展开全部分组</n-button>
              <div class="pop-toggle-item" style="margin-top: 10px">
                <span>拖拽吸附网格 (16px)</span>
                <n-switch v-model:value="prefs.arrangePrefs.snapToGrid" size="small" />
              </div>
            </div>
          </n-popover>

          <n-button size="tiny" secondary :disabled="isPreviewMode" @click="openLinkColorRules">
            <template #icon><Paintbrush :size="13" /></template>
            链路染色
          </n-button>
          <div class="hud-sep"></div>
          <CanvasL2L3Bar
            :state="l2l3State"
            :vlan-trace="l2l3VlanTrace"
            @update:vlan-trace="(v) => (l2l3VlanTrace = v)"
            @change="applyL2L3CanvasOverlay"
            @pin-subnet="pinSubnetOnCanvas"
            @clear-pins="clearPinnedSubnets"
          />

          <div class="hud-sep"></div>

          <!-- Auto Layout Menu -->
          <n-dropdown trigger="click" :disabled="isPreviewMode" :options="layoutMenuOptions" @select="handleLayoutCommand">
            <n-button size="tiny" secondary type="primary" :disabled="isPreviewMode">
              <template #icon><Layers :size="13" /></template>
              自动排版
              <ChevronDown :size="12" style="margin-left: 3px" />
            </n-button>
          </n-dropdown>

          <CanvasArrangePopover
            v-model="prefs.arrangePrefs"
            v-model:show="arrangePopoverVisible"
            v-model:selected-uplink-id="selectedGridUplinkId"
            :disabled="isPreviewMode"
            :selected-count="selectedArrangeCount"
            :frame-count="arrangeFrameCount"
            :can-align-baselines="canAlignRoomBaselines"
            :uplink-candidates="selectedGridUplinkCandidates"
            @arrange="applySelectedSpacing"
            @grid="applySelectedGrid"
            @sample="sampleSelectedSpacing"
            @frames="applyFrameSpacing($event)"
            @baselines="applyRoomBaselines"
            @preview-start="startSpacingPreview"
            @preview="previewSelectedSpacing"
            @preview-end="finishSpacingPreview"
          />

          <n-button size="tiny" secondary :disabled="canvasDevicesCount === 0 || isPreviewMode" @click="openLayoutTransfer">套用布局</n-button>

          <!-- Saved Topology Views & Quick Switcher -->
          <n-popover
            v-model:show="layoutPopoverVisible"
            trigger="click"
            placement="bottom-start"
            :width="352"
          >
            <template #trigger>
              <n-button
                size="tiny"
                :type="activeCanvasLayout ? 'info' : 'default'"
                secondary
                class="layout-switcher-btn"
              >
                <template #icon><Bookmark :size="13" /></template>
                <span class="layout-btn-lbl">
                  {{ activeCanvasLayout ? `视图: ${truncateText(activeCanvasLayout.name, 10)}` : '拓扑视图' }}
                </span>
                <span v-if="store.canvasLayouts.length > 0" class="layout-count-pill tabular-nums">
                  {{ store.canvasLayouts.length }}
                </span>
                <ChevronDown :size="12" style="margin-left: 2px" />
              </n-button>
            </template>
            <div class="pop-section">
              <div class="pop-title-row">
                <span>拓扑视图与快速切换</span>
                <span v-if="store.canvasLayouts.length > 0" class="layout-pop-count tabular-nums">
                  共 {{ store.canvasLayouts.length }} 套
                </span>
              </div>
              <div class="layout-pop-hint">
                保存当前画布位置、标注与筛选条件，不影响全局画布样式、显示设置、设备台账与连线。
              </div>
              <div class="layout-pop-actions">
                <n-button size="tiny" type="primary" style="flex: 1" @click="openSaveLayoutModal()">
                  <template #icon><Plus :size="13" /></template>
                  保存当前拓扑
                </n-button>
                <n-button
                  v-if="activeCanvasLayout"
                  size="tiny"
                  secondary
                  type="info"
                  :loading="savingLayout"
                  @click="overwriteCanvasLayout(activeCanvasLayout)"
                >
                  <template #icon><Save :size="13" /></template>
                  更新「{{ truncateText(activeCanvasLayout.name, 8) }}」
                </n-button>
              </div>
              <div class="pop-divider"></div>
              <div v-if="store.canvasLayouts.length === 0" class="layout-empty">
                暂无已保存拓扑视图。调整好当前演示布局后点击上方「保存当前拓扑」即可快速切换。
              </div>
              <div v-else class="layout-list">
                <div
                  v-for="lay in store.canvasLayouts"
                  :key="lay.id"
                  class="layout-item"
                  :class="{ active: lay.id === store.activeCanvasLayoutId }"
                  @click="switchToCanvasLayout(lay)"
                >
                  <div class="layout-item-main">
                    <div class="layout-item-title-row">
                      <span class="layout-item-name">{{ lay.name }}</span>
                      <n-tag v-if="lay.id === store.activeCanvasLayoutId" size="tiny" type="info" :bordered="false">
                        当前
                      </n-tag>
                    </div>
                    <div v-if="lay.description" class="layout-item-desc">{{ lay.description }}</div>
                    <div class="layout-item-meta tabular-nums">
                      {{ lay.visible_device_count ?? lay.device_count }}/{{ lay.device_count }} 台可见 · {{ lay.filter_summary || '全部设备' }} · 更新于 {{ formatLayoutTime(lay.updated_at) }}
                    </div>
                  </div>
                  <div class="layout-item-actions" @click.stop>
                    <n-tooltip trigger="hover">
                      <template #trigger>
                        <n-button
                          size="tiny"
                          quaternary
                          type="info"
                          :loading="switchingLayoutId === lay.id"
                          @click="switchToCanvasLayout(lay)"
                        >
                          <template #icon><Check :size="13" /></template>
                        </n-button>
                      </template>
                      切换至此拓扑视图
                    </n-tooltip>
                    <n-tooltip trigger="hover">
                      <template #trigger>
                        <n-button size="tiny" quaternary @click="overwriteCanvasLayout(lay)">
                          <template #icon><Save :size="13" /></template>
                        </n-button>
                      </template>
                      用当前画布覆盖此视图
                    </n-tooltip>
                    <n-tooltip trigger="hover">
                      <template #trigger>
                        <n-button size="tiny" quaternary @click="openEditLayoutModal(lay)">
                          <template #icon><Pencil :size="13" /></template>
                        </n-button>
                      </template>
                      重命名 / 编辑说明
                    </n-tooltip>
                    <n-tooltip trigger="hover">
                      <template #trigger>
                        <n-button size="tiny" quaternary type="error" @click="confirmDeleteLayout(lay)">
                          <template #icon><Trash2 :size="13" /></template>
                        </n-button>
                      </template>
                      删除此视图
                    </n-tooltip>
                  </div>
                </div>
              </div>
            </div>
          </n-popover>

          <n-popover trigger="click" placement="bottom-start" :width="380">
            <template #trigger>
              <n-button size="tiny" secondary :type="prefs.filter.enabled ? 'primary' : 'default'">
                筛选 {{ canvasDevicesCount }}/{{ totalCanvasDevicesCount }}
              </n-button>
            </template>
            <div class="pop-section canvas-filter-panel">
              <div class="pop-title-row"><span>当前画布筛选</span><n-switch v-model:value="prefs.filter.enabled" size="small" /></div>
              <small class="canvas-filter-desc">隐藏的设备仍在台账中；关闭筛选会暂时绕过设备与链路规则，手动隐藏除外。</small>
              <div class="canvas-filter-actions">
                <n-button size="tiny" secondary @click="resetCanvasFilter">清除筛选</n-button>
                <n-button size="tiny" secondary @click="restoreCanvasHidden">恢复手动隐藏</n-button>
              </div>
              <div class="pop-divider"></div>
              <div class="canvas-filter-tag-header">
                <div class="canvas-filter-label-group">
                  <label class="canvas-filter-label">设备标签</label>
                  <span v-if="prefs.filter.tags.length > 0" class="canvas-filter-mode-chip">{{ formatTagFilterMode(prefs.filter.tagMode) }}</span>
                </div>
                <n-button size="tiny" quaternary @click="tagManagerVisible = true">管理标签</n-button>
              </div>
              <DeviceTagFilter @update:model-value="enableCanvasRules" @update:mode="enableCanvasRules" v-model="prefs.filter.tags" v-model:mode="prefs.filter.tagMode" :options="filterTagOptions" />
              <n-checkbox v-model:checked="prefs.filter.includeUntagged" @update:checked="enableCanvasRules" size="small">同时包含未打标签</n-checkbox>
              <label class="canvas-filter-label">区域 / 机房 / 层级 / 类别 / 形态 / 状态 / 角色</label>
              <div class="canvas-filter-grid">
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.regions" multiple clearable :max-tag-count="1" size="small" placeholder="区域" :options="filterOptions('region')" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.rooms" multiple clearable :max-tag-count="1" size="small" placeholder="机房" :options="filterOptions('room')" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.tiers" multiple clearable :max-tag-count="1" size="small" placeholder="层级" :options="filterOptions('tier')" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.categories" multiple clearable :max-tag-count="1" size="small" placeholder="类别" :options="filterOptions('category')" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.formFactors" multiple clearable :max-tag-count="1" size="small" placeholder="形态" :options="formFactorOptions" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.statuses" multiple clearable :max-tag-count="1" size="small" placeholder="状态" :options="statusOptions" />
                <n-select @update:value="enableCanvasRules" v-model:value="prefs.filter.roles" multiple clearable :max-tag-count="1" size="small" placeholder="角色" :options="filterOptions('role')" class="canvas-filter-grid-wide" />
              </div>
              <n-input @update:value="enableCanvasRules" v-model:value="prefs.filter.keyword" size="small" clearable placeholder="名称 / 管理 IP / 型号 / 机柜" />
              <div class="pop-divider"></div>
              <div class="pop-title-row">
                <div class="canvas-filter-label-group">
                  <span>链路标签筛选</span>
                  <span v-if="prefs.filter.linkTags.length > 0" class="canvas-filter-mode-chip">{{ formatTagFilterMode(prefs.filter.linkTagMode) }}</span>
                </div>
                <small class="canvas-filter-hint">只筛连线，不隐藏设备</small>
              </div>
              <DeviceTagFilter
                @update:model-value="enableCanvasRules"
                @update:mode="enableCanvasRules"
                v-model="prefs.filter.linkTags"
                v-model:mode="prefs.filter.linkTagMode"
                :options="canvasLinkTagFilterOptions"
                :use-project-colors="false"
                placeholder="按链路标签筛选连线"
              />
              <div class="canvas-filter-meta tabular-nums">
                <span>当前显示 {{ visibleCanvasLinkCount }} / {{ totalCanvasLinkCount }} 条链路</span>
                <span>手动隐藏 {{ prefs.filter.pinnedHiddenIds.length }} · 强制显示 {{ prefs.filter.pinnedVisibleIds.length }}</span>
              </div>
            </div>
          </n-popover>
        </div>

        <div class="canvas-view-bar-row">
          <div
            class="canvas-view-bar"
            :class="{ reordering: !!viewChipDraggingId }"
            @mousedown.stop
            @click.stop
            @pointermove="onViewBarPointerMove"
            @pointerup="onViewBarPointerUp"
            @pointercancel="onViewBarPointerCancel"
            @mousemove="onViewBarPointerMove"
            @mouseup="onViewBarPointerUp"
          >
            <button type="button" class="canvas-view-chip" :class="{ active: !activeCanvasLayout }" :disabled="!!switchingLayoutId || savingLayout" @click="switchToRealtimeView()">全部 / 实时</button>
            <template v-for="(lay, index) in renderedCanvasLayouts" :key="lay.id">
              <span
                v-if="lay.id === viewChipDraggingId"
                class="canvas-view-chip-placeholder"
                :data-layout-placeholder="lay.id"
                :style="viewChipPlaceholderStyle"
                aria-hidden="true"
              ></span>
              <button
                v-else
                type="button"
                class="canvas-view-chip"
                :class="{ active: lay.id === store.activeCanvasLayoutId }"
                :disabled="!!switchingLayoutId"
                :data-layout-id="lay.id"
                :data-layout-index="index"
                :title="`点击切换「${lay.name}」；长按拖拽调整显示顺序`"
                @pointerdown="startViewChipPress(lay, index, $event)"
                @pointerenter="onViewChipPointerEnter(index)"
                @pointermove="onViewBarPointerMove"
                @pointerup="onViewBarPointerUp"
                @pointercancel="onViewBarPointerCancel"
                @mousedown="startViewChipPress(lay, index, $event)"
                @mousemove="onViewBarPointerMove"
                @mouseup="onViewBarPointerUp"
                @click="onViewChipClick(lay)"
              >
                {{ lay.name }} <span>{{ lay.visible_device_count ?? lay.device_count }}</span>
              </button>
            </template>
            <span v-if="canvasViewDirty" class="canvas-view-dirty">未保存更改</span>
            <n-button size="tiny" @click="openSaveLayoutModal">保存为新视图</n-button>
            <n-button v-if="activeCanvasLayout" size="tiny" :loading="savingLayout" @click="overwriteCanvasLayout(activeCanvasLayout)">更新当前视图</n-button>
            <button
              v-if="hasOverflowCanvasLayouts"
              type="button"
              class="canvas-view-toggle-btn"
              :aria-expanded="viewBarExpanded"
              :title="viewBarExpanded ? '收起视图标签（仅显示前 3 个）' : `展开全部 ${store.canvasLayouts.length} 个已保存视图`"
              @click="toggleViewBarExpanded"
            >
              <ChevronUp v-if="viewBarExpanded" :size="12" />
              <ChevronDown v-else :size="12" />
              <span>{{ viewBarExpanded ? '收起' : `展开 +${store.canvasLayouts.length - VIEW_BAR_COLLAPSED_COUNT}` }}</span>
            </button>
          </div>
        </div>
        </div>

        <!-- Right HUD: Search, Save Status, Undo/Redo, Zoom + link color legend -->
        <div class="canvas-hud-right">
        <div class="hud-pill">
          <span v-if="saveStatus !== 'idle'" class="save-status-chip" :class="saveStatus">
            {{ saveStatus === 'saving' ? '正在保存位置...' : '位置已保存' }}
          </span>
          <n-select
            ref="searchSelectRef"
            :value="null"
            :options="searchDeviceOptions"
            filterable
            clearable
            size="tiny"
            placeholder="定位设备 (Ctrl+F)"
            class="hud-search-select"
            @update:value="onSearchSelectDevice"
          >
            <template #arrow><Search :size="12" /></template>
          </n-select>

          <div class="hud-sep"></div>

          <n-button-group size="tiny">
            <n-tooltip trigger="hover">
              <template #trigger>
                <n-button :disabled="!canUndo || isPreviewMode" @click="doUndo">
                  <template #icon><Undo2 :size="13" /></template>
                </n-button>
              </template>
              撤销拖拽移动 (Ctrl+Z)
            </n-tooltip>
            <n-tooltip trigger="hover">
              <template #trigger>
                <n-button :disabled="!canRedo || isPreviewMode" @click="doRedo">
                  <template #icon><Redo2 :size="13" /></template>
                </n-button>
              </template>
              重做移动 (Ctrl+Shift+Z)
            </n-tooltip>
          </n-button-group>

          <n-button-group size="tiny">
            <n-tooltip trigger="hover">
              <template #trigger>
                <n-button @click="zoomBy(-0.15)">
                  <template #icon><ZoomOut :size="14" /></template>
                </n-button>
              </template>
              缩小画布
            </n-tooltip>
            <n-button @click="fitView">
              <template #icon><Maximize2 :size="13" /></template>
              自适应
            </n-button>
            <n-tooltip trigger="hover">
              <template #trigger>
                <n-button @click="zoomBy(0.15)">
                  <template #icon><ZoomIn :size="14" /></template>
                </n-button>
              </template>
              放大画布
            </n-tooltip>
          </n-button-group>
        </div>
        <div
          v-if="linkLegendItems.length"
          class="link-legend-card"
          data-testid="link-legend"
          :style="{ background: linkLegendPalette.background, borderColor: linkLegendPalette.border, color: linkLegendPalette.text }"
        >
          <div class="link-legend-head">
            <span>链路图例</span>
            <n-button v-if="!isPreviewMode" text size="tiny" @click="openLinkColorRules">管理</n-button>
          </div>
          <div class="link-legend-items">
            <div v-for="item in linkLegendItems" :key="item.key" class="link-legend-item">
              <i class="link-legend-sample" :style="{ backgroundColor: item.color }"></i>
              <span>{{ item.label }}</span>
            </div>
          </div>
        </div>
        </div>

      </div>

      <div class="canvas-interaction-controls">
        <!-- Left Floating Tool Strip -->
        <div class="canvas-tool-strip">
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button
                data-tool-mode="preview"
                class="tool-btn"
                :class="{ active: interactionMode === 'preview' }"
                @click="setInteractionMode('preview')"
              >
                <Eye :size="16" />
                <span>预览</span>
              </button>
            </template>
            预览模式：禁止拖拽与修改画布，保留悬停高亮、平移缩放及点击查看/右侧面板编辑
          </n-tooltip>
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button
                data-tool-mode="select"
                class="tool-btn"
                :class="{ active: interactionMode === 'select', 'temp-hand': interactionMode === 'select' && spacePanActive }"
                @click="setInteractionMode('select')"
              >
                <Hand v-if="interactionMode === 'select' && spacePanActive" :size="16" />
                <MousePointer2 v-else :size="16" />
                <span>{{ interactionMode === 'select' && spacePanActive ? '抓手' : '选择' }}</span>
              </button>
            </template>
            选择与拖拽节点/区域/机房框（按住 Space 空格键可临时抓手拖动画布）(Esc)
          </n-tooltip>
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button
                data-tool-mode="box_select"
                class="tool-btn"
                :class="{ active: interactionMode === 'box_select', 'temp-hand': interactionMode === 'box_select' && spacePanActive }"
                @click="setInteractionMode(interactionMode === 'box_select' ? 'select' : 'box_select')"
              >
                <Hand v-if="interactionMode === 'box_select' && spacePanActive" :size="16" />
                <BoxSelect v-else :size="16" />
                <span>{{ interactionMode === 'box_select' && spacePanActive ? '抓手' : '框选' }}</span>
              </button>
            </template>
            拉框多选设备（按住 Space 空格键可临时抓手拖动画布）
          </n-tooltip>
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button
                data-tool-mode="connect"
                class="tool-btn"
                :class="{ active: interactionMode === 'connect' }"
                @click="setInteractionMode(interactionMode === 'connect' ? 'select' : 'connect')"
              >
                <Cable :size="16" />
                <span>连线</span>
              </button>
            </template>
            点击设备选择端口并创建连线
          </n-tooltip>
          <div class="strip-sep"></div>
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button class="tool-btn" :disabled="isPreviewMode" @click="openNewAnnotationModal('text')">
                <StickyNote :size="16" />
                <span>标注</span>
              </button>
            </template>
            {{ isPreviewMode ? '预览模式下不可添加标注' : '添加文字标注或说明框（不计入 BOM）' }}
          </n-tooltip>
          <n-tooltip placement="right" trigger="hover">
            <template #trigger>
              <button class="tool-btn" :disabled="isPreviewMode" @click="openNewAnnotationModal('cloud')">
                <Cloud :size="16" />
                <span>外部</span>
              </button>
            </template>
            {{ isPreviewMode ? '预览模式下不可添加外部节点' : '添加云端 / 互联网 / 客户现网外部示意节点' }}
          </n-tooltip>
        </div>

        <div class="canvas-interaction-status">
          <!-- Connect Mode Status Banner -->
          <div v-if="interactionMode === 'connect'" class="connect-mode-banner">
            <template v-if="!pendingSrc">
              <span>连线模式：请点击 <strong>源设备</strong> 选择起始端口</span>
            </template>
            <template v-else>
              <span>
                已选源端：<strong>{{ pendingSrc.hostname }}</strong> (<code>{{ pendingSrc.portName }}</code>) →
                请点击 <strong>目标设备</strong> 选择对端端口
              </span>
            </template>
            <n-button text size="tiny" style="color: #93c5fd; margin-left: 10px" @click="cancelConnectFlow(true)">
              取消 (Esc)
            </n-button>
          </div>
          <!-- Floating Link Detail Card on Edge Hover -->
          <div
            v-if="showHoverLinkCard"
            class="hover-link-detail-card"
            data-testid="hover-link-detail-card"
            role="status"
          >
            <div class="hover-link-card-head">
              <div class="hover-link-card-title">
                <span>链路明细</span>
                <span v-if="hoveredEdgeLinks.length > 1" class="hover-link-count">共 {{ hoveredEdgeLinks.length }} 条</span>
              </div>
              <span class="hover-link-card-hint">{{ isPreviewMode ? '预览模式' : '单击编辑 · 按 Del 删除' }}</span>
            </div>
            <div class="hover-link-table-wrap">
              <table class="hover-link-table">
                <thead>
                  <tr>
                    <th>源设备</th>
                    <th>源端口</th>
                    <th>源端模块</th>
                    <th>目的设备</th>
                    <th>目的端口</th>
                    <th>目的端模块</th>
                    <th>用途</th>
                    <th>逻辑组</th>
                    <th>线缆类型</th>
                    <th>标签</th>
                    <th>长度(m)</th>
                    <th>备注</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="lnk in hoveredEdgeLinks" :key="lnk.id">
                    <td class="hl-strong">{{ lnk.src_hostname }}</td>
                    <td><code>{{ lnk.src_port_name }}</code></td>
                    <td class="hl-module">{{ formatLinkEndpointModule(lnk, 'src') }}</td>
                    <td class="hl-strong">{{ lnk.dst_hostname }}</td>
                    <td><code>{{ lnk.dst_port_name }}</code></td>
                    <td class="hl-module">{{ formatLinkEndpointModule(lnk, 'dst') }}</td>
                    <td><span class="hl-usage-chip">{{ lnk.link_usage }}</span></td>
                    <td>{{ lnk.link_group || '-' }}</td>
                    <td class="hl-fiber">{{ lnk.fiber_type || '-' }}</td>
                    <td class="hl-tags">{{ (lnk.tags || []).join('、') || '-' }}</td>
                    <td class="hl-center">{{ lnk.cable_length !== null ? `${lnk.cable_length}m` : '未填' }}</td>
                    <td class="hl-remark">{{ lnk.remark?.trim() || '-' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <div v-if="initialGraphPending" class="canvas-building-pill" role="status" aria-live="polite">
            <span class="cbp-spinner" aria-hidden="true"></span>
            <span>正在绘制拓扑画布...</span>
          </div>
        </div>
      </div>
    </div>

    <!-- Multi-Select Floating Action Bar (D2 + #6 Node Color) -->
    <div v-if="store.selectedDeviceIds.length >= 2 && !isPreviewMode" class="multi-select-bar" @mousedown.stop @click.stop>
      <span class="ms-count">已选中 <strong>{{ store.selectedDeviceIds.length }}</strong> 台设备</span>
      <n-button size="tiny" @click="openBatchTagModal('append')">追加标签</n-button>
      <n-button size="tiny" @click="openBatchTagModal('remove')">移除标签</n-button>
      <n-button size="tiny" @click="hideCanvasDevices(store.selectedDeviceIds)">在当前视图隐藏</n-button>
      <div class="hud-sep"></div>
      <n-button-group size="tiny">
        <n-button title="左对齐" @click="alignSelectedNodes('left')">左对齐</n-button>
        <n-button title="水平居中对齐" @click="alignSelectedNodes('centerH')">水平居中</n-button>
        <n-button title="右对齐" @click="alignSelectedNodes('right')">右对齐</n-button>
        <n-button title="顶对齐" @click="alignSelectedNodes('top')">顶对齐</n-button>
        <n-button title="垂直居中对齐" @click="alignSelectedNodes('centerV')">垂直居中</n-button>
        <n-button title="底对齐" @click="alignSelectedNodes('bottom')">底对齐</n-button>
      </n-button-group>
      <n-button-group size="tiny">
        <n-button :disabled="selectedArrangeCount < 2" @click="applySelectedSpacing('h')">水平定距 {{ prefs.arrangePrefs.horizontalValue }}px</n-button>
        <n-button :disabled="selectedArrangeCount < 2" @click="applySelectedSpacing('v')">垂直定距 {{ prefs.arrangePrefs.verticalValue }}px</n-button>
        <n-button @click="arrangePopoverVisible = !arrangePopoverVisible">间距与矩阵</n-button>
      </n-button-group>
      <div class="hud-sep"></div>
      <n-popover trigger="click" placement="bottom">
        <template #trigger>
          <n-button size="tiny" secondary>
            <template #icon><Palette :size="12" /></template>
            改底色
          </n-button>
        </template>
        <div class="batch-color-grid">
          <button
            v-for="p in NODE_COLOR_PRESETS"
            :key="p.label"
            type="button"
            class="batch-color-btn"
            :style="{ background: p.preview }"
            :title="p.label"
            @click="applyBatchDeviceColor(p.value)"
          />
        </div>
      </n-popover>
      <n-button size="tiny" secondary @click="cloneSelectedDevices">
        <template #icon><Copy :size="12" /></template>
        复制
      </n-button>
      <n-button size="tiny" secondary type="error" @click="removeSelectedFromCanvas">
        <template #icon><Trash2 :size="12" /></template>
        移出画布
      </n-button>
    </div>

    <div ref="containerRef" class="x6-stage"></div>

    <!-- Interactive SVG MiniMap (D6) -->
    <div v-if="prefs.showMiniMap && !initialGraphPending && canvasDevicesCount > 0" ref="miniMapWrapRef" class="canvas-minimap" @mousedown="onMiniMapMouseDown">
      <svg ref="miniMapSvgRef" :viewBox="miniMapBaseViewBox" class="minimap-svg">
        <rect
          v-for="item in miniMapNodes.items"
          :key="item.id"
          :x="item.x"
          :y="item.y"
          :width="item.w"
          :height="item.h"
          :rx="4"
          :fill="item.selected ? '#f59e0b' : item.color"
          opacity="0.85"
        />
      </svg>
      <div ref="miniMapVpBoxRef" class="minimap-vp-box" style="display: none"></div>
      <span class="minimap-badge">小地图</span>
    </div>

    <!-- Preview / Box-Select & Temporary Space-Pan Mode Status Hint -->
    <div v-if="interactionMode === 'preview' || interactionMode === 'box_select' || (interactionMode === 'select' && spacePanActive)" class="box-select-hint" :class="{ panning: spacePanActive }">
      <Eye v-if="interactionMode === 'preview'" :size="13" />
      <Hand v-else-if="spacePanActive" :size="13" />
      <BoxSelect v-else :size="13" />
      <span v-if="interactionMode === 'preview'">预览模式：可平移、缩放、悬停高亮与点击查看设备，已禁止拖拽修改画布</span>
      <span v-else-if="spacePanActive">
        临时抓手模式：拖动画布调整视图，松开 <kbd>Space</kbd> 恢复{{ interactionMode === 'box_select' ? '框选' : '选择' }}
      </span>
      <span v-else>框选模式：拖动画框多选，按住 <kbd>Space</kbd> 临时抓手拖动画布</span>
    </div>

    <!-- Live Rubber-band Preview Line while pending source port -->
    <svg v-if="rubberBandLine" class="connect-preview-overlay">
      <line
        :x1="rubberBandLine.x1"
        :y1="rubberBandLine.y1"
        :x2="rubberBandLine.x2"
        :y2="rubberBandLine.y2"
        :stroke="rubberBandLine.stroke"
        :stroke-width="rubberBandLine.snapped ? 2.6 : 2"
        stroke-dasharray="6 4"
      />
      <circle :cx="rubberBandLine.x1" :cy="rubberBandLine.y1" r="3.5" fill="#f59e0b" />
      <circle
        v-if="rubberBandLine.snapped"
        :cx="rubberBandLine.x2"
        :cy="rubberBandLine.y2"
        r="9"
        fill="none"
        :stroke="rubberBandLine.stroke"
        stroke-width="1.5"
        opacity="0.6"
      />
      <circle :cx="rubberBandLine.x2" :cy="rubberBandLine.y2" :r="rubberBandLine.snapped ? 5 : 3.5" :fill="rubberBandLine.stroke" />
    </svg>

    <!-- Connect Mode Device Hover Highlight Pill -->
    <div
      v-if="connectHoverHint"
      class="connect-hover-hint"
      :class="[connectHoverHint.tone, { below: connectHoverHint.placeBelow }]"
      :style="{ left: `${connectHoverHint.x}px`, top: `${connectHoverHint.y}px` }"
    >
      <span class="chh-dot"></span>
      <span class="chh-host">{{ connectHoverHint.hostname }}</span>
      <span class="chh-meta">{{ connectHoverHint.portText }}</span>
      <span class="chh-action">{{ connectHoverHint.actionText }}</span>
    </div>

    <!-- Sleek Dark Floating On-Canvas Port Picker -->
    <div
      v-if="portPicker.visible"
      class="canvas-port-picker"
      :style="{ left: `${portPicker.x}px`, top: `${portPicker.y}px` }"
      @mousedown.stop
      @click.stop
    >
      <div class="pp-header">
        <span class="pp-title">
          {{ portPicker.hostname }} · {{ portPicker.step === 'src' ? '选择源接口' : '选择对端接口' }}
        </span>
        <button class="pp-close" title="关闭" @click="closePortPicker">
          <X :size="14" />
        </button>
      </div>
      <div v-if="portPicker.ports.length > 10" class="pp-search">
        <input
          v-model="portPicker.keyword"
          type="text"
          class="pp-search-input"
          placeholder="筛选接口名 / 速率..."
        />
      </div>
      <div v-if="portPicker.loading" class="pp-loading">加载接口列表...</div>
      <div v-else-if="filteredPickerPorts.length === 0" class="pp-empty">暂无匹配接口</div>
      <div v-else class="pp-list">
        <div
          v-for="p in filteredPickerPorts"
          :key="p.id"
          class="pp-item"
          :class="{ disabled: !!p.occupied_link_id }"
          @click="onSelectPortFromPicker(p)"
        >
          <span class="pp-port-left">
            <svg class="pp-jack-icon" viewBox="0 0 16 16" width="14" height="14">
              <rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.3" />
              <rect x="4" y="4.5" width="8" height="4.5" fill="currentColor" opacity="0.85" />
              <rect x="5.8" y="9" width="4.4" height="2.3" fill="currentColor" opacity="0.85" />
            </svg>
            <span class="pp-port-name">{{ p.port_name }}</span>
          </span>
          <span v-if="p.occupied_link_id" class="pp-occ">已占</span>
          <span v-else class="pp-rate">{{ p.port_rate }}</span>
        </div>
      </div>
    </div>

    <!-- D8 Right-Click Context Menu -->
    <div
      v-if="ctxMenu.visible"
      class="canvas-ctx-menu"
      :style="{ left: `${ctxMenu.x}px`, top: `${ctxMenu.y}px` }"
      @mousedown.stop
      @click.stop
    >
      <template v-if="ctxMenu.kind === 'device' && ctxDevice">
        <div class="ctx-header">{{ ctxDevice.hostname }}</div>
        <template v-if="isPreviewMode">
          <button class="ctx-item" @click="ctxAction('edit')">查看设备属性</button>
          <button class="ctx-item" @click="ctxAction('port_panel')">端口面板视图</button>
          <button v-if="ctxDevice.form_factor === 'chassis'" class="ctx-item" @click="ctxAction('chassis')">配置槽位板卡</button>
        </template>
        <template v-else>
          <button class="ctx-item" @click="ctxAction('connect')">发起连线</button>
          <button class="ctx-item" @click="ctxAction('port_panel')">端口面板视图</button>
          <button class="ctx-item" @click="ctxAction('edit')">编辑设备属性</button>
          <button v-if="ctxDevice.form_factor === 'chassis'" class="ctx-item" @click="ctxAction('chassis')">配置槽位板卡</button>
          <button class="ctx-item" @click="ctxAction('change_template')">更换设备型号</button>
          <button class="ctx-item" @click="ctxAction('clone')">复制设备 (Ctrl+D)</button>
          <div class="ctx-sub-label">节点底色：</div>
          <div class="ctx-color-strip">
            <button
              v-for="p in NODE_COLOR_PRESETS.slice(0, 7)"
              :key="p.label"
              class="ctx-color-dot"
              :style="{ background: p.preview }"
              :title="p.label"
              @click="ctxSetColor(p.value)"
            />
          </div>
          <div class="ctx-sep"></div>
          <button class="ctx-item" @click="selectCanvasConnected(ctxDevice.id)">选中当前可见连通域</button>
          <button class="ctx-item" @click="hideCanvasDevices([ctxDevice.id])">在当前视图隐藏</button>
          <button class="ctx-item" @click="ctxAction('remove_canvas')">从画布移除（保留台账）</button>
          <button class="ctx-item danger" @click="ctxAction('delete_device')">删除设备（移入回收站）</button>
        </template>
      </template>

      <template v-else-if="ctxMenu.kind === 'frame'">
        <div class="ctx-header">{{ contextArrangeFrameTitle }}</div>
        <button class="ctx-item" @click="selectContextFrameMembers">选中本框全部设备</button>
        <button class="ctx-item" @click="arrangeContextFrameMembers">框内设备按当前定距排成矩阵</button>
        <button class="ctx-item" @click="applyFrameSpacing('h', graph?.getCellById(ctxMenu.targetId)?.getData()?.frameKind); closeContextMenu()">与其他同级框顶对齐并水平定距</button>
      </template>

      <template v-else-if="ctxMenu.kind === 'annotation' && ctxAnnotation">
        <div class="ctx-header">{{ ctxAnnotation.title || '画布标注' }}</div>
        <button class="ctx-item" @click="ctxEditAnnotation">编辑标注属性</button>
        <button class="ctx-item danger" @click="ctxDeleteAnnotation">删除标注</button>
      </template>

      <template v-else>
        <template v-if="!isPreviewMode">
          <button class="ctx-item" @click="ctxAddAnnotationAt('text')">在此添加文字标注</button>
          <button class="ctx-item" @click="ctxAddAnnotationAt('box')">在此添加区域说明框</button>
          <button class="ctx-item" @click="ctxAddAnnotationAt('cloud')">在此添加外部云/现网节点</button>
          <div class="ctx-sep"></div>
        </template>
        <button class="ctx-item" @click="fitView(); closeContextMenu()">自适应全图视角</button>
      </template>
    </div>

    <div v-if="!store.loadingProject && !initialGraphPending && canvasDevicesCount === 0 && visibleAnnotations.length === 0" class="canvas-empty-hint">
      <h3>拓扑画布尚无设备</h3>
      <p>从左侧【标准/自建设备】拖拽或双击设备添加到此画布，或点击顶部【Excel 导入】批量生成。</p>
      <p class="sub">规划还原：先录入设备台账后，可点击顶部「连线表还原拓扑」按连线表一键生成全网连线与分层拓扑。</p>
      <p class="sub">快捷视图：上方支持一键切换「紧凑图标 / 经典卡片」与画布底色主题，左侧「标注/外部」可添加云网示意。</p>
    </div>

    <!-- Save / Rename Topology View Modal -->
    <n-modal
      v-model:show="layoutModalVisible"
      preset="card"
      :title="layoutModalMode === 'edit' ? '编辑拓扑视图信息' : '保存当前拓扑视图'"
      style="width: min(460px, 92vw)"
      :mask-closable="false"
    >
      <div class="layout-form">
        <div class="layout-field">
          <label class="layout-label">视图名称 <span style="color: #ef4444">*</span></label>
          <n-input
            v-model:value="layoutForm.name"
            placeholder="如：核心骨干演示视图 / 全网机房视图"
            maxlength="64"
            autofocus
            @keyup.enter="submitLayoutModal"
          />
        </div>
        <div class="layout-field">
          <label class="layout-label">演示场景说明（选填）</label>
          <n-input
            v-model:value="layoutForm.description"
            type="textarea"
            :rows="2"
            placeholder="记录该拓扑视图对应的演示重点、受众或展示范围"
          />
        </div>
      </div>
      <template #footer>
        <div style="display: flex; justify-content: flex-end; gap: 8px">
          <n-button @click="layoutModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingLayout" @click="submitLayoutModal">
            {{ layoutModalMode === 'edit' ? '保存修改' : '保存当前拓扑' }}
          </n-button>
        </div>
      </template>
    </n-modal>

    <!-- Centered Link Bundle Details Modal (preview: read-only, content-adaptive width) -->
    <n-modal
      v-model:show="bundleDialogVisible"
      preset="card"
      :class="['bundle-detail-modal', isPreviewMode ? 'bundle-detail-modal--preview' : '']"
      :style="bundleDialogStyle"
      data-testid="bundle-detail-modal"
    >
      <template #header>
        <div v-if="isPreviewMode" class="lp-header">
          <span class="lp-header-icon" aria-hidden="true"><Cable :size="17" /></span>
          <div class="lp-header-copy">
            <div class="lp-header-title">
              <span>链路明细</span>
              <span class="lp-readonly-badge"><Eye :size="11" />只读预览</span>
            </div>
            <div class="lp-header-sub">
              共 <strong>{{ activeBundleLinks.length }}</strong> 条物理端口连线
            </div>
          </div>
        </div>
        <span v-else>链路明细</span>
      </template>
      <span v-if="isPreviewMode" class="lp-top-accent" aria-hidden="true"></span>
      <div v-if="isPreviewMode" class="lp-dialog-body">
        <div class="lp-table-wrap" data-testid="bundle-preview-table-wrap">
          <table class="lp-table" data-testid="bundle-preview-table">
            <thead>
              <tr>
                <th class="lp-th lp-th-src">源设备</th>
                <th class="lp-th lp-th-src">源端口</th>
                <th class="lp-th lp-th-src lp-col-end">源端模块</th>
                <th class="lp-th lp-th-dst">目的设备</th>
                <th class="lp-th lp-th-dst">目的端口</th>
                <th class="lp-th lp-th-dst lp-col-end">目的端模块</th>
                <th class="lp-th">用途</th>
                <th class="lp-th">逻辑组</th>
                <th class="lp-th">线缆类型</th>
                <th class="lp-th">标签</th>
                <th class="lp-th lp-th-center">长度(m)</th>
                <th class="lp-th">备注</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="lnk in activeBundleLinks" :key="lnk.id" class="lp-row">
                <td class="lp-td lp-strong">
                  <span class="lp-ellipsis lp-host" :title="lnk.src_hostname">{{ lnk.src_hostname }}</span>
                </td>
                <td class="lp-td">
                  <code class="lp-port">{{ lnk.src_port_name }}</code>
                </td>
                <td class="lp-td lp-col-end">
                  <span
                    class="lp-ellipsis lp-module"
                    :title="formatLinkEndpointModule(lnk, 'src')"
                  >{{ formatLinkEndpointModule(lnk, 'src') }}</span>
                </td>
                <td class="lp-td lp-strong">
                  <span class="lp-ellipsis lp-host" :title="lnk.dst_hostname">{{ lnk.dst_hostname }}</span>
                </td>
                <td class="lp-td">
                  <code class="lp-port">{{ lnk.dst_port_name }}</code>
                </td>
                <td class="lp-td lp-col-end">
                  <span
                    class="lp-ellipsis lp-module"
                    :title="formatLinkEndpointModule(lnk, 'dst')"
                  >{{ formatLinkEndpointModule(lnk, 'dst') }}</span>
                </td>
                <td class="lp-td">
                  <span class="lp-usage" :class="`lp-usage--${linkUsageTone(lnk.link_usage)}`">{{ lnk.link_usage }}</span>
                </td>
                <td class="lp-td">
                  <span class="lp-ellipsis lp-group" :title="lnk.link_group || ''">{{ lnk.link_group || '-' }}</span>
                </td>
                <td class="lp-td">
                  <span class="lp-ellipsis lp-fiber" :title="lnk.fiber_type || ''">{{ lnk.fiber_type || '-' }}</span>
                </td>
                <td class="lp-td">
                  <span class="lp-ellipsis lp-tags" :title="(lnk.tags || []).join('、')">{{ (lnk.tags || []).join('、') || '-' }}</span>
                </td>
                <td class="lp-td lp-td-center">
                  <span class="lp-length" :class="{ 'lp-length--empty': lnk.cable_length === null }">{{
                    lnk.cable_length !== null ? `${lnk.cable_length}m` : '未填'
                  }}</span>
                </td>
                <td class="lp-td">
                  <span class="lp-ellipsis lp-remark" :title="lnk.remark?.trim() || ''">{{ lnk.remark?.trim() || '-' }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
      <template v-else>
        <div class="bundle-bar">
          <span>共包含 <strong>{{ activeBundleLinks.length }}</strong> 条物理端口连线</span>
          <n-button
            v-if="activeBundlePair"
            type="primary"
            size="small"
            @click="addMoreLinksBetweenPair"
          >
            <template #icon><Plus :size="14" /></template>
            在这两台设备间继续添加连线
          </n-button>
        </div>
        <n-data-table
          class="bundle-detail-table"
          :columns="bundleColumns"
          :data="activeBundleLinks"
          :row-key="(r: ProjectLink) => r.id"
          size="small"
          :bordered="true"
          :single-line="false"
          :scroll-x="1000"
          max-height="420"
          style="margin-top: 12px"
        />
      </template>
    </n-modal>

    <n-modal v-model:show="batchTagModalVisible" preset="card" :title="batchTagMode === 'append' ? '给所选设备追加标签' : '从所选设备移除标签'" style="width: 440px; max-width: 90vw">
      <DeviceTagInput v-model="batchTags" :options="filterTagOptions" />
      <template #footer><n-button type="primary" :loading="batchTagsSaving" :disabled="batchTags.length === 0" @click="submitCanvasBatchTags">确认</n-button></template>
    </n-modal>

    <ProjectTagManager v-model:show="tagManagerVisible" />

    <LinkColorRulesModal v-model:show="linkColorRulesVisible" />

    <LayoutTransferModal
      v-if="layoutTransferVisible"
      v-model:show="layoutTransferVisible"
      :project-id="store.currentProject?.id || ''"
      :layouts="store.canvasLayouts"
      :devices="store.devices"
      :links="store.links"
      :target-ids="transferTargetIds"
      :context-key="canvasContextKey"
      :applying="transferApplying"
      :current-prefs="serializeCanvasPrefsPayload()"
      @preview="renderTransferPreview"
      @apply="applyLayoutTransfer"
    />
    <CanvasAnnotationModal
      v-if="annModalMounted || annModalVisible"
      v-model="annModalVisible"
      :initial-kind="annModalKind"
      :initial-x="annModalX"
      :initial-y="annModalY"
      :edit-annotation="editingAnnotation"
    />
    <Teleport to="body">
      <div
        v-if="viewChipGhost"
        class="canvas-view-chip-ghost"
        :class="{ active: viewChipGhost.layoutId === store.activeCanvasLayoutId, dark: themeColors.isDark }"
        :style="viewChipGhostStyle"
        aria-hidden="true"
      >
        {{ viewChipGhostLayout?.name }}
        <span v-if="viewChipGhostLayout">{{ viewChipGhostLayout.visible_device_count ?? viewChipGhostLayout.device_count }}</span>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, onBeforeUnmount, watch, computed, h, nextTick, defineAsyncComponent } from 'vue'
import { Graph, Edge, type Node } from '@antv/x6'
import { Export } from '@antv/x6-plugin-export'
import { Snapline } from '@antv/x6-plugin-snapline'
import { History } from '@antv/x6-plugin-history'
import { Selection } from '@antv/x6-plugin-selection'
import {
  NSwitch,
  NButton,
  NButtonGroup,
  NTooltip,
  NModal,
  NDataTable,
  NTag,
  NPopover,
  NCheckbox,
  NInput,
  NRadioGroup,
  NRadioButton,
  NDropdown,
  NSelect,
  useMessage,
  useDialog,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import {
  Layers,
  ZoomIn,
  ZoomOut,
  Maximize2,
  MousePointer2,
  BoxSelect,
  Hand,
  Cable,
  StickyNote,
  Cloud,
  X,
  Plus,
  SlidersHorizontal,
  Palette,
  Paintbrush,
  Undo2,
  Redo2,
  Search,
  Copy,
  Trash2,
  Monitor,
  ChevronDown,
  ChevronUp,
  Eye,
  Bookmark,
  Save,
  Pencil,
  Check
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api, http, getWriteHeaders } from '@/api/client'
import { checkSessionResponse } from '@/api/auth_session'
import { createCanvasHistoryOptions } from '@/utils/canvasHistory'
import { feLogger } from '@/utils/fe_logger'
const CanvasAnnotationModal = defineAsyncComponent(() => import('@/components/CanvasAnnotationModal.vue'))
import CanvasArrangePopover from '@/components/CanvasArrangePopover.vue'
import CanvasL2L3Bar from '@/components/network/CanvasL2L3Bar.vue'
import {
  DEFAULT_CANVAS_L2L3_PREFS,
  buildSubnetBubbles,
  computeEdgeL2L3Overlays,
  computeNodeL2L3Overlays,
  type CanvasL2L3Prefs
} from '@/utils/canvas_l2l3_overlay'
import type { VLANTraceResult } from '@/types/models'
const LayoutTransferModal = defineAsyncComponent(() => import('@/components/LayoutTransferModal.vue'))
const LinkColorRulesModal = defineAsyncComponent(() => import('@/components/LinkColorRulesModal.vue'))
import type { TransferPlan, TransferOptions, LayoutTransferTemplate } from '@/utils/canvas_layout_transfer'
import { allocateDirectionalPorts, installDirectionalPorts, buildX6EdgeRoutingConfig, buildFastOrthogonalRoute, separateCorridorTracks, buildRouteLabelPositions, resolvePortLabelLayouts, captureX6RoutePath, withDragRoutingDegradation, EdgeRouteCache, createRouteCacheKey, type RoutingNode, type RoutingEdge, type RoutingObstacle, type RoutingPoint, type RoutePath, type LabelObstacleRect, type PortLabelLayoutItem, type RouteLabelPositions } from '@/utils/canvas_edge_router'
import { buildVisualTopology, type VisualTopologyFrameInput } from '@/utils/canvas_visual_topology'
import type { ElkLayoutController, ElkLayoutResult } from '@/utils/canvas_elk_layout'
import type { CanvasLayoutDetail } from '@/types/models'
import {
  arrangeNodesWithSpacing, arrangeNodesInGrid, measureNodeSpacing,
  arrangeGroupFrames, alignCrossRoomTierBaselines,
  findCommonUplinkCandidates, withUplinkPorts,
  type ArrangeNode, type ArrangeFrame, type ArrangePosition, type ArrangeLink, type ArrangeUplinkCandidate
} from '@/utils/canvas_arrange'
import DeviceTagInput from '@/components/common/DeviceTagInput.vue'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import ProjectTagManager from '@/components/common/ProjectTagManager.vue'
import { projectTagOptions, UNTAGGED_TAG } from '@/utils/device_tags'
import type { CanvasFilterState } from '@/types/models'
import { tagBadgeColors } from '@/utils/tag_palette'
import { buildLinkLegend, normalizeLinkColorRulesConfig, resolveEffectiveLinkRules } from '@/utils/link_color'
import { injectLinkLegendIntoSVG, legendPaletteForTheme, planLinkLegendExport, type LinkLegendExportPlan } from '@/utils/link_legend_export'
import { getCanvasVisibility, matchesCanvasLinkFilter, normalizeCanvasFilterState, offsetLayoutAroundHidden, visibleConnectedComponent } from '@/utils/canvas_filter'
import { SYSTEM_FONT_FAMILY } from '@/utils/system_font'
import {
  CANVAS_THEMES,
  DEFAULT_CANVAS_PREFS,
  CARD_NODE_BASE_H,
  CARD_NODE_W,
  COMPACT_ICON_H,
  COMPACT_ICON_W,
  NODE_COLOR_PRESETS,
  buildCompactExternalLines,
  computeNodeTotalBounds,
  canvasTagRowLayout,
  darkenHex,
  deviceShortCode,
  deviceStatusPrefix,
  estimateFrameMinWidth,
  formatCanvasCabinetUText,
  isLightHex,
  measureCanvasTextWidth,
  resolveCanvasTheme,
  saveCanvasPreferences,
  normalizeCanvasArrangePrefs,
  normalizeCanvasEdgeRoutingPrefs,
  normalizeCanvasPortLabelMode,
  normalizeCollapsedFrameKeys,
  type CanvasPreferences
} from '@/utils/canvas_theme'
import {
  attachCanvasPanController,
  computeMiniMapOverlayRect,
  computeMiniMapViewport,
  createCssGridController,
  type CanvasPanController,
  type CssGridController
} from '@/utils/canvas_pan_perf'
import type {
  CanvasAnnotation,
  CanvasAnnotationKind,
  CanvasLayoutSummary,
  DeviceInterface,
  ProjectDevice,
  ProjectLink
} from '@/types/models'

const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

function formatLinkEndpointModule(link: ProjectLink, side: 'src' | 'dst'): string {
  const optic = (side === 'src' ? link.src_optic_type : link.dst_optic_type)?.trim() || ''
  if (optic) return optic
  const conn = (side === 'src' ? link.src_connector : link.dst_connector)?.trim().toUpperCase() || ''
  const role = (side === 'src' ? link.src_port_role : link.dst_port_role)?.trim().toLowerCase() || ''
  const cat = (link.part_category || '').trim().toLowerCase()
  if (cat === 'rj45_cable' || conn === 'RJ45' || (cat === 'copper_module' && conn.includes('RJ45'))) {
    return 'RJ45内置电口'
  }
  if (cat === 'console_cable' || role === 'console') {
    return 'Console口'
  }
  if (cat === 'dac') return 'DAC直连(无模块)'
  if (cat === 'aoc') return 'AOC一体化'
  if (cat === 'stack_cable') return '堆叠线(无模块)'
  return '-'
}

function linkUsageTone(usage: string): 'normal' | 'peer' | 'dad' | 'stack' | 'mgmt' {
  switch ((usage || '').trim().toLowerCase()) {
    case 'peer-link':
      return 'peer'
    case 'dad':
      return 'dad'
    case 'stack-link':
      return 'stack'
    case 'mgmt':
    case 'console':
      return 'mgmt'
    default:
      return 'normal'
  }
}

const bundleColumns = computed<DataTableColumns<ProjectLink>>(() => {
  const cols: DataTableColumns<ProjectLink> = [
    {
      title: '源设备',
      key: 'src_hostname',
      minWidth: 110,
      ellipsis: { tooltip: true },
      render: (row) => h('strong', row.src_hostname)
    },
    {
      title: '源端口',
      key: 'src_port_name',
      width: 78,
      ellipsis: { tooltip: true },
      render: (row) => h('code', row.src_port_name)
    },
    {
      title: '源端模块',
      key: 'src_module',
      minWidth: 100,
      ellipsis: { tooltip: true },
      render: (row) => formatLinkEndpointModule(row, 'src')
    },
    {
      title: '目的设备',
      key: 'dst_hostname',
      minWidth: 110,
      ellipsis: { tooltip: true },
      render: (row) => h('strong', row.dst_hostname)
    },
    {
      title: '目的端口',
      key: 'dst_port_name',
      width: 78,
      ellipsis: { tooltip: true },
      render: (row) => h('code', row.dst_port_name)
    },
    {
      title: '目的端模块',
      key: 'dst_module',
      minWidth: 100,
      ellipsis: { tooltip: true },
      render: (row) => formatLinkEndpointModule(row, 'dst')
    },
    {
      title: '用途',
      key: 'link_usage',
      width: 66,
      align: 'center',
      render: (row) => h(NTag, { size: 'small', bordered: false }, { default: () => row.link_usage })
    },
    {
      title: '逻辑组',
      key: 'link_group',
      width: 80,
      ellipsis: { tooltip: true },
      render: (row) => row.link_group || '-'
    },
    { title: '线缆类型', key: 'fiber_type', minWidth: 105, ellipsis: { tooltip: true } },
    {
      title: '标签',
      key: 'tags',
      minWidth: 100,
      ellipsis: { tooltip: true },
      render: (row) => (row.tags || []).join('、') || '-'
    },
    {
      title: '长度(m)',
      key: 'cable_length',
      width: 64,
      align: 'center',
      render: (row) => (row.cable_length !== null ? `${row.cable_length}m` : '未填')
    },
    {
      title: '备注',
      key: 'remark',
      minWidth: 90,
      ellipsis: { tooltip: true },
      render: (row) => row.remark?.trim() || '-'
    }
  ]
  if (!isPreviewMode.value) {
    cols.push({
      title: '操作',
      key: 'actions',
      width: 96,
      align: 'center',
      render: (row) =>
        h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
          h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => editSingleFromBundle(row) }, { default: () => '编辑' }),
          h(NButton, { text: true, type: 'error', size: 'small', onClick: () => deleteSingleFromBundle(row) }, { default: () => '删除' })
        ])
    })
  }
  return cols
})

const props = withDefaults(
  defineProps<{
    active?: boolean
  }>(),
  {
    active: true
  }
)

const emit = defineEmits<{
  (e: 'request-drop-template', payload: { templateId: string; x: number; y: number }): void
  (e: 'request-place-existing', payload: { deviceId: string; x: number; y: number }): void
  (
    e: 'request-connect-devices',
    payload: {
      srcDeviceId: string
      srcInterfaceId?: string
      dstDeviceId: string
      dstInterfaceId?: string
    }
  ): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'edit-device', dev: ProjectDevice): void
  (e: 'open-port-panel', dev: ProjectDevice): void
  (e: 'config-chassis', dev: ProjectDevice): void
  (e: 'change-template', dev: ProjectDevice): void
}>()

const store = useWorkspaceStore()
const wrapperRef = ref<HTMLDivElement | null>(null)
const containerRef = ref<HTMLDivElement | null>(null)
const searchSelectRef = ref<any>(null)

let canvasProjectId = store.currentProject?.id || ''
const prefs = reactive<CanvasPreferences>(structuredClone(DEFAULT_CANVAS_PREFS))
const l2l3State = reactive<CanvasL2L3Prefs>(structuredClone(DEFAULT_CANVAS_L2L3_PREFS))
const l2l3VlanTrace = ref<VLANTraceResult | null>(null)

function clearVirtualSubnetCells() {
  if (!graph) return
  const stale = graph.getCells().filter((c) => Boolean(c.getData?.()?.isVirtualSubnetPin))
  if (stale.length) graph.removeCells(stale)
}

function pinSubnetOnCanvas(prefixId: string) {
  if (!graph) return
  if (l2l3State.pinnedSubnets.some((p) => p.prefixId === prefixId)) return
  const area = graph.getGraphArea()
  const idx = l2l3State.pinnedSubnets.length
  l2l3State.pinnedSubnets.push({
    prefixId,
    x: Math.round(area.x + 80 + (idx % 4) * 210),
    y: Math.round(area.y + 80 + Math.floor(idx / 4) * 90)
  })
  applyL2L3CanvasOverlay()
}

function clearPinnedSubnets() {
  l2l3State.pinnedSubnets = []
  clearVirtualSubnetCells()
}

function applyL2L3CanvasOverlay() {
  if (!graph) return
  clearVirtualSubnetCells()
  const mode = l2l3State.viewMode
  // Rebuild physical presentation before applying a different perspective.
  const pairCounts = new Map<string, number>()
  for (const edge of graph.getEdges()) {
    const key = edge.getData()?.pairKey
    if (key) pairCounts.set(key, (pairCounts.get(key) || 0) + 1)
  }
  for (const edge of graph.getEdges()) {
    const data = edge.getData()
    if (!data?.linkIds?.length || data.isVisualEdge || data.isSchematic) continue
    const style = edgeVisualStyle(data.linkIds, data.linkIds.length, Boolean(data.isIndividual))
    edge.attr('line', { stroke: style.stroke, strokeWidth: style.width, strokeDasharray: style.dash, opacity: 1 })
    const metrics = computePairParallelMetrics(data.pairA, data.pairB, pairCounts.get(data.pairKey) || 1)
    edge.setLabels(data.isIndividual
      ? buildIndividualLinkLabels(data.srcPortName, data.dstPortName, style.stroke, style.textColor, metrics.dotDist, metrics.portDist)
      : buildAggregatedEdgeLabel(data.edgeLabel, style.textColor, style.stroke))
  }
  refreshVisualProjection(mode === 'physical')
  refreshNodeHighlights(true)
  if (mode === 'physical') {
    for (const node of graph.getNodes()) {
      if (node.id === VIEW_HISTORY_ID || !node.isVisible()) continue
      node.attr('./opacity', 1)
    }
    return
  }

  const nodeOverlays = computeNodeL2L3Overlays({
    devices: store.devices,
    vrfs: store.vrfs,
    l3Interfaces: store.l3Interfaces,
    gatewayGroups: store.gatewayGroups,
    prefs: l2l3State,
    vlanTrace: l2l3VlanTrace.value
  })
  const edgeOverlays = computeEdgeL2L3Overlays({
    links: store.links,
    lags: store.deviceLags,
    portConfigs: store.portL2L3Configs,
    l3Interfaces: store.l3Interfaces,
    vrfs: store.vrfs,
    prefs: l2l3State,
    vlanTrace: l2l3VlanTrace.value
  })

  for (const node of graph.getNodes()) {
    const devId = node.id
    const ov = nodeOverlays.get(devId)
    if (!ov) continue
    const shouldHide =
      (mode === 'l2_vlan' && l2l3State.l2OnlyRelated && ov.dimmed) ||
      (mode === 'l3_ip' && l2l3State.l3HidePureL2 && ov.dimmed)
    if (shouldHide) node.hide()
    node.attr('./opacity', ov.dimmed ? 0.22 : 1)
  }

  for (const edge of graph.getEdges()) {
    const linkIds: string[] = edge.getData?.()?.linkIds || [edge.id]
    const primary = linkIds.map((id) => edgeOverlays.get(id)).find(Boolean)
    if (!primary) continue
    edge.attr('line/stroke', primary.color)
    edge.attr('line/strokeWidth', primary.strokeWidth)
    edge.attr('line/strokeDasharray', primary.dashed ? '6 4' : null)
    edge.attr('line/opacity', primary.dimmed ? 0.16 : 1)
    if (primary.centerLabel) {
      edge.setLabels([{ attrs: { label: { text: primary.centerLabel, fill: primary.isFault ? '#dc2626' : '#0f172a', fontSize: 11, fontWeight: primary.isFault ? 700 : 500 }, rect: { fill: primary.isFault ? '#fee2e2' : '#ffffff', stroke: primary.color, strokeWidth: 1, rx: 4, ry: 4 } }, position: 0.5 }])
    }
  }

  if (mode === 'l3_ip' && l2l3State.pinnedSubnets.length) {
    const bubbles = buildSubnetBubbles({
      pinned: l2l3State.pinnedSubnets,
      prefixes: store.ipPrefixes,
      vrfs: store.vrfs,
      gatewayGroups: store.gatewayGroups,
      l3Interfaces: store.l3Interfaces
    })
    for (const b of bubbles) {
      graph.addNode({
        id: b.id,
        x: b.x,
        y: b.y,
        width: 190,
        height: 54,
        zIndex: 35,
        data: { isVirtualSubnetPin: true, prefixId: b.prefixId },
        attrs: {
          body: { fill: '#ffffff', stroke: b.color, strokeWidth: 1.5, strokeDasharray: '5 3', rx: 10, ry: 10 },
          label: { text: b.subLabel ? `${b.label}\n${b.subLabel}` : b.label, fill: '#0f172a', fontSize: 11, fontWeight: 600 }
        }
      })
      for (const gwId of b.gatewayDeviceIds) {
        if (!graph.getCellById(gwId)) continue
        graph.addEdge({
          id: `${b.id}->${gwId}`,
          source: { cell: b.id },
          target: { cell: gwId },
          zIndex: 10,
          data: { isVirtualSubnetPin: true },
          attrs: { line: { stroke: b.color, strokeWidth: 1.2, strokeDasharray: '4 4', targetMarker: null } }
        })
      }
    }
  }
}

watch([() => store.vlans, () => store.vrfs, () => store.ipPrefixes, () => store.portL2L3Configs, () => store.l3Interfaces], () => {
  if (l2l3State.viewMode !== 'physical') applyL2L3CanvasOverlay()
})
watch(() => store.currentProject?.id, () => {
  closePortPicker()
  Object.assign(l2l3State, structuredClone(DEFAULT_CANVAS_L2L3_PREFS))
  l2l3VlanTrace.value = null
  clearVirtualSubnetCells()
})
let prefsProjectId = ''
let suppressPrefsSaveCount = 0
let prefsRemoteSaveTimer: ReturnType<typeof setTimeout> | null = null
const pendingPrefsSave = new Map<string, Record<string, any>>()
const prefsWrites = new Map<string, Promise<void>>()

function serializeCanvasPrefsPayload(): Record<string, any> {
  return {
    nodeStyle: prefs.nodeStyle,
    labelFields: { ...prefs.labelFields },
    canvasTheme: prefs.canvasTheme,
    customBgColor: prefs.customBgColor,
    gridMode: prefs.gridMode,
    showRoomFrames: prefs.showRoomFrames,
    showDomainFrames: prefs.showDomainFrames,
    showMiniMap: prefs.showMiniMap,
    neighborHighlight: prefs.neighborHighlight,
    portLabelMode: prefs.portLabelMode,
    frameGroupMode: prefs.frameGroupMode,
    filter: normalizeCanvasFilterState(prefs.filter),
    arrangePrefs: { ...prefs.arrangePrefs },
    edgeRouting: { ...prefs.edgeRouting },
    collapsedFrameKeys: [...prefs.collapsedFrameKeys],
    aggregateLinksMode: store.aggregateLinksMode
  }
}

function serializeCanvasViewPrefsPayload(): Record<string, any> {
  return {
    frameGroupMode: prefs.frameGroupMode,
    filter: normalizeCanvasFilterState(prefs.filter),
    collapsedFrameKeys: [...prefs.collapsedFrameKeys]
  }
}

function mergeCanvasViewPrefsWithGlobal(raw: Record<string, any> | null | undefined): Record<string, any> {
  const merged = serializeCanvasPrefsPayload()
  const source = raw && typeof raw === 'object' ? raw : {}
  merged.filter = normalizeCanvasFilterState(source.filter)
  merged.collapsedFrameKeys = normalizeCollapsedFrameKeys(source.collapsedFrameKeys)
  if (['room', 'region', 'region_room', 'room_only', 'tier'].includes(source.frameGroupMode)) {
    merged.frameGroupMode = source.frameGroupMode
  }
  return merged
}

type NormalizedCanvasPrefs = CanvasPreferences & { aggregateLinksMode: boolean }

function normalizeSavedCanvasPrefs(raw: Record<string, any> | null | undefined): NormalizedCanvasPrefs {
  const saved = raw && typeof raw === 'object' ? raw : {}
  const normalized: NormalizedCanvasPrefs = {
    ...structuredClone(DEFAULT_CANVAS_PREFS),
    aggregateLinksMode: saved.aggregateLinksMode === true
  }
  if (saved.nodeStyle === 'compact' || saved.nodeStyle === 'card') normalized.nodeStyle = saved.nodeStyle
  if (saved.labelFields && typeof saved.labelFields === 'object') {
    Object.assign(normalized.labelFields, Object.fromEntries(
      Object.keys(DEFAULT_CANVAS_PREFS.labelFields).map((key) => [key, saved.labelFields[key] ?? DEFAULT_CANVAS_PREFS.labelFields[key as keyof CanvasPreferences['labelFields']]])
    ))
  }
  if (['light_grid', 'pure_white', 'eye_care', 'dark_tech', 'custom'].includes(saved.canvasTheme)) normalized.canvasTheme = saved.canvasTheme
  if (typeof saved.customBgColor === 'string' && saved.customBgColor.trim()) normalized.customBgColor = saved.customBgColor
  if (['dot', 'mesh', 'none'].includes(saved.gridMode)) normalized.gridMode = saved.gridMode
  if (typeof saved.showRoomFrames === 'boolean') normalized.showRoomFrames = saved.showRoomFrames
  if (typeof saved.showDomainFrames === 'boolean') normalized.showDomainFrames = saved.showDomainFrames
  if (typeof saved.showMiniMap === 'boolean') normalized.showMiniMap = saved.showMiniMap
  if (typeof saved.neighborHighlight === 'boolean') normalized.neighborHighlight = saved.neighborHighlight
  normalized.portLabelMode = normalizeCanvasPortLabelMode(saved.portLabelMode)
  if (['room', 'region', 'region_room', 'room_only', 'tier'].includes(saved.frameGroupMode)) normalized.frameGroupMode = saved.frameGroupMode
  normalized.filter = normalizeCanvasFilterState(saved.filter)
  normalized.arrangePrefs = normalizeCanvasArrangePrefs(saved.arrangePrefs)
  normalized.edgeRouting = normalizeCanvasEdgeRoutingPrefs(saved.edgeRouting)
  normalized.collapsedFrameKeys = normalizeCollapsedFrameKeys(saved.collapsedFrameKeys)
  return normalized
}

function canvasPrefsFingerprint(value: CanvasPreferences, aggregateLinksMode: boolean): string {
  return JSON.stringify([
    value.nodeStyle,
    Object.keys(DEFAULT_CANVAS_PREFS.labelFields).map((key) => value.labelFields[key as keyof CanvasPreferences['labelFields']]),
    value.canvasTheme,
    value.customBgColor,
    value.gridMode,
    value.showRoomFrames,
    value.showDomainFrames,
    value.showMiniMap,
    value.neighborHighlight,
    value.portLabelMode,
    value.frameGroupMode,
    value.filter,
    value.arrangePrefs,
    value.edgeRouting,
    value.collapsedFrameKeys,
    aggregateLinksMode
  ])
}

function applySavedCanvasPrefs(pid: string, raw: Record<string, any> | null | undefined): boolean {
  if (pid !== canvasProjectId || pid !== (store.currentProject?.id || '')) return false
  const normalized = normalizeSavedCanvasPrefs(raw)
  if (canvasPrefsFingerprint(prefs, store.aggregateLinksMode) === canvasPrefsFingerprint(normalized, normalized.aggregateLinksMode)) return false
  suppressPrefsSaveCount++
  try {
    const { aggregateLinksMode, ...normalizedPrefs } = normalized
    Object.assign(prefs, normalizedPrefs)
    store.aggregateLinksMode = aggregateLinksMode
  } finally {
    // Schedule release after these mutations have queued their watchers. Releasing
    // before that flush lets in-place preference updates hide pending new cells.
    suppressNextDeviceSyncOnce()
    suppressPrefsSaveCount--
  }
  return true
}

function reportCanvasSaveFailure(kind: string, error: unknown) {
  const detail = error instanceof Error ? error.message : String(error)
  feLogger.error('topology_canvas', `Failed to persist canvas ${kind}: ${detail}`)
  message.error(`保存画布${kind}失败：${detail || '未知错误'}`)
}

type ArrangeAxis = 'h' | 'v'
let spacingPreview: {
  graph: Graph; projectId: string; epoch: number; layoutId: string; axis: ArrangeAxis
  nodes: ArrangeNode[]; cells: Map<string, any>; final: ArrangePosition[]; prefsDirty: boolean
} | null = null

function scheduleSaveCanvasPrefs() {
  // Keep transient slider values out of persisted canvas preferences.
  if (spacingPreview) { spacingPreview.prefsDirty = true; return }
  const pid = canvasProjectId
  if (!pid || store.currentProject?.id !== pid || prefsProjectId !== pid) return
  const payload = serializeCanvasPrefsPayload()
  pendingPrefsSave.set(pid, payload)
  store.invalidateProjectResources(pid, ['canvas'])
  if (prefsRemoteSaveTimer) clearTimeout(prefsRemoteSaveTimer)
  prefsRemoteSaveTimer = setTimeout(() => {
    prefsRemoteSaveTimer = null
    void flushPrefsNow(pid).catch(() => {})
  }, 300)
}

async function flushPrefsNow(explicitPid?: string, useKeepalive = false) {
  const pid = explicitPid || canvasProjectId
  if (!pid) return
  if (pid === canvasProjectId) {
    if (prefsRemoteSaveTimer) clearTimeout(prefsRemoteSaveTimer)
    prefsRemoteSaveTimer = null
  }
  const running = prefsWrites.get(pid)
  if (running) return running
  const write = async () => {
    while (pendingPrefsSave.has(pid)) {
      const payload = pendingPrefsSave.get(pid)!
      try {
        if (useKeepalive && typeof fetch === 'function') {
          const response = await fetch('/api/v1/projects/' + encodeURIComponent(pid) + '/canvas/prefs', {
            method: 'PUT', headers: getWriteHeaders(), credentials: 'same-origin',
            body: JSON.stringify(payload), keepalive: true
          })
          checkSessionResponse(response)
          if (!response.ok) throw new Error('HTTP ' + response.status)
        } else {
          await api.saveCanvasPrefs(pid, payload)
        }
        saveCanvasPreferences(payload as CanvasPreferences, pid)
        store.invalidateProjectResources(pid, ['canvas'])
        if (pendingPrefsSave.get(pid) === payload) {
          pendingPrefsSave.delete(pid)
          if (store.currentProject?.id === pid && canvasProjectId === pid) store.savedCanvasPrefs = payload
        }
      } catch (error) {
        reportCanvasSaveFailure('偏好', error)
        throw error
      }
    }
  }
  const promise = write().finally(() => { prefsWrites.delete(pid) })
  prefsWrites.set(pid, promise)
  return promise
}

watch(
  [prefs, () => store.aggregateLinksMode],
  () => {
    if (suppressPrefsSaveCount > 0) return
    scheduleSaveCanvasPrefs()
  },
  { deep: true, flush: 'sync' }
)

const themeColors = computed(() => resolveCanvasTheme(prefs.canvasTheme, prefs.customBgColor))
const themeOptions = computed(() => Object.values(CANVAS_THEMES))

const interactionMode = ref<'preview' | 'select' | 'box_select' | 'connect'>('preview')
const isPreviewMode = computed(() => interactionMode.value === 'preview')
const bundleDialogStyle = computed(() => {
  if (isPreviewMode.value) {
    return {
      width: 'fit-content',
      minWidth: 'min(420px, calc(100vw - 40px))',
      maxWidth: 'min(1460px, calc(100vw - 40px))'
    }
  }
  return { width: 'min(1040px, 92vw)' }
})
const spacePanActive = ref(false)
const hoveredConnectDeviceId = ref<string | null>(null)
const hoveredDeviceId = ref<string | null>(null)
const hoveredEdgeId = ref<string | null>(null)
const HOVERED_EDGE_TOP_Z_INDEX = 50
let promotedHoveredEdgeId: string | null = null
let promotedHoveredEdgePrevZIndex: number | null = null
let confirmingHoveredEdgeDelete = false

function defaultEdgeZIndex(data: any): number {
  if (data?.isVisualEdge && data?.usage === 'business') return 8
  return 6
}

function restoreHoveredEdgeZIndex() {
  if (!promotedHoveredEdgeId) {
    promotedHoveredEdgePrevZIndex = null
    return
  }
  if (graph) {
    const cell = graph.getCellById(promotedHoveredEdgeId)
    if (cell?.isEdge() && promotedHoveredEdgePrevZIndex !== null) {
      cell.setZIndex?.(promotedHoveredEdgePrevZIndex)
    }
  }
  promotedHoveredEdgeId = null
  promotedHoveredEdgePrevZIndex = null
}

function promoteHoveredEdgeZIndex(edge: any) {
  if (!edge || promotedHoveredEdgeId === edge.id) return
  restoreHoveredEdgeZIndex()
  const rawZ = typeof edge.getZIndex === 'function' ? edge.getZIndex() : undefined
  promotedHoveredEdgePrevZIndex =
    typeof rawZ === 'number' && rawZ !== HOVERED_EDGE_TOP_Z_INDEX ? rawZ : defaultEdgeZIndex(edge.getData())
  promotedHoveredEdgeId = edge.id
  edge.setZIndex?.(HOVERED_EDGE_TOP_Z_INDEX)
}

function clearHoveredEdgeState(refresh = false) {
  const prevId = hoveredEdgeId.value
  hoveredEdgeId.value = null
  restoreHoveredEdgeZIndex()
  if (refresh && prevId) {
    refreshNodeHighlights(false, [prevId])
  }
}

function setHoveredEdge(edge: any | null) {
  if (!edge || !edge.id) {
    clearHoveredEdgeState(true)
    return
  }
  const prevId = hoveredEdgeId.value
  if (prevId === edge.id) return
  hoveredEdgeId.value = edge.id
  promoteHoveredEdgeZIndex(edge)
  refreshNodeHighlights(false, prevId ? [prevId, edge.id] : [edge.id])
}

let hoverMoveFrame: number | null = null
let hoverPointer = { x: 0, y: 0 }
let cachedWrapperRect: DOMRect | null = null

function invalidateWrapperRect() {
  cachedWrapperRect = null
}

function resolveHoverableEdgeAtPoint(clientX: number, clientY: number): any | null {
  if (!graph || !wrapperRef.value || typeof document.elementFromPoint !== 'function') return null
  const rect = cachedWrapperRect ||= wrapperRef.value.getBoundingClientRect()
  if (clientX < rect.left || clientX > rect.right || clientY < rect.top || clientY > rect.bottom) return null
  const hitEl = document.elementFromPoint(clientX, clientY)
  const edgeEl = hitEl?.closest?.('.x6-edge') as Element | null
  if (!edgeEl) return null
  const edgeId = edgeEl.getAttribute('data-cell-id') || edgeEl.parentElement?.getAttribute('data-cell-id') || ''
  if (!edgeId) return null
  const cell = graph.getCellById(edgeId)
  if (!cell?.isEdge?.()) return null
  const data = cell.getData?.()
  if (!data || data.isSchematic || !data.linkIds?.length) return null
  return cell
}

// X6 promotes zIndex by re-ordering SVG nodes, which can drop the native
// mouseleave event during a fast sweep across edges. Reconcile hover against
// the real element under the pointer so cards/highlights never stay stale.
function reconcileHoveredEdgeAtPoint(clientX: number, clientY: number) {
  if (!graph || spacePanActive.value) return
  const edge = resolveHoverableEdgeAtPoint(clientX, clientY)
  if (!edge) {
    if (hoveredEdgeId.value) clearHoveredEdgeState(true)
    return
  }
  setHoveredEdge(edge)
}

function onGlobalMouseMove(ev: MouseEvent) {
  if (!hoveredEdgeId.value) return
  hoverPointer = { x: ev.clientX, y: ev.clientY }
  if (hoverMoveFrame !== null) return
  hoverMoveFrame = requestAnimationFrame(() => {
    hoverMoveFrame = null
    if (hoveredEdgeId.value) reconcileHoveredEdgeAtPoint(hoverPointer.x, hoverPointer.y)
  })
}

function onDocumentMouseOut(ev: MouseEvent) {
  if (!hoveredEdgeId.value || ev.relatedTarget) return
  reconcileHoveredEdgeAtPoint(ev.clientX, ev.clientY)
}

function onWrapperMouseLeave() {
  if (hoveredEdgeId.value) clearHoveredEdgeState(true)
}

const hoveredEdgeLinks = computed<ProjectLink[]>(() => {
  const edgeId = hoveredEdgeId.value
  if (!edgeId || !graph) return []
  const edge = graph.getCellById(edgeId)
  if (!edge?.isEdge()) return []
  const data = edge.getData()
  if (!data || data.isSchematic || !data.linkIds?.length) return []
  const linkById = new Map(store.links.map((l) => [l.id, l]))
  const out: ProjectLink[] = []
  for (const id of data.linkIds as string[]) {
    const found = linkById.get(id)
    if (found) out.push(found)
  }
  return out
})

const showHoverLinkCard = computed(
  () =>
    hoveredEdgeLinks.value.length > 0 &&
    !spacePanActive.value &&
    !bundleDialogVisible.value &&
    !annModalVisible.value &&
    !layoutModalVisible.value &&
    !batchTagModalVisible.value &&
    !tagManagerVisible.value
)
const canUndo = ref(false)
const canRedo = ref(false)
const viewportTick = ref(0)
const graphLayoutTick = ref(0)
const miniMapWrapRef = ref<HTMLDivElement | null>(null)
const miniMapSvgRef = ref<SVGSVGElement | null>(null)
const miniMapVpBoxRef = ref<HTMLDivElement | null>(null)
let viewportTickFrame: number | null = null
let miniMapSyncFrame: number | null = null
let cachedStageSize = { width: 0, height: 0 }
let cachedMiniMapSize = { width: 182, height: 114 }
let cssGridController: CssGridController | null = null
let panController: CanvasPanController | null = null
let miniMapBounds: { vx: number; vy: number; vw: number; vh: number } | null = null
let miniMapOverlayMeta: { vx: number; vy: number; vw: number; vh: number; scale: number; padX: number; padY: number } | null = null
let lastMiniMapViewBox = ''

function getCachedStageSize() {
  if (cachedStageSize.width > 0 && cachedStageSize.height > 0) {
    return cachedStageSize
  }
  const optW = Number((graph as any)?.options?.width || 0)
  const optH = Number((graph as any)?.options?.height || 0)
  const width = optW > 0 ? optW : (containerRef.value?.clientWidth || wrapperRef.value?.clientWidth || 0)
  const height = optH > 0 ? optH : (containerRef.value?.clientHeight || wrapperRef.value?.clientHeight || 0)
  if (width > 0 && height > 0) {
    cachedStageSize = { width, height }
  }
  return cachedStageSize
}

function isConnectOverlayActive(): boolean {
  return Boolean(pendingSrc.value || (interactionMode.value === 'connect' && hoveredConnectDeviceId.value))
}

function scheduleViewportTick() {
  if (typeof requestAnimationFrame !== 'function') {
    viewportTick.value++
    return
  }
  if (viewportTickFrame !== null) return
  viewportTickFrame = requestAnimationFrame(() => {
    viewportTickFrame = null
    viewportTick.value++
  })
}

function notifyConnectOverlaysIfActive() {
  if (isConnectOverlayActive()) {
    scheduleViewportTick()
  }
}

function syncCssGrid(forceStyle = false, overrideTx?: number, overrideTy?: number, overrideZoom?: number) {
  if (!graph || !cssGridController) return
  if (prefs.gridMode === 'none') {
    cssGridController.clear()
    return
  }
  let tx = overrideTx
  let ty = overrideTy
  if (tx === undefined || ty === undefined) {
    const tr = graph.translate()
    tx = tr.tx
    ty = tr.ty
  }
  const zoom = overrideZoom ?? graph.zoom()
  cssGridController.update({
    mode: prefs.gridMode,
    color: themeColors.value.gridColor,
    tx,
    ty,
    zoom,
    forceStyle
  })
}

function notifyViewportObservers(syncGridStyle = false) {
  syncCssGrid(syncGridStyle)
  syncMiniMapViewport()
  if (isConnectOverlayActive()) {
    viewportTick.value++
  }
}
const saveStatus = ref<'idle' | 'saving' | 'saved'>('idle')
let saveStatusTimer: ReturnType<typeof setTimeout> | null = null

let graph: Graph | null = null
let resizeObserver: ResizeObserver | null = null
let posDebounceTimer: ReturnType<typeof setTimeout> | null = null
let dirtyMoveCommitTimer: ReturnType<typeof setTimeout> | null = null
let restoredProjectId = ''
let lastCleanedProjectId = ''
type CanvasPoint = { x: number; y: number }
type CanvasMembershipPatch = { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }
interface CoordinateQueue {
  membership: Map<string, CanvasMembershipPatch>
  pending: Map<string, CanvasPoint>
  devices: Map<string, CanvasPoint>
  annotations: Map<string, CanvasPoint>
  confirmedDevices: Map<string, CanvasPoint>
  confirmedAnnotations: Map<string, CanvasPoint>
  deviceTail: Promise<void>
  annotationTail: Promise<void>
  error: unknown
  errorVersion: number
  acknowledgedErrorVersion: number
}
const coordinateQueues = new Map<string, CoordinateQueue>()

function coordinateQueue(pid: string): CoordinateQueue {
  let queue = coordinateQueues.get(pid)
  if (!queue) {
    queue = {
      membership: new Map(), pending: new Map(), devices: new Map(), annotations: new Map(),
      confirmedDevices: new Map(), confirmedAnnotations: new Map(),
      deviceTail: Promise.resolve(), annotationTail: Promise.resolve(), error: null,
      errorVersion: 0, acknowledgedErrorVersion: 0
    }
    coordinateQueues.set(pid, queue)
  }
  return queue
}

function queueDevicePatches(pid: string, patches: { id: string; canvas_x: number; canvas_y: number }[]) {
  if (pid !== canvasProjectId || store.currentProject?.id !== pid) return
  const queue = coordinateQueue(pid)
  for (const patch of patches) {
    const row = store.devices.find((device) => device.id === patch.id)
    if (!row?.on_canvas || queue.membership.get(row.id)?.on_canvas === false) continue
    if (!queue.devices.has(row.id)) queue.confirmedDevices.set(row.id, { x: row.canvas_x, y: row.canvas_y })
    const target = { x: patch.canvas_x, y: patch.canvas_y }
    queue.pending.set(row.id, target)
    queue.devices.set(row.id, target)
  }
  store.invalidateProjectResources(pid, ['devices'])
  updateStorePositionsSilently(patches)
  syncGraphPositionsOnly()
}

function mergeQueuedDevices(pid: string, rows: ProjectDevice[]) {
  const queue = coordinateQueue(pid)
  return rows.map((row) => {
    const pending = queue.devices.get(row.id)
    const membership = queue.membership.get(row.id)
    if (!pending && !membership) queue.confirmedDevices.set(row.id, { x: row.canvas_x, y: row.canvas_y })
    if (membership) return { ...row, ...membership }
    return pending ? { ...row, canvas_x: pending.x, canvas_y: pending.y } : row
  })
}

function mergeQueuedAnnotations(pid: string, rows: CanvasAnnotation[]) {
  const queue = coordinateQueue(pid)
  return rows.map((row) => {
    const pending = queue.annotations.get(row.id)
    if (!pending) queue.confirmedAnnotations.set(row.id, { x: row.x, y: row.y })
    return pending ? { ...row, x: pending.x, y: pending.y } : row
  })
}

function queueAnnotationPosition(pid: string, ann: CanvasAnnotation, x: number, y: number) {
  const queue = coordinateQueue(pid)
  const target = { x, y }
  if (!queue.annotations.has(ann.id)) queue.confirmedAnnotations.set(ann.id, { x: ann.x, y: ann.y })
  queue.annotations.set(ann.id, target)
  store.invalidateProjectResources(pid, ['canvas'])
  suppressNextDeviceSyncOnce()
  ann.x = x
  ann.y = y
  const write = async () => {
    try {
      await api.updateAnnotation(pid, ann.id, target)
      queue.confirmedAnnotations.set(ann.id, target)
      store.invalidateProjectResources(pid, ['canvas'])
      if (queue.annotations.get(ann.id) === target) queue.annotations.delete(ann.id)
    } catch (error) {
      queue.error = error
      queue.errorVersion++
      if (queue.annotations.get(ann.id) === target) {
        queue.annotations.delete(ann.id)
        const confirmed = queue.confirmedAnnotations.get(ann.id)
        if (store.currentProject?.id === pid && canvasProjectId === pid) {
          const row = store.annotations.find((a) => a.id === ann.id)
          if (row && confirmed) { row.x = confirmed.x; row.y = confirmed.y }
          syncGraphPositionsOnly()
        }
      }
      reportCanvasSaveFailure('标注坐标', error)
    }
  }
  queue.annotationTail = queue.annotationTail.then(write)
}

const dirtyMovedDeviceIds = new Map<string, any>()
const dirtyMovedAnnotationIds = new Map<string, any>()
let activeFrameDrag: {
  frameId: string
  lastX: number
  lastY: number
  memberDeviceIds: string[]
  childFrameIds: string[]
  startDevicePositions: Map<string, { x: number; y: number }>
  moved: boolean
} | null = null
let suppressPosHandler = false
let isSyncingGraph = false
// Counter instead of a single boolean: several async write-backs can be in flight
// concurrently and each one must suppress exactly one store-driven resync tick.
let suppressDeviceSyncCount = 0
let dirtyGraphSync = false
let dirtyLabelFields = false
let lastCanvasSyncFingerprint = ''
let lastCanvasStructureFingerprint = ''
let cleanupMiniMapListeners: (() => void) | null = null
const lastNodeHighlightSig = new Map<string, string>()
const lastEdgeHighlightSig = new Map<string, string>()

const PROGRESSIVE_BUILD_NODE_THRESHOLD = 24
const PROGRESSIVE_EDGE_THRESHOLD = 24
const initialGraphPending = ref(false)
let graphBuildSeq = 0
let cancelPendingStage1: (() => void) | null = null
let cancelPendingStage2: (() => void) | null = null
let pendingStage2Runner: (() => void) | null = null

function scheduleAfterPaint(fn: () => void): () => void {
  let cancelled = false
  let rafId = 0
  let timerId: ReturnType<typeof setTimeout> | null = null
  const invoke = () => {
    if (cancelled) return
    fn()
  }
  if (typeof window !== 'undefined' && typeof window.requestAnimationFrame === 'function') {
    rafId = window.requestAnimationFrame(() => {
      if (cancelled) return
      timerId = setTimeout(invoke, 0)
    })
  } else {
    timerId = setTimeout(invoke, 0)
  }
  return () => {
    cancelled = true
    if (rafId && typeof window !== 'undefined' && typeof window.cancelAnimationFrame === 'function') {
      window.cancelAnimationFrame(rafId)
    }
    if (timerId !== null) clearTimeout(timerId)
  }
}

function cancelPendingGraphBuild() {
  graphBuildSeq++
  if (cancelPendingStage1) {
    cancelPendingStage1()
    cancelPendingStage1 = null
  }
  if (cancelPendingStage2) {
    cancelPendingStage2()
    cancelPendingStage2 = null
  }
  pendingStage2Runner = null
  initialGraphPending.value = false
}

function flushPendingGraphBuild() {
  if (cancelPendingStage1) {
    cancelPendingStage1()
    cancelPendingStage1 = null
    initialGraphPending.value = false
    if (graph) {
      dirtyGraphSync = false
      syncGraphFromStore({ immediate: true })
    }
    return
  }
  if (cancelPendingStage2) {
    cancelPendingStage2()
    cancelPendingStage2 = null
    const run = pendingStage2Runner
    pendingStage2Runner = null
    run?.()
  }
}

if (typeof Graph.registerConnectionPoint === 'function') {
  Graph.registerConnectionPoint(
    'model-card-rect',
    (line: any, view: any, _magnet: any, options: any) => {
      const cell = view?.cell
      if (!cell || typeof cell.getBBox !== 'function') return line.end
      const rect = cell.getBBox().clone()
      const strokePad = typeof options?.strokePad === 'number' ? options.strokePad : 1
      if (strokePad > 0) rect.inflate(strokePad)
      const intersections = line.intersect(rect)
      return intersections && intersections.length ? line.start.closest(intersections) : line.end
    },
    true
  )
}

function suppressNextDeviceSyncOnce() {
  suppressDeviceSyncCount++
  void nextTick().then(() => {
    suppressDeviceSyncCount = Math.max(0, suppressDeviceSyncCount - 1)
  })
}

function updateStorePositionsSilently(patches: { id: string; canvas_x: number; canvas_y: number }[]) {
  suppressNextDeviceSyncOnce()
  for (const pt of patches) {
    const dev = store.devices.find((x) => x.id === pt.id)
    if (dev) {
      dev.canvas_x = pt.canvas_x
      dev.canvas_y = pt.canvas_y
    }
  }
}

const layoutMenuOptions = computed(() => [
  ...(prefs.filter.enabled && store.canvasLayouts.some((layout) => layout.id !== store.activeCanvasLayoutId) ? [{ label: '从已保存拓扑视图套用布局…', key: 'transfer' }, { type: 'divider', key: 'transfer-divider' }] : []),
  { label: '按网络层级自动排版 (逻辑组网图)', key: 'tier' },
  { label: '按区域自动分组排版', key: 'region' },
  { label: '按区域 + 机房自动分组排版', key: 'region_room' },
  { label: '仅按机房自动分组排版', key: 'room_only' },
  { type: 'divider', key: 'advanced-divider' },
  { label: '智能正交分层排版（ELK）', key: 'elk' }
])

const searchDeviceOptions = computed(() =>
  store.devices
    .filter((d) => d.on_canvas)
    .map((d) => ({
      label: `${d.hostname} (${d.model}${d.mgmt_ip ? ' · ' + d.mgmt_ip : ''})${d.tags?.length ? ' · ' + d.tags.join(' / ') : ''}${visibleCanvasDeviceIdSet.value.has(d.id) ? '' : '（当前视图已隐藏）'}`,
      value: d.id
    }))
)

function toggleNodeStyle() {
  prefs.nodeStyle = prefs.nodeStyle === 'compact' ? 'card' : 'compact'
}

function applyFieldPreset(mode: 'minimal' | 'standard' | 'full') {
  if (mode === 'minimal') {
    prefs.labelFields = {
      hostname: true,
      model: false,
      location: false,
      ports: false,
      mgmt_ip: false,
      role: false,
      tier: false,
      status: true,
      tags: false
    }
  } else if (mode === 'standard') {
    prefs.labelFields = {
      hostname: true,
      model: false,
      location: true,
      ports: true,
      mgmt_ip: false,
      role: false,
      tier: false,
      status: true,
      tags: false
    }
  } else {
    prefs.labelFields = {
      hostname: true,
      model: true,
      location: true,
      ports: true,
      mgmt_ip: true,
      role: true,
      tier: true,
      status: true,
      tags: true
    }
  }
}

function handleLayoutCommand(key: string) {
  if (isPreviewMode.value) return
  if (key === 'transfer') openLayoutTransfer()
  else if (key === 'region') void autoLayoutByRegion()
  else if (key === 'region_room') void autoLayoutByRegionThenRoom()
  else if (key === 'room_only') void autoLayoutByRoomOnly()
  else if (key === 'tier') void autoLayoutByTier()
  else if (key === 'elk') void autoLayoutWithElk()
}

function onSearchSelectDevice(deviceId: string | null) {
  if (!deviceId) return
  focusDevice(deviceId)
}

function focusDevice(deviceId: string) {
  if (!graph) return
  panController?.flushIfActive()
  flushPendingGraphBuild()
  const device = store.devices.find((row) => row.id === deviceId && row.on_canvas)
  if (!device) return
  if (!visibleCanvasDeviceIdSet.value.has(deviceId)) {
    prefs.filter.pinnedHiddenIds = prefs.filter.pinnedHiddenIds.filter((id) => id !== deviceId)
    prefs.filter.pinnedVisibleIds = [...new Set([...prefs.filter.pinnedVisibleIds, deviceId])]
    syncGraphIfNeeded()
    flushPendingGraphBuild()
    message.info('已在当前视图强制显示该设备，可在筛选面板中恢复规则')
  }
  const containingFrames = new Set(currentVisualFrames().filter((frame) => frame.memberDeviceIds.includes(deviceId)).map((frame) => frame.key))
  setCollapsedFrames(prefs.collapsedFrameKeys.filter((key) => !containingFrames.has(key)))
  store.selectedDeviceId = deviceId
  store.selectedDeviceIds = [deviceId]
  const cell = graph.getCellById(deviceId)
  if (cell && cell.isNode()) {
    graph.cleanSelection?.()
    if (interactionMode.value !== 'preview') {
      graph.select?.(cell)
    }
    graph.centerCell(cell)
    refreshNodeHighlights()
  }
}

const bundleDialogVisible = ref(false)
const activeBundleTitle = ref('')
const activeBundleLinks = ref<ProjectLink[]>([])
const activeBundlePair = ref<{ a: string; b: string } | null>(null)

// A hidden native cell adds non-coordinate view effects to the same X6 history batch.
// It never represents a device and is excluded from rendering, routing and exports.
const VIEW_HISTORY_ID = '__canvas_view_history__'
let viewHistorySequence = 0
let viewHistoryToken = 0
let viewEffectTail: Promise<void> = Promise.resolve()
let viewHistoryGeneration = 0
let viewHistoryContextEpoch = 0
let viewHistoryBusy = false
let transferHistoryController: ReturnType<typeof import('@/utils/canvas_transfer_history').createTransferHistoryController> | null = null
const VIEW_EFFECT_CANCELLED = Symbol('canvas-view-effect-cancelled')
const queuedViewHistory: { direction: 'undo' | 'redo'; context: string; generation: number }[] = []
const viewEffects = new Map<number, (forward: boolean, current: () => boolean) => Promise<void>>()
function viewHistoryOwnerKey() {
  // Display preferences are themselves undoable; only external view ownership cancels a write.
  return JSON.stringify([store.currentProject?.id, store.projectEpoch, store.activeCanvasLayoutId,
    prefs.filter, props.active, store.loadingProject])
}
function viewHistoryContextKey() { return viewHistoryContextEpoch + '|' + viewHistoryOwnerKey() }
watch(viewHistoryOwnerKey, () => {
  // A switch away and back during one request still invalidates that request.
  viewHistoryContextEpoch++
  queuedViewHistory.length = 0
}, { flush: 'sync' })
function drainViewHistoryQueue() {
  while (!viewHistoryBusy && queuedViewHistory.length) {
    const request = queuedViewHistory.shift()!
    if (request.generation === viewHistoryGeneration && request.context === viewHistoryContextKey()) performCanvasHistory(request.direction)
  }
}
function ensureViewHistoryCell() {
  if (!graph) return null
  let cell = graph.getCellById(VIEW_HISTORY_ID)
  if (!cell) {
    cell = graph.addNode({ id: VIEW_HISTORY_ID, x: 0, y: 0, width: 1, height: 1, visible: false, data: { viewHistoryToken } })
  }
  return cell
}
function recordViewEffect(effect: (forward: boolean, current: () => boolean) => Promise<void>) {
  const token = ++viewHistorySequence
  viewEffects.set(token, effect)
  ensureViewHistoryCell()?.setData({ viewHistoryToken: token }, { overwrite: true, canvasViewEffect: token })
  viewHistoryToken = token
}
function restoreViewHistoryEffect(cmds: any, forward: boolean) {
  const commands = Array.isArray(cmds) ? cmds : [cmds]
  for (const command of commands) {
    if (command?.data?.id !== VIEW_HISTORY_ID || command.data.key !== 'data') continue
    const token = command.options?.canvasViewEffect || command.data.next?.data?.viewHistoryToken
    viewHistoryToken = (forward ? command.data.next : command.data.prev)?.data?.viewHistoryToken || 0
    const effect = viewEffects.get(token)
    if (!effect) continue
    const effectGraph = graph, generation = viewHistoryGeneration, context = viewHistoryContextKey()
    const current = () => graph === effectGraph && generation === viewHistoryGeneration && context === viewHistoryContextKey()
    const transaction = transferHistoryController?.graph === graph ? transferHistoryController.capture(forward) : null
    viewHistoryBusy = true
    viewEffectTail = viewEffectTail.then(async () => {
      if (!current()) throw VIEW_EFFECT_CANCELLED
      await effect(forward, current)
    }).catch(async (error) => {
      queuedViewHistory.length = 0
      if (current() && transaction) {
        // Restore the captured native transaction; never invert whatever command became top later.
        transaction.rollback()
        viewHistoryToken = graph?.getCellById(VIEW_HISTORY_ID)?.getData()?.viewHistoryToken || 0
        syncMovedPositionsAfterHistory()
        await flushPendingSaves(false, canvasProjectId).catch(() => {})
        updateUndoRedoFlags()
      }
      if (error !== VIEW_EFFECT_CANCELLED && current()) reportCanvasSaveFailure('布局撤销', error)
    }).finally(() => {
      transaction?.release()
      viewHistoryBusy = false
      updateUndoRedoFlags()
      drainViewHistoryQueue()
    })
  }
}
function clearTransferPreview() {
  if (!graph) return
  const previous = isSyncingGraph
  isSyncingGraph = true
  try { graph.getNodes().filter((node) => node.getData()?.isTransferGhost).forEach((node) => graph!.removeNode(node)) }
  finally { isSyncingGraph = previous }
}
function renderTransferPreview(plan: TransferPlan | null) {
  clearTransferPreview()
  if (!graph || !plan || !layoutTransferVisible.value || transferOpenContext !== canvasContextKey.value) return
  const previous = isSyncingGraph
  isSyncingGraph = true
  try {
    for (const match of plan.matches) {
      if (!visibleCanvasDeviceIdSet.value.has(match.targetId)) continue
      const cell = graph.getCellById(match.targetId)
      if (!cell?.isNode()) continue
      const size = cell.getSize()
      const device = store.devices.find((row) => row.id === match.targetId)
      graph.addNode({ id: 'transfer_ghost_' + match.targetId, x: match.x, y: match.y, ...size, zIndex: 30,
        data: { isTransferGhost: true }, attrs: {
          body: { fill: '#dbeafe', fillOpacity: 0.3, stroke: match.confidence < 0.5 ? '#d97706' : '#2563eb', strokeWidth: 1.5, strokeDasharray: '6 4', pointerEvents: 'none' },
          label: { text: device?.hostname || '', fill: '#2563eb', fontSize: 11, pointerEvents: 'none' }
        } })
    }
  } finally { isSyncingGraph = previous }
}
const TRANSFER_DISPLAY_KEYS = ['nodeStyle', 'labelFields', 'canvasTheme', 'customBgColor', 'gridMode', 'showRoomFrames', 'showDomainFrames', 'showMiniMap', 'neighborHighlight', 'portLabelMode', 'frameGroupMode', 'arrangePrefs', 'edgeRouting', 'aggregateLinksMode'] as const
function transferDisplayPrefs(source: Record<string, any> | null | undefined) {
  if (!source) return null
  const normalized = normalizeSavedCanvasPrefs(source)
  return Object.fromEntries(TRANSFER_DISPLAY_KEYS.filter((key) => key in source).map((key) => [key, structuredClone(normalized[key])]))
}
function applyTransferDisplayPrefs(values: Record<string, any> | null) {
  if (!values) return
  suppressPrefsSaveCount++
  suppressNextDeviceSyncOnce()
  try {
    for (const key of TRANSFER_DISPLAY_KEYS) {
      if (!(key in values)) continue
      if (key === 'aggregateLinksMode') store.aggregateLinksMode = values[key]
      else (prefs as any)[key] = structuredClone(values[key])
    }
  } finally { suppressPrefsSaveCount-- }
  scheduleSaveCanvasPrefs()
}
async function persistTransferColors(pid: string, colors: Map<string, string>, current?: () => boolean) {
  const groups = new Map<string, string[]>()
  for (const [id, color] of colors) groups.set(color, [...(groups.get(color) || []), id])
  for (const [color, ids] of groups) {
    if (current && !current()) throw VIEW_EFFECT_CANCELLED
    await api.batchUpdateDeviceColors(pid, ids, color)
    if (current && !current()) throw VIEW_EFFECT_CANCELLED
  }
}
function setTransferColors(colors: Map<string, string>) {
  suppressNextDeviceSyncOnce()
  for (const device of store.devices) if (colors.has(device.id)) device.canvas_color = colors.get(device.id)!
}
async function applyLayoutTransfer(payload: { plan: TransferPlan; sourceDetail?: CanvasLayoutDetail; template?: LayoutTransferTemplate; options: TransferOptions & { copyDisplayPrefs: boolean; copyAnnotations: boolean } }) {
  const pid = canvasProjectId, contextKey = canvasContextKey.value, ownershipKey = viewHistoryContextKey()
  if (transferApplying.value || !graph || !pid || store.currentProject?.id !== pid || contextKey !== transferOpenContext || !layoutTransferVisible.value) return
  const current = () => canvasProjectId === pid && store.currentProject?.id === pid && (transaction !== null || canvasContextKey.value === contextKey) && viewHistoryContextKey() === ownershipKey
  const allowed = new Set(transferTargetIds.value)
  const matches = payload.plan.matches.filter((match) => allowed.has(match.targetId) && visibleCanvasDeviceIdSet.value.has(match.targetId) && Number.isFinite(match.x) && Number.isFinite(match.y))
  if (!matches.length) return
  const beforeColors = new Map<string, string>(), afterColors = new Map<string, string>()
  for (const match of matches) {
    const device = store.devices.find((row) => row.id === match.targetId)
    if (device && payload.options.copyColors !== false && match.color !== undefined && match.color !== device.canvas_color) {
      beforeColors.set(device.id, device.canvas_color || '')
      afterColors.set(device.id, match.color)
    }
  }
  const beforePrefs = transferDisplayPrefs(serializeCanvasPrefsPayload())
  const afterPrefs = payload.options.copyDisplayPrefs ? transferDisplayPrefs(payload.sourceDetail?.prefs || payload.template?.prefs) : null
  const focusTargets = payload.options.mode !== 'in_place' && !!payload.options.mode
  let cloned: CanvasAnnotation[] = []
  const clonePayloads: Partial<CanvasAnnotation>[] = []
  if (payload.options.copyAnnotations && payload.sourceDetail) {
    const sourcePositions = new Map(payload.sourceDetail.positions.map((position) => [position.device_id, position]))
    for (const match of matches) {
      if (!match.sourceId) continue
      const sourcePosition = sourcePositions.get(match.sourceId)
      if (!sourcePosition) continue
      for (const annotation of payload.sourceDetail.annotations.filter((row) => row.linked_device_id === match.sourceId)) {
        const { id, created_at, updated_at, ...values } = annotation
        clonePayloads.push({ ...values, linked_device_id: match.targetId, x: annotation.x + match.x - sourcePosition.canvas_x, y: annotation.y + match.y - sourcePosition.canvas_y })
      }
    }
  }
  transferApplying.value = true
  let committed = false
  let transferEffectToken = 0
  let rollbackPrefs = () => {}
  let transaction: ReturnType<NonNullable<typeof transferHistoryController>['capture']> | null = null
  let checkpoint: ReturnType<NonNullable<typeof transferHistoryController>['checkpoint']> | undefined
  let appliedPrefs: Record<string, any> | null = null
  try {
    await viewEffectTail
    const { createTransferHistoryController, createTransferHistoryEffect, transferPrefsRollback } = await import('@/utils/canvas_transfer_history')
    rollbackPrefs = () => applyTransferDisplayPrefs(transferPrefsRollback(beforePrefs, appliedPrefs, transferDisplayPrefs(serializeCanvasPrefsPayload())))
    if (!graph) return
    if (transferHistoryController?.graph !== graph) transferHistoryController = createTransferHistoryController(graph)
    viewHistoryBusy = true
    await flushPendingSaves(false, pid)
    if (!current()) return
    await persistTransferColors(pid, afterColors)
    for (const values of clonePayloads) {
      if (!current()) break
      cloned.push(await api.createAnnotation(pid, values))
    }
    if (!current()) {
      await persistTransferColors(pid, beforeColors)
      for (const annotation of cloned) await api.deleteAnnotation(pid, annotation.id)
      return
    }
    clearTransferPreview()
    const owner = store.captureProjectContext()
    const restoreEffect = createTransferHistoryEffect({
      pid, initialClones: cloned, clonePayloads, beforeColors, afterColors, beforePrefs, afterPrefs,
      getAnnotations: () => store.annotations,
      replaceAnnotations: (rows) => { store.annotations = rows },
      getDisplayPrefs: () => transferDisplayPrefs(serializeCanvasPrefsPayload()),
      applyDisplayPrefs: applyTransferDisplayPrefs,
      ownsProject: () => !!owner && store.isProjectContextCurrent(owner) && canvasProjectId === pid,
      persistColors: (colors, current) => persistTransferColors(pid, colors, current),
      setColors: setTransferColors, suppressSync: suppressNextDeviceSyncOnce,
      rebuild: () => syncGraphFromStore({ immediate: true, preserveHistory: true }),
      flush: () => flushPendingSaves(false, pid), cancelled: VIEW_EFFECT_CANCELLED,
      reportFailure: reportCanvasSaveFailure,
      remapAnnotations: (ids) => transferHistoryController?.remapAnnotations(ids)
    })
    checkpoint = transferHistoryController!.checkpoint()
    suppressPosHandler = true
    try {
      graph.batchUpdate('apply-layout-transfer', () => {
        for (const match of matches) {
          const cell = graph!.getCellById(match.targetId)
          if (cell?.isNode()) cell.position(match.x, match.y)
        }
        recordViewEffect(restoreEffect)
        transferEffectToken = viewHistoryToken
      })
    } finally { suppressPosHandler = false }
    transaction = transferHistoryController!.capture(true)
    setTransferColors(afterColors)
    if (afterPrefs) applyTransferDisplayPrefs(afterPrefs)
    suppressNextDeviceSyncOnce()
    store.annotations.push(...cloned)
    queueDevicePatches(pid, matches.map((match) => ({ id: match.targetId, canvas_x: match.x, canvas_y: match.y })))
    layoutTransferVisible.value = false
    syncGraphFromStore({ immediate: true, preserveHistory: true })
    if (focusTargets && graph) {
      const cells = matches.map((match) => graph!.getCellById(match.targetId)).filter((cell): cell is Node => !!cell?.isNode())
      const bounds = graph.getCellsBBox(cells)
      if (bounds) graph.zoomToRect(bounds, { padding: 56, maxScale: 1.2 })
    }
    appliedPrefs = transferDisplayPrefs(serializeCanvasPrefsPayload())
    updateUndoRedoFlags()
    await flushPendingSaves(false, pid)
    if (!current()) throw VIEW_EFFECT_CANCELLED
    committed = true
    message.success('已套用布局，可一步撤销')
  } catch (error: any) {
    if (!committed) {
      await persistTransferColors(pid, beforeColors).catch((rollback) => reportCanvasSaveFailure('布局颜色回滚', rollback))
      for (const annotation of cloned) await api.deleteAnnotation(pid, annotation.id).catch((rollback) => reportCanvasSaveFailure('布局备注回滚', rollback))
      if (current() && transaction) {
        const ids = new Set(cloned.map((annotation) => annotation.id))
        suppressNextDeviceSyncOnce()
        store.annotations = store.annotations.filter((annotation) => !ids.has(annotation.id))
        setTransferColors(beforeColors)
        if (afterPrefs) rollbackPrefs()
        viewEffects.delete(transferEffectToken)
        transaction.rollback(checkpoint)
        viewHistoryToken = graph?.getCellById(VIEW_HISTORY_ID)?.getData()?.viewHistoryToken || 0
        syncMovedPositionsAfterHistory()
        syncGraphFromStore({ immediate: true, preserveHistory: true })
        await flushPendingSaves(false, pid).catch((rollback) => reportCanvasSaveFailure('布局状态回滚', rollback))
        updateUndoRedoFlags()
      }
    }
    if (current() && error !== VIEW_EFFECT_CANCELLED) message.error(error?.message || '套用布局失败')
  } finally {
    transaction?.release()
    transferApplying.value = false
    viewHistoryBusy = false
    drainViewHistoryQueue()
  }
}
const edgeRouterOptions = [
  { label: '直线', value: 'direct' }, { label: '智能避障正交', value: 'manhattan' },
  { label: '基础正交', value: 'orth' }, { label: 'ELK 正交路径', value: 'elk_orth' }
]
const edgeConnectorOptions = [{ label: '圆角', value: 'rounded' }, { label: '跨线跳线', value: 'jumpover' }, { label: '直角', value: 'normal' }]
const layoutTransferVisible = ref(false)
const transferApplying = ref(false)
const transferTargetIds = computed(() => {
  const selected = store.selectedDeviceIds.filter((id) => visibleCanvasDeviceIdSet.value.has(id))
  return selected.length ? selected : visibleOnCanvasDevs.value.map((d) => d.id)
})
const canvasContextKey = computed(() => JSON.stringify([store.currentProject?.id, store.projectEpoch, store.activeCanvasLayoutId, prefs.filter, prefs.nodeStyle, prefs.labelFields, props.active, store.loadingProject]))
let transferOpenContext = ''
function openLayoutTransfer() {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  if (!props.active || store.loadingProject || !graph || canvasProjectId !== store.currentProject?.id) return
  commitDirtyMovedNodes(true)
  layoutPopoverVisible.value = false
  transferOpenContext = canvasContextKey.value
  layoutTransferVisible.value = true
}
const VIEW_BAR_COLLAPSED_COUNT = 3
const VIEW_BAR_EXPANDED_KEY = 'lingtopo.topology.view-bar-expanded'
const VIEW_BAR_LONG_PRESS_MS = 420
const VIEW_BAR_PRESS_MOVE_TOLERANCE = 6
function readViewBarExpanded(): boolean {
  try {
    return localStorage.getItem(VIEW_BAR_EXPANDED_KEY) !== 'false'
  } catch {
    return true
  }
}
const viewBarExpanded = ref(readViewBarExpanded())
const hasOverflowCanvasLayouts = computed(() => store.canvasLayouts.length > VIEW_BAR_COLLAPSED_COUNT)
const displayedCanvasLayouts = computed(() =>
  viewBarExpanded.value || !hasOverflowCanvasLayouts.value
    ? store.canvasLayouts
    : store.canvasLayouts.slice(0, VIEW_BAR_COLLAPSED_COUNT)
)
function toggleViewBarExpanded() {
  viewBarExpanded.value = !viewBarExpanded.value
  try {
    localStorage.setItem(VIEW_BAR_EXPANDED_KEY, String(viewBarExpanded.value))
  } catch {
    // ignore storage quota errors
  }
}
const layoutPopoverVisible = ref(false)
const layoutModalVisible = ref(false)
const layoutModalMode = ref<'create' | 'edit'>('create')
const editingLayoutId = ref('')
const savingLayout = ref(false)
const switchingLayoutId = ref('')
const viewChipDraggingId = ref('')
const viewChipDropIndex = ref<number | null>(null)
const viewChipPreviewOrder = ref<string[] | null>(null)
const viewChipGhost = ref<ViewChipGhostState | null>(null)
const viewBarReorderSaving = ref(false)
const layoutForm = reactive({
  name: '',
  description: ''
})

const renderedCanvasLayouts = computed(() => {
  const base = displayedCanvasLayouts.value
  const preview = viewChipPreviewOrder.value
  if (!viewChipDraggingId.value || !preview?.length) return base
  const byId = new Map(base.map((lay) => [lay.id, lay]))
  const ordered: CanvasLayoutSummary[] = []
  const included = new Set<string>()
  for (const id of preview) {
    const lay = byId.get(id)
    if (lay && !included.has(id)) {
      ordered.push(lay)
      included.add(id)
    }
  }
  for (const lay of base) {
    if (!included.has(lay.id)) ordered.push(lay)
  }
  return ordered
})
const viewChipGhostLayout = computed(() => {
  const ghost = viewChipGhost.value
  if (!ghost) return null
  return store.canvasLayouts.find((lay) => lay.id === ghost.layoutId) || null
})
const viewChipGhostStyle = computed(() => {
  const ghost = viewChipGhost.value
  if (!ghost) return {}
  return {
    width: `${ghost.width}px`,
    height: `${ghost.height}px`,
    transform: `translate3d(${ghost.left}px, ${ghost.top}px, 0) scale(1.06)`
  }
})
const viewChipPlaceholderStyle = computed(() => {
  const ghost = viewChipGhost.value
  if (!ghost) return {}
  return {
    width: `${ghost.width}px`,
    height: `${ghost.height}px`
  }
})

const activeCanvasLayout = computed(
  () => store.canvasLayouts.find((l) => l.id === store.activeCanvasLayoutId) || null
)
const layoutBaseline = ref('')
const layoutBaselineId = ref('')
function canvasViewFingerprint(): string {
  // Global canvas style/display settings and viewport are excluded from saved views.
  return JSON.stringify({
    devices: store.devices.map((device) => [device.id, device.on_canvas, device.canvas_x, device.canvas_y, device.canvas_color]).sort((a, b) => String(a[0]).localeCompare(String(b[0]))),
    annotations: store.annotations.map(({ created_at, updated_at, ...annotation }) => annotation),
    prefs: serializeCanvasViewPrefsPayload()
  })
}
const canvasViewDirty = computed(() => Boolean(activeCanvasLayout.value && layoutBaselineId.value === activeCanvasLayout.value.id && layoutBaseline.value && canvasViewFingerprint() !== layoutBaseline.value))
function setCanvasViewBaseline(snapshot = canvasViewFingerprint()) {
  layoutBaselineId.value = store.activeCanvasLayoutId
  layoutBaseline.value = snapshot
}
function protectCanvasViewSwitch(action: () => void) {
  const pid = canvasProjectId
  if (!pid || pid !== store.currentProject?.id) return
  const current = store.guardProjectResources(pid, [])
  const active = activeCanvasLayout.value
  if (!canvasViewDirty.value || !active) { action(); return }
  dialog.warning({
    title: '当前视图有未保存更改',
    content: '当前布局、筛选或标注尚未更新到命名视图。可以先保存当前视图再切换，或直接切换；关闭对话框可取消。',
    positiveText: '先保存并切换',
    negativeText: '直接切换',
    onPositiveClick: async () => {
      if (!current() || canvasProjectId !== pid) return false
      if (!await overwriteCanvasLayout(active)) return false
      if (current() && canvasProjectId === pid) action()
    },
    onNegativeClick: () => { if (current() && canvasProjectId === pid) action() }
  })
}
async function switchToRealtimeView(confirmed = false) {
  if (!confirmed && canvasViewDirty.value) {
    protectCanvasViewSwitch(() => { void switchToRealtimeView(true) })
    return
  }
  const pid = store.currentProject?.id
  if (!pid || pid !== canvasProjectId || switchingLayoutId.value) return
  const operation = beginLayoutOperation(pid, ['canvas'])
  switchingLayoutId.value = '__realtime__'
  try {
    await flushPendingSaves(false, pid)
    if (!operation.current()) return
    operation.reserve()
    await api.clearActiveCanvasLayout(pid)
    if (!operation.current()) return
    resetCanvasFilter()
    store.activeCanvasLayoutId = ''
    layoutBaseline.value = ''
    layoutBaselineId.value = ''
  } catch (error: any) {
    if (operation.current()) message.error(error?.message || '切换实时画布失败')
  } finally {
    if (operation.latest()) switchingLayoutId.value = ''
  }
}

function formatLayoutTime(t?: string) {
  if (!t) return '-'
  return t.replace('T', ' ').slice(0, 16)
}

function openSaveLayoutModal() {
  layoutModalMode.value = 'create'
  editingLayoutId.value = ''
  layoutForm.name = ''
  layoutForm.description = ''
  layoutPopoverVisible.value = false
  layoutModalVisible.value = true
}

function openEditLayoutModal(lay: CanvasLayoutSummary) {
  layoutModalMode.value = 'edit'
  editingLayoutId.value = lay.id
  layoutForm.name = lay.name
  layoutForm.description = lay.description || ''
  layoutPopoverVisible.value = false
  layoutModalVisible.value = true
}

let layoutOperationSequence = 0
function beginLayoutOperation(pid: string, resources: string[]) {
  const seq = ++layoutOperationSequence
  let guard = store.guardProjectResources(pid, [])
  return {
    current: () => seq === layoutOperationSequence && canvasProjectId === pid && guard(),
    reserve: () => { guard = store.guardProjectResources(pid, resources) },
    latest: () => seq === layoutOperationSequence
  }
}

interface ViewChipPressState {
  layoutId: string
  fromIndex: number
  startX: number
  startY: number
  lastX: number
  lastY: number
  rect: { left: number; top: number; width: number; height: number }
  target: HTMLElement | null
  bar: HTMLElement | null
  timer: ReturnType<typeof setTimeout> | null
  active: boolean
}
interface ViewChipGhostState {
  layoutId: string
  left: number
  top: number
  width: number
  height: number
  offsetX: number
  offsetY: number
}
let viewChipPress: ViewChipPressState | null = null
let suppressViewChipClickUntil = 0
let viewChipFlipSequence = 0
const activeViewChipAnimations = new Map<string, Animation>()
const processedViewChipMoveEvents = new WeakSet<Event>()
const processedViewChipUpEvents = new WeakSet<Event>()
const VIEW_CHIP_FLIP_SELECTOR = '.canvas-view-chip[data-layout-id], .canvas-view-chip-placeholder[data-layout-placeholder]'

function attachViewChipGlobalListeners() {
  if (typeof window === 'undefined') return
  window.addEventListener('pointermove', onViewBarPointerMove)
  window.addEventListener('pointerup', onViewBarPointerUp)
  window.addEventListener('pointercancel', onViewBarPointerCancel)
  window.addEventListener('mousemove', onViewBarPointerMove)
  window.addEventListener('mouseup', onViewBarPointerUp)
}

function detachViewChipGlobalListeners() {
  if (typeof window === 'undefined') return
  window.removeEventListener('pointermove', onViewBarPointerMove)
  window.removeEventListener('pointerup', onViewBarPointerUp)
  window.removeEventListener('pointercancel', onViewBarPointerCancel)
  window.removeEventListener('mousemove', onViewBarPointerMove)
  window.removeEventListener('mouseup', onViewBarPointerUp)
}

function resetViewChipPress() {
  if (viewChipPress?.timer) clearTimeout(viewChipPress.timer)
  viewChipPress = null
  viewChipFlipSequence++
  viewChipDraggingId.value = ''
  viewChipDropIndex.value = null
  viewChipPreviewOrder.value = null
  viewChipGhost.value = null
  detachViewChipGlobalListeners()
}

function startViewChipPress(lay: CanvasLayoutSummary, index: number, event: MouseEvent) {
  if (event.button !== undefined && event.button !== 0) return
  if (switchingLayoutId.value || savingLayout.value || viewBarReorderSaving.value) return
  resetViewChipPress()
  const target = event.currentTarget instanceof HTMLElement ? event.currentTarget : null
  const barCandidate = target?.closest('.canvas-view-bar')
  const bar = barCandidate instanceof HTMLElement ? barCandidate : null
  const startX = Number.isFinite(event.clientX) ? event.clientX : 0
  const startY = Number.isFinite(event.clientY) ? event.clientY : 0
  const targetRect = target?.getBoundingClientRect()
  const rect = {
    left: targetRect?.left ?? 0,
    top: targetRect?.top ?? 0,
    width: targetRect?.width ?? 0,
    height: targetRect?.height ?? 0
  }
  const press: ViewChipPressState = {
    layoutId: lay.id,
    fromIndex: index,
    startX,
    startY,
    lastX: startX,
    lastY: startY,
    rect,
    target,
    bar,
    timer: null,
    active: false
  }
  press.timer = setTimeout(() => {
    if (viewChipPress !== press) return
    press.timer = null
    press.active = true
    const previewOrder = displayedCanvasLayouts.value.map((item) => item.id)
    if (!previewOrder.includes(press.layoutId)) return
    const width = press.rect.width > 0 ? press.rect.width : Math.max(press.target?.offsetWidth || 0, 48)
    const height = press.rect.height > 0 ? press.rect.height : 24
    viewChipDraggingId.value = press.layoutId
    viewChipPreviewOrder.value = previewOrder
    viewChipDropIndex.value = previewOrder.indexOf(press.layoutId)
    viewChipGhost.value = {
      layoutId: press.layoutId,
      left: press.rect.left,
      top: press.rect.top,
      width,
      height,
      offsetX: press.startX - press.rect.left,
      offsetY: press.startY - press.rect.top
    }
  }, VIEW_BAR_LONG_PRESS_MS)
  viewChipPress = press
  attachViewChipGlobalListeners()
}

function viewChipElementKey(el: HTMLElement): string {
  return el.dataset.layoutId || el.dataset.layoutPlaceholder || ''
}

function captureViewChipRects(bar: HTMLElement | null): Map<string, DOMRect> {
  const rects = new Map<string, DOMRect>()
  if (!bar) return rects
  bar.querySelectorAll<HTMLElement>(VIEW_CHIP_FLIP_SELECTOR).forEach((el) => {
    const key = viewChipElementKey(el)
    if (key) rects.set(key, el.getBoundingClientRect())
  })
  return rects
}

function animateViewChipFlip(previous: Map<string, DOMRect>, sequence: number) {
  if (sequence !== viewChipFlipSequence) return
  const bar = viewChipPress?.bar
  if (!bar) return
  bar.querySelectorAll<HTMLElement>(VIEW_CHIP_FLIP_SELECTOR).forEach((el) => {
    const key = viewChipElementKey(el)
    const prev = previous.get(key)
    if (!key || !prev) return
    const running = activeViewChipAnimations.get(key)
    if (running) {
      running.cancel()
      activeViewChipAnimations.delete(key)
    }
    const next = el.getBoundingClientRect()
    const dx = prev.left - next.left
    const dy = prev.top - next.top
    if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5) return
    if (typeof el.animate !== 'function') return
    const animation = el.animate(
      [
        { transform: `translate3d(${dx}px, ${dy}px, 0)` },
        { transform: 'translate3d(0, 0, 0)' }
      ],
      { duration: 200, easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)' }
    )
    activeViewChipAnimations.set(key, animation)
    animation.onfinish = () => {
      if (activeViewChipAnimations.get(key) === animation) activeViewChipAnimations.delete(key)
    }
    animation.oncancel = () => {
      if (activeViewChipAnimations.get(key) === animation) activeViewChipAnimations.delete(key)
    }
  })
}

function moveViewChipTo(targetIndex: number) {
  const order = viewChipPreviewOrder.value
  const draggedId = viewChipDraggingId.value
  if (!order?.length || !draggedId) return
  const fromIndex = order.indexOf(draggedId)
  if (fromIndex < 0) return
  const clamped = Math.max(0, Math.min(order.length - 1, targetIndex))
  if (clamped === fromIndex) return
  const next = order.slice()
  const [moved] = next.splice(fromIndex, 1)
  if (!moved) return
  next.splice(clamped, 0, moved)
  const sequence = ++viewChipFlipSequence
  const previous = captureViewChipRects(viewChipPress?.bar || null)
  viewChipPreviewOrder.value = next
  viewChipDropIndex.value = clamped
  void nextTick(() => animateViewChipFlip(previous, sequence))
}

function viewChipBarHasGeometry(bar: HTMLElement | null): boolean {
  if (!bar) return false
  return Array.from(bar.querySelectorAll<HTMLElement>('.canvas-view-chip[data-layout-id]')).some((el) => {
    const rect = el.getBoundingClientRect()
    return rect.width > 0 && Number.isFinite(rect.left)
  })
}

function resolveViewChipDropIndex(clientX: number, clientY: number, event: MouseEvent): number | null {
  const preview = viewChipPreviewOrder.value
  if (!viewChipPress || !preview?.length) return null
  const total = preview.length
  if (total <= 1) return 0
  const bar = viewChipPress.bar
  if (bar) {
    const chips = Array.from(bar.querySelectorAll<HTMLElement>('.canvas-view-chip[data-layout-id]'))
    if (chips.length) {
      const rects = chips.map((el) => el.getBoundingClientRect())
      const hasGeometry = rects.some((rect) => rect.width > 0 && Number.isFinite(rect.left))
      if (hasGeometry) {
        let insertion = chips.length
        for (let i = 0; i < chips.length; i++) {
          const rect = rects[i]
          if (clientX < rect.left + rect.width / 2) {
            insertion = i
            break
          }
        }
        return Math.max(0, Math.min(total - 1, insertion))
      }
    }
  }
  let targetEl: Element | null = null
  const eventTarget = event.target
  if (eventTarget && typeof (eventTarget as Element).closest === 'function') {
    targetEl = (eventTarget as Element).closest('[data-layout-id]')
  }
  if (!targetEl && typeof document !== 'undefined' && typeof document.elementFromPoint === 'function') {
    try {
      const pointEl = document.elementFromPoint(clientX, clientY)
      if (pointEl) targetEl = pointEl.closest('[data-layout-id]')
    } catch {
      // ignore unsupported hit testing
    }
  }
  if (targetEl instanceof HTMLElement) {
    const layoutId = targetEl.dataset?.layoutId
    if (layoutId) {
      const found = preview.indexOf(layoutId)
      if (found >= 0) return found
    }
  }
  return null
}

function onViewChipPointerEnter(index: number) {
  const press = viewChipPress
  if (!press?.active) return
  // Real browsers use pointer coordinates while moving; pointerenter is only a
  // geometry-less fallback for environments without layout measurements.
  if (viewChipBarHasGeometry(press.bar)) return
  moveViewChipTo(index)
}

function onViewBarPointerMove(event: MouseEvent) {
  const press = viewChipPress
  if (!press) return
  if (processedViewChipMoveEvents.has(event)) return
  processedViewChipMoveEvents.add(event)
  const clientX = Number.isFinite(event.clientX) ? event.clientX : press.lastX
  const clientY = Number.isFinite(event.clientY) ? event.clientY : press.lastY
  if (!press.active) {
    const dx = clientX - press.startX
    const dy = clientY - press.startY
    if (Math.hypot(dx, dy) > VIEW_BAR_PRESS_MOVE_TOLERANCE) resetViewChipPress()
    return
  }
  if (event.cancelable && typeof event.preventDefault === 'function') event.preventDefault()
  press.lastX = clientX
  press.lastY = clientY
  const ghost = viewChipGhost.value
  if (ghost) {
    ghost.left = clientX - ghost.offsetX
    ghost.top = clientY - ghost.offsetY
  }
  const nextIndex = resolveViewChipDropIndex(clientX, clientY, event)
  if (nextIndex !== null) moveViewChipTo(nextIndex)
}

function onViewBarPointerUp(event?: MouseEvent) {
  const press = viewChipPress
  if (!press) return
  if (event) {
    if (processedViewChipUpEvents.has(event)) return
    processedViewChipUpEvents.add(event)
  }
  if (press.active && event?.cancelable && typeof event.preventDefault === 'function') event.preventDefault()
  const wasActive = press.active
  const draggedId = viewChipDraggingId.value
  const previewOrder = viewChipPreviewOrder.value?.slice() || []
  resetViewChipPress()
  if (!wasActive) return
  suppressViewChipClickUntil = Date.now() + 300
  if (!draggedId || previewOrder.length < 2) return
  const base = store.canvasLayouts.slice()
  const byId = new Map(base.map((lay) => [lay.id, lay]))
  const ordered: CanvasLayoutSummary[] = []
  const included = new Set<string>()
  for (const id of previewOrder) {
    const lay = byId.get(id)
    if (lay && !included.has(id)) {
      ordered.push(lay)
      included.add(id)
    }
  }
  for (const lay of base) {
    if (!included.has(lay.id)) ordered.push(lay)
  }
  const changed = ordered.length === base.length && ordered.some((lay, index) => lay.id !== base[index]?.id)
  if (changed) void persistCanvasLayoutOrder(ordered)
}

function onViewBarPointerCancel() {
  if (!viewChipPress) return
  resetViewChipPress()
}

function onViewChipClick(lay: CanvasLayoutSummary) {
  if (Date.now() < suppressViewChipClickUntil) return
  void switchToCanvasLayout(lay)
}

async function persistCanvasLayoutOrder(next: CanvasLayoutSummary[]) {
  const pid = store.currentProject?.id
  if (!pid || pid !== canvasProjectId) return
  const reorderMethod = (api as unknown as {
    reorderCanvasLayouts?: (pid: string, ids: string[]) => Promise<CanvasLayoutSummary[]>
  }).reorderCanvasLayouts
  const previous = store.canvasLayouts.slice()
  const operation = beginLayoutOperation(pid, ['canvas'])
  operation.reserve()
  store.canvasLayouts = next
  if (typeof reorderMethod !== 'function') return
  viewBarReorderSaving.value = true
  try {
    const saved = await reorderMethod(pid, next.map((lay) => lay.id))
    if (!operation.current()) return
    if (Array.isArray(saved) && saved.length) store.canvasLayouts = saved
  } catch (e: any) {
    if (operation.current()) {
      store.canvasLayouts = previous
      message.error(e?.message || '调整视图顺序失败')
    }
  } finally {
    viewBarReorderSaving.value = false
  }
}

async function submitLayoutModal() {
  const pid = store.currentProject?.id
  if (!pid || pid !== canvasProjectId) return
  const name = layoutForm.name.trim()
  if (!name) {
    message.warning('请填写拓扑视图名称')
    return
  }
  const description = layoutForm.description.trim()
  const editId = layoutModalMode.value === 'edit' ? editingLayoutId.value : ''
  const operation = beginLayoutOperation(pid, ['canvas'])
  savingLayout.value = true
  try {
    if (editId) {
      operation.reserve()
      const updated = await api.updateCanvasLayout(pid, editId, { name, description })
      if (!operation.current()) return
      const idx = store.canvasLayouts.findIndex((x) => x.id === updated.id)
      if (idx >= 0) store.canvasLayouts[idx] = updated
      layoutModalVisible.value = false
      message.success('已更新拓扑视图「' + updated.name + '」')
    } else {
      await flushPendingSaves(false, pid)
      if (!operation.current()) return
      operation.reserve()
      const snapshot = canvasViewFingerprint()
      const saved = await api.saveCanvasLayout(pid, {
        name, description, prefs: serializeCanvasViewPrefsPayload()
      })
      if (!operation.current()) return
      store.canvasLayouts = [...store.canvasLayouts.filter((x) => x.id !== saved.id), saved]
      store.activeCanvasLayoutId = saved.id
      setCanvasViewBaseline(snapshot)
      layoutModalVisible.value = false
      message.success('已保存当前拓扑视图「' + saved.name + '」')
    }
  } catch (e: any) {
    if (operation.current()) message.error(e?.message || '操作失败')
  } finally {
    if (operation.latest()) savingLayout.value = false
  }
}

async function overwriteCanvasLayout(lay: CanvasLayoutSummary): Promise<boolean> {
  const pid = store.currentProject?.id
  if (!pid || pid !== canvasProjectId) return false
  const operation = beginLayoutOperation(pid, ['canvas'])
  savingLayout.value = true
  try {
    await flushPendingSaves(false, pid)
    if (!operation.current()) return false
    operation.reserve()
    const snapshot = canvasViewFingerprint()
    const updated = await api.updateCanvasLayout(pid, lay.id, {
      update_snapshot: true, prefs: serializeCanvasViewPrefsPayload()
    })
    if (!operation.current()) return false
    const existingIndex = store.canvasLayouts.findIndex((x) => x.id === updated.id)
    store.canvasLayouts = existingIndex >= 0
      ? store.canvasLayouts.map((x, index) => index === existingIndex ? updated : x)
      : [...store.canvasLayouts, updated]
    store.activeCanvasLayoutId = updated.id
    setCanvasViewBaseline(snapshot)
    message.success('已用当前画布更新视图「' + updated.name + '」')
    return true
  } catch (e: any) {
    if (operation.current()) message.error(e?.message || '更新拓扑视图失败')
    return false
  } finally {
    if (operation.latest()) savingLayout.value = false
  }
}

async function switchToCanvasLayout(lay: CanvasLayoutSummary, confirmed = false) {
  if (!confirmed && canvasViewDirty.value) {
    protectCanvasViewSwitch(() => { void switchToCanvasLayout(lay, true) })
    return
  }
  panController?.flushIfActive()
  const pid = store.currentProject?.id
  if (!pid || pid !== canvasProjectId || switchingLayoutId.value) return
  const operation = beginLayoutOperation(pid, ['devices', 'canvas'])
  switchingLayoutId.value = lay.id
  try {
    await flushPendingSaves(false, pid)
    if (!operation.current()) return
    operation.reserve()
    const res = await api.applyCanvasLayout(pid, lay.id)
    if (!operation.current()) return
    const [devs, canvasState] = await Promise.all([api.listDevices(pid), api.getCanvasState(pid)])
    if (!operation.current()) return
    suppressDeviceSyncCount++
    try {
      store.devices = mergeQueuedDevices(pid, devs || [])
      store.annotations = mergeQueuedAnnotations(pid, canvasState.annotations || [])
      const mergedPrefs = mergeCanvasViewPrefsWithGlobal(res.prefs !== undefined ? res.prefs : canvasState.prefs)
      store.savedCanvasPrefs = mergedPrefs
      applySavedCanvasPrefs(pid, mergedPrefs)
      store.canvasLayouts = canvasState.layouts || []
      store.activeCanvasLayoutId = lay.id
      store.selectedDeviceId = null
      store.selectedDeviceIds = []
      await nextTick()
    } finally {
      suppressDeviceSyncCount = Math.max(0, suppressDeviceSyncCount - 1)
    }
    if (!operation.current()) return
    restoredProjectId = pid
    syncGraphFromStore({ immediate: true })
    if (graph) {
      fitView()
      notifyViewportObservers(true)
    }
    setCanvasViewBaseline()
    layoutPopoverVisible.value = false
    const skipHint = res.skipped_devices > 0 ? '（跳过 ' + res.skipped_devices + ' 台已删除设备）' : ''
    message.success('已切换至拓扑视图「' + lay.name + '」' + skipHint)
  } catch (e: any) {
    if (operation.current()) message.error(e?.message || '切换拓扑视图失败')
  } finally {
    if (operation.latest()) switchingLayoutId.value = ''
  }
}

function confirmDeleteLayout(lay: CanvasLayoutSummary) {
  const pid = canvasProjectId
  if (!pid || pid !== store.currentProject?.id) return
  const current = store.guardProjectResources(pid, [])
  dialog.warning({
    title: '删除拓扑视图',
    content: `确定删除已保存的拓扑视图「${lay.name}」吗？此操作仅删除视图快照，不会影响设备台账或连线。`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      if (!current() || canvasProjectId !== pid || switchingLayoutId.value) return false
      const operation = beginLayoutOperation(pid, ['canvas'])
      operation.reserve()
      try {
        await api.deleteCanvasLayout(pid, lay.id)
        if (!operation.current()) return false
        store.canvasLayouts = store.canvasLayouts.filter((x) => x.id !== lay.id)
        if (store.activeCanvasLayoutId === lay.id) {
          store.activeCanvasLayoutId = ''
        }
        message.success(`已删除拓扑视图「${lay.name}」`)
      } catch (e: any) {
        if (operation.current()) message.error(e?.message || '删除失败')
      }
    }
  })
}

const annModalVisible = ref(false)
const annModalMounted = ref(false)
watch(
  annModalVisible,
  (open) => {
    if (open) annModalMounted.value = true
  },
  { flush: 'sync' }
)
const annModalKind = ref<CanvasAnnotationKind>('text')
const annModalX = ref(180)
const annModalY = ref(120)
const editingAnnotation = ref<CanvasAnnotation | null>(null)

function openNewAnnotationModal(kind: CanvasAnnotationKind, x?: number, y?: number) {
  if (isPreviewMode.value) return
  if (!store.captureProjectContext() || store.currentProject?.id !== canvasProjectId) return
  editingAnnotation.value = null
  annModalKind.value = kind
  if (x !== undefined && y !== undefined) {
    annModalX.value = x
    annModalY.value = y
  } else if (graph && containerRef.value) {
    const pt = graph.clientToLocal({
      x: containerRef.value.getBoundingClientRect().left + containerRef.value.clientWidth * 0.45,
      y: containerRef.value.getBoundingClientRect().top + containerRef.value.clientHeight * 0.35
    })
    annModalX.value = Math.round(pt.x)
    annModalY.value = Math.round(pt.y)
  }
  annModalVisible.value = true
}

const ctxMenu = reactive<{
  visible: boolean
  x: number
  y: number
  localX: number
  localY: number
  kind: 'device' | 'annotation' | 'frame' | 'blank'
  targetId: string
}>({
  visible: false,
  x: 0,
  y: 0,
  localX: 160,
  localY: 120,
  kind: 'blank',
  targetId: ''
})

const ctxDevice = computed(() =>
  ctxMenu.kind === 'device' ? store.devices.find((d) => d.id === ctxMenu.targetId) || null : null
)
const ctxAnnotation = computed(() =>
  ctxMenu.kind === 'annotation' ? store.annotations.find((a) => a.id === ctxMenu.targetId) || null : null
)

function closeContextMenu() {
  ctxMenu.visible = false
}

function openContextMenuAt(clientX: number, clientY: number, kind: 'device' | 'annotation' | 'frame' | 'blank', targetId = '') {
  if (!wrapperRef.value || !graph) return
  const rect = wrapperRef.value.getBoundingClientRect()
  const localPt = graph.clientToLocal({ x: clientX, y: clientY })
  const menuW = 190
  const menuH = kind === 'device' ? 260 : 120
  ctxMenu.x = Math.max(8, Math.min(clientX - rect.left, rect.width - menuW - 8))
  ctxMenu.y = Math.max(8, Math.min(clientY - rect.top, rect.height - menuH - 8))
  ctxMenu.localX = Math.round(localPt.x)
  ctxMenu.localY = Math.round(localPt.y)
  ctxMenu.kind = kind
  ctxMenu.targetId = targetId
  ctxMenu.visible = true
}

async function ctxAction(
  act: 'connect' | 'port_panel' | 'edit' | 'chassis' | 'change_template' | 'clone' | 'remove_canvas' | 'delete_device'
) {
  const dev = ctxDevice.value
  closeContextMenu()
  if (!dev || !store.currentProject) return
  if (isPreviewMode.value && act !== 'edit' && act !== 'port_panel' && act !== 'chassis') return
  if (act === 'connect') {
    setInteractionMode('connect')
    void openPortPickerForNode(dev.id, 'src')
  } else if (act === 'port_panel') {
    emit('open-port-panel', dev)
  } else if (act === 'edit') {
    emit('edit-device', dev)
  } else if (act === 'chassis') {
    emit('config-chassis', dev)
  } else if (act === 'change_template') {
    emit('change-template', dev)
  } else if (act === 'clone') {
    await cloneDeviceList([dev.id])
  } else if (act === 'remove_canvas') {
    await softRemoveDevicesFromCanvas([dev])
  } else if (act === 'delete_device') {
    await softDeleteDevicesToRecycleBin([dev])
  }
}

async function ctxSetColor(color: string) {
  if (isPreviewMode.value) return
  const dev = ctxDevice.value
  closeContextMenu()
  const pid = store.currentProject?.id
  if (!dev || !pid || pid !== canvasProjectId) return
  try {
    await api.batchUpdateDeviceColors(pid, [dev.id], color)
    if (store.currentProject?.id === pid) await store.reloadProjectAll(pid)
  } catch (e: any) {
    message.error(e?.message || '更新设备颜色失败')
  }
}

function openEditAnnotationModal(ann: CanvasAnnotation) {
  if (isPreviewMode.value) return
  if (!store.captureProjectContext() || store.currentProject?.id !== canvasProjectId) return
  editingAnnotation.value = { ...ann }
  annModalVisible.value = true
}

function ctxEditAnnotation() {
  if (isPreviewMode.value) return
  const ann = ctxAnnotation.value
  closeContextMenu()
  if (!ann) return
  openEditAnnotationModal(ann)
}

async function ctxDeleteAnnotation() {
  if (isPreviewMode.value) return
  const ann = ctxAnnotation.value
  closeContextMenu()
  const pid = store.currentProject?.id
  if (!ann || !pid || pid !== canvasProjectId) return
  try {
    await api.deleteAnnotation(pid, ann.id)
    if (store.currentProject?.id !== pid) return
    await store.reloadProjectAll(pid)
    message.success('已删除标注')
  } catch (e: any) {
    message.error(e?.message || '删除标注失败')
  }
}

function ctxAddAnnotationAt(kind: CanvasAnnotationKind) {
  if (isPreviewMode.value) return
  const { localX, localY } = ctxMenu
  closeContextMenu()
  openNewAnnotationModal(kind, localX, localY)
}

const pendingSrc = ref<{
  deviceId: string
  hostname: string
  interfaceId: string
  portName: string
  portRate: string
} | null>(null)
const queuedDstDeviceId = ref<string | null>(null)
const pointerPos = ref<{ x: number; y: number } | null>(null)

let portPickerSeq = 0
let portPickerController: AbortController | null = null

function abortPortPickerRequest() {
  portPickerSeq++
  portPickerController?.abort()
  portPickerController = null
}

const portPicker = reactive<{
  visible: boolean
  deviceId: string
  hostname: string
  step: 'src' | 'dst'
  x: number
  y: number
  loading: boolean
  keyword: string
  ports: DeviceInterface[]
}>({
  visible: false,
  deviceId: '',
  hostname: '',
  step: 'src',
  x: 0,
  y: 0,
  loading: false,
  keyword: '',
  ports: []
})

const filteredPickerPorts = computed(() => {
  const kw = portPicker.keyword.trim().toLowerCase()
  if (!kw) return portPicker.ports
  return portPicker.ports.filter(
    (p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw)
  )
})

const rubberBandLine = computed(() => {
  if (!pendingSrc.value || !graph || !wrapperRef.value) return null
  void viewportTick.value
  const n = graph.getCellById(pendingSrc.value.deviceId)
  if (!n || !n.isNode()) return null
  const center = n.getBBox().center
  const gPt = graph.localToGraph(center.x, center.y)

  const hoveredId = interactionMode.value === 'connect' ? hoveredConnectDeviceId.value : null
  if (hoveredId && hoveredId !== pendingSrc.value.deviceId) {
    const tNode = graph.getCellById(hoveredId)
    const tDev = store.devices.find((d) => d.id === hoveredId)
    if (tNode && tNode.isNode()) {
      const tCenter = tNode.getBBox().center
      const tPt = graph.localToGraph(tCenter.x, tCenter.y)
      const isTargetFull = Boolean(tDev && tDev.total_ports > 0 && tDev.used_ports >= tDev.total_ports)
      return {
        x1: gPt.x,
        y1: gPt.y,
        x2: tPt.x,
        y2: tPt.y,
        snapped: true,
        stroke: isTargetFull ? '#ef4444' : '#10b981'
      }
    }
  }

  if (!pointerPos.value) return null
  return {
    x1: gPt.x,
    y1: gPt.y,
    x2: pointerPos.value.x,
    y2: pointerPos.value.y,
    snapped: false,
    stroke: '#2563eb'
  }
})

const connectHoverHint = computed(() => {
  if (interactionMode.value !== 'connect' || !hoveredConnectDeviceId.value || !graph || !wrapperRef.value) {
    return null
  }
  void viewportTick.value
  const devId = hoveredConnectDeviceId.value
  if (portPicker.visible && portPicker.deviceId === devId) {
    return null
  }
  const dev = store.devices.find((d) => d.id === devId)
  const node = graph.getCellById(devId)
  if (!dev || !node || !node.isNode()) return null

  const bbox = node.getBBox()
  const stageW = wrapperRef.value.clientWidth || 800
  const topCenter = graph.localToGraph(bbox.x + bbox.width / 2, bbox.y)
  const placeBelow = topCenter.y < 92
  const anchorPt = placeBelow ? graph.localToGraph(bbox.x + bbox.width / 2, bbox.y + bbox.height) : topCenter
  const x = Math.max(96, Math.min(Math.round(anchorPt.x), stageW - 96))
  const y = Math.round(anchorPt.y + (placeBelow ? 10 : -10))

  const freePorts = Math.max(0, dev.total_ports - dev.used_ports)
  const isFull = dev.total_ports > 0 && freePorts <= 0
  const isSameSrc = pendingSrc.value?.deviceId === dev.id

  let tone: 'src' | 'full' | 'target' | 'candidate' = 'candidate'
  let actionText = '点击选源端口'
  if (isSameSrc) {
    tone = 'src'
    actionText = '重选源端口'
  } else if (isFull) {
    tone = 'full'
    actionText = '端口已满'
  } else if (pendingSrc.value) {
    tone = 'target'
    actionText = '点击选对端端口'
  }

  const portText = dev.total_ports > 0 ? `空闲 ${freePorts}/${dev.total_ports}口` : '点击查看端口'

  return {
    x,
    y,
    placeBelow,
    tone,
    hostname: dev.hostname,
    portText,
    actionText
  }
})

const canvasVisibility = computed(() => getCanvasVisibility(store.devices, prefs.filter))
const visibleOnCanvasDevs = computed(() => canvasVisibility.value.visibleDevices)
const visibleCanvasDeviceIdSet = computed(() => canvasVisibility.value.visibleIds)
const canvasDevicesCount = computed(() => visibleOnCanvasDevs.value.length)
const totalCanvasDevicesCount = computed(() => store.devices.filter((device) => device.on_canvas).length)
const visibleAnnotations = computed(() => store.annotations.filter((annotation) => !annotation.linked_device_id || visibleCanvasDeviceIdSet.value.has(annotation.linked_device_id)))
const filterTagOptions = computed(() => projectTagOptions(store.devices))
const tagManagerVisible = ref(false)
const linkColorRulesVisible = ref(false)
function openLinkColorRules() {
  if (isPreviewMode.value) return
  linkColorRulesVisible.value = true
}
const linkColorRulesConfig = computed(() => normalizeLinkColorRulesConfig(store.projectSettings.link_color_rules))
const effectiveLinkRules = computed(() => resolveEffectiveLinkRules(store.links, linkColorRulesConfig.value))
const visibleCanvasLinks = computed(() => {
  const visible = visibleCanvasDeviceIdSet.value
  return store.links.filter((link) =>
    visible.has(link.src_device_id) && visible.has(link.dst_device_id) && matchesCanvasLinkFilter(link, prefs.filter)
  )
})
const visibleCanvasLinkIdSet = computed(() => new Set(visibleCanvasLinks.value.map((link) => link.id)))
const visibleCanvasLinkCount = computed(() => visibleCanvasLinks.value.length)
const totalCanvasLinkCount = computed(() => store.links.length)
const canvasLinkTagFilterOptions = computed(() => {
  const counts = new Map<string, { label: string; count: number }>()
  let untaggedCount = 0
  for (const link of store.links) {
    const seen = new Set<string>()
    for (const raw of link.tags || []) {
      const label = raw.trim()
      const key = label.toLowerCase()
      if (!key || seen.has(key)) continue
      seen.add(key)
      const entry = counts.get(key)
      if (entry) entry.count++
      else counts.set(key, { label, count: 1 })
    }
    if (seen.size === 0) untaggedCount++
  }
  return [
    { label: '未打标签', value: UNTAGGED_TAG, count: untaggedCount },
    ...[...counts.values()].sort((a, b) => a.label.localeCompare(b.label, 'zh-CN')).map((entry) => ({ label: entry.label, value: entry.label, count: entry.count }))
  ]
})
const linkLegendItems = computed(() => buildLinkLegend(linkColorRulesConfig.value.rules, effectiveLinkRules.value, visibleCanvasLinkIdSet.value, linkColorRulesConfig.value.legend.only_matched))
const linkLegendPalette = computed(() => legendPaletteForTheme(themeColors.value))
function formatTagFilterMode(mode: 'any' | 'all' | 'exclude') {
  return mode === 'all' ? '同时' : mode === 'exclude' ? '排除' : '任一'
}
const FILTER_FIELDS: Record<string, keyof ProjectDevice> = { region: 'region', room: 'room', tier: 'tier', category: 'category', role: 'role' }
const filterOptions = (key: string) => [...new Set(store.devices.map((device) => String(device[FILTER_FIELDS[key]] || '').trim()).filter(Boolean))].sort((a, b) => a.localeCompare(b, 'zh-CN')).map((value) => ({ label: value, value }))
const formFactorOptions = [{ label: '固定设备', value: 'fixed' }, { label: '机框设备', value: 'chassis' }]
const statusOptions = [{ label: '新增', value: 'new' }, { label: '利旧', value: 'reused' }, { label: '迁移', value: 'relocated' }, { label: '退役', value: 'retired' }]
function resetCanvasFilter() { prefs.filter = normalizeCanvasFilterState(null) }
function restoreCanvasHidden() { prefs.filter.pinnedHiddenIds = []; prefs.filter.pinnedVisibleIds = [] }
function enableCanvasRules() { prefs.filter.enabled = true }
const batchTagModalVisible = ref(false)
const batchTagMode = ref<'append' | 'remove'>('append')
const batchTags = ref<string[]>([])
const batchTagsSaving = ref(false)
let batchTagTarget: { projectId: string; deviceIds: string[]; current: () => boolean } | null = null
function openBatchTagModal(mode: 'append' | 'remove') {
  const pid = canvasProjectId
  if (!pid || store.currentProject?.id !== pid) return
  batchTagTarget = { projectId: pid, deviceIds: store.selectedDeviceIds.filter((id) => visibleCanvasDeviceIdSet.value.has(id)), current: store.guardProjectResources(pid, []) }
  batchTagMode.value = mode
  batchTags.value = []
  batchTagsSaving.value = false
  batchTagModalVisible.value = true
}
async function submitCanvasBatchTags() {
  const target = batchTagTarget
  if (!target || !target.current() || canvasProjectId !== target.projectId || !target.deviceIds.length || !batchTags.value.length || batchTagsSaving.value) return
  const tags = [...batchTags.value]
  const tag_op = batchTagMode.value
  batchTagsSaving.value = true
  const current = store.guardProjectResources(target.projectId, ['devices'])
  const currentSession = () => batchTagTarget === target && batchTagModalVisible.value && target.current() && canvasProjectId === target.projectId
  try {
    await api.batchUpdateDevices(target.projectId, { device_ids: target.deviceIds, tags, tag_op })
    if (!current() || canvasProjectId !== target.projectId) return
    const devices = await api.listDevices(target.projectId)
    if (!current() || canvasProjectId !== target.projectId) return
    store.devices = mergeQueuedDevices(target.projectId, devices || [])
    if (currentSession()) {
      batchTagModalVisible.value = false
      message.success('已更新所选设备标签')
    }
  } catch (error: any) {
    if (currentSession()) message.error(error?.message || '批量标签更新失败')
  } finally {
    if (batchTagTarget === target) batchTagsSaving.value = false
  }
}
watch(batchTagModalVisible, (visible) => {
  if (!visible) {
    batchTagTarget = null
    batchTagsSaving.value = false
  }
}, { flush: 'sync' })
function hideCanvasDevices(ids: readonly string[]) {
  if (isPreviewMode.value) return
  if (canvasProjectId !== store.currentProject?.id) return
  commitDirtyMovedNodes(true)
  const hidden = new Set(prefs.filter.pinnedHiddenIds)
  ids.filter((id) => visibleCanvasDeviceIdSet.value.has(id)).forEach((id) => hidden.add(id))
  prefs.filter.pinnedHiddenIds = [...hidden]
  prefs.filter.pinnedVisibleIds = prefs.filter.pinnedVisibleIds.filter((id) => !hidden.has(id))
  store.selectedDeviceIds = store.selectedDeviceIds.filter((id) => !hidden.has(id))
  if (store.selectedDeviceId && hidden.has(store.selectedDeviceId)) store.selectedDeviceId = null
  closeContextMenu()
}
function selectCanvasConnected(deviceId: string) {
  flushPendingGraphBuild()
const ids = visibleConnectedComponent(deviceId, visibleCanvasLinks.value, visibleCanvasDeviceIdSet.value)
  store.selectedDeviceIds = ids
  store.selectedDeviceId = ids[0] || null
  graph?.cleanSelection?.()
  if (graph) graph.select?.(ids.map((id) => graph!.getCellById(id)).filter(Boolean))
  refreshNodeHighlights()
  closeContextMenu()
}
const HOST_LINE_H = 16
const HOST_MAX_PX = 168

function charVisualPx(ch: string): number {
  const code = ch.charCodeAt(0)
  if (code > 0xff) return 13.5
  if ('WM@%#&'.includes(ch)) return 10.2
  if ((code >= 65 && code <= 90) || (code >= 48 && code <= 57)) return 8.3
  if ('ilI1-.:/|'.includes(ch)) return 5.2
  return 7.5
}

function wrapHostnameLines(hostname: string): string[] {
  const raw = (hostname || '').trim()
  if (!raw) return ['']
  const out: string[] = []
  for (const segment of raw.split(/\r?\n/)) {
    let cur = ''
    let curPx = 0
    for (const ch of segment) {
      const w = charVisualPx(ch)
      if (cur.length > 0 && curPx + w > HOST_MAX_PX) {
        let breakAt = -1
        const minKeep = Math.max(1, Math.floor(cur.length * 0.45))
        for (let i = cur.length - 1; i >= Math.max(minKeep, cur.length - 8); i--) {
          if ('-_/.: '.includes(cur[i])) {
            breakAt = i
            break
          }
        }
        if (breakAt >= 0) {
          out.push(cur.slice(0, breakAt + 1))
          cur = cur.slice(breakAt + 1) + ch
          curPx = Array.from(cur).reduce((sum, c) => sum + charVisualPx(c), 0)
        } else {
          out.push(cur)
          cur = ch
          curPx = w
        }
      } else {
        cur += ch
        curPx += w
      }
    }
    if (cur.length > 0) out.push(cur)
  }
  return out.length > 0 ? out : [raw]
}

function getCardNodeLayout(dev: ProjectDevice) {
  const lines = wrapHostnameLines(dev.hostname)
  const extraHostH = Math.max(0, lines.length - 1) * HOST_LINE_H
  const extraIpRole = (prefs.labelFields.mgmt_ip && dev.mgmt_ip) || (prefs.labelFields.role && dev.role) || (prefs.labelFields.tier && dev.tier) ? 14 : 0
  return {
    text: lines.join('\n'),
    nodeH: CARD_NODE_BASE_H + extraHostH + extraIpRole,
    hostRefY: 40 + extraHostH / 2,
    subRefY: 59 + extraHostH,
    extraRefY: 74 + extraHostH
  }
}

function currentNodeWidth(): number {
  return prefs.nodeStyle === 'compact' ? COMPACT_ICON_W : CARD_NODE_W
}

function isSpaceKey(ev: KeyboardEvent): boolean {
  return ev.code === 'Space' || ev.key === ' '
}

function syncFrameInteractivity() {
  if (!graph) return
  const canInteract = interactionMode.value === 'select' && !spacePanActive.value
  const pointerVal = canInteract ? 'auto' : 'none'
  const cursorVal = canInteract ? 'move' : 'default'
  const update = () => {
    for (const node of graph!.getNodes()) {
      const data = node.getData()
      if (!data?.isDraggableFrame) continue
      if (typeof node.setAttrs === 'function') {
        node.setAttrs({
          box: { style: { pointerEvents: pointerVal, cursor: cursorVal } },
          title: { style: { pointerEvents: pointerVal, cursor: cursorVal } }
        })
      } else if (typeof node.attr === 'function') {
        node.attr('box/style/pointerEvents', pointerVal)
        node.attr('box/style/cursor', cursorVal)
        node.attr('title/style/pointerEvents', pointerVal)
        node.attr('title/style/cursor', cursorVal)
      }
    }
  }
  if (typeof graph.batchUpdate === 'function') {
    graph.batchUpdate('sync-frame-interactivity', update)
  } else {
    update()
  }
}

function applyGraphInteractionState() {
  if (!graph) return
  if (interactionMode.value === 'preview') {
    graph.disableRubberband?.()
    graph.disableSelectionMovable?.()
    graph.disableSelection?.()
    graph.cleanSelection?.()
    graph.enablePanning()
    setAllPortMagnetsOpacity(0)
  } else if (spacePanActive.value && (interactionMode.value === 'select' || interactionMode.value === 'box_select')) {
    graph.disableRubberband?.()
    graph.disableSelectionMovable?.()
    graph.disableSelection?.()
    graph.enablePanning()
    setAllPortMagnetsOpacity(0)
  } else if (interactionMode.value === 'box_select') {
    graph.disablePanning()
    graph.enableSelection?.()
    graph.enableSelectionMovable?.()
    graph.enableRubberband?.()
  } else if (interactionMode.value === 'connect') {
    graph.disableRubberband?.()
    graph.disableSelectionMovable?.()
    graph.enableSelection?.()
    graph.enablePanning()
  } else {
    graph.disableRubberband?.()
    graph.enableSelection?.()
    graph.enableSelectionMovable?.()
    graph.enablePanning()
  }
  syncFrameInteractivity()
}

function setSpacePanActive(active: boolean) {
  const next = active && (interactionMode.value === 'select' || interactionMode.value === 'box_select')
  if (spacePanActive.value === next) return
  if (next) clearHoveredEdgeState(true)
  if (next && activeFrameDrag) {
    if (activeFrameDrag.moved) finalizeFrameDrag()
    else activeFrameDrag = null
  }
  spacePanActive.value = next
  applyGraphInteractionState()
}

function setInteractionMode(mode: 'preview' | 'select' | 'box_select' | 'connect') {
  if (activeFrameDrag) {
    if (activeFrameDrag.moved) finalizeFrameDrag()
    else activeFrameDrag = null
  }
  finishSpacingPreview(false)
  closeContextMenu()
  interactionMode.value = mode
  spacePanActive.value = false
  hoveredConnectDeviceId.value = null
  if (mode !== 'connect') {
    cancelConnectFlow(false)
  } else {
    closePortPicker()
    setAllPortMagnetsOpacity(0)
  }
  if (mode === 'preview') {
    arrangePopoverVisible.value = false
    setAllPortMagnetsOpacity(0)
    if (store.selectedDeviceIds.length > 1) {
      store.selectedDeviceIds = store.selectedDeviceId ? [store.selectedDeviceId] : []
    }
  }
  applyGraphInteractionState()
  refreshNodeHighlights()
}

function cancelConnectFlow(exitConnectMode = false) {
  pendingSrc.value = null
  queuedDstDeviceId.value = null
  hoveredConnectDeviceId.value = null
  closePortPicker()
  if (exitConnectMode) {
    setInteractionMode('select')
  }
  refreshNodeHighlights()
}

function closePortPicker() {
  abortPortPickerRequest()
  portPicker.loading = false
  portPicker.visible = false
  portPicker.deviceId = ''
  portPicker.keyword = ''
  portPicker.ports = []
  refreshNodeHighlights()
}

function categoryTheme(dev: ProjectDevice) {
  let base: { header: string; border: string; bg: string; badge: string; textDark: string }
  if (dev.u_conflict) {
    base = { header: '#dc2626', border: '#dc2626', bg: '#fef2f2', badge: 'U冲突', textDark: '#991b1b' }
  } else if (dev.form_factor === 'chassis') {
    base = { header: '#1e3a8a', border: '#1e3a8a', bg: '#eff6ff', badge: '框式交换', textDark: '#1e3a8a' }
  } else {
    switch (dev.category) {
      case 'Firewall':
        base = { header: '#c2410c', border: '#ea580c', bg: '#fff7ed', badge: '防火墙', textDark: '#9a3412' }
        break
      case 'Router':
        base = { header: '#0f766e', border: '#0d9488', bg: '#f0fdfa', badge: '路由器', textDark: '#115e59' }
        break
      case 'Server':
        base = { header: '#334155', border: '#64748b', bg: '#f8fafc', badge: '服务器', textDark: '#1e293b' }
        break
      case 'Storage':
        base = { header: '#0e7490', border: '#0891b2', bg: '#ecfeff', badge: '存储', textDark: '#155e75' }
        break
      case 'Accessory':
        base = { header: '#7c3aed', border: '#8b5cf6', bg: '#f5f3ff', badge: '附件', textDark: '#5b21b6' }
        break
      case 'Other':
        base = { header: '#475569', border: '#64748b', bg: '#f8fafc', badge: '其他', textDark: '#334155' }
        break
      default:
        base = { header: '#1d4ed8', border: '#3b82f6', bg: '#eff6ff', badge: '交换机', textDark: '#1e3a8a' }
        break
    }
  }

  const custom = (dev.canvas_color || '').trim()
  if (custom && /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(custom)) {
    const light = isLightHex(custom)
    return {
      header: light ? darkenHex(custom, 0.48) : darkenHex(custom, 0.2),
      border: dev.u_conflict ? '#dc2626' : light ? darkenHex(custom, 0.36) : custom,
      bg: custom,
      badge: base.badge,
      textDark: light ? '#0f172a' : '#f8fafc',
      isLightBg: light
    }
  }
  return { ...base, isLightBg: true }
}

function refreshNodeHighlights(force = false, onlyEdgeIds?: Iterable<string>) {
  if (!graph) return
  const overlayNodes = l2l3State.viewMode === 'physical' ? null : computeNodeL2L3Overlays({
    devices: store.devices, vrfs: store.vrfs, l3Interfaces: store.l3Interfaces,
    gatewayGroups: store.gatewayGroups, prefs: l2l3State, vlanTrace: l2l3VlanTrace.value
  })
  const overlayEdges = l2l3State.viewMode === 'physical' ? null : computeEdgeL2L3Overlays({
    links: store.links, lags: store.deviceLags, portConfigs: store.portL2L3Configs,
    l3Interfaces: store.l3Interfaces, vrfs: store.vrfs, prefs: l2l3State, vlanTrace: l2l3VlanTrace.value
  })
  const isConnectMode = interactionMode.value === 'connect'
  const hoveredId = isConnectMode ? hoveredConnectDeviceId.value : null
  const activeDevId = portPicker.visible ? portPicker.deviceId : pendingSrc.value?.deviceId || ''
  const selectedSet = new Set(store.selectedDeviceIds)
  if (store.selectedDeviceId) selectedSet.add(store.selectedDeviceId)

  // Neighbor highlight set
  let neighborSet: Set<string> | null = null
  const primaryId = store.selectedDeviceId
  if (prefs.neighborHighlight && primaryId) {
    neighborSet = new Set([primaryId])
    for (const l of visibleCanvasLinks.value) {
      if (l.src_device_id === primaryId) neighborSet.add(l.dst_device_id)
      if (l.dst_device_id === primaryId) neighborSet.add(l.src_device_id)
    }
  }

  const targetEdgeList = onlyEdgeIds
    ? [...new Set(onlyEdgeIds)].map((id) => graph!.getCellById(id)).filter((c): c is Edge => Boolean(c?.isEdge()))
    : null
  const devById = targetEdgeList ? null : new Map(store.devices.map((d) => [d.id, d]))
  const defaultStrokeWidth = prefs.nodeStyle === 'compact' ? 1.8 : 1.6

  const applyHighlights = () => {
    if (!targetEdgeList && devById) {
      for (const node of graph!.getNodes()) {
        const data = node.getData()
        if (!data?.deviceId) continue
        const dev = devById.get(data.deviceId)
        if (!dev) continue
        const theme = categoryTheme(dev)
        const isHoveredConnect = hoveredId === dev.id
        const isActiveConnect = activeDevId === dev.id
        const isSelected = selectedSet.has(dev.id)
        const isPreviewHovered = interactionMode.value === 'preview' && hoveredDeviceId.value === dev.id && !isSelected
        const dimmed = Boolean(overlayNodes?.get(dev.id)?.dimmed) ||
          (neighborSet !== null && !neighborSet.has(dev.id) && !isHoveredConnect && !isPreviewHovered)

        let modeKey = 'normal'
        if (isHoveredConnect) {
          const isPendingSrc = pendingSrc.value?.deviceId === dev.id
          const isFull = dev.total_ports > 0 && dev.used_ports >= dev.total_ports
          modeKey = isPendingSrc ? 'hover-src' : isFull ? 'hover-full' : pendingSrc.value ? 'hover-dst' : 'hover-cand'
        } else if (isActiveConnect) {
          modeKey = 'active-connect'
        } else if (isSelected) {
          modeKey = 'selected'
        } else if (isPreviewHovered) {
          modeKey = 'preview-hover'
        }
        const sig = `${modeKey}|${dimmed ? 1 : 0}|${theme.border}|${defaultStrokeWidth}`
        if (!force && lastNodeHighlightSig.get(dev.id) === sig) {
          continue
        }
        lastNodeHighlightSig.set(dev.id, sig)

        let patch: Record<string, any>
        if (isHoveredConnect) {
          const isPendingSrc = pendingSrc.value?.deviceId === dev.id
          const isFull = dev.total_ports > 0 && dev.used_ports >= dev.total_ports
          if (isPendingSrc) {
            patch = {
              card: { stroke: '#f59e0b', strokeWidth: 3.4, filter: 'drop-shadow(0 0 8px rgba(245, 158, 11, 0.5))' },
              connectHalo: { opacity: 1, stroke: '#f59e0b', fill: 'rgba(245, 158, 11, 0.18)', strokeDasharray: '' },
              '.': { opacity: dimmed ? 0.22 : 1 }
            }
          } else if (isFull) {
            patch = {
              card: { stroke: '#ef4444', strokeWidth: 3.0, filter: 'drop-shadow(0 0 8px rgba(239, 68, 68, 0.42))' },
              connectHalo: { opacity: 1, stroke: '#ef4444', fill: 'rgba(239, 68, 68, 0.15)', strokeDasharray: '5 3' },
              '.': { opacity: dimmed ? 0.22 : 1 }
            }
          } else if (pendingSrc.value) {
            patch = {
              card: { stroke: '#10b981', strokeWidth: 3.4, filter: 'drop-shadow(0 0 10px rgba(16, 185, 129, 0.52))' },
              connectHalo: { opacity: 1, stroke: '#10b981', fill: 'rgba(16, 185, 129, 0.18)', strokeDasharray: '6 3' },
              '.': { opacity: dimmed ? 0.22 : 1 }
            }
          } else {
            patch = {
              card: { stroke: '#2563eb', strokeWidth: 3.2, filter: 'drop-shadow(0 0 9px rgba(37, 99, 235, 0.48))' },
              connectHalo: { opacity: 1, stroke: '#2563eb', fill: 'rgba(37, 99, 235, 0.16)', strokeDasharray: '' },
              '.': { opacity: dimmed ? 0.22 : 1 }
            }
          }
        } else if (isActiveConnect) {
          patch = {
            card: { stroke: '#f59e0b', strokeWidth: 3.2, filter: 'drop-shadow(0 0 6px rgba(245, 158, 11, 0.35))' },
            connectHalo: { opacity: 0.75, stroke: '#f59e0b', fill: 'rgba(245, 158, 11, 0.10)', strokeDasharray: '' },
            '.': { opacity: dimmed ? 0.22 : 1 }
          }
        } else if (isSelected) {
          patch = {
            card: { stroke: '#f59e0b', strokeWidth: 3.2, filter: 'none' },
            connectHalo: { opacity: 0 },
            '.': { opacity: dimmed ? 0.22 : 1 }
          }
        } else if (isPreviewHovered) {
          patch = {
            card: { stroke: '#3b82f6', strokeWidth: 2.8, filter: 'drop-shadow(0 0 8px rgba(59, 130, 246, 0.42))' },
            connectHalo: { opacity: 0 },
              '.': { opacity: dimmed ? 0.22 : 1 }
          }
        } else {
          patch = {
            card: { stroke: theme.border, strokeWidth: defaultStrokeWidth, filter: 'none' },
            connectHalo: { opacity: 0 },
            '.': { opacity: dimmed ? 0.22 : 1 }
          }
        }

        if (typeof node.setAttrs === 'function') {
          node.setAttrs(patch)
        } else {
          node.attr('card/stroke', patch.card.stroke)
          node.attr('card/strokeWidth', patch.card.strokeWidth)
          node.attr('card/filter', patch.card.filter)
          node.attr('connectHalo', patch.connectHalo)
          node.attr('.', patch['.'])
        }
      }
    }

    const edgeList = targetEdgeList || graph!.getEdges()
    for (const edge of edgeList) {
      if (!edge.isVisible()) continue
      const edata = edge.getData()
      const overlay = (edata?.linkIds || [edge.id]).map((id: string) => overlayEdges?.get(id)).find(Boolean)
      const isEdgeHovered = hoveredEdgeId.value === edge.id
      let nextOpacity = 1
      if (edata?.isSchematic) {
        const linkedId = edata?.linkedDeviceId || ''
        let schDimmed = false
        if (neighborSet !== null && primaryId && linkedId) {
          schDimmed = !neighborSet.has(linkedId)
        }
        nextOpacity = schDimmed ? 0.16 : 1
      } else {
        const srcId = edata?.nodeA
        const dstId = edata?.nodeB
        let edgeDimmed = false
        if (neighborSet !== null && primaryId) {
          edgeDimmed = srcId !== primaryId && dstId !== primaryId
        }
        nextOpacity = isEdgeHovered ? 1 : edgeDimmed ? 0.16 : 1
      }
      let labelDisplay = ''
      let labelOpacity = 1
      let labelFontSize = 10.5
      let labelStrokeWidth = 3.5
      if (edata?.isIndividual) {
        const srcId = edata?.nodeA
        const dstId = edata?.nodeB
        const isNodeFocused =
          selectedSet.has(srcId) ||
          selectedSet.has(dstId) ||
          (hoveredDeviceId.value !== null && (srcId === hoveredDeviceId.value || dstId === hoveredDeviceId.value))
        const showPortLabels =
          prefs.portLabelMode === 'all'
            ? true
            : prefs.portLabelMode === 'focus'
              ? isEdgeHovered || isNodeFocused
              : false
        labelDisplay = showPortLabels ? '' : 'none'
        labelOpacity = isEdgeHovered ? 1 : nextOpacity
        labelFontSize = isEdgeHovered ? 11.5 : 10.5
        labelStrokeWidth = isEdgeHovered ? 4.5 : 3.5
      }
      if (overlay?.dimmed) nextOpacity = Math.min(nextOpacity, 0.16)
      const edgeSig = `${nextOpacity}|${isEdgeHovered ? 1 : 0}|${labelDisplay}|${labelOpacity}|${labelFontSize}|${overlay?.strokeWidth ?? ''}`
      if (!force && lastEdgeHighlightSig.get(edge.id) === edgeSig) {
        continue
      }
      lastEdgeHighlightSig.set(edge.id, edgeSig)
      if (!edata?.isSchematic) {
        const baseW = overlay?.strokeWidth ?? (typeof edata?.baseStrokeWidth === 'number'
          ? edata.baseStrokeWidth
          : edgeVisualStyle(edata?.linkIds, edata?.linkIds?.length || 1, Boolean(edata?.isIndividual)).width)
        edge.setAttrs({
          line: {
            opacity: nextOpacity,
            strokeWidth: isEdgeHovered ? baseW + 1.4 : baseW,
            filter: isEdgeHovered ? 'drop-shadow(0 0 3px rgba(37, 99, 235, 0.45))' : 'none'
          }
        })
      } else {
        edge.attr('line/opacity', nextOpacity)
      }
      if (edata?.isIndividual) {
        const patch = {
          display: labelDisplay,
          opacity: labelOpacity,
          fontSize: labelFontSize,
          strokeWidth: labelStrokeWidth
        }
        if (edge.getLabels().length >= 4 && typeof edge.setPropByPath === 'function') {
          for (const idx of [1, 2] as const) {
            edge.setPropByPath(['labels', String(idx), 'attrs', 'txt'], patch, { async: false })
          }
        } else if (typeof edge.getLabels === 'function' && typeof edge.setLabels === 'function') {
          const labels = edge.getLabels()
          if (labels.length >= 4) {
            const next = labels.map((label, idx) =>
              (idx === 1 || idx === 2) && label.attrs?.txt
                ? { ...label, attrs: { ...label.attrs, txt: { ...label.attrs.txt, ...patch } } }
                : { ...label }
            )
            edge.setLabels(next)
          }
        }
      }
    }
  }

  if (typeof graph.batchUpdate === 'function') {
    graph.batchUpdate('refresh-highlights', applyHighlights)
  } else {
    applyHighlights()
  }
}

async function openPortPickerForNode(deviceId: string, step: 'src' | 'dst') {
  if (!graph || !wrapperRef.value || !store.currentProject) return
  const pid = store.currentProject.id
  if (pid !== canvasProjectId) return
  const dev = store.devices.find((d) => d.id === deviceId)
  const node = graph.getCellById(deviceId)
  if (!dev || !node || !node.isNode()) return
  abortPortPickerRequest()
  const seq = portPickerSeq
  const controller = new AbortController()
  portPickerController = controller
  const isCurrent = () => seq === portPickerSeq && !controller.signal.aborted &&
    store.currentProject?.id === pid && canvasProjectId === pid && portPicker.visible &&
    portPicker.deviceId === deviceId && portPicker.step === step

  const bbox = node.getBBox()
  const rightTop = graph.localToGraph(bbox.x + bbox.width + 10, bbox.y)
  const leftTop = graph.localToGraph(bbox.x - 230, bbox.y)
  const stageW = wrapperRef.value.clientWidth || 800
  const stageH = wrapperRef.value.clientHeight || 500

  let px = rightTop.x
  if (px + 225 > stageW - 12 && leftTop.x >= 12) {
    px = leftTop.x
  }
  px = Math.max(12, Math.min(px, stageW - 230))
  const py = Math.max(52, Math.min(rightTop.y, stageH - 290))

  portPicker.visible = true
  portPicker.deviceId = deviceId
  portPicker.hostname = dev.hostname
  portPicker.step = step
  portPicker.x = Math.round(px)
  portPicker.y = Math.round(py)
  portPicker.keyword = ''
  portPicker.loading = true
  portPicker.ports = []
  refreshNodeHighlights()

  try {
    const list = await http.get<any, DeviceInterface[]>(
      `/projects/${encodeURIComponent(pid)}/devices/${encodeURIComponent(deviceId)}/interfaces`,
      { signal: controller.signal }
    )
    if (isCurrent() && portPicker.visible && portPicker.deviceId === deviceId) {
      portPicker.ports = list || []
    }
  } catch (e: any) {
    if (isCurrent()) {
      message.error(`加载设备接口失败: ${e?.message || '未知错误'}`)
      closePortPicker()
    }
  } finally {
    if (isCurrent()) {
      portPicker.loading = false
      portPickerController = null
    }
  }
}

function onSelectPortFromPicker(port: DeviceInterface) {
  if (port.occupied_link_id) return
  const devId = portPicker.deviceId
  const hostname = portPicker.hostname

  if (portPicker.step === 'src') {
    pendingSrc.value = {
      deviceId: devId,
      hostname,
      interfaceId: port.id,
      portName: port.port_name,
      portRate: port.port_rate
    }
    const nextDst = queuedDstDeviceId.value
    queuedDstDeviceId.value = null
    closePortPicker()
    if (nextDst && nextDst !== devId) {
      void openPortPickerForNode(nextDst, 'dst')
    } else {
      refreshNodeHighlights()
    }
    return
  }

  if (!pendingSrc.value) {
    closePortPicker()
    return
  }
  const src = pendingSrc.value
  pendingSrc.value = null
  queuedDstDeviceId.value = null
  closePortPicker()
  emit('request-connect-devices', {
    srcDeviceId: src.deviceId,
    srcInterfaceId: src.interfaceId,
    dstDeviceId: devId,
    dstInterfaceId: port.id
  })
}

function onWrapperMouseMove(ev: MouseEvent) {
  if (!pendingSrc.value || !wrapperRef.value) return
  const rect = wrapperRef.value.getBoundingClientRect()
  pointerPos.value = {
    x: ev.clientX - rect.left,
    y: ev.clientY - rect.top
  }
}

function updateUndoRedoFlags() {
  if (!graph) return
  canUndo.value = graph.canUndo?.() || false
  canRedo.value = graph.canRedo?.() || false
}

function performCanvasHistory(direction: "undo" | "redo", recovering = false) {
  if (isPreviewMode.value && !recovering) return
  if (viewHistoryBusy && !recovering) {
    queuedViewHistory.push({ direction, context: viewHistoryContextKey(), generation: viewHistoryGeneration })
    return
  }
  finishSpacingPreview(false)
  if (!graph || !(direction === "undo" ? graph.canUndo?.() : graph.canRedo?.())) return
  flushPendingGraphBuild()
  commitDirtyMovedNodes(true)
  const temporaryIds: string[] = []
  // X6 resolves position history targets by cell ID. Temporarily hydrate absent
  // on-canvas nodes so filtering cannot make an undo/redo command a silent no-op.
  const wasSyncing = isSyncingGraph
  isSyncingGraph = true
  try {
    for (const device of store.devices) {
      if (!device.on_canvas || graph.getCellById(device.id)) continue
      addDeviceNodeToGraph(device, false)
      temporaryIds.push(device.id)
    }
    for (const annotation of store.annotations) {
      const id = `ann_node_${annotation.id}`
      if (graph.getCellById(id)) continue
      addAnnotationNodeAndEdge(annotation, new Set())
      temporaryIds.push(id)
    }
    graph[direction]()
    syncMovedPositionsAfterHistory()
  } finally {
    for (const id of temporaryIds) graph.removeNode(id)
    renderFrameOverlays()
    isSyncingGraph = wasSyncing
  }
}
function doUndo() { performCanvasHistory("undo") }
function doRedo() { performCanvasHistory("redo") }

function syncMovedPositionsAfterHistory() {
  if (!graph) return
  const devById = new Map(store.devices.map((dev) => [dev.id, dev]))
  for (const n of graph.getNodes()) {
    const data = n.getData()
    if (data?.annotationId) dirtyMovedAnnotationIds.set(data.annotationId, n)
    else if (data?.deviceId) {
      const dev = devById.get(data.deviceId)
      const pos = n.getPosition()
      // Rehydrating an unrelated filtered node must not round or persist it.
      if (dev && (dev.canvas_x !== pos.x || dev.canvas_y !== pos.y)) dirtyMovedDeviceIds.set(data.deviceId, n)
    }
  }
  commitDirtyMovedNodes(false)
  renderFrameOverlays()
  updateUndoRedoFlags()
  notifyViewportObservers(false)
  graphLayoutTick.value++
}

function onGlobalKeyDown(ev: KeyboardEvent) {
  if (!props.active || ev.isComposing) return
  if (ev.key === 'Escape' && spacingPreview) {
    ev.preventDefault()
    finishSpacingPreview(false)
    return
  }
  const target = ev.target as HTMLElement | null
  if (
    target &&
    (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)
  ) {
    return
  }

  if (
    isSpaceKey(ev) &&
    (interactionMode.value === 'select' || interactionMode.value === 'box_select') &&
    !ev.ctrlKey &&
    !ev.metaKey &&
    !ev.altKey &&
    !ev.isComposing &&
    !annModalVisible.value &&
    !bundleDialogVisible.value &&
    !layoutModalVisible.value
  ) {
    ev.preventDefault()
    if (target && target.tagName === 'BUTTON') {
      ;(target as HTMLButtonElement).blur()
    }
    if (!ev.repeat) {
      setSpacePanActive(true)
    }
    return
  }

  if (ev.key === 'Escape') {
    setSpacePanActive(false)
    closeContextMenu()
    if (portPicker.visible || pendingSrc.value) {
      cancelConnectFlow(false)
      return
    }
    if (interactionMode.value === 'box_select' || interactionMode.value === 'connect') {
      setInteractionMode('select')
      return
    }
    if (store.inspectorVisible && !store.portPanelVisible && !document.querySelector('.n-modal-mask')) {
      void store.closeInspector()
    }
    return
  }

  const ctrlOrMeta = ev.ctrlKey || ev.metaKey
  const modalBlocked = annModalVisible.value || bundleDialogVisible.value || layoutModalVisible.value ||
    batchTagModalVisible.value || tagManagerVisible.value || Boolean(document.querySelector('.n-modal-mask'))
  if (modalBlocked && ((ctrlOrMeta && ['z', 'y', 'a', 'd', 'f'].includes(ev.key.toLowerCase())) || ev.key === 'Delete')) return
  if (['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(ev.key) &&
      !ctrlOrMeta && !ev.altKey && !spacePanActive.value && interactionMode.value !== 'connect' && interactionMode.value !== 'preview' &&
      !annModalVisible.value && !bundleDialogVisible.value && !layoutModalVisible.value &&
      !batchTagModalVisible.value && !tagManagerVisible.value &&
      !target?.closest('[role="slider"], [role="combobox"], [role="listbox"], [role="menu"], [role="dialog"], .n-popover, .n-base-select-menu') &&
      !document.querySelector('.n-modal-mask')) {
    finishSpacingPreview(false)
    const nodes = collectArrangeNodes(store.selectedDeviceIds)
    if (nodes.length) {
      ev.preventDefault()
      const step = ev.shiftKey ? 16 : 1
      const dx = ev.key === 'ArrowLeft' ? -step : ev.key === 'ArrowRight' ? step : 0
      const dy = ev.key === 'ArrowUp' ? -step : ev.key === 'ArrowDown' ? step : 0
      commitArrangePositions(nodes.map((n) => ({ id: n.id, x: n.x + dx, y: n.y + dy })))
    }
    return
  }
  if (ctrlOrMeta && ev.key.toLowerCase() === 'z') {
    if (isPreviewMode.value) return
    ev.preventDefault()
    if (ev.shiftKey) doRedo()
    else doUndo()
    return
  }
  if (ctrlOrMeta && ev.key.toLowerCase() === 'y') {
    if (isPreviewMode.value) return
    ev.preventDefault()
    doRedo()
    return
  }
  if (ctrlOrMeta && ev.key.toLowerCase() === 'f') {
    ev.preventDefault()
    searchSelectRef.value?.focus?.()
    return
  }
  if (ctrlOrMeta && ev.key.toLowerCase() === 'a') {
    if (isPreviewMode.value) return
    ev.preventDefault()
    if (!graph) return
    const devNodes = graph.getNodes().filter((n) => n.isVisible() && Boolean(n.getData()?.deviceId))
    graph.resetSelection?.(devNodes)
    return
  }
  if (ctrlOrMeta && ev.key.toLowerCase() === 'd') {
    if (isPreviewMode.value) return
    if (store.selectedDeviceIds.length > 0) {
      ev.preventDefault()
      void cloneSelectedDevices()
    }
    return
  }
  if (
    ev.key === 'Delete' &&
    !ev.ctrlKey &&
    !ev.metaKey &&
    !ev.altKey &&
    !spacePanActive.value &&
    !confirmingHoveredEdgeDelete &&
    !annModalVisible.value &&
    !bundleDialogVisible.value &&
    !layoutModalVisible.value &&
    !batchTagModalVisible.value &&
    !tagManagerVisible.value &&
    !document.querySelector('.n-modal-mask') &&
    hoveredEdgeLinks.value.length > 0
  ) {
    if (isPreviewMode.value) return
    ev.preventDefault()
    const pid = store.currentProject?.id
    if (!pid) return
    const targetLinks = [...hoveredEdgeLinks.value]
    confirmingHoveredEdgeDelete = true
    const resetConfirm = () => {
      confirmingHoveredEdgeDelete = false
    }
    const isSingle = targetLinks.length === 1
    const single = targetLinks[0]
    dialog.warning({
      title: isSingle ? '确认删除连线' : '确认删除聚合连线',
      content: isSingle
        ? `确定要删除该条物理连线吗？\n${single.src_hostname} (${single.src_port_name}) ↔ ${single.dst_hostname} (${single.dst_port_name})（${single.fiber_type || single.part_category}）\n删除后将释放两端端口，可在回收站中恢复。`
        : `当前悬浮的聚合线缆包含 ${targetLinks.length} 条物理连线，确定全部删除吗？删除后将释放对应端口，可在回收站中恢复。`,
      positiveText: '确认删除',
      negativeText: '取消',
      onNegativeClick: resetConfirm,
      onClose: resetConfirm,
      onMaskClick: resetConfirm,
      onAfterLeave: resetConfirm,
      onPositiveClick: async () => {
        try {
          if (isSingle) {
            await api.deleteLink(pid, single.id)
          } else {
            await api.batchDeleteLinks(pid, targetLinks.map((x) => x.id))
          }
          clearHoveredEdgeState(false)
          await store.reloadProjectAll(pid)
          message.success(isSingle ? '已删除该条物理连线' : `已删除 ${targetLinks.length} 条物理连线`)
        } catch (e: any) {
          message.error(e?.message || '删除连线失败')
        } finally {
          resetConfirm()
        }
      }
    })
    return
  }
  if (ev.key === 'Delete' && store.selectedDeviceIds.length > 0 && !annModalVisible.value && !bundleDialogVisible.value) {
    if (isPreviewMode.value) return
    ev.preventDefault()
    if (ev.shiftKey) {
      const devs = store.selectedDeviceIds
        .map((id) => store.devices.find((d) => d.id === id))
        .filter((d): d is ProjectDevice => Boolean(d))
      if (devs.length > 0) void softDeleteDevicesToRecycleBin(devs)
    } else {
      void removeSelectedFromCanvas()
    }
  }
}

function onGlobalKeyUp(ev: KeyboardEvent) {
  if (isSpaceKey(ev) && spacePanActive.value) {
    ev.preventDefault()
    setSpacePanActive(false)
  }
}

function onWindowBlur() {
  clearHoveredEdgeState(true)
  panController?.flushIfActive()
  finishSpacingPreview(false)
  if (activeFrameDrag) {
    if (activeFrameDrag.moved) finalizeFrameDrag({ skipRoutes: true })
    else activeFrameDrag = null
  }
  if (dirtyMovedDeviceIds.size > 0 || dirtyMovedAnnotationIds.size > 0) {
    commitDirtyMovedNodes(false, { skipRoutes: true })
  }
  finishSmartRouteDrag()
  if (spacePanActive.value) {
    setSpacePanActive(false)
  }
}

function onVisibilityChange() {
  if (document.hidden) {
    clearHoveredEdgeState(true)
    panController?.flushIfActive()
    finishSpacingPreview(false)
  }
  if (typeof document !== 'undefined' && document.hidden && spacePanActive.value) {
    setSpacePanActive(false)
  }
}

const DEVICE_PORT_ITEMS = [
  { id: 'p_top', group: 'top' },
  { id: 'p_right', group: 'right' },
  { id: 'p_bottom', group: 'bottom' },
  { id: 'p_left', group: 'left' }
] as const

function makeDevicePortAttrs() {
  const makeCircle = () => ({
    r: 5,
    magnet: true,
    stroke: '#2563eb',
    strokeWidth: 1.5,
    fill: '#ffffff',
    opacity: 0,
    style: { cursor: 'crosshair' }
  })
  return {
    groups: {
      top: { position: 'top', attrs: { circle: makeCircle() } },
      right: { position: 'right', attrs: { circle: makeCircle() } },
      bottom: { position: 'bottom', attrs: { circle: makeCircle() } },
      left: { position: 'left', attrs: { circle: makeCircle() } }
    },
    items: [] as { id: string; group: string }[]
  }
}

const visibleMagnetNodeIds = new Set<string>()

function setNodeMagnetsOpacity(node: any, opacity: number) {
  if (!node?.getPorts) return
  if (opacity > 0) visibleMagnetNodeIds.add(node.id)
  else visibleMagnetNodeIds.delete(node.id)
  const ports = node.getPorts()
  const manualIds = new Set<string>(DEVICE_PORT_ITEMS.map((item) => item.id))
  const present = new Set(ports.map((port: any) => port.id))
  let changed = false
  const items = ports.map((port: any) => {
    if (!manualIds.has(port.id) || (port.attrs?.circle?.opacity ?? 0) === opacity) return port
    changed = true
    return { ...port, attrs: { ...port.attrs, circle: { ...port.attrs?.circle, opacity } } }
  })
  if (opacity > 0) {
    for (const item of DEVICE_PORT_ITEMS) {
      if (present.has(item.id)) continue
      changed = true
      items.push({ ...item, attrs: { circle: { opacity } } })
    }
  }
  // Smart magnets remain invisible. Bypass Scheduler.getEffectedEdges so hovering a
  // high-degree node never triggers synchronous routing/redraw on 20+ connected edges.
  if (changed) {
    const view = graph?.findViewByCell?.(node) as any
    const hasPortView = typeof view?.confirmUpdate === 'function'
    node.setPropByPath(['ports', 'items'], items, hasPortView ? { rewrite: true, updated: true } : { rewrite: true })
    if (hasPortView) view.confirmUpdate(view.getFlag('ports'))
  }
}

function setAllPortMagnetsOpacity(opacity: number) {
  if (!graph) return
  if (opacity === 0) {
    if (visibleMagnetNodeIds.size === 0) return
    for (const id of [...visibleMagnetNodeIds]) {
      const node = graph.getCellById(id)
      if (node?.isNode() && node.getData()?.deviceId) setNodeMagnetsOpacity(node, 0)
      else visibleMagnetNodeIds.delete(id)
    }
    return
  }
  for (const node of graph.getNodes()) {
    if (!node.getData()?.deviceId) continue
    setNodeMagnetsOpacity(node, opacity)
  }
}

function applyGraphThemeAndGrid() {
  if (!graph) return
  const th = themeColors.value
  graph.drawBackground?.({ color: th.bg })
  if (prefs.gridMode === 'none') {
    graph.hideGrid?.()
    cssGridController?.clear()
  } else {
    syncCssGrid(true)
  }
}

function syncGraphSize() {
  invalidateWrapperRect()
  if (!props.active || !graph || !wrapperRef.value) return
  // X6 fixes its stage dimensions inline; measure the available layout instead.
  const width = wrapperRef.value.clientWidth
  const height = wrapperRef.value.clientHeight
  if (width <= 0 || height <= 0) return
  panController?.flushIfActive()
  cachedStageSize = { width, height }
  graph.resize(width, height)
  notifyViewportObservers(false)
}

function initGraph() {
  if (!containerRef.value) return
  const th = themeColors.value
  for (const shape of ['lingtopo-room-frame', 'lingtopo-domain-frame', 'lingtopo-annotation', 'lingtopo-junction']) Graph.registerNode(shape, { inherit: 'rect' }, true)

  graph = new Graph({
    container: containerRef.value,
    // Synchronous rendering prevents X6 v2's async JobQueue/willRemoveViews from
    // dropping pending DOM removals when cells are cleared and re-added with the same IDs.
    async: false,
    background: { color: th.bg },
    grid: {
      visible: false,
      size: 16
    },
    panning: { enabled: true },
    mousewheel: {
      enabled: true,
      zoomAtMousePosition: true,
      minScale: 0.2,
      maxScale: 2.5
    },
    interacting: {
      nodeMovable: (cellView?: any) => {
        if (interactionMode.value === 'preview' || interactionMode.value === 'connect' || spacePanActive.value) return false
        const data = cellView?.cell?.getData?.()
        if (data?.isVisualNode || data?.isTransferGhost || cellView?.cell?.id === VIEW_HISTORY_ID) return false
        if (data?.isRoomFrame) {
          return Boolean(data.isDraggableFrame) && interactionMode.value === 'select'
        }
        return true
      },
      magnetConnectable: () => interactionMode.value !== 'preview'
    },
    connecting: {
      allowBlank: false,
      allowLoop: false,
      allowNode: true,
      allowPort: true,
      allowEdge: false,
      highlight: true,
      validateMagnet: () => interactionMode.value !== 'preview',
      snap: { radius: 28 },
      createEdge() {
        return graph!.createEdge({
          attrs: {
            line: {
              stroke: '#2563eb',
              strokeWidth: 2,
              strokeDasharray: '5 5',
              targetMarker: null
            }
          }
        })
      }
    }
  })

  // X6 pointer movement reads Graph.getGridSize(), while the painted grid and
  // Manhattan router read GridManager directly. Keep their 16px grid intact.
  graph.getGridSize = () => prefs.arrangePrefs.snapToGrid ? 16 : 1
  ;(graph as any).grid?.stopListening?.()
  cssGridController = createCssGridController(() => (graph as any)?.view?.grid ?? null)
  panController = attachCanvasPanController(graph, {
    getStageSize: getCachedStageSize,
    onPanDragStart: () => {
      if (portPicker.visible) closePortPicker()
      if (ctxMenu.visible) closeContextMenu()
    },
    onPanFrame: (tx, ty, zoom) => {
      cssGridController?.updatePosition(tx, ty, zoom)
      syncMiniMapPanFrame(tx, ty, zoom)
      notifyConnectOverlaysIfActive()
    }
  })
  graph.use(new Export())
  graph.use(new Snapline({ enabled: true }))
  const movementHistory = createCanvasHistoryOptions(() => isSyncingGraph)
  graph.use(new History({
    ...movementHistory,
    beforeAddCommand: (event, args: any) => {
      if (args.cell?.id === VIEW_HISTORY_ID && args.key === 'data') return !isSyncingGraph
      return movementHistory.beforeAddCommand?.call(null as any, event, args) !== false
    }
  }))
  graph.on('history:undo', ({ cmds }: any) => restoreViewHistoryEffect(cmds, false))
  graph.on('history:redo', ({ cmds }: any) => restoreViewHistoryEffect(cmds, true))

  graph.use(
    new Selection({
      enabled: interactionMode.value !== 'preview',
      multiple: true,
      rubberband: false,
      movable: interactionMode.value !== 'preview',
      showNodeSelectionBox: true,
      filter: (cell) => Boolean(cell.isNode() && cell.getData()?.deviceId)
    })
  )
  applyGraphInteractionState()

  graph.on('history:change', () => {
    updateUndoRedoFlags()
  })

  graph.on('selection:changed', ({ selected }) => {
    if (interactionMode.value === 'preview') return
    const devIds = selected.map((c) => c.getData()?.deviceId).filter((id): id is string => Boolean(id))
    store.selectedDeviceIds = devIds
    if (devIds.length === 1 && !store.inspectorVisible) {
      store.selectedDeviceId = devIds[0]
    } else if (devIds.length === 0) {
      store.selectedDeviceId = null
    }
    refreshNodeHighlights()
  })

  graph.on('node:mouseenter', ({ node }) => {
    if (spacePanActive.value) return
    const devId = node.getData()?.deviceId
    if (!devId) return
    hoveredDeviceId.value = devId
    if (interactionMode.value === 'preview') {
      refreshNodeHighlights()
      return
    }
    if (interactionMode.value === 'connect') {
      hoveredConnectDeviceId.value = devId
      refreshNodeHighlights()
      return
    }
    setNodeMagnetsOpacity(node, 1)
    if (prefs.portLabelMode === 'focus') {
      refreshNodeHighlights(false, graph?.getConnectedEdges(node).filter((e) => e.isVisible()).map((e) => e.id))
    }
  })

  graph.on('node:mouseleave', ({ node }) => {
    const devId = node.getData()?.deviceId
    if (!devId) return
    const clearedDeviceHover = hoveredDeviceId.value === devId
    if (clearedDeviceHover) hoveredDeviceId.value = null
    if (interactionMode.value === 'preview') {
      if (clearedDeviceHover) refreshNodeHighlights()
      return
    }
    if (hoveredConnectDeviceId.value === devId) {
      hoveredConnectDeviceId.value = null
      refreshNodeHighlights()
    } else if (clearedDeviceHover && prefs.portLabelMode === 'focus') {
      refreshNodeHighlights(false, graph?.getConnectedEdges(node).filter((e) => e.isVisible()).map((e) => e.id))
    }
    setNodeMagnetsOpacity(node, 0)
  })

  graph.on('node:mousedown', ({ node }) => {
    finishSpacingPreview(false)
    if (isSyncingGraph || spacePanActive.value) return
    if (interactionMode.value !== 'select') return
    const data = node.getData()
    if (data?.isDraggableFrame) {
      beginSmartRouteDrag(data.memberDeviceIds || [])
      beginFrameDrag(node)
    } else if (data?.deviceId) beginSmartRouteDrag([...new Set([node.id, ...store.selectedDeviceIds])])
  })

  // X6 does not emit node:moved for a click without displacement. Pair every
  // node gesture with cleanup; node:moved/box:mouseup remain idempotent fallbacks.
  graph.on('node:mouseup', () => {
    if (!isSyncingGraph) completeMoveAndRouteRelease()
  })

  graph.on('node:click', ({ node }) => {
    if (spacePanActive.value) return
    closeContextMenu()
    const data = node.getData()
    if (data?.isRoomFrame) {
      if (activeFrameDrag?.frameId === node.id && !activeFrameDrag.moved) {
        activeFrameDrag = null
        if (portPicker.visible) {
          closePortPicker()
          return
        }
        if (store.inspectorPinned) {
          store.selectedDeviceId = null
          store.selectedDeviceIds = []
          refreshNodeHighlights()
        } else {
          void store.closeInspector().then((ok) => {
            if (!ok) return
            store.selectedDeviceId = null
            store.selectedDeviceIds = []
            refreshNodeHighlights()
          })
        }
      }
      return
    }
    if (data?.annotationId) return
    if (!data?.deviceId) return
    if (interactionMode.value === 'connect') {
      if (!pendingSrc.value || pendingSrc.value.deviceId === data.deviceId) {
        void openPortPickerForNode(data.deviceId, 'src')
      } else {
        void openPortPickerForNode(data.deviceId, 'dst')
      }
      return
    }
    void store.openInspector(data.deviceId, store.inspectorVisible ? store.inspectorTab : 'info').then((ok) => {
      if (!ok) return
      if (!store.selectedDeviceIds.includes(data.deviceId)) {
        store.selectedDeviceIds = [data.deviceId]
      }
      refreshNodeHighlights()
    })
  })

  graph.on('node:toggle-collapse' as any, ({ node, e }: any) => {
    e?.stopPropagation()
    if (isPreviewMode.value) return
    toggleFrameCollapse(node.getData()?.frameKey)
  })
  graph.on('node:dblclick', ({ node }) => {
    if (spacePanActive.value) return
    const data = node.getData()
    if (data?.isCollapsedFrame) {
      if (isPreviewMode.value) return
      toggleFrameCollapse(data.frameKey)
      return
    }
    if (data?.annotationId) {
      if (isPreviewMode.value) return
      const ann = store.annotations.find((a) => a.id === data.annotationId)
      if (ann) {
        openEditAnnotationModal(ann)
      }
      return
    }
    if (data?.deviceId && interactionMode.value !== 'connect') {
      const dev = store.devices.find((d) => d.id === data.deviceId)
      if (dev) emit('open-port-panel', dev)
    }
  })

  graph.on('node:contextmenu', ({ e, node }) => {
    e.preventDefault()
    const data = node.getData()
    if (data?.deviceId) {
      store.selectedDeviceId = data.deviceId
      openContextMenuAt(e.clientX, e.clientY, 'device', data.deviceId)
    } else if (isPreviewMode.value) {
      return
    } else if (data?.annotationId) {
      openContextMenuAt(e.clientX, e.clientY, 'annotation', data.annotationId)
    } else if (data?.isDraggableFrame) {
      openContextMenuAt(e.clientX, e.clientY, 'frame', node.id)
    }
  })

  graph.on('blank:contextmenu', ({ e }) => {
    e.preventDefault()
    openContextMenuAt(e.clientX, e.clientY, 'blank')
  })

  graph.on('blank:click', () => {
    if (spacePanActive.value) return
    closeContextMenu()
    if (portPicker.visible) {
      closePortPicker()
      return
    }
    if (pendingSrc.value) {
      pendingSrc.value = null
      refreshNodeHighlights()
      return
    }
    if (store.inspectorPinned) {
      store.selectedDeviceId = null
      store.selectedDeviceIds = []
      refreshNodeHighlights()
    } else {
      void store.closeInspector().then((ok) => {
        if (!ok) return
        store.selectedDeviceId = null
        store.selectedDeviceIds = []
        refreshNodeHighlights()
      })
    }
  })

  graph.on('translate', () => {
    if (portPicker.visible) closePortPicker()
    if (ctxMenu.visible) closeContextMenu()
    syncCssGrid(false)
    scheduleMiniMapSync()
    notifyConnectOverlaysIfActive()
  })

  graph.on('scale', () => {
    if (portPicker.visible) closePortPicker()
    if (ctxMenu.visible) closeContextMenu()
    syncCssGrid(true)
    scheduleMiniMapSync()
    notifyConnectOverlaysIfActive()
  })

  graph.on('node:change:position', ({ node, previous }: any) => {
    if (isSyncingGraph || suppressPosHandler || interactionMode.value === 'preview') return
    const data = node.getData()
    if (data?.isDraggableFrame && interactionMode.value === 'select' && !spacePanActive.value) {
      if (!activeFrameDrag || activeFrameDrag.frameId !== node.id) {
        const initPos =
          previous && Number.isFinite(previous.x) && Number.isFinite(previous.y)
            ? { x: previous.x, y: previous.y }
            : undefined
        beginFrameDrag(node, initPos)
      }
      if (!activeFrameDrag) return
      const pos = node.getPosition()
      const dx = pos.x - activeFrameDrag.lastX
      const dy = pos.y - activeFrameDrag.lastY
      if (dx === 0 && dy === 0) return

      if (!activeFrameDrag.moved) {
        graph?.cleanSelection?.()
      }
      activeFrameDrag.lastX = pos.x
      activeFrameDrag.lastY = pos.y
      activeFrameDrag.moved = true
      dragGestureMoved = true

      isSyncingGraph = true
      try {
        const translateGroup = () => {
          for (const devId of activeFrameDrag!.memberDeviceIds) {
            const devNode = graph?.getCellById(devId)
            if (devNode && devNode.isNode()) {
              const dp = devNode.getPosition()
              devNode.position(dp.x + dx, dp.y + dy)
            }
          }
          for (const childFrameId of activeFrameDrag!.childFrameIds) {
            const childFrame = graph?.getCellById(childFrameId)
            if (childFrame && childFrame.isNode()) {
              const fp = childFrame.getPosition()
              childFrame.position(fp.x + dx, fp.y + dy)
            }
          }
        }
        if (typeof graph?.batchUpdate === 'function') {
          graph.batchUpdate('drag-frame-group', translateGroup)
        } else {
          translateGroup()
        }
      } finally {
        isSyncingGraph = false
      }
      return
    }
    if (data?.deviceId) {
      dragGestureMoved = true
      dirtyMovedDeviceIds.set(data.deviceId, node)
      updateParallelEdgesForNode(node)
      if (!restoreDragRouting) scheduleDirtyMoveCommit()
    } else if (data?.annotationId) {
      dirtyMovedAnnotationIds.set(data.annotationId, node)
      if (!restoreDragRouting) scheduleDirtyMoveCommit()
    }
  })

  graph.on('node:moved', ({ node }) => {
    if (isSyncingGraph || interactionMode.value === 'preview') return
    const data = node.getData()
    if (data?.isDraggableFrame) {
      completeMoveAndRouteRelease()
      return
    }
    if (data?.annotationId) {
      const ann = store.annotations.find((a) => a.id === data.annotationId)
      const pos = node.getPosition()
      if (dirtyMovedAnnotationIds.has(data.annotationId) || (ann && (Math.round(ann.x) !== Math.round(pos.x) || Math.round(ann.y) !== Math.round(pos.y)))) {
        dirtyMovedAnnotationIds.set(data.annotationId, node)
      }
      completeMoveAndRouteRelease()
      return
    }
    if (!data?.deviceId) return
    const dev = store.devices.find((d) => d.id === data.deviceId)
    const pos = node.getPosition()
    if (dirtyMovedDeviceIds.has(data.deviceId) || (dev && (dev.canvas_x !== pos.x || dev.canvas_y !== pos.y))) {
      dirtyMovedDeviceIds.set(data.deviceId, node)
    }
    completeMoveAndRouteRelease()
  })

  // Selection plugin drags (already-selected node or multi-selected group) emit box:mouseup
  // instead of node:moved, so commit all moved nodes on box:mouseup as well.
  graph.on('box:mousedown', () => {
    if (interactionMode.value === 'preview') return
    finishSpacingPreview(false)
    beginSmartRouteDrag(store.selectedDeviceIds)
  })
  graph.on('box:mouseup', () => {
    if (!isSyncingGraph && interactionMode.value !== 'preview') completeMoveAndRouteRelease()
  })

  graph.on('edge:connected', ({ edge }) => {
    const srcNodeId = edge.getSourceCellId()
    const dstNodeId = edge.getTargetCellId()
    setTimeout(() => {
      graph?.removeEdge(edge)
    }, 0)
    if (interactionMode.value === 'preview') return
    const srcCell = srcNodeId ? graph?.getCellById(srcNodeId) : null
    const dstCell = dstNodeId ? graph?.getCellById(dstNodeId) : null
    if (srcCell?.getData()?.deviceId && dstCell?.getData()?.deviceId && srcNodeId !== dstNodeId) {
      pendingSrc.value = null
      queuedDstDeviceId.value = dstNodeId
      void openPortPickerForNode(srcNodeId, 'src')
    }
  })

  graph.on('edge:click', ({ edge }) => {
    if (spacePanActive.value) return
    closeContextMenu()
    const data = edge.getData()
    if (data?.isSchematic) {
      if (isPreviewMode.value) return
      const ann = store.annotations.find((a) => a.id === data.annotationId)
      if (ann) {
        openEditAnnotationModal(ann)
      }
      return
    }
    if (!data?.linkIds?.length) return
    const linkById = new Map(store.links.map((l) => [l.id, l]))
    const links: ProjectLink[] = []
    for (const id of data.linkIds as string[]) {
      const found = linkById.get(id)
      if (found) links.push(found)
    }
    if (links.length === 0) return
    clearHoveredEdgeState(true)
    if (!isPreviewMode.value && links.length === 1) {
      emit('edit-link', links[0])
      return
    }
    activeBundleLinks.value = links
    activeBundleTitle.value = data.title || `${links.length} 条连线`
    activeBundlePair.value = data.pair || null
    bundleDialogVisible.value = true
  })

  graph.on('edge:dblclick', ({ edge }) => {
    if (isPreviewMode.value) return
    const data = edge.getData()
    if (data?.isSchematic) return
    if (!data?.linkIds?.length || data.linkIds.length !== 1) return
    const lnk = store.links.find((l) => l.id === data.linkIds[0])
    if (lnk) {
      bundleDialogVisible.value = false
      emit('edit-link', lnk)
    }
  })

  graph.on('edge:mouseenter', ({ edge }) => {
    if (spacePanActive.value) return
    const data = edge.getData()
    if (!data || data.isSchematic) return
    setHoveredEdge(edge)
  })

  graph.on('edge:mouseleave', ({ edge }) => {
    if (hoveredEdgeId.value === edge.id) {
      clearHoveredEdgeState(true)
    }
  })

  syncGraphSize()
  applyGraphThemeAndGrid()
  resizeObserver = new ResizeObserver(syncGraphSize)
  if (wrapperRef.value) resizeObserver.observe(wrapperRef.value)

  const initialOnCanvasCount = store.devices.filter((d) => d.on_canvas).length
  if (!props.active) {
    dirtyGraphSync = true
  } else if (initialOnCanvasCount >= PROGRESSIVE_BUILD_NODE_THRESHOLD) {
    const mountSeq = ++graphBuildSeq
    initialGraphPending.value = true
    cancelPendingStage1 = scheduleAfterPaint(() => {
      cancelPendingStage1 = null
      initialGraphPending.value = false
      if (!graph || !props.active || mountSeq !== graphBuildSeq) return
      syncGraphFromStore({ progressiveEdges: true })
    })
  } else {
    syncGraphFromStore({ immediate: true })
  }
}

function beginFrameDrag(node: any, initialPos?: { x: number; y: number }) {
  if (!graph) return
  const data = node.getData()
  if (!data?.isDraggableFrame) return

  const rawIds: string[] = Array.isArray(data.memberDeviceIds) ? data.memberDeviceIds : []
  const memberDeviceIds: string[] = []
  const memberSet = new Set<string>()
  const startDevicePositions = new Map<string, { x: number; y: number }>()

  for (const devId of rawIds) {
    if (memberSet.has(devId)) continue
    const cell = graph.getCellById(devId)
    if (cell && cell.isNode()) {
      memberSet.add(devId)
      memberDeviceIds.push(devId)
      const p = cell.getPosition()
      startDevicePositions.set(devId, { x: p.x, y: p.y })
    }
  }

  const childFrameIds: string[] = []
  for (const other of graph.getNodes()) {
    if (other.id === node.id) continue
    const od = other.getData()
    if (!od?.isRoomFrame) continue
    const otherMembers: string[] = Array.isArray(od.memberDeviceIds) ? od.memberDeviceIds : []
    if (otherMembers.length > 0 && otherMembers.every((id) => memberSet.has(id))) {
      childFrameIds.push(other.id)
    }
  }

  const pos = initialPos || node.getPosition()
  activeFrameDrag = {
    frameId: node.id,
    lastX: pos.x,
    lastY: pos.y,
    memberDeviceIds,
    childFrameIds,
    startDevicePositions,
    moved: false
  }
}

function finalizeFrameDrag(opts?: { skipRoutes?: boolean }) {
  if (!activeFrameDrag) return
  const drag = activeFrameDrag
  activeFrameDrag = null
  if (!drag.moved || !graph || drag.memberDeviceIds.length === 0) return

  const finalPositions = new Map<string, { x: number; y: number }>()
  for (const devId of drag.memberDeviceIds) {
    const devNode = graph.getCellById(devId)
    if (devNode && devNode.isNode()) {
      const p = devNode.getPosition()
      finalPositions.set(devId, { x: p.x, y: p.y })
    }
  }

  // Record a single undoable History batch moving all member devices from start -> final
  isSyncingGraph = true
  try {
    for (const [devId, sp] of drag.startDevicePositions.entries()) {
      const devNode = graph.getCellById(devId)
      if (devNode && devNode.isNode()) {
        devNode.position(sp.x, sp.y)
      }
    }
  } finally {
    isSyncingGraph = false
  }

  suppressPosHandler = true
  try {
    const applyFinal = () => {
      for (const [devId, fp] of finalPositions.entries()) {
        const devNode = graph?.getCellById(devId)
        if (devNode && devNode.isNode()) {
          devNode.position(fp.x, fp.y)
        }
      }
    }
    if (typeof graph.batchUpdate === 'function') {
      graph.batchUpdate('frame-drag-commit', applyFinal)
    } else {
      applyFinal()
    }
  } finally {
    suppressPosHandler = false
  }

  for (const devId of drag.memberDeviceIds) {
    const devNode = graph.getCellById(devId)
    if (devNode && devNode.isNode()) {
      updateParallelEdgesForNode(devNode)
      dirtyMovedDeviceIds.set(devId, devNode)
    }
  }
  commitDirtyMovedNodes(false, opts)
  updateUndoRedoFlags()
}

function scheduleDirtyMoveCommit() {
  if (viewportTickFrame !== null) {
    cancelAnimationFrame(viewportTickFrame)
    viewportTickFrame = null
  }
  if (dirtyMoveCommitTimer) clearTimeout(dirtyMoveCommitTimer)
  dirtyMoveCommitTimer = setTimeout(() => {
    dirtyMoveCommitTimer = null
    commitDirtyMovedNodes(false)
  }, 350)
}

function commitDirtyMovedNodes(immediate = false, opts?: { skipRoutes?: boolean }) {
  if (dirtyMoveCommitTimer) {
    clearTimeout(dirtyMoveCommitTimer)
    dirtyMoveCommitTimer = null
  }
  if (!graph) return

  const pid = canvasProjectId
  if (!pid || store.currentProject?.id !== pid) return
  const queue = coordinateQueue(pid)
  const movedDevPatches: { id: string; canvas_x: number; canvas_y: number }[] = []

  if (dirtyMovedDeviceIds.size > 0) {
    const devById = new Map(store.devices.map((d) => [d.id, d]))
    for (const [devId, evNode] of dirtyMovedDeviceIds.entries()) {
      const cell = evNode || graph.getCellById(devId)
      if (!cell || (typeof cell.isNode === 'function' && !cell.isNode())) continue
      const pos = cell.getPosition()
      const rx = pos.x
      const ry = pos.y
      const dev = devById.get(devId)
      if (!dev?.on_canvas || queue.membership.get(devId)?.on_canvas === false) continue
      if (!queue.devices.has(devId)) queue.confirmedDevices.set(devId, { x: dev.canvas_x, y: dev.canvas_y })
      const target = { x: rx, y: ry }
      queue.pending.set(devId, target)
      queue.devices.set(devId, target)
      if (pid) store.invalidateProjectResources(pid, ['devices'])
      movedDevPatches.push({ id: devId, canvas_x: rx, canvas_y: ry })
    }
    dirtyMovedDeviceIds.clear()
  }

  if (movedDevPatches.length > 0) {
    updateStorePositionsSilently(movedDevPatches)
  }

  if (dirtyMovedAnnotationIds.size > 0 && pid) {
    const annEntries = Array.from(dirtyMovedAnnotationIds.entries())
    dirtyMovedAnnotationIds.clear()
    for (const [annId, evNode] of annEntries) {
      const ann = store.annotations.find((a) => a.id === annId)
      const cell = evNode || graph.getCellById(`ann_node_${annId}`)
      if (!ann || !cell || (typeof cell.isNode === 'function' && !cell.isNode())) continue
      const pos = cell.getPosition()
      const rx = Math.round(pos.x)
      const ry = Math.round(pos.y)
      if (Math.round(ann.x) === rx && Math.round(ann.y) === ry) continue
      queueAnnotationPosition(pid, ann, rx, ry)
    }
  } else {
    dirtyMovedAnnotationIds.clear()
  }

  if (movedDevPatches.length > 0) {
    renderFrameOverlays(opts)
    notifyViewportObservers(false)
    graphLayoutTick.value++
    if (!immediate) {
      scheduleFlushPositions()
    }
  }
}

async function flushPositionsNow(explicitPid?: string, useKeepalive = false) {
  const pid = explicitPid || canvasProjectId
  if (!pid) return
  if (pid === canvasProjectId && store.currentProject?.id === pid) commitDirtyMovedNodes(true)
  if (pid === canvasProjectId) {
    if (posDebounceTimer) clearTimeout(posDebounceTimer)
    posDebounceTimer = null
  }
  const queue = coordinateQueue(pid)
  if (queue.pending.size === 0) return queue.deviceTail
  const targets = new Map(queue.pending)
  const patches = [...targets].map(([id, p]) => ({ id, on_canvas: true, canvas_x: p.x, canvas_y: p.y }))
  queue.pending.clear()
  const write = async () => {
    const isVisible = () => canvasProjectId === pid && store.currentProject?.id === pid
    if (isVisible()) {
      if (saveStatusTimer) clearTimeout(saveStatusTimer)
      saveStatus.value = 'saving'
    }
    try {
      if (useKeepalive && typeof fetch === 'function') {
        const response = await fetch('/api/v1/projects/' + encodeURIComponent(pid) + '/devices/positions', {
          method: 'PATCH', headers: getWriteHeaders(), credentials: 'same-origin',
          body: JSON.stringify({ positions: patches }), keepalive: true
        })
        checkSessionResponse(response)
        if (!response.ok) throw new Error('保存节点坐标失败')
      } else {
        await api.patchPositions(pid, patches)
      }
      store.invalidateProjectResources(pid, ['devices'])
      for (const [id, target] of targets) {
        queue.confirmedDevices.set(id, target)
        if (queue.devices.get(id) === target) queue.devices.delete(id)
      }
      if (isVisible()) {
        saveStatus.value = 'saved'
        saveStatusTimer = setTimeout(() => { saveStatusTimer = null; saveStatus.value = 'idle' }, 1800)
      }
    } catch (error) {
      queue.error = error
      queue.errorVersion++
      const rollback: { id: string; canvas_x: number; canvas_y: number }[] = []
      for (const [id, target] of targets) {
        if (queue.devices.get(id) !== target) continue
        queue.devices.delete(id)
        const confirmed = queue.confirmedDevices.get(id)
        if (confirmed) rollback.push({ id, canvas_x: confirmed.x, canvas_y: confirmed.y })
      }
      if (isVisible()) {
        updateStorePositionsSilently(rollback)
        syncGraphPositionsOnly()
        saveStatus.value = 'idle'
      }
      reportCanvasSaveFailure('节点坐标', error)
    }
  }
  queue.deviceTail = queue.deviceTail.then(write)
  await queue.deviceTail
}

function scheduleFlushPositions() {
  if (posDebounceTimer) clearTimeout(posDebounceTimer)
  posDebounceTimer = setTimeout(() => {
    void flushPositionsNow()
  }, 180)
}

async function flushPendingSaves(useKeepalive = false, explicitPid?: string) {
  const pid = explicitPid || canvasProjectId
  if (!pid) return
  const queue = coordinateQueue(pid)
  const errorVersion = queue.errorVersion
  const unacknowledgedError = errorVersion > queue.acknowledgedErrorVersion
  for (;;) {
    const results = await Promise.allSettled([
      flushPositionsNow(pid, useKeepalive),
      flushPrefsNow(pid, useKeepalive)
    ])
    const annotationTail = queue.annotationTail
    const deviceTail = queue.deviceTail
    await Promise.all([annotationTail, deviceTail])
    const coordinateFailed = unacknowledgedError || queue.errorVersion > errorVersion
    if (coordinateFailed) queue.acknowledgedErrorVersion = queue.errorVersion
    const failure = results.find((result) => result.status === 'rejected')
    if (failure?.status === 'rejected') throw failure.reason
    if (coordinateFailed) throw queue.error
    // Edits can arrive while an earlier request is in flight. Drain them before
    // navigation, snapshot refresh or export treats this project as fully saved.
    const dirtyVisibleNodes = pid === canvasProjectId && store.currentProject?.id === pid
      && (dirtyMovedDeviceIds.size > 0 || dirtyMovedAnnotationIds.size > 0)
    if (queue.annotationTail === annotationTail && queue.deviceTail === deviceTail
      && queue.pending.size === 0 && !pendingPrefsSave.has(pid)
      && !dirtyVisibleNodes) return
  }
}

async function alignSelectedNodes(mode: 'left' | 'centerH' | 'right' | 'top' | 'centerV' | 'bottom') {
  if (isPreviewMode.value) return
  const pid = canvasProjectId
  if (!graph || !pid || store.currentProject?.id !== pid) return
  const nodes = store.selectedDeviceIds
    .map((id) => graph!.getCellById(id))
    .filter((c): c is any => Boolean(c && c.isNode()))
  if (nodes.length < 2) return

  const boxes = nodes.map((n) => ({ node: n, ...n.getBBox() }))
  const minX = Math.min(...boxes.map((b) => b.x))
  const maxRight = Math.max(...boxes.map((b) => b.x + b.width))
  const minY = Math.min(...boxes.map((b) => b.y))
  const maxBottom = Math.max(...boxes.map((b) => b.y + b.height))
  const midX = (minX + maxRight) / 2
  const midY = (minY + maxBottom) / 2

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  graph.batchUpdate('align-nodes', () => {
    for (const b of boxes) {
      let nx = b.x
      let ny = b.y
      if (mode === 'left') nx = minX
      else if (mode === 'right') nx = maxRight - b.width
      else if (mode === 'centerH') nx = Math.round(midX - b.width / 2)
      else if (mode === 'top') ny = minY
      else if (mode === 'bottom') ny = maxBottom - b.height
      else if (mode === 'centerV') ny = Math.round(midY - b.height / 2)
      b.node.position(nx, ny)
      updateParallelEdgesForNode(b.node)
      patches.push({ id: b.node.id, on_canvas: true, canvas_x: Math.round(nx), canvas_y: Math.round(ny) })
    }
  })
  renderFrameOverlays()
  queueDevicePatches(pid, patches)
  try { await flushPendingSaves(false, pid) } catch { /* Persistence reported the failure and restored confirmed coordinates. */ }
}

// Keep geometry pure; only this adapter reads X6 cells or persists coordinates.
const arrangePopoverVisible = ref(false)

function collectArrangeNodes(ids?: readonly string[]): ArrangeNode[] {
  if (!graph) return []
  const selected = ids ? new Set(ids) : null
  const visible = visibleCanvasDeviceIdSet.value
  const devices = new Map(store.devices.map((d) => [d.id, d]))
  const degree = new Map<string, number>()
  const peers = new Map<string, string[]>()
  for (const link of store.links) {
    if (!visible.has(link.src_device_id) || !visible.has(link.dst_device_id)) continue
    for (const [a, b] of [[link.src_device_id, link.dst_device_id], [link.dst_device_id, link.src_device_id]]) {
      degree.set(a, (degree.get(a) || 0) + 1)
      if (link.link_usage === 'peer-link' || link.link_usage === 'stack-link') peers.set(a, [...(peers.get(a) || []), b])
    }
  }
  const result: ArrangeNode[] = []
  for (const cell of graph.getNodes()) {
    const id = cell.getData()?.deviceId as string | undefined
    if (!id || !cell.isVisible() || (selected && !selected.has(id)) || !visible.has(id)) continue
    const device = devices.get(id)
    if (!device?.on_canvas) continue
    const p = cell.getPosition(), size = cell.getSize()
    const bounds = computeNodeTotalBounds(device, prefs, size.height)
    const room = (device.room || '').trim()
    const region = resolveDeviceRegion(device)
    result.push({ id, x: p.x, y: p.y, width: size.width, height: size.height,
      sidePad: bounds.sidePad, bottomExtra: bounds.bottomExtra,
      hostname: device.hostname, cabinet: device.cabinet, uStart: device.u_start ?? undefined,
      tier: classifyDeviceTier(device, degree.get(id) || 0), haPeerIds: peers.get(id),
      roomKey: room ? (prefs.frameGroupMode === 'room_only' ? room : region + '::' + room) : undefined })
  }
  return result
}

const selectedArrangeCount = computed(() => {
  const visible = visibleCanvasDeviceIdSet.value
  return new Set(store.selectedDeviceIds.filter((id) => visible.has(id))).size
})

function collectVisibleArrangeLinks(): ArrangeLink[] {
  return visibleCanvasLinks.value.map((link) => ({
    srcDeviceId: link.src_device_id,
    dstDeviceId: link.dst_device_id,
    srcPortName: link.src_port_name,
    dstPortName: link.dst_port_name,
    linkUsage: link.link_usage
  }))
}

const selectedGridUplinkCandidates = computed<ArrangeUplinkCandidate[]>(() => {
  void graphLayoutTick.value
  void store.devices
  if (!graph || selectedArrangeCount.value < 3) return []
  const selectedIds = new Set(store.selectedDeviceIds)
  const allNodes = collectArrangeNodes()
  const selectedNodes = allNodes.filter((n) => selectedIds.has(n.id))
  if (selectedNodes.length < 3) return []
  return findCommonUplinkCandidates(selectedNodes, allNodes, collectVisibleArrangeLinks())
})

const selectedGridUplinkId = ref('')

watch(
  () => [...store.selectedDeviceIds].sort().join(','),
  () => {
    selectedGridUplinkId.value = selectedGridUplinkCandidates.value[0]?.deviceId || ''
  }
)

watch(
  selectedGridUplinkCandidates,
  (candidates) => {
    if (!candidates.length) {
      selectedGridUplinkId.value = ''
    } else if (!candidates.some((c) => c.deviceId === selectedGridUplinkId.value)) {
      selectedGridUplinkId.value = candidates[0]!.deviceId
    }
  },
  { immediate: true }
)

function collectArrangeFrames(kind?: 'room' | 'region'): ArrangeFrame[] {
  if (!graph || !prefs.showRoomFrames) return []
  const visible = visibleCanvasDeviceIdSet.value
  const cells = graph.getNodes().filter((n) => n.isVisible() && n.getData()?.isDraggableFrame)
  const requestedKind = kind || (cells.filter((n) => n.getData().frameKind === 'room').length >= 2 ? 'room' : 'region')
  return cells.filter((n) => n.getData().frameKind === requestedKind).map((cell) => {
    const data = cell.getData(), p = cell.getPosition(), s = cell.getSize()
    return { id: cell.id, x: p.x, y: p.y, width: s.width, height: s.height,
      memberDeviceIds: (data.memberDeviceIds as string[] || []).filter((id) => visible.has(id)) }
  }).filter((frame) => frame.memberDeviceIds.length > 0)
}
const arrangeFrameCount = computed(() => {
  void graphLayoutTick.value; void prefs.showRoomFrames; void prefs.frameGroupMode
  return collectArrangeFrames().length
})
const canAlignRoomBaselines = computed(() => {
  void graphLayoutTick.value
  return new Set(collectArrangeNodes().map((n) => n.roomKey).filter(Boolean)).size >= 2
})
const contextArrangeFrameTitle = computed(() => {
  void graphLayoutTick.value
  return ctxMenu.kind === 'frame' ? graph?.getCellById(ctxMenu.targetId)?.getData()?.frameTitle || '分组框' : ''
})

function setArrangePositions(positions: ArrangePosition[], preview = false) {
  if (!graph) return
  const wasSyncing = isSyncingGraph, wasSuppressed = suppressPosHandler
  if (preview) isSyncingGraph = true
  suppressPosHandler = true
  try {
    graph.batchUpdate(preview ? 'preview-custom-spacing' : 'apply-custom-spacing', () => {
      for (const p of positions) {
        const cell = graph!.getCellById(p.id)
        if (!cell?.isNode() || !cell.getData()?.deviceId) continue
        cell.position(p.x, p.y)
        updateParallelEdgesForNode(cell)
      }
    })
    renderFrameOverlays()
    notifyViewportObservers(false)
    graphLayoutTick.value++
  } finally {
    isSyncingGraph = wasSyncing
    suppressPosHandler = wasSuppressed
  }
}

function commitArrangePositions(positions: ArrangePosition[]) {
  const pid = canvasProjectId
  if (!props.active || !graph || !pid || store.currentProject?.id !== pid || store.loadingProject) return
  const available = new Map(collectArrangeNodes().map((n) => [n.id, n]))
  const changed = positions.filter((p) => {
    const before = available.get(p.id)
    return before && Number.isFinite(p.x) && Number.isFinite(p.y) && (before.x !== p.x || before.y !== p.y)
  })
  if (!changed.length) return
  setArrangePositions(changed)
  // Avoid enqueueing the same move again through the generic drag path.
  for (const p of changed) dirtyMovedDeviceIds.delete(p.id)
  queueDevicePatches(pid, changed.map((p) => ({ id: p.id, canvas_x: p.x, canvas_y: p.y })))
  updateUndoRedoFlags()
  scheduleFlushPositions()
}

function spacingResult(nodes: ArrangeNode[], axis: ArrangeAxis) {
  return arrangeNodesWithSpacing(nodes, axis, prefs.arrangePrefs)
}
function warnIfSpacingExpanded(nodes: ArrangeNode[], positions: ArrangePosition[], axis: ArrangeAxis) {
  if (prefs.arrangePrefs.spacingMode !== 'pitch' || !prefs.arrangePrefs.preventOverlap) return
  const original = new Map(nodes.map((n) => [n.id, n]))
  const centers = positions.map((p) => (axis === 'h' ? p.x + original.get(p.id)!.width / 2 : p.y + original.get(p.id)!.height / 2)).sort((a, b) => a - b)
  const requested = axis === 'h' ? prefs.arrangePrefs.horizontalValue : prefs.arrangePrefs.verticalValue
  if (centers.some((c, i) => i > 0 && c - centers[i - 1] > requested + 0.01)) message.info('为避免设备或文字重叠，部分间距已自动撑开')
}
function applySelectedSpacing(axis: ArrangeAxis) {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const nodes = collectArrangeNodes(store.selectedDeviceIds)
  if (nodes.length < 2) return
  const positions = spacingResult(nodes, axis)
  commitArrangePositions(positions)
  warnIfSpacingExpanded(nodes, positions, axis)
}
function applySelectedGrid() {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const allNodes = collectArrangeNodes()
  const selectedIds = new Set(store.selectedDeviceIds)
  const nodes = allNodes.filter((n) => selectedIds.has(n.id))
  if (nodes.length < 3) return
  const candidates = findCommonUplinkCandidates(nodes, allNodes, collectVisibleArrangeLinks())
  const chosen = candidates.find((c) => c.deviceId === selectedGridUplinkId.value) || candidates[0] || null
  const arrangedInput = prefs.arrangePrefs.gridOrderByUplinkPort ? withUplinkPorts(nodes, chosen) : nodes
  commitArrangePositions(arrangeNodesInGrid(arrangedInput, prefs.arrangePrefs))
}
function sampleSelectedSpacing(axis: ArrangeAxis) {
  finishSpacingPreview(false)
  const sample = measureNodeSpacing(collectArrangeNodes(store.selectedDeviceIds), axis, prefs.arrangePrefs.includeLabelBounds)
  if (!sample) return
  const value = prefs.arrangePrefs.spacingMode === 'pitch' ? sample.pitch : sample.gap
  if (value < 0) { message.warning('当前设备有重叠，不能吸取负净距'); return }
  const key = axis === 'h' ? 'horizontalValue' : 'verticalValue'
  prefs.arrangePrefs = normalizeCanvasArrangePrefs({ ...prefs.arrangePrefs, [key]: value })
  message.success('已吸取' + (axis === 'h' ? '水平' : '垂直') + '间距 ' + value.toFixed(1).replace(/\.0$/, '') + 'px')
}
function applyFrameSpacing(axis: ArrangeAxis, kind?: 'room' | 'region') {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const frames = collectArrangeFrames(kind)
  if (frames.length >= 2) commitArrangePositions(arrangeGroupFrames(frames, collectArrangeNodes(), axis, prefs.arrangePrefs))
}
function applyRoomBaselines() {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const nodes = collectArrangeNodes()
  commitArrangePositions(alignCrossRoomTierBaselines(nodes, prefs.arrangePrefs, collectArrangeFrames('room')))
}
function selectContextFrameMembers() {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const ids: string[] = graph?.getCellById(ctxMenu.targetId)?.getData()?.memberDeviceIds || []
  const nodes = collectArrangeNodes(ids)
  store.selectedDeviceIds = nodes.map((n) => n.id)
  graph?.resetSelection?.(nodes.map((n) => graph!.getCellById(n.id)!))
  closeContextMenu()
}
function arrangeContextFrameMembers() {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  const ids: string[] = graph?.getCellById(ctxMenu.targetId)?.getData()?.memberDeviceIds || []
  const allNodes = collectArrangeNodes()
  const memberIds = new Set(ids)
  const nodes = allNodes.filter((n) => memberIds.has(n.id))
  if (nodes.length >= 2) {
    const candidates = findCommonUplinkCandidates(nodes, allNodes, collectVisibleArrangeLinks())
    const arrangedInput = prefs.arrangePrefs.gridOrderByUplinkPort ? withUplinkPorts(nodes, candidates[0] || null) : nodes
    commitArrangePositions(arrangeNodesInGrid(arrangedInput, { ...prefs.arrangePrefs, anchor: 'start', snapToGrid: false }))
  }
  closeContextMenu()
}

function startSpacingPreview(axis: ArrangeAxis) {
  if (isPreviewMode.value) return
  finishSpacingPreview(false)
  if (!graph || !props.active || store.loadingProject || store.currentProject?.id !== canvasProjectId) return
  commitDirtyMovedNodes(true)
  const nodes = collectArrangeNodes(store.selectedDeviceIds)
  if (nodes.length < 2) return
  spacingPreview = { graph, projectId: canvasProjectId, epoch: store.projectEpoch, layoutId: store.activeCanvasLayoutId,
    axis, nodes, cells: new Map(nodes.map((n) => [n.id, graph!.getCellById(n.id)])), final: [], prefsDirty: false }
}
function previewSelectedSpacing(axis: ArrangeAxis, value: number) {
  if (!Number.isFinite(value)) return
  if (!spacingPreview || spacingPreview.axis !== axis) startSpacingPreview(axis)
  const session = spacingPreview
  if (!session || !graph || session.graph !== graph || session.projectId !== canvasProjectId || session.epoch !== store.projectEpoch || store.currentProject?.id !== session.projectId) return
  const options = normalizeCanvasArrangePrefs({ ...prefs.arrangePrefs, [axis === 'h' ? 'horizontalValue' : 'verticalValue']: value })
  session.final = arrangeNodesWithSpacing(session.nodes, axis, options)
  setArrangePositions(session.final, true)
}
function finishSpacingPreview(commit: boolean) {
  const session = spacingPreview
  if (!session) return
  spacingPreview = null
  if (session.prefsDirty && session.projectId === canvasProjectId && session.projectId === store.currentProject?.id && session.epoch === store.projectEpoch) scheduleSaveCanvasPrefs()
  if (!graph || session.graph !== graph) return
  // Restore only the exact cells that participated; a replaced project may reuse IDs.
  const original = session.nodes.filter((n) => graph!.getCellById(n.id) === session.cells.get(n.id))
  setArrangePositions(original, true)
  if (commit && session.projectId === canvasProjectId && session.projectId === store.currentProject?.id && session.epoch === store.projectEpoch && session.layoutId === store.activeCanvasLayoutId) {
    commitArrangePositions(session.final)
    if (session.final.length) warnIfSpacingExpanded(session.nodes, session.final, session.axis)
  }
}

async function applyBatchDeviceColor(color: string) {
  if (isPreviewMode.value) return
  if (!store.currentProject || store.selectedDeviceIds.length === 0) return
  try {
    await api.batchUpdateDeviceColors(store.currentProject.id, store.selectedDeviceIds, color)
    await store.reloadProjectAll()
    message.success('已更新选中设备节点底色')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function cloneSelectedDevices() {
  if (isPreviewMode.value) return
  await cloneDeviceList(store.selectedDeviceIds.length > 0 ? store.selectedDeviceIds : store.selectedDeviceId ? [store.selectedDeviceId] : [])
}

async function cloneDeviceList(ids: string[]) {
  const context = store.captureProjectContext()
  if (!context || context.projectId !== canvasProjectId || ids.length === 0) return
  const sourceIds = [...new Set(ids)]
  try {
    let createdCount = 0
    for (const id of sourceIds) {
      if (!store.isProjectContextCurrent(context)) return
      await api.cloneDevice(context.projectId, id, 45, 45)
      createdCount++
    }
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(context.projectId)
    if (store.isProjectContextCurrent(context)) message.success(`已复制 ${createdCount} 台设备`)
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
  }
}

async function persistCanvasMembership(pid: string, patches: CanvasMembershipPatch[]) {
  const context = store.captureProjectContext()
  const project = store.currentProject
  const queue = coordinateQueue(pid)
  const targets = new Map(patches.map((patch) => [patch.id, patch]))
  const originalRows = new Map(store.devices.filter((row) => targets.has(row.id)).map((row) => [row.id, row]))
  const previousMembership = new Map([...originalRows].map(([id, row]) => [id, row.on_canvas]))
  for (const [id, patch] of targets) {
    const row = originalRows.get(id)
    if (!queue.devices.has(id) && row) queue.confirmedDevices.set(id, { x: row.canvas_x, y: row.canvas_y })
    // Revoke unsubmitted moves before appending membership behind all in-flight
    // coordinate writes. Stale graph events cannot re-enqueue a hidden device.
    dirtyMovedDeviceIds.delete(id)
    queue.pending.delete(id)
    queue.devices.delete(id)
    queue.membership.set(id, patch)
    if (row && store.currentProject?.id === pid && canvasProjectId === pid) Object.assign(row, patch)
  }
  store.invalidateProjectResources(pid, ['devices'])
  const write = queue.deviceTail.then(async () => {
    try {
      await api.patchPositions(pid, patches)
      for (const [id, patch] of targets) {
        queue.confirmedDevices.set(id, { x: patch.canvas_x, y: patch.canvas_y })
        if (queue.membership.get(id) === patch) queue.membership.delete(id)
      }
      store.invalidateProjectResources(pid, ['devices'])
    } catch (error) {
      queue.error = error
      queue.errorVersion++
      for (const [id, patch] of targets) {
        if (queue.membership.get(id) !== patch) continue
        queue.membership.delete(id)
        const row = store.devices.find((device) => device.id === id)
        const confirmed = queue.confirmedDevices.get(id)
        if (row && confirmed && context && store.isProjectContextCurrent(context) && store.currentProject === project && canvasProjectId === pid) {
          Object.assign(row, { on_canvas: previousMembership.get(id), canvas_x: confirmed.x, canvas_y: confirmed.y })
        }
      }
      throw error
    }
  })
  // Keep the queue usable after failure; callers/flush observe the recorded error.
  queue.deviceTail = write.catch(() => {})
  await write
}

async function softRemoveDevicesFromCanvas(devs: ProjectDevice[]) {
  const context = store.captureProjectContext()
  if (!context || context.projectId !== canvasProjectId || devs.length === 0) return
  const pid = context.projectId
  commitDirtyMovedNodes(true)
  devs = devs.map((dev) => ({ ...dev }))
  const removePatches = devs.map((dev) => ({
    id: dev.id,
    on_canvas: false,
    canvas_x: dev.canvas_x || 0,
    canvas_y: dev.canvas_y || 0
  }))
  const undoPatches = devs.map((dev) => ({
    id: dev.id,
    on_canvas: true,
    canvas_x: dev.canvas_x || 0,
    canvas_y: dev.canvas_y || 0
  }))
  try {
    await persistCanvasMembership(pid, removePatches)
    if (!store.isProjectContextCurrent(context)) return
    const removedSet = new Set(devs.map((d) => d.id))
    store.selectedDeviceIds = store.selectedDeviceIds.filter((id) => !removedSet.has(id))
    if (store.selectedDeviceId && removedSet.has(store.selectedDeviceId)) {
      store.selectedDeviceId = null
    }
    await store.reloadProjectAll(pid)
    if (!store.isProjectContextCurrent(context)) return
  } catch (e: any) {
    coordinateQueue(pid).acknowledgedErrorVersion = coordinateQueue(pid).errorVersion
    if (store.isProjectContextCurrent(context)) message.error(e.message)
    return
  }
  const label = devs.length === 1 ? `[${devs[0].hostname}]` : `${devs.length} 台设备`
  const notif = notification.info({
    title: '已移出画布（保留设备台账与连线）',
    content: `已将 ${label} 移出画布，可在左栏「待入图设备」重新拖入。`,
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
              await persistCanvasMembership(pid, undoPatches)
              if (!store.isProjectContextCurrent(context)) return
              await store.reloadProjectAll(pid)
              if (store.isProjectContextCurrent(context)) message.success(`已撤销移出，恢复 ${label} 到画布原位置`)
            } catch (e: any) {
              coordinateQueue(pid).acknowledgedErrorVersion = coordinateQueue(pid).errorVersion
              if (store.isProjectContextCurrent(context)) message.error(e.message)
            }
          }
        },
        { default: () => '撤销移出' }
      )
  })
}

async function softDeleteDevicesToRecycleBin(devs: ProjectDevice[]) {
  const pid = store.currentProject?.id
  if (!pid || devs.length === 0) return
  if (devs.length === 1) {
    const dev = devs[0]
    try {
      const res = await api.deleteDevice(pid, dev.id)
      store.selectedDeviceIds = store.selectedDeviceIds.filter((id) => id !== dev.id)
      if (store.selectedDeviceId === dev.id) store.selectedDeviceId = null
      if (store.inspectorDeviceId === dev.id) void store.closeInspector(true)
      await store.reloadProjectAll()
      const notif = notification.success({
        title: `已删除 ${res.hostname || dev.hostname}`,
        content: res.deleted_link_count > 0 ? `同步清理 ${res.deleted_link_count} 条关联连线，已移入回收站。` : '已移入回收站。',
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
                    try {
                      await api.restoreRecycleBinItem(pid, res.recycle_id)
                      await store.reloadProjectAll()
                      message.success(`已撤销删除并恢复 [${dev.hostname}]`)
                    } catch (e: any) {
                      message.error(e.message)
                    }
                  }
                },
                { default: () => '立即撤销' }
              )
          : undefined
      })
    } catch (e: any) {
      message.error(e.message)
    }
    return
  }

  try {
    const prev = await api.previewBatchDeleteDevices(
      pid,
      devs.map((d) => d.id)
    )
    dialog.warning({
      title: `确认批量删除 ${prev.device_count} 台设备？`,
      content: `其中 ${prev.devices_with_links} 台设备存在连线，共将清理 ${prev.affected_link_count} 条关联连线并一起移入同一回收站批次。`,
      positiveText: `确认删除 (${prev.device_count} 台)`,
      negativeText: '取消',
      onPositiveClick: async () => {
        const res = await api.batchDeleteDevices(
          pid,
          devs.map((d) => d.id)
        )
        store.selectedDeviceIds = []
        store.selectedDeviceId = null
        void store.closeInspector(true)
        await store.reloadProjectAll()
        const notif = notification.success({
          title: '批量删除完成',
          content: res.summary,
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
                  try {
                    const rest = await api.restoreRecycleBatch(pid, res.batch_id)
                    await store.reloadProjectAll()
                    message.success(rest.message || '整批设备与连线已撤销恢复')
                  } catch (e: any) {
                    message.error(e.message)
                  }
                }
              },
              { default: () => '立即撤销整批' }
            )
        })
      }
    })
  } catch (e: any) {
    message.error(e.message)
  }
}

async function removeSelectedFromCanvas() {
  if (isPreviewMode.value) return
  if (!store.currentProject || store.selectedDeviceIds.length === 0) return
  const devs = store.selectedDeviceIds
    .map((id) => store.devices.find((d) => d.id === id))
    .filter((d): d is ProjectDevice => Boolean(d))
  await softRemoveDevicesFromCanvas(devs)
}

interface PairParallelMetrics {
  nx: number
  ny: number
  spacing: number
  dotDist: number
  portDist: number
}

function computePairParallelMetrics(pairA: string, pairB: string, total: number): PairParallelMetrics {
  if (!graph) {
    return { nx: 0, ny: 1, spacing: 18, dotDist: 7, portDist: 32 }
  }
  const nA = graph.getCellById(pairA)
  const nB = graph.getCellById(pairB)
  if (!nA || !nB || !nA.isNode() || !nB.isNode()) {
    return { nx: 0, ny: 1, spacing: 18, dotDist: 7, portDist: 32 }
  }
  const bA = nA.getBBox()
  const bB = nB.getBBox()
  const cA = bA.center
  const cB = bB.center
  const dx = cB.x - cA.x
  const dy = cB.y - cA.y
  const dist = Math.hypot(dx, dy) || 1
  const nx = -dy / dist
  const ny = dx / dist

  const halfW = Math.min(bA.width, bB.width) / 2
  const halfH = Math.min(bA.height, bB.height) / 2
  const projHalfSpan = Math.abs(nx) * Math.max(14, halfW - 8) + Math.abs(ny) * Math.max(14, halfH - 8)
  const spacing = total <= 1 ? 0 : Math.min(20, Math.max(10, (projHalfSpan * 2) / (total - 1)))

  const segLen = Math.max(24, dist - (prefs.nodeStyle === 'compact' ? 60 : 110))
  const dotDist = Math.round(Math.min(10, Math.max(5, segLen * 0.1)))
  const portDist = Math.round(Math.min(42, Math.max(16, segLen * 0.25)))

  return { nx, ny, spacing, dotDist, portDist }
}

function buildIndividualLinkLabels(
  srcPortName: string,
  dstPortName: string,
  dotColor: string,
  textColor: string,
  dotDist: number,
  portDist: number
) {
  const halo = themeColors.value.labelHalo
  // Initial labels render before smart routing; rounded short bends can have a zero tangent.
  return [
    {
      position: { distance: dotDist },
      markup: [{ tagName: 'circle', selector: 'dot' }],
      attrs: {
        dot: { r: 2.8, fill: dotColor, stroke: '#ffffff', strokeWidth: 0.8 }
      }
    },
    {
      position: { distance: portDist, offset: { x: 0, y: 0 }, angle: 0, options: { keepGradient: false, ensureLegibility: true } },
      markup: [{ tagName: 'text', selector: 'txt' }],
      attrs: {
        txt: {
          text: srcPortName,
          x: 0,
          y: 0,
          textAnchor: 'middle',
          textVerticalAnchor: 'middle',
          fill: textColor,
          stroke: halo,
          strokeWidth: 3.5,
          paintOrder: 'stroke',
          fontSize: 10.5,
          fontWeight: 700,
          fontFamily: SYSTEM_FONT_FAMILY,
          display: prefs.portLabelMode === 'all' ? '' : 'none',
          opacity: 1
        }
      }
    },
    {
      position: { distance: -portDist, offset: { x: 0, y: 0 }, angle: 0, options: { keepGradient: false, ensureLegibility: true } },
      markup: [{ tagName: 'text', selector: 'txt' }],
      attrs: {
        txt: {
          text: dstPortName,
          x: 0,
          y: 0,
          textAnchor: 'middle',
          textVerticalAnchor: 'middle',
          fill: textColor,
          stroke: halo,
          strokeWidth: 3.5,
          paintOrder: 'stroke',
          fontSize: 10.5,
          fontWeight: 700,
          fontFamily: SYSTEM_FONT_FAMILY,
          display: prefs.portLabelMode === 'all' ? '' : 'none',
          opacity: 1
        }
      }
    },
    {
      position: { distance: -dotDist },
      markup: [{ tagName: 'circle', selector: 'dot' }],
      attrs: {
        dot: { r: 2.8, fill: dotColor, stroke: '#ffffff', strokeWidth: 0.8 }
      }
    }
  ]
}

function buildAggregatedEdgeLabel(label: string, textColor: string, strokeColor: string) {
  const isDark = themeColors.value.isDark
  return [
    {
      position: 0.5,
      attrs: {
        label: {
          text: label,
          fill: isDark ? '#f8fafc' : textColor,
          fontSize: 11,
          fontWeight: 600,
          fontFamily: SYSTEM_FONT_FAMILY
        },
        body: {
          fill: isDark ? '#1e293b' : '#ffffff',
          stroke: strokeColor,
          strokeWidth: 1,
          rx: 4,
          ry: 4,
          refWidth: '100%',
          refHeight: '100%',
          refWidth2: 8,
          refHeight2: 4,
          refX: -4,
          refY: -2
        }
      }
    }
  ]
}

const CARD_CONN_POINT = { name: 'model-card-rect', args: { strokePad: 1 } } as const

const edgeRouteCache = new EdgeRouteCache()
let elkController: ElkLayoutController | null = null
let elkRequestSequence = 0
let elkGeometryKey = ""
let elkRoutePaths = new Map<string, { x: number; y: number }[]>()
const elkLayoutBusy = ref(false)
let routingFrame: number | null = null
let restoreDragRouting: ((options?: { preserveVertices?: boolean }) => void) | null = null
let routeRecomputePending = false
let dragGestureMoved = false
let dragAffectedEdgeIds: string[] = []
let lastAppliedRouteKey = ''

interface VisibleRoutingContext {
  nodes: RoutingNode[]
  edges: RoutingEdge[]
  frames: RoutingNode[]
  junctionIds: Set<string>
  frameIdsByDevId: Map<string, string[]>
  frameIdsByKey: Map<string, string[]>
}

function visibleRoutingGraph(): VisibleRoutingContext {
  if (!graph) {
    return {
      nodes: [],
      edges: [],
      frames: [],
      junctionIds: new Set(),
      frameIdsByDevId: new Map(),
      frameIdsByKey: new Map()
    }
  }
  const allNodes = graph.getNodes()
  const frameCells: { node: Node; area: number; key: string; members: string[] }[] = []
  const frameIdsByDevId = new Map<string, string[]>()
  const frameIdsByKey = new Map<string, string[]>()
  for (const node of allNodes) {
    const data = node.getData()
    if (!data?.isRoomFrame) continue
    const key = (data.frameKey as string) || ''
    const members = Array.isArray(data.memberDeviceIds) ? (data.memberDeviceIds as string[]) : []
    if (key) {
      let list = frameIdsByKey.get(key)
      if (!list) { list = []; frameIdsByKey.set(key, list) }
      list.push(node.id)
    }
    for (const devId of members) {
      let list = frameIdsByDevId.get(devId)
      if (!list) { list = []; frameIdsByDevId.set(devId, list) }
      list.push(node.id)
    }
    if (node.isVisible() && data.isDraggableFrame) {
      const s = node.getSize()
      frameCells.push({ node, area: s.width * s.height, key, members })
    }
  }
  frameCells.sort((a, b) => a.area - b.area)
  const frames = frameCells.map(({ node }) => ({ id: node.id, ...node.getPosition(), ...node.getSize() }))
  const smallestFrameByDevId = new Map<string, string>()
  const smallestFrameByKey = new Map<string, string>()
  for (const fc of frameCells) {
    if (fc.key && !smallestFrameByKey.has(fc.key)) smallestFrameByKey.set(fc.key, fc.node.id)
    for (const devId of fc.members) {
      if (!smallestFrameByDevId.has(devId)) smallestFrameByDevId.set(devId, fc.node.id)
    }
  }

  const devById = new Map(store.devices.map((device) => [device.id, device]))
  const nodes: RoutingNode[] = []
  const nodeIds = new Set<string>()
  const junctionIds = new Set<string>()
  for (const node of allNodes) {
    if (!node.isVisible()) continue
    const data = node.getData()
    if (!data?.deviceId && !data?.isVisualNode) continue
    const size = node.getSize(), position = node.getPosition()
    const device = data.deviceId ? devById.get(data.deviceId) : undefined
    let frameId = (data.frameKey && smallestFrameByKey.get(data.frameKey)) || smallestFrameByDevId.get(node.id)
    if (!frameId && Array.isArray(data.memberDeviceIds)) {
      for (const mId of data.memberDeviceIds as string[]) {
        const hit = smallestFrameByDevId.get(mId)
        if (hit) { frameId = hit; break }
      }
    }
    if (data.isVisualNode && !data.isCollapsedFrame) junctionIds.add(node.id)
    nodes.push({
      id: node.id, ...position, ...size, frameId,
      bottomExtra: device ? computeNodeTotalBounds(device, prefs, size.height).bottomExtra : 0
    })
    nodeIds.add(node.id)
  }

  const edges: RoutingEdge[] = []
  for (const edge of graph.getEdges()) {
    if (!edge.isVisible()) continue
    const data = edge.getData()
    if (!data?.linkIds?.length) continue
    const sourceId = edge.getSourceCellId()
    const targetId = edge.getTargetCellId()
    if (!nodeIds.has(sourceId) || !nodeIds.has(targetId)) continue
    edges.push({
      id: edge.id,
      sourceId,
      targetId,
      sourcePortName: data.srcPortName,
      targetPortName: data.dstPortName,
      linkUsage: data.usage
    })
  }
  return { nodes, edges, frames, junctionIds, frameIdsByDevId, frameIdsByKey }
}
function collectLabelObstacles(): LabelObstacleRect[] {
  if (!graph) return []
  const obstacles: LabelObstacleRect[] = []
  const devById = new Map(store.devices.map((d) => [d.id, d]))
  for (const node of graph.getNodes()) {
    if (!node.isVisible()) continue
    const data = node.getData()
    if (!data || data.isRoomFrame || data.isTransferGhost || node.id === VIEW_HISTORY_ID) continue
    if (data.isVisualNode && !data.isCollapsedFrame) continue
    if (data.annotationId && (node.getZIndex() ?? 0) <= 6) continue
    const pos = node.getPosition()
    const size = node.getSize()
    obstacles.push({
      x: pos.x - 3,
      y: pos.y - 3,
      width: size.width + 6,
      height: size.height + 6
    })
    if (data.deviceId && prefs.nodeStyle === 'compact') {
      const dev = devById.get(data.deviceId)
      if (!dev) continue
      const lines = buildCompactExternalLines(dev, prefs.labelFields)
      lines.forEach((line, i) => {
        const fontSize = i === 0 ? 11.5 : 10.5
        const fontWeight = i === 0 ? 700 : 500
        const fontFamily = i === 0 ? SYSTEM_FONT_FAMILY : SYSTEM_FONT_FAMILY
        const w = measureCanvasTextWidth(line, fontSize, fontWeight, fontFamily) + 12
        const cy = pos.y + COMPACT_ICON_H + 14 + i * 15
        obstacles.push({
          x: pos.x + COMPACT_ICON_W / 2 - w / 2,
          y: cy - 7.5,
          width: w,
          height: 15
        })
      })
      const tagRow = canvasTagRowLayout(dev, prefs, COMPACT_ICON_H)
      if (tagRow.height > 0 && tagRow.width > 0) {
        obstacles.push({
          x: pos.x + COMPACT_ICON_W / 2 - tagRow.width / 2 - 2,
          y: pos.y + tagRow.y - 2,
          width: tagRow.width + 4,
          height: tagRow.height + 4
        })
      }
    } else if (data.deviceId && prefs.nodeStyle === 'card') {
      const dev = devById.get(data.deviceId)
      if (!dev) continue
      const tagRow = canvasTagRowLayout(dev, prefs, size.height)
      if (tagRow.height > 0 && tagRow.width > 0) {
        obstacles.push({
          x: pos.x + size.width / 2 - tagRow.width / 2 - 2,
          y: pos.y + tagRow.y - 2,
          width: tagRow.width + 4,
          height: tagRow.height + 4
        })
      }
    }
  }
  return obstacles
}

function routePositionsEqual(a: any, b: any): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== 'object' || typeof b !== 'object') return false
  return a.distance === b.distance
    && (a.angle ?? 0) === (b.angle ?? 0)
    && (a.offset?.x ?? 0) === (b.offset?.x ?? 0)
    && (a.offset?.y ?? 0) === (b.offset?.y ?? 0)
    && Boolean(a.options?.keepGradient) === Boolean(b.options?.keepGradient)
    && Boolean(a.options?.ensureLegibility) === Boolean(b.options?.ensureLegibility)
}

function applyResolvedRouteLabelPositions(
  edge: Edge,
  positions: RouteLabelPositions,
  _setOptions?: Record<string, unknown>
) {
  const labels = edge.getLabels()
  if (!labels.length) return
  const data = edge.getData()
  let posChanged = false
  let anchorChanged = false
  const propOpts = { updated: true }

  if (data?.isIndividual && labels.length === 4) {
    const targets: [1 | 2, Edge.LabelPositionObject, 'start' | 'middle' | 'end'][] = [
      [1, positions.source, positions.sourceTextAnchor],
      [2, positions.target, positions.targetTextAnchor]
    ]
    for (const [idx, nextPos, nextAnchor] of targets) {
      const label = labels[idx]
      if (!label) continue
      if (!routePositionsEqual(label.position, nextPos)) {
        if (typeof edge.setPropByPath === 'function') {
          edge.setPropByPath(['labels', String(idx), 'position'], nextPos, propOpts)
        }
        posChanged = true
      }
      if (label.attrs?.txt && label.attrs.txt.textAnchor !== nextAnchor) {
        if (typeof edge.setPropByPath === 'function') {
          edge.setPropByPath(['labels', String(idx), 'attrs', 'txt', 'textAnchor'], nextAnchor, propOpts)
        }
        anchorChanged = true
      }
    }
  } else {
    const label = labels[0]
    if (label && !routePositionsEqual(label.position, positions.aggregate)) {
      if (typeof edge.setPropByPath === 'function') {
        edge.setPropByPath(['labels', '0', 'position'], positions.aggregate, propOpts)
      }
      posChanged = true
    }
  }

  if (!posChanged && !anchorChanged) return
  if (typeof edge.setPropByPath !== 'function') {
    const nextLabels = data?.isIndividual && labels.length === 4
      ? labels.map((label, index) =>
          index === 1 ? { ...label, position: positions.source, attrs: label.attrs?.txt ? { ...label.attrs, txt: { ...label.attrs.txt, textAnchor: positions.sourceTextAnchor } } : label.attrs }
            : index === 2 ? { ...label, position: positions.target, attrs: label.attrs?.txt ? { ...label.attrs, txt: { ...label.attrs.txt, textAnchor: positions.targetTextAnchor } } : label.attrs }
              : { ...label }
        )
      : labels.map((label, index) => (index === 0 ? { ...label, position: positions.aggregate } : { ...label }))
    edge.setLabels(nextLabels)
    return
  }
  const view = graph?.findViewByCell?.(edge) as any
  if (!view) return
  if (view.labelContainer) {
    if (anchorChanged) view.updateLabels()
    view.updateLabelPositions()
  } else {
    graph!.renderer.requestViewUpdate(view, view.getFlag('labels'), { async: false })
  }
}

function buildPortLabelLayoutItem(
  edge: Edge,
  points: readonly RoutingPoint[],
  sourceBottomClearance = 0,
  targetBottomClearance = 0
): PortLabelLayoutItem {
  const data = edge.getData()
  const labels = edge.getLabels()
  const aggText = !data?.isIndividual ? String(labels[0]?.attrs?.label?.text || '') : undefined
  return {
    edgeId: edge.id,
    points,
    isIndividual: Boolean(data?.isIndividual),
    sourceLabel: data?.srcPortName,
    targetLabel: data?.dstPortName,
    aggregateLabel: aggText,
    sourceBottomClearance,
    targetBottomClearance
  }
}

function flushNodePortsView(node: Node) {
  const view = graph?.findViewByCell(node) as any
  if (view?.confirmUpdate) view.confirmUpdate(view.getFlag('ports'))
}

function edgeTerminalsEqual(cur: any, next: any): boolean {
  if (!cur || !next) return false
  if (cur.cell !== next.cell || (cur.port || undefined) !== (next.port || undefined)) return false
  const ca = cur.anchor, na = next.anchor
  if (Boolean(ca) !== Boolean(na)) return false
  if (ca && na) {
    if (ca.name !== na.name || (ca.args?.dx ?? undefined) !== (na.args?.dx ?? undefined) || (ca.args?.dy ?? undefined) !== (na.args?.dy ?? undefined)) {
      return false
    }
  }
  return (cur.connectionPoint?.name || undefined) === (next.connectionPoint?.name || undefined)
    && (cur.connectionPoint?.args?.strokePad ?? undefined) === (next.connectionPoint?.args?.strokePad ?? undefined)
}

function edgePointsEqual(a: readonly { x: number; y: number }[], b: readonly { x: number; y: number }[]): boolean {
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (a[i]!.x !== b[i]!.x || a[i]!.y !== b[i]!.y) return false
  }
  return true
}

function edgeNameConfigEqual(a: any, b: any): boolean {
  if (a === b) return true
  const aName = typeof a === 'string' ? a : (a?.name || 'normal')
  const bName = typeof b === 'string' ? b : (b?.name || 'normal')
  if (aName !== bName) return false
  const aa = typeof a === 'object' && a ? a.args : undefined
  const ba = typeof b === 'object' && b ? b.args : undefined
  if (!aa && !ba) return true
  if (!aa || !ba) return false
  const ka = Object.keys(aa), kb = Object.keys(ba)
  if (ka.length !== kb.length) return false
  for (const k of ka) {
    if (aa[k] !== ba[k]) return false
  }
  return true
}

function applyEdgeRoutingBatch(
  edge: Edge,
  patch: {
    source?: Record<string, any>
    target?: Record<string, any>
    vertices?: RoutingPoint[]
    router?: any
    connector?: any
  },
  forceTerminalUpdate = false
): boolean {
  const opts = { updated: true }
  let terminalChanged = false
  let routeChanged = false
  const setTerm = (side: 'source' | 'target', value: any) => {
    if (typeof edge.setTerminal === 'function') edge.setTerminal(side, value, {}, opts)
    else if (side === 'source') edge.setSource(value, {}, opts)
    else edge.setTarget(value, {}, opts)
  }

  if (patch.source !== undefined && !edgeTerminalsEqual(edge.getSource(), patch.source)) {
    setTerm('source', patch.source)
    terminalChanged = true
  }
  if (patch.target !== undefined && !edgeTerminalsEqual(edge.getTarget(), patch.target)) {
    setTerm('target', patch.target)
    terminalChanged = true
  }
  if (patch.vertices !== undefined && !edgePointsEqual(edge.getVertices(), patch.vertices)) {
    edge.setVertices(patch.vertices, opts)
    routeChanged = true
  }
  if (patch.router !== undefined && !edgeNameConfigEqual(edge.getRouter(), patch.router)) {
    edge.setRouter(patch.router, opts)
    routeChanged = true
  }
  if (patch.connector !== undefined && !edgeNameConfigEqual(edge.getConnector(), patch.connector)) {
    edge.setConnector(patch.connector, opts)
    routeChanged = true
  }

  if (!terminalChanged && !routeChanged && !forceTerminalUpdate) return false
  const view = graph?.findViewByCell?.(edge)
  if (view) {
    const flags = (terminalChanged || forceTerminalUpdate) ? ['source', 'target', 'update'] : ['update']
    graph!.renderer.requestViewUpdate(view, view.getFlag(flags as any), { async: false })
  }
  return true
}

function refreshSmartRoutes() {
  if (!graph || restoreDragRouting) { routeRecomputePending = true; return }
  routeRecomputePending = false
  if (routingFrame !== null) { cancelAnimationFrame(routingFrame); routingFrame = null }
  const { nodes, edges, frames, junctionIds, frameIdsByDevId, frameIdsByKey } = visibleRoutingGraph()
  if (!edges.length) return
  const key = createRouteCacheKey({ nodes, edges, frames, prefs: prefs.edgeRouting })
  if (lastAppliedRouteKey === key && (prefs.edgeRouting.routerMode !== 'elk_orth' || elkGeometryKey === key)) return

  const byNode = new Map(nodes.map((node) => [node.id, node]))
  const previous = isSyncingGraph
  isSyncingGraph = true
  try {
    if (prefs.edgeRouting.routerMode === 'direct') {
      // Visible endpoints are now direct; port cleanup also migrates hidden edges
      // before X6 removes their old smart ports. Keep all physical edge identities.
      for (const node of graph.getNodes()) {
        if (installDirectionalPorts(node, [], { updated: true })) flushNodePortsView(node)
      }
      const config = buildX6EdgeRoutingConfig(prefs.edgeRouting)
      const pairs = new Map<string, RoutingEdge[]>()
      for (const edge of edges) {
        const pair = edge.sourceId < edge.targetId ? `${edge.sourceId}::${edge.targetId}` : `${edge.targetId}::${edge.sourceId}`
        let list = pairs.get(pair)
        if (!list) { list = []; pairs.set(pair, list) }
        list.push(edge)
      }
      for (const pair of pairs.values()) {
        pair.sort((a, b) => (a.sourcePortName || '').localeCompare(b.sourcePortName || '') || a.id.localeCompare(b.id))
        const endpoints = pair[0]!.sourceId < pair[0]!.targetId ? [pair[0]!.sourceId, pair[0]!.targetId] : [pair[0]!.targetId, pair[0]!.sourceId]
        const metrics = computePairParallelMetrics(endpoints[0]!, endpoints[1]!, pair.length)
        pair.forEach((descriptor, index) => {
          const edge = graph!.getCellById(descriptor.id)
          if (!edge?.isEdge()) return
          const offset = (index - (pair.length - 1) / 2) * metrics.spacing
          const args = { dx: Math.round(metrics.nx * offset * 10) / 10, dy: Math.round(metrics.ny * offset * 10) / 10 }
          applyEdgeRoutingBatch(edge, {
            source: { cell: descriptor.sourceId, anchor: { name: 'center', args }, connectionPoint: CARD_CONN_POINT },
            target: { cell: descriptor.targetId, anchor: { name: 'center', args }, connectionPoint: CARD_CONN_POINT },
            vertices: [],
            router: config.router!,
            connector: config.connector!
          })
        })
      }
      const directItems: PortLabelLayoutItem[] = []
      for (const descriptor of edges) {
        const edge = graph!.getCellById(descriptor.id)
        if (!edge?.isEdge()) continue
        const view = graph!.findViewByCell(edge)
        const points = view ? captureX6RoutePath(view as any) : []
        directItems.push(buildPortLabelLayoutItem(
          edge,
          points,
          prefs.nodeStyle === 'compact' ? (byNode.get(descriptor.sourceId)?.bottomExtra || 0) : 0,
          prefs.nodeStyle === 'compact' ? (byNode.get(descriptor.targetId)?.bottomExtra || 0) : 0
        ))
      }
      const resolvedDirect = resolvePortLabelLayouts(directItems, collectLabelObstacles())
      for (const item of directItems) {
        const edge = graph!.getCellById(item.edgeId)
        const positions = resolvedDirect.get(item.edgeId)
        if (edge?.isEdge() && positions) applyResolvedRouteLabelPositions(edge, positions)
      }
      lastAppliedRouteKey = key
      setAllPortMagnetsOpacity(0)
      return
    }

    const allocation = allocateDirectionalPorts(nodes, edges, frames)
    const portChangedNodes = new Set<string>()
    for (const node of nodes) {
      const cell = graph!.getCellById(node.id)
      if (cell?.isNode() && installDirectionalPorts(cell, allocation.portsByNode.get(node.id) || [], { updated: true })) {
        flushNodePortsView(cell)
        portChangedNodes.add(node.id)
      }
    }

    const hiddenIds = graph.getNodes().filter((node) => !node.isVisible() || node.getData()?.isTransferGhost).map((node) => node.id)
    const staticExcluded = [...hiddenIds, ...junctionIds]
    const nonAvoidFrameIds = prefs.edgeRouting.avoidThirdPartyRooms ? [] : frames.map((frame) => frame.id)
    let maxBottom = 0
    const obstacles: RoutingObstacle[] = []
    for (const node of nodes) {
      if ((node.bottomExtra || 0) > maxBottom) maxBottom = node.bottomExtra || 0
      if (!junctionIds.has(node.id)) {
        obstacles.push({ id: node.id, x: node.x, y: node.y, width: node.width, height: node.height + (node.bottomExtra || 0) })
      }
    }
    for (const frame of frames) obstacles.push(frame)
    const maxBottomStub = maxBottom > 0 ? [{ id: '', x: 0, y: 0, width: 0, height: 0, bottomExtra: maxBottom }] : []
    const baseConfig = buildX6EdgeRoutingConfig(prefs.edgeRouting, { nodes: maxBottomStub, frames })

    const plannedPaths = new Map<string, RoutePath>()
    const fallbackEdges: RoutingEdge[] = []
    const isManhattan = prefs.edgeRouting.routerMode === 'manhattan'
    const elkReady = prefs.edgeRouting.routerMode === 'elk_orth' && elkGeometryKey === key
    const terminalFramesForNode = (nodeId: string, out: Set<string>) => {
      const cell = graph!.getCellById(nodeId)
      const data = cell?.getData()
      if (data?.frameKey) {
        for (const fid of frameIdsByKey.get(data.frameKey) || []) out.add(fid)
      }
      for (const fid of frameIdsByDevId.get(nodeId) || []) out.add(fid)
      if (Array.isArray(data?.memberDeviceIds)) {
        for (const mId of data.memberDeviceIds as string[]) {
          for (const fid of frameIdsByDevId.get(mId) || []) out.add(fid)
        }
      }
    }

    for (const descriptor of edges) {
      const edge = graph.getCellById(descriptor.id)
      const ports = allocation.edges.get(descriptor.id)
      if (!edge?.isEdge() || !ports) continue
      const source = byNode.get(descriptor.sourceId)!, target = byNode.get(descriptor.targetId)!
      const termFrameSet = new Set<string>()
      terminalFramesForNode(descriptor.sourceId, termFrameSet)
      terminalFramesForNode(descriptor.targetId, termFrameSet)
      const terminalFrames = [...termFrameSet]

      const elkPoints = elkReady ? elkRoutePaths.get(edge.id) : undefined
      if (elkPoints?.length) {
        const first = elkPoints[0]!, last = elkPoints[elkPoints.length - 1]!
        const sourceCell = graph.getCellById(source.id), targetCell = graph.getCellById(target.id)
        if (sourceCell?.isNode()) {
          sourceCell.setPortProp(ports.source.portId, 'args', { x: first.x - source.x, y: first.y - source.y }, { updated: true })
          flushNodePortsView(sourceCell)
          portChangedNodes.add(source.id)
        }
        if (targetCell?.isNode()) {
          targetCell.setPortProp(ports.target.portId, 'args', { x: last.x - target.x, y: last.y - target.y }, { updated: true })
          flushNodePortsView(targetCell)
          portChangedNodes.add(target.id)
        }
      }

      const excluded = new Set([descriptor.sourceId, descriptor.targetId, ...terminalFrames, ...nonAvoidFrameIds, ...staticExcluded])
      let cached = elkPoints || edgeRouteCache.get(edge.id, key)
      if (!cached && isManhattan) {
        const filteredObstacles = obstacles.filter((obstacle) => !obstacle.id || !excluded.has(obstacle.id))
        const srcPt = { x: Math.round((source.x + ports.source.x) * 100) / 100, y: Math.round((source.y + ports.source.y) * 100) / 100 }
        const tgtPt = { x: Math.round((target.x + ports.target.x) * 100) / 100, y: Math.round((target.y + ports.target.y) * 100) / 100 }
        cached = buildFastOrthogonalRoute({
          // X6 rounds terminal anchors to two decimals before drawing the path.
          source: srcPt,
          target: tgtPt,
          sourceDirection: ports.source.direction,
          targetDirection: ports.target.direction,
          obstacles: filteredObstacles,
          padding: 16
        }) || buildFastOrthogonalRoute({
          source: srcPt,
          target: tgtPt,
          sourceDirection: ports.source.direction,
          targetDirection: ports.target.direction,
          obstacles: filteredObstacles,
          padding: 4
        })
      }
      plannedPaths.set(edge.id, { id: edge.id, points: cached || [],
        excludeObstacleIds: [descriptor.sourceId, descriptor.targetId, ...terminalFrames] })
      if (!cached) {
        fallbackEdges.push(descriptor)
        const routerForEdge = isManhattan && baseConfig.router && typeof baseConfig.router === 'object'
          ? {
              ...baseConfig.router,
              args: {
                ...(baseConfig.router.args as Record<string, any>),
                maxLoopCount: edges.length > 80 ? 250 : 800,
                excludeNodes: [...new Set([...terminalFrames, ...nonAvoidFrameIds, ...staticExcluded])],
                startDirections: [ports.source.direction],
                endDirections: [ports.target.direction]
              }
            }
          : baseConfig.router!
        applyEdgeRoutingBatch(edge, {
          source: { cell: descriptor.sourceId, port: ports.source.portId, connectionPoint: { name: 'anchor' } },
          target: { cell: descriptor.targetId, port: ports.target.portId, connectionPoint: { name: 'anchor' } },
          vertices: [],
          router: routerForEdge,
          connector: { name: 'normal' }
        }, portChangedNodes.has(descriptor.sourceId) || portChangedNodes.has(descriptor.targetId))
      }
    }

    for (const descriptor of fallbackEdges) {
      const edge = graph.getCellById(descriptor.id)
      if (!edge?.isEdge()) continue
      const view = graph.findViewByCell(edge)
      const points = view ? captureX6RoutePath(view as any) : []
      plannedPaths.get(edge.id)!.points = points
    }

    const paths = edges.map((edge) => plannedPaths.get(edge.id)).filter((path): path is RoutePath => !!path && path.points.length >= 2)
    const separated = !prefs.edgeRouting.corridorTrackSeparation || elkReady ? paths : separateCorridorTracks(paths, obstacles)
    const orthItems: PortLabelLayoutItem[] = []
    for (const path of separated) {
      const edge = graph.getCellById(path.id)
      const ports = allocation.edges.get(path.id)
      if (!edge?.isEdge() || !ports) continue
      const srcId = edge.getSourceCellId()
      const dstId = edge.getTargetCellId()
      applyEdgeRoutingBatch(edge, {
        source: { cell: srcId, port: ports.source.portId, connectionPoint: { name: 'anchor' } },
        target: { cell: dstId, port: ports.target.portId, connectionPoint: { name: 'anchor' } },
        router: { name: 'normal' },
        vertices: path.points.slice(1, -1),
        connector: baseConfig.connector!
      }, portChangedNodes.has(srcId) || portChangedNodes.has(dstId))
      edgeRouteCache.set(edge.id, key, path.points)
      orthItems.push(buildPortLabelLayoutItem(edge, path.points))
    }
    const resolvedOrth = resolvePortLabelLayouts(orthItems, collectLabelObstacles())
    for (const item of orthItems) {
      const edge = graph.getCellById(item.edgeId)
      const positions = resolvedOrth.get(item.edgeId)
      if (edge?.isEdge() && positions) applyResolvedRouteLabelPositions(edge, positions)
    }
    lastAppliedRouteKey = key
    setAllPortMagnetsOpacity(0)
  } finally { isSyncingGraph = previous }
}
function scheduleSmartRoutes() {
  routeRecomputePending = true
  if (routingFrame !== null || restoreDragRouting || !graph) return
  routingFrame = requestAnimationFrame(() => { routingFrame = null; refreshSmartRoutes() })
}
function beginSmartRouteDrag(nodeIds: readonly string[]) {
  if (!graph || restoreDragRouting) return
  const ids = new Set(nodeIds)
  const affected = graph.getEdges()
    .filter((edge) => edge.isVisible() && !!edge.getData()?.linkIds?.length && (ids.has(edge.getSourceCellId()) || ids.has(edge.getTargetCellId())))
    .map((edge) => edge.id)
  dragGestureMoved = false
  dragAffectedEdgeIds = affected
  restoreDragRouting = withDragRoutingDegradation(graph, affected, undefined, prefs.edgeRouting)
}
function finishSmartRouteDrag() {
  const restore = restoreDragRouting
  const moved = dragGestureMoved
  const affected = dragAffectedEdgeIds
  restoreDragRouting = null
  dragGestureMoved = false
  dragAffectedEdgeIds = []
  if (!restore) {
    if (routeRecomputePending) refreshSmartRoutes()
    return
  }
  if (!moved && !routeRecomputePending) {
    restore({ preserveVertices: true })
    return
  }
  if (affected.length) edgeRouteCache.invalidate(affected)
  lastAppliedRouteKey = ''
  restore({ preserveVertices: false })
  if (moved || routeRecomputePending) refreshSmartRoutes()
}
function completeMoveAndRouteRelease() {
  if (activeFrameDrag) {
    if (activeFrameDrag.moved) finalizeFrameDrag({ skipRoutes: true })
    else activeFrameDrag = null
  }
  if (dirtyMovedDeviceIds.size > 0 || dirtyMovedAnnotationIds.size > 0) {
    commitDirtyMovedNodes(false, { skipRoutes: true })
  }
  finishSmartRouteDrag()
}
function cancelSmartRoutes() {
  if (routingFrame !== null) cancelAnimationFrame(routingFrame)
  routingFrame = null
  restoreDragRouting = null
  dragGestureMoved = false
  dragAffectedEdgeIds = []
  lastAppliedRouteKey = ''
  edgeRouteCache.clear()
  elkGeometryKey = ""
  elkRoutePaths.clear()
}
function updateParallelEdgesForNode(node: any) {
  if (!graph) return
  lastAppliedRouteKey = ''
  edgeRouteCache.invalidate(graph.getConnectedEdges(node).map((edge) => edge.id))
  scheduleSmartRoutes()
}

const COMPACT_NODE_MARKUP: any[] = [
  { tagName: 'rect', selector: 'connectHalo' },
  { tagName: 'rect', selector: 'card' },
  { tagName: 'rect', selector: 'accentStrip' },
  { tagName: 'text', selector: 'codeText' },
  { tagName: 'circle', selector: 'conflictDot' },
  { tagName: 'rect', selector: 'portTrack' },
  { tagName: 'rect', selector: 'portBar' },
  { tagName: 'text', selector: 'extLine0' },
  { tagName: 'text', selector: 'extLine1' },
  { tagName: 'text', selector: 'extLine2' }
]

const DEVICE_TAG_MARKUP = Array.from({ length: 3 }, (_, i) => ({
  tagName: 'g', selector: 'tagGroup', children: [
    { tagName: 'title', selector: 'tagTitle' },
    { tagName: 'rect', selector: 'tagBody' },
    { tagName: 'text', selector: 'tagText' }
  ]
})).map((item, i) => ({ ...item, selector: 'tagGroup' + i, children: item.children.map((child) => ({ ...child, selector: child.selector + i })) }))
COMPACT_NODE_MARKUP.push(...DEVICE_TAG_MARKUP)

function buildDeviceTagAttrs(dev: ProjectDevice, cardHeight: number): Record<string, any> {
  const row = canvasTagRowLayout(dev, prefs, cardHeight)
  const attrs: Record<string, any> = {}
  for (let i = 0; i < 3; i++) {
    const chip = row.chips[i]
    const colors = tagBadgeColors(chip?.tag || '', store.projectSettings.tag_colors)
    attrs['tagGroup' + i] = { display: chip ? '' : 'none' }
    attrs['tagTitle' + i] = { text: chip?.title || '' }
    attrs['tagBody' + i] = { x: chip?.x || 0, y: chip?.y || 0, width: chip?.width || 0, height: 18, rx: 6, ry: 6, fill: colors.color, stroke: colors.borderColor, strokeWidth: 1 }
    // Override the rect shape's default text reference: chip x/y are absolute.
    attrs['tagText' + i] = { text: chip?.text || '', refX: 0, refY: 0, x: (chip?.x || 0) + (chip?.width || 0) / 2, y: (chip?.y || 0) + 9, textAnchor: 'middle', textVerticalAnchor: 'middle', fill: colors.textColor, fontSize: 10, fontWeight: 600, fontFamily: SYSTEM_FONT_FAMILY }
  }
  return attrs
}

const CARD_NODE_MARKUP: any[] = [
  { tagName: 'rect', selector: 'connectHalo' },
  { tagName: 'rect', selector: 'card' },
  { tagName: 'rect', selector: 'headerBar' },
  { tagName: 'text', selector: 'badgeText' },
  { tagName: 'text', selector: 'locText' },
  { tagName: 'text', selector: 'hostText' },
  { tagName: 'text', selector: 'subText' },
  { tagName: 'text', selector: 'extraText' },
  { tagName: 'rect', selector: 'portTrack' },
  { tagName: 'rect', selector: 'portBar' },
  ...DEVICE_TAG_MARKUP
]

function buildCompactNodeAttrs(
  dev: ProjectDevice,
  theme: ReturnType<typeof categoryTheme>,
  canvasTh: ReturnType<typeof resolveCanvasTheme>,
  isSelected: boolean
): Record<string, any> {
  const isDashedStatus = dev.status === 'reused' || dev.status === 'relocated' || dev.status === 'retired'
  const portRatio = dev.total_ports > 0 ? Math.min(1, dev.used_ports / dev.total_ports) : 0
  const barColor = portRatio >= 0.9 ? '#ef4444' : portRatio >= 0.6 ? '#f59e0b' : '#22c55e'
  const extLines = buildCompactExternalLines(dev, prefs.labelFields)
  const shortCode = deviceShortCode(dev)
  const barMaxW = COMPACT_ICON_W - 14
  const barFillW = Math.max(portRatio > 0 ? 4 : 0, Math.round(barMaxW * portRatio))

  const attrs: Record<string, any> = {
    '.': { opacity: 1 },
    connectHalo: {
      x: -6,
      y: -6,
      width: COMPACT_ICON_W + 12,
      height: COMPACT_ICON_H + 12,
      rx: 14,
      ry: 14,
      fill: 'rgba(37, 99, 235, 0.16)',
      stroke: '#2563eb',
      strokeWidth: 2.2,
      opacity: 0,
      style: { pointerEvents: 'none' }
    },
    card: {
      width: COMPACT_ICON_W,
      height: COMPACT_ICON_H,
      rx: 10,
      ry: 10,
      fill: theme.bg,
      stroke: isSelected ? '#f59e0b' : theme.border,
      strokeWidth: isSelected ? 3.2 : 1.8,
      strokeDasharray: isDashedStatus ? '6 3' : '',
      filter: 'none'
    },
    accentStrip: {
      x: 1.5,
      y: 1.5,
      width: COMPACT_ICON_W - 3,
      height: 7,
      rx: 6,
      ry: 6,
      fill: theme.header
    },
    codeText: {
      text: shortCode,
      refX: 0.5,
      refY: prefs.labelFields.ports ? 26 : 29,
      textAnchor: 'middle',
      textVerticalAnchor: 'middle',
      fill: theme.isLightBg ? theme.textDark : '#ffffff',
      fontSize: shortCode.length >= 3 ? 15 : 17,
      fontWeight: 800,
      fontFamily: SYSTEM_FONT_FAMILY
    },
    conflictDot: {
      cx: COMPACT_ICON_W - 9,
      cy: 14,
      r: 4,
      fill: '#ef4444',
      stroke: '#ffffff',
      strokeWidth: 1.2,
      display: dev.u_conflict ? '' : 'none'
    },
    portTrack: {
      x: 7,
      y: COMPACT_ICON_H - 9,
      width: barMaxW,
      height: 4,
      rx: 2,
      fill: theme.isLightBg ? 'rgba(15,23,42,0.12)' : 'rgba(255,255,255,0.22)',
      display: prefs.labelFields.ports ? '' : 'none'
    },
    portBar: {
      x: 7,
      y: COMPACT_ICON_H - 9,
      width: barFillW,
      height: 4,
      rx: 2,
      fill: barColor,
      display: prefs.labelFields.ports ? '' : 'none'
    }
  }

  for (let i = 0; i < 3; i++) {
    const sel = `extLine${i}`
    const line = extLines[i] || ''
    attrs[sel] = {
      text: line,
      refX: 0.5,
      refY: COMPACT_ICON_H + 14 + i * 15,
      textAnchor: 'middle',
      textVerticalAnchor: 'middle',
      fill: i === 0 ? canvasTh.textPrimary : canvasTh.textSecondary,
      stroke: canvasTh.labelHalo,
      strokeWidth: 3.5,
      paintOrder: 'stroke',
      fontSize: i === 0 ? 11.5 : 10.5,
      fontWeight: i === 0 ? 700 : 500,
      fontFamily: SYSTEM_FONT_FAMILY,
      display: line ? '' : 'none'
    }
  }

  return { ...attrs, ...buildDeviceTagAttrs(dev, COMPACT_ICON_H) }
}

function buildCardNodeAttrs(
  dev: ProjectDevice,
  theme: ReturnType<typeof categoryTheme>,
  isSelected: boolean
) {
  const layout = getCardNodeLayout(dev)
  const isDashedStatus = dev.status === 'reused' || dev.status === 'relocated' || dev.status === 'retired'
  const portRatio = dev.total_ports > 0 ? Math.min(1, dev.used_ports / dev.total_ports) : 0
  const barColor = portRatio >= 0.9 ? '#ef4444' : portRatio >= 0.6 ? '#f59e0b' : '#22c55e'

  const statusTag = prefs.labelFields.status && deviceStatusPrefix(dev.status) ? `${deviceStatusPrefix(dev.status)} ` : ''
  const uLabel = formatCanvasCabinetUText(dev)
  const locStr = prefs.labelFields.location ? [dev.cabinet, uLabel].filter(Boolean).join('·') || dev.room || '未落柜' : ''

  const subParts: string[] = []
  if (prefs.labelFields.model) subParts.push(truncateText(dev.model, 20))
  if (prefs.labelFields.ports) subParts.push(`${dev.used_ports}/${dev.total_ports}口`)
  const extraParts: string[] = []
  if (prefs.labelFields.mgmt_ip && dev.mgmt_ip) extraParts.push(dev.mgmt_ip)
  if (prefs.labelFields.tier && dev.tier) extraParts.push(dev.tier)
  if (prefs.labelFields.role && dev.role) extraParts.push(dev.role)

  const barW = Math.round((CARD_NODE_W - 20) * portRatio)
  const extraStr = extraParts.length > 0 ? truncateText(extraParts.join(' · '), 28) : ''

  const attrs: Record<string, any> = {
    '.': { opacity: 1 },
    connectHalo: {
      x: -6,
      y: -6,
      width: CARD_NODE_W + 12,
      height: layout.nodeH + 12,
      rx: 11,
      ry: 11,
      fill: 'rgba(37, 99, 235, 0.16)',
      stroke: '#2563eb',
      strokeWidth: 2.2,
      opacity: 0,
      style: { pointerEvents: 'none' }
    },
    card: {
      width: CARD_NODE_W,
      height: layout.nodeH,
      rx: 7,
      ry: 7,
      fill: theme.bg,
      stroke: isSelected ? '#f59e0b' : theme.border,
      strokeWidth: isSelected ? 3.2 : 1.6,
      strokeDasharray: isDashedStatus ? '6 3' : '',
      filter: 'none'
    },
    headerBar: { width: CARD_NODE_W, height: 22, rx: 6, ry: 6, fill: theme.header },
    badgeText: {
      text: `${statusTag}${theme.badge}`,
      refX: 8,
      refY: 11,
      textAnchor: 'start',
      textVerticalAnchor: 'middle',
      fill: '#ffffff',
      fontSize: 10.5,
      fontWeight: 700,
      fontFamily: SYSTEM_FONT_FAMILY
    },
    locText: {
      text: truncateText(locStr, 18),
      refX: CARD_NODE_W - 8,
      refY: 11,
      textAnchor: 'end',
      textVerticalAnchor: 'middle',
      fill: '#e2e8f0',
      fontSize: 10,
      fontFamily: SYSTEM_FONT_FAMILY
    },
    hostText: {
      text: prefs.labelFields.hostname ? layout.text : dev.model,
      lineHeight: `${HOST_LINE_H}px`,
      refX: 0.5,
      refY: layout.hostRefY,
      textAnchor: 'middle',
      textVerticalAnchor: 'middle',
      fill: theme.isLightBg ? '#0f172a' : '#f8fafc',
      fontSize: 13,
      fontWeight: 700,
      fontFamily: SYSTEM_FONT_FAMILY
    },
    subText: {
      text: subParts.join(' · '),
      refX: 0.5,
      refY: layout.subRefY,
      textAnchor: 'middle',
      textVerticalAnchor: 'middle',
      fill: theme.isLightBg ? '#475569' : '#cbd5e1',
      fontSize: 10.5,
      fontFamily: SYSTEM_FONT_FAMILY
    },
    extraText: {
      text: extraStr,
      refX: 0.5,
      refY: layout.extraRefY,
      textAnchor: 'middle',
      textVerticalAnchor: 'middle',
      fill: theme.isLightBg ? '#64748b' : '#cbd5e1',
      fontSize: 10,
      fontFamily: SYSTEM_FONT_FAMILY,
      display: extraStr ? '' : 'none'
    },
    portTrack: {
      x: 10,
      y: layout.nodeH - 6,
      width: CARD_NODE_W - 20,
      height: 3,
      rx: 1.5,
      fill: theme.isLightBg ? '#e2e8f0' : 'rgba(255,255,255,0.2)',
      display: prefs.labelFields.ports ? '' : 'none'
    },
    portBar: {
      x: 10,
      y: layout.nodeH - 6,
      width: barW,
      height: 3,
      rx: 1.5,
      fill: barColor,
      display: prefs.labelFields.ports ? '' : 'none'
    }
  }

  return { layout, attrs: { ...attrs, ...buildDeviceTagAttrs(dev, layout.nodeH) } }
}

function addDeviceNodeToGraph(dev: ProjectDevice, isSelected: boolean) {
  if (!graph) return
  const theme = categoryTheme(dev)
  const canvasTh = themeColors.value
  const posX = Number.isFinite(dev.canvas_x) ? dev.canvas_x : 160
  const posY = Number.isFinite(dev.canvas_y) ? dev.canvas_y : 140

  if (prefs.nodeStyle === 'compact') {
    graph.addNode({
      id: dev.id,
      x: posX,
      y: posY,
      width: COMPACT_ICON_W,
      height: COMPACT_ICON_H,
      zIndex: 10,
      data: { deviceId: dev.id, region: dev.region, room: dev.room, tier: dev.tier || '' },
      ports: makeDevicePortAttrs(),
      markup: COMPACT_NODE_MARKUP,
      attrs: buildCompactNodeAttrs(dev, theme, canvasTh, isSelected)
    })
    return
  }

  const { layout, attrs } = buildCardNodeAttrs(dev, theme, isSelected)
  graph.addNode({
    id: dev.id,
    x: posX,
    y: posY,
    width: CARD_NODE_W,
    height: layout.nodeH,
    zIndex: 10,
    data: { deviceId: dev.id, region: dev.region, room: dev.room, tier: dev.tier || '' },
    ports: makeDevicePortAttrs(),
    markup: CARD_NODE_MARKUP,
    attrs
  })
}

function updateDeviceLabelFieldsInPlace(force = false) {
  if (!graph) return
  if (!props.active && !force) {
    dirtyLabelFields = true
    return
  }
  dirtyLabelFields = false
  isSyncingGraph = true
  try {
    const devById = new Map(store.devices.map((d) => [d.id, d]))
    const canvasTh = themeColors.value
    const selectedSet = new Set(store.selectedDeviceIds)
    if (store.selectedDeviceId) selectedSet.add(store.selectedDeviceId)
    const activeHighlightId = portPicker.visible ? portPicker.deviceId : pendingSrc.value?.deviceId || ''

    const run = () => {
      for (const node of graph!.getNodes()) {
        const data = node.getData()
        if (!data?.deviceId) continue
        const dev = devById.get(data.deviceId)
        if (!dev) continue
        const isSelected = selectedSet.has(dev.id) || activeHighlightId === dev.id

        if (prefs.nodeStyle === 'compact') {
          const extLines = buildCompactExternalLines(dev, prefs.labelFields)
          const portRatio = dev.total_ports > 0 ? Math.min(1, dev.used_ports / dev.total_ports) : 0
          const barColor = portRatio >= 0.9 ? '#ef4444' : portRatio >= 0.6 ? '#f59e0b' : '#22c55e'
          const barMaxW = COMPACT_ICON_W - 14
          const barFillW = Math.max(portRatio > 0 ? 4 : 0, Math.round(barMaxW * portRatio))
          const patch: Record<string, any> = {
            ...buildDeviceTagAttrs(dev, COMPACT_ICON_H),
            codeText: { refY: prefs.labelFields.ports ? 26 : 29 },
            portTrack: { display: prefs.labelFields.ports ? '' : 'none' },
            portBar: { width: barFillW, fill: barColor, display: prefs.labelFields.ports ? '' : 'none' }
          }
          for (let i = 0; i < 3; i++) {
            const line = extLines[i] || ''
            patch[`extLine${i}`] = {
              text: line,
              fill: i === 0 ? canvasTh.textPrimary : canvasTh.textSecondary,
              stroke: canvasTh.labelHalo,
              display: line ? '' : 'none'
            }
          }
          if (typeof node.setAttrs === 'function') {
            node.setAttrs(patch)
          }
        } else {
          const theme = categoryTheme(dev)
          const { layout, attrs } = buildCardNodeAttrs(dev, theme, isSelected)
          const curSize = node.getSize()
          if (Math.round(curSize.height) !== Math.round(layout.nodeH) && typeof node.resize === 'function') {
            node.resize(CARD_NODE_W, layout.nodeH)
          }
          if (typeof node.setAttrs === 'function') {
            node.setAttrs({
              ...buildDeviceTagAttrs(dev, layout.nodeH),
              connectHalo: { height: layout.nodeH + 12 },
              card: { height: layout.nodeH },
              badgeText: { text: attrs.badgeText.text },
              locText: { text: attrs.locText.text },
              hostText: { text: attrs.hostText.text, refY: layout.hostRefY },
              subText: { text: attrs.subText.text, refY: layout.subRefY },
              extraText: { text: attrs.extraText.text, refY: layout.extraRefY, display: attrs.extraText.display },
              portTrack: { y: layout.nodeH - 6, display: attrs.portTrack.display },
              portBar: { y: layout.nodeH - 6, width: attrs.portBar.width, fill: attrs.portBar.fill, display: attrs.portBar.display }
            })
          }
        }
      }
      lastAppliedRouteKey = ''
      if (prefs.showRoomFrames || prefs.showDomainFrames) {
        renderFrameOverlays()
      } else {
        scheduleSmartRoutes()
      }
    }

    if (typeof graph.batchUpdate === 'function') {
      graph.batchUpdate('update-label-fields', run)
    } else {
      run()
    }
    lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
  } finally {
    isSyncingGraph = false
  }
}

function updateCanvasThemeInPlace() {
  if (!graph) return
  if (!props.active) {
    dirtyGraphSync = true
    return
  }
  panController?.flushIfActive()
  isSyncingGraph = true
  try {
    const run = () => {
      applyGraphThemeAndGrid()
      const canvasTh = themeColors.value
      if (prefs.nodeStyle === 'compact') {
        for (const node of graph!.getNodes()) {
          if (!node.getData()?.deviceId || typeof node.setAttrs !== 'function') continue
          node.setAttrs({
            extLine0: { fill: canvasTh.textPrimary, stroke: canvasTh.labelHalo },
            extLine1: { fill: canvasTh.textSecondary, stroke: canvasTh.labelHalo },
            extLine2: { fill: canvasTh.textSecondary, stroke: canvasTh.labelHalo }
          })
        }
      }
      for (const edge of graph!.getEdges()) {
        const d = edge.getData()
        if (!d || d.isSchematic) continue
        const style = edgeVisualStyle(d.linkIds, d.linkIds?.length || 1, Boolean(d.isIndividual))
        d.strokeColor = style.stroke
        d.textColor = style.textColor
        edge.attr('line/stroke', style.stroke)
        if (d.isIndividual) {
          const metrics = computePairParallelMetrics(d.pairA, d.pairB, 1)
          const prevLabels = edge.getLabels()
          const nextLabels = buildIndividualLinkLabels(d.srcPortName, d.dstPortName, style.stroke, style.textColor, metrics.dotDist, metrics.portDist)
          if (prevLabels.length === 4) {
            const clonePos = (pos: any) => {
              if (!pos || typeof pos !== 'object') return pos
              return {
                ...pos,
                offset: pos.offset && typeof pos.offset === 'object' ? { ...pos.offset } : pos.offset,
                options: pos.options && typeof pos.options === 'object' ? { ...pos.options } : pos.options
              }
            }
            for (const index of [1, 2] as const) {
              if (prevLabels[index]?.position) nextLabels[index]!.position = clonePos(prevLabels[index]!.position)
              const prevAnchor = prevLabels[index]?.attrs?.txt?.textAnchor
              if (typeof prevAnchor === 'string' && nextLabels[index]?.attrs?.txt) {
                nextLabels[index]!.attrs!.txt!.textAnchor = prevAnchor
              }
            }
          }
          edge.setLabels(nextLabels)
        } else if (typeof d.edgeLabel === 'string') {
          // Aggregated and visual-projection labels use theme-derived colors too: rebuild
          // them so a light/dark switch cannot leave stale text or badge borders.
          edge.setLabels(d.edgeLabel ? buildAggregatedEdgeLabel(d.edgeLabel, style.textColor, style.stroke) : [])
        }
      }
      lastAppliedRouteKey = ''
      if (prefs.showRoomFrames || prefs.showDomainFrames) {
        renderFrameOverlays()
      } else {
        scheduleSmartRoutes()
      }
    }
    if (typeof graph.batchUpdate === 'function') {
      graph.batchUpdate('update-theme', run)
    } else {
      run()
    }
    lastEdgeHighlightSig.clear()
    refreshNodeHighlights(false)
    lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
  } finally {
    isSyncingGraph = false
  }
}

function addAnnotationNodeAndEdge(ann: CanvasAnnotation, onCanvasSet: Set<string>) {
  if (!graph) return
  const w = Math.max(80, ann.width || 160)
  const h = Math.max(36, ann.height || 54)
  const bg = ann.bg_color || (ann.kind === 'box' ? 'rgba(241, 245, 249, 0.5)' : '#eff6ff')
  const border = ann.border_color || (ann.kind === 'existing_net' ? '#64748b' : '#3b82f6')
  const txtColor = ann.text_color || '#0f172a'
  const isExternal = ann.kind === 'cloud' || ann.kind === 'internet' || ann.kind === 'isp' || ann.kind === 'existing_net'

  const markup: any[] = [
    { tagName: 'rect', selector: 'box' },
    { tagName: 'text', selector: 'titleText' }
  ]
  const attrs: Record<string, any> = {
    box: {
      width: w,
      height: h,
      rx: ann.kind === 'cloud' || ann.kind === 'internet' ? 24 : 8,
      ry: ann.kind === 'cloud' || ann.kind === 'internet' ? 24 : 8,
      fill: bg,
      stroke: border,
      strokeWidth: ann.kind === 'text' ? 1 : 1.8,
      strokeDasharray: ann.kind === 'box' || ann.kind === 'existing_net' ? '6 4' : undefined
    },
    titleText: {
      text: isExternal ? `[外部] ${ann.title}` : ann.title || ann.content,
      refX: ann.kind === 'box' ? 12 : 0.5,
      refY: ann.kind === 'box' ? 16 : ann.content && ann.title ? h / 2 - 8 : h / 2,
      textAnchor: ann.kind === 'box' ? 'start' : 'middle',
      textVerticalAnchor: 'middle',
      fill: txtColor,
      fontSize: 12,
      fontWeight: 700,
      fontFamily: SYSTEM_FONT_FAMILY
    }
  }

  if (ann.content && ann.title) {
    markup.push({ tagName: 'text', selector: 'subText' })
    attrs.subText = {
      text: truncateText(ann.content, 36),
      refX: ann.kind === 'box' ? 12 : 0.5,
      refY: ann.kind === 'box' ? 36 : h / 2 + 12,
      textAnchor: ann.kind === 'box' ? 'start' : 'middle',
      textVerticalAnchor: 'middle',
      fill: txtColor,
      opacity: 0.8,
      fontSize: 10.5,
      fontFamily: SYSTEM_FONT_FAMILY
    }
  }

  graph.addNode({
    id: `ann_node_${ann.id}`,
    shape: 'lingtopo-annotation',
    x: ann.x,
    y: ann.y,
    width: w,
    height: h,
    zIndex: ann.kind === 'box' ? 4 : 11,
    data: { annotationId: ann.id },
    markup,
    attrs
  })

  if (ann.linked_device_id && onCanvasSet.has(ann.linked_device_id)) {
    const edgeId = `ann_edge_${ann.id}`
    graph.addEdge({
      id: edgeId,
      source: { cell: `ann_node_${ann.id}`, connectionPoint: CARD_CONN_POINT },
      target: { cell: ann.linked_device_id, connectionPoint: CARD_CONN_POINT },
      zIndex: 5,
      data: { isSchematic: true, annotationId: ann.id, linkedDeviceId: ann.linked_device_id },
      attrs: {
        line: {
          stroke: '#64748b',
          strokeWidth: 1.6,
          strokeDasharray: '6 4',
          opacity: 1,
          targetMarker: { name: 'classic', size: 6 }
        }
      },
      labels: ann.link_label ? buildAggregatedEdgeLabel(ann.link_label, '#475569', '#64748b') : []
    })
    lastEdgeHighlightSig.set(edgeId, '1|0||1|10.5')
  }
}

function syncGraphFromStore(opts?: { immediate?: boolean; progressiveEdges?: boolean; preserveHistory?: boolean }) {
  if (!graph) return
  panController?.flushIfActive()
  cancelPendingGraphBuild()
  const buildSeq = ++graphBuildSeq
  isSyncingGraph = true
  try {
    const pid = store.currentProject?.id || ''

    lastNodeHighlightSig.clear()
    lastEdgeHighlightSig.clear()
    visibleMagnetNodeIds.clear()

    applyGraphThemeAndGrid()
    // resetCells([]) triggers Scheduler.onModelReseted -> clearJobs + removeZPivots + resetViews,
    // guaranteeing no stale SVG cell views or frame overlays can ever linger on the stage.
    cancelSmartRoutes()
    graph.resetCells([])
    if (!opts?.preserveHistory) { viewHistoryGeneration++; queuedViewHistory.length = 0; viewEffects.clear(); viewHistoryToken = 0 }
    ensureViewHistoryCell()

    const onCanvasDevs = visibleOnCanvasDevs.value
    const onCanvasSet = new Set(onCanvasDevs.map((d) => d.id))
    if (hoveredConnectDeviceId.value && !onCanvasSet.has(hoveredConnectDeviceId.value)) {
      hoveredConnectDeviceId.value = null
    }
    hoveredDeviceId.value = null
    clearHoveredEdgeState(false)
    const activeHighlightId = portPicker.visible ? portPicker.deviceId : pendingSrc.value?.deviceId || ''
    const selectedSet = new Set(store.selectedDeviceIds)
    if (store.selectedDeviceId) selectedSet.add(store.selectedDeviceId)
    const defaultStrokeWidth = prefs.nodeStyle === 'compact' ? 1.8 : 1.6

    const buildNodesStage = () => {
      for (const dev of onCanvasDevs) {
        const isSelected = selectedSet.has(dev.id) || activeHighlightId === dev.id
        addDeviceNodeToGraph(dev, isSelected)
        const theme = categoryTheme(dev)
        lastNodeHighlightSig.set(
          dev.id,
          `${isSelected ? 'selected' : 'normal'}|0|${theme.border}|${defaultStrokeWidth}`
        )
      }

      for (const ann of visibleAnnotations.value) {
        addAnnotationNodeAndEdge(ann, onCanvasSet)
      }

      renderFrameOverlaysBase()
    }

    if (typeof graph.batchUpdate === 'function') {
      graph.batchUpdate('sync-graph-nodes', buildNodesStage)
    } else {
      buildNodesStage()
    }

    let needsFitView = false
    if (pid && pid !== restoredProjectId && onCanvasDevs.length > 0) {
      restoredProjectId = pid
      needsFitView = true
    }

    const visibleLinks = visibleCanvasLinks.value

    const buildEdgesStage = () => {
      if (!graph || buildSeq !== graphBuildSeq) return
      const wasSyncing = isSyncingGraph
      isSyncingGraph = true
      try {
        interface EdgeDescriptor {
          id: string
          nodeA: string
          nodeB: string
          pairA: string
          pairB: string
          pairKey: string
          usage: string
          isCrossRoom: boolean
          isIndividual: boolean
          srcPortName: string
          dstPortName: string
          label: string
          linkIds: string[]
          title: string
        }

        const descriptors: EdgeDescriptor[] = []
        if (store.aggregateLinksMode) {
          const bundleMap = new Map<string, ProjectLink[]>()
          for (const l of visibleLinks) {
            const [a, b] = l.src_device_id < l.dst_device_id ? [l.src_device_id, l.dst_device_id] : [l.dst_device_id, l.src_device_id]
            const colorKey = effectiveLinkRules.value.get(l.id)?.id || 'default'
            const key = `${a}||${b}||${l.link_usage}||${l.link_group || ''}||${colorKey}`
            const arr = bundleMap.get(key) || []
            arr.push(l)
            bundleMap.set(key, arr)
          }

          for (const [key, list] of bundleMap.entries()) {
            const first = list[0]
            const [a, b] = first.src_device_id < first.dst_device_id ? [first.src_device_id, first.dst_device_id] : [first.dst_device_id, first.src_device_id]
            let label = ''
            if (first.link_usage === 'peer-link') label = `peer-link (×${list.length})`
            else if (first.link_usage === 'dad') label = `DAD (×${list.length})`
            else if (first.link_usage === 'stack-link') label = `stack-link (×${list.length})`
            else if (first.link_group) label = `${first.link_group} (×${list.length})`
            else if (list.length > 1) label = `×${list.length} · ${first.src_port_rate}`
            else label = `${first.src_port_name} ↔ ${first.dst_port_name}`

            descriptors.push({
              id: `edge_${key}`,
              nodeA: first.src_device_id,
              nodeB: first.dst_device_id,
              pairA: a,
              pairB: b,
              pairKey: `${a}||${b}`,
              usage: first.link_usage,
              isCrossRoom: first.space_type === 'cross_room',
              isIndividual: false,
              srcPortName: first.src_port_name,
              dstPortName: first.dst_port_name,
              label,
              linkIds: list.map((x) => x.id),
              title: `${first.src_hostname} ↔ ${first.dst_hostname} · ${label}`
            })
          }
        } else {
          for (const l of visibleLinks) {
            const [a, b] = l.src_device_id < l.dst_device_id ? [l.src_device_id, l.dst_device_id] : [l.dst_device_id, l.src_device_id]
            descriptors.push({
              id: `edge_lnk_${l.id}`,
              nodeA: l.src_device_id,
              nodeB: l.dst_device_id,
              pairA: a,
              pairB: b,
              pairKey: `${a}||${b}`,
              usage: l.link_usage,
              isCrossRoom: l.space_type === 'cross_room',
              isIndividual: true,
              srcPortName: l.src_port_name,
              dstPortName: l.dst_port_name,
              label: `${l.src_port_name} ↔ ${l.dst_port_name}`,
              linkIds: [l.id],
              title: `${l.src_hostname}(${l.src_port_name}) ↔ ${l.dst_hostname}(${l.dst_port_name})`
            })
          }
        }

        const byPair = new Map<string, EdgeDescriptor[]>()
        for (const desc of descriptors) {
          const arr = byPair.get(desc.pairKey) || []
          arr.push(desc)
          byPair.set(desc.pairKey, arr)
        }

        const addEdgesBatch = () => {
          for (const group of byPair.values()) {
            group.sort((x, y) => x.srcPortName.localeCompare(y.srcPortName) || x.id.localeCompare(y.id))
            const total = group.length
            const metrics = computePairParallelMetrics(group[0].pairA, group[0].pairB, total)

            group.forEach((desc, idx) => {
              const style = edgeVisualStyle(desc.linkIds, desc.linkIds.length, desc.isIndividual)
              const offset = (idx - (total - 1) / 2) * metrics.spacing
              const ox = Math.round(metrics.nx * offset * 10) / 10
              const oy = Math.round(metrics.ny * offset * 10) / 10

              const labels = desc.isIndividual
                ? buildIndividualLinkLabels(desc.srcPortName, desc.dstPortName, style.stroke, style.textColor, metrics.dotDist, metrics.portDist)
                : buildAggregatedEdgeLabel(desc.label, style.textColor, style.stroke)

              graph!.addEdge({
                id: desc.id,
                source: { cell: desc.nodeA, anchor: { name: 'center', args: { dx: ox, dy: oy } }, connectionPoint: CARD_CONN_POINT },
                target: { cell: desc.nodeB, anchor: { name: 'center', args: { dx: ox, dy: oy } }, connectionPoint: CARD_CONN_POINT },
                vertices: [],
                router: { name: 'normal' },
                connector: { name: 'normal' },
                zIndex: 6,
                data: {
                  linkIds: desc.linkIds,
                  title: desc.title,
                  pair: { a: desc.nodeA, b: desc.nodeB },
                  pairKey: desc.pairKey,
                  pairA: desc.pairA,
                  pairB: desc.pairB,
                  pairIdx: idx,
                  nodeA: desc.nodeA,
                  nodeB: desc.nodeB,
                  usage: desc.usage,
                  isCrossRoom: desc.isCrossRoom,
                  isIndividual: desc.isIndividual,
                  srcPortName: desc.srcPortName,
                  dstPortName: desc.dstPortName,
                  edgeLabel: desc.label,
                  strokeColor: style.stroke,
                  textColor: style.textColor,
                  baseStrokeWidth: style.width
                },
                attrs: {
                  line: {
                    stroke: style.stroke,
                    strokeWidth: style.width,
                    strokeDasharray: style.dash,
                    opacity: 1,
                    targetMarker: null,
                    sourceMarker: null,
                    style: { cursor: 'pointer' }
                  }
                },
                labels
              })
              lastEdgeHighlightSig.set(desc.id, `1|0|${desc.isIndividual && prefs.portLabelMode !== 'all' ? 'none' : ''}|1|10.5`)
            })
          }
        }

        if (typeof graph.batchUpdate === 'function') {
          graph.batchUpdate('sync-graph-edges', addEdgesBatch)
        } else {
          addEdgesBatch()
        }

        refreshVisualProjection()
        refreshSmartRoutes()
        const hasExtraHighlight = Boolean(
          (interactionMode.value === 'connect' && hoveredConnectDeviceId.value) ||
          hoveredDeviceId.value ||
          hoveredEdgeId.value ||
          activeHighlightId ||
          (prefs.neighborHighlight && store.selectedDeviceId) ||
          prefs.portLabelMode !== 'all'
        )
        if (hasExtraHighlight) {
          refreshNodeHighlights(false)
        }
        if (l2l3State.viewMode !== 'physical') applyL2L3CanvasOverlay()

        if (pid && pid !== lastCleanedProjectId) {
          lastCleanedProjectId = pid
        }
        // Visibility-only rebuilds retain position history: X6 resolves commands by cell ID.
        // Hidden history targets are temporarily hydrated by performCanvasHistory().
        if (!opts?.preserveHistory) graph.cleanHistory?.()
        updateUndoRedoFlags()

        if (needsFitView) {
          // Deferred fit must not overwrite a viewport the user (or a test) changed in the meantime.
          const scheduledZoom = graph.zoom()
          const scheduledTranslate = graph.translate()
          setTimeout(() => {
            if (!graph) return
            const currentTranslate = graph.translate()
            if (graph.zoom() === scheduledZoom && currentTranslate.tx === scheduledTranslate.tx && currentTranslate.ty === scheduledTranslate.ty) fitView()
          }, 60)
        }
        notifyViewportObservers(true)
        graphLayoutTick.value++
      } finally {
        isSyncingGraph = wasSyncing
      }
    }

    lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
    lastCanvasStructureFingerprint = computeCanvasSyncFingerprint(false)
    notifyViewportObservers(false)
    graphLayoutTick.value++

    const shouldDeferEdges =
      !opts?.immediate &&
      (opts?.progressiveEdges || onCanvasDevs.length >= PROGRESSIVE_BUILD_NODE_THRESHOLD) &&
      visibleLinks.length >= PROGRESSIVE_EDGE_THRESHOLD

    if (shouldDeferEdges) {
      pendingStage2Runner = buildEdgesStage
      cancelPendingStage2 = scheduleAfterPaint(() => {
        cancelPendingStage2 = null
        const run = pendingStage2Runner
        pendingStage2Runner = null
        run?.()
      })
    } else {
      buildEdgesStage()
    }
  } finally {
    isSyncingGraph = false
  }
}

/**
 * A regular aggregate edge only contains links of one effective color rule. Schematic
 * projection edges can mix links: all-same uses that color, otherwise the theme neutral
 * stroke is used (the label gets a 混合色 suffix by the projection builder).
 */
function resolveEdgeLinkColor(linkIds: string[] | undefined): { stroke: string; mixed: boolean; ruleId: string | null } {
  const th = themeColors.value
  if (!linkIds || linkIds.length === 0) return { stroke: th.normalEdgeStroke, mixed: false, ruleId: null }
  let color = ''
  let ruleId: string | null = null
  let mixed = false
  for (let i = 0; i < linkIds.length; i++) {
    const rule = effectiveLinkRules.value.get(linkIds[i])
    const nextColor = (rule?.color || '').toLowerCase()
    if (i === 0) { color = nextColor; ruleId = rule?.id || null }
    else if (nextColor !== color) { mixed = true; break }
  }
  if (mixed) return { stroke: th.normalEdgeStroke, mixed: true, ruleId: null }
  return { stroke: color || th.normalEdgeStroke, mixed: false, ruleId }
}

// Q4: no usage or cross-room visual presets remain — geometry only. Color comes from
// the project's link-color rules; unmatched links use the theme's normal edge color.
function edgeVisualStyle(linkIds: string[] | undefined, count: number, isIndividual: boolean) {
  const th = themeColors.value
  const resolved = resolveEdgeLinkColor(linkIds)
  return { stroke: resolved.stroke, width: isIndividual ? 1.7 : count > 1 ? 2.8 : 1.9, dash: undefined, textColor: th.normalEdgeText }
}

function resolveDeviceRegion(data: { region?: string; room?: string }): string {
  const r = (data?.region || '').trim()
  if (r && r !== '默认区域') return r
  const rm = (data?.room || '').trim()
  if (rm && store.roomRegionMap[rm]) return store.roomRegionMap[rm]
  if (r === '默认区域') return '默认区域'
  return ''
}

function classifyDeviceTier(dev: ProjectDevice, degree: number): number {
  const explicitTier = (dev.tier || '').toLowerCase().trim()
  if (explicitTier) {
    if (explicitTier.includes('出口') || explicitTier.includes('边界') || explicitTier.includes('防火墙') || explicitTier.includes('路由') || explicitTier === 'fw' || explicitTier === 'rt') return 0
    if (explicitTier.includes('核心') || explicitTier.includes('core') || explicitTier.includes('spine')) return 1
    if (explicitTier.includes('汇聚') || explicitTier.includes('agg') || explicitTier.includes('dist')) return 2
    if (explicitTier.includes('接入') || explicitTier.includes('access') || explicitTier.includes('leaf') || explicitTier.includes('tor')) return 3
    if (explicitTier.includes('服务器') || explicitTier.includes('存储') || explicitTier.includes('server') || explicitTier.includes('storage')) return 4
  }

  const role = (dev.role || '').toLowerCase()
  const host = (dev.hostname || '').toLowerCase()
  const cat = (dev.category || '').toLowerCase()
  const text = `${role} ${host}`

  if (cat === 'router' || cat === 'firewall' || text.includes('出口') || text.includes('边界') || text.includes('fw') || text.includes('rt')) return 0
  if (dev.form_factor === 'chassis' || text.includes('核心') || text.includes('core') || text.includes('spine')) return 1
  if (text.includes('汇聚') || text.includes('agg') || text.includes('dist')) return 2
  if (cat === 'server' || cat === 'storage' || text.includes('服务器') || text.includes('srv') || text.includes('存储')) return 4
  if (text.includes('接入') || text.includes('access') || text.includes('leaf') || text.includes('tor')) return 3
  return degree >= 4 ? 2 : 3
}

const TIER_GROUP_NAMES = ['出口 / 边界安全层', '核心交换层 (Core / Spine)', '汇聚分布层 (Aggregation)', '接入 / TOR 层 (Access / Leaf)', '服务器与存储计算层']

function orderTierDevices(devs: ProjectDevice[], haMap: Map<string, Set<string>>): ProjectDevice[] {
  const sorted = [...devs].sort((a, b) => {
    const rmCmp = (a.room || '').localeCompare(b.room || '', 'zh-CN')
    if (rmCmp !== 0) return rmCmp
    const cabCmp = (a.cabinet || '').localeCompare(b.cabinet || '', 'zh-CN')
    if (cabCmp !== 0) return cabCmp
    return a.hostname.localeCompare(b.hostname, 'zh-CN')
  })
  const tierIdSet = new Set(sorted.map((d) => d.id))
  const byId = new Map(sorted.map((d) => [d.id, d]))
  const visited = new Set<string>()
  const out: ProjectDevice[] = []

  for (const d of sorted) {
    if (visited.has(d.id)) continue
    visited.add(d.id)
    out.push(d)
    const partners = haMap.get(d.id)
    if (partners) {
      for (const pid of partners) {
        if (!visited.has(pid) && tierIdSet.has(pid)) {
          const p = byId.get(pid)
          if (p) {
            visited.add(pid)
            out.push(p)
          }
        }
      }
    }
  }
  return out
}

function buildCanvasLinkMaps(onCanvas: ProjectDevice[]) {
  const onCanvasIds = new Set(onCanvas.map((d) => d.id))
  const degreeMap = new Map<string, number>()
  const haMap = new Map<string, Set<string>>()

  for (const l of store.links) {
    if (!onCanvasIds.has(l.src_device_id) || !onCanvasIds.has(l.dst_device_id)) continue
    degreeMap.set(l.src_device_id, (degreeMap.get(l.src_device_id) || 0) + 1)
    degreeMap.set(l.dst_device_id, (degreeMap.get(l.dst_device_id) || 0) + 1)
    if (l.link_usage === 'peer-link' || l.link_usage === 'dad' || l.link_usage === 'stack-link') {
      if (!haMap.has(l.src_device_id)) haMap.set(l.src_device_id, new Set())
      if (!haMap.has(l.dst_device_id)) haMap.set(l.dst_device_id, new Set())
      haMap.get(l.src_device_id)!.add(l.dst_device_id)
      haMap.get(l.dst_device_id)!.add(l.src_device_id)
    }
  }
  return { degreeMap, haMap }
}

function buildOrderedRegionKeys(keys: Iterable<string>): string[] {
  const keySet = new Set(keys)
  const ordered: string[] = []
  const used = new Set<string>()
  for (const r of store.uniqueRegions) {
    if (keySet.has(r) && !used.has(r)) {
      ordered.push(r)
      used.add(r)
    }
  }
  const rest = Array.from(keySet)
    .filter((k) => !used.has(k) && k !== '默认区域' && k !== '未分配区域')
    .sort((a, b) => a.localeCompare(b, 'zh-CN'))
  ordered.push(...rest)
  if (keySet.has('默认区域') && !used.has('默认区域')) ordered.push('默认区域')
  if (keySet.has('未分配区域') && !used.has('未分配区域')) ordered.push('未分配区域')
  return ordered
}

function buildOrderedRoomKeys(keys: Iterable<string>): string[] {
  const keySet = new Set(keys)
  const ordered: string[] = []
  const used = new Set<string>()
  for (const rm of store.uniqueRooms) {
    if (keySet.has(rm) && !used.has(rm)) {
      ordered.push(rm)
      used.add(rm)
    }
  }
  const rest = Array.from(keySet)
    .filter((k) => !used.has(k) && k !== '未分配机房')
    .sort((a, b) => a.localeCompare(b, 'zh-CN'))
  ordered.push(...rest)
  if (keySet.has('未分配机房') && !used.has('未分配机房')) ordered.push('未分配机房')
  return ordered
}

function buildTierSubRows(devs: ProjectDevice[], degreeMap: Map<string, number>, haMap: Map<string, Set<string>>, maxCols: number): ProjectDevice[][] {
  const tiers: ProjectDevice[][] = [[], [], [], [], []]
  for (const d of devs) {
    tiers[classifyDeviceTier(d, degreeMap.get(d.id) || 0)].push(d)
  }
  const subRows: ProjectDevice[][] = []
  for (const tierList of tiers) {
    if (tierList.length === 0) continue
    const ordered = orderTierDevices(tierList, haMap)
    for (let i = 0; i < ordered.length; i += maxCols) {
      subRows.push(ordered.slice(i, i + maxCols))
    }
  }
  return subRows
}

const FRAME_LAYOUT_METRICS = {
  roomPadX: 22,
  roomPadTop: 34,
  roomPadBot: 18,
  roomMinW: 200,
  roomMinH: 110,
  roomTitleFont: 12,
  roomTitleRefX: 12,
  regPadX: 24,
  regPadTop: 38,
  regPadBot: 20,
  regAlonePadX: 26,
  regAlonePadBot: 22,
  regMinW: 240,
  regMinH: 140,
  regTitleFont: 13.5,
  regTitleRefX: 16,
  singlePadX: 24,
  singlePadTop: 38,
  singlePadBot: 20,
  singleMinW: 210,
  singleMinH: 115,
  singleTitleFont: 13,
  singleTitleRefX: 14
} as const

function measureAndLayoutSubRows(subRows: ProjectDevice[][], colStep: number, rowGapY: number) {
  const nodeW = currentNodeWidth()
  const boundsByDev = new Map<string, ReturnType<typeof computeNodeTotalBounds>>()
  let maxNodeVisualW = nodeW
  for (const rw of subRows) {
    for (const d of rw) {
      const cardH = getCardNodeLayout(d).nodeH
      const b = computeNodeTotalBounds(d, prefs, cardH)
      boundsByDev.set(d.id, b)
      const visualW = nodeW + b.sidePad * 2
      if (visualW > maxNodeVisualW) maxNodeVisualW = visualW
    }
  }
  // Ensure adjacent nodes in the same row never overlap their external labels
  const effectiveColStep = Math.max(colStep, Math.ceil(maxNodeVisualW + 24))
  const blockMaxCols = Math.max(1, ...subRows.map((rw) => rw.length))
  const rowCanvasW = (blockMaxCols - 1) * effectiveColStep + nodeW
  const items: { device: ProjectDevice; relX: number; relY: number }[] = []
  let localY = 0
  let visMinX = Infinity
  let visMaxX = -Infinity
  let visMaxY = 0
  for (const rw of subRows) {
    const rwW = (rw.length - 1) * effectiveColStep + nodeW
    const offsetX = Math.round((rowCanvasW - rwW) / 2)
    let maxRowH = 54
    rw.forEach((d, cIdx) => {
      const b = boundsByDev.get(d.id) || computeNodeTotalBounds(d, prefs, getCardNodeLayout(d).nodeH)
      const totalH = b.topHeight + b.bottomExtra
      if (totalH > maxRowH) maxRowH = totalH
      const rx = offsetX + cIdx * effectiveColStep
      const ry = localY
      visMinX = Math.min(visMinX, rx - b.sidePad)
      visMaxX = Math.max(visMaxX, rx + nodeW + b.sidePad)
      visMaxY = Math.max(visMaxY, ry + totalH)
      items.push({ device: d, relX: rx, relY: ry })
    })
    localY += maxRowH + rowGapY
  }
  if (!Number.isFinite(visMinX)) {
    return { width: nodeW, height: 80, items }
  }
  const shiftX = Math.ceil(-visMinX)
  for (const it of items) {
    it.relX += shiftX
  }
  const width = Math.max(nodeW, Math.ceil(visMaxX - visMinX))
  const height = Math.max(80, Math.ceil(visMaxY))
  return { width, height, items }
}

function stableFrameKey(kind: string, title: string, memberDeviceIds: string[], firstDevice?: ProjectDevice) {
  const first = firstDevice || store.devices.find((device) => device.id === memberDeviceIds[0])
  const full = kind === 'region' ? 'region::' + title : prefs.frameGroupMode + '::' + kind + '::' + (prefs.frameGroupMode === 'room_only' ? '' : resolveDeviceRegion(first || {})) + '::' + title
  if (full.length <= 128) return full
  let hash = 2166136261
  for (let index = 0; index < full.length; index++) hash = Math.imul(hash ^ full.charCodeAt(index), 16777619)
  return full.slice(0, 112) + '::' + (hash >>> 0).toString(16)
}
function currentVisualFrames(): VisualTopologyFrameInput[] {
  if (!graph) return []
  const frames: VisualTopologyFrameInput[] = graph.getNodes().filter((node) => node.getData()?.isDraggableFrame).map((node) => {
    const data = node.getData()
    return { id: node.id, key: data.frameKey, label: data.frameTitle, kind: data.frameKind,
      ...node.getPosition(), ...node.getSize(), memberDeviceIds: data.memberDeviceIds || [] }
  })
  const regionSets = frames.filter((frame) => frame.kind === 'region')
    .map((outer) => ({ key: outer.key, members: new Set(outer.memberDeviceIds) }))
  if (regionSets.length) {
    for (const frame of frames) {
      if (frame.kind !== 'room' || frame.memberDeviceIds.length === 0) continue
      const parent = regionSets.find((outer) => frame.memberDeviceIds.every((id) => outer.members.has(id)))
      if (parent) frame.parentKey = parent.key
    }
  }
  return frames
}
function resetVisualProjection() {
  if (!graph) return
  lastAppliedRouteKey = ''
  const prev = isSyncingGraph
  isSyncingGraph = true
  try {
    const run = () => {
      for (const node of graph!.getNodes()) {
        const data = node.getData()
        if (data?.isVisualNode) graph!.removeNode(node)
        else if (data?.deviceId || data?.isRoomFrame || data?.annotationId) {
          if (!node.isVisible()) node.show()
        }
      }
      for (const edge of graph!.getEdges()) {
        if ((edge.getData()?.linkIds || edge.getData()?.isSchematic) && !edge.isVisible()) {
          edge.show()
          lastEdgeHighlightSig.delete(edge.id)
        }
      }
    }
    if (typeof graph.batchUpdate === 'function') graph.batchUpdate('reset-visual-projection', run)
    else run()
  } finally {
    isSyncingGraph = prev
  }
}
function refreshVisualProjection(forceRestyle = false) {
  if (!graph) return
  const previous = isSyncingGraph
  isSyncingGraph = true
  let changed = false
  const unhiddenEdgeIds: string[] = []
  try {
    const apply = () => {
      if (!prefs.collapsedFrameKeys.length && !prefs.edgeRouting.crossRoomTrunkBundling) {
        for (const node of graph!.getNodes()) {
          const data = node.getData()
          if (data?.isVisualNode) {
            graph!.removeNode(node)
            changed = true
          } else if (data?.deviceId || data?.isRoomFrame || data?.annotationId) {
            if (!node.isVisible()) {
              node.show()
              changed = true
            }
          }
        }
        for (const edge of graph!.getEdges()) {
          if ((edge.getData()?.linkIds || edge.getData()?.isSchematic) && !edge.isVisible()) {
            edge.show()
            lastEdgeHighlightSig.delete(edge.id)
            unhiddenEdgeIds.push(edge.id)
            changed = true
          }
        }
        return
      }

      const frames = currentVisualFrames()
      const roomByDevId = new Map<string, string>()
      const regionByDevId = new Map<string, string>()
      for (const frame of frames) {
        const map = frame.kind === 'region' ? regionByDevId : frame.kind === 'room' ? roomByDevId : null
        if (!map) continue
        for (const devId of frame.memberDeviceIds) {
          if (!map.has(devId)) map.set(devId, frame.key)
        }
      }

      const devById = new Map(store.devices.map((device) => [device.id, device]))
      const devNodes = graph!.getNodes().filter((node) => node.getData()?.deviceId && visibleCanvasDeviceIdSet.value.has(node.id))
      const nodes = devNodes.map((node) => {
        const device = devById.get(node.id)!
        return {
          id: node.id,
          ...node.getPosition(),
          ...node.getSize(),
          label: device.hostname,
          tier: device.tier || TIER_GROUP_NAMES[classifyDeviceTier(device, 0)],
          roomKey: roomByDevId.get(node.id),
          regionKey: regionByDevId.get(node.id)
        }
      })
      const plan = buildVisualTopology({
        nodes,
        frames,
        links: visibleCanvasLinks.value,
        collapsedFrameKeys: prefs.collapsedFrameKeys,
        crossRoomTrunkBundling: prefs.edgeRouting.crossRoomTrunkBundling,
        trunkMinLinkCount: prefs.edgeRouting.trunkMinLinkCount
      })
      const hiddenDevices = new Set(plan.hiddenDeviceIds)
      const hiddenLinks = new Set(plan.hiddenLinkIds)
      const hiddenFrames = new Set(plan.hiddenFrameKeys)

      const desiredVisualNodes = new Map(plan.nodes.filter((n) => n.kind !== 'device').map((n) => [n.id, n]))
      const desiredVisualEdges = new Map(plan.edges.filter((e) => e.kind !== 'physical').map((e) => [e.id, e]))

      for (const node of graph!.getNodes()) {
        if (node.id === VIEW_HISTORY_ID) continue
        const data = node.getData()
        if (data?.isTransferGhost) continue
        if (data?.isVisualNode) {
          if (!desiredVisualNodes.has(node.id)) {
            graph!.removeNode(node)
            changed = true
          }
          continue
        }
        if (data?.deviceId || data?.isRoomFrame || data?.annotationId) {
          const shouldHide = hiddenDevices.has(node.id)
            || hiddenFrames.has(data?.frameKey)
            || (data?.frameKind === 'domain' && (data.memberDeviceIds || []).every((id: string) => hiddenDevices.has(id)))
          if (shouldHide && node.isVisible()) {
            node.hide()
            changed = true
          } else if (!shouldHide && !node.isVisible()) {
            node.show()
            changed = true
          }
        }
      }

      for (const edge of graph!.getEdges()) {
        const data = edge.getData()
        if (data?.isVisualEdge) {
          const desired = desiredVisualEdges.get(edge.id)
          if (!desired || edge.getSourceCellId() !== desired.source || edge.getTargetCellId() !== desired.target) {
            graph!.removeEdge(edge)
            lastEdgeHighlightSig.delete(edge.id)
            changed = true
          }
          continue
        }
        if (!data?.linkIds && !data?.isSchematic) continue
        const shouldHide = (data?.linkIds || []).some((id: string) => hiddenLinks.has(id))
          || (data?.isSchematic && hiddenDevices.has(data.linkedDeviceId))
        if (shouldHide && edge.isVisible()) {
          // Reset router/connector before hiding so jumpover unregisters hidden physical edges.
          if ((edge.getRouter()?.name || 'normal') !== 'normal') edge.setRouter({ name: 'normal' }, { updated: true })
          if ((edge.getConnector()?.name || 'normal') !== 'normal') edge.setConnector({ name: 'normal' }, { updated: true })
          edge.hide()
          changed = true
        } else if (!shouldHide && !edge.isVisible()) {
          edge.show()
          lastEdgeHighlightSig.delete(edge.id)
          unhiddenEdgeIds.push(edge.id)
          changed = true
        }
      }

      const dark = themeColors.value.isDark
      for (const node of desiredVisualNodes.values()) {
        const collapsed = node.kind === 'collapsed'
        const zIndex = collapsed ? 10 : 7
        const data = {
          isVisualNode: true,
          isCollapsedFrame: collapsed,
          frameKey: node.frameKey,
          memberDeviceIds: node.memberDeviceIds || [],
          linkIds: node.linkIds || []
        }
        const attrs: Record<string, any> = collapsed
          ? {
              body: { fill: dark ? '#1e293b' : '#eff6ff', stroke: '#64748b', rx: 10, ry: 10, strokeWidth: 1.5 },
              label: {
                text: '[+] ' + (node.label || '机房') + '\n' + node.deviceCount + ' 台设备\n' + Object.entries(node.tierCounts || {}).map(([tier, count]) => tier + ' ' + count).join(' · '),
                fill: dark ? '#e2e8f0' : '#334155',
                fontSize: 11,
                textWrap: { width: -16, height: -10, ellipsis: true },
                style: { cursor: 'pointer' }
              }
            }
          : {
              body: { fill: '#64748b', stroke: '#64748b', rx: 4, ry: 4, strokeWidth: 0 }
            }
        const existing = graph!.getCellById(node.id)
        if (existing?.isNode()) {
          const curPos = existing.getPosition(), curSize = existing.getSize()
          if (curPos.x !== node.x || curPos.y !== node.y) { existing.position(node.x, node.y); changed = true }
          if (curSize.width !== node.width || curSize.height !== node.height) { existing.resize(node.width, node.height); changed = true }
          if (typeof existing.getZIndex === 'function' && existing.getZIndex() !== zIndex) { existing.setZIndex?.(zIndex); changed = true }
          const prevData = existing.getData() || {}
          if (prevData.frameKey !== data.frameKey
            || (prevData.linkIds?.length || 0) !== data.linkIds.length
            || (prevData.memberDeviceIds?.length || 0) !== data.memberDeviceIds.length
            || JSON.stringify(prevData) !== JSON.stringify(data)) {
            existing.setData(data, { overwrite: true })
            changed = true
          }
          if (collapsed) {
            const curLabelText = existing.attr('label/text')
            const curFill = existing.attr('body/fill')
            if (curLabelText !== attrs.label.text || curFill !== attrs.body.fill) {
              existing.setAttrs(attrs)
              changed = true
            }
          }
        } else {
          graph!.addNode({
            id: node.id,
            shape: collapsed ? 'rect' : 'lingtopo-junction',
            x: node.x,
            y: node.y,
            width: node.width,
            height: node.height,
            zIndex,
            data,
            attrs
          })
          changed = true
        }
      }

      for (const edge of desiredVisualEdges.values()) {
        const resolvedColor = resolveEdgeLinkColor(edge.linkIds)
        const color = resolvedColor.stroke
        const textColor = themeColors.value.normalEdgeText
        const zIndex = edge.kind === 'trunk' ? 8 : 6
        const baseLabel = edge.label || ''
        const labelText = resolvedColor.mixed ? (baseLabel ? baseLabel + ' · 混合色' : '混合色') : baseLabel
        const title = labelText || '跨机房物理连线'
        const data = {
          isVisualEdge: true,
          linkIds: edge.linkIds,
          title,
          edgeLabel: labelText,
          usage: 'business',
          isCrossRoom: true,
          nodeA: edge.source,
          nodeB: edge.target,
          baseStrokeWidth: edge.strokeWidth,
          strokeColor: color,
          textColor,
          isMixedColor: resolvedColor.mixed
        }
        const existing = graph!.getCellById(edge.id)
        if (existing?.isEdge()) {
          const prevData = existing.getData() || {}
          if (forceRestyle || prevData.title !== title || prevData.baseStrokeWidth !== edge.strokeWidth
            || prevData.strokeColor !== color || prevData.textColor !== textColor
            || Boolean(prevData.isMixedColor) !== resolvedColor.mixed
            || (prevData.linkIds?.length || 0) !== edge.linkIds.length
            || JSON.stringify(prevData.linkIds) !== JSON.stringify(edge.linkIds)) {
            existing.setData(data, { overwrite: true })
            existing.attr('line/stroke', color)
            existing.attr('line/strokeWidth', edge.strokeWidth)
            existing.attr('line/strokeDasharray', '')
            existing.attr('line/opacity', 1)
            existing.setLabels(labelText ? buildAggregatedEdgeLabel(labelText, textColor, color) : [])
            lastEdgeHighlightSig.delete(edge.id)
            changed = true
          }
          if (existing.id === promotedHoveredEdgeId) {
            promotedHoveredEdgePrevZIndex = zIndex
          } else if (typeof existing.getZIndex === 'function' && existing.getZIndex() !== zIndex) {
            existing.setZIndex?.(zIndex)
            changed = true
          }
        } else {
          graph!.addEdge({
            id: edge.id,
            source: { cell: edge.source },
            target: { cell: edge.target },
            router: { name: 'normal' },
            connector: { name: 'normal' },
            zIndex,
            data,
            attrs: { line: { stroke: color, strokeWidth: edge.strokeWidth, targetMarker: null, sourceMarker: null, style: { cursor: 'pointer' } } },
            labels: labelText ? buildAggregatedEdgeLabel(labelText, textColor, color) : []
          })
          lastEdgeHighlightSig.set(edge.id, '1|0||1|10.5')
          changed = true
        }
      }
    }

    if (typeof graph.batchUpdate === 'function') graph.batchUpdate('visual-projection', apply)
    else apply()

    if (changed) lastAppliedRouteKey = ''
    if (unhiddenEdgeIds.length && (
      hoveredEdgeId.value || hoveredDeviceId.value || store.selectedDeviceId || store.selectedDeviceIds.length
      || prefs.neighborHighlight || prefs.portLabelMode !== 'all'
    )) {
      refreshNodeHighlights(false, unhiddenEdgeIds)
    }
  } finally { isSyncingGraph = previous }
}
function setCollapsedFrames(keys: string[]) {
  if (!graph) return
  finishSpacingPreview(false)
  commitDirtyMovedNodes(true)
  const before = [...prefs.collapsedFrameKeys]
  const after = normalizeCollapsedFrameKeys(keys)
  if (JSON.stringify(before) === JSON.stringify(after)) return
  const apply = (values: string[]) => {
    prefs.collapsedFrameKeys = [...values]
    refreshVisualProjection()
    refreshSmartRoutes()
    graphLayoutTick.value++
    scheduleSaveCanvasPrefs()
  }
  graph.batchUpdate('toggle-frame-collapse', () => recordViewEffect(async (forward) => apply(forward ? after : before)))
  apply(after)
  updateUndoRedoFlags()
}
function toggleFrameCollapse(key?: string) {
  if (!key) return
  setCollapsedFrames(prefs.collapsedFrameKeys.includes(key) ? prefs.collapsedFrameKeys.filter((value) => value !== key) : [...prefs.collapsedFrameKeys, key])
}
function expandAllFrames() { setCollapsedFrames([]) }
function renderFrameOverlays(opts?: { skipRoutes?: boolean }) {
  if (!graph) return
  const previous = isSyncingGraph
  isSyncingGraph = true
  try {
    const run = () => {
      renderFrameOverlaysBase()
      refreshVisualProjection()
    }
    if (typeof graph.batchUpdate === 'function') graph.batchUpdate('render-frame-overlays', run)
    else run()
    if (!opts?.skipRoutes) scheduleSmartRoutes()
    graphLayoutTick.value++
  } finally { isSyncingGraph = previous }
}
function renderFrameOverlaysBase() {
  if (!graph) return
  const existingFrames = graph.getNodes().filter((n) => n.id.startsWith('room_frame_') || n.id.startsWith('domain_frame_'))
  const devNodes = graph.getNodes().filter((n) => visibleCanvasDeviceIdSet.value.has(n.getData()?.deviceId))
  const devById = new Map(store.devices.map((d) => [d.id, d]))
  const boundsForNode = (n: any) => {
    const pos = n.getPosition()
    const size = n.getSize()
    const dev = devById.get(n.getData()?.deviceId || '')
    if (!dev) return { minX: pos.x, maxX: pos.x + size.width, minY: pos.y, maxY: pos.y + size.height }
    const b = computeNodeTotalBounds(dev, prefs, size.height)
    return {
      minX: pos.x - b.sidePad,
      maxX: pos.x + size.width + b.sidePad,
      minY: pos.y,
      maxY: pos.y + size.height + b.bottomExtra
    }
  }

  interface DesiredFrameSpec {
    matchKey: string
    idPrefix: string
    shape: string
    x: number
    y: number
    width: number
    height: number
    zIndex: number
    movable: boolean
    data: Record<string, any>
    markup: any[]
    attrs: Record<string, any>
  }
  const desiredFrames: DesiredFrameSpec[] = []

  const addFrameNode = (
    idPrefix: string,
    _idx: number,
    opts: {
      x: number
      y: number
      width: number
      height: number
      zIndex: number
      rx: number
      fill: string
      stroke: string
      strokeWidth: number
      dash: string
      title: string
      titleColor: string
      fontSize: number
      refX: number
      frameKind: 'region' | 'room' | 'tier' | 'domain'
      memberDeviceIds: string[]
    }
  ) => {
    const isDraggable = opts.frameKind === 'region' || opts.frameKind === 'room'
    const canInteract = isDraggable && interactionMode.value === 'select' && !spacePanActive.value
    const boxStyle = isDraggable
      ? { pointerEvents: canInteract ? 'auto' : 'none', cursor: canInteract ? 'move' : 'default' }
      : { pointerEvents: 'none' }
    const titleStyle = isDraggable
      ? { pointerEvents: canInteract ? 'auto' : 'none', cursor: canInteract ? 'move' : 'default' }
      : { pointerEvents: 'none' }
    const firstDev = opts.memberDeviceIds.length ? devById.get(opts.memberDeviceIds[0]!) : undefined
    const frameKey = stableFrameKey(opts.frameKind, opts.title, opts.memberDeviceIds, firstDev)
    const matchKey = opts.frameKind === 'domain'
      ? `domain::${opts.title}::${[...opts.memberDeviceIds].sort().join(',')}`
      : `${opts.frameKind}::${frameKey}`
    desiredFrames.push({
      matchKey,
      idPrefix,
      shape: opts.frameKind === 'domain' ? 'lingtopo-domain-frame' : 'lingtopo-room-frame',
      x: opts.x,
      y: opts.y,
      width: opts.width,
      height: opts.height,
      zIndex: opts.zIndex,
      movable: isDraggable,
      data: {
        isRoomFrame: true,
        isDraggableFrame: isDraggable,
        frameKind: opts.frameKind,
        frameKey,
        frameTitle: opts.title,
        memberDeviceIds: opts.memberDeviceIds
      },
      markup: [{ tagName: 'rect', selector: 'box' }, { tagName: 'text', selector: 'title' }, ...(isDraggable ? [{ tagName: 'text', selector: 'collapse' }] : [])],
      attrs: {
        collapse: { text: '[-]', refX: opts.width - 26, refY: 18, fill: opts.titleColor, fontSize: 13, event: 'node:toggle-collapse', style: { cursor: 'pointer' } },
        box: {
          width: opts.width,
          height: opts.height,
          rx: opts.rx,
          ry: opts.rx,
          fill: opts.fill,
          stroke: opts.stroke,
          strokeWidth: opts.strokeWidth,
          strokeDasharray: opts.dash,
          style: boxStyle
        },
        title: {
          text: opts.title,
          refX: opts.refX,
          refY: 18,
          textAnchor: 'start',
          textVerticalAnchor: 'middle',
          fill: opts.titleColor,
          fontSize: opts.fontSize,
          fontWeight: 700,
          fontFamily: SYSTEM_FONT_FAMILY,
          style: titleStyle
        }
      }
    })
  }

  // D4: M-LAG & Stack Domain Frames (peer-link / stack-link clusters)
  if (prefs.showDomainFrames && devNodes.length > 0) {
    const nodeById = new Map(devNodes.map((n) => [n.getData().deviceId as string, n]))
    const buildComponents = (usageType: 'peer-link' | 'stack-link') => {
      const adj = new Map<string, Set<string>>()
      for (const l of store.links) {
        if (l.link_usage !== usageType) continue
        if (!nodeById.has(l.src_device_id) || !nodeById.has(l.dst_device_id)) continue
        if (!adj.has(l.src_device_id)) adj.set(l.src_device_id, new Set())
        if (!adj.has(l.dst_device_id)) adj.set(l.dst_device_id, new Set())
        adj.get(l.src_device_id)!.add(l.dst_device_id)
        adj.get(l.dst_device_id)!.add(l.src_device_id)
      }
      const seen = new Set<string>()
      const comps: string[][] = []
      for (const id of adj.keys()) {
        if (seen.has(id)) continue
        const q = [id]
        const comp: string[] = []
        seen.add(id)
        while (q.length > 0) {
          const cur = q.shift()!
          comp.push(cur)
          for (const nb of adj.get(cur) || []) {
            if (!seen.has(nb)) {
              seen.add(nb)
              q.push(nb)
            }
          }
        }
        if (comp.length >= 2) comps.push(comp)
      }
      return comps
    }

    let domIdx = 0
    for (const comp of buildComponents('peer-link')) {
      domIdx++
      const bs = comp.map((id) => boundsForNode(nodeById.get(id)!))
      const minX = Math.min(...bs.map((b) => b.minX)) - 14
      const maxX = Math.max(...bs.map((b) => b.maxX)) + 14
      const minY = Math.min(...bs.map((b) => b.minY)) - 28
      const maxY = Math.max(...bs.map((b) => b.maxY)) + 12
      addFrameNode('domain_frame', domIdx, {
        x: minX,
        y: minY,
        width: maxX - minX,
        height: maxY - minY,
        zIndex: 3,
        rx: 9,
        fill: 'rgba(147, 51, 234, 0.06)',
        stroke: '#9333ea',
        strokeWidth: 1.5,
        dash: '5 4',
        title: `M-LAG 域 (${comp.length}台)`,
        titleColor: themeColors.value.isDark ? '#d8b4fe' : '#6b21a8',
        fontSize: 11,
        refX: 10,
        frameKind: 'domain',
        memberDeviceIds: comp
      })
    }
    for (const comp of buildComponents('stack-link')) {
      domIdx++
      const bs = comp.map((id) => boundsForNode(nodeById.get(id)!))
      const minX = Math.min(...bs.map((b) => b.minX)) - 14
      const maxX = Math.max(...bs.map((b) => b.maxX)) + 14
      const minY = Math.min(...bs.map((b) => b.minY)) - 28
      const maxY = Math.max(...bs.map((b) => b.maxY)) + 12
      addFrameNode('domain_frame', domIdx, {
        x: minX,
        y: minY,
        width: maxX - minX,
        height: maxY - minY,
        zIndex: 3,
        rx: 9,
        fill: 'rgba(5, 150, 105, 0.06)',
        stroke: '#059669',
        strokeWidth: 1.5,
        dash: '6 3',
        title: `堆叠域 (${comp.length}台)`,
        titleColor: themeColors.value.isDark ? '#6ee7b7' : '#047857',
        fontSize: 11,
        refX: 10,
        frameKind: 'domain',
        memberDeviceIds: comp
      })
    }
  }

  const commitDesiredFrames = () => {
    const existingByMatch = new Map<string, Node>()
    const usedIds = new Set<string>()
    for (const existing of existingFrames) {
      usedIds.add(existing.id)
      const data = existing.getData() || {}
      const key = data.frameKind === 'domain'
        ? `domain::${data.frameTitle || ''}::${[...(data.memberDeviceIds || [])].sort().join(',')}`
        : `${data.frameKind || 'room'}::${data.frameKey || ''}`
      if (!existingByMatch.has(key)) existingByMatch.set(key, existing)
    }

    const matchedIds = new Set<string>()
    for (const spec of desiredFrames) {
      const existing = existingByMatch.get(spec.matchKey)
      if (existing && existing.shape === spec.shape) {
        matchedIds.add(existing.id)
        const pos = existing.getPosition(), size = existing.getSize()
        if (pos.x !== spec.x || pos.y !== spec.y) existing.position(spec.x, spec.y)
        if (size.width !== spec.width || size.height !== spec.height) existing.resize(spec.width, spec.height)
        if (typeof existing.getZIndex === 'function' && existing.getZIndex() !== spec.zIndex) existing.setZIndex?.(spec.zIndex)
        const prevData = existing.getData() || {}
        if (prevData.frameTitle !== spec.data.frameTitle
          || prevData.isDraggableFrame !== spec.data.isDraggableFrame
          || JSON.stringify(prevData.memberDeviceIds || []) !== JSON.stringify(spec.data.memberDeviceIds)) {
          existing.setData(spec.data, { overwrite: true })
        }
        if (typeof existing.getAttrs !== 'function' || JSON.stringify(existing.getAttrs()) !== JSON.stringify(spec.attrs)) {
          existing.setAttrs(spec.attrs)
        }
      }
    }

    for (const existing of existingFrames) {
      if (!matchedIds.has(existing.id)) {
        graph!.removeNode(existing)
        usedIds.delete(existing.id)
      }
    }

    let nextId = 1
    for (const spec of desiredFrames) {
      const existing = existingByMatch.get(spec.matchKey)
      if (existing && matchedIds.has(existing.id)) continue
      while (usedIds.has(`${spec.idPrefix}_${nextId}`)) nextId++
      const id = `${spec.idPrefix}_${nextId}`
      usedIds.add(id)
      graph!.addNode({
        id,
        shape: spec.shape,
        x: spec.x,
        y: spec.y,
        width: spec.width,
        height: spec.height,
        zIndex: spec.zIndex,
        movable: spec.movable,
        selectable: false,
        data: spec.data,
        markup: spec.markup,
        attrs: spec.attrs
      })
    }
  }

  if (prefs.showRoomFrames) {
    const palette = [
      { stroke: '#93c5fd', fill: 'rgba(219, 234, 254, 0.24)', outerFill: 'rgba(219, 234, 254, 0.16)', pill: themeColors.value.isDark ? '#93c5fd' : '#1d4ed8' },
      { stroke: '#6ee7b7', fill: 'rgba(209, 250, 229, 0.24)', outerFill: 'rgba(209, 250, 229, 0.16)', pill: themeColors.value.isDark ? '#6ee7b7' : '#047857' },
      { stroke: '#fcd34d', fill: 'rgba(254, 243, 199, 0.24)', outerFill: 'rgba(254, 243, 199, 0.16)', pill: themeColors.value.isDark ? '#fcd34d' : '#b45309' },
      { stroke: '#c4b5fd', fill: 'rgba(237, 233, 254, 0.24)', outerFill: 'rgba(237, 233, 254, 0.16)', pill: themeColors.value.isDark ? '#c4b5fd' : '#6d28d9' }
    ]
    let idx = 0

    if (prefs.frameGroupMode === 'region_room') {
      const regGroups = new Map<string, { title: string; xs: number[]; ys: number[]; hasInnerRoom: boolean; deviceIds: string[] }>()
      const roomGroups = new Map<string, { reg: string; title: string; xs: number[]; ys: number[]; deviceIds: string[] }>()

      for (const n of devNodes) {
        const data = n.getData()
        const devId = data?.deviceId as string | undefined
        const reg = resolveDeviceRegion(data || {})
        const room = (data?.room || '').trim()
        const b = boundsForNode(n)
        if (room) {
          const rk = `${reg || '__noreg__'}::${room}`
          let rmg = roomGroups.get(rk)
          if (!rmg) {
            rmg = { reg, title: `[机房] ${room}`, xs: [], ys: [], deviceIds: [] }
            roomGroups.set(rk, rmg)
          }
          rmg.xs.push(b.minX, b.maxX)
          rmg.ys.push(b.minY, b.maxY)
          if (devId) rmg.deviceIds.push(devId)
        } else if (reg) {
          let rg = regGroups.get(reg)
          if (!rg) {
            rg = { title: `[区域] ${reg}`, xs: [], ys: [], hasInnerRoom: false, deviceIds: [] }
            regGroups.set(reg, rg)
          }
          rg.xs.push(b.minX, b.maxX)
          rg.ys.push(b.minY, b.maxY)
          if (devId) rg.deviceIds.push(devId)
        }
      }

      const roomBoxes: { title: string; minX: number; minY: number; width: number; height: number; deviceIds: string[] }[] = []
      for (const [, rmg] of roomGroups.entries()) {
        const minX = Math.min(...rmg.xs) - FRAME_LAYOUT_METRICS.roomPadX
        const maxX = Math.max(...rmg.xs) + FRAME_LAYOUT_METRICS.roomPadX
        const minY = Math.min(...rmg.ys) - FRAME_LAYOUT_METRICS.roomPadTop
        const maxY = Math.max(...rmg.ys) + FRAME_LAYOUT_METRICS.roomPadBot
        const minW = estimateFrameMinWidth(
          rmg.title,
          FRAME_LAYOUT_METRICS.roomTitleFont,
          FRAME_LAYOUT_METRICS.roomTitleRefX,
          FRAME_LAYOUT_METRICS.roomMinW
        )
        const width = Math.max(minW, maxX - minX)
        const height = Math.max(FRAME_LAYOUT_METRICS.roomMinH, maxY - minY)
        roomBoxes.push({ title: rmg.title, minX, minY, width, height, deviceIds: rmg.deviceIds })
        if (rmg.reg) {
          let rg = regGroups.get(rmg.reg)
          if (!rg) {
            rg = { title: `[区域] ${rmg.reg}`, xs: [], ys: [], hasInnerRoom: true, deviceIds: [] }
            regGroups.set(rmg.reg, rg)
          }
          rg.hasInnerRoom = true
          rg.xs.push(minX, minX + width)
          rg.ys.push(minY, minY + height)
          rg.deviceIds.push(...rmg.deviceIds)
        }
      }

      let colorIdx = 0
      for (const [, rg] of regGroups.entries()) {
        const padX = rg.hasInnerRoom ? FRAME_LAYOUT_METRICS.regPadX : FRAME_LAYOUT_METRICS.regAlonePadX
        const padTop = FRAME_LAYOUT_METRICS.regPadTop
        const padBot = rg.hasInnerRoom ? FRAME_LAYOUT_METRICS.regPadBot : FRAME_LAYOUT_METRICS.regAlonePadBot
        const c = palette[colorIdx++ % palette.length]
        const minX = Math.min(...rg.xs) - padX
        const maxX = Math.max(...rg.xs) + padX
        const minY = Math.min(...rg.ys) - padTop
        const maxY = Math.max(...rg.ys) + padBot
        const regMinW = estimateFrameMinWidth(
          rg.title,
          FRAME_LAYOUT_METRICS.regTitleFont,
          FRAME_LAYOUT_METRICS.regTitleRefX,
          FRAME_LAYOUT_METRICS.regMinW
        )
        addFrameNode('room_frame', ++idx, {
          x: minX,
          y: minY,
          width: Math.max(regMinW, maxX - minX),
          height: Math.max(FRAME_LAYOUT_METRICS.regMinH, maxY - minY),
          zIndex: 1,
          rx: 12,
          fill: c.outerFill,
          stroke: c.stroke,
          strokeWidth: 2,
          dash: '12 6',
          title: rg.title,
          titleColor: c.pill,
          fontSize: FRAME_LAYOUT_METRICS.regTitleFont,
          refX: FRAME_LAYOUT_METRICS.regTitleRefX,
          frameKind: 'region',
          memberDeviceIds: rg.deviceIds
        })
      }
      for (const rb of roomBoxes) {
        addFrameNode('room_frame', ++idx, {
          x: rb.minX,
          y: rb.minY,
          width: rb.width,
          height: rb.height,
          zIndex: 2,
          rx: 8,
          fill: themeColors.value.isDark ? 'rgba(30, 41, 59, 0.5)' : 'rgba(255, 255, 255, 0.55)',
          stroke: '#64748b',
          strokeWidth: 1.5,
          dash: '6 4',
          title: rb.title,
          titleColor: themeColors.value.isDark ? '#cbd5e1' : '#334155',
          fontSize: FRAME_LAYOUT_METRICS.roomTitleFont,
          refX: FRAME_LAYOUT_METRICS.roomTitleRefX,
          frameKind: 'room',
          memberDeviceIds: rb.deviceIds
        })
      }
    } else {
      const groups = new Map<string, { title: string; frameKind: 'region' | 'room' | 'tier'; xs: number[]; ys: number[]; deviceIds: string[] }>()
      for (const n of devNodes) {
        const data = n.getData()
        const devId = data?.deviceId as string | undefined
        const dev = devById.get(devId || '')
        const reg = resolveDeviceRegion(data || {})
        const room = (data?.room || '').trim()
        let groupKey = ''
        let title = ''
        let frameKind: 'region' | 'room' | 'tier' = 'room'

        if (prefs.frameGroupMode === 'tier' && dev) {
          const tIdx = classifyDeviceTier(dev, 0)
          groupKey = `tier::${tIdx}`
          title = TIER_GROUP_NAMES[tIdx]
          frameKind = 'tier'
        } else if (prefs.frameGroupMode === 'region') {
          if (!reg) continue
          groupKey = `region::${reg}`
          title = `[区域] ${reg}`
          frameKind = 'region'
        } else if (prefs.frameGroupMode === 'room_only') {
          if (!room) continue
          groupKey = `room_only::${room}`
          title = `[机房] ${room}`
          frameKind = 'room'
        } else if (room) {
          const label = reg && reg !== '默认区域' ? `${reg} · ${room}` : room
          groupKey = `room::${label}`
          title = `[机房] ${label}`
          frameKind = 'room'
        } else if (reg) {
          groupKey = `region_only::${reg}`
          title = `[区域] ${reg}`
          frameKind = 'region'
        } else {
          continue
        }

        const b = boundsForNode(n)
        let g = groups.get(groupKey)
        if (!g) {
          g = { title, frameKind, xs: [], ys: [], deviceIds: [] }
          groups.set(groupKey, g)
        }
        g.xs.push(b.minX, b.maxX)
        g.ys.push(b.minY, b.maxY)
        if (devId) g.deviceIds.push(devId)
      }

      let colorIdx = 0
      for (const [, g] of groups.entries()) {
        const c = palette[colorIdx++ % palette.length]
        const minX = Math.min(...g.xs) - FRAME_LAYOUT_METRICS.singlePadX
        const maxX = Math.max(...g.xs) + FRAME_LAYOUT_METRICS.singlePadX
        const minY = Math.min(...g.ys) - FRAME_LAYOUT_METRICS.singlePadTop
        const maxY = Math.max(...g.ys) + FRAME_LAYOUT_METRICS.singlePadBot
        const minW = estimateFrameMinWidth(
          g.title,
          FRAME_LAYOUT_METRICS.singleTitleFont,
          FRAME_LAYOUT_METRICS.singleTitleRefX,
          FRAME_LAYOUT_METRICS.singleMinW
        )
        addFrameNode('room_frame', ++idx, {
          x: minX,
          y: minY,
          width: Math.max(minW, maxX - minX),
          height: Math.max(FRAME_LAYOUT_METRICS.singleMinH, maxY - minY),
          zIndex: 1,
          rx: 10,
          fill: c.fill,
          stroke: c.stroke,
          strokeWidth: 2,
          dash: '8 5',
          title: g.title,
          titleColor: c.pill,
          fontSize: FRAME_LAYOUT_METRICS.singleTitleFont,
          refX: FRAME_LAYOUT_METRICS.singleTitleRefX,
          frameKind: g.frameKind,
          memberDeviceIds: g.deviceIds
        })
      }
    }
  }

  commitDesiredFrames()
}

async function applyAutoLayoutPatches(
  patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[],
  mode: CanvasPreferences['frameGroupMode'],
  successMsg: string
) {
  const pid = canvasProjectId
  if (!pid || store.currentProject?.id !== pid) return
  const operation = beginLayoutOperation(pid, [])
  const hidden = store.devices.filter((device) => canvasVisibility.value.hiddenIds.has(device.id))
  const safePatches = offsetLayoutAroundHidden(patches.filter((patch) => visibleCanvasDeviceIdSet.value.has(patch.id)), hidden, prefs.nodeStyle === 'compact' ? 220 : CARD_NODE_W + 20, 180)
  queueDevicePatches(pid, safePatches)
  await flushPendingSaves(false, pid)
  if (!operation.current()) return
  prefs.showRoomFrames = true
  prefs.frameGroupMode = mode
  await flushPendingSaves(false, pid)
  if (!operation.current()) return
  syncGraphFromStore()
  setTimeout(() => { if (operation.current()) fitView() }, 60)
  message.success(successMsg)
}

function cancelElkLayout() {
  elkRequestSequence++
  elkController?.cancel()
  elkLayoutBusy.value = false
}
function elkLayoutInputFingerprint(): string {
  if (!graph) return ''
  const deviceById = new Map(store.devices.map((device) => [device.id, device]))
  const nodes = graph.getNodes().filter((node) => {
    const data = node.getData()
    return !!data?.deviceId && !data?.isVisualNode && !data?.isTransferGhost
  }).map((node) => {
    const { x, y } = node.getPosition(), { width, height } = node.getSize(), device = deviceById.get(node.id)
    return { id: node.id, deviceId: node.getData()?.deviceId, x, y, width, height,
      bottomExtra: device ? computeNodeTotalBounds(device, prefs, height).bottomExtra : 0 }
  }).sort((a, b) => a.id.localeCompare(b.id))
  const edges = graph.getEdges().filter((edge) => {
    const data = edge.getData()
    return !!data?.linkIds?.length && !data?.isVisualEdge
  }).map((edge) => {
    const data = edge.getData()
    return { id: edge.id, source: edge.getSource(), target: edge.getTarget(), vertices: edge.getVertices(),
      linkIds: data?.linkIds, sourcePortName: data?.srcPortName, targetPortName: data?.dstPortName,
      usage: data?.usage, isCrossRoom: data?.isCrossRoom, isIndividual: data?.isIndividual }
  }).sort((a, b) => a.id.localeCompare(b.id))
  const devices = store.devices.map((device) => ({ id: device.id, on_canvas: device.on_canvas, canvas_x: device.canvas_x,
    canvas_y: device.canvas_y, region: device.region, room: device.room })).sort((a, b) => a.id.localeCompare(b.id))
  const links = store.links.map((link) => ({ id: link.id, source: link.src_device_id, target: link.dst_device_id,
    sourceInterface: link.src_interface_id, targetInterface: link.dst_interface_id, sourcePortName: link.src_port_name, targetPortName: link.dst_port_name,
    sourceRate: link.src_port_rate, usage: link.link_usage, group: link.link_group, spaceType: link.space_type }))
    .sort((a, b) => a.id.localeCompare(b.id))
  const frames = currentVisualFrames().map(({ id, key, kind, parentKey, memberDeviceIds }) => ({ id, key, kind, parentKey, memberDeviceIds }))
    .sort((a, b) => a.key.localeCompare(b.key))
  return JSON.stringify({ nodes, edges, devices, links, frames,
    grouping: [prefs.showRoomFrames, prefs.showDomainFrames, prefs.frameGroupMode, store.aggregateLinksMode] })
}
async function autoLayoutWithElk() {
  if (!graph || !canvasProjectId || !props.active || store.loadingProject) return
  finishSpacingPreview(false)
  finishSmartRouteDrag()
  commitDirtyMovedNodes(true)
  cancelElkLayout()
  const request = ++elkRequestSequence, pid = canvasProjectId, contextKey = canvasContextKey.value
  const allowed = new Set(visibleOnCanvasDevs.value.map((device) => device.id))
  const frames = currentVisualFrames()
  const devices = graph.getNodes().filter((node) => node.getData()?.deviceId && allowed.has(node.id))
  if (!devices.length) return
  const physicalEdges = graph.getEdges().filter((edge) => !edge.getData()?.isVisualEdge && edge.getData()?.linkIds?.length && allowed.has(edge.getSourceCellId()) && allowed.has(edge.getTargetCellId()))
  const inputFingerprint = elkLayoutInputFingerprint()
  let accepted = false
  const current = () => !!graph && request === elkRequestSequence && canvasProjectId === pid && canvasContextKey.value === contextKey && props.active && (accepted || elkLayoutInputFingerprint() === inputFingerprint)
  elkLayoutBusy.value = true
  try {
    const { createElkLayoutController } = await import('@/utils/canvas_elk_layout')
    if (!current()) return
    elkController ||= createElkLayoutController()
    const origin = { x: Math.min(...devices.map((node) => node.getPosition().x)), y: Math.min(...devices.map((node) => node.getPosition().y)) }
    const devById = new Map(store.devices.map((device) => [device.id, device]))
    const result = await elkController.layout({
      nodes: devices.map((node) => ({ id: node.id, width: node.getSize().width, bodyHeight: node.getSize().height,
        height: node.getSize().height + computeNodeTotalBounds(devById.get(node.id)!, prefs, node.getSize().height).bottomExtra,
        roomKey: frames.find((frame) => frame.kind === 'room' && frame.memberDeviceIds.includes(node.id))?.key,
        regionKey: frames.find((frame) => frame.kind === 'region' && frame.memberDeviceIds.includes(node.id))?.key })),
      frames, edges: physicalEdges.map((edge) => ({ id: edge.id, source: edge.getSourceCellId(), target: edge.getTargetCellId() })), direction: 'RIGHT', origin
    }, { contextKey, isCurrent: current })
    if (!current()) return
    const installPaths = (value?: ElkLayoutResult) => {
      // Match X6's two-decimal terminal anchors so fractional ELK sections stay orthogonal.
      elkRoutePaths = new Map((value?.edges || []).map((edge) => [edge.id, [edge.sourcePoint, ...edge.vertices, edge.targetPoint]
        .map((point) => ({ x: Math.round(point.x * 100) / 100, y: Math.round(point.y * 100) / 100 }))]))
      const geometry = visibleRoutingGraph()
      elkGeometryKey = createRouteCacheKey({ ...geometry, prefs: prefs.edgeRouting })
      edgeRouteCache.clear()
      refreshSmartRoutes()
    }
    if (!current()) return
    // Our own accepted positions change the fingerprint; retain context/error guards afterward.
    accepted = true
    suppressPosHandler = true
    try {
      graph!.batchUpdate('elk-compound-layout', () => {
        for (const position of result.positions) {
          const cell = graph!.getCellById(position.id)
          if (cell?.isNode()) cell.position(position.x, position.y)
        }
        recordViewEffect(async (forward) => {
          if (canvasProjectId !== pid) return
          renderFrameOverlays()
          installPaths(forward ? result : undefined)
        })
      })
    } finally { suppressPosHandler = false }
    const patches = result.positions.map((position) => ({ id: position.id, canvas_x: position.x, canvas_y: position.y }))
    queueDevicePatches(pid, patches)
    renderFrameOverlays()
    installPaths(result)
    updateUndoRedoFlags()
    await flushPendingSaves(false, pid)
    if (canvasProjectId === pid) message.success('已完成智能正交分层排版，可一步撤销')
  } catch (error: any) {
    if (current() && error?.name !== 'AbortError') message.error(error?.message || '智能分层排版失败')
  } finally { if (request === elkRequestSequence) elkLayoutBusy.value = false }
}

async function autoLayoutByTier() {
  if (!store.currentProject) return
  const onCanvas = visibleOnCanvasDevs.value
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const tiers: ProjectDevice[][] = [[], [], [], [], []]
  for (const d of onCanvas) {
    tiers[classifyDeviceTier(d, degreeMap.get(d.id) || 0)].push(d)
  }

  const colStep = prefs.nodeStyle === 'compact' ? 195 : 245
  const rowGapY = prefs.nodeStyle === 'compact' ? 95 : 85
  const maxPerRow = 6
  const rowsList: ProjectDevice[][] = []
  for (const tl of tiers) {
    if (tl.length === 0) continue
    const ordered = orderTierDevices(tl, haMap)
    for (let i = 0; i < ordered.length; i += maxPerRow) {
      rowsList.push(ordered.slice(i, i + maxPerRow))
    }
  }

  const block = measureAndLayoutSubRows(rowsList, colStep, rowGapY)
  const patches = block.items.map((it) => ({
    id: it.device.id,
    on_canvas: true,
    canvas_x: 90 + it.relX,
    canvas_y: 90 + it.relY
  }))

  await applyAutoLayoutPatches(patches, 'tier', '已按网络层级自动排版（逻辑组网视图）')
}

async function autoLayoutByRegion() {
  if (!store.currentProject) return
  const onCanvas = visibleOnCanvasDevs.value
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRegion = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const regKey = resolveDeviceRegion(d) || '未分配区域'
    const arr = byRegion.get(regKey) || []
    arr.push(d)
    byRegion.set(regKey, arr)
  }

  const orderedKeys = buildOrderedRegionKeys(byRegion.keys())
  const colStep = prefs.nodeStyle === 'compact' ? 215 : 248
  const nodeRowGap = 32
  const maxCols = 4
  const maxRegionCols = 3
  const framePadX = FRAME_LAYOUT_METRICS.singlePadX
  const framePadTop = FRAME_LAYOUT_METRICS.singlePadTop
  const framePadBot = FRAME_LAYOUT_METRICS.singlePadBot
  const gapX = 64
  const gapY = 60

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 80
  let gridY = 90
  let gridCol = 0
  let rowMaxFrameH = 0

  for (const key of orderedKeys) {
    const list = byRegion.get(key) || []
    const subRows = buildTierSubRows(list, degreeMap, haMap, maxCols)
    const block = measureAndLayoutSubRows(subRows, colStep, nodeRowGap)
    const minW = estimateFrameMinWidth(
      `[区域] ${key}`,
      FRAME_LAYOUT_METRICS.singleTitleFont,
      FRAME_LAYOUT_METRICS.singleTitleRefX,
      FRAME_LAYOUT_METRICS.singleMinW
    )
    const frameW = Math.max(minW, block.width + framePadX * 2)
    const frameH = Math.max(FRAME_LAYOUT_METRICS.singleMinH, block.height + framePadTop + framePadBot)

    if (gridCol >= maxRegionCols) {
      gridX = 80
      gridY += rowMaxFrameH + gapY
      gridCol = 0
      rowMaxFrameH = 0
    }

    for (const item of block.items) {
      patches.push({
        id: item.device.id,
        on_canvas: true,
        canvas_x: gridX + framePadX + item.relX,
        canvas_y: gridY + framePadTop + item.relY
      })
    }
    if (frameH > rowMaxFrameH) rowMaxFrameH = frameH
    gridX += frameW + gapX
    gridCol++
  }

  await applyAutoLayoutPatches(patches, 'region', '已按区域自动分组排版')
}

async function autoLayoutByRegionThenRoom() {
  if (!store.currentProject) return
  const onCanvas = visibleOnCanvasDevs.value
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRegion = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const regKey = resolveDeviceRegion(d) || '未分配区域'
    const arr = byRegion.get(regKey) || []
    arr.push(d)
    byRegion.set(regKey, arr)
  }

  const orderedRegionKeys = buildOrderedRegionKeys(byRegion.keys())
  const colStep = prefs.nodeStyle === 'compact' ? 215 : 248
  const nodeRowGapY = 34
  const maxDevColsInRoom = 3
  const maxRoomsPerRegionRow = 2
  const innerRoomGapX = 48
  const innerRoomGapY = 44
  const maxRegionCols = 2
  const outerRegionGapX = 72
  const outerRegionGapY = 68

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 100
  let gridY = 110
  let gridCol = 0
  let rowMaxRegionH = 0

  for (const regKey of orderedRegionKeys) {
    const regDevs = byRegion.get(regKey) || []
    const byRoom = new Map<string, ProjectDevice[]>()
    for (const d of regDevs) {
      const rmKey = (d.room || '').trim() || '未分配机房'
      const arr = byRoom.get(rmKey) || []
      arr.push(d)
      byRoom.set(rmKey, arr)
    }
    const orderedRooms = buildOrderedRoomKeys(byRoom.keys())
    const hasInnerRoom = orderedRooms.some((rm) => rm !== '未分配机房')
    const regPadX = hasInnerRoom ? FRAME_LAYOUT_METRICS.regPadX : FRAME_LAYOUT_METRICS.regAlonePadX
    const regPadTop = FRAME_LAYOUT_METRICS.regPadTop
    const regPadBot = hasInnerRoom ? FRAME_LAYOUT_METRICS.regPadBot : FRAME_LAYOUT_METRICS.regAlonePadBot

    const roomPlacements: {
      frameX: number
      frameY: number
      padX: number
      padTop: number
      items: { device: ProjectDevice; relX: number; relY: number }[]
    }[] = []
    let innerX = 0
    let innerY = 0
    let innerCol = 0
    let innerRowMaxH = 0
    let roomsSpanW = 0
    let roomsSpanH = 0

    for (const rmKey of orderedRooms) {
      const roomDevs = byRoom.get(rmKey) || []
      const subRows = buildTierSubRows(roomDevs, degreeMap, haMap, maxDevColsInRoom)
      const roomBlock = measureAndLayoutSubRows(subRows, colStep, nodeRowGapY)
      const isNamedRoom = rmKey !== '未分配机房'
      const padX = isNamedRoom ? FRAME_LAYOUT_METRICS.roomPadX : 0
      const padTop = isNamedRoom ? FRAME_LAYOUT_METRICS.roomPadTop : 0
      const padBot = isNamedRoom ? FRAME_LAYOUT_METRICS.roomPadBot : 0
      const roomMinW = isNamedRoom
        ? estimateFrameMinWidth(
            `[机房] ${rmKey}`,
            FRAME_LAYOUT_METRICS.roomTitleFont,
            FRAME_LAYOUT_METRICS.roomTitleRefX,
            FRAME_LAYOUT_METRICS.roomMinW
          )
        : 0
      const rmW = Math.max(roomMinW, roomBlock.width + padX * 2)
      const rmH = Math.max(isNamedRoom ? FRAME_LAYOUT_METRICS.roomMinH : 0, roomBlock.height + padTop + padBot)

      if (innerCol >= maxRoomsPerRegionRow) {
        innerX = 0
        innerY += innerRowMaxH + innerRoomGapY
        innerCol = 0
        innerRowMaxH = 0
      }

      roomPlacements.push({ frameX: innerX, frameY: innerY, padX, padTop, items: roomBlock.items })
      roomsSpanW = Math.max(roomsSpanW, innerX + rmW)
      roomsSpanH = Math.max(roomsSpanH, innerY + rmH)
      if (rmH > innerRowMaxH) innerRowMaxH = rmH
      innerX += rmW + innerRoomGapX
      innerCol++
    }

    const regMinW = estimateFrameMinWidth(
      `[区域] ${regKey}`,
      FRAME_LAYOUT_METRICS.regTitleFont,
      FRAME_LAYOUT_METRICS.regTitleRefX,
      FRAME_LAYOUT_METRICS.regMinW
    )
    const regionW = Math.max(regMinW, roomsSpanW + regPadX * 2)
    const regionH = Math.max(FRAME_LAYOUT_METRICS.regMinH, roomsSpanH + regPadTop + regPadBot)

    if (gridCol >= maxRegionCols) {
      gridX = 100
      gridY += rowMaxRegionH + outerRegionGapY
      gridCol = 0
      rowMaxRegionH = 0
    }

    for (const rp of roomPlacements) {
      for (const item of rp.items) {
        patches.push({
          id: item.device.id,
          on_canvas: true,
          canvas_x: gridX + regPadX + rp.frameX + rp.padX + item.relX,
          canvas_y: gridY + regPadTop + rp.frameY + rp.padTop + item.relY
        })
      }
    }
    if (regionH > rowMaxRegionH) rowMaxRegionH = regionH
    gridX += regionW + outerRegionGapX
    gridCol++
  }

  await applyAutoLayoutPatches(patches, 'region_room', '已在区域排版基础上按机房自动排版')
}

async function autoLayoutByRoomOnly() {
  if (!store.currentProject) return
  const onCanvas = visibleOnCanvasDevs.value
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRoom = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const rmKey = (d.room || '').trim() || '未分配机房'
    const arr = byRoom.get(rmKey) || []
    arr.push(d)
    byRoom.set(rmKey, arr)
  }

  const orderedRooms = buildOrderedRoomKeys(byRoom.keys())
  const colStep = prefs.nodeStyle === 'compact' ? 215 : 248
  const nodeRowGap = 32
  const maxCols = 3
  const maxRoomCols = 3
  const framePadX = FRAME_LAYOUT_METRICS.singlePadX
  const framePadTop = FRAME_LAYOUT_METRICS.singlePadTop
  const framePadBot = FRAME_LAYOUT_METRICS.singlePadBot
  const roomGapX = 64
  const roomGapY = 60

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 80
  let gridY = 90
  let gridCol = 0
  let rowMaxH = 0

  for (const rmKey of orderedRooms) {
    const list = byRoom.get(rmKey) || []
    const subRows = buildTierSubRows(list, degreeMap, haMap, maxCols)
    const block = measureAndLayoutSubRows(subRows, colStep, nodeRowGap)
    const minW = estimateFrameMinWidth(
      `[机房] ${rmKey}`,
      FRAME_LAYOUT_METRICS.singleTitleFont,
      FRAME_LAYOUT_METRICS.singleTitleRefX,
      FRAME_LAYOUT_METRICS.singleMinW
    )
    const frameW = Math.max(minW, block.width + framePadX * 2)
    const frameH = Math.max(FRAME_LAYOUT_METRICS.singleMinH, block.height + framePadTop + framePadBot)

    if (gridCol >= maxRoomCols) {
      gridX = 80
      gridY += rowMaxH + roomGapY
      gridCol = 0
      rowMaxH = 0
    }

    for (const item of block.items) {
      patches.push({
        id: item.device.id,
        on_canvas: true,
        canvas_x: gridX + framePadX + item.relX,
        canvas_y: gridY + framePadTop + item.relY
      })
    }
    if (frameH > rowMaxH) rowMaxH = frameH
    gridX += frameW + roomGapX
    gridCol++
  }

  await applyAutoLayoutPatches(patches, 'room_only', '已仅按机房自动分组排版')
}

// D6 Interactive SVG MiniMap calculation & drag-to-pan
const miniMapNodes = computed(() => {
  void graphLayoutTick.value
  const devs = visibleOnCanvasDevs.value
  if (devs.length === 0) {
    return { items: [] as { id: string; x: number; y: number; w: number; h: number; selected: boolean; color: string }[], minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity }
  }
  const nw = currentNodeWidth()
  const nh = prefs.nodeStyle === 'compact' ? COMPACT_ICON_H : 74
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity
  const selectedSet = new Set(store.selectedDeviceIds)
  if (store.selectedDeviceId) selectedSet.add(store.selectedDeviceId)

  const items = devs.map((d) => {
    const x = d.canvas_x || 0
    const y = d.canvas_y || 0
    if (x < minX) minX = x
    if (y < minY) minY = y
    if (x + nw > maxX) maxX = x + nw
    if (y + nh > maxY) maxY = y + nh
    return {
      id: d.id,
      x,
      y,
      w: nw,
      h: nh,
      selected: selectedSet.has(d.id),
      color: categoryTheme(d).header
    }
  })
  return { items, minX, minY, maxX, maxY }
})

const miniMapBaseViewBox = computed(() => {
  const cached = miniMapNodes.value
  if (cached.items.length === 0) return '0 0 400 300'
  const pad = 120
  const vx = Math.round(cached.minX - pad)
  const vy = Math.round(cached.minY - pad)
  const vw = Math.max(400, Math.round(cached.maxX - cached.minX + pad * 2))
  const vh = Math.max(260, Math.round(cached.maxY - cached.minY + pad * 2))
  return `${vx} ${vy} ${vw} ${vh}`
})

function syncMiniMapViewport(overrideTx?: number, overrideTy?: number, overrideZoom?: number) {
  if (!prefs.showMiniMap || initialGraphPending.value) {
    miniMapBounds = null
    miniMapOverlayMeta = null
    if (miniMapVpBoxRef.value) miniMapVpBoxRef.value.style.display = 'none'
    return
  }
  const cached = miniMapNodes.value
  let tx = overrideTx ?? 0
  let ty = overrideTy ?? 0
  let zoom = overrideZoom ?? 1
  if (graph && (overrideTx === undefined || overrideTy === undefined || overrideZoom === undefined)) {
    const tr = graph.translate()
    if (overrideTx === undefined) tx = tr.tx
    if (overrideTy === undefined) ty = tr.ty
    if (overrideZoom === undefined) zoom = graph.zoom()
  }
  const size = getCachedStageSize()
  const result = computeMiniMapViewport(
    {
      count: cached.items.length,
      minX: cached.minX,
      minY: cached.minY,
      maxX: cached.maxX,
      maxY: cached.maxY
    },
    size.width,
    size.height,
    tx,
    ty,
    zoom
  )
  miniMapBounds = result.bounds
  if (miniMapSvgRef.value && result.viewBox !== lastMiniMapViewBox) {
    miniMapSvgRef.value.setAttribute('viewBox', result.viewBox)
    lastMiniMapViewBox = result.viewBox
  }
  const wrapEl = miniMapWrapRef.value
  if (wrapEl && wrapEl.clientWidth > 0 && wrapEl.clientHeight > 0) {
    cachedMiniMapSize = { width: wrapEl.clientWidth, height: wrapEl.clientHeight }
  }
  const boxEl = miniMapVpBoxRef.value
  const overlay =
    result.bounds && result.vpRect
      ? computeMiniMapOverlayRect(result.bounds, result.vpRect, cachedMiniMapSize.width, cachedMiniMapSize.height)
      : null
  if (result.bounds && overlay) {
    miniMapOverlayMeta = {
      vx: result.bounds.vx,
      vy: result.bounds.vy,
      vw: result.bounds.vw,
      vh: result.bounds.vh,
      scale: overlay.scale,
      padX: overlay.padX,
      padY: overlay.padY
    }
    if (boxEl) {
      boxEl.style.display = ''
      boxEl.style.width = `${overlay.w}px`
      boxEl.style.height = `${overlay.h}px`
      boxEl.style.transform = `translate3d(${overlay.x}px, ${overlay.y}px, 0)`
    }
  } else {
    miniMapOverlayMeta = null
    if (boxEl) {
      boxEl.style.display = 'none'
    }
  }
}

function syncMiniMapPanFrame(tx: number, ty: number, zoom: number) {
  if (!prefs.showMiniMap || initialGraphPending.value) return
  const boxEl = miniMapVpBoxRef.value
  if (!boxEl) return
  if (!miniMapOverlayMeta) {
    syncMiniMapViewport(tx, ty, zoom)
    return
  }
  const safeZoom = Number.isFinite(zoom) && zoom > 0 ? zoom : 1
  const vpX = (-tx / safeZoom) || 0
  const vpY = (-ty / safeZoom) || 0
  const px = miniMapOverlayMeta.padX + (vpX - miniMapOverlayMeta.vx) * miniMapOverlayMeta.scale
  const py = miniMapOverlayMeta.padY + (vpY - miniMapOverlayMeta.vy) * miniMapOverlayMeta.scale
  boxEl.style.transform = `translate3d(${px}px, ${py}px, 0)`
}

function scheduleMiniMapSync() {
  if (!prefs.showMiniMap || initialGraphPending.value) return
  if (typeof requestAnimationFrame !== 'function') {
    syncMiniMapViewport()
    return
  }
  if (miniMapSyncFrame !== null) return
  miniMapSyncFrame = requestAnimationFrame(() => {
    miniMapSyncFrame = null
    syncMiniMapViewport()
  })
}

watch(
  [() => prefs.showMiniMap, initialGraphPending, miniMapNodes],
  () => {
    lastMiniMapViewBox = ''
    syncMiniMapViewport()
  },
  { flush: 'post' }
)

function onMiniMapMouseDown(ev: MouseEvent) {
  if (!graph || !containerRef.value) return
  panController?.flushIfActive()
  if (!miniMapBounds) syncMiniMapViewport()
  const el = ev.currentTarget as HTMLElement
  const rect = el.getBoundingClientRect()
  const meta = miniMapOverlayMeta
  const b = miniMapBounds
  if (!b || rect.width <= 0 || rect.height <= 0) return

  const panToClient = (cx: number, cy: number) => {
    if (meta && meta.scale > 0) {
      const targetLocalX = meta.vx + (cx - rect.left - meta.padX) / meta.scale
      const targetLocalY = meta.vy + (cy - rect.top - meta.padY) / meta.scale
      graph?.centerPoint(targetLocalX, targetLocalY)
      return
    }
    const rx = (cx - rect.left) / rect.width
    const ry = (cy - rect.top) / rect.height
    const targetLocalX = b.vx + rx * b.vw
    const targetLocalY = b.vy + ry * b.vh
    graph?.centerPoint(targetLocalX, targetLocalY)
  }
  panToClient(ev.clientX, ev.clientY)

  let moveRaf: number | null = null
  let pendingX = ev.clientX
  let pendingY = ev.clientY
  const onMove = (me: MouseEvent) => {
    pendingX = me.clientX
    pendingY = me.clientY
    if (typeof requestAnimationFrame !== 'function') {
      panToClient(pendingX, pendingY)
      return
    }
    if (moveRaf !== null) return
    moveRaf = requestAnimationFrame(() => {
      moveRaf = null
      panToClient(pendingX, pendingY)
    })
  }
  const onUp = () => {
    if (moveRaf !== null && typeof cancelAnimationFrame === 'function') {
      cancelAnimationFrame(moveRaf)
      moveRaf = null
    }
    window.removeEventListener('mousemove', onMove)
    window.removeEventListener('mouseup', onUp)
    cleanupMiniMapListeners = null
  }
  cleanupMiniMapListeners?.()
  cleanupMiniMapListeners = onUp
  window.addEventListener('mousemove', onMove)
  window.addEventListener('mouseup', onUp)
}

function onDropToCanvas(ev: DragEvent) {
  if (!graph || !ev.dataTransfer) return
  if (isPreviewMode.value) {
    message.info('当前为预览模式，切换至「选择」模式后可拖入设备')
    return
  }
  const pt = graph.clientToLocal({ x: ev.clientX, y: ev.clientY })
  const tplId = ev.dataTransfer.getData('application/lingtopo-template')
  const existingDevId = ev.dataTransfer.getData('application/lingtopo-device')
  const hw = currentNodeWidth() / 2
  const hh = prefs.nodeStyle === 'compact' ? COMPACT_ICON_H / 2 : 37

  if (tplId) {
    emit('request-drop-template', { templateId: tplId, x: Math.round(pt.x - hw), y: Math.round(pt.y - hh) })
  } else if (existingDevId) {
    emit('request-place-existing', { deviceId: existingDevId, x: Math.round(pt.x - hw), y: Math.round(pt.y - hh) })
  }
}

function zoomBy(delta: number) {
  panController?.flushIfActive()
  graph?.zoom(delta)
}

function fitView() {
  if (!graph) return
  panController?.flushIfActive()
  flushPendingGraphBuild()
  const viewBox = canvasContentViewBox()
  if (viewBox) graph.zoomToRect(viewBox, { padding: 56, maxScale: 1.2 })
}

function editSingleFromBundle(lnk: ProjectLink) {
  bundleDialogVisible.value = false
  emit('edit-link', lnk)
}

async function deleteSingleFromBundle(lnk: ProjectLink) {
  if (!store.currentProject) return
  try {
    await api.deleteLink(store.currentProject.id, lnk.id)
    await store.reloadProjectAll()
    activeBundleLinks.value = activeBundleLinks.value.filter((x) => x.id !== lnk.id)
    if (activeBundleLinks.value.length === 0) bundleDialogVisible.value = false
    message.success('已删除该条物理连线')
  } catch (e: any) {
    message.error(e.message)
  }
}

function addMoreLinksBetweenPair() {
  if (!activeBundlePair.value) return
  const pair = activeBundlePair.value
  bundleDialogVisible.value = false
  queuedDstDeviceId.value = pair.b
  void openPortPickerForNode(pair.a, 'src')
}

// X6's default content bbox covers cell geometry, not external labels/chips.
// Keep its edge/frame/annotation bounds and extend only visible device nodes.
function canvasContentViewBox() {
  if (!graph) return undefined
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity
  for (const cell of graph.getCells()) {
    if (!cell.isVisible() || cell.id === VIEW_HISTORY_ID || cell.getData()?.isTransferGhost || cell.getData()?.deviceId) continue
    const view = graph.findViewByCell(cell)
    const box = view ? graph.graphToLocal(view.getBBox()) : cell.getBBox()
    if (![box.x, box.y, box.width, box.height].every(Number.isFinite)) continue
    minX = Math.min(minX, box.x); minY = Math.min(minY, box.y)
    maxX = Math.max(maxX, box.x + box.width); maxY = Math.max(maxY, box.y + box.height)
  }
  const devById = new Map(store.devices.map((dev) => [dev.id, dev]))
  for (const node of graph.getNodes()) {
    const dev = devById.get(node.getData()?.deviceId)
    if (!dev || !node.isVisible() || node.getData()?.isTransferGhost) continue
    const pos = node.getPosition()
    const size = node.getSize()
    const bounds = computeNodeTotalBounds(dev, prefs, size.height)
    minX = Math.min(minX, pos.x - bounds.sidePad)
    minY = Math.min(minY, pos.y)
    maxX = Math.max(maxX, pos.x + size.width + bounds.sidePad)
    maxY = Math.max(maxY, pos.y + size.height + bounds.bottomExtra)
  }
  if (!Number.isFinite(minX)) return undefined
  return { x: minX - 16, y: minY - 16, width: maxX - minX + 32, height: maxY - minY + 32 }
}

// X6 stores pan/zoom on viewport, while its exporter clears only stage.
// Our viewBox is in model coordinates, so normalize the export clone only.
function normalizeCanvasExportSVG(svg: SVGSVGElement) {
  svg.querySelector('.x6-graph-svg-viewport')?.removeAttribute('transform')
}

async function exportSVGString(): Promise<string> {
  await viewEffectTail
  return new Promise((resolve) => {
    if (!graph || (canvasDevicesCount.value === 0 && visibleAnnotations.value.length === 0)) {
      resolve('')
      return
    }
    panController?.flushIfActive()
    flushPendingGraphBuild()
    clearTransferPreview()
    finishSmartRouteDrag()
    refreshSmartRoutes()
    if (dirtyLabelFields) updateDeviceLabelFieldsInPlace(true)
    hoveredConnectDeviceId.value = null
    hoveredDeviceId.value = null
    clearHoveredEdgeState(false)
    refreshNodeHighlights()
    setAllPortMagnetsOpacity(0)
    let settled = false
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true
        resolve('')
      }
    }, 4000)
    try {
      const baseViewBox = canvasContentViewBox()
      const legendPlan: LinkLegendExportPlan | null = baseViewBox
        ? planLinkLegendExport(baseViewBox, linkLegendItems.value, legendPaletteForTheme(themeColors.value))
        : null
      const beforeSerialize = (svg: SVGSVGElement) => {
        normalizeCanvasExportSVG(svg)
        injectLinkLegendIntoSVG(svg, legendPlan)
      }
      graph.toSVG(
        (svgStr: string) => {
          if (!settled) {
            settled = true
            clearTimeout(timer)
            resolve(svgStr || '')
          }
        },
        { preserveDimensions: true, copyStyles: false, viewBox: legendPlan?.viewBox ?? baseViewBox, beforeSerialize }
      )
    } catch {
      if (!settled) {
        settled = true
        clearTimeout(timer)
        resolve('')
      }
    }
  })
}

async function exportPNGDataURL(scale = 2): Promise<string> {
  await viewEffectTail
  return new Promise((resolve) => {
    if (!graph || (canvasDevicesCount.value === 0 && visibleAnnotations.value.length === 0)) {
      resolve('')
      return
    }
    panController?.flushIfActive()
    flushPendingGraphBuild()
    clearTransferPreview()
    finishSmartRouteDrag()
    refreshSmartRoutes()
    if (dirtyLabelFields) updateDeviceLabelFieldsInPlace(true)
    hoveredConnectDeviceId.value = null
    hoveredDeviceId.value = null
    clearHoveredEdgeState(false)
    refreshNodeHighlights()
    setAllPortMagnetsOpacity(0)
    let settled = false
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true
        resolve('')
      }
    }, 5000)
    try {
      const baseViewBox = canvasContentViewBox()
      const legendPlan: LinkLegendExportPlan | null = baseViewBox
        ? planLinkLegendExport(baseViewBox, linkLegendItems.value, legendPaletteForTheme(themeColors.value))
        : null
      const beforeSerialize = (svg: SVGSVGElement) => {
        normalizeCanvasExportSVG(svg)
        injectLinkLegendIntoSVG(svg, legendPlan)
      }
      graph.toPNG(
        (dataUri: string) => {
          if (!settled) {
            settled = true
            clearTimeout(timer)
            resolve(dataUri || '')
          }
        },
        {
          padding: 64,
          viewBox: legendPlan?.viewBox ?? baseViewBox,
          beforeSerialize,
          backgroundColor: themeColors.value.isDark ? themeColors.value.bg : '#ffffff',
          ratio: String(scale),
          quality: 1,
          copyStyles: false
        }
      )
    } catch {
      if (!settled) {
        settled = true
        clearTimeout(timer)
        resolve('')
      }
    }
  })
}

function prepareOffscreenCapture(width = 1440, height = 900) {
  if (!graph) return
  flushPendingGraphBuild()
  if (dirtyGraphSync) {
    dirtyGraphSync = false
    syncGraphFromStore({ immediate: true })
  }
  if (width > 0 && height > 0) {
    graph.resize(width, height)
  }
  fitView()
}

defineExpose({
  fitView,
  focusDevice,
  exportSVGString,
  exportPNGDataURL,
  flushPositionsNow,
  flushPendingSaves,
  prepareOffscreenCapture
})

function truncateText(s: string, maxLen: number): string {
  if (!s) return ''
  return s.length > maxLen ? s.slice(0, maxLen - 1) + '…' : s
}

// Include project ownership even when two projects have identical cells and preferences.
// Fingerprint of everything a full syncGraphFromStore() rebuild depends on, EXCEPT device /
// annotation canvas coordinates. If it is unchanged, a store mutation only moved existing
// nodes and we can patch positions in place - no clearCells() rebuild that would destroy
// every cell and invalidate the X6 History (undo/redo) stack.
function computeCanvasSyncFingerprint(includeView = true): string {
  const projectSig = JSON.stringify(store.currentProject?.id || '')
  const devSig = store.devices
    .map(
      (d) =>
        `${d.id}@${d.on_canvas ? 1 : 0}|${d.hostname}|${d.model}|${d.category}|${d.form_factor}|${d.status}|${d.region}|${d.room}|${d.cabinet}|${d.u_start ?? ''}|${d.u_height}|${d.u_range_text}|${d.mgmt_ip}|${d.role}|${d.tier}|${d.total_ports}|${d.used_ports}|${d.u_conflict ? 1 : 0}|${d.canvas_color}|${JSON.stringify(d.tags || [])}`
    )
    .join(';')
  const linkSig = store.links
    .map(
      (l) =>
        `${l.id}|${l.src_device_id}|${l.dst_device_id}|${l.src_port_name}|${l.dst_port_name}|${l.src_port_rate}|${l.link_usage}|${l.link_group}|${l.space_type}|${l.fiber_type}|${JSON.stringify(l.tags || [])}`
    )
    .join(';')
  const annSig = store.annotations
    .map(
      (a) =>
        `${a.id}|${a.kind}|${a.title}|${a.content}|${a.width}|${a.height}|${a.bg_color}|${a.border_color}|${a.text_color}|${a.linked_device_id}|${a.link_label}|${a.z_index}`
    )
    .join(';')
  const structure = `${projectSig}##${devSig}##${linkSig}##${annSig}`
  if (!includeView) return structure
  const prefsSig = JSON.stringify([
    prefs.nodeStyle,
    prefs.labelFields,
    prefs.canvasTheme,
    prefs.customBgColor,
    prefs.gridMode,
    prefs.showRoomFrames,
    prefs.showDomainFrames,
    prefs.frameGroupMode,
    prefs.edgeRouting,
    prefs.collapsedFrameKeys,
    store.aggregateLinksMode,
    store.projectSettings.link_color_rules ?? null,
    store.fiberTypes.map((ft) => [ft.name, ft.fiber_mode, ft.fiber_cores])
  ])
  return `${structure}##${prefsSig}##${JSON.stringify(prefs.filter)}`
}

// Position-only diff sync: re-position existing nodes from the store without destroying any
// cell, so undo/redo history stays valid across external position updates.
function syncGraphPositionsOnly() {
  if (!graph) return
  isSyncingGraph = true
  try {
    const devById = new Map(store.devices.map((d) => [d.id, d]))
    const annById = new Map(store.annotations.map((a) => [a.id, a]))
    let dirty = false
    const applyPositions = () => {
      for (const node of graph!.getNodes()) {
        const data = node.getData()
        if (data?.deviceId) {
          const dev = devById.get(data.deviceId)
          if (dev?.on_canvas) {
            const rx = dev.canvas_x
            const ry = dev.canvas_y
            const cur = node.getPosition()
            if (cur.x !== rx || cur.y !== ry) {
              node.position(rx, ry)
              updateParallelEdgesForNode(node)
              dirty = true
            }
          }
        } else if (data?.annotationId) {
          const ann = annById.get(data.annotationId)
          if (ann) {
            const rx = Math.round(ann.x)
            const ry = Math.round(ann.y)
            const cur = node.getPosition()
            if (Math.round(cur.x) !== rx || Math.round(cur.y) !== ry) {
              node.position(rx, ry)
              dirty = true
            }
          }
        }
      }
      if (dirty) {
        renderFrameOverlays()
      }
    }
    if (typeof graph.batchUpdate === 'function') {
      graph.batchUpdate('sync-positions-only', applyPositions)
    } else {
      applyPositions()
    }
    if (dirty) {
      refreshNodeHighlights()
      notifyViewportObservers(false)
      graphLayoutTick.value++
    }
  } finally {
    isSyncingGraph = false
  }
}

watch(
  [() => store.projectEpoch, () => store.loadingProject],
  () => {
    annModalVisible.value = false
    editingAnnotation.value = null
    layoutModalVisible.value = false
    closeContextMenu()
  },
  { flush: 'sync' }
)

function syncGraphIfNeeded() {
  if (!graph) return
  finishSpacingPreview(false)
  if (cancelPendingStage1) return
  const fingerprint = computeCanvasSyncFingerprint()
  // In-place preference watchers can update the full fingerprint before a queued structural sync.
  const preserveHistory = computeCanvasSyncFingerprint(false) === lastCanvasStructureFingerprint
  if (fingerprint === lastCanvasSyncFingerprint && preserveHistory) syncGraphPositionsOnly()
  else {
    // View preferences can race a position write-back; only physical structure invalidates history.
    if (preserveHistory) commitDirtyMovedNodes(true)
    syncGraphFromStore({ preserveHistory })
  }
}

let canvasProjectWatchSequence = 0
watch(
  () => store.currentProject?.id,
  async (pid, oldPid) => {
    finishSpacingPreview(false)
    arrangePopoverVisible.value = false
    const seq = ++canvasProjectWatchSequence
    cancelPendingGraphBuild()
    // Change ownership before any await: graph and preference watchers may run this same tick.
    canvasProjectId = pid || ''
    prefsProjectId = canvasProjectId
    ++layoutOperationSequence
    savingLayout.value = false
    switchingLayoutId.value = ''
    layoutModalVisible.value = false
    batchTagModalVisible.value = false
    batchTagTarget = null
    batchTagsSaving.value = false
    tagManagerVisible.value = false
    layoutBaseline.value = ''
    layoutBaselineId.value = ''
    restoredProjectId = ''
    dirtyMovedDeviceIds.clear()
    dirtyMovedAnnotationIds.clear()
    activeFrameDrag = null
    if (oldPid && oldPid !== pid && interactionMode.value !== 'preview') {
      interactionMode.value = 'preview'
      spacePanActive.value = false
      applyGraphInteractionState()
    }
    applySavedCanvasPrefs(canvasProjectId, pid ? pendingPrefsSave.get(pid) ?? store.savedCanvasPrefs : null)
    if (oldPid && oldPid !== pid) void flushPendingSaves(false, oldPid).catch(() => {})
    // During setup, initGraph() owns the first build after these preferences are applied.
    // Do not resume after mount and rebuild the exact graph it just created.
    if (!graph) return
    await nextTick()
    if (seq === canvasProjectWatchSequence && graph) {
      if (props.active) syncGraphIfNeeded()
      else dirtyGraphSync = true
    }
  },
  { immediate: true }
)

watch(
  () => store.savedCanvasPrefs,
  async (saved) => {
    const pid = store.currentProject?.id
    const projectSeq = canvasProjectWatchSequence
    if (!pid || pid !== canvasProjectId || pid !== prefsProjectId || pendingPrefsSave.has(pid)) return
    // A snapshot can replace the object without changing any effective preference.
    // A no-op must not suppress a simultaneous structural devices/annotations update.
    if (!applySavedCanvasPrefs(pid, saved)) return
    await nextTick()
    if (projectSeq === canvasProjectWatchSequence && pid === store.currentProject?.id && pid === canvasProjectId && graph) {
      if (props.active) syncGraphIfNeeded()
      else dirtyGraphSync = true
    }
  },
  { deep: true, flush: 'sync' }
)

watch(
  () => props.active,
  async (isActive, wasActive) => {
    if (wasActive && !isActive) {
      panController?.flushIfActive()
      finishSpacingPreview(false)
      arrangePopoverVisible.value = false
      if (cancelPendingStage1 || cancelPendingStage2) {
        cancelPendingGraphBuild()
        dirtyGraphSync = true
      }
      void flushPendingSaves().catch(() => {})
      closeContextMenu()
      setSpacePanActive(false)
      hoveredConnectDeviceId.value = null
      if (interactionMode.value === 'box_select' || interactionMode.value === 'connect' || portPicker.visible || pendingSrc.value) {
        cancelConnectFlow(true)
      }
      return
    }
    if (!wasActive && isActive) {
      await nextTick()
      syncGraphSize()
      if (dirtyGraphSync) {
        dirtyGraphSync = false
        syncGraphIfNeeded()
      }
      if (dirtyLabelFields) updateDeviceLabelFieldsInPlace()
      refreshNodeHighlights()
    }
  }
)

watch(
  () => [
    store.devices,
    store.links,
    store.annotations,
    store.aggregateLinksMode,
    prefs.nodeStyle,
    prefs.filter,
    store.projectSettings.link_color_rules,
    store.fiberTypes
  ],
  () => {
    if (suppressDeviceSyncCount > 0) return
    if (!props.active) {
      dirtyGraphSync = true
      return
    }
    syncGraphIfNeeded()
  },
  { deep: true }
)

watch(
  () => [prefs.labelFields, store.projectSettings.tag_colors],
  () => {
    if (suppressDeviceSyncCount > 0) return
    updateDeviceLabelFieldsInPlace()
  },
  { deep: true }
)

watch(
  () => [prefs.canvasTheme, prefs.customBgColor],
  () => {
    if (suppressDeviceSyncCount > 0) return
    updateCanvasThemeInPlace()
  }
)

watch(
  () => prefs.gridMode,
  () => {
    if (suppressDeviceSyncCount > 0 || !graph) return
    if (!props.active) {
      dirtyGraphSync = true
      return
    }
    applyGraphThemeAndGrid()
    lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
  }
)

watch(
  () => [prefs.showRoomFrames, prefs.showDomainFrames, prefs.frameGroupMode],
  () => {
    if (suppressDeviceSyncCount > 0 || !graph) return
    if (!props.active) {
      dirtyGraphSync = true
      return
    }
    isSyncingGraph = true
    try {
      if (typeof graph.batchUpdate === 'function') {
        graph.batchUpdate('update-frames', () => renderFrameOverlays())
      } else {
        renderFrameOverlays()
      }
      lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
    } finally {
      isSyncingGraph = false
    }
  }
)

watch(
  canvasContextKey,
  () => {
    layoutTransferVisible.value = false
    clearTransferPreview()
    cancelElkLayout()
    finishSmartRouteDrag()
    hoveredDeviceId.value = null
    clearHoveredEdgeState(false)
  },
  { flush: 'sync' }
)
watch(layoutTransferVisible, (visible) => { if (!visible) clearTransferPreview() }, { flush: 'sync' })
watch(
  () => [prefs.edgeRouting, prefs.collapsedFrameKeys],
  () => {
    if (!graph || suppressDeviceSyncCount > 0) return
    if (!props.active) { dirtyGraphSync = true; return }
    edgeRouteCache.clear()
    lastAppliedRouteKey = ''
    refreshVisualProjection()
    refreshSmartRoutes()
    graphLayoutTick.value++
    lastCanvasSyncFingerprint = computeCanvasSyncFingerprint()
  },
  { deep: true }
)

watch(
  () => [store.currentProject?.id, store.projectEpoch, store.loadingProject, store.activeCanvasLayoutId,
    store.selectedDeviceIds, prefs.filter, prefs.nodeStyle, prefs.labelFields, prefs.frameGroupMode],
  () => finishSpacingPreview(false),
  { deep: true, flush: 'sync' }
)

watch(
  () => [store.selectedDeviceId, store.selectedDeviceIds, prefs.neighborHighlight, prefs.portLabelMode],
  () => {
    refreshNodeHighlights()
  },
  { deep: true }
)

watch(
  () => [store.currentProject?.id, store.activeCanvasLayoutId, store.loadingProject, initialGraphPending.value],
  async () => {
    const pid = canvasProjectId
    const id = store.activeCanvasLayoutId
    if (!id || store.loadingProject || initialGraphPending.value || !graph || switchingLayoutId.value) return
    await nextTick()
    if (canvasProjectId === pid && store.activeCanvasLayoutId === id && layoutBaselineId.value !== id) setCanvasViewBaseline()
  },
  { immediate: true, flush: 'post' }
)

function onBeforeUnload() {
  finishSpacingPreview(false)
  void flushPendingSaves(true).catch(() => {})
}

function onPageHide() {
  finishSpacingPreview(false)
  void flushPendingSaves(true).catch(() => {})
}

onMounted(() => {
  store.registerCanvasPersistence({
    flush: async (pid) => { await viewEffectTail; await flushPendingSaves(false, pid) },
    mergeDevices: mergeQueuedDevices,
    mergeAnnotations: mergeQueuedAnnotations
  })
  initGraph()
  window.addEventListener('keydown', onGlobalKeyDown)
  window.addEventListener('keyup', onGlobalKeyUp)
  window.addEventListener('blur', onWindowBlur)
  window.addEventListener('mousemove', onGlobalMouseMove, { passive: true })
  window.addEventListener('resize', invalidateWrapperRect, { passive: true })
  window.addEventListener('scroll', invalidateWrapperRect, { passive: true, capture: true })
  document.addEventListener('mouseout', onDocumentMouseOut)
  window.addEventListener('beforeunload', onBeforeUnload)
  window.addEventListener('pagehide', onPageHide)
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onBeforeUnmount(() => {
  abortPortPickerRequest()
  if (hoverMoveFrame !== null) cancelAnimationFrame(hoverMoveFrame)
  hoverMoveFrame = null
  cachedWrapperRect = null
  viewHistoryGeneration++
  queuedViewHistory.length = 0
  resetViewChipPress()
  finishSpacingPreview(false)
  clearTransferPreview()
  cancelElkLayout()
  elkController?.dispose()
  cancelSmartRoutes()
  cancelPendingGraphBuild()
  const pid = store.currentProject?.id
  void flushPendingSaves(false, pid).catch(() => {})
  store.registerCanvasPersistence(null)
  cleanupMiniMapListeners?.()
  window.removeEventListener('keydown', onGlobalKeyDown)
  window.removeEventListener('keyup', onGlobalKeyUp)
  window.removeEventListener('blur', onWindowBlur)
  window.removeEventListener('mousemove', onGlobalMouseMove)
  window.removeEventListener('resize', invalidateWrapperRect)
  window.removeEventListener('scroll', invalidateWrapperRect, true)
  document.removeEventListener('mouseout', onDocumentMouseOut)
  window.removeEventListener('beforeunload', onBeforeUnload)
  window.removeEventListener('pagehide', onPageHide)
  document.removeEventListener('visibilitychange', onVisibilityChange)
  if (viewportTickFrame !== null) {
    cancelAnimationFrame(viewportTickFrame)
    viewportTickFrame = null
  }
  if (miniMapSyncFrame !== null) {
    cancelAnimationFrame(miniMapSyncFrame)
    miniMapSyncFrame = null
  }
  if (dirtyMoveCommitTimer) clearTimeout(dirtyMoveCommitTimer)
  if (posDebounceTimer) clearTimeout(posDebounceTimer)
  if (prefsRemoteSaveTimer) clearTimeout(prefsRemoteSaveTimer)
  if (saveStatusTimer) clearTimeout(saveStatusTimer)
  resizeObserver?.disconnect()
  panController?.dispose()
  panController = null
  cssGridController?.dispose()
  cssGridController = null
  clearHoveredEdgeState(false)
  graph?.dispose()
  graph = null
})
</script>

<style scoped>
.canvas-view-bar-row {
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: flex-start;
  pointer-events: none;
}
.canvas-view-bar {
  flex: 0 1 auto;
  width: fit-content;
  min-width: 0;
  max-width: 100%;
  min-height: 36px;
  box-sizing: border-box;
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 5px 10px;
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  background: rgba(255, 255, 255, .96);
  box-shadow: 0 4px 14px rgba(15, 23, 42, .08);
  font-size: 12px;
  color: #334155;
  pointer-events: auto;
}
.canvas-view-bar > * { flex-shrink: 0; }
.canvas-view-chip { display: inline-flex; align-items: center; gap: 4px; height: 24px; box-sizing: border-box; max-width: 100%; overflow: hidden; text-overflow: ellipsis; border: 1px solid transparent; border-radius: 6px; padding: 0 9px; font: inherit; font-size: 12px; line-height: 1; color: #475569; background: transparent; cursor: pointer; white-space: nowrap; user-select: none; -webkit-user-select: none; touch-action: pan-y; transition: color .14s ease, background-color .14s ease, border-color .14s ease; }
.canvas-view-chip span { margin-left: 0; font-size: 11px; opacity: .7; }
.canvas-view-chip:hover:not(:disabled) { color: #2563eb; background: #eff6ff; }
.canvas-view-chip.active { color: #1d4ed8; background: #dbeafe; border-color: #93c5fd; }
.canvas-view-chip:disabled { opacity: .55; cursor: wait; }
.canvas-view-chip-placeholder { flex: 0 0 auto; display: inline-flex; align-items: center; box-sizing: border-box; min-width: 24px; border: 1px dashed #93c5fd; border-radius: 6px; background: rgba(219, 234, 254, .5); pointer-events: none; }
.canvas-view-bar.reordering { cursor: grabbing; }
.canvas-view-bar.reordering .canvas-view-chip:hover:not(:disabled):not(.active) { color: #475569; background: transparent; }
.canvas-view-chip-ghost { position: fixed; left: 0; top: 0; z-index: 4000; display: inline-flex; align-items: center; gap: 4px; box-sizing: border-box; padding: 0 9px; border: 1px solid #93c5fd; border-radius: 6px; background: #fff; color: #1d4ed8; font-size: 12px; line-height: 1; white-space: nowrap; pointer-events: none; box-shadow: 0 12px 28px rgba(37, 99, 235, .22), 0 4px 10px rgba(15, 23, 42, .14); will-change: transform; transform-origin: center; }
.canvas-view-chip-ghost span { font-size: 11px; opacity: .7; }
.canvas-view-chip-ghost.active { border-color: #60a5fa; background: #dbeafe; color: #1d4ed8; }
.canvas-view-chip-ghost.dark { border-color: #3b82f6; background: #1e293b; color: #e2e8f0; box-shadow: 0 12px 28px rgba(0, 0, 0, .5), 0 4px 10px rgba(0, 0, 0, .3); }
.canvas-view-chip-ghost.dark.active { background: #1e3a5f; color: #bfdbfe; }
.canvas-view-chip:focus-visible { outline: 2px solid #2563eb; outline-offset: 1px; }
.canvas-view-toggle-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 3px 7px;
  font: inherit;
  font-size: 11px;
  color: #475569;
  background: #f8fafc;
  cursor: pointer;
  white-space: nowrap;
}
.canvas-view-toggle-btn:hover { color: #2563eb; border-color: #93c5fd; background: #eff6ff; }
.canvas-view-toggle-btn:focus-visible { outline: 2px solid #2563eb; outline-offset: 1px; }
.canvas-view-dirty { color: #b45309; font-size: 11px; white-space: nowrap; }
.dark-stage .canvas-view-bar { color: #e2e8f0; background: rgba(15, 23, 42, .94); border-color: #334155; }
.dark-stage .canvas-view-chip { color: #cbd5e1; }
.dark-stage .canvas-view-chip:hover:not(:disabled), .dark-stage .canvas-view-chip.active { color: #bfdbfe; background: #1e3a5f; border-color: #3b82f6; }
.dark-stage .canvas-view-chip-placeholder { border-color: #3b82f6; background: rgba(30, 58, 95, .45); }
.dark-stage .canvas-view-toggle-btn { color: #cbd5e1; background: #1e293b; border-color: #475569; }
.dark-stage .canvas-view-toggle-btn:hover { color: #bfdbfe; background: #1e3a5f; border-color: #3b82f6; }
.dark-stage .canvas-view-dirty { color: #fbbf24; }
.canvas-filter-panel { display: flex; flex-direction: column; gap: 8px; max-height: min(640px, 75vh); overflow-y: auto; padding: 2px; }
.canvas-filter-desc { font-size: 11.5px; line-height: 1.45; color: var(--lt-text-muted, #64748b); }
.canvas-filter-actions, .canvas-filter-tag-header { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.canvas-filter-label-group { display: inline-flex; align-items: center; gap: 6px; }
.canvas-filter-label { font-size: 12px; font-weight: 600; color: var(--lt-text, #0f172a); }
.canvas-filter-mode-chip { display: inline-flex; align-items: center; height: 18px; padding: 0 6px; border-radius: 999px; background: var(--lt-primary-soft, #eff6ff); border: 1px solid #bfdbfe; color: #1d4ed8; font-size: 10.5px; font-weight: 600; line-height: 1; }
.canvas-filter-hint { font-size: 11px; font-weight: 400; color: var(--lt-text-muted, #64748b); }
.canvas-filter-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px; }
.canvas-filter-grid-wide { grid-column: 1 / -1; }
.canvas-filter-meta { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-top: 6px; border-top: 1px dashed var(--lt-border, #e2e8f0); font-size: 11px; color: var(--lt-text-muted, #64748b); }
.pop-num-input { width: 58px; height: 24px; padding: 0 6px; border: 1px solid #cbd5e1; border-radius: 5px; background: #ffffff; color: #0f172a; font-size: 12px; text-align: right; outline: none; transition: border-color 0.15s ease, box-shadow 0.15s ease; }
.pop-num-input:hover { border-color: #94a3b8; }
.pop-num-input:focus { border-color: #2563eb; box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.2); }
.canvas-wrapper {
  flex: 1;
  min-width: 0;
  min-height: 0;
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.canvas-wrapper.preview-mode :deep(.x6-graph),
.canvas-wrapper.preview-mode :deep(.x6-graph.x6-graph-pannable),
.canvas-wrapper.preview-mode :deep(.x6-graph-svg) {
  cursor: grab !important;
}
.canvas-wrapper.preview-mode :deep(.x6-graph.x6-graph-panning),
.canvas-wrapper.preview-mode :deep(.x6-graph.x6-graph-panning .x6-graph-svg) {
  cursor: grabbing !important;
}
.canvas-wrapper.preview-mode :deep(.x6-node:not([data-cell-id^="ann_node_"]):not([data-cell-id^="room_frame_"]):not([data-cell-id^="domain_frame_"])) {
  cursor: pointer !important;
}
.canvas-wrapper.preview-mode :deep(.x6-widget-selection-box) {
  pointer-events: none;
  display: none;
}
.canvas-wrapper.connect-cursor :deep(.x6-graph),
.canvas-wrapper.connect-cursor :deep(.x6-graph.x6-graph-pannable),
.canvas-wrapper.connect-cursor :deep(.x6-graph-svg) {
  cursor: crosshair !important;
}
.canvas-wrapper.connect-cursor :deep(.x6-node:not([data-cell-id^="ann_node_"]):not([data-cell-id^="room_frame_"]):not([data-cell-id^="domain_frame_"])) {
  cursor: pointer;
}
.canvas-wrapper.box-select-cursor :deep(.x6-graph),
.canvas-wrapper.box-select-cursor :deep(.x6-graph-svg) {
  cursor: crosshair !important;
}
.canvas-wrapper.select-frame-drag :deep(.x6-graph),
.canvas-wrapper.select-frame-drag :deep(.x6-graph.x6-graph-pannable),
.canvas-wrapper.select-frame-drag :deep(.x6-graph.x6-graph-panning),
.canvas-wrapper.select-frame-drag :deep(.x6-graph-svg) {
  cursor: default !important;
}
.canvas-wrapper.select-frame-drag :deep(.x6-node:not([data-cell-id^="domain_frame_"])),
.canvas-wrapper.select-frame-drag :deep(.x6-node[data-cell-id^="room_frame_"].node-moving),
.canvas-wrapper.select-frame-drag :deep(.x6-node[data-cell-id^="room_frame_"].node-moving *),
.canvas-wrapper.select-frame-drag :deep(.x6-widget-selection-box) {
  cursor: move !important;
}
.canvas-wrapper.select-frame-drag :deep(.x6-port-body) {
  cursor: crosshair !important;
}
.canvas-wrapper.space-pan-active :deep(.x6-graph),
.canvas-wrapper.space-pan-active :deep(.x6-graph-svg),
.canvas-wrapper.space-pan-active :deep(.x6-node),
.canvas-wrapper.space-pan-active :deep(.x6-node *) {
  cursor: grab !important;
}
.canvas-wrapper.space-pan-active :deep(.x6-graph.x6-graph-panning),
.canvas-wrapper.space-pan-active :deep(.x6-graph.x6-graph-panning .x6-graph-svg),
.canvas-wrapper.space-pan-active :deep(.x6-graph.x6-graph-panning .x6-node),
.canvas-wrapper.space-pan-active :deep(.x6-graph.x6-graph-panning .x6-node *) {
  cursor: grabbing !important;
}
.canvas-wrapper.space-pan-active :deep(.x6-widget-selection-box) {
  pointer-events: none;
}
.x6-stage {
  flex: 1;
  min-width: 0;
  min-height: 0;
  width: 100%;
  height: 100%;
}
.canvas-controls {
  position: absolute;
  inset: 12px;
  z-index: 12;
  display: flex;
  flex-direction: column;
  gap: 12px;
  pointer-events: none;
  will-change: transform;
}
.canvas-controls.has-multi-selection {
  /* Leave room for the 40px batch bar and a 12px gap on short canvases. */
  bottom: 68px;
}
.canvas-hud-top {
  flex: 0 0 auto;
  min-width: 0;
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  flex-wrap: wrap;
  pointer-events: none;
  gap: 8px;
}
/* The left toolbar and view bar form their own column, so the taller right HUD
   (search pill + link legend) can never stretch the first row or push them apart. */
.canvas-hud-left {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
  flex: 1 1 0;
  min-width: min(320px, 100%);
  max-width: 100%;
  pointer-events: none;
}
.hud-pill {
  flex: 0 1 auto;
  width: fit-content;
  min-width: 0;
  max-width: 100%;
  min-height: 36px;
  box-sizing: border-box;
  background: rgba(255, 255, 255, .96);
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 5px 10px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  pointer-events: auto;
  box-shadow: 0 4px 14px rgba(15, 23, 42, .08);
  font-size: 12px;
  color: #334155;
}
.hud-sep {
  width: 1px;
  height: 16px;
  background: #e2e8f0;
}
.hud-search-select {
  width: 160px;
}
.pop-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pop-title-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
}
.pop-preset-btns {
  display: flex;
  gap: 4px;
}
.mini-chip {
  border: 1px solid #cbd5e1;
  background: #f8fafc;
  color: #334155;
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
  cursor: pointer;
}
.mini-chip:hover {
  border-color: #3b82f6;
  color: #1d4ed8;
}
.pop-check-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px 8px;
}
.pop-divider {
  height: 1px;
  background: #e2e8f0;
  margin: 2px 0;
}
.pop-toggle-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pop-toggle-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12px;
  color: #334155;
}
.theme-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px;
}
.theme-card-btn {
  display: flex;
  align-items: center;
  gap: 6px;
  border: 1.5px solid #cbd5e1;
  background: #ffffff;
  border-radius: 6px;
  padding: 5px 8px;
  font-size: 11.5px;
  cursor: pointer;
}
.theme-card-btn.active {
  border-color: #2563eb;
  background: #eff6ff;
  font-weight: 600;
}
.theme-swatch {
  width: 14px;
  height: 14px;
  border-radius: 4px;
  border: 1px solid;
}
.custom-bg-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: #475569;
}
.color-picker-native {
  width: 28px;
  height: 22px;
  border: none;
  padding: 0;
  background: transparent;
  cursor: pointer;
}
.hex-lbl {
  font-family: var(--lt-font);
  font-size: 11px;
}
.canvas-hud-right {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 8px;
  min-width: 0;
  max-width: 100%;
  margin-left: auto;
  flex: 0 0 auto;
  pointer-events: none;
}
.canvas-hud-right > .hud-pill {
  pointer-events: auto;
}
.link-legend-card {
  pointer-events: none;
  min-width: 140px;
  max-width: min(280px, 100%);
  border: 1px solid;
  border-radius: 10px;
  padding: 8px 12px;
  box-shadow: 0 4px 14px rgba(15, 23, 42, .08);
  font-size: 12px;
  line-height: 1.4;
}
.link-legend-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-weight: 700;
  margin-bottom: 4px;
}
.link-legend-head .n-button {
  pointer-events: auto;
}
.link-legend-items {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 320px;
  overflow: auto;
  /* Keep wheel/touch scrolling usable even though the card and canvas are pass-through. */
  pointer-events: auto;
}
.link-legend-item {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.link-legend-item > span {
  overflow-wrap: anywhere;
}
.link-legend-sample {
  display: inline-block;
  width: 16px;
  height: 3px;
  border-radius: 999px;
  flex: 0 0 16px;
}
.multi-select-bar {
  position: absolute;
  bottom: 12px;
  max-width: calc(100% - 24px);
  overflow-x: auto;
  white-space: nowrap;
  left: 50%;
  transform: translateX(-50%);
  z-index: 16;
  will-change: transform;
  background: rgba(255, 255, 255, 0.96);
  border: 1px solid #93c5fd;
  box-shadow: 0 6px 20px rgba(37, 99, 235, 0.14);
  border-radius: 10px;
  padding: 5px 10px;
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}
.multi-select-bar > * { flex-shrink: 0; }
.ms-count {
  color: #1e3a8a;
}
.batch-color-grid {
  display: grid;
  grid-template-columns: repeat(5, 1fr);
  gap: 6px;
}
.batch-color-btn {
  width: 22px;
  height: 22px;
  border-radius: 50%;
  border: 1.5px solid #cbd5e1;
  cursor: pointer;
}
.canvas-interaction-controls {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  flex: 1;
  min-height: 0;
}
.canvas-interaction-status {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 0;
}
.canvas-tool-strip {
  flex-shrink: 0;
  min-height: 0;
  max-height: 100%;
  overflow-y: auto;
  overscroll-behavior: contain;
  pointer-events: auto;
  background: rgba(255, 255, 255, 0.96);
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  box-shadow: 0 3px 10px rgba(15, 23, 42, 0.08);
}
.strip-sep {
  flex-shrink: 0;
  height: 1px;
  background: #e2e8f0;
  margin: 2px 4px;
}
.tool-btn {
  flex-shrink: 0;
  width: 44px;
  height: 44px;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 6px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  cursor: pointer;
  color: #334155;
  font-size: 10.5px;
  transition: all 0.15s;
}
.tool-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.tool-btn:disabled:hover {
  background: transparent;
  color: #334155;
}
.tool-btn:hover:not(:disabled) {
  background: #f1f5f9;
  color: #1d4ed8;
}
.tool-btn.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 700;
}
.tool-btn.active.temp-hand {
  background: #fef3c7;
  border-color: #f59e0b;
  color: #b45309;
}
.box-select-hint {
  position: absolute;
  bottom: 16px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 14;
  pointer-events: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 5px 12px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.84);
  color: #f8fafc;
  font-size: 11.5px;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.22);
  white-space: nowrap;
}
.box-select-hint.panning {
  background: rgba(180, 83, 9, 0.92);
  color: #fffbeb;
}
.box-select-hint kbd {
  display: inline-block;
  padding: 0 5px;
  margin: 0 2px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.16);
  border: 1px solid rgba(255, 255, 255, 0.28);
  font-family: var(--lt-font);
  font-size: 10.5px;
  font-weight: 700;
}
.canvas-minimap {
  position: absolute;
  right: 14px;
  bottom: 14px;
  width: 184px;
  height: 116px;
  background: rgba(255, 255, 255, 0.95);
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  box-shadow: 0 4px 14px rgba(15, 23, 42, 0.12);
  z-index: 9;
  cursor: crosshair;
  overflow: hidden;
  contain: strict;
  will-change: transform;
}
.minimap-svg {
  width: 100%;
  height: 100%;
  display: block;
}
.minimap-vp-box {
  position: absolute;
  left: 0;
  top: 0;
  box-sizing: border-box;
  background: rgba(37, 99, 235, 0.14);
  border: 1.25px solid #2563eb;
  pointer-events: none;
  will-change: transform;
  transform-origin: 0 0;
}
.minimap-badge {
  position: absolute;
  top: 3px;
  left: 6px;
  font-size: 9.5px;
  color: #64748b;
  pointer-events: none;
}
.connect-mode-banner {
  min-width: 0;
  max-width: 100%;
  overflow-wrap: anywhere;
  pointer-events: auto;
  background: rgba(15, 23, 42, 0.9);
  color: #f8fafc;
  padding: 6px 14px;
  border-radius: 999px;
  font-size: 12px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.25);
}
.connect-mode-banner :deep(.n-button) {
  flex-shrink: 0;
}
.connect-mode-banner code {
  color: #38bdf8;
  font-family: var(--lt-font);
}
.hover-link-detail-card {
  width: fit-content;
  max-width: 100%;
  min-width: 0;
  pointer-events: none;
  background: rgba(15, 23, 42, 0.92);
  backdrop-filter: blur(10px);
  border: 1px solid rgba(148, 163, 184, 0.3);
  border-top: 2px solid #38bdf8;
  border-radius: 10px;
  box-shadow: 0 12px 32px rgba(15, 23, 42, 0.28), 0 0 0 1px rgba(56, 189, 248, 0.12);
  overflow: hidden;
  color: #e2e8f0;
}
.hover-link-card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 6px 12px;
  background: rgba(30, 41, 59, 0.85);
  border-bottom: 1px solid rgba(148, 163, 184, 0.2);
  font-size: 12px;
}
.hover-link-card-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-weight: 700;
  color: #f8fafc;
}
.hover-link-count {
  font-size: 11px;
  font-weight: 600;
  color: #e0f2fe;
  background: rgba(56, 189, 248, 0.22);
  border: 1px solid rgba(56, 189, 248, 0.35);
  padding: 1px 6px;
  border-radius: 999px;
}
.hover-link-card-hint {
  font-size: 11px;
  color: #94a3b8;
  white-space: nowrap;
}
.hover-link-table-wrap {
  max-height: 220px;
  overflow: auto;
}
.hover-link-table {
  border-collapse: collapse;
  width: max-content;
  min-width: 100%;
  font-size: 12px;
}
.hover-link-table th,
.hover-link-table td {
  padding: 5px 10px;
  border-bottom: 1px solid rgba(148, 163, 184, 0.12);
  border-right: 1px solid rgba(148, 163, 184, 0.1);
  white-space: nowrap;
  text-align: left;
  color: #e2e8f0;
}
.hover-link-table th:last-child,
.hover-link-table td:last-child {
  border-right: none;
}
.hover-link-table tbody tr:last-child td {
  border-bottom: none;
}
.hover-link-table th {
  font-weight: 600;
  font-size: 11.5px;
  color: #94a3b8;
  background: rgba(15, 23, 42, 0.55);
  border-bottom: 1px solid rgba(148, 163, 184, 0.18);
  border-right: 1px solid rgba(148, 163, 184, 0.12);
}
.hover-link-table code {
  font-family: var(--lt-font);
  font-size: 11.5px;
  color: #38bdf8;
  background: rgba(56, 189, 248, 0.12);
  padding: 1px 5px;
  border-radius: 4px;
}
.hover-link-table .hl-strong {
  font-weight: 600;
  color: #ffffff;
}
.hover-link-table .hl-module,
.hover-link-table .hl-fiber,
.hover-link-table .hl-remark {
  max-width: 240px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.hover-link-table .hl-center {
  text-align: center;
}
.hl-usage-chip {
  display: inline-block;
  padding: 1px 6px;
  border-radius: 4px;
  font-size: 11px;
  background: rgba(148, 163, 184, 0.18);
  color: #f1f5f9;
}
.dark-stage .hover-link-detail-card {
  background: rgba(2, 6, 23, 0.94);
  border-color: rgba(56, 189, 248, 0.55);
  border-top-color: #38bdf8;
  color: #e2e8f0;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.65), 0 0 0 1px rgba(56, 189, 248, 0.28);
}
.dark-stage .hover-link-card-head {
  background: rgba(15, 23, 42, 0.92);
  border-bottom-color: rgba(56, 189, 248, 0.22);
}
.dark-stage .hover-link-card-title {
  color: #f8fafc;
}
.dark-stage .hover-link-count {
  color: #e0f2fe;
  background: rgba(56, 189, 248, 0.24);
  border-color: rgba(56, 189, 248, 0.42);
}
.dark-stage .hover-link-card-hint {
  color: #94a3b8;
}
.dark-stage .hover-link-table th {
  color: #94a3b8;
  background: rgba(15, 23, 42, 0.72);
  border-color: rgba(51, 65, 85, 0.75);
}
.dark-stage .hover-link-table td {
  border-color: rgba(30, 41, 59, 0.85);
  color: #e2e8f0;
}
.dark-stage .hover-link-table .hl-strong {
  color: #ffffff;
}
.dark-stage .hover-link-table code {
  color: #38bdf8;
  background: rgba(56, 189, 248, 0.14);
}
.dark-stage .hl-usage-chip {
  background: rgba(148, 163, 184, 0.2);
  color: #f1f5f9;
}
.connect-preview-overlay {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 11;
}
.connect-hover-hint {
  position: absolute;
  transform: translate(-50%, -100%);
  z-index: 18;
  pointer-events: none;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.92);
  border: 1px solid rgba(59, 130, 246, 0.55);
  color: #f8fafc;
  font-size: 11.5px;
  white-space: nowrap;
  box-shadow: 0 6px 18px rgba(15, 23, 42, 0.28);
}
.connect-hover-hint.below {
  transform: translate(-50%, 0);
}
.connect-hover-hint .chh-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #3b82f6;
  flex-shrink: 0;
}
.connect-hover-hint .chh-host {
  font-weight: 700;
}
.connect-hover-hint .chh-meta {
  color: #cbd5e1;
  font-family: var(--lt-font);
}
.connect-hover-hint .chh-action {
  color: #93c5fd;
  font-weight: 600;
}
.connect-hover-hint.target {
  border-color: rgba(16, 185, 129, 0.72);
}
.connect-hover-hint.target .chh-dot {
  background: #10b981;
}
.connect-hover-hint.target .chh-action {
  color: #6ee7b7;
}
.connect-hover-hint.src {
  border-color: rgba(245, 158, 11, 0.72);
}
.connect-hover-hint.src .chh-dot {
  background: #f59e0b;
}
.connect-hover-hint.src .chh-action {
  color: #fcd34d;
}
.connect-hover-hint.full {
  border-color: rgba(239, 68, 68, 0.72);
}
.connect-hover-hint.full .chh-dot {
  background: #ef4444;
}
.connect-hover-hint.full .chh-action {
  color: #fca5a5;
}
.canvas-port-picker {
  position: absolute;
  z-index: 30;
  width: 222px;
  background: #263238;
  color: #f1f5f9;
  border-radius: 6px;
  border: 1px solid #37474f;
  box-shadow: 0 10px 26px rgba(15, 23, 42, 0.42);
  overflow: hidden;
  user-select: none;
}
.pp-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 7px 10px;
  background: #1e272c;
  border-bottom: 1px solid #37474f;
  font-size: 12px;
  font-weight: 700;
}
.pp-title {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pp-close {
  border: none;
  background: transparent;
  color: #94a3b8;
  cursor: pointer;
  font-size: 12px;
  padding: 0 2px;
}
.pp-close:hover {
  color: #ffffff;
}
.pp-search {
  padding: 5px 8px;
  background: #1e272c;
  border-bottom: 1px solid #37474f;
}
.pp-search-input {
  width: 100%;
  box-sizing: border-box;
  background: #2e3b42;
  border: 1px solid #455a64;
  border-radius: 4px;
  color: #f8fafc;
  font-size: 11.5px;
  padding: 3px 7px;
  outline: none;
}
.pp-search-input:focus {
  border-color: #38bdf8;
}
.pp-loading,
.pp-empty {
  padding: 16px 10px;
  text-align: center;
  font-size: 12px;
  color: #94a3b8;
}
.pp-list {
  max-height: 256px;
  overflow-y: auto;
  padding: 4px 0;
}
.pp-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 10px;
  font-size: 12px;
  cursor: pointer;
}
.pp-item:hover:not(.disabled) {
  background: #37474f;
  color: #ffffff;
}
.pp-item.disabled {
  color: #64748b;
  cursor: not-allowed;
}
.pp-port-left {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--lt-font);
}
.pp-occ {
  font-size: 10.5px;
  color: #f87171;
}
.pp-rate {
  font-size: 10.5px;
  color: #38bdf8;
  font-family: var(--lt-font);
}
.canvas-ctx-menu {
  position: absolute;
  z-index: 40;
  min-width: 185px;
  background: #ffffff;
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.16);
  padding: 5px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ctx-header {
  padding: 5px 8px;
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
  border-bottom: 1px solid #f1f5f9;
  margin-bottom: 2px;
}
.ctx-item {
  border: none;
  background: transparent;
  text-align: left;
  padding: 6px 8px;
  border-radius: 5px;
  font-size: 12px;
  color: #334155;
  cursor: pointer;
}
.ctx-item:hover {
  background: #eff6ff;
  color: #1d4ed8;
}
.ctx-item.danger {
  color: #dc2626;
}
.ctx-item.danger:hover {
  background: #fef2f2;
}
.ctx-sep {
  height: 1px;
  background: #e2e8f0;
  margin: 3px 2px;
}
.ctx-sub-label {
  padding: 3px 8px 0;
  font-size: 11px;
  color: #64748b;
}
.ctx-color-strip {
  display: flex;
  gap: 5px;
  padding: 4px 8px;
}
.ctx-color-dot {
  width: 16px;
  height: 16px;
  border-radius: 50%;
  border: 1px solid #cbd5e1;
  cursor: pointer;
}
.canvas-empty-hint {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  pointer-events: none;
  color: #64748b;
  text-align: center;
  padding: 24px;
}
.canvas-empty-hint h3 {
  margin: 0 0 8px;
  color: #334155;
  font-size: 16px;
}
.canvas-empty-hint p {
  margin: 3px 0;
  font-size: 13px;
}
.canvas-empty-hint p.sub {
  font-size: 12px;
  color: #94a3b8;
}
/* ===== Preview-mode link detail modal: content-adaptive width & refined table ===== */
:global(.bundle-detail-modal--preview.n-card) {
  position: relative;
  border: 1px solid #dbe4ef;
  border-radius: 16px !important;
  background: #ffffff;
  box-shadow: 0 28px 68px rgba(15, 23, 42, 0.24), 0 6px 18px rgba(15, 23, 42, 0.08) !important;
  overflow: hidden !important;
}
.lp-top-accent {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  height: 3px;
  background: linear-gradient(90deg, #2563eb 0%, #0ea5e9 52%, #34d399 100%);
  z-index: 2;
  pointer-events: none;
}
:global(.n-modal.n-card.bundle-detail-modal--preview > .n-card-header) {
  align-items: center;
  padding: 15px 16px 13px 18px !important;
  border-bottom: 1px solid #e6edf6 !important;
  background:
    radial-gradient(120% 150% at 0% 0%, rgba(56, 189, 248, 0.14), transparent 56%),
    linear-gradient(135deg, #f8fbff 0%, #ffffff 70%) !important;
}
:global(.n-modal.n-card.bundle-detail-modal--preview > .n-card-header .n-card-header__main) {
  min-width: 0;
  font-weight: 400;
}
:global(.n-modal.n-card.bundle-detail-modal--preview > .n-card-header .n-card-header__close) {
  flex-shrink: 0;
  margin-left: 12px;
  color: #64748b;
  border-radius: 8px;
}
:global(.n-modal.n-card.bundle-detail-modal--preview > .n-card-header .n-card-header__close:hover) {
  color: #0f172a;
  background-color: rgba(148, 163, 184, 0.16);
}
:global(.n-modal.n-card.bundle-detail-modal--preview > .n-card-content) {
  padding: 14px 16px 16px !important;
  overflow: hidden auto !important;
}
.lp-header {
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.lp-header-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  flex-shrink: 0;
  border-radius: 10px;
  color: #ffffff;
  background: linear-gradient(135deg, #2563eb 0%, #0ea5e9 100%);
  box-shadow: 0 5px 12px rgba(37, 99, 235, 0.28);
}
.lp-header-copy {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.lp-header-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 15.5px;
  font-weight: 700;
  line-height: 1.35;
  color: #0f172a;
  white-space: nowrap;
}
.lp-readonly-badge {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 7px;
  border: 1px solid #bfdbfe;
  border-radius: 999px;
  background: #eff6ff;
  color: #1d4ed8;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.5;
  white-space: nowrap;
}
.lp-header-sub {
  font-size: 11.5px;
  line-height: 1.45;
  color: #64748b;
  white-space: nowrap;
}
.lp-header-sub strong {
  color: #2563eb;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.lp-dialog-body {
  width: 100%;
  min-width: 0;
}
.lp-table-wrap {
  position: relative;
  max-width: 100%;
  max-height: min(460px, calc(100vh - 230px));
  overflow: auto;
  border: 1px solid #e2e8f0;
  border-radius: 12px;
  background: #ffffff;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}
.lp-table-wrap::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}
.lp-table-wrap::-webkit-scrollbar-thumb {
  background: #cbd5e1;
  border: 2px solid transparent;
  background-clip: content-box;
  border-radius: 999px;
}
.lp-table-wrap::-webkit-scrollbar-thumb:hover {
  background: #94a3b8;
  background-clip: content-box;
}
.lp-table {
  width: max-content;
  min-width: 100%;
  border-collapse: separate;
  border-spacing: 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: #334155;
  font-variant-numeric: tabular-nums;
}
.lp-th,
.lp-td {
  padding: 8px 11px;
  text-align: left;
  white-space: nowrap;
  vertical-align: middle;
}
.lp-th {
  position: sticky;
  top: 0;
  z-index: 1;
  padding-top: 9px;
  padding-bottom: 9px;
  border-right: 1px solid #eef2f7;
  border-bottom: 1px solid #e2e8f0;
  background: linear-gradient(180deg, #f8fafc 0%, #f1f5f9 100%);
  color: #475569;
  font-size: 11.5px;
  font-weight: 600;
  letter-spacing: 0.02em;
}
.lp-th:last-child {
  border-right: none;
}
.lp-th-src::before,
.lp-th-dst::before {
  content: '';
  display: inline-block;
  width: 6px;
  height: 6px;
  margin-right: 6px;
  border-radius: 999px;
  vertical-align: 1px;
}
.lp-th-src::before {
  background: #3b82f6;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.14);
}
.lp-th-dst::before {
  background: #10b981;
  box-shadow: 0 0 0 2px rgba(16, 185, 129, 0.14);
}
.lp-th-center {
  text-align: center;
}
.lp-td {
  border-right: 1px solid #f1f5f9;
  border-bottom: 1px solid #f1f5f9;
  background: #ffffff;
  transition: background-color 0.12s ease;
}
.lp-td:last-child {
  border-right: none;
}
.lp-row:nth-child(even) .lp-td {
  background: #fbfdff;
}
.lp-row:hover .lp-td {
  background: #f2f8ff;
}
.lp-row:last-child .lp-td {
  border-bottom: none;
}
.lp-col-end {
  border-right-color: #e2e8f0;
}
.lp-strong {
  color: #0f172a;
  font-weight: 600;
}
.lp-ellipsis {
  display: inline-block;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: middle;
}
.lp-host {
  max-width: 280px;
}
.lp-module {
  max-width: 240px;
  color: #475569;
}
.lp-group {
  max-width: 150px;
}
.lp-fiber {
  max-width: 185px;
}
.lp-remark {
  max-width: 240px;
  color: #475569;
}
.lp-port {
  display: inline-block;
  padding: 1px 6px;
  border: 1px solid #dbeafe;
  border-radius: 5px;
  background: #eff6ff;
  color: #1d4ed8;
  font-family: var(--lt-mono);
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.5;
  white-space: nowrap;
}
.lp-usage {
  display: inline-block;
  padding: 1px 7px;
  border: 1px solid transparent;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.55;
  white-space: nowrap;
}
.lp-usage--normal {
  border-color: #bfdbfe;
  background: #eff6ff;
  color: #1d4ed8;
}
.lp-usage--peer {
  border-color: #ddd6fe;
  background: #f5f3ff;
  color: #6d28d9;
}
.lp-usage--dad {
  border-color: #fde68a;
  background: #fffbeb;
  color: #b45309;
}
.lp-usage--stack {
  border-color: #a7f3d0;
  background: #ecfdf5;
  color: #047857;
}
.lp-usage--mgmt {
  border-color: #e2e8f0;
  background: #f1f5f9;
  color: #475569;
}
.lp-td-center {
  text-align: center;
}
.lp-length {
  display: inline-block;
  min-width: 38px;
  color: #0f172a;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.lp-length--empty {
  color: #94a3b8;
  font-weight: 400;
}
.bundle-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.bundle-detail-table :deep(.n-data-table-th),
.bundle-detail-table :deep(.n-data-table-td) {
  padding: 6px 8px;
  font-size: 12px;
}
.layout-switcher-btn {
  max-width: 196px;
}
.layout-btn-lbl {
  max-width: 112px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.layout-count-pill {
  margin-left: 4px;
  padding: 0 5px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  background: rgba(37, 99, 235, 0.14);
  color: #1d4ed8;
}
.layout-pop-count {
  font-size: 11px;
  color: #64748b;
  font-weight: 500;
}
.layout-pop-hint {
  font-size: 11.5px;
  color: #64748b;
  line-height: 1.45;
}
.layout-pop-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.layout-empty {
  padding: 18px 10px;
  text-align: center;
  font-size: 12px;
  color: #94a3b8;
  background: #f8fafc;
  border: 1px dashed #cbd5e1;
  border-radius: 8px;
}
.layout-list {
  max-height: 280px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-right: 2px;
}
.layout-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  background: #ffffff;
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}
.layout-item:hover {
  border-color: #93c5fd;
  background: #f8fafc;
}
.layout-item.active {
  border-color: #3b82f6;
  background: #eff6ff;
}
.layout-item-main {
  min-width: 0;
  flex: 1;
}
.layout-item-title-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.layout-item-name {
  font-size: 12.5px;
  font-weight: 650;
  color: #0f172a;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.layout-item-desc {
  margin-top: 2px;
  font-size: 11px;
  color: #475569;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.layout-item-meta {
  margin-top: 2px;
  font-size: 10.5px;
  color: #94a3b8;
}
.layout-item-actions {
  display: flex;
  align-items: center;
  gap: 1px;
  flex-shrink: 0;
}
.save-status-chip {
  font-size: 11px;
  font-weight: 600;
  padding: 1px 7px;
  border-radius: 999px;
  white-space: nowrap;
}
.save-status-chip.saving {
  background: #fef3c7;
  color: #92400e;
}
.save-status-chip.saved {
  background: #dcfce7;
  color: #166534;
}
.layout-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.layout-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.layout-label {
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}
.canvas-building-pill {
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 14px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid #cbd5e1;
  box-shadow: 0 4px 16px rgba(15, 23, 42, 0.12);
  color: #1e293b;
  font-size: 12px;
  font-weight: 600;
  pointer-events: none;
}
.cbp-spinner {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  border: 2px solid #cbd5e1;
  border-top-color: #2563eb;
  animation: cbp-spin 0.7s linear infinite;
}
@keyframes cbp-spin {
  to {
    transform: rotate(360deg);
  }
}
</style>
