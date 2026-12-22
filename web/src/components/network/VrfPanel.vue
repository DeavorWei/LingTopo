<template>
  <div class="vrf-panel">
    <div class="panel-bar">
      <div class="bar-left">
        <span class="summary-chip">共 {{ store.vrfs.length }} 个 VRF 隔离域</span>
        <span class="bar-hint">同 VRF 内网段与 IP 严格唯一；跨 VRF 允许地址空间重叠。</span>
      </div>
      <n-button type="primary" size="small" @click="openEdit(null)">+ 新建 VRF</n-button>
    </div>

    <div class="vrf-grid">
      <div v-for="v in store.vrfs" :key="v.id" class="vrf-card" :style="{ borderTopColor: v.color || '#2563eb' }">
        <div class="vrf-head">
          <div class="vrf-title">
            <span class="vrf-dot" :style="{ background: v.color || '#2563eb' }"></span>
            <strong class="mono">{{ v.name }}</strong>
            <n-tag v-if="v.is_default" size="tiny" type="info" :bordered="false">全局默认</n-tag>
          </div>
          <div class="vrf-actions">
            <n-button size="tiny" secondary type="primary" @click="focusOnCanvas(v)">画布聚焦</n-button>
            <n-button size="tiny" quaternary @click="openDevices(v)">设备 ({{ v.device_count }})</n-button>
            <n-button size="tiny" quaternary @click="openEdit(v)">编辑</n-button>
            <n-button v-if="!v.is_default" size="tiny" quaternary type="error" @click="removeVRF(v)">删除</n-button>
          </div>
        </div>
        <div class="vrf-desc">{{ v.display_name || v.remark || '无描述' }}</div>
        <div v-if="v.rd || v.rt_import || v.rt_export" class="vrf-meta mono">
          <span v-if="v.rd">RD: {{ v.rd }}</span>
          <span v-if="v.rt_import">RT-In: {{ v.rt_import }}</span>
          <span v-if="v.rt_export">RT-Out: {{ v.rt_export }}</span>
        </div>
        <div class="vrf-stats tabular-nums">
          <span><b>{{ v.vlan_count }}</b> VLAN</span>
          <span><b>{{ v.prefix_count }}</b> 网段</span>
          <span><b>{{ v.ip_count }}</b> IP</span>
          <span><b>{{ v.device_count }}</b> 设备</span>
        </div>
      </div>
    </div>

    <n-modal v-model:show="editVisible" preset="card" :title="form.id ? '编辑 VRF' : '新建 VRF'" style="width: 480px">
      <n-form label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="VRF 名称" required>
            <n-input v-model:value="form.name" :disabled="form.is_default" placeholder="如 VRF_PROD" />
          </n-form-item-gi>
          <n-form-item-gi label="中文业务名">
            <n-input v-model:value="form.display_name" placeholder="如 生产业务隔离域" />
          </n-form-item-gi>
          <n-form-item-gi label="RD (选填，预留)">
            <n-input v-model:value="form.rd" placeholder="如 65001:100" />
          </n-form-item-gi>
          <n-form-item-gi label="主题颜色">
            <input v-model="form.color" type="color" class="color-input" />
          </n-form-item-gi>
          <n-form-item-gi label="Import RT (选填)">
            <n-input v-model:value="form.rt_import" placeholder="如 65001:100" />
          </n-form-item-gi>
          <n-form-item-gi label="Export RT (选填)">
            <n-input v-model:value="form.rt_export" placeholder="如 65001:100" />
          </n-form-item-gi>
          <n-form-item-gi label="备注" :span="2">
            <n-input v-model:value="form.remark" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-end">
          <n-button @click="editVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="saveVRF">保存</n-button>
        </div>
      </template>
    </n-modal>

    <n-modal v-model:show="devModalVisible" preset="card" :title="`部署设备 · ${activeVRF?.name || ''}`" style="width: 520px">
      <n-select v-model:value="selectedDevIds" multiple filterable :options="deviceOptions" placeholder="勾选实例化该 VRF 的三层设备" />
      <template #footer>
        <div class="modal-end">
          <n-button @click="devModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="saveDevices">保存绑定</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed } from 'vue'
import { NButton, NTag, NModal, NForm, NGrid, NFormItemGi, NInput, NSelect, useMessage, useDialog } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { networkApi } from '@/api/network'
import type { ProjectVRF } from '@/types/models'

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const editVisible = ref(false)
const devModalVisible = ref(false)
const saving = ref(false)
const activeVRF = ref<ProjectVRF | null>(null)
const selectedDevIds = ref<string[]>([])

const form = reactive({
  id: '',
  name: '',
  display_name: '',
  rd: '',
  rt_import: '',
  rt_export: '',
  color: '#2563eb',
  is_default: false,
  remark: ''
})

const deviceOptions = computed(() =>
  store.devices
    .filter((d) => d.category !== 'Accessory')
    .map((d) => ({ label: `${d.hostname} (${d.category})`, value: d.id }))
)

function openEdit(v: ProjectVRF | null) {
  if (v) {
    Object.assign(form, {
      id: v.id, name: v.name, display_name: v.display_name, rd: v.rd,
      rt_import: v.rt_import, rt_export: v.rt_export, color: v.color || '#2563eb',
      is_default: v.is_default, remark: v.remark
    })
  } else {
    Object.assign(form, { id: '', name: '', display_name: '', rd: '', rt_import: '', rt_export: '', color: '#10b981', is_default: false, remark: '' })
  }
  editVisible.value = true
}

async function saveVRF() {
  const pid = store.currentProject?.id
  if (!pid) return
  saving.value = true
  try {
    if (form.id) await networkApi.updateVRF(pid, form.id, { ...form })
    else await networkApi.createVRF(pid, { ...form })
    await store.refreshNetworkData(pid)
    editVisible.value = false
    message.success('VRF 已保存')
  } catch (e: any) {
    message.error(e?.message || '保存失败')
  } finally {
    saving.value = false
  }
}

function openDevices(v: ProjectVRF) {
  activeVRF.value = v
  selectedDevIds.value = [...(v.device_ids || [])]
  devModalVisible.value = true
}

async function saveDevices() {
  const pid = store.currentProject?.id
  if (!pid || !activeVRF.value) return
  saving.value = true
  try {
    await networkApi.setVRFDevices(pid, activeVRF.value.id, selectedDevIds.value)
    await store.refreshNetworkData(pid)
    devModalVisible.value = false
    message.success('设备部署已更新')
  } catch (e: any) {
    message.error(e?.message || '更新失败')
  } finally {
    saving.value = false
  }
}

function removeVRF(v: ProjectVRF) {
  const pid = store.currentProject?.id
  if (!pid) return
  dialog.warning({
    title: '删除 VRF',
    content: `确定删除 VRF「${v.name}」吗？`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await networkApi.deleteVRF(pid, v.id)
        await store.refreshNetworkData(pid)
        message.success('已删除')
      } catch (e: any) {
        message.error(e?.message || '删除失败')
      }
    }
  })
}

function focusOnCanvas(v: ProjectVRF) {
  void store.navigateToView('topology', { canvasViewMode: 'l3_ip', focusVrfId: v.id })
}
</script>

<style scoped>
.vrf-panel { display: flex; flex-direction: column; gap: 14px; }
.panel-bar { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.bar-left { display: flex; align-items: center; gap: 10px; }
.summary-chip { font-size: 12px; font-weight: 600; padding: 3px 10px; border-radius: 999px; background: rgba(37, 99, 235, 0.1); color: #2563eb; }
.bar-hint { font-size: 12px; color: #64748b; }
.vrf-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(340px, 1fr)); gap: 12px; }
.vrf-card {
  background: var(--lt-surface, #fff); border: 1px solid rgba(148, 163, 184, 0.28); border-top: 3px solid #2563eb;
  border-radius: 8px; padding: 14px; display: flex; flex-direction: column; gap: 8px;
}
.vrf-head { display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap; }
.vrf-title { display: flex; align-items: center; gap: 8px; font-size: 14px; }
.vrf-dot { width: 10px; height: 10px; border-radius: 50%; }
.vrf-actions { display: flex; gap: 4px; }
.vrf-desc { font-size: 12px; color: #64748b; }
.vrf-meta { display: flex; gap: 10px; font-size: 11px; color: #475569; }
.vrf-stats { display: flex; gap: 16px; font-size: 12px; color: #475569; padding-top: 6px; border-top: 1px dashed rgba(148, 163, 184, 0.25); }
.vrf-stats b { color: #0f172a; margin-right: 2px; }
.color-input { width: 100%; height: 28px; border: 1px solid rgba(148, 163, 184, 0.35); border-radius: 4px; background: transparent; cursor: pointer; }
.modal-end { display: flex; justify-content: flex-end; gap: 8px; }
</style>
