<template>
  <section class="card space-y-4 p-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="text-lg font-medium text-gray-900 dark:text-white">{{ t('profile.wb.title') }}</h2>
      <span class="rounded-lg bg-primary-50 px-3 py-1 text-sm font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
        {{ t('profile.wb.points') }} · {{ points ?? '—' }}
      </span>
    </div>
    <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('profile.wb.rule') }}</p>
    <button v-if="loadFailed" type="button" class="text-sm underline" @click="load">
      {{ t('profile.wb.retry') }}
    </button>
    <div v-if="notice" role="status" class="text-sm font-medium"
         :class="notice === 'success' ? 'text-emerald-600' : 'text-amber-600'">
      {{ t('profile.wb.' + notice) }}
    </div>
    <button v-if="!open" type="button" class="btn btn-secondary" data-testid="wb-add" @click="begin">
      {{ t('profile.wb.add') }}
    </button>
    <fieldset v-else :disabled="busy" class="space-y-4">
      <div class="flex flex-wrap gap-4">
        <label v-for="value in ['cn', 'global']" :key="value" class="flex items-center gap-2 text-sm">
          <input v-model="region" type="radio" :value="value" @change="consent = false" />
          {{ t('admin.accounts.workbuddy.' + value) }}
        </label>
      </div>
      <WorkBuddyFields v-model:uid="uid" v-model:enterprise="enterprise" v-model:login="login"
                       :region="region" active contribution @authorized="consent = false" />
      <label v-if="login" class="flex items-start gap-2 text-sm">
        <input v-model="consent" type="checkbox" class="mt-1" />
        {{ t('profile.wb.consent') }}
      </label>
      <div class="flex flex-wrap gap-3">
        <button v-if="login" class="btn btn-primary" type="button" :disabled="!consent || busy"
                data-testid="wb-submit" @click="submit">
          {{ busy ? '…' : t('profile.wb.submit') }}
        </button>
        <button type="button" class="btn btn-secondary" @click="close">{{ t('profile.wb.close') }}</button>
      </div>
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { WorkBuddyLogin } from '@/api/admin/cnProviders'
import { contributionLogin, contributeWorkBuddy, getContributionPoints } from '@/api/workbuddy'
import WorkBuddyFields from '@/components/account/WorkBuddyFields.vue'

const { t } = useI18n()
const open = ref(false)
const busy = ref(false)
const consent = ref(false)
const region = ref('cn')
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

function begin() {
  notice.value = ''
  uid.value = enterprise.value = ''
  consent.value = false
  open.value = true
}

function close() {
  if (login.value) void contributionLogin('cancel', { session_id: login.value.session_id }).catch(() => {})
  login.value = undefined
  open.value = false
}

async function submit() {
  if (!login.value || !consent.value || busy.value) return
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
    open.value = false
    void load()
  }
}
</script>
