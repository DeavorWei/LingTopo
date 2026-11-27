<template>
  <el-dialog
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="批量调整线缆长度 (按区域对 / 机房对 / 机柜对 / 空间分类)"
    width="880px"
    destroy-on-close
  >
    <div class="batch-tip">
      遵循“零默认猜测”原则，线缆长度完全由用户自定义。您可按 <strong>A区域 ↔ B区域</strong>、<strong>A机房 ↔ B机房</strong> 等维度一键统一设置或修改长度，修改后实时联动更新线缆采购 BOM。
    </div>

    <el-form :model="filter" label-width="115px" style="margin-top: 12px" @submit.prevent>
      <el-form-item label="批量筛选维度">
        <el-radio-group v-model="filter.dimension" @change="runPreview">
          <el-radio-button value="room_pair">按机房对 (A机房 ↔ B机房)</el-radio-button>
          <el-radio-button value="region_pair">按区域对 (A区域 ↔ B区域)</el-radio-button>
          <el-radio-button value="cabinet_pair">按机柜对 (A01 ↔ A02)</el-radio-button>
          <el-radio-button value="space_type">按空间分类 (柜内/跨柜/跨机房)</el-radio-button>
          <el-radio-button v-if="preselectedIds && preselectedIds.length > 0" value="link_ids">
            已勾选连线 ({{ preselectedIds.length }} 条)
          </el-radio-button>
        </el-radio-group>
      </el-form-item>

      <!-- Region Pair -->
      <el-row v-if="filter.dimension === 'region_pair'" :gutter="12">
        <el-col :span="10">
          <el-form-item label="本端区域">
            <el-select v-model="filter.endpoint_a" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRegions" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="10">
          <el-form-item label="对端区域">
            <el-select v-model="filter.endpoint_b" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRegions" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <el-checkbox v-model="filter.bidirectional" @change="runPreview">双向匹配</el-checkbox>
        </el-col>
      </el-row>

      <!-- Room Pair -->
      <el-row v-if="filter.dimension === 'room_pair'" :gutter="12">
        <el-col :span="10">
          <el-form-item label="本端机房">
            <el-select v-model="filter.endpoint_a" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="10">
          <el-form-item label="对端机房">
            <el-select v-model="filter.endpoint_b" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="4">
          <el-checkbox v-model="filter.bidirectional" @change="runPreview">双向匹配</el-checkbox>
        </el-col>
      </el-row>

      <!-- Cabinet Pair -->
      <el-row v-if="filter.dimension === 'cabinet_pair'" :gutter="12">
        <el-col :span="8">
          <el-form-item label="限定机房">
            <el-select v-model="filter.room_scope" clearable placeholder="全部机房" style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="7">
          <el-form-item label="机柜 A">
            <el-select v-model="filter.endpoint_a" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="c in store.uniqueCabinets" :key="c" :label="c" :value="c" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="7">
          <el-form-item label="机柜 B">
            <el-select v-model="filter.endpoint_b" filterable allow-create style="width: 100%" @change="runPreview">
              <el-option v-for="c in store.uniqueCabinets" :key="c" :label="c" :value="c" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>

      <!-- Space Type -->
      <el-row v-if="filter.dimension === 'space_type'" :gutter="12">
        <el-col :span="12">
          <el-form-item label="空间场景">
            <el-select v-model="filter.space_type" style="width: 100%" @change="runPreview">
              <el-option label="同机柜内互联 (intra_cabinet)" value="intra_cabinet" />
              <el-option label="同机房跨机柜互联 (cross_cabinet)" value="cross_cabinet" />
              <el-option label="跨机房主干互联 (cross_room)" value="cross_room" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item label="限定机房(可选)">
            <el-select v-model="filter.room_scope" clearable placeholder="不限机房" style="width: 100%" @change="runPreview">
              <el-option v-for="r in store.uniqueRooms" :key="r" :label="r" :value="r" />
            </el-select>
          </el-form-item>
        </el-col>
      </el-row>

      <el-row :gutter="12">
        <el-col :span="10">
          <el-form-item label="过滤线缆类型">
            <el-select v-model="filter.fiber_type" clearable placeholder="全部线缆类型" style="width: 100%" @change="runPreview">
              <el-option v-for="ft in uniqueFiberTypes" :key="ft" :label="ft" :value="ft" />
            </el-select>
          </el-form-item>
        </el-col>
        <el-col :span="6">
          <el-form-item label="仅填空白记录" label-width="105px">
            <el-switch v-model="filter.only_empty" @change="runPreview" />
          </el-form-item>
        </el-col>
        <el-col :span="8">
          <el-form-item label="统一设为(米)" required>
            <el-input v-model="targetLenStr" placeholder="输入米数，如 15 或 120" clearable />
          </el-form-item>
        </el-col>
      </el-row>
    </el-form>

    <div class="preview-title">
      实时命中预览：共匹配 <strong>{{ previewLinks.length }}</strong> 条物理连线
    </div>
    <el-table :data="previewLinks" border size="small" height="240">
      <el-table-column label="源位置 / 设备 / 端口" min-width="230">
        <template #default="{ row }">
          {{ row.src_room }}-{{ row.src_cabinet }} · <strong>{{ row.src_hostname }}</strong> ({{ row.src_port_name }})
        </template>
      </el-table-column>
      <el-table-column label="目的位置 / 设备 / 端口" min-width="230">
        <template #default="{ row }">
          {{ row.dst_room }}-{{ row.dst_cabinet }} · <strong>{{ row.dst_hostname }}</strong> ({{ row.dst_port_name }})
        </template>
      </el-table-column>
      <el-table-column prop="fiber_type" label="线缆类型" min-width="170" show-overflow-tooltip />
      <el-table-column label="当前长度(m)" width="105" align="center">
        <template #default="{ row }">
          <el-tag v-if="row.cable_length === null" type="warning" size="small">未填</el-tag>
          <span v-else>{{ row.cable_length }}m</span>
        </template>
      </el-table-column>
    </el-table>

    <template #footer>
      <el-button @click="$emit('update:modelValue', false)">取消</el-button>
      <el-button type="warning" plain :disabled="previewLinks.length === 0" @click="applyLength(true)">
        清空命中连线长度
      </el-button>
      <el-button type="primary" :loading="applying" :disabled="previewLinks.length === 0" @click="applyLength(false)">
        一键修改 {{ previewLinks.length }} 条连线长度
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { BatchLengthFilter, ProjectLink } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  preselectedIds?: string[]
}>()

const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const applying = ref(false)
const targetLenStr = ref('')
const previewLinks = ref<ProjectLink[]>([])

const filter = reactive<BatchLengthFilter>({
  dimension: 'room_pair',
  endpoint_a: '',
  endpoint_b: '',
  bidirectional: true,
  room_scope: '',
  space_type: '',
  fiber_type: '',
  only_empty: false,
  link_ids: [],
  target_length: null
})

const uniqueFiberTypes = computed(() => {
  const s = new Set<string>()
  for (const l of store.links) {
    if (l.fiber_type) s.add(l.fiber_type)
  }
  return Array.from(s)
})

watch(
  () => props.modelValue,
  (visible) => {
    if (!visible) return
    targetLenStr.value = ''
    if (props.preselectedIds && props.preselectedIds.length > 0) {
      filter.dimension = 'link_ids'
      filter.link_ids = [...props.preselectedIds]
    } else {
      filter.dimension = 'room_pair'
      filter.endpoint_a = store.uniqueRooms[0] || ''
      filter.endpoint_b = store.uniqueRooms[1] || store.uniqueRooms[0] || ''
      filter.space_type = ''
    }
    void runPreview()
  }
)

async function runPreview() {
  if (!store.currentProject) return
  if (filter.dimension !== 'space_type') {
    filter.space_type = ''
  } else if (!filter.space_type) {
    filter.space_type = 'intra_cabinet'
  }
  try {
    const res = await api.previewBatchLength(store.currentProject.id, filter)
    previewLinks.value = res.links || []
  } catch {
    previewLinks.value = []
  }
}

async function applyLength(clearToNull: boolean) {
  if (!store.currentProject) return
  let target: number | null = null
  if (!clearToNull) {
    const n = Number(targetLenStr.value.trim())
    if (!targetLenStr.value.trim() || Number.isNaN(n) || n <= 0) {
      ElMessage.warning('请输入大于 0 的目标线缆米数')
      return
    }
    target = n
  }
  applying.value = true
  try {
    const payload: BatchLengthFilter = {
      ...filter,
      target_length: target
    }
    const res = await api.applyBatchLength(store.currentProject.id, payload)
    await store.reloadProjectAll()
    ElMessage.success(
      clearToNull
        ? `已清空 ${res.affected_count} 条连线的长度`
        : `已将 ${res.affected_count} 条连线的长度统一更新为 ${target}m`
    )
    emit('update:modelValue', false)
  } catch (e: any) {
    ElMessage.error(e.message)
  } finally {
    applying.value = false
  }
}
</script>

<style scoped>
.batch-tip {
  padding: 8px 12px;
  background: #f0fdf4;
  border: 1px solid #bbf7d0;
  border-radius: 6px;
  font-size: 12.5px;
  color: #166534;
}
.preview-title {
  font-size: 13px;
  margin-bottom: 6px;
  color: #334155;
}
</style>
