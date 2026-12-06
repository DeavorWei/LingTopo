<template>
  <div v-if="showSecurityBanner" class="sec-warn-banner">
    <span>
      [远程访问] 当前服务监听在非回环地址 ({{ store.systemInfo?.listen_host }})。已登录会话共享管理员权限，请仅向可信用户提供凭据。
    </span>
    <button class="sec-close-btn" @click="bannerDismissed = true">知道了</button>
  </div>
  <div v-if="initializing" class="restore-screen" role="status" aria-live="polite">
    <div class="restore-title">正在恢复页面…</div>
    <p>正在连接服务并加载当前地址对应的工程。</p>
  </div>
  <div v-else-if="restoreError" class="restore-screen" role="alert">
    <div class="restore-title">暂时无法打开此页面</div>
    <p>{{ restoreError }}</p>
    <div class="restore-actions">
      <button class="restore-primary" @click="retry">重新连接</button>
      <button @click="goToHub">返回工程管理中心</button>
    </div>
  </div>
  <template v-else>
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
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import { useNavigationStore } from '@/stores/navigation'
import { startWorkspaceNavigation } from '@/router/workspaceNavigation'
import { useMessage } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import ProjectHubView from '@/views/ProjectHubView.vue'
import WorkspaceShell from '@/views/WorkspaceShell.vue'
import DeviceCenterModal from '@/components/DeviceCenterModal.vue'

const store = useWorkspaceStore()
const message = useMessage()
const nav = useNavigationStore()
const deviceCenterVisible = computed({
  get: () => nav.panel === 'catalog',
  set: (visible: boolean) => {
    if (visible) nav.panel = 'catalog'
    else if (nav.panel === 'catalog') nav.panel = ''
  }
})
const { initializing, error: restoreError, retry, goToHub, dispose } = startWorkspaceNavigation(
  useRouter(), store, nav, (kind, text) => message[kind](text)
)
const bannerDismissed = ref(false)
const showSecurityBanner = computed(() => Boolean(store.systemInfo?.is_non_loopback) && !bannerDismissed.value)

onMounted(() => { void retry() })
onBeforeUnmount(dispose)
</script>

<style scoped>
.restore-screen {
  min-height: 100vh; display: flex; flex-direction: column;
  align-items: center; justify-content: center; gap: 12px;
  padding: 32px; color: #475569; text-align: center;
}
.restore-title { font-size: 20px; font-weight: 600; color: #0f172a; }
.restore-actions { display: flex; gap: 12px; flex-wrap: wrap; justify-content: center; }
.restore-actions button {
  padding: 8px 16px; border: 1px solid #cbd5e1; border-radius: 6px;
  background: #fff; cursor: pointer; font-size: 14px;
}
.restore-actions .restore-primary { color: #fff; background: #2563eb; border-color: #2563eb; }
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
