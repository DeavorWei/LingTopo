<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="全局设备中心"
    style="width: min(1240px, 94vw)"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div class="dc-toolbar">
      <n-tabs v-model:value="activeTab" type="line" class="dc-tabs">
        <n-tab name="fixed">盒式交换机 / 防火墙 / 路由器 / 服务器</n-tab>
        <n-tab name="chassis">框式交换机机框库</n-tab>
        <n-tab name="cards">框式业务板卡库 (LPU)</n-tab>
        <n-tab name="specs">标准接口类型</n-tab>
        <n-tab name="media">光模块与光纤字典</n-tab>
        <n-tab name="aliases">多厂商接口别名</n-tab>
      </n-tabs>
      <div class="dc-actions">
        <n-button size="small" secondary @click="exportDevicePack">
          导出库 (JSON)
        </n-button>
        <n-button size="small" secondary @click="packInputRef?.click()">
          导入库 (JSON)
        </n-button>
        <input ref="packInputRef" type="file" accept=".json" style="display: none" @change="onPackFileChosen" />
        <n-button v-if="activeTab === 'fixed'" type="primary" size="small" @click="openCreateDevice('fixed')">
          <template #icon><Plus :size="14" /></template>
          新增自定义设备型号
        </n-button>
        <n-button v-if="activeTab === 'chassis'" type="primary" size="small" @click="openCreateDevice('chassis')">
          <template #icon><Plus :size="14" /></template>
          新增框式交换机机框
        </n-button>
        <n-button v-if="activeTab === 'cards'" type="primary" size="small" @click="openCreateCard">
          <template #icon><Plus :size="14" /></template>
          新增框式业务板卡
        </n-button>
        <n-button v-if="activeTab === 'media'" type="primary" size="small" @click="openCreateMedia">
          <template #icon><Plus :size="14" /></template>
          {{ mediaSubTab === 'optics' ? '新增自定义光模块' : '新增自定义光纤/线缆' }}
        </n-button>
        <n-button v-if="activeTab === 'aliases'" type="primary" size="small" @click="openCreateAlias">
          <template #icon><Plus :size="14" /></template>
          新增接口别名
        </n-button>
      </div>
    </div>

    <!-- Tab 1: Fixed / Generic Devices -->
    <div v-if="activeTab === 'fixed'">
      <div class="filter-bar">
        <n-radio-group v-model:value="categoryFilter" size="small">
          <n-radio-button value="">全部</n-radio-button>
          <n-radio-button value="Switch">交换机</n-radio-button>
          <n-radio-button value="Firewall">防火墙</n-radio-button>
          <n-radio-button value="Router">路由器</n-radio-button>
          <n-radio-button value="Server">服务器</n-radio-button>
          <n-radio-button value="Storage">存储设备</n-radio-button>
          <n-radio-button value="Accessory">机柜附件</n-radio-button>
          <n-radio-button value="Other">其他</n-radio-button>
        </n-radio-group>
        <n-input
          v-model:value="keyword"
          placeholder="搜索设备型号或厂商..."
          clearable
          size="small"
          style="width: 260px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
      </div>

      <n-data-table
        :columns="fixedColumns"
        :data="filteredFixedTemplates"
        :row-key="(r: DeviceTemplate) => r.id"
        size="small"
        striped
        :bordered="true"
        :max-height="460"
      />
    </div>

    <!-- Tab 2: Modular Chassis Templates -->
    <div v-if="activeTab === 'chassis'">
      <n-data-table
        :columns="chassisColumns"
        :data="store.chassisTemplates"
        :row-key="(r: DeviceTemplate) => r.id"
        size="small"
        striped
        :bordered="true"
        :max-height="500"
      />
    </div>

    <!-- Tab 3: Modular Linecards -->
    <div v-if="activeTab === 'cards'">
      <n-data-table
        :columns="cardColumns"
        :data="store.linecards"
        :row-key="(r: LinecardTemplate) => r.id"
        size="small"
        striped
        :bordered="true"
        :max-height="500"
      />
    </div>

    <!-- Tab 4: Standard Interface Types (Drag-and-drop reorderable) -->
    <div v-if="activeTab === 'specs'" class="specs-table-wrap">
      <table class="dnd-table">
        <thead>
          <tr>
            <th style="width: 56px; text-align: center">排序</th>
            <th style="width: 56px; text-align: center">#</th>
            <th style="min-width: 240px">标准接口类型</th>
            <th style="width: 110px; text-align: center">连接器</th>
            <th style="width: 100px; text-align: center">默认速率</th>
            <th style="width: 180px">支持速率</th>
            <th style="width: 140px">默认前缀</th>
            <th style="min-width: 220px">支持部件方案</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="(sp, idx) in store.interfaceTypes"
            :key="sp.code"
            :draggable="specDragHandleIdx === idx"
            class="dnd-row"
            :class="{
              dragging: specDragIdx === idx,
              'drop-above': specOverIdx === idx && specDragIdx !== null && specDragIdx > idx,
              'drop-below': specOverIdx === idx && specDragIdx !== null && specDragIdx < idx
            }"
            @dragstart="onSpecDragStart(idx, $event)"
            @dragover.prevent="onSpecDragOver(idx)"
            @drop.prevent="onSpecDrop(idx)"
            @dragend="onSpecDragEnd"
          >
            <td style="text-align: center">
              <span
                class="drag-handle"
                title="按住上下拖拽调整排序"
                @mousedown="specDragHandleIdx = idx"
                @mouseup="specDragHandleIdx = null"
              >
                <GripVertical :size="15" />
              </span>
            </td>
            <td style="text-align: center; color: #64748b" class="tabular-nums">{{ idx + 1 }}</td>
            <td>
              <strong>{{ sp.name }}</strong>
              <div class="spec-code">{{ sp.code }}</div>
            </td>
            <td style="text-align: center">
              <n-tag size="small" :bordered="false">{{ sp.connector }}</n-tag>
            </td>
            <td style="text-align: center">
              <n-tag type="info" size="small" :bordered="false">{{ sp.default_rate }}</n-tag>
            </td>
            <td class="mono" style="font-size: 12px">{{ (sp.supported_rates || []).join(', ') }}</td>
            <td class="mono" style="font-size: 12px">{{ sp.default_prefix }}</td>
            <td>{{ (sp.allowed_parts || []).map((p) => p.label).join(' / ') }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Tab 5: Optical Module & Fiber Dictionaries (B1) -->
    <div v-if="activeTab === 'media'">
      <div class="filter-bar">
        <n-radio-group v-model:value="mediaSubTab" size="small">
          <n-radio-button value="optics">光模块特性字典 ({{ store.opticModules.length }})</n-radio-button>
          <n-radio-button value="fibers">光纤 / 线缆字典 ({{ store.fiberTypes.length }})</n-radio-button>
        </n-radio-group>
        <n-input
          v-model:value="mediaKeyword"
          placeholder="搜索型号、速率、模式或互通组..."
          clearable
          size="small"
          style="width: 260px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
      </div>

      <n-data-table
        v-if="mediaSubTab === 'optics'"
        :columns="opticColumns"
        :data="filteredOpticModules"
        :row-key="(r: OpticModuleDict) => r.model"
        size="small"
        striped
        :bordered="true"
        :max-height="460"
      />
      <n-data-table
        v-else
        :columns="fiberColumns"
        :data="filteredFiberTypes"
        :row-key="(r: FiberTypeDict) => r.name"
        size="small"
        striped
        :bordered="true"
        :max-height="460"
      />
    </div>

    <!-- Tab 6: Multi-Vendor Port Aliases (B7) -->
    <div v-if="activeTab === 'aliases'">
      <div class="filter-bar">
        <n-radio-group v-model:value="aliasVendorFilter" size="small">
          <n-radio-button value="">全部厂商</n-radio-button>
          <n-radio-button value="Huawei">Huawei</n-radio-button>
          <n-radio-button value="H3C">H3C</n-radio-button>
          <n-radio-button value="Cisco">Cisco</n-radio-button>
          <n-radio-button value="Ruijie">Ruijie</n-radio-button>
          <n-radio-button value="Custom">自定义</n-radio-button>
        </n-radio-group>
        <n-input
          v-model:value="aliasKeyword"
          placeholder="搜索接口别名前缀或规范名..."
          clearable
          size="small"
          style="width: 260px"
        >
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>
      </div>
      <n-data-table
        :columns="aliasColumns"
        :data="filteredPortAliases"
        :row-key="(r: PortAliasDict) => r.alias"
        size="small"
        striped
        :bordered="true"
        :max-height="460"
      />
    </div>

    <!-- Centered Sub-Modal: Create Custom Port Alias -->
    <n-modal v-model:show="aliasModalVisible" preset="card" title="新增多厂商接口前缀别名" style="width: min(520px, 92vw)">
      <n-form :model="aliasForm" label-placement="top" @submit.prevent="submitPortAlias">
        <n-grid :cols="2" :x-gap="14">
          <n-form-item-gi label="CLI 接口别名前缀" required>
            <n-input v-model:value="aliasForm.alias" placeholder="如 FiftyGigE 或 Eth" />
          </n-form-item-gi>
          <n-form-item-gi label="映射标准前缀" required>
            <n-input v-model:value="aliasForm.canonical" placeholder="如 50GE 或 10GE" />
          </n-form-item-gi>
          <n-form-item-gi label="所属厂商">
            <n-select
              v-model:value="aliasForm.vendor"
              :options="[
                { label: 'Custom', value: 'Custom' },
                { label: 'Huawei', value: 'Huawei' },
                { label: 'H3C', value: 'H3C' },
                { label: 'Cisco', value: 'Cisco' },
                { label: 'Ruijie', value: 'Ruijie' }
              ]"
              filterable
              tag
            />
          </n-form-item-gi>
          <n-form-item-gi label="说明">
            <n-input v-model:value="aliasForm.remark" placeholder="选填说明" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="aliasModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="submitPortAlias">保存接口别名</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Centered Sub-Modal: Create Custom Optic Module -->
    <n-modal v-model:show="opticModalVisible" preset="card" title="新增自定义光模块特性" style="width: min(640px, 92vw)">
      <n-form :model="opticForm" label-placement="top" @submit.prevent="submitOpticModule">
        <n-grid :cols="2" :x-gap="14">
          <n-form-item-gi label="模块型号" required :span="2">
            <n-input v-model:value="opticForm.model" placeholder="如 100G-QSFP28-ER4-Custom" />
          </n-form-item-gi>
          <n-form-item-gi label="速率" required>
            <n-select v-model:value="opticForm.rate" :options="['1G','2.5G','10G','25G','40G','50G','100G','200G','400G','800G'].map(v => ({label:v,value:v}))" filterable tag />
          </n-form-item-gi>
          <n-form-item-gi label="封装接口" required>
            <n-select v-model:value="opticForm.connector" :options="['eSFP','SFP+','SFP28','SFP56','DSFP','QSFP+','QSFP28','QSFP56','QSFP112','QSFP-DD','OSFP800'].map(v => ({label:v,value:v}))" filterable tag />
          </n-form-item-gi>
          <n-form-item-gi label="光纤模式" required>
            <n-select v-model:value="opticForm.fiber_mode" :options="[{label:'多模 (MM)',value:'MM'},{label:'单模 (SM)',value:'SM'},{label:'单纤双向 (BiDi)',value:'BiDi'},{label:'光电模块 (Copper)',value:'Copper'}]" />
          </n-form-item-gi>
          <n-form-item-gi label="光口类型" required>
            <n-select v-model:value="opticForm.optical_interface" :options="[{label:'LC 双芯/单芯',value:'LC'},{label:'MPO-12',value:'MPO-12'},{label:'MPO-16',value:'MPO-16'},{label:'RJ45电口',value:'RJ45'}]" />
          </n-form-item-gi>
          <n-form-item-gi label="所需纤芯数">
            <n-input-number v-model:value="opticForm.fiber_cores" :min="0" :max="32" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="标称距离">
            <n-input v-model:value="opticForm.nominal_distance" placeholder="如 10km / 300m" />
          </n-form-item-gi>
          <n-form-item-gi label="互通组 (同组可互通)" required>
            <n-input v-model:value="opticForm.interop_group" placeholder="如 100G-ER4" />
          </n-form-item-gi>
          <n-form-item-gi label="BiDi配对组 (非BiDi留空)">
            <n-input v-model:value="opticForm.pair_group" placeholder="如 10G-BIDI-1270-1330" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="opticModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="submitOpticModule">保存光模块</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Centered Sub-Modal: Create Custom Fiber Type -->
    <n-modal v-model:show="fiberModalVisible" preset="card" title="新增自定义光纤 / 线缆类型" style="width: min(560px, 92vw)">
      <n-form :model="fiberForm" label-placement="top" @submit.prevent="submitFiberType">
        <n-grid :cols="2" :x-gap="14">
          <n-form-item-gi label="光纤 / 线缆名称" required :span="2">
            <n-input v-model:value="fiberForm.name" placeholder="如 LC-LC OS2铠装单模光纤" />
          </n-form-item-gi>
          <n-form-item-gi label="模式" required>
            <n-select v-model:value="fiberForm.fiber_mode" :options="[{label:'多模 (MM)',value:'MM'},{label:'单模 (SM)',value:'SM'},{label:'网线 (Copper)',value:'Copper'},{label:'DAC',value:'DAC'},{label:'AOC',value:'AOC'},{label:'Stack',value:'Stack'}]" />
          </n-form-item-gi>
          <n-form-item-gi label="连接器类型" required>
            <n-select v-model:value="fiberForm.optical_interface" :options="[{label:'LC',value:'LC'},{label:'MPO-12',value:'MPO-12'},{label:'MPO-16',value:'MPO-16'},{label:'RJ45',value:'RJ45'},{label:'DAC',value:'DAC'},{label:'AOC',value:'AOC'},{label:'Stack',value:'Stack'}]" />
          </n-form-item-gi>
          <n-form-item-gi label="纤芯数">
            <n-input-number v-model:value="fiberForm.fiber_cores" :min="0" :max="32" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="备注">
            <n-input v-model:value="fiberForm.remark" placeholder="选填说明" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="fiberModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="submitFiberType">保存光纤类型</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Centered Sub-Modal: Create / Edit Custom Device Template -->
    <n-modal
      v-model:show="editorVisible"
      preset="card"
      :title="editingId ? '编辑自定义设备模板' : devForm.form_factor === 'chassis' ? '新增框式交换机机框模板' : '新增自定义设备型号'"
      style="width: min(1140px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="devForm" label-placement="top" @submit.prevent>
        <n-grid :cols="4" :x-gap="16">
          <n-form-item-gi label="设备/部件分类" required>
            <n-select
              v-model:value="devForm.category"
              :options="categoryOptions"
              :disabled="devForm.form_factor === 'chassis'"
              @update:value="(v: string) => { if (v === 'Accessory') devForm.port_groups = [] }"
            />
          </n-form-item-gi>
          <n-form-item-gi label="厂商名称">
            <n-select v-model:value="devForm.vendor" :options="vendorOptions" filterable tag />
          </n-form-item-gi>
          <n-form-item-gi label="机柜占用 U 高" required>
            <n-input-number v-model:value="devForm.u_height" :min="1" :max="48" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="额定功耗 (W) / 重量 (kg)">
            <div style="display: flex; gap: 6px; width: 100%">
              <n-input-number v-model:value="devForm.power_w" :min="0" :max="50000" placeholder="W" style="flex: 1" />
              <n-input-number v-model:value="devForm.weight_kg" :min="0" :max="2000" :step="0.5" placeholder="kg" style="flex: 1" />
            </div>
          </n-form-item-gi>
        </n-grid>

        <n-grid :cols="2" :x-gap="16">
          <n-form-item-gi label="设备型号名称" required>
            <n-input v-model:value="devForm.model" placeholder="如 S6730-H28X6CZ-V2" />
          </n-form-item-gi>
          <n-form-item-gi label="规格简述">
            <n-input v-model:value="devForm.display_name" placeholder="如 24×10GE SFP+ + 6×100GE QSFP28" />
          </n-form-item-gi>
        </n-grid>

        <n-form-item v-if="devForm.form_factor === 'chassis'" label="业务板槽位号" required>
          <n-input
            v-model:value="lpuSlotsInput"
            placeholder="用英文逗号分隔槽位编号，如: 1,2,3,4,5,6,7,8"
          />
        </n-form-item>

        <!-- C4 Quick Spec Text Builder -->
        <div class="spec-quick-bar">
          <n-input
            v-model:value="specTextInput"
            size="small"
            clearable
            placeholder="规格文本快建，如：48×10GE SFP+ + 6×40/100GE QSFP28 + 1×ETH + 1×Console"
            style="flex: 1"
          />
          <n-button size="small" type="info" secondary @click="parseSpecTextForDevice">
            文本解析生成端口组
          </n-button>
        </div>

        <!-- Port Groups Visual Builder -->
        <div class="pg-header">
          <span><strong>接口组配置</strong></span>
          <div class="pg-quick-btns">
            <n-button size="small" type="primary" secondary @click="addPortGroupRow('OPTIC_SFP_PLUS_10G')">
              + 添加业务接口组
            </n-button>
            <n-button size="small" secondary @click="addMgmtPort('MGMT_ETH_RJ45', 'ETH')">
              + 1个ETH管理口
            </n-button>
            <n-button size="small" secondary @click="addMgmtPort('CONSOLE_RJ45', 'Console')">
              + 1个Console口
            </n-button>
            <n-button v-if="devForm.category === 'Server'" size="small" secondary @click="resetServerPort1To9">
              重置为 port1~port9
            </n-button>
          </div>
        </div>

        <div class="pg-table-wrap">
          <table class="dnd-table">
            <thead>
              <tr>
                <th style="width: 48px; text-align: center">排序</th>
                <th style="min-width: 260px">标准接口类型</th>
                <th style="width: 120px">默认速率</th>
                <th style="width: 180px">端口命名前缀</th>
                <th style="width: 110px; text-align: center">起始编号</th>
                <th style="width: 110px; text-align: center">接口数量</th>
                <th style="width: 95px; text-align: center">无编号后缀</th>
                <th style="width: 72px; text-align: center">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(row, idx) in devForm.port_groups"
                :key="idx"
                :draggable="pgDragHandleIdx === idx"
                class="dnd-row"
                :class="{
                  dragging: pgDragIdx === idx,
                  'drop-above': pgOverIdx === idx && pgDragIdx !== null && pgDragIdx > idx,
                  'drop-below': pgOverIdx === idx && pgDragIdx !== null && pgDragIdx < idx
                }"
                @dragstart="onPgDragStart(idx, $event)"
                @dragover.prevent="onPgDragOver(idx)"
                @drop.prevent="onPgDrop(devForm.port_groups, idx)"
                @dragend="onPgDragEnd"
              >
                <td style="text-align: center">
                  <span
                    class="drag-handle"
                    title="上下拖拽调整顺序"
                    @mousedown="pgDragHandleIdx = idx"
                    @mouseup="pgDragHandleIdx = null"
                  >
                    <GripVertical :size="15" />
                  </span>
                </td>
                <td>
                  <n-select
                    v-model:value="row.interface_spec_code"
                    :options="interfaceTypeOptions"
                    size="small"
                    @update:value="onSpecChanged(row)"
                  />
                </td>
                <td>
                  <n-select
                    v-model:value="row.default_rate"
                    :options="(row.supported_rates || []).map((r) => ({ label: r, value: r }))"
                    size="small"
                  />
                </td>
                <td>
                  <n-input v-model:value="row.prefix" size="small" placeholder="如 10GE1/0/ 或 port" />
                </td>
                <td style="text-align: center">
                  <n-input-number
                    v-model:value="row.start_index"
                    :min="0"
                    :max="256"
                    :disabled="row.no_index"
                    size="small"
                    style="width: 92px"
                  />
                </td>
                <td style="text-align: center">
                  <n-input-number
                    v-model:value="row.count"
                    :min="1"
                    :max="256"
                    size="small"
                    style="width: 92px"
                    @update:value="() => { if (row.count > 1) row.no_index = false }"
                  />
                </td>
                <td style="text-align: center">
                  <n-checkbox v-model:checked="row.no_index" :disabled="row.count !== 1" />
                </td>
                <td style="text-align: center">
                  <n-button text type="error" size="small" @click="devForm.port_groups.splice(idx, 1)">移除</n-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="port-preview-box">
          <strong>展开端口预览（共 {{ previewSummary.total }} 个端口）：</strong>
          <span class="mono">{{ previewSummary.sample }}</span>
        </div>
      </n-form>

      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="editorVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="submitDeviceTemplate">保存至全局设备中心</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Centered Sub-Modal: Create Custom Linecard -->
    <n-modal
      v-model:show="cardEditorVisible"
      preset="card"
      title="新增自定义框式业务板卡"
      style="width: min(1060px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="cardForm" label-placement="top" @submit.prevent>
        <n-grid :cols="3" :x-gap="16">
          <n-form-item-gi label="板卡型号 / 名称" required>
            <n-input v-model:value="cardForm.card_model" placeholder="如 CE-L48XS-EA" />
          </n-form-item-gi>
          <n-form-item-gi label="厂商">
            <n-input v-model:value="cardForm.vendor" placeholder="Huawei / Custom" />
          </n-form-item-gi>
          <n-form-item-gi label="规格说明">
            <n-input v-model:value="cardForm.card_desc" placeholder="如 48端口10GE SFP+业务板" />
          </n-form-item-gi>
        </n-grid>

        <div class="spec-quick-bar">
          <n-input
            v-model:value="cardSpecTextInput"
            size="small"
            clearable
            placeholder="板卡规格快建，如：24×25G SFP28 + 4×100G QSFP28"
            style="flex: 1"
          />
          <n-button size="small" type="info" secondary @click="parseSpecTextForCard">
            文本解析生成端口组
          </n-button>
        </div>

        <div class="pg-header">
          <span><strong>单板接口组定义</strong></span>
          <n-button size="small" type="primary" secondary @click="addCardPortGroup">+ 添加板卡接口组</n-button>
        </div>

        <div class="pg-table-wrap">
          <table class="dnd-table">
            <thead>
              <tr>
                <th style="width: 48px; text-align: center">排序</th>
                <th style="min-width: 260px">标准接口类型</th>
                <th style="width: 120px">默认速率</th>
                <th style="width: 195px">含 {slot} 命名前缀</th>
                <th style="width: 110px; text-align: center">起始号</th>
                <th style="width: 110px; text-align: center">数量</th>
                <th style="width: 72px; text-align: center">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(row, idx) in cardForm.port_groups"
                :key="idx"
                :draggable="pgDragHandleIdx === idx"
                class="dnd-row"
                :class="{
                  dragging: pgDragIdx === idx,
                  'drop-above': pgOverIdx === idx && pgDragIdx !== null && pgDragIdx > idx,
                  'drop-below': pgOverIdx === idx && pgDragIdx !== null && pgDragIdx < idx
                }"
                @dragstart="onPgDragStart(idx, $event)"
                @dragover.prevent="onPgDragOver(idx)"
                @drop.prevent="onPgDrop(cardForm.port_groups, idx)"
                @dragend="onPgDragEnd"
              >
                <td style="text-align: center">
                  <span
                    class="drag-handle"
                    title="上下拖拽调整顺序"
                    @mousedown="pgDragHandleIdx = idx"
                    @mouseup="pgDragHandleIdx = null"
                  >
                    <GripVertical :size="15" />
                  </span>
                </td>
                <td>
                  <n-select
                    v-model:value="row.interface_spec_code"
                    :options="interfaceTypeOptions"
                    size="small"
                    @update:value="onCardSpecChanged(row)"
                  />
                </td>
                <td>
                  <n-select
                    v-model:value="row.default_rate"
                    :options="(row.supported_rates || []).map((r) => ({ label: r, value: r }))"
                    size="small"
                  />
                </td>
                <td>
                  <n-input v-model:value="row.prefix" size="small" placeholder="如 10GE{slot}/0/" />
                </td>
                <td style="text-align: center">
                  <n-input-number v-model:value="row.start_index" :min="0" :max="128" size="small" style="width: 92px" />
                </td>
                <td style="text-align: center">
                  <n-input-number v-model:value="row.count" :min="1" :max="128" size="small" style="width: 92px" />
                </td>
                <td style="text-align: center">
                  <n-button text type="error" size="small" @click="cardForm.port_groups.splice(idx, 1)">移除</n-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </n-form>

      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="cardEditorVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="submitLinecard">保存板卡模板</n-button>
        </div>
      </template>
    </n-modal>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, h } from 'vue'
import {
  NModal,
  NTabs,
  NTab,
  NButton,
  NRadioGroup,
  NRadioButton,
  NInput,
  NInputNumber,
  NSelect,
  NCheckbox,
  NDataTable,
  NTag,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  useMessage,
  useDialog,
  type DataTableColumns
} from 'naive-ui'
import { Plus, Search, GripVertical } from 'lucide-vue-next'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import { usePromptDialog } from '@/composables/usePromptDialog'
import type { DeviceTemplate, FiberTypeDict, LinecardTemplate, OpticModuleDict, PortAliasDict, PortGroupDef } from '@/types/models'

const props = defineProps<{ modelValue: boolean }>()
defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const { prompt } = usePromptDialog()

const packInputRef = ref<HTMLInputElement | null>(null)
const { catalogTab: activeTab, catalogMediaTab: mediaSubTab } = storeToRefs(useNavigationStore())
const mediaKeyword = ref('')
const aliasVendorFilter = ref('')
const aliasKeyword = ref('')
const aliasModalVisible = ref(false)
const aliasForm = reactive<Partial<PortAliasDict>>({
  alias: '',
  canonical: '10GE',
  vendor: 'Custom',
  remark: ''
})
const specTextInput = ref('')
const cardSpecTextInput = ref('')
const opticModalVisible = ref(false)
const fiberModalVisible = ref(false)
const opticForm = reactive<Partial<OpticModuleDict>>({
  model: '',
  rate: '10G',
  connector: 'SFP+',
  fiber_mode: 'SM',
  fiber_cores: 2,
  optical_interface: 'LC',
  nominal_distance: '10km',
  interop_group: '10G-LR',
  pair_group: '',
  remark: ''
})
const fiberForm = reactive<Partial<FiberTypeDict>>({
  name: '',
  fiber_mode: 'SM',
  fiber_cores: 2,
  optical_interface: 'LC',
  remark: ''
})
const categoryFilter = ref('')
const keyword = ref('')
const saving = ref(false)

const categoryOptions = [
  { label: '交换机 (Switch)', value: 'Switch' },
  { label: '防火墙 (Firewall)', value: 'Firewall' },
  { label: '路由器 (Router)', value: 'Router' },
  { label: '服务器 (Server)', value: 'Server' },
  { label: '存储设备 (Storage)', value: 'Storage' },
  { label: '机柜附件 (Accessory · 0端口无源)', value: 'Accessory' },
  { label: '其他设备 (Other)', value: 'Other' }
]

const vendorOptions = [
  { label: 'Huawei', value: 'Huawei' },
  { label: 'H3C', value: 'H3C' },
  { label: 'Ruijie', value: 'Ruijie' },
  { label: 'Generic', value: 'Generic' },
  { label: 'Custom', value: 'Custom' }
]

const interfaceTypeOptions = computed(() =>
  store.interfaceTypes.map((sp) => ({
    label: `${sp.name} [${sp.connector}]`,
    value: sp.code
  }))
)

const fixedColumns: DataTableColumns<DeviceTemplate> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 90,
    align: 'center',
    render: (row) =>
      h(
        NTag,
        { type: row.is_builtin ? 'default' : 'success', size: 'small', bordered: false },
        { default: () => (row.is_builtin ? '系统预置' : '用户自建') }
      )
  },
  { title: '分类', key: 'category', width: 95, align: 'center' },
  { title: '厂商', key: 'vendor', width: 100 },
  { title: '设备型号', key: 'model', minWidth: 220, ellipsis: { tooltip: true }, className: 'mono' },
  {
    title: '占用U高',
    key: 'u_height',
    width: 80,
    align: 'center',
    render: (row) => `${row.u_height}U`
  },
  {
    title: '功耗/重量',
    key: 'power_weight',
    width: 115,
    align: 'center',
    className: 'tabular-nums',
    render: (row) => `${Math.round(row.power_w || 0)}W / ${(row.weight_kg || 0).toFixed(1)}kg`
  },
  { title: '总端口数', key: 'total_ports', width: 85, align: 'center', className: 'tabular-nums' },
  { title: '规格简述', key: 'display_name', minWidth: 220, ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 185,
    align: 'center',
    render: (row) => {
      const btns = [
        h(
          NButton,
          { text: true, type: 'primary', size: 'small', onClick: () => handleCloneTemplate(row) },
          { default: () => '克隆改型' }
        )
      ]
      if (!row.is_builtin) {
        btns.push(
          h(
            NButton,
            { text: true, type: 'primary', size: 'small', onClick: () => openEditDevice(row) },
            { default: () => '编辑' }
          ),
          h(
            NButton,
            { text: true, type: 'error', size: 'small', onClick: () => handleDeleteTemplate(row) },
            { default: () => '删除' }
          )
        )
      }
      return h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, btns)
    }
  }
]

const chassisColumns: DataTableColumns<DeviceTemplate> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 95,
    align: 'center',
    render: (row) =>
      h(
        NTag,
        { type: row.is_builtin ? 'default' : 'success', size: 'small', bordered: false },
        { default: () => (row.is_builtin ? '系统预置' : '用户自建') }
      )
  },
  { title: '厂商', key: 'vendor', width: 105 },
  { title: '框式机框型号', key: 'model', minWidth: 220, className: 'mono' },
  {
    title: '占用U高',
    key: 'u_height',
    width: 90,
    align: 'center',
    render: (row) => `${row.u_height}U`
  },
  {
    title: '业务槽位列表',
    key: 'slots',
    minWidth: 220,
    render: (row) => `Slot: ${(row.chassis_slots?.lpu_slots || []).join(', ')}`
  },
  { title: '说明', key: 'remark', minWidth: 200, ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 185,
    align: 'center',
    render: (row) => {
      const btns = [
        h(
          NButton,
          { text: true, type: 'primary', size: 'small', onClick: () => handleCloneTemplate(row) },
          { default: () => '克隆改型' }
        )
      ]
      if (!row.is_builtin) {
        btns.push(
          h(
            NButton,
            { text: true, type: 'primary', size: 'small', onClick: () => openEditDevice(row) },
            { default: () => '编辑' }
          ),
          h(
            NButton,
            { text: true, type: 'error', size: 'small', onClick: () => handleDeleteTemplate(row) },
            { default: () => '删除' }
          )
        )
      }
      return h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, btns)
    }
  }
]

const cardColumns: DataTableColumns<LinecardTemplate> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 95,
    align: 'center',
    render: (row) =>
      h(
        NTag,
        { type: row.is_builtin ? 'default' : 'success', size: 'small', bordered: false },
        { default: () => (row.is_builtin ? '系统预置' : '用户自建') }
      )
  },
  { title: '厂商', key: 'vendor', width: 105 },
  { title: '业务板卡型号/名称', key: 'card_model', minWidth: 240, className: 'mono' },
  { title: '单板端口数', key: 'total_ports', width: 105, align: 'center', className: 'tabular-nums' },
  { title: '板卡规格描述', key: 'card_desc', minWidth: 260 },
  {
    title: '操作',
    key: 'actions',
    width: 110,
    align: 'center',
    render: (row) =>
      row.is_builtin
        ? h('span', { class: 'muted-tip' }, '系统预置')
        : h(
            NButton,
            { text: true, type: 'error', size: 'small', onClick: () => handleDeleteCard(row) },
            { default: () => '删除' }
          )
  }
]

// Drag-and-drop state for Standard Interface Types tab
const specDragHandleIdx = ref<number | null>(null)
const specDragIdx = ref<number | null>(null)
const specOverIdx = ref<number | null>(null)

function onSpecDragStart(idx: number, ev: DragEvent) {
  if (specDragHandleIdx.value !== idx) {
    ev.preventDefault()
    return
  }
  specDragIdx.value = idx
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', String(idx))
  }
}

function onSpecDragOver(idx: number) {
  if (specDragIdx.value === null) return
  specOverIdx.value = idx
}

async function onSpecDrop(targetIdx: number) {
  const fromIdx = specDragIdx.value
  onSpecDragEnd()
  if (fromIdx === null || fromIdx === targetIdx) return

  const reordered = [...store.interfaceTypes]
  const [moved] = reordered.splice(fromIdx, 1)
  reordered.splice(targetIdx, 0, moved)
  store.interfaceTypes = reordered

  try {
    const saved = await api.reorderInterfaceTypes(reordered.map((s) => s.code))
    store.interfaceTypes = saved
    message.success('标准接口类型顺序已保存')
  } catch (e: any) {
    message.error(e.message)
    await store.refreshDeviceCenter()
  }
}

function onSpecDragEnd() {
  specDragHandleIdx.value = null
  specDragIdx.value = null
  specOverIdx.value = null
}

// Drag-and-drop state for Port Groups builder tables
const pgDragHandleIdx = ref<number | null>(null)
const pgDragIdx = ref<number | null>(null)
const pgOverIdx = ref<number | null>(null)

function onPgDragStart(idx: number, ev: DragEvent) {
  if (pgDragHandleIdx.value !== idx) {
    ev.preventDefault()
    return
  }
  pgDragIdx.value = idx
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', String(idx))
  }
}

function onPgDragOver(idx: number) {
  if (pgDragIdx.value === null) return
  pgOverIdx.value = idx
}

function onPgDrop(list: PortGroupDef[], targetIdx: number) {
  const fromIdx = pgDragIdx.value
  onPgDragEnd()
  if (fromIdx === null || fromIdx === targetIdx) return
  const [moved] = list.splice(fromIdx, 1)
  list.splice(targetIdx, 0, moved)
}

function onPgDragEnd() {
  pgDragHandleIdx.value = null
  pgDragIdx.value = null
  pgOverIdx.value = null
}

const filteredFixedTemplates = computed(() => {
  return store.fixedTemplates.filter((t) => {
    if (categoryFilter.value && t.category !== categoryFilter.value) return false
    if (keyword.value.trim()) {
      const kw = keyword.value.trim().toLowerCase()
      return (
        t.model.toLowerCase().includes(kw) ||
        t.display_name.toLowerCase().includes(kw) ||
        t.vendor.toLowerCase().includes(kw)
      )
    }
    return true
  })
})

const editorVisible = ref(false)
const editingId = ref<string | null>(null)
const lpuSlotsInput = ref('1,2,3,4')
const devForm = reactive<{
  vendor: string
  category: string
  form_factor: 'fixed' | 'chassis'
  model: string
  display_name: string
  u_height: number
  power_w: number
  weight_kg: number
  remark: string
  port_groups: PortGroupDef[]
}>({
  vendor: 'Huawei',
  category: 'Switch',
  form_factor: 'fixed',
  model: '',
  display_name: '',
  u_height: 1,
  power_w: 150,
  weight_kg: 5.5,
  remark: '',
  port_groups: []
})

function makePortGroupFromSpec(specCode: string, slotPattern = false): PortGroupDef {
  const sp = store.interfaceSpecMap[specCode] || store.interfaceTypes[0]
  let prefix = sp?.default_prefix || '10GE1/0/'
  if (slotPattern) {
    prefix = prefix.replace(/1\/0\/$/, '{slot}/0/')
    if (!prefix.includes('{slot}')) prefix = `${prefix}{slot}/0/`
  }
  const isSingleFixed = specCode === 'MGMT_ETH_RJ45' || specCode === 'CONSOLE_RJ45'
  return {
    group_name: sp?.name || '业务接口组',
    interface_spec_code: sp?.code || specCode,
    connector: sp?.connector || 'SFP+',
    default_rate: sp?.default_rate || '10G',
    supported_rates: sp?.supported_rates ? [...sp.supported_rates] : ['10G'],
    prefix,
    start_index: isSingleFixed ? 0 : 1,
    count: isSingleFixed ? 1 : 24,
    no_index: isSingleFixed,
    port_role: sp?.port_role || 'service'
  }
}

function onSpecChanged(row: PortGroupDef) {
  const sp = store.interfaceSpecMap[row.interface_spec_code]
  if (!sp) return
  row.group_name = sp.name
  row.connector = sp.connector
  row.default_rate = sp.default_rate
  row.supported_rates = [...sp.supported_rates]
  row.port_role = sp.port_role
  row.prefix = sp.default_prefix
  if (sp.code === 'MGMT_ETH_RJ45' || sp.code === 'CONSOLE_RJ45') {
    row.count = 1
    row.no_index = true
  } else {
    row.no_index = false
    if (row.start_index === 0) row.start_index = 1
  }
}

function addPortGroupRow(specCode: string) {
  const defaultCode = store.interfaceTypes[0]?.code || specCode
  devForm.port_groups.push(makePortGroupFromSpec(defaultCode, false))
}

function addMgmtPort(specCode: string, prefix: string) {
  if (devForm.port_groups.some((g) => g.prefix === prefix && g.no_index)) {
    message.info(`已包含 ${prefix} 接口`)
    return
  }
  const g = makePortGroupFromSpec(specCode, false)
  g.prefix = prefix
  g.count = 1
  g.no_index = true
  devForm.port_groups.push(g)
}

function resetServerPort1To9() {
  const g = makePortGroupFromSpec('OPTIC_SFP_PLUS_10G', false)
  g.group_name = '服务器默认端口组'
  g.prefix = 'port'
  g.start_index = 1
  g.count = 9
  g.no_index = false
  devForm.port_groups = [g]
}

const previewSummary = computed(() => {
  let total = 0
  const samples: string[] = []
  for (const g of devForm.port_groups) {
    if (g.count <= 0) continue
    total += g.count
    if (g.no_index && g.count === 1) {
      samples.push(g.prefix)
    } else if (g.count === 1) {
      samples.push(`${g.prefix}${g.start_index}`)
    } else {
      samples.push(`${g.prefix}${g.start_index} ~ ${g.prefix}${g.start_index + g.count - 1}`)
    }
  }
  return {
    total,
    sample: samples.length ? samples.join(' ， ') : '暂无固定接口'
  }
})

function openCreateDevice(formFactor: 'fixed' | 'chassis') {
  editingId.value = null
  devForm.vendor = 'Huawei'
  devForm.category = 'Switch'
  devForm.form_factor = formFactor
  devForm.model = ''
  devForm.display_name = ''
  devForm.u_height = formFactor === 'chassis' ? 10 : 1
  devForm.power_w = formFactor === 'chassis' ? 1200 : 150
  devForm.weight_kg = formFactor === 'chassis' ? 45 : 5.5
  devForm.remark = ''
  lpuSlotsInput.value = '1,2,3,4'
  if (formFactor === 'fixed') {
    devForm.port_groups = [
      makePortGroupFromSpec('OPTIC_SFP_PLUS_10G', false),
      makePortGroupFromSpec('MGMT_ETH_RJ45', false),
      makePortGroupFromSpec('CONSOLE_RJ45', false)
    ]
  } else {
    devForm.port_groups = [
      makePortGroupFromSpec('MGMT_ETH_RJ45', false),
      makePortGroupFromSpec('CONSOLE_RJ45', false)
    ]
  }
  editorVisible.value = true
}

function openEditDevice(row: DeviceTemplate) {
  editingId.value = row.id
  devForm.vendor = row.vendor
  devForm.category = row.category
  devForm.form_factor = row.form_factor
  devForm.model = row.model
  devForm.display_name = row.display_name
  devForm.u_height = row.u_height
  devForm.power_w = row.power_w ?? 0
  devForm.weight_kg = row.weight_kg ?? 0
  devForm.remark = row.remark
  devForm.port_groups = JSON.parse(JSON.stringify(row.port_groups || []))
  lpuSlotsInput.value = (row.chassis_slots?.lpu_slots || ['1', '2', '3', '4']).join(',')
  editorVisible.value = true
}

async function submitDeviceTemplate() {
  if (saving.value) return
  if (!devForm.model.trim()) {
    message.warning('请输入设备型号名称')
    return
  }
  saving.value = true
  try {
    const slots = lpuSlotsInput.value
      .split(/[,，\s]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    const payload: Partial<DeviceTemplate> = {
      vendor: devForm.vendor,
      category: devForm.category,
      form_factor: devForm.form_factor,
      model: devForm.model.trim(),
      display_name: devForm.display_name.trim(),
      u_height: devForm.u_height,
      power_w: devForm.power_w ?? 0,
      weight_kg: devForm.weight_kg ?? 0,
      remark: devForm.remark,
      port_groups: devForm.port_groups,
      chassis_slots:
        devForm.form_factor === 'chassis' ? { lpu_slots: slots, mpu_slots: [] } : { lpu_slots: [], mpu_slots: [] }
    }
    if (editingId.value) {
      await api.updateTemplate(editingId.value, payload)
      message.success('自定义设备模板已更新')
    } else {
      await api.createTemplate(payload)
      message.success('已创建自定义设备型号')
    }
    await store.refreshDeviceCenter()
    editorVisible.value = false
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

async function handleCloneTemplate(row: DeviceTemplate) {
  const newModel = await prompt({
    title: '基于现有模板克隆改型',
    label: '请输入克隆后的新设备型号名称：',
    defaultValue: `${row.model}-Custom`,
    confirmText: '创建并编辑'
  })
  if (!newModel) return
  try {
    const cloned = await api.cloneTemplate(row.id, newModel)
    await store.refreshDeviceCenter()
    message.success('已克隆为自定义型号')
    openEditDevice(cloned)
  } catch (e: any) {
    message.error(e.message)
  }
}

function handleDeleteTemplate(row: DeviceTemplate) {
  dialog.warning({
    title: '删除确认',
    content: `确定删除自定义型号 [${row.model}] 吗？`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.deleteTemplate(row.id)
        await store.refreshDeviceCenter()
        message.success('已删除自定义型号')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

// Linecard creation
const cardEditorVisible = ref(false)
watch(() => props.modelValue, (open) => {
  if (open) return
  aliasModalVisible.value = false
  opticModalVisible.value = false
  fiberModalVisible.value = false
  editorVisible.value = false
  cardEditorVisible.value = false
}, { flush: 'sync' })
const cardForm = reactive<{
  vendor: string
  card_model: string
  card_desc: string
  port_groups: PortGroupDef[]
}>({
  vendor: 'Huawei',
  card_model: '',
  card_desc: '',
  port_groups: []
})

function openCreateCard() {
  cardForm.vendor = 'Huawei'
  cardForm.card_model = ''
  cardForm.card_desc = ''
  const g = makePortGroupFromSpec('OPTIC_SFP_PLUS_10G', true)
  g.count = 48
  cardForm.port_groups = [g]
  cardEditorVisible.value = true
}

function addCardPortGroup() {
  const defaultCode = store.interfaceTypes[0]?.code || 'OPTIC_SFP_PLUS_10G'
  cardForm.port_groups.push(makePortGroupFromSpec(defaultCode, true))
}

function onCardSpecChanged(row: PortGroupDef) {
  onSpecChanged(row)
  row.prefix = row.prefix.replace(/1\/0\/$/, '{slot}/0/')
  if (!row.prefix.includes('{slot}')) {
    row.prefix = `${row.prefix}{slot}/0/`
  }
}

async function submitLinecard() {
  if (saving.value) return
  if (!cardForm.card_model.trim()) {
    message.warning('请输入板卡型号名称')
    return
  }
  saving.value = true
  try {
    await api.createLinecard(cardForm)
    await store.refreshDeviceCenter()
    cardEditorVisible.value = false
    message.success('自定义业务板卡已保存')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

function handleDeleteCard(row: LinecardTemplate) {
  dialog.warning({
    title: '删除确认',
    content: `确定删除自定义板卡 [${row.card_model}] 吗？`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.deleteLinecard(row.id)
        await store.refreshDeviceCenter()
        message.success('板卡已删除')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

const filteredOpticModules = computed(() => {
  const kw = mediaKeyword.value.trim().toLowerCase()
  if (!kw) return store.opticModules
  return store.opticModules.filter(
    (m) =>
      m.model.toLowerCase().includes(kw) ||
      m.rate.toLowerCase().includes(kw) ||
      m.fiber_mode.toLowerCase().includes(kw) ||
      m.interop_group.toLowerCase().includes(kw)
  )
})

const filteredFiberTypes = computed(() => {
  const kw = mediaKeyword.value.trim().toLowerCase()
  if (!kw) return store.fiberTypes
  return store.fiberTypes.filter(
    (f) => f.name.toLowerCase().includes(kw) || f.fiber_mode.toLowerCase().includes(kw)
  )
})

const opticColumns: DataTableColumns<OpticModuleDict> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 80,
    align: 'center',
    render: (row) => h(NTag, { size: 'small', bordered: false, type: row.is_builtin ? 'default' : 'success' }, { default: () => (row.is_builtin ? '预置' : '自建') })
  },
  { title: '模块型号', key: 'model', minWidth: 220, className: 'mono' },
  { title: '速率', key: 'rate', width: 70, align: 'center' },
  { title: '封装', key: 'connector', width: 85, align: 'center' },
  { title: '模式', key: 'fiber_mode', width: 75, align: 'center' },
  { title: '光口', key: 'optical_interface', width: 85, align: 'center' },
  { title: '芯数', key: 'fiber_cores', width: 65, align: 'center' },
  { title: '标称距离', key: 'nominal_distance', width: 85, align: 'center' },
  { title: '互通组', key: 'interop_group', minWidth: 130, className: 'mono' },
  {
    title: '操作',
    key: 'actions',
    width: 75,
    align: 'center',
    render: (row) =>
      row.is_builtin
        ? h('span', { class: 'muted-tip' }, '内置')
        : h(NButton, { text: true, type: 'error', size: 'small', onClick: () => removeOpticModule(row) }, { default: () => '删除' })
  }
]

const fiberColumns: DataTableColumns<FiberTypeDict> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 80,
    align: 'center',
    render: (row) => h(NTag, { size: 'small', bordered: false, type: row.is_builtin ? 'default' : 'success' }, { default: () => (row.is_builtin ? '预置' : '自建') })
  },
  { title: '光纤/线缆名称', key: 'name', minWidth: 230 },
  { title: '模式', key: 'fiber_mode', width: 90, align: 'center' },
  { title: '接口/类别', key: 'optical_interface', width: 95, align: 'center' },
  { title: '芯数', key: 'fiber_cores', width: 70, align: 'center' },
  { title: '说明', key: 'remark', minWidth: 180, ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 75,
    align: 'center',
    render: (row) =>
      row.is_builtin
        ? h('span', { class: 'muted-tip' }, '内置')
        : h(NButton, { text: true, type: 'error', size: 'small', onClick: () => removeFiberType(row) }, { default: () => '删除' })
  }
]

function openCreateMedia() {
  if (mediaSubTab.value === 'optics') {
    opticForm.model = ''
    opticForm.rate = '10G'
    opticForm.connector = 'SFP+'
    opticForm.fiber_mode = 'SM'
    opticForm.fiber_cores = 2
    opticForm.optical_interface = 'LC'
    opticForm.nominal_distance = '10km'
    opticForm.interop_group = '10G-LR'
    opticForm.pair_group = ''
    opticForm.remark = ''
    opticModalVisible.value = true
  } else {
    fiberForm.name = ''
    fiberForm.fiber_mode = 'SM'
    fiberForm.fiber_cores = 2
    fiberForm.optical_interface = 'LC'
    fiberForm.remark = ''
    fiberModalVisible.value = true
  }
}

async function submitOpticModule() {
  if (saving.value) return
  if (!opticForm.model?.trim()) {
    message.warning('请输入光模块型号')
    return
  }
  saving.value = true
  try {
    await api.saveOpticModule(opticForm)
    await store.refreshDeviceCenter()
    opticModalVisible.value = false
    message.success('自定义光模块特性已保存')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

async function submitFiberType() {
  if (saving.value) return
  if (!fiberForm.name?.trim()) {
    message.warning('请输入光纤/线缆名称')
    return
  }
  saving.value = true
  try {
    await api.saveFiberType(fiberForm)
    await store.refreshDeviceCenter()
    fiberModalVisible.value = false
    message.success('自定义光纤/线缆类型已保存')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

function removeOpticModule(row: OpticModuleDict) {
  confirmDictionaryDelete(`确定删除光模块 [${row.model}] 吗？`, () => api.deleteOpticModule(row.model), '已删除光模块条目')
}

function removeFiberType(row: FiberTypeDict) {
  confirmDictionaryDelete(`确定删除光纤/线缆 [${row.name}] 吗？`, () => api.deleteFiberType(row.name), '已删除光纤/线缆条目')
}

const filteredPortAliases = computed(() => {
  const kw = aliasKeyword.value.trim().toLowerCase()
  const vf = aliasVendorFilter.value
  return (store.portAliases || []).filter((a) => {
    if (vf === 'Custom' && a.is_builtin) return false
    if (vf && vf !== 'Custom' && a.vendor !== vf) return false
    if (!kw) return true
    return (
      a.alias.toLowerCase().includes(kw) ||
      a.canonical.toLowerCase().includes(kw) ||
      a.vendor.toLowerCase().includes(kw)
    )
  })
})

const aliasColumns: DataTableColumns<PortAliasDict> = [
  {
    title: '来源',
    key: 'is_builtin',
    width: 80,
    align: 'center',
    render: (row) => h(NTag, { size: 'small', bordered: false, type: row.is_builtin ? 'default' : 'success' }, { default: () => (row.is_builtin ? '预置' : '自建') })
  },
  { title: '厂商', key: 'vendor', width: 95, align: 'center' },
  { title: 'CLI 别名前缀', key: 'alias', minWidth: 190, className: 'mono' },
  { title: '映射标准前缀', key: 'canonical', width: 120, align: 'center', className: 'mono' },
  { title: '说明', key: 'remark', minWidth: 180, ellipsis: { tooltip: true } },
  {
    title: '操作',
    key: 'actions',
    width: 75,
    align: 'center',
    render: (row) =>
      row.is_builtin
        ? h('span', { class: 'muted-tip' }, '内置')
        : h(NButton, { text: true, type: 'error', size: 'small', onClick: () => removePortAlias(row) }, { default: () => '删除' })
  }
]

function openCreateAlias() {
  aliasForm.alias = ''
  aliasForm.canonical = '10GE'
  aliasForm.vendor = 'Custom'
  aliasForm.remark = ''
  aliasModalVisible.value = true
}

async function submitPortAlias() {
  if (saving.value) return
  if (!aliasForm.alias?.trim() || !aliasForm.canonical?.trim()) {
    message.warning('请填写接口别名前缀和映射标准前缀')
    return
  }
  saving.value = true
  try {
    await api.savePortAlias(aliasForm)
    await store.refreshDeviceCenter()
    aliasModalVisible.value = false
    message.success('自定义接口别名已保存')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

function removePortAlias(row: PortAliasDict) {
  confirmDictionaryDelete(`确定删除接口别名 [${row.alias}] 吗？`, () => api.deletePortAlias(row.alias), '已删除接口别名')
}

function confirmDictionaryDelete(content: string, action: () => Promise<unknown>, successText: string) {
  dialog.warning({
    title: '删除确认',
    content,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      if (saving.value || !props.modelValue) return false
      saving.value = true
      try {
        await action()
        await store.refreshDeviceCenter()
        message.success(successText)
      } catch (e: any) {
        message.error(e.message)
        return false
      } finally {
        saving.value = false
      }
    }
  })
}

async function exportDevicePack() {
  try {
    await api.exportDeviceCenterPack(false)
    message.success('自定义设备库与字典已导出为 JSON')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function onPackFileChosen(ev: Event) {
  if (saving.value) return
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  saving.value = true
  try {
    const res = await api.importDeviceCenterPack(file, false)
    await store.refreshDeviceCenter()
    message.success(
      `设备库导入成功：模板 +${res.imported_templates}，板卡 +${res.imported_linecards}，模块 +${res.imported_optics}，光纤 +${res.imported_fibers}，别名 +${res.imported_aliases}（跳过 ${res.skipped_count}）`
    )
    if (res.warnings?.length) {
      message.warning(`部分条目提示：${res.warnings[0]}`)
    }
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}

async function parseSpecTextForDevice() {
  if (!specTextInput.value.trim()) {
    message.warning('请输入规格文本，如：48×10GE SFP+ + 6×40/100GE QSFP28')
    return
  }
  try {
    const res = await api.parseSpecTextToPortGroups(specTextInput.value)
    devForm.port_groups = res.port_groups
    message.success(`已解析生成 ${res.port_groups.length} 个端口组`)
    if (res.warnings?.length) {
      message.warning(res.warnings[0])
    }
  } catch (e: any) {
    message.error(e.message)
  }
}

async function parseSpecTextForCard() {
  if (!cardSpecTextInput.value.trim()) {
    message.warning('请输入板卡规格文本，如：24×25G SFP28 + 4×100G QSFP28')
    return
  }
  try {
    const res = await api.parseSpecTextToPortGroups(cardSpecTextInput.value)
    for (const g of res.port_groups) {
      if (!g.no_index) {
        g.prefix = g.prefix.replace(/1\/0\/$/, '{slot}/0/')
        if (!g.prefix.includes('{slot}')) {
          g.prefix = `{slot}/0/${g.prefix}`
        }
      }
    }
    cardForm.port_groups = res.port_groups
    message.success(`已解析生成 ${res.port_groups.length} 个板卡端口组`)
    if (res.warnings?.length) {
      message.warning(res.warnings[0])
    }
  } catch (e: any) {
    message.error(e.message)
  }
}
</script>

<style scoped>
.dc-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  border-bottom: 1px solid #e2e8f0;
  margin-bottom: 14px;
}

.dc-tabs {
  flex: 1;
}

.dc-tabs :deep(.n-tabs-nav) {
  border-bottom: none;
}

.dc-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  padding-bottom: 6px;
}

.spec-quick-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 8px;
}

.filter-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 12px;
  gap: 12px;
}

.text-muted {
  color: #94a3b8;
}

.pg-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px dashed #cbd5e1;
}

.pg-quick-btns {
  display: flex;
  gap: 8px;
}

.pg-table-wrap {
  margin-top: 10px;
  max-height: 320px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}

.specs-table-wrap {
  max-height: 500px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}

.dnd-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  background: #ffffff;
}

.dnd-table th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: #f8fafc;
  color: #475569;
  font-weight: 600;
  text-align: left;
  padding: 9px 10px;
  border-bottom: 1px solid #e2e8f0;
  border-right: 1px solid #f1f5f9;
}

.dnd-table td {
  padding: 8px 10px;
  border-bottom: 1px solid #f1f5f9;
  border-right: 1px solid #f1f5f9;
  vertical-align: middle;
}

.dnd-row:hover {
  background: #f8fafc;
}

.dnd-row.dragging {
  opacity: 0.45;
  background: #eff6ff;
}

.dnd-row.drop-above td {
  border-top: 2px solid #2563eb;
}

.dnd-row.drop-below td {
  border-bottom: 2px solid #2563eb;
}

.drag-handle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 26px;
  height: 24px;
  border-radius: 5px;
  cursor: grab;
  color: #64748b;
  user-select: none;
}

.drag-handle:hover {
  background: #e2e8f0;
  color: #0f172a;
}

.drag-handle:active {
  cursor: grabbing;
}

.spec-code {
  font-size: 11px;
  color: #64748b;
  font-family: var(--lt-mono);
}

.port-preview-box {
  margin-top: 12px;
  padding: 10px 14px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  font-size: 12.5px;
  color: #334155;
}

:deep(.muted-tip) {
  font-size: 12px;
  color: #94a3b8;
}
</style>
