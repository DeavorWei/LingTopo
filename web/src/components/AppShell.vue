<template>
  <div v-if="showSecurityBanner" class="sec-warn-banner">
    <span>
      [远程访问] 当前服务监听在非回环地址 ({{ store.systemInfo?.listen_host }})。已登录会话共享管理员权限，请仅向可信用户提供凭据。
    </span>
    <button class="sec-close-btn" @click="bannerDismissed = true">知道了</button>
  </div>
  <ProjectHubView
    v-if="!store.currentProject"
    @open-device-center="deviceCenterVisible = true"
  />
  <WorkspaceShell
    v-else
    @open-device-center="deviceCenterVisible = true"
  />
  <DeviceCenterModal v-model="deviceCenterVisible" />
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import ProjectHubView from '@/views/ProjectHubView.vue'
import WorkspaceShell from '@/views/WorkspaceShell.vue'
import DeviceCenterModal from '@/components/DeviceCenterModal.vue'

const store = useWorkspaceStore()
const message = useMessage()
const deviceCenterVisible = ref(false)
const bannerDismissed = ref(false)
const showSecurityBanner = computed(() => Boolean(store.systemInfo?.is_non_loopback) && !bannerDismissed.value)

onMounted(async () => {
  try {
    await store.initGlobalData()
  } catch (e: any) {
    message.error(`初始化连接后端失败: ${e.message}`)
  }
})
</script>

<style scoped>
.sec-warn-banner {
  position: fixed;
  top: 8px;
  left: 50%;
  transform: translateX(-50%);
  background: #fffbeb;
  color: #92400e;
  border: 1px solid #f59e0b;
  border-radius: 8px;
  box-shadow: 0 6px 20px rgba(15, 23, 42, 0.16);
  padding: 6px 14px;
  font-size: 12.5px;
  font-weight: 600;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  z-index: 9999;
}

.sec-close-btn {
  background: #fde68a;
  color: #78350f;
  border: 1px solid #f59e0b;
  border-radius: 6px;
  padding: 2px 10px;
  font-size: 11.5px;
  cursor: pointer;
}
</style>
