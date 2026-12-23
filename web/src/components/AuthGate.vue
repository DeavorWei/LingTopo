<template>
  <div v-if="loading" class="auth-page" role="status">正在连接 LingTopo…</div>
  <div v-else-if="error && !status" class="auth-page">
    <p role="alert">{{ error }}</p>
    <n-button @click="bootstrap">重新连接</n-button>
  </div>
  <div v-else-if="status?.enabled && !status.authenticated" class="auth-page">
    <form class="auth-card" @submit.prevent="login">
      <h1>登录 LingTopo</h1>
      <p>请输入管理员提供的访问凭据。登录状态保存在当前浏览器中，最长有效 8 小时。</p>
      <label for="lingtopo-token">访问凭据</label>
      <input id="lingtopo-token" v-model="token" type="password" autocomplete="current-password" required maxlength="1024" :disabled="submitting" />
      <p v-if="error" role="alert">{{ error }}</p>
      <n-button attr-type="submit" type="primary" :loading="submitting" :disabled="!token">登录</n-button>
    </form>
  </div>
  <template v-else-if="status">
    <div v-if="status.enabled" class="auth-session-control">
      <n-button size="tiny" :loading="submitting" @click="logout">退出登录</n-button>
    </div>
    <slot />
  </template>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { NButton, useMessage } from 'naive-ui'
import { auth } from '@/api/client'
import type { AuthStatus } from '@/api/auth_session'
import { feLogger } from '@/utils/fe_logger'

const status = ref<AuthStatus | null>(null)
const loading = ref(true)
const submitting = ref(false)
const token = ref('')
const error = ref('')
const message = useMessage()
let expiryTimer: ReturnType<typeof setTimeout> | undefined

function applySession(next: AuthStatus) {
  status.value = next
  clearTimeout(expiryTimer)
  if (!next.enabled || next.authenticated) feLogger.initGlobalHandlers()
  if (next.authenticated && next.expires_at) {
    const expiresAt = Date.parse(next.expires_at)
    if (Number.isFinite(expiresAt)) {
      expiryTimer = setTimeout(expired, Math.max(0, expiresAt - Date.now()))
    }
  }
}

async function bootstrap() {
  loading.value = true
  error.value = ''
  try { applySession(await auth.session()) }
  catch (e: any) { error.value = e.message || '连接失败，请重试' }
  finally { loading.value = false }
}

async function login() {
  submitting.value = true
  error.value = ''
  try { applySession(await auth.login(token.value)) }
  catch (e: any) { error.value = e.message || '登录失败' }
  finally { token.value = ''; submitting.value = false }
}

async function logout() {
  submitting.value = true
  try {
    await auth.logout()
    // Clear the in-memory workspace and existing connections across all stores.
    window.location.reload()
  } catch (e: any) {
    message.error(e.message || '退出失败')
  } finally { submitting.value = false }
}

function expired() {
  // Reload drops all in-memory project data before showing the login screen.
  window.location.reload()
}

function downloadWarning(event: Event) {
  message.warning((event as CustomEvent<string>).detail, { duration: 10000 })
}

onMounted(() => {
  window.addEventListener('lingtopo:auth-required', expired)
  window.addEventListener('lingtopo:download-warning', downloadWarning)
  void bootstrap()
})
onBeforeUnmount(() => {
  clearTimeout(expiryTimer)
  window.removeEventListener('lingtopo:auth-required', expired)
  window.removeEventListener('lingtopo:download-warning', downloadWarning)
})
</script>

<style scoped>
.auth-page { min-height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px; color: #1e293b; background: #f1f5f9; }
.auth-card { width: min(420px, calc(100vw - 48px)); box-sizing: border-box; padding: 28px; border: 1px solid #cbd5e1; border-radius: 12px; background: white; display: flex; flex-direction: column; gap: 14px; }
.auth-card h1 { font-size: 24px; margin: 0; }
.auth-card p { margin: 0; }
.auth-card input { padding: 8px 10px; border: 1px solid #cbd5e1; border-radius: 6px; font-size: 13px; color: #0f172a; outline: none; transition: border-color 0.15s ease, box-shadow 0.15s ease; }
.auth-card input:focus { border-color: #2563eb; box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.2); }
.auth-card [role=alert] { color: #b91c1c; }
.auth-session-control { position: fixed; right: 12px; bottom: 8px; z-index: 9999; }
</style>
