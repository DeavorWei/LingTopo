<template>
  <n-modal
    :show="modelValue"
    preset="card"
    :title="device ? `配置框式交换机槽位板卡 —— ${device.hostname} (${device.model})` : '框式交换机板卡配置'"
    style="width: min(980px, 92vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div v-if="device" class="chassis-body">
      <div class="batch-fill-bar">
        <span>快捷批量插卡：将板卡</span>
        <n-select
          v-model:value="batchCardId"
          :options="linecardOptions"
          placeholder="选择业务板卡型号"
          size="small"
          style="width: 280px"
        />
        <n-button size="small" type="primary" secondary :disabled="!batchCardId" @click="applyBatchToEmptySlots">
          填充至所有空槽位
        </n-button>
        <n-button size="small" secondary :disabled="!batchCardId" @click="applyBatchToAllSlots">
          覆盖全部槽位
        </n-button>
      </div>

      <n-data-table
        :columns="slotColumns"
        :data="slotRows"
        :row-key="(r: SlotRow) => r.slot_no"
        size="small"
        striped
        :bordered="true"
        :max-height="420"
        style="margin-top: 12px"
      />

      <div class="summary-bar tabular-nums">
        已选配 <strong>{{ configuredCount }}</strong> 个业务槽位，预计生成业务端口 <strong>{{ totalGeneratedPorts }}</strong> 个。
      </div>
    </div>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button type="primary" :loading="saving" @click="saveConfig">
          保存板卡配置并展开端口
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, watch, computed, h } from 'vue'
import { NModal, NSelect, NButton, NDataTable, useMessage, type DataTableColumns } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectDevice } from '@/types/models'

interface SlotRow {
  slot_no: string
  card_template_id: string | null
}

const props = defineProps<{
  modelValue: boolean
  device: ProjectDevice | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', dev: ProjectDevice): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const saving = ref(false)
const batchCardId = ref<string | null>(null)
const slotRows = ref<SlotRow[]>([])

const linecardOptions = computed(() =>
  store.linecards.map((c) => ({
    label: `${c.card_model} (${c.total_ports}口)`,
    value: c.id
  }))
)

const slotColumns: DataTableColumns<SlotRow> = [
  {
    title: '槽位编号',
    key: 'slot_no',
    width: 110,
    align: 'center',
    render: (row) => h('strong', { class: 'mono' }, `Slot ${row.slot_no}`)
  },
  {
    title: '选配业务板卡 (LPU)',
    key: 'card_template_id',
    minWidth: 300,
    render: (row) =>
      h(NSelect, {
        value: row.card_template_id,
        options: linecardOptions.value,
        clearable: true,
        placeholder: '-- 空槽位 (未插板卡) --',
        size: 'small',
        'onUpdate:value': (v: string | null) => {
          row.card_template_id = v
        }
      })
  },
  {
    title: '展开端口示例预览',
    key: 'preview',
    minWidth: 240,
    render: (row) =>
      row.card_template_id
        ? h('span', { class: 'port-sample' }, getSlotPortPreview(row.slot_no, row.card_template_id))
        : h('span', { class: 'empty-slot' }, '未安装板卡')
  }
]

watch(
  () => [props.modelValue, props.device] as const,
  ([visible, dev]) => {
    if (!visible || !dev) return
    const slots = dev.lpu_slots && dev.lpu_slots.length > 0 ? dev.lpu_slots : ['1', '2', '3', '4']
    const existingMap: Record<string, string> = {}
    for (const cc of dev.chassis_cards || []) {
      existingMap[cc.slot_no] = cc.card_template_id
    }
    slotRows.value = slots.map((s) => ({
      slot_no: s,
      card_template_id: existingMap[s] || null
    }))
    batchCardId.value = store.linecards[0]?.id || null
  },
  { immediate: true }
)

const cardMap = computed(() => {
  const m: Record<string, (typeof store.linecards)[number]> = {}
  for (const c of store.linecards) {
    m[c.id] = c
  }
  return m
})

const configuredCount = computed(() => slotRows.value.filter((r) => !!r.card_template_id).length)

const totalGeneratedPorts = computed(() => {
  let sum = 0
  for (const r of slotRows.value) {
    if (r.card_template_id && cardMap.value[r.card_template_id]) {
      sum += cardMap.value[r.card_template_id].total_ports
    }
  }
  return sum
})

function getSlotPortPreview(slotNo: string, cardId: string): string {
  const card = cardMap.value[cardId]
  if (!card || !card.port_groups?.length) return '-'
  return card.port_groups
    .map((g) => {
      const pfx = g.prefix.includes('{slot}') ? g.prefix.replace('{slot}', slotNo) : `Slot${slotNo}-${g.prefix}`
      return `${pfx}${g.start_index}~${g.start_index + g.count - 1}`
    })
    .join(', ')
}

function applyBatchToEmptySlots() {
  if (!batchCardId.value) return
  for (const r of slotRows.value) {
    if (!r.card_template_id) r.card_template_id = batchCardId.value
  }
}

function applyBatchToAllSlots() {
  if (!batchCardId.value) return
  for (const r of slotRows.value) {
    r.card_template_id = batchCardId.value
  }
}

async function saveConfig() {
  if (!props.device || !store.currentProject) return
  saving.value = true
  try {
    const slots = slotRows.value
      .filter((r) => !!r.card_template_id)
      .map((r) => ({ slot_no: r.slot_no, card_template_id: r.card_template_id! }))
    const updated = await api.configureChassisCards(store.currentProject.id, props.device.id, slots)
    await store.reloadProjectAll()
    message.success(`框式设备 [${updated.hostname}] 板卡配置完成，共 ${updated.total_ports} 个物理端口可用`)
    emit('saved', updated)
    emit('update:modelValue', false)
  } catch (e: any) {
    message.error(e.message)
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.batch-fill-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 13px;
  background: #f8fafc;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid #e2e8f0;
  flex-wrap: wrap;
}

:deep(.port-sample) {
  font-family: var(--lt-mono);
  font-size: 12px;
  color: #0f766e;
}

:deep(.empty-slot) {
  font-size: 12px;
  color: #94a3b8;
}

.summary-bar {
  margin-top: 12px;
  font-size: 13px;
  color: #334155;
}
</style>
