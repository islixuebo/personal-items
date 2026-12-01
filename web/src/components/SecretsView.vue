<script setup lang="ts" vapor>
import { onMounted, ref, shallowRef } from 'vue'
import { del, errorText, post, put, request } from '../api'
import { toast } from '../toast'
import { SECRET_TYPES, type Secret, type SecretInput, type System } from '../types'
import Modal from './Modal.vue'

const EXPIRING_DAYS = 30

// ---- 列表：搜索 + 类型筛选 + 仅看即将到期 ----
const secrets = ref<Secret[]>([])
const systems = ref<System[]>([])
const loading = ref(true)
const keyword = ref('')
const type = ref('')
const expiringOnly = ref(false)
let seq = 0

async function load(initial = false) {
  if (initial) loading.value = true
  const my = ++seq
  const q = new URLSearchParams()
  if (keyword.value.trim()) q.set('keyword', keyword.value.trim())
  if (type.value) q.set('type', type.value)
  if (expiringOnly.value) q.set('expiring', String(EXPIRING_DAYS))
  const qs = q.toString()
  try {
    const items = await request<Secret[]>(`/api/secrets${qs ? `?${qs}` : ''}`)
    if (my === seq) secrets.value = items
  } catch (e) {
    showError(e)
  } finally {
    if (initial) loading.value = false
  }
}

onMounted(async () => {
  await load(true)
  try {
    systems.value = await request<System[]>('/api/systems')
  } catch (e) {
    showError(e)
  }
})

function showError(e: unknown) {
  const msg = errorText(e)
  if (msg) toast(msg)
}

function fmtDate(iso?: string) {
  if (!iso) return '—'
  const d = new Date(iso)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

// `<input type="date">` 的 YYYY-MM-DD 转 RFC3339：取当天 23:59:59 本地时间
function dateToRfc3339(date: string) {
  return date ? new Date(`${date}T23:59:59`).toISOString() : ''
}

function statusOf(s: Secret) {
  if (s.expired) return { cls: 'expired', text: '已过期' }
  if (s.expiringSoon) return { cls: 'expiring', text: `${EXPIRING_DAYS} 天内到期` }
  return { cls: 'ok', text: s.expiresAt ? '有效' : '长期有效' }
}

function linkedSystem(s: Secret) {
  return s.systemId ? (systems.value.find((x) => x.id === s.systemId)?.name ?? '') : ''
}

// ---- 查看 / 复制 ----
const revealed = ref<Record<string, string>>({})

async function toggleReveal(s: Secret) {
  if (revealed.value[s.id]) {
    delete revealed.value[s.id]
    return
  }
  try {
    revealed.value[s.id] = (await request<{ value: string }>(`/api/secrets/${s.id}/reveal`)).value
  } catch (e) {
    showError(e)
  }
}

async function copyValue(s: Secret) {
  try {
    const { value } = await request<{ value: string }>(`/api/secrets/${s.id}/reveal`)
    await navigator.clipboard.writeText(value)
    toast('令牌已复制')
  } catch (e) {
    showError(e)
  }
}

// ---- 新建 / 编辑 ----
const emptyForm = (): SecretInput => ({ name: '', type: 'PAT', service: '', systemId: '', value: '', expiresAt: '', remark: '' })
const modal = shallowRef<{ mode: 'create' | 'edit'; id: string } | null>(null)
const form = ref<SecretInput>(emptyForm())
const err = ref('')
const saving = ref(false)

function openCreate() {
  form.value = emptyForm()
  err.value = ''
  modal.value = { mode: 'create', id: '' }
}

function openEdit(s: Secret) {
  form.value = {
    name: s.name,
    type: s.type,
    service: s.service,
    systemId: s.systemId ?? '',
    value: '',
    expiresAt: s.expiresAt ? fmtDate(s.expiresAt) : '',
    remark: s.remark,
  }
  err.value = ''
  modal.value = { mode: 'edit', id: s.id }
}

async function save() {
  const m = modal.value
  if (!m) return
  saving.value = true
  err.value = ''
  try {
    const body = { ...form.value, expiresAt: dateToRfc3339(form.value.expiresAt) }
    if (m.mode === 'create') await post('/api/secrets', body)
    else await put(`/api/secrets/${m.id}`, body)
    modal.value = null
    await load()
    toast('已保存')
  } catch (e) {
    err.value = errorText(e) ?? ''
  } finally {
    saving.value = false
  }
}

// ---- 删除确认 ----
const toDelete = shallowRef<Secret | null>(null)
const deleting = ref(false)
const deleteErr = ref('')

async function runDelete() {
  const s = toDelete.value
  if (!s) return
  deleting.value = true
  deleteErr.value = ''
  try {
    await del(`/api/secrets/${s.id}`)
    delete revealed.value[s.id]
    toDelete.value = null
    await load()
    toast('已删除')
  } catch (e) {
    deleteErr.value = errorText(e) ?? ''
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <div>
    <div class="toolbar">
      <input v-model="keyword" class="input" placeholder="搜索密钥名称" @input="load()" />
      <select v-model="type" class="input" @change="load()">
        <option value="">全部类型</option>
        <option v-for="t in SECRET_TYPES" :key="t" :value="t">{{ t }}</option>
      </select>
      <label class="toggle"><input v-model="expiringOnly" type="checkbox" @change="load()" /> 仅看即将到期</label>
      <span class="spacer"></span>
      <button class="btn primary" @click="openCreate">新建密钥</button>
    </div>

    <p v-if="loading" class="loading">加载中…</p>
    <table v-else-if="secrets.length" class="table">
      <thead>
        <tr>
          <th>名称</th>
          <th>类型</th>
          <th>服务</th>
          <th>到期</th>
          <th>状态</th>
          <th>操作</th>
        </tr>
      </thead>
      <tbody>
        <template v-for="s in secrets" :key="s.id">
          <tr>
            <td>{{ s.name }}</td>
            <td><span class="tag">{{ s.type }}</span></td>
            <td>
              {{ s.service || '—' }}
              <span v-if="linkedSystem(s)" class="muted">· {{ linkedSystem(s) }}</span>
            </td>
            <td>{{ fmtDate(s.expiresAt) }}</td>
            <td><span class="status" :class="statusOf(s).cls">{{ statusOf(s).text }}</span></td>
            <td class="actions">
              <button class="link" @click="toggleReveal(s)">{{ revealed[s.id] ? '隐藏' : '查看' }}</button>
              <button class="link" @click="copyValue(s)">复制</button>
              <button class="link" @click="openEdit(s)">编辑</button>
              <button class="link danger" @click="toDelete = s; deleteErr = ''">删除</button>
            </td>
          </tr>
          <tr v-if="revealed[s.id]" class="sub">
            <td colspan="6"><code class="plain">{{ revealed[s.id] }}</code></td>
          </tr>
        </template>
      </tbody>
    </table>
    <div v-else class="empty">
      <span>{{ keyword || type || expiringOnly ? '没有匹配的密钥' : '还没有密钥，先添加一个吧' }}</span>
      <button class="btn primary" @click="openCreate">新建密钥</button>
    </div>

    <Modal
      v-if="modal"
      :title="modal.mode === 'create' ? '新建密钥' : '编辑密钥'"
      :busy="saving"
      @close="modal = null"
      @submit="save"
    >
      <div class="field">
        <label>名称 *</label>
        <input v-model="form.name" class="input" required maxlength="64" />
      </div>
      <div class="field-row">
        <div class="field">
          <label>类型 *</label>
          <select v-model="form.type" class="input">
            <option v-for="t in SECRET_TYPES" :key="t" :value="t">{{ t }}</option>
          </select>
        </div>
        <div class="field">
          <label>服务</label>
          <input v-model="form.service" class="input" maxlength="64" placeholder="如 GitHub、DeepSeek" />
        </div>
      </div>
      <div class="field">
        <label>关联系统（可选）</label>
        <select v-model="form.systemId" class="input">
          <option value="">不关联</option>
          <option v-for="s in systems" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </div>
      <div class="field">
        <label>令牌 {{ modal.mode === 'edit' ? '（留空则不修改）' : '*' }}</label>
        <input
          v-model="form.value"
          class="input"
          :required="modal.mode === 'create'"
          type="password"
          autocomplete="new-password"
        />
      </div>
      <div class="field">
        <label>到期日（可选）</label>
        <input v-model="form.expiresAt" class="input" type="date" />
      </div>
      <div class="field">
        <label>备注</label>
        <textarea v-model="form.remark" class="input" rows="2" maxlength="500"></textarea>
      </div>
      <p v-if="err" class="error-text hint">{{ err }}</p>
    </Modal>

    <Modal v-if="toDelete" title="删除密钥" submit-text="删除" danger :busy="deleting" @close="toDelete = null" @submit="runDelete">
      <p>确定删除密钥「{{ toDelete.name }}」？</p>
      <p v-if="deleteErr" class="error-text hint">{{ deleteErr }}</p>
    </Modal>
  </div>
</template>
