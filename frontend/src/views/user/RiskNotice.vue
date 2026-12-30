<template>
  <div class="mb-2 space-y-1 text-xs text-gray-500">
    <p>{{ notice ? (notice.enabled ? t('keys.riskNotice', { days: notice.days }) : t('keys.riskOff')) : t('keys.riskFallback') }}</p>
    <p v-if="notice?.description" class="whitespace-pre-wrap break-words">{{ notice.description }}</p>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'

const { t } = useI18n()
const notice = ref<{ enabled: boolean; days: number; description: string }>()
onMounted(async () => {
  try {
    notice.value = (await apiClient.get('/user/risk-notice')).data
  } catch {
    // Keep the general disclosure without guessing the configured duration.
  }
})
</script>
