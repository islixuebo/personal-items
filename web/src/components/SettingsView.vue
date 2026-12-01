<script setup lang="ts" vapor>
import { computed, ref } from 'vue'
import { request, errorText, post, del } from '../api'
import { decodeCreationOptions, createCredential, type EncodedCreationOptions } from '../webauthn'
import { toast } from '../toast'
import type { SessionInfo } from '../types'

const props = defineProps<{ session: SessionInfo }>()
const emit = defineEmits<{ changed: [session: SessionInfo]; logout: [] }>()

const busy = ref('')
const hint = ref('')
const hintKind = ref<'error' | 'muted'>('muted')
const webAuthnSupported = computed(() => typeof window !== 'undefined' && !!window.PublicKeyCredential)

function show(msg: string, isError = true) {
  hint.value = msg
  hintKind.value = isError ? 'error' : 'muted'
}

async function refreshSession() {
  const s = await request<SessionInfo>('/api/auth/session')
  emit('changed', s)
}

// ---- 绑定 / 解绑 Windows Hello ----
async function bindHello() {
  busy.value = 'bind'
  hint.value = ''
  try {
    if (!webAuthnSupported.value) throw new Error('当前浏览器不支持 Windows Hello')
    const options = await request<EncodedCreationOptions>('/api/auth/webauthn/register/begin', { method: 'POST' })
    const credential = await createCredential(decodeCreationOptions(options))
    await request('/api/auth/webauthn/register/finish', { method: 'POST', body: JSON.stringify(credential) })
    await refreshSession()
    toast('Windows Hello 已绑定')
  } catch (e) {
    show(errorText(e) ?? '绑定失败')
  } finally {
    busy.value = ''
  }
}

async function unbindHello() {
  busy.value = 'unbind'
  hint.value = ''
  try {
    await del<{ deleted: number }>('/api/auth/webauthn/credentials')
    await refreshSession()
    toast('已解绑 Windows Hello')
  } catch (e) {
    show(errorText(e) ?? '解绑失败')
  } finally {
    busy.value = ''
  }
}

async function logout() {
  try {
    await post('/api/auth/logout')
    emit('logout')
  } catch (e) {
    show(errorText(e) ?? '退出失败')
  }
}
</script>

<template>
  <div>
    <div class="card">
      <h3>GitHub 账号</h3>
      <div class="row">
        <span>
          <img v-if="props.session.avatarUrl" class="avatar" :src="props.session.avatarUrl" alt="" />
          {{ props.session.login }}
        </span>
        <button class="btn" @click="logout">退出登录</button>
      </div>
    </div>

    <div class="card">
      <h3>Windows Hello</h3>
      <div class="row">
        <span>
          {{ props.session.hasWebAuthn ? '已绑定，可在登录页用指纹 / PIN 解锁' : '未绑定，绑定后可用指纹 / PIN 解锁' }}
        </span>
        <button v-if="props.session.hasWebAuthn" class="btn danger" :disabled="!!busy" @click="unbindHello">
          {{ busy === 'unbind' ? '解绑中…' : '解绑' }}
        </button>
        <button v-else class="btn primary" :disabled="!!busy" @click="bindHello">
          {{ busy === 'bind' ? '请完成 Windows Hello 验证…' : '绑定 Windows Hello' }}
        </button>
      </div>
      <p v-if="hint" class="hint" :class="hintKind === 'error' ? 'error-text' : 'muted'">{{ hint }}</p>
    </div>
  </div>
</template>
