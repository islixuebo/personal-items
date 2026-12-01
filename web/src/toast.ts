import { ref } from 'vue'

// 全局 toast 状态：复制成功等轻提示，2 秒后自动消失。
const message = ref('')
let timer: ReturnType<typeof setTimeout> | undefined

export function toast(msg: string) {
  message.value = msg
  clearTimeout(timer)
  timer = setTimeout(() => (message.value = ''), 2000)
}

export const toastMessage = message
