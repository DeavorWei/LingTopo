<template>
  <div class="rack-u-picker" :class="{ compact }">
    <div class="u-presets">
      <n-button
        v-for="preset in RACK_U_PRESETS"
        :key="preset.value"
        :size="compact ? 'tiny' : 'small'"
        :type="modelValue === preset.value ? 'primary' : 'default'"
        :secondary="modelValue !== preset.value"
        @click="$emit('update:modelValue', preset.value)"
      >
        {{ preset.label }}
      </n-button>
    </div>
    <div class="u-manual">
      <span class="manual-lbl">手动输入：</span>
      <n-input-number
        :value="modelValue"
        :min="4"
        :max="60"
        :step="1"
        :precision="0"
        :size="compact ? 'tiny' : 'small'"
        style="width: 118px"
        @update:value="onManualInput"
      >
        <template #suffix>U</template>
      </n-input-number>
      <span v-if="!compact" class="range-hint">支持 4U ~ 60U</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { NButton, NInputNumber } from 'naive-ui'

defineProps<{
  modelValue: number
  compact?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: number): void
}>()

const RACK_U_PRESETS = [
  { value: 36, label: '36U' },
  { value: 42, label: '42U (标准)' },
  { value: 45, label: '45U' },
  { value: 47, label: '47U' },
  { value: 48, label: '48U (高密)' }
]

function onManualInput(val: number | null) {
  if (val === null || Number.isNaN(val)) return
  const clamped = Math.min(60, Math.max(4, Math.round(val)))
  emit('update:modelValue', clamped)
}
</script>

<style scoped>
.rack-u-picker {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.u-presets {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.u-manual {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.manual-lbl {
  font-size: 12px;
  color: #475569;
  font-weight: 500;
}

.range-hint {
  font-size: 11.5px;
  color: #94a3b8;
}
</style>
