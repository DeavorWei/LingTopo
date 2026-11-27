<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    :title="device ? `配置框式交换机槽位板卡 —— ${device.hostname} (${device.model})` : '框式交换机板卡配置'"
    width="780px"
    destroy-on-close
  >
    <div v-if="device" class="chassis-body">
      <div class="chassis-tip">
        <span>
          提示：请为业务槽位选配业务板卡。系统会自动将板卡端口前缀中的 <code>{slot}</code> 替换为槽位号生成物理端口；配置至少 1 块板卡后即可解锁放入拓扑画布。
        </span>
      </div>

      <div class="batch-fill-bar">
        <span>快捷批量插卡：将板卡</span>
        <el-select v-model="batchCardId" placeholder="选择业务板卡型号" size="small" style="width: 260px">
          <el-option
            v-for="c in store.linecards"
            :key="c.id"
            :label="`${c.card_model} (${c.total_ports}口)`"
            :value="c.id"
          />
        </el-select>
        <el-button size="small" type="primary" plain :disabled="!batchCardId" @click="applyBatchToEmptySlots">
          填充至所有空槽位
        </el-button>
        <el-button size="small" :disabled="!batchCardId" @click="applyBatchToAllSlots">
          覆盖全部槽位
        </el-button>
      </div>

      <el-table :data="slotRows" border stripe size="small" style="margin-top: 12px" max-height="380">
        <el-table-column label="槽位编号" width="110" align="center">
          <template #default="{ row }">
            <strong>Slot {{ row.slot_no }}</strong>
          </template>
        </el-table-column>
        <el-table-column label="选配业务板卡 (LPU)" min-width="300">
          <template #default="{ row }">
            <el-select v-model="row.card_template_id" clearable placeholder="-- 空槽位 (未插板卡) --" size="small" style="width: 100%">
              <el-option
                v-for="c in store.linecards"
                :key="c.id"
                :label="`${c.card_model} [${c.total_ports}口]`"
                :value="c.id"
              />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="展开端口示例预览" min-width="240">
          <template #default="{ row }">
            <span v-if="row.card_template_id" class="port-sample">
              {{ getSlotPortPreview(row.slot_no, row.card_template_id) }}
            </span>
            <span v-else class="empty-slot">未安装板卡</span>
          </template>
        </el-table-column>
      </el-table>

      <div class="summary-bar">
        已选配 <strong>{{ configuredCount }}</strong> 个业务槽位，预计生成业务端口 <strong>{{ totalGeneratedPorts }}</strong> 个（另含主控固定管理口）。
      </div>
    </div>

    <template #footer>
      <el-button @click="$emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="saveConfig">
        保存板卡配置并展开端口
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, watch, computed } from 'vue'
import { ElMessage } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectDevice } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  device: ProjectDevice | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'saved', dev: ProjectDevice): void
}>()

const store = useWorkspaceStore()
const saving = ref(false)
const batchCardId = ref('')
const slotRows = ref<{ slot_no: string; card_template_id: string }[]>([])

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
      card_template_id: existingMap[s] || ''
    }))
    batchCardId.value = store.linecards[0]?.id || ''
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
    const slots = slotRows.value.filter((r) => !!r.card_template_id)
    const updated = await api.configureChassisCards(store.currentProject.id, props.device.id, slots)
    await store.reloadProjectAll()
    ElMessage.success(`框式设备 [${updated.hostname}] 板卡配置完成，共 ${updated.total_ports} 个物理端口可用`)
    emit('saved', updated)
    emit('update:modelValue', false)
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.chassis-tip {
  padding: 8px 12px;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  border-radius: 6px;
  color: #1e40af;
  font-size: 12.5px;
  margin-bottom: 10px;
}
.batch-fill-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}
.port-sample {
  font-family: Consolas, monospace;
  font-size: 12px;
  color: #0f766e;
}
.empty-slot {
  font-size: 12px;
  color: #94a3b8;
}
.summary-bar {
  margin-top: 12px;
  font-size: 13px;
  color: #334155;
}
</style>
