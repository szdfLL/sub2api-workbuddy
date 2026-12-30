<template>
  <div class="space-y-2">
    <div v-if="contribution" class="flex flex-wrap gap-3">
      <template v-if="pending">
        <a v-if="blocked" :href="pending.auth_url" target="_blank" rel="noopener noreferrer"
           class="btn btn-primary">{{ t('admin.accounts.workbuddy.open') }}</a>
        <button type="button" class="btn btn-secondary" @click="reset">{{ t('profile.wb.cancel') }}</button>
      </template>
      <button v-for="area in pending ? [] : ['cn', 'global']" :key="area" type="button"
              class="btn btn-primary" :disabled="starting || !!login" :data-testid="'wb-start-' + area"
              @click="start(area)">
        {{ t('admin.accounts.workbuddy.' + area) }} · {{ t('profile.wb.add') }}
      </button>
      <p v-if="failed" role="alert" class="text-red-600">{{ t('admin.accounts.workbuddy.loginError') }}</p>
    </div>
    <div v-else class="space-y-2 rounded-lg border border-gray-200 p-3 text-sm dark:border-dark-600">
      <div v-if="login" class="text-emerald-600" role="status">
        {{ t('admin.accounts.workbuddy.authorized') }} · {{ login.nickname || login.uid }}
      </div>
      <template v-else-if="pending">
        <a :href="pending.auth_url" target="_blank" rel="noopener noreferrer"
           class="font-medium text-primary-600 underline" data-testid="wb-open">
          {{ t('admin.accounts.workbuddy.open') }}
        </a>
        <p class="input-hint" role="status">{{ t('admin.accounts.workbuddy.waiting') }}</p>
      </template>
      <button v-else type="button" class="btn btn-secondary" :disabled="starting"
              data-testid="wb-start" @click="start()">
        {{ starting ? '…' : t('admin.accounts.workbuddy.start') }}
      </button>
      <button v-if="pending || login" type="button" class="block text-xs underline" @click="reset">
        {{ t('admin.accounts.workbuddy.cancel') }}
      </button>
      <p v-if="failed" role="alert" class="text-red-600">{{ t('admin.accounts.workbuddy.loginError') }}</p>
    </div>
    <p v-if="!login && !contribution" class="input-hint">{{ t('admin.accounts.workbuddy.hint') }}</p>
    <div v-if="!contribution" class="grid gap-4 sm:grid-cols-2">
      <label class="input-label">
        {{ t('admin.accounts.workbuddy.uid') }}
        <input v-model.trim="uid" :readonly="!!login" class="input mt-1" autocomplete="off" data-testid="workbuddy-uid" />
      </label>
      <label class="input-label">
        {{ t('admin.accounts.workbuddy.enterprise') }}
        <input v-model.trim="enterprise" :readonly="!!login" class="input mt-1" autocomplete="off" data-testid="workbuddy-enterprise" />
      </label>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { onBeforeUnmount, ref, watch } from 'vue'
import { workBuddyLogin as adminLogin, type WorkBuddyLogin } from '@/api/admin/cnProviders'
import { contributionLogin } from '@/api/workbuddy'

const { t } = useI18n()
const uid = defineModel<string>('uid', { required: true })
const enterprise = defineModel<string>('enterprise', { required: true })
const login = defineModel<WorkBuddyLogin>('login')
const props = defineProps<{ region: string; active: boolean; accountId?: number; proxyId?: number | null; contribution?: boolean }>()
const workBuddyLogin = props.contribution ? contributionLogin : adminLogin
const emit = defineEmits<{ authorized: [] }>()
const pending = ref<WorkBuddyLogin>()
const blocked = ref(false)
const starting = ref(false)
const failed = ref(false)
let generation = 0
let timer: ReturnType<typeof setTimeout> | undefined
let previous: [string, string] = ['', '']

function cancel(id: string) {
  void workBuddyLogin('cancel', { session_id: id }).catch(() => {})
}

function reset() {
  generation++
  clearTimeout(timer)
  const id = pending.value?.session_id || login.value?.session_id
  if (id) cancel(id)
  if (login.value) {
    uid.value = previous[0]
    enterprise.value = previous[1]
    login.value = undefined
  }
  pending.value = undefined
  failed.value = false
  starting.value = false
}

async function start(region = props.region) {
  if (starting.value || pending.value || login.value) return
  const popup = props.contribution ? window.open('about:blank', '_blank') : null
  if (popup) popup.opener = null
  blocked.value = !popup
  const current = ++generation
  starting.value = true
  failed.value = false
  try {
    const result = await workBuddyLogin('start', {
      region, account_id: props.accountId, proxy_id: props.proxyId || null
    })
    if (generation !== current || !result.auth_url) {
      popup?.close()
      if (generation === current) failed.value = true
      return cancel(result.session_id)
    }
    if (popup && !popup.closed) popup.location.replace(result.auth_url)
    else blocked.value = true
    pending.value = result
    timer = setTimeout(() => poll(current, result.session_id), 3000)
  } catch {
    popup?.close()
    if (generation === current) failed.value = true
  } finally {
    if (generation === current) starting.value = false
  }
}

async function poll(current: number, id: string) {
  try {
    const result = await workBuddyLogin('poll', { session_id: id })
    if (current !== generation) return
    if (!result.uid) {
      timer = setTimeout(() => poll(current, id), 3000)
      return
    }
    previous = [uid.value, enterprise.value]
    uid.value = result.uid
    enterprise.value = result.enterprise_id || ''
    pending.value = undefined
    login.value = result
    emit('authorized')
  } catch {
    if (current !== generation) return
    reset()
    failed.value = true
  }
}

watch(() => [props.region, props.proxyId, props.accountId, props.active], reset)
onBeforeUnmount(() => {
  generation++
  clearTimeout(timer)
  if (pending.value) cancel(pending.value.session_id)
})
</script>
