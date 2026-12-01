<script setup lang="ts" vapor>
import { onMounted, onUnmounted } from 'vue'

// 通用模态框：默认插槽放表单内容，submit 事件由表单提交（回车或点确认）触发；danger 用于删除确认。
const props = defineProps<{ title: string; submitText?: string; busy?: boolean; danger?: boolean }>()
const emit = defineEmits<{ close: []; submit: [] }>()

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape' && !props.busy) emit('close')
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div class="modal-mask" @click.self="!busy && emit('close')">
    <div class="modal" role="dialog" aria-modal="true" :aria-label="title">
      <header>
        <h3>{{ title }}</h3>
        <button type="button" class="icon-btn" aria-label="关闭" @click="emit('close')">✕</button>
      </header>
      <form @submit.prevent="emit('submit')">
        <div class="modal-body">
          <slot />
        </div>
        <footer>
          <button type="button" class="btn" :disabled="busy" @click="emit('close')">取消</button>
          <button type="submit" class="btn" :class="danger ? 'danger' : 'primary'" :disabled="busy">{{ submitText || '保存' }}</button>
        </footer>
      </form>
    </div>
  </div>
</template>
