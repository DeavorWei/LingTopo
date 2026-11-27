<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="全局设备中心"
    width="min(1320px, 94vw)"
    top="3vh"
    destroy-on-close
  >
    <div class="dc-toolbar">
      <el-tabs v-model="activeTab" class="dc-tabs">
        <el-tab-pane label="盒式交换机 / 防火墙 / 路由器 / 服务器" name="fixed" />
        <el-tab-pane label="框式交换机机框库" name="chassis" />
        <el-tab-pane label="框式业务板卡库 (LPU)" name="cards" />
        <el-tab-pane label="标准接口类型" name="specs" />
      </el-tabs>
      <div class="dc-actions">
        <el-button v-if="activeTab === 'fixed'" type="primary" @click="openCreateDevice('fixed')">
          + 新增自定义设备型号
        </el-button>
        <el-button v-if="activeTab === 'chassis'" type="primary" @click="openCreateDevice('chassis')">
          + 新增框式交换机机框
        </el-button>
        <el-button v-if="activeTab === 'cards'" type="primary" @click="openCreateCard">
          + 新增框式业务板卡
        </el-button>
      </div>
    </div>

    <!-- Tab 1: Fixed / Generic Devices -->
    <div v-if="activeTab === 'fixed'">
      <div class="filter-bar">
        <el-radio-group v-model="categoryFilter" size="small">
          <el-radio-button value="">全部</el-radio-button>
          <el-radio-button value="Switch">交换机</el-radio-button>
          <el-radio-button value="Firewall">防火墙</el-radio-button>
          <el-radio-button value="Router">路由器</el-radio-button>
          <el-radio-button value="Server">服务器</el-radio-button>
          <el-radio-button value="Other">其他</el-radio-button>
        </el-radio-group>
        <el-input
          v-model="keyword"
          placeholder="搜索设备型号或厂商..."
          clearable
          size="small"
          style="width: 260px"
        />
      </div>

      <el-table :data="filteredFixedTemplates" border stripe height="520">
        <el-table-column label="来源" width="90" align="center">
          <template #default="{ row }">
            <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
              {{ row.is_builtin ? '系统预置' : '用户自建' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="category" label="分类" width="95" align="center" />
        <el-table-column prop="vendor" label="厂商" width="100" />
        <el-table-column prop="model" label="设备型号" min-width="230" show-overflow-tooltip />
        <el-table-column prop="u_height" label="占用U高" width="85" align="center">
          <template #default="{ row }">{{ row.u_height }}U</template>
        </el-table-column>
        <el-table-column prop="total_ports" label="总端口数" width="90" align="center" />
        <el-table-column prop="display_name" label="规格简述" min-width="240" show-overflow-tooltip />
        <el-table-column label="操作" width="190" align="center" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="handleCloneTemplate(row)">克隆改型</el-button>
            <el-button v-if="!row.is_builtin" link type="primary" size="small" @click="openEditDevice(row)">编辑</el-button>
            <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteTemplate(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Tab 2: Modular Chassis Templates -->
    <div v-if="activeTab === 'chassis'">
      <el-table :data="store.chassisTemplates" border stripe height="550">
        <el-table-column label="来源" width="95" align="center">
          <template #default="{ row }">
            <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
              {{ row.is_builtin ? '系统预置' : '用户自建' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="vendor" label="厂商" width="105" />
        <el-table-column prop="model" label="框式机框型号" min-width="230" />
        <el-table-column label="占用U高" width="90" align="center">
          <template #default="{ row }">{{ row.u_height }}U</template>
        </el-table-column>
        <el-table-column label="业务槽位列表" min-width="220">
          <template #default="{ row }">
            Slot: {{ (row.chassis_slots?.lpu_slots || []).join(', ') }}
          </template>
        </el-table-column>
        <el-table-column prop="remark" label="说明" min-width="220" show-overflow-tooltip />
        <el-table-column label="操作" width="190" align="center">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="handleCloneTemplate(row)">克隆改型</el-button>
            <el-button v-if="!row.is_builtin" link type="primary" size="small" @click="openEditDevice(row)">编辑</el-button>
            <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteTemplate(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Tab 3: Modular Linecards -->
    <div v-if="activeTab === 'cards'">
      <el-table :data="store.linecards" border stripe height="550">
        <el-table-column label="来源" width="95" align="center">
          <template #default="{ row }">
            <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
              {{ row.is_builtin ? '系统预置' : '用户自建' }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="vendor" label="厂商" width="105" />
        <el-table-column prop="card_model" label="业务板卡型号/名称" min-width="250" />
        <el-table-column prop="total_ports" label="单板端口数" width="105" align="center" />
        <el-table-column prop="card_desc" label="板卡规格描述" min-width="280" />
        <el-table-column label="操作" width="120" align="center">
          <template #default="{ row }">
            <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteCard(row)">删除</el-button>
            <span v-else class="muted-tip">系统预置</span>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- Tab 4: Standard Interface Types (Drag-and-drop reorderable) -->
    <div v-if="activeTab === 'specs'" class="specs-table-wrap">
      <table class="dnd-table">
        <thead>
          <tr>
            <th style="width: 56px; text-align: center">排序</th>
            <th style="width: 60px; text-align: center">#</th>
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
                title="上下拖拽调整顺序"
                @mousedown="specDragHandleIdx = idx"
                @mouseup="specDragHandleIdx = null"
              >
                ⋮⋮
              </span>
            </td>
            <td style="text-align: center; color: #64748b">{{ idx + 1 }}</td>
            <td>
              <strong>{{ sp.name }}</strong>
              <div class="spec-code">{{ sp.code }}</div>
            </td>
            <td style="text-align: center">
              <el-tag size="small" effect="plain">{{ sp.connector }}</el-tag>
            </td>
            <td style="text-align: center">
              <el-tag size="small" type="primary" effect="light">{{ sp.default_rate }}</el-tag>
            </td>
            <td>{{ (sp.supported_rates || []).join(' / ') }}</td>
            <td><code>{{ sp.default_prefix }}</code></td>
            <td>{{ (sp.allowed_parts || []).map((p) => p.label).join('、') }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Sub-Dialog: Create / Edit Custom Device Template -->
    <el-dialog
      v-model="editorVisible"
      :title="editingId ? '编辑自定义设备模板' : (devForm.form_factor === 'chassis' ? '新增框式交换机机框模板' : '新增自定义设备型号')"
      width="min(1220px, 92vw)"
      top="3vh"
      append-to-body
    >
      <el-form :model="devForm" label-width="105px" size="default" @submit.prevent>
        <el-row :gutter="20">
          <el-col :span="8">
            <el-form-item label="设备分类" required>
              <el-select v-model="devForm.category" style="width: 100%" :disabled="devForm.form_factor === 'chassis'">
                <el-option label="交换机 (Switch)" value="Switch" />
                <el-option label="防火墙 (Firewall)" value="Firewall" />
                <el-option label="路由器 (Router)" value="Router" />
                <el-option label="服务器 (Server)" value="Server" />
                <el-option label="存储设备 (Storage)" value="Storage" />
                <el-option label="其他设备 (Other)" value="Other" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="厂商名称">
              <el-select v-model="devForm.vendor" filterable allow-create default-first-option style="width: 100%">
                <el-option label="Huawei" value="Huawei" />
                <el-option label="H3C" value="H3C" />
                <el-option label="Ruijie" value="Ruijie" />
                <el-option label="Generic" value="Generic" />
                <el-option label="Custom" value="Custom" />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="机柜占用U高" required>
              <el-input-number v-model="devForm.u_height" :min="1" :max="48" style="width: 100%" />
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="20">
          <el-col :span="12">
            <el-form-item label="设备型号名称" required>
              <el-input v-model="devForm.model" placeholder="如 S6730-H28X6CZ-V2" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="规格简述">
              <el-input v-model="devForm.display_name" placeholder="如 24×10GE SFP+ + 6×100GE QSFP28" />
            </el-form-item>
          </el-col>
        </el-row>

        <el-row v-if="devForm.form_factor === 'chassis'" :gutter="20">
          <el-col :span="24">
            <el-form-item label="业务板槽位号" required>
              <el-input
                v-model="lpuSlotsInput"
                placeholder="用英文逗号分隔槽位编号，如: 1,2,3,4,5,6,7,8"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <!-- Port Groups Visual Builder (Drag-and-drop reorderable) -->
        <div class="pg-header">
          <span><strong>接口组配置</strong></span>
          <div class="pg-quick-btns">
            <el-button size="small" type="primary" plain @click="addPortGroupRow('OPTIC_SFP_PLUS_10G')">
              + 添加业务接口组
            </el-button>
            <el-button size="small" @click="addMgmtPort('MGMT_ETH_RJ45', 'ETH')">+ 1个ETH管理口</el-button>
            <el-button size="small" @click="addMgmtPort('CONSOLE_RJ45', 'Console')">+ 1个Console口</el-button>
            <el-button v-if="devForm.category === 'Server'" size="small" @click="resetServerPort1To9">
              重置为 port1~port9
            </el-button>
          </div>
        </div>

        <div class="pg-table-wrap">
          <table class="dnd-table">
            <thead>
              <tr>
                <th style="width: 48px; text-align: center">排序</th>
                <th style="min-width: 270px">标准接口类型</th>
                <th style="width: 120px">默认速率</th>
                <th style="width: 185px">端口命名前缀</th>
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
                    ⋮⋮
                  </span>
                </td>
                <td>
                  <el-select v-model="row.interface_spec_code" size="small" style="width: 100%" @change="onSpecChanged(row)">
                    <el-option
                      v-for="sp in store.interfaceTypes"
                      :key="sp.code"
                      :label="`${sp.name} [${sp.connector}]`"
                      :value="sp.code"
                    />
                  </el-select>
                </td>
                <td>
                  <el-select v-model="row.default_rate" size="small" style="width: 100%">
                    <el-option v-for="r in row.supported_rates" :key="r" :label="r" :value="r" />
                  </el-select>
                </td>
                <td>
                  <el-input v-model="row.prefix" size="small" placeholder="如 10GE1/0/ 或 port" />
                </td>
                <td style="text-align: center">
                  <el-input-number
                    v-model="row.start_index"
                    :min="0"
                    :max="256"
                    :disabled="row.no_index"
                    size="small"
                    controls-position="right"
                    style="width: 90px"
                  />
                </td>
                <td style="text-align: center">
                  <el-input-number
                    v-model="row.count"
                    :min="1"
                    :max="256"
                    size="small"
                    controls-position="right"
                    style="width: 90px"
                    @change="() => { if (row.count > 1) row.no_index = false }"
                  />
                </td>
                <td style="text-align: center">
                  <el-checkbox v-model="row.no_index" :disabled="row.count !== 1" />
                </td>
                <td style="text-align: center">
                  <el-button link type="danger" size="small" @click="devForm.port_groups.splice(idx, 1)">移除</el-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div class="port-preview-box">
          <strong>展开端口预览（共 {{ previewSummary.total }} 个端口）：</strong>
          <span>{{ previewSummary.sample }}</span>
        </div>
      </el-form>

      <template #footer>
        <el-button @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitDeviceTemplate">保存至全局设备中心</el-button>
      </template>
    </el-dialog>

    <!-- Sub-Dialog: Create Custom Linecard -->
    <el-dialog
      v-model="cardEditorVisible"
      title="新增自定义框式业务板卡"
      width="min(1120px, 90vw)"
      top="4vh"
      append-to-body
    >
      <el-form :model="cardForm" label-width="110px" @submit.prevent>
        <el-row :gutter="20">
          <el-col :span="10">
            <el-form-item label="板卡型号/名称" required>
              <el-input v-model="cardForm.card_model" placeholder="如 CE-L48XS-EA" />
            </el-form-item>
          </el-col>
          <el-col :span="6">
            <el-form-item label="厂商">
              <el-input v-model="cardForm.vendor" placeholder="Huawei / Custom" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item label="规格说明">
              <el-input v-model="cardForm.card_desc" placeholder="如 48端口10GE SFP+业务板" />
            </el-form-item>
          </el-col>
        </el-row>

        <div class="pg-header">
          <span><strong>单板接口组定义</strong></span>
          <el-button size="small" type="primary" plain @click="addCardPortGroup">+ 添加板卡接口组</el-button>
        </div>

        <div class="pg-table-wrap">
          <table class="dnd-table">
            <thead>
              <tr>
                <th style="width: 48px; text-align: center">排序</th>
                <th style="min-width: 270px">标准接口类型</th>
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
                    ⋮⋮
                  </span>
                </td>
                <td>
                  <el-select v-model="row.interface_spec_code" size="small" style="width: 100%" @change="onCardSpecChanged(row)">
                    <el-option
                      v-for="sp in store.interfaceTypes"
                      :key="sp.code"
                      :label="`${sp.name} [${sp.connector}]`"
                      :value="sp.code"
                    />
                  </el-select>
                </td>
                <td>
                  <el-select v-model="row.default_rate" size="small" style="width: 100%">
                    <el-option v-for="r in row.supported_rates" :key="r" :label="r" :value="r" />
                  </el-select>
                </td>
                <td>
                  <el-input v-model="row.prefix" size="small" placeholder="如 10GE{slot}/0/" />
                </td>
                <td style="text-align: center">
                  <el-input-number v-model="row.start_index" :min="0" :max="128" size="small" controls-position="right" style="width: 90px" />
                </td>
                <td style="text-align: center">
                  <el-input-number v-model="row.count" :min="1" :max="128" size="small" controls-position="right" style="width: 90px" />
                </td>
                <td style="text-align: center">
                  <el-button link type="danger" size="small" @click="cardForm.port_groups.splice(idx, 1)">移除</el-button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </el-form>
      <template #footer>
        <el-button @click="cardEditorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitLinecard">保存板卡模板</el-button>
      </template>
    </el-dialog>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { DeviceTemplate, LinecardTemplate, PortGroupDef } from '@/types/models'

defineProps<{ modelValue: boolean }>()
defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const activeTab = ref<'fixed' | 'chassis' | 'cards' | 'specs'>('fixed')
const categoryFilter = ref('')
const keyword = ref('')
const saving = ref(false)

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
    ElMessage.success('标准接口类型顺序已保存')
  } catch (e: any) {
    ElMessage.error(e.message)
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
  remark: string
  port_groups: PortGroupDef[]
}>({
  vendor: 'Huawei',
  category: 'Switch',
  form_factor: 'fixed',
  model: '',
  display_name: '',
  u_height: 1,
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
    ElMessage.info(`已包含 ${prefix} 接口`)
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
  devForm.remark = row.remark
  devForm.port_groups = JSON.parse(JSON.stringify(row.port_groups || []))
  lpuSlotsInput.value = (row.chassis_slots?.lpu_slots || ['1', '2', '3', '4']).join(',')
  editorVisible.value = true
}

async function submitDeviceTemplate() {
  if (!devForm.model.trim()) {
    ElMessage.warning('请输入设备型号名称')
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
      remark: devForm.remark,
      port_groups: devForm.port_groups,
      chassis_slots: devForm.form_factor === 'chassis' ? { lpu_slots: slots, mpu_slots: [] } : { lpu_slots: [], mpu_slots: [] }
    }
    if (editingId.value) {
      await api.updateTemplate(editingId.value, payload)
      ElMessage.success('自定义设备模板已更新')
    } else {
      await api.createTemplate(payload)
      ElMessage.success('已创建自定义设备型号')
    }
    await store.refreshDeviceCenter()
    editorVisible.value = false
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

async function handleCloneTemplate(row: DeviceTemplate) {
  try {
    const { value } = await ElMessageBox.prompt('请输入克隆后的新设备型号名称：', '基于现有模板克隆改型', {
      inputValue: `${row.model}-Custom`,
      confirmButtonText: '创建并编辑',
      cancelButtonText: '取消'
    })
    const cloned = await api.cloneTemplate(row.id, value)
    await store.refreshDeviceCenter()
    ElMessage.success('已克隆为自定义型号')
    openEditDevice(cloned)
  } catch {
    // cancelled
  }
}

async function handleDeleteTemplate(row: DeviceTemplate) {
  try {
    await ElMessageBox.confirm(
      `确定删除自定义型号 [${row.model}] 吗？`,
      '删除确认',
      { type: 'warning' }
    )
    await api.deleteTemplate(row.id)
    await store.refreshDeviceCenter()
    ElMessage.success('已删除自定义型号')
  } catch {
    // cancelled
  }
}

// Linecard creation
const cardEditorVisible = ref(false)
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
  if (!cardForm.card_model.trim()) {
    ElMessage.warning('请输入板卡型号名称')
    return
  }
  saving.value = true
  try {
    await api.createLinecard(cardForm)
    await store.refreshDeviceCenter()
    cardEditorVisible.value = false
    ElMessage.success('自定义业务板卡已保存')
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}

async function handleDeleteCard(row: LinecardTemplate) {
  try {
    await ElMessageBox.confirm(`确定删除自定义板卡 [${row.card_model}] 吗？`, '删除确认', { type: 'warning' })
    await api.deleteLinecard(row.id)
    await store.refreshDeviceCenter()
    ElMessage.success('板卡已删除')
  } catch {
    // cancelled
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
  margin-bottom: 12px;
}
.dc-tabs {
  flex: 1;
}
.dc-tabs :deep(.el-tabs__header) {
  margin-bottom: 0;
}
.dc-tabs :deep(.el-tabs__nav-wrap::after) {
  display: none;
}
.dc-actions {
  padding-bottom: 6px;
}
.filter-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 10px;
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
  max-height: 330px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
}
.specs-table-wrap {
  max-height: 550px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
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
  color: #334155;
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
  border-radius: 4px;
  cursor: grab;
  color: #64748b;
  font-weight: 700;
  letter-spacing: 1px;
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
  font-family: Consolas, monospace;
}
.port-preview-box {
  margin-top: 12px;
  padding: 10px 14px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  font-size: 12.5px;
  color: #334155;
}
.muted-tip {
  font-size: 12px;
  color: #94a3b8;
}
</style>
