<template>
  <section class="card space-y-4 p-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium text-gray-900 dark:text-white">{{ t('profile.wb.title') }}</h2>
      <span class="rounded-lg bg-primary-50 px-3 py-1 text-sm font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
        {{ t('profile.wb.points') }} · {{ points ?? '—' }}
      </span>
    </div>
    <button v-if="loadFailed" type="button" class="text-sm underline" @click="load">
      {{ t('profile.wb.retry') }}
    </button>
    <div v-if="notice" role="status" class="text-sm font-medium"
         :class="notice === 'success' ? 'text-emerald-600' : 'text-amber-600'">
      {{ t('profile.wb.' + notice) }}
    </div>
    <fieldset :disabled="busy">
      <WorkBuddyFields v-model:uid="uid" v-model:enterprise="enterprise" v-model:login="login"
                       region="cn" active contribution @authorized="submit" />
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { WorkBuddyLogin } from '@/api/admin/cnProviders'
import { contributeWorkBuddy, getContributionPoints } from '@/api/workbuddy'
import WorkBuddyFields from '@/components/account/WorkBuddyFields.vue'

const { t } = useI18n()
const busy = ref(false)
const uid = ref('')
const enterprise = ref('')
const login = ref<WorkBuddyLogin>()
const points = ref<number>()
const loadFailed = ref(false)
const notice = ref('')
let version = 0

async function load() {
  const current = ++version
  try {
    const total = await getContributionPoints()
    if (current === version) {
      points.value = total
      loadFailed.value = false
    }
  } catch {
    if (current === version) loadFailed.value = true
  }
}
onMounted(load)

async function submit() {
  if (!login.value || busy.value) return
  busy.value = true
  try {
    const awarded = await contributeWorkBuddy(login.value.session_id)
    notice.value = awarded === 1 ? 'success' : 'failed'
  } catch (error) {
    const reason = (error as { reason?: string })?.reason
    notice.value = reason === 'WORKBUDDY_DUPLICATE' ? 'duplicate' :
      reason === 'WORKBUDDY_UNVERIFIED_POOL' ? 'unknown' : 'failed'
  } finally {
    busy.value = false
    login.value = undefined
    void load()
  }
}
</script>
