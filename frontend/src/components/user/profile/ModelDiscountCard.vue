<template>
  <section class="card space-y-4 p-6">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-lg font-medium">{{ t('profile.discount.title') }}</h2>
      <span v-if="policy?.enabled" class="rounded-full px-3 py-1 text-sm font-medium"
            :class="policy.active ? 'bg-emerald-100 text-emerald-800' : 'bg-gray-100 text-gray-700'">
        {{ t(policy.active ? 'profile.discount.active' : 'profile.discount.inactive') }} · ×{{ policy.multiplier }}
      </span>
    </div>
    <button v-if="failed" type="button" class="text-sm underline" @click="load">{{ t('profile.discount.retry') }}</button>
    <p v-else-if="!policy" class="text-sm">{{ t('common.loading') }}</p>
    <p v-else-if="!policy.enabled" class="text-sm text-gray-500">{{ t('profile.discount.none') }}</p>
    <template v-else>
      <div>
        <p class="mb-2 text-sm text-gray-500">{{ t('profile.discount.daily') }} · {{ policy.timezone }}</p>
        <div class="flex flex-wrap gap-2">
          <span v-for="(w, i) in policy.windows" :key="i" class="rounded-md bg-primary-50 px-3 py-1 text-sm tabular-nums text-primary-700 dark:bg-primary-900/40 dark:text-primary-200">
            {{ w.start }} – {{ w.end }} {{ w.end < w.start ? t('profile.discount.next') : '' }}
          </span>
        </div>
      </div>
      <div>
        <p class="mb-2 text-sm text-gray-500">{{ t('profile.discount.models') }}</p>
        <div class="flex flex-wrap gap-2">
          <code v-for="model in policy.models" :key="model" class="break-all rounded border px-2 py-1 text-xs">{{ model }}</code>
        </div>
      </div>
      <p class="text-sm text-gray-500">{{ t('profile.discount.rule', { factor: policy.multiplier }) }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getModelDiscount, type ModelDiscountView } from '@/api/modelDiscount'

const { t } = useI18n()
const policy = ref<ModelDiscountView>()
const failed = ref(false)
let timer: ReturnType<typeof setInterval> | undefined
let loading = false

async function load() {
  if (loading) return
  loading = true
  try {
    policy.value = await getModelDiscount()
    failed.value = false
  } catch {
    policy.value = undefined
    failed.value = true
  } finally {
    loading = false
  }
}
function refresh() {
  if (!document.hidden) void load()
}
onMounted(() => {
  void load()
  timer = setInterval(refresh, 60000)
  document.addEventListener('visibilitychange', refresh)
})
onBeforeUnmount(() => {
  clearInterval(timer)
  document.removeEventListener('visibilitychange', refresh)
})
</script>
