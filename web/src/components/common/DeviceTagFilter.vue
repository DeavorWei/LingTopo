<template>
  <n-select
    class="device-tag-filter"
    :value="modelValue"
    :options="filterOptions"
    :size="size"
    :disabled="disabled"
    :placeholder="placeholder"
    multiple filterable clearable
    :max-tag-count="2"
    @update:value="(value: string[]) => emit('update:modelValue', value)"
  >
    <template #header>
      <n-radio-group :value="mode" :disabled="disabled" size="small" @update:value="updateMode">
        <n-radio-button value="any">任一</n-radio-button>
        <n-radio-button value="all">同时</n-radio-button>
        <n-radio-button value="exclude">排除</n-radio-button>
      </n-radio-group>
    </template>
  </n-select>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { NSelect, NRadioGroup, NRadioButton } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import type { TagFilterMode } from '@/types/models'
import { matchesDeviceTags, UNTAGGED_TAG, type DeviceTagOption } from '@/utils/device_tags'

const props = withDefaults(defineProps<{
  modelValue: string[]
  mode?: TagFilterMode
  options: DeviceTagOption[]
  size?: 'small' | 'medium' | 'large'
  disabled?: boolean
  placeholder?: string
}>(), { mode: 'any', size: 'small', disabled: false, placeholder: '按设备标签筛选' })
const emit = defineEmits<{
  (e: 'update:modelValue', value: string[]): void
  (e: 'update:mode', mode: TagFilterMode): void
}>()
const store = useWorkspaceStore()
const filterOptions = computed(() => {
  const supplied = props.options.find((option) => option.value === UNTAGGED_TAG)
  const count = supplied?.count ?? store.devices.filter((device) => matchesDeviceTags(device.tags, [UNTAGGED_TAG])).length
  return [
    { label: '🏷️ 未打标签 (' + count + ')', value: UNTAGGED_TAG },
    ...props.options.filter((option) => option.value !== UNTAGGED_TAG).map((option) => ({
      label: option.count === undefined ? option.label : option.label + ' (' + option.count + ')',
      value: option.value
    }))
  ]
})
function updateMode(value: string | number | boolean) {
  if (value === 'any' || value === 'all' || value === 'exclude') emit('update:mode', value)
}
</script>

<style scoped>
.device-tag-filter { min-width: 180px; }
</style>
