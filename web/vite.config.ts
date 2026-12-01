import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// 开发态：Vite 38418，/api 代理到 Go 38417；Cookie 同属 localhost 可跨端口共享。
export default defineConfig({
  plugins: [vue()],
  server: {
    port: 38418,
    strictPort: true,
    proxy: {
      '/api': 'http://127.0.0.1:38417',
    },
  },
})
