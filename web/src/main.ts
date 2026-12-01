import { createVaporApp } from 'vue'
import App from './App.vue'
import './styles.css'

// 全部 SFC 均为 <script setup vapor>，直接用 Vapor 应用挂载（无需 VDOM interop）。
createVaporApp(App).mount('#app')
