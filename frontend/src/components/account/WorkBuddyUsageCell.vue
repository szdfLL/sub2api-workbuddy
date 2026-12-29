<template>
  <div class="space-y-1 text-xs text-gray-600 dark:text-gray-300" @click.stop>
    <div v-if="state?.credits" class="font-medium tabular-nums">
      {{ label('credits') }}:
      {{ state.credits.unlimited ? '∞' : state.credits.remaining + ' / ' + state.credits.total }}
    </div>
    <div v-if="state?.checkin">
      {{ state.checkin.day }} · {{ label(state.checkin.status) }}
      <span v-if="state.checkin.reward"> +{{ state.checkin.reward }}</span>
    </div>
    <details v-if="state">
      <summary class="cursor-pointer">{{ state.nickname || state.uid || label('details') }}</summary>
      <div v-if="state.uid">UID: {{ state.uid }}</div>
      <template v-if="state.credits">
        <div>{{ state.credits.plan }} · {{ label('used') }}: {{ state.credits.used }}</div>
        <div v-if="state.credits.packages">{{ label('packages') }}: {{ state.credits.packages }}</div>
        <div v-if="state.credits.reset">{{ label('reset') }}: {{ state.credits.reset }}</div>
        <div>{{ label('asOf') }}: {{ date(state.credits.fetched_at) }}</div>
      </template>
      <div v-if="state.checkin">{{ label('days') }}: {{ state.checkin.streak ?? 0 }} / {{ state.checkin.cumulative ?? 0 }}</div>
      <div v-if="state.refreshed_at">{{ label('refreshed') }}: {{ date(state.refreshed_at) }}</div>
      <div v-if="state.token_expires_at">{{ label('expires') }}: {{ date(state.token_expires_at) }}</div>
    </details>
    <div v-if="error" class="max-w-60 whitespace-normal break-words text-amber-600" role="alert">
      {{ error }}
    </div>
    <div class="flex gap-2 text-primary-600 dark:text-primary-400">
      <button
        v-for="action in actions" :key="action" type="button"
        :disabled="!!busy" :data-testid="'workbuddy-' + action"
        class="hover:underline disabled:opacity-50" @click="run(action)"
      >
        {{ busy === action ? '…' : label(action) }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Account } from '@/types'
import { workBuddyAction, type WorkBuddyAction, type WorkBuddySnapshot } from '@/api/admin/cnProviders'

const props = defineProps<{ account: Account }>()
const { t } = useI18n()
const label = (key: string) => t('admin.accounts.workbuddy.' + key)
const date = (seconds: number) => new Date(seconds * 1000).toLocaleString()
const state = ref<WorkBuddySnapshot>()
const busy = ref<WorkBuddyAction>()
const failed = ref(false)
const actions = computed(() => {
  const list: WorkBuddyAction[] = ['usage']
  if (!props.account.credentials?.workbuddy_enterprise_id) list.push('checkin')
  if (props.account.credentials_status?.has_refresh_token) list.push('refresh')
  return list
})
const error = computed(() => {
  if (failed.value) return label('failed')
  const s = state.value
  return [s?.refresh_error, s?.profile_error, s?.checkin_error, s?.balance_error].filter(Boolean).join(' · ')
})
watch(() => props.account.id, () => {
  busy.value = undefined
  failed.value = false
})
watch([() => props.account.id, () => props.account.extra?.workbuddy_usage], ([, snapshot]) => {
  state.value = snapshot as WorkBuddySnapshot | undefined
}, { immediate: true })

async function run(action: WorkBuddyAction) {
  if (busy.value) return
  const id = props.account.id
  busy.value = action
  failed.value = false
  try {
    const result = await workBuddyAction(id, action)
    if (id === props.account.id) state.value = result
  } catch {
    if (id === props.account.id) failed.value = true
  } finally {
    if (id === props.account.id) busy.value = undefined
  }
}
</script>
