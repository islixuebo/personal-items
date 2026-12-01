<script setup lang="ts" vapor>
import { computed, onMounted, ref, shallowRef } from 'vue'
import { ApiError, del, errorText, post, put, request } from '../api'
import { toast } from '../toast'
import { SYSTEM_ENVS, type Account, type AccountInput, type System, type SystemInput } from '../types'
import Modal from './Modal.vue'

// ---- 系统列表：搜索 + 环境筛选（后端只支持 keyword，环境在前端过滤） ----
const systems = ref<System[]>([])
const loading = ref(true)
const keyword = ref('')
const env = ref('')
const filtered = computed(() => (env.value ? systems.value.filter((s) => s.env === env.value) : systems.value))
let seq = 0 // 输入较快时丢弃过期响应

async function load(initial = false) {
  if (initial) loading.value = true
  const my = ++seq
  const q = keyword.value.trim() ? `?keyword=${encodeURIComponent(keyword.value.trim())}` : ''
  try {
    const items = await request<System[]>(`/api/systems${q}`)
    if (my === seq) systems.value = items
  } catch (e) {
    showError(e)
  } finally {
    if (initial) loading.value = false
  }
}
onMounted(() => load(true))

function showError(e: unknown) {
  const msg = errorText(e)
  if (msg) toast(msg)
}
function safeUrl(u: string) {
  return /^https?:\/\//i.test(u) ? u : ''
}

// ---- 行展开与账号子列表 ----
const expanded = ref<string | null>(null)
const accounts = ref<Record<string, Account[]>>({})
// 已点「查看」的明文仅放在内存中，收起行或离开页面即清除
const revealed = ref<Record<string, string>>({})

async function loadAccounts(systemId: string) {
  try {
    accounts.value[systemId] = await request<Account[]>(`/api/systems/${systemId}/accounts`)
  } catch (e) {
    showError(e)
  }
}

function clearRevealed(systemId: string) {
  accounts.value[systemId]?.forEach((a) => delete revealed.value[a.id])
}

async function toggle(s: System) {
  if (expanded.value) clearRevealed(expanded.value)
  if (expanded.value === s.id) {
    expanded.value = null
    return
  }
  expanded.value = s.id
  if (!accounts.value[s.id]) await loadAccounts(s.id)
}

async function toggleReveal(a: Account) {
  if (revealed.value[a.id]) {
    delete revealed.value[a.id]
    return
  }
  try {
    revealed.value[a.id] = (await request<{ password: string }>(`/api/accounts/${a.id}/reveal`)).password
  } catch (e) {
    showError(e)
  }
}

async function copyPassword(a: Account) {
  try {
    const { password } = await request<{ password: string }>(`/api/accounts/${a.id}/reveal`)
    await navigator.clipboard.writeText(password)
    toast('密码已复制')
  } catch (e) {
    showError(e)
  }
}

// ---- 系统新建 / 编辑 ----
const sysModal = shallowRef<{ mode: 'create' | 'edit'; id: string } | null>(null)
const sysForm = ref<SystemInput>({ name: '', url: '', env: '生产', category: '', remark: '' })
const sysErr = ref('')
const saving = ref(false)

function openCreateSystem() {
  sysForm.value = { name: '', url: '', env: '生产', category: '', remark: '' }
  sysErr.value = ''
  sysModal.value = { mode: 'create', id: '' }
}

function openEditSystem(s: System) {
  sysForm.value = { name: s.name, url: s.url, env: s.env, category: s.category, remark: s.remark }
  sysErr.value = ''
  sysModal.value = { mode: 'edit', id: s.id }
}

async function saveSystem() {
  const m = sysModal.value
  if (!m) return
  saving.value = true
  sysErr.value = ''
  try {
    if (m.mode === 'create') await post('/api/systems', sysForm.value)
    else await put(`/api/systems/${m.id}`, sysForm.value)
    sysModal.value = null
    await load()
    toast('已保存')
  } catch (e) {
    sysErr.value = errorText(e) ?? ''
  } finally {
    saving.value = false
  }
}

// ---- 账号新建 / 编辑（在展开的系统中进行） ----
const acctModal = shallowRef<{ mode: 'create' | 'edit'; systemId: string; id: string } | null>(null)
const acctForm = ref<AccountInput>({ systemId: '', username: '', password: '', remark: '', favorite: false })
const acctErr = ref('')
const systemName = computed(() => systems.value.find((s) => s.id === acctModal.value?.systemId)?.name ?? '')

function openCreateAccount(s: System) {
  acctForm.value = { systemId: s.id, username: '', password: '', remark: '', favorite: false }
  acctErr.value = ''
  acctModal.value = { mode: 'create', systemId: s.id, id: '' }
}

function openEditAccount(a: Account) {
  acctForm.value = { systemId: a.systemId, username: a.username, password: '', remark: a.remark, favorite: a.favorite }
  acctErr.value = ''
  acctModal.value = { mode: 'edit', systemId: a.systemId, id: a.id }
}

async function saveAccount() {
  const m = acctModal.value
  if (!m) return
  saving.value = true
  acctErr.value = ''
  try {
    if (m.mode === 'create') await post('/api/accounts', acctForm.value)
    else await put(`/api/accounts/${m.id}`, acctForm.value)
    acctModal.value = null
    await Promise.all([loadAccounts(m.systemId), load()])
    toast('已保存')
  } catch (e) {
    acctErr.value = errorText(e) ?? ''
  } finally {
    saving.value = false
  }
}

// ---- 删除确认 ----
interface Confirm {
  title: string
  text: string
  // 为 true 时展示「连带删除账号」勾选框
  cascade: boolean
  cascadeLabel?: string
  run: (cascade: boolean) => Promise<void>
}
const confirmState = shallowRef<Confirm | null>(null)
const confirmErr = ref('')
const cascadeChecked = ref(false)
const deleting = ref(false)

function askDeleteSystem(s: System) {
  cascadeChecked.value = false
  confirmErr.value = ''
  confirmState.value = {
    title: '删除系统',
    text: `确定删除系统「${s.name}」？`,
    cascade: s.accountCount > 0,
    cascadeLabel: `同时删除该系统下的 ${s.accountCount} 个账号`,
    run: async (cascade) => {
      await del(`/api/systems/${s.id}${cascade ? '?cascade=1' : ''}`)
      if (expanded.value === s.id) expanded.value = null
      delete accounts.value[s.id]
      await load()
      toast('已删除')
    },
  }
}

function askDeleteAccount(a: Account) {
  cascadeChecked.value = false
  confirmErr.value = ''
  confirmState.value = {
    title: '删除账号',
    text: `确定删除账号「${a.username}」？`,
    cascade: false,
    run: async () => {
      await del(`/api/accounts/${a.id}`)
      delete revealed.value[a.id]
      await Promise.all([loadAccounts(a.systemId), load()])
      toast('已删除')
    },
  }
}

async function runConfirm() {
  const c = confirmState.value
  if (!c) return
  deleting.value = true
  confirmErr.value = ''
  try {
    await c.run(cascadeChecked.value)
    confirmState.value = null
  } catch (e) {
    // 409：仍有账号但未勾选连带删除 → 展示勾选框让用户重选
    if (e instanceof ApiError && e.status === 409) confirmState.value = { ...c, cascade: true }
    confirmErr.value = errorText(e) ?? ''
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div>
    <div class="toolbar">
      <input v-model="keyword" class="input" placeholder="搜索系统名称" @input="load()" />
      <select v-model="env" class="input">
        <option value="">全部环境</option>
        <option v-for="e in SYSTEM_ENVS" :key="e" :value="e">{{ e }}</option>
      </select>
      <span class="spacer"></span>
      <button class="btn primary" @click="openCreateSystem">新建系统</button>
    </div>

    <p v-if="loading" class="loading">加载中…</p>
    <table v-else-if="filtered.length" class="table">
      <thead>
        <tr>
          <th>名称</th>
          <th>地址</th>
          <th>环境</th>
          <th>分类</th>
          <th>账号数</th>
          <th>操作</th>
        </tr>
      </thead>
      <tbody>
        <template v-for="s in filtered" :key="s.id">
          <tr class="row" :class="{ expanded: expanded === s.id }" @click="toggle(s)">
            <td>{{ s.name }}</td>
            <td>
              <a v-if="safeUrl(s.url)" :href="safeUrl(s.url)" target="_blank" rel="noopener noreferrer" @click.stop>{{ s.url }}</a>
              <template v-else>{{ s.url }}</template>
            </td>
            <td><span class="tag">{{ s.env }}</span></td>
            <td>{{ s.category || '—' }}</td>
            <td>{{ s.accountCount }}</td>
            <td class="actions">
              <button class="link" @click.stop="openEditSystem(s)">编辑</button>
              <button class="link danger" @click.stop="askDeleteSystem(s)">删除</button>
            </td>
          </tr>
          <tr v-if="expanded === s.id" class="sub">
            <td colspan="6">
              <div class="accounts">
                <div class="accounts-head">
                  <span>{{ s.name }} 的账号</span>
                  <button class="btn small primary" @click="openCreateAccount(s)">新建账号</button>
                </div>
                <p v-if="!accounts[s.id]" class="muted">加载中…</p>
                <p v-else-if="!accounts[s.id]?.length" class="muted">该系统下还没有账号，点击「新建账号」添加。</p>
                <ul v-else class="account-list">
                  <li v-for="a in accounts[s.id] ?? []" :key="a.id">
                    <span class="username">
                      <span v-if="a.favorite" class="favorite" title="常用">★</span>
                      {{ a.username }}
                    </span>
                    <code v-if="revealed[a.id]" class="plain">{{ revealed[a.id] }}</code>
                    <code v-else class="masked">{{ a.password }}</code>
                    <span class="actions">
                      <button class="link" @click="toggleReveal(a)">{{ revealed[a.id] ? '隐藏' : '查看' }}</button>
                      <button class="link" @click="copyPassword(a)">复制</button>
                      <button class="link" @click="openEditAccount(a)">编辑</button>
                      <button class="link danger" @click="askDeleteAccount(a)">删除</button>
                    </span>
                    <span v-if="a.remark" class="muted remark">{{ a.remark }}</span>
                  </li>
                </ul>
              </div>
            </td>
          </tr>
        </template>
      </tbody>
    </table>
    <div v-else class="empty">
      <span>{{ keyword || env ? '没有匹配的系统' : '还没有系统，先添加一个吧' }}</span>
      <button class="btn primary" @click="openCreateSystem">新建系统</button>
    </div>

    <Modal
      v-if="sysModal"
      :title="sysModal.mode === 'create' ? '新建系统' : '编辑系统'"
      :busy="saving"
      @close="sysModal = null"
      @submit="saveSystem"
    >
      <div class="field">
        <label>名称 *</label>
        <input v-model="sysForm.name" class="input" required maxlength="64" />
      </div>
      <div class="field">
        <label>地址</label>
        <input v-model="sysForm.url" class="input" maxlength="255" placeholder="https://" />
      </div>
      <div class="field-row">
        <div class="field">
          <label>环境 *</label>
          <select v-model="sysForm.env" class="input">
            <option v-for="e in SYSTEM_ENVS" :key="e" :value="e">{{ e }}</option>
          </select>
        </div>
        <div class="field">
          <label>分类</label>
          <input v-model="sysForm.category" class="input" maxlength="32" />
        </div>
      </div>
      <div class="field">
        <label>备注</label>
        <textarea v-model="sysForm.remark" class="input" rows="3" maxlength="500"></textarea>
      </div>
      <p v-if="sysErr" class="error-text hint">{{ sysErr }}</p>
    </Modal>

    <Modal
      v-if="acctModal"
      :title="`${acctModal.mode === 'create' ? '新建账号' : '编辑账号'} · ${systemName}`"
      :busy="saving"
      @close="acctModal = null"
      @submit="saveAccount"
    >
      <div class="field">
        <label>用户名 *</label>
        <input v-model="acctForm.username" class="input" required maxlength="128" autocomplete="off" />
      </div>
      <div class="field">
        <label>密码 {{ acctModal.mode === 'edit' ? '（留空则不修改）' : '*' }}</label>
        <input
          v-model="acctForm.password"
          class="input"
          :required="acctModal.mode === 'create'"
          type="password"
          autocomplete="new-password"
        />
      </div>
      <div class="field">
        <label>备注</label>
        <textarea v-model="acctForm.remark" class="input" rows="2" maxlength="500"></textarea>
      </div>
      <label class="toggle"><input v-model="acctForm.favorite" type="checkbox" /> 常用账号</label>
      <p v-if="acctErr" class="error-text hint">{{ acctErr }}</p>
    </Modal>

    <Modal
      v-if="confirmState"
      :title="confirmState.title"
      submit-text="删除"
      danger
      :busy="deleting"
      @close="confirmState = null"
      @submit="runConfirm"
    >
      <p>{{ confirmState.text }}</p>
      <label v-if="confirmState.cascade" class="toggle">
        <input v-model="cascadeChecked" type="checkbox" />
        {{ confirmState.cascadeLabel }}
      </label>
      <p v-if="confirmErr" class="error-text hint">{{ confirmErr }}</p>
    </Modal>
  </div>
</template>
