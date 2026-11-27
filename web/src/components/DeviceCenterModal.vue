<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="全局设备中心 (所有项目共享复用)"
    width="1060px"
    top="4vh"
    destroy-on-close
  >
    <div class="dc-banner">
      <div>
        <strong>轻量高适配模型（参考华为 S6730 接口规范）：</strong>
        在此创建的自定义设备型号与业务板卡自动保存在全局数据库 <code>lingTopoData/db/global.db</code> 中，所有新建与既有项目均可直接调用。
      </div>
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

    <el-tabs v-model="activeTab" class="dc-tabs">
      <!-- Tab 1: Fixed / Generic Devices -->
      <el-tab-pane label="盒式交换机 / 防火墙 / 路由器 / 服务器" name="fixed">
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
            style="width: 240px"
          />
        </div>

        <el-table :data="filteredFixedTemplates" border stripe height="440">
          <el-table-column label="来源" width="88" align="center">
            <template #default="{ row }">
              <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
                {{ row.is_builtin ? '系统预置' : '用户自建' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="category" label="分类" width="90" align="center" />
          <el-table-column prop="vendor" label="厂商" width="95" />
          <el-table-column prop="model" label="设备型号" min-width="210" show-overflow-tooltip />
          <el-table-column prop="u_height" label="占用U高" width="80" align="center">
            <template #default="{ row }">{{ row.u_height }}U</template>
          </el-table-column>
          <el-table-column prop="total_ports" label="总端口数" width="88" align="center" />
          <el-table-column prop="display_name" label="接口组合说明" min-width="220" show-overflow-tooltip />
          <el-table-column label="操作" width="190" align="center" fixed="right">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click="handleCloneTemplate(row)">克隆改型</el-button>
              <el-button v-if="!row.is_builtin" link type="primary" size="small" @click="openEditDevice(row)">编辑</el-button>
              <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteTemplate(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- Tab 2: Modular Chassis Templates -->
      <el-tab-pane label="框式交换机机框库" name="chassis">
        <el-table :data="store.chassisTemplates" border stripe height="460">
          <el-table-column label="来源" width="90" align="center">
            <template #default="{ row }">
              <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
                {{ row.is_builtin ? '系统预置' : '用户自建' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="vendor" label="厂商" width="100" />
          <el-table-column prop="model" label="框式机框型号" min-width="220" />
          <el-table-column label="占用U高" width="85" align="center">
            <template #default="{ row }">{{ row.u_height }}U</template>
          </el-table-column>
          <el-table-column label="业务槽位列表 (LPU Slots)" min-width="220">
            <template #default="{ row }">
              Slot: {{ (row.chassis_slots?.lpu_slots || []).join(', ') }}
            </template>
          </el-table-column>
          <el-table-column prop="remark" label="说明" min-width="200" show-overflow-tooltip />
          <el-table-column label="操作" width="190" align="center">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click="handleCloneTemplate(row)">克隆改型</el-button>
              <el-button v-if="!row.is_builtin" link type="primary" size="small" @click="openEditDevice(row)">编辑</el-button>
              <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteTemplate(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <!-- Tab 3: Modular Linecards -->
      <el-tab-pane label="框式业务板卡库 (LPU)" name="cards">
        <el-table :data="store.linecards" border stripe height="460">
          <el-table-column label="来源" width="90" align="center">
            <template #default="{ row }">
              <el-tag :type="row.is_builtin ? 'info' : 'success'" size="small">
                {{ row.is_builtin ? '系统预置' : '用户自建' }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="vendor" label="厂商" width="100" />
          <el-table-column prop="card_model" label="业务板卡型号/名称" min-width="240" />
          <el-table-column prop="total_ports" label="单板端口数" width="100" align="center" />
          <el-table-column prop="card_desc" label="板卡规格描述" min-width="260" />
          <el-table-column label="操作" width="120" align="center">
            <template #default="{ row }">
              <el-button v-if="!row.is_builtin" link type="danger" size="small" @click="handleDeleteCard(row)">删除</el-button>
              <span v-else class="muted-tip">内置通用板卡</span>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>
    </el-tabs>

    <!-- Sub-Dialog: Create / Edit Custom Device Template -->
    <el-dialog
      v-model="editorVisible"
      :title="editingId ? '编辑自定义设备模板' : (devForm.form_factor === 'chassis' ? '新增框式交换机机框模板' : '新增自定义设备型号')"
      width="920px"
      append-to-body
    >
      <el-form :model="devForm" label-width="105px" size="default" @submit.prevent>
        <el-row :gutter="16">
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

        <el-row :gutter="16">
          <el-col :span="12">
            <el-form-item label="设备型号名称" required>
              <el-input v-model="devForm.model" placeholder="如 S6730-H28X6CZ-V2 或 24口万兆接入交换机" />
            </el-form-item>
          </el-col>
          <el-col :span="12">
            <el-form-item label="规格简述">
              <el-input v-model="devForm.display_name" placeholder="如 24×10GE SFP+ + 6×100GE QSFP28" />
            </el-form-item>
          </el-col>
        </el-row>

        <el-row v-if="devForm.form_factor === 'chassis'" :gutter="16">
          <el-col :span="16">
            <el-form-item label="业务板槽位号" required>
              <el-input
                v-model="lpuSlotsInput"
                placeholder="用英文逗号分隔槽位编号，如: 1,2,3,4,5,6,7,8"
              />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <div class="slot-hint">框式设备业务口将在项目中选配板卡后按槽位展开；下方可配置主控自带管理口。</div>
          </el-col>
        </el-row>

        <!-- Port Groups Visual Builder -->
        <div class="pg-header">
          <span><strong>接口组配置</strong>（选择标准接口类型即可自动继承连接器封装、多速率与可用光模块/DAC/堆叠线缆）</span>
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

        <el-table :data="devForm.port_groups" border size="small" style="margin-top: 8px">
          <el-table-column label="标准接口类型 (连接器封装)" min-width="255">
            <template #default="{ row }">
              <el-select v-model="row.interface_spec_code" size="small" style="width: 100%" @change="onSpecChanged(row)">
                <el-option
                  v-for="sp in store.interfaceTypes"
                  :key="sp.code"
                  :label="`${sp.name} [${sp.connector}]`"
                  :value="sp.code"
                />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="默认速率" width="105">
            <template #default="{ row }">
              <el-select v-model="row.default_rate" size="small" style="width: 100%">
                <el-option v-for="r in row.supported_rates" :key="r" :label="r" :value="r" />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="端口命名前缀" width="155">
            <template #default="{ row }">
              <el-input v-model="row.prefix" size="small" placeholder="如 10GE1/0/ 或 port" />
            </template>
          </el-table-column>
          <el-table-column label="起始编号" width="100" align="center">
            <template #default="{ row }">
              <el-input-number
                v-model="row.start_index"
                :min="0"
                :max="256"
                :disabled="row.no_index"
                size="small"
                controls-position="right"
                style="width: 82px"
              />
            </template>
          </el-table-column>
          <el-table-column label="接口数量" width="105" align="center">
            <template #default="{ row }">
              <el-input-number
                v-model="row.count"
                :min="1"
                :max="256"
                size="small"
                controls-position="right"
                style="width: 86px"
                @change="() => { if (row.count > 1) row.no_index = false }"
              />
            </template>
          </el-table-column>
          <el-table-column label="无编号后缀" width="90" align="center">
            <template #default="{ row }">
              <el-checkbox v-model="row.no_index" :disabled="row.count !== 1" />
            </template>
          </el-table-column>
          <el-table-column label="删除" width="64" align="center">
            <template #default="{ $index }">
              <el-button link type="danger" size="small" @click="devForm.port_groups.splice($index, 1)">移除</el-button>
            </template>
          </el-table-column>
        </el-table>

        <div class="port-preview-box">
          <strong>展开端口实时预览（共 {{ previewSummary.total }} 个端口）：</strong>
          <span>{{ previewSummary.sample }}</span>
        </div>
      </el-form>

      <template #footer>
        <el-button @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="submitDeviceTemplate">保存至全局设备中心</el-button>
      </template>
    </el-dialog>

    <!-- Sub-Dialog: Create Custom Linecard -->
    <el-dialog v-model="cardEditorVisible" title="新增自定义框式业务板卡" width="840px" append-to-body>
      <el-form :model="cardForm" label-width="110px" @submit.prevent>
        <el-row :gutter="16">
          <el-col :span="10">
            <el-form-item label="板卡型号/名称" required>
              <el-input v-model="cardForm.card_model" placeholder="如 CE-L48XS-EA (48口万兆光板)" />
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
          <span><strong>单板接口组定义</strong>（前缀中使用 <code>{slot}</code> 代表插入槽位号，例如 <code>10GE{slot}/0/</code>）</span>
          <el-button size="small" type="primary" plain @click="addCardPortGroup">+ 添加板卡接口组</el-button>
        </div>

        <el-table :data="cardForm.port_groups" border size="small" style="margin-top: 8px">
          <el-table-column label="标准接口类型" min-width="250">
            <template #default="{ row }">
              <el-select v-model="row.interface_spec_code" size="small" style="width: 100%" @change="onCardSpecChanged(row)">
                <el-option
                  v-for="sp in store.interfaceTypes"
                  :key="sp.code"
                  :label="`${sp.name} [${sp.connector}]`"
                  :value="sp.code"
                />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="默认速率" width="105">
            <template #default="{ row }">
              <el-select v-model="row.default_rate" size="small" style="width: 100%">
                <el-option v-for="r in row.supported_rates" :key="r" :label="r" :value="r" />
              </el-select>
            </template>
          </el-table-column>
          <el-table-column label="含 {slot} 命名前缀" width="175">
            <template #default="{ row }">
              <el-input v-model="row.prefix" size="small" placeholder="如 10GE{slot}/0/" />
            </template>
          </el-table-column>
          <el-table-column label="起始号" width="95" align="center">
            <template #default="{ row }">
              <el-input-number v-model="row.start_index" :min="0" :max="128" size="small" controls-position="right" style="width: 80px" />
            </template>
          </el-table-column>
          <el-table-column label="数量" width="100" align="center">
            <template #default="{ row }">
              <el-input-number v-model="row.count" :min="1" :max="128" size="small" controls-position="right" style="width: 82px" />
            </template>
          </el-table-column>
          <el-table-column label="操作" width="64" align="center">
            <template #default="{ $index }">
              <el-button link type="danger" size="small" @click="cardForm.port_groups.splice($index, 1)">移除</el-button>
            </template>
          </el-table-column>
        </el-table>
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
const activeTab = ref<'fixed' | 'chassis' | 'cards'>('fixed')
const categoryFilter = ref('')
const keyword = ref('')
const saving = ref(false)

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
  devForm.port_groups.push(makePortGroupFromSpec(specCode, false))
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
    sample: samples.length ? samples.join(' ， ') : '暂无固定接口（框式设备将在选配板卡后生成业务口）'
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
      ElMessage.success('已创建自定义设备并加入全局设备中心，所有项目均可调用')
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
    ElMessage.success('已克隆为自定义型号，可继续调整接口数量')
    openEditDevice(cloned)
  } catch {
    // cancelled
  }
}

async function handleDeleteTemplate(row: DeviceTemplate) {
  try {
    await ElMessageBox.confirm(
      `确定从全局设备中心删除自定义型号 [${row.model}] 吗？（各项目已创建的设备实例不受影响）`,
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
  cardForm.port_groups.push(makePortGroupFromSpec('OPTIC_SFP_PLUS_10G', true))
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
.dc-banner {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 14px;
  background: #f0f9ff;
  border: 1px solid #bae6fd;
  border-radius: 6px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #0c4a6e;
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
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px dashed #cbd5e1;
}
.pg-quick-btns {
  display: flex;
  gap: 6px;
}
.port-preview-box {
  margin-top: 10px;
  padding: 8px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 4px;
  font-size: 12px;
  color: #334155;
}
.slot-hint {
  font-size: 12px;
  color: #64748b;
  line-height: 1.4;
}
.muted-tip {
  font-size: 12px;
  color: #94a3b8;
}
</style>
