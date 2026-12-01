<script setup lang="ts" vapor>
import { onMounted, onUnmounted, ref } from 'vue'
import { request, onUnauthorized } from './api'
import type { SessionInfo } from './types'
import LoginView from './components/LoginView.vue'
import SystemsView from './components/SystemsView.vue'
import SecretsView from './components/SecretsView.vue'
import SettingsView from './components/SettingsView.vue'
import Toast from './components/Toast.vue'

type View = 'systems' | 'secrets' | 'settings'
const views: Array<{ key: View; label: string }> = [
  { key: 'systems', label: '系统' },
  { key: 'secrets', label: '密钥' },
  { key: 'settings', label: '设置' },
]

const session = ref<SessionInfo | null>(null)
const booting = ref(true)
const view = ref<View>('systems')
// 退出后记住是否绑定过 Hello；刷新后未知(null)，登录页仍展示解锁入口（规格 §8.3）
const hasWebAuthn = ref<boolean | null>(null)

// 任何接口 401 → 回登录视图
const offUnauthorized = onUnauthorized(() => {
  hasWebAuthn.value = session.value?.hasWebAuthn ?? hasWebAuthn.value
  session.value = null
})

onMounted(async () => {
  try {
    session.value = await request<SessionInfo>('/api/auth/session')
    hasWebAuthn.value = session.value.hasWebAuthn
  } catch {
    session.value = null
  } finally {
    booting.value = false
  }
})
onUnmounted(offUnauthorized)

function onLogin(s: SessionInfo) {
  session.value = s
  hasWebAuthn.value = s.hasWebAuthn
  view.value = 'systems'
}

function onLogout() {
  hasWebAuthn.value = session.value?.hasWebAuthn ?? null
  session.value = null
}
</script>

<template>
  <div v-if="booting" class="loading">加载中…</div>
  <LoginView v-else-if="!session" :has-web-authn="hasWebAuthn" @loggedin="onLogin" />
  <template v-else>
    <nav class="nav">
      <span class="brand">个人事项管理</span>
      <button
        v-for="v in views"
        :key="v.key"
        class="tab"
        :class="{ active: view === v.key }"
        @click="view = v.key"
      >
        {{ v.label }}
      </button>
      <span class="spacer"></span>
      <span class="user">
        <img v-if="session.avatarUrl" class="avatar" :src="session.avatarUrl" alt="" />
        {{ session.login }}
      </span>
    </nav>
    <main class="view">
      <SystemsView v-if="view === 'systems'" />
      <SecretsView v-else-if="view === 'secrets'" />
      <SettingsView v-else :session="session" @changed="session = $event" @logout="onLogout" />
    </main>
  </template>
  <Toast />
</template>
