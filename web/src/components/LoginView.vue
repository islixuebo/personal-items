<script setup lang="ts" vapor>
import { computed, ref } from 'vue'
import { ApiError, request, errorText } from '../api'
import { decodeRequestOptions, getCredential, type EncodedRequestOptions } from '../webauthn'
import { toast } from '../toast'
import type { SessionInfo } from '../types'

// hasWebAuthn: null=未知（刷新后）仍展示解锁入口；false=已知未绑定则隐藏
const props = defineProps<{ hasWebAuthn: boolean | null }>()
const emit = defineEmits<{ loggedin: [session: SessionInfo] }>()

const busy = ref(false)
const hint = ref('')
const helloUnavailable = ref(false)
const showHello = computed(() => props.hasWebAuthn !== false && !helloUnavailable.value)

async function helloLogin() {
  busy.value = true
  hint.value = ''
  try {
    if (!window.PublicKeyCredential) throw new Error('当前浏览器不支持 Windows Hello，请改用 GitHub 登录')
    let options: EncodedRequestOptions
    try {
      options = await request<EncodedRequestOptions>('/api/auth/webauthn/login/begin', { method: 'POST' })
    } catch (e) {
      // begin 返回 400 说明没有可用的 Hello 凭据，隐藏入口并回退 GitHub 登录
      if (e instanceof ApiError && e.status === 400) helloUnavailable.value = true
      throw e
    }
    const credential = await getCredential(decodeRequestOptions(options))
    await request('/api/auth/webauthn/login/finish', { method: 'POST', body: JSON.stringify(credential) })
    const session = await request<SessionInfo>('/api/auth/session')
    toast('解锁成功')
    emit('loggedin', session)
  } catch (e) {
    hint.value = errorText(e) ?? '解锁失败'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="login">
    <div class="login-card">
      <h1>个人事项管理</h1>
      <p class="muted">集中保管常用系统、账号与令牌；密码加密落库，点「查看」才解密。</p>
      <a class="btn primary" href="/api/auth/github/start">使用 GitHub 登录</a>
      <button v-if="showHello" class="btn" :disabled="busy" @click="helloLogin">
        {{ busy ? '解锁中…' : '用 Windows Hello 解锁' }}
      </button>
      <p v-if="hint" class="hint error-text">{{ hint }}</p>
    </div>
  </div>
</template>
