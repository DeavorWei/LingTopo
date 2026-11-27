<template>
  <ProjectHubView
    v-if="!store.currentProject"
    @open-device-center="deviceCenterVisible = true"
  />
  <WorkspaceView
    v-else
    @open-device-center="deviceCenterVisible = true"
  />
  <DeviceCenterModal v-model="deviceCenterVisible" />
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import ProjectHubView from '@/views/ProjectHubView.vue'
import WorkspaceView from '@/views/WorkspaceView.vue'
import DeviceCenterModal from '@/components/DeviceCenterModal.vue'

const store = useWorkspaceStore()
const message = useMessage()
const deviceCenterVisible = ref(false)

onMounted(async () => {
  try {
    await store.initGlobalData()
  } catch (e: any) {
    message.error(`初始化连接后端失败: ${e.message}`)
  }
})
</script>
