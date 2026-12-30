<template>
  <BaseDialog :show="true" :title="t('admin.users.riskReview') + ' · ' + user.email" width="wide" @close="emit('close')">
    <div class="space-y-3">
      <p v-if="review" class="text-sm text-gray-500">
        {{ t('admin.users.riskScope', { days: review.rules.days, count: review.rules.list_limit }) }}
        {{ review.rules.enabled ? '' : t('admin.riskControl.record.off') }}
      </p>
      <p v-if="review?.rules.description" class="whitespace-pre-wrap break-words">{{ review.rules.description }}</p>
      <div class="flex gap-3">
        <button v-if="review" type="button" class="btn btn-secondary" :disabled="busy" @click="load(!review.marked)">
          {{ t(review.marked ? 'admin.users.unmarkRisk' : 'admin.users.markRisk') }}
        </button>
        <button type="button" class="btn btn-secondary" :disabled="busy" @click="load()">{{ t('common.refresh') }}</button>
      </div>
      <p v-if="failed" role="alert" class="text-red-600">{{ t('admin.users.riskError') }}</p>
      <p v-else-if="review && !review.requests.length">{{ t('admin.users.riskEmpty') }}</p>
      <article v-for="(item, i) in review?.requests" :key="i" class="border-t py-3">
        <div class="text-xs text-gray-500">{{ new Date(item.created_at).toLocaleString() }} · {{ item.model }}</div>
        <p class="mt-2 whitespace-pre-wrap break-all text-sm">{{ item.prompt }}</p>
      </article>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import BaseDialog from '@/components/common/BaseDialog.vue'

const props = defineProps<{ user: { id: number; email: string } }>()
const emit = defineEmits(['close'])
const { t } = useI18n()
interface Review {
  rules: { enabled: boolean; days: number; list_limit: number; description: string }
  marked: boolean
  requests: { created_at: string; model: string; prompt: string }[]
}
const review = ref<Review>()
const busy = ref(false)
const failed = ref(false)

async function load(marked?: boolean) {
  const url = '/admin/risk-control/users/' + props.user.id + '/review'
  busy.value = true
  failed.value = false
  try {
    const result = marked === undefined ? await apiClient.get<Review>(url) : await apiClient.put<Review>(url, { marked })
    review.value = result.data
  } catch {
    failed.value = true
    review.value = undefined
  } finally {
    busy.value = false
  }
}
onMounted(() => load())
</script>
