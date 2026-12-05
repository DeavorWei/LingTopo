<template>
  <n-config-provider :locale="zhCN" :date-locale="dateZhCN" :theme-overrides="lingTopoThemeOverrides">
    <n-dialog-provider>
      <n-notification-provider :max="4" placement="top-right">
        <n-message-provider :max="4">
          <AuthGate><AppShell /></AuthGate>
        </n-message-provider>
      </n-notification-provider>
    </n-dialog-provider>
  </n-config-provider>
</template>

<script setup lang="ts">
import {
  NConfigProvider,
  NDialogProvider,
  NMessageProvider,
  NNotificationProvider,
  zhCN,
  dateZhCN
} from 'naive-ui'
import { lingTopoThemeOverrides } from '@/theme'
import AppShell from '@/components/AppShell.vue'
import AuthGate from '@/components/AuthGate.vue'
</script>
