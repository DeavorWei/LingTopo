<template>
  <n-tooltip trigger="hover">
    <template #trigger>
      <n-button
        size="small" secondary class="regex-filter-button"
        :type="enabled ? 'primary' : 'default'"
        :aria-label="label" :aria-pressed="enabled"
        @click="emit('update:enabled', !enabled)"
      >.*</n-button>
    </template>
    {{ enabled ? '关闭' : '使用' }}正则表达式 · 默认忽略大小写，例如 ^SW- 或 业务网|管理网（Go regexp 语法）
  </n-tooltip>
</template>

<script setup lang="ts">
import { NButton, NTooltip } from 'naive-ui'
withDefaults(defineProps<{ enabled: boolean; label?: string }>(), { label: '正则表达式筛选' })
const emit = defineEmits<{ (event: 'update:enabled', enabled: boolean): void }>()
</script>

<style scoped>
.regex-filter-button { min-width: 30px; font-family: var(--lt-font); font-weight: 700; }
</style>
