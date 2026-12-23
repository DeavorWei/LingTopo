<template>
  <n-modal
    :show="modelValue"
    preset="card"
    :title="`更换设备型号 / 迁移模板 — ${device?.hostname || ''}`"
    style="width: min(860px, 94vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div v-if="device" class="ct-wrap">
      <div class="ct-banner">
        <span>当前型号：<strong class="mono">{{ device.model }}</strong>（{{ device.u_height }}U，已占用端口 {{ device.used_ports }} 个）</span>
      </div>

      <n-form label-placement="top" @submit.prevent>
        <n-form-item label="选择目标设备型号模板" required>
          <n-select
            v-model:value="targetTemplateId"
            :options="templateOptions"
            filterable
            placeholder="请选择要更换为的目标设备模板..."
            @update:value="loadPreview"
          />
        </n-form-item>
      </n-form>

      <n-spin :show="loadingPreview">
        <div v-if="preview" class="ct-preview-box">
          <div v-if="preview.warnings?.length" class="ct-warn-box">
            <div v-for="(w, idx) in preview.warnings" :key="idx" class="ct-warn-line">⚠ {{ w }}</div>
          </div>

          <div class="ct-stats-row">
            <n-tag type="success" size="small" :bordered="false">
              自动匹配可迁移连线: {{ preview.matched_mappings.length }}
            </n-tag>
            <n-tag :type="preview.unmatched_links.length > 0 ? 'error' : 'default'" size="small" :bordered="false">
              无法自动匹配连线: {{ preview.unmatched_links.length }}
            </n-tag>
            <n-tag size="small" :bordered="false">
              目标模板高度: {{ preview.new_u_height }}U
            </n-tag>
          </div>

          <div v-if="preview.matched_mappings.length > 0" class="ct-section">
            <div class="ct-sec-title">已占用端口迁移映射预览（支持手动调整目标端口）</div>
            <n-data-table
              :columns="matchedColumns"
              :data="preview.matched_mappings"
              :row-key="(r: ChangeTemplatePortMapping) => r.old_interface_id"
              size="small"
              :bordered="true"
              :max-height="220"
            />
          </div>

          <div v-if="preview.unmatched_links.length > 0" class="ct-section">
            <div class="ct-sec-title text-err">以下已占用连线未能自动在新型号中找到对应端口：</div>
            <n-data-table
              :columns="unmatchedColumns"
              :data="preview.unmatched_links"
              :row-key="(r: ChangeTemplateUnmatchedLink) => r.old_interface_id"
              size="small"
              :bordered="true"
              :max-height="180"
            />
          </div>

          <div class="ct-options-row">
            <n-checkbox v-model:checked="updateUHeight" :disabled="preview.new_u_height === preview.old_u_height">
              同步将设备 U 高由 {{ preview.old_u_height }}U 调整为 {{ preview.new_u_height }}U（自动校验机柜空间）
            </n-checkbox>
            <n-checkbox v-if="preview.unmatched_links.length > 0" v-model:checked="deleteUnmatched">
              删除无法映射的 {{ preview.unmatched_links.length }} 条连线（自动快照备份至回收站）
            </n-checkbox>
          </div>
        </div>
      </n-spin>
    </div>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button
          type="primary"
          :disabled="!canSubmit"
          :loading="submitting"
          @click="confirmChangeTemplate"
        >
          确认更换并迁移端口
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed, watch, reactive, h } from 'vue'
import { NModal, NForm, NFormItem, NSelect, NSpin, NTag, NDataTable, NCheckbox, NButton, useMessage, type DataTableColumns } from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ChangeTemplatePortMapping, ChangeTemplatePreview, ChangeTemplateUnmatchedLink, ProjectDevice } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  device: ProjectDevice | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'changed'): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const targetTemplateId = ref<string | null>(null)
const loadingPreview = ref(false)
const submitting = ref(false)
const preview = ref<ChangeTemplatePreview | null>(null)
const manualMappings = reactive<Record<string, string>>({})
const updateUHeight = ref(false)
const deleteUnmatched = ref(false)
let previewSeq = 0
let previewContext: ReturnType<typeof store.captureProjectContext> = null

const templateOptions = computed(() =>
  store.projectTemplates
    .filter((t) => t.id !== props.device?.template_id)
    .map((t) => ({
      label: `[${t.category}/${t.form_factor === 'chassis' ? '框式' : '盒式'}] ${t.vendor} ${t.model} (${t.u_height}U · ${t.total_ports}口)`,
      value: t.id
    }))
)

const availablePortOptions = computed(() =>
  (preview.value?.available_target_ports || []).map((p) => ({
    label: `${p.port_name} (${p.connector} · ${p.port_rate})`,
    value: p.port_name
  }))
)

const matchedColumns = computed<DataTableColumns<ChangeTemplatePortMapping>>(() => [
  { title: '原端口', key: 'old_port_name', width: 130, className: 'mono' },
  { title: '对端设备(端口)', key: 'peer_summary', minWidth: 180, ellipsis: { tooltip: true } },
  {
    title: '目标型号端口',
    key: 'new_port_name',
    minWidth: 210,
    render: (row) =>
      h(NSelect, {
        size: 'small',
        filterable: true,
        value: manualMappings[row.old_interface_id] ?? row.new_port_name,
        options: availablePortOptions.value,
        'onUpdate:value': (v: string) => {
          manualMappings[row.old_interface_id] = v
        }
      })
  },
  {
    title: '匹配方式',
    key: 'match_reason',
    width: 95,
    align: 'center',
    render: (row) => {
      const label = row.match_reason === 'exact' ? '精确同名' : row.match_reason === 'alias' ? '别名匹配' : '同角色序号'
      return h(NTag, { size: 'tiny', type: 'info', bordered: false }, { default: () => label })
    }
  }
])

const unmatchedColumns = computed<DataTableColumns<ChangeTemplateUnmatchedLink>>(() => [
  { title: '原端口', key: 'old_port_name', width: 130, className: 'mono' },
  { title: '对端设备(端口)', key: 'peer_summary', minWidth: 170, ellipsis: { tooltip: true } },
  {
    title: '手动指定映射 (可选)',
    key: 'manual',
    minWidth: 210,
    render: (row) =>
      h(NSelect, {
        size: 'small',
        clearable: true,
        filterable: true,
        placeholder: preview.value?.target_is_chassis ? '框式需先配置板卡' : '选择空闲目标端口...',
        disabled: !preview.value?.available_target_ports?.length,
        value: manualMappings[row.old_interface_id] || null,
        options: availablePortOptions.value,
        'onUpdate:value': (v: string | null) => {
          if (v) manualMappings[row.old_interface_id] = v
          else delete manualMappings[row.old_interface_id]
        }
      })
  },
  { title: '原因', key: 'reason', minWidth: 160, ellipsis: { tooltip: true } }
])

const unresolvedUnmatchedCount = computed(() => {
  if (!preview.value) return 0
  return preview.value.unmatched_links.filter((u) => !manualMappings[u.old_interface_id]).length
})

const canSubmit = computed(() => {
  if (!preview.value || !targetTemplateId.value || submitting.value || loadingPreview.value) return false
  if (unresolvedUnmatchedCount.value > 0 && !deleteUnmatched.value) return false
  return true
})

watch(
  () => [props.modelValue, store.currentProject?.id, props.device?.id, store.loadingProject] as const,
  () => {
    previewSeq++
    loadingPreview.value = false
    previewContext = null
    targetTemplateId.value = null
    preview.value = null
    updateUHeight.value = false
    deleteUnmatched.value = false
    for (const k of Object.keys(manualMappings)) delete manualMappings[k]
  },
  { immediate: true, flush: 'sync' }
)

async function loadPreview(tplId: string | null) {
  const seq = ++previewSeq
  const context = store.captureProjectContext()
  const deviceId = props.device?.id
  previewContext = null
  loadingPreview.value = false
  preview.value = null
  for (const k of Object.keys(manualMappings)) delete manualMappings[k]
  if (!tplId || !context || !deviceId || !props.modelValue) return
  const isCurrent = () => seq === previewSeq && tplId === targetTemplateId.value && props.modelValue && props.device?.id === deviceId && store.isProjectContextCurrent(context)
  loadingPreview.value = true
  try {
    const res = await api.previewChangeDeviceTemplate(context.projectId, deviceId, tplId)
    if (!isCurrent()) return
    preview.value = res
    previewContext = context
    updateUHeight.value = false
    deleteUnmatched.value = false
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) loadingPreview.value = false
  }
}

async function confirmChangeTemplate() {
  if (submitting.value) return
  const context = previewContext
  const device = props.device
  const seq = previewSeq
  if (!context || !store.isProjectContextCurrent(context) || !device || !targetTemplateId.value || !canSubmit.value || !props.modelValue) return
  const targets = [
    ...preview.value!.matched_mappings.map((row) => manualMappings[row.old_interface_id] ?? row.new_port_name),
    ...preview.value!.unmatched_links.map((row) => manualMappings[row.old_interface_id]).filter(Boolean)
  ]
  if (new Set(targets).size !== targets.length) {
    message.warning('多条链路不能映射到同一目标端口，请调整端口映射')
    return
  }
  const isCurrent = () => seq === previewSeq && props.modelValue && props.device?.id === device.id && store.isProjectContextCurrent(context)
  submitting.value = true
  try {
    const res = await api.changeDeviceTemplate(context.projectId, device.id, {
      new_template_id: targetTemplateId.value,
      manual_mappings: { ...manualMappings },
      update_u_height: updateUHeight.value,
      delete_unmatched_links: deleteUnmatched.value
    })
    if (!isCurrent()) return
    await store.reloadProjectAll(context.projectId)
    if (!isCurrent()) return
    message.success(`设备 [${device.hostname}] 已更换为 ${res.device.model}（迁移连线 ${res.migrated_links} 条，移入回收站 ${res.deleted_links} 条）`)
    if (res.warnings?.length) {
      message.warning(`请核查迁移后链路告警：${res.warnings[0]}`)
    }
    emit('changed')
    emit('update:modelValue', false)
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    submitting.value = false
  }
}
</script>

<style scoped>
.ct-wrap {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.ct-banner {
  padding: 8px 12px;
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  font-size: 13px;
}
.ct-preview-box {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.ct-warn-box {
  padding: 8px 12px;
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 6px;
  color: #92400e;
  font-size: 12px;
}
.ct-stats-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.ct-sec-title {
  font-size: 12px;
  font-weight: 600;
  color: #334155;
  margin-bottom: 6px;
}
.text-err {
  color: #b91c1c;
}
.ct-options-row {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 6px;
  border-top: 1px dashed #e2e8f0;
}
.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
}
</style>
