<script setup lang="ts" vapor>
import { toastMessage } from '../toast'
</script>

<template>
  <div v-if="toastMessage" class="toast" role="status">{{ toastMessage }}</div>
</template>
