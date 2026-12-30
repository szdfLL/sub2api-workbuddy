<template>
  <BaseDialog :show="true" :title="t(key + 'title')" @close="!busy && emit('close')">
    <form v-if="rules" id="risk-record-form" class="space-y-4" @submit.prevent="request('save')">
      <label class="flex items-center gap-2 font-medium">
        <input v-model="rules.enabled" type="checkbox" />
        {{ t(key + 'enabled') }}
      </label>
      <p class="text-sm text-gray-500">{{ t(key + 'hint') }}</p>
      <div class="grid gap-3 sm:grid-cols-3">
        <label v-for="field in fields" :key="field.name" class="text-sm">
          {{ t(key + field.name) }}
          <input v-model.number="rules[field.name]" class="input mt-1" type="number" required min="1" :max="field.max" />
          <small class="text-gray-500">1 – {{ field.max }}</small>
        </label>
      </div>
      <label class="block text-sm">
        {{ t(key + 'description') }}
        <textarea v-model="rules.description" class="input mt-1" rows="4" maxlength="1000"></textarea>
      </label>
      <div class="space-y-2 rounded-lg bg-gray-50 p-3 text-sm dark:bg-gray-800">
        <strong>{{ t(key + 'preview') }}</strong>
        <p>{{ rules.enabled ? t('keys.riskNotice', { days: rules.days }) : t('keys.riskOff') }}</p>
        <p class="whitespace-pre-wrap break-words">{{ rules.description }}</p>
      </div>
    </form>
    <p v-if="message" class="mt-2 text-sm" role="status">{{ t(key + message) }}</p>
    <template #footer>
      <button v-if="!rules" class="btn btn-secondary" :disabled="busy" @click="request('load')">{{ t('common.refresh') }}</button>
      <template v-else>
        <button class="btn btn-secondary" type="button" :disabled="busy || dirty" @click="cleanup">{{ t(key + 'cleanup') }}</button>
        <button class="btn btn-primary" form="risk-record-form" type="submit" :disabled="busy || !dirty">{{ t('common.save') }}</button>
      </template>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import BaseDialog from '@/components/common/BaseDialog.vue'

interface Rules {
  enabled: boolean
  days: number
  max_kb: number
  list_limit: number
  description: string
}

const emit = defineEmits(['close'])
const { t } = useI18n()
const key = 'admin.riskControl.record.'
const path = '/admin/risk-control/record-rules'
const fields = [{ name: 'days', max: 90 }, { name: 'max_kb', max: 64 }, { name: 'list_limit', max: 200 }] as const
const rules = ref<Rules>()
const saved = ref('')
const dirty = computed(() => saved.value !== JSON.stringify(rules.value))
const busy = ref(false)
const message = ref('')

function cleanup() {
  if (window.confirm(t(key + 'confirm'))) void request('cleanup')
}

async function request(action: 'load' | 'save' | 'cleanup') {
  if (busy.value) return
  busy.value = true
  message.value = ''
  try {
    const result = action === 'save' ? await apiClient.put<Rules>(path, rules.value)
      : action === 'cleanup' ? await apiClient.post<Rules>(path + '/cleanup')
      : await apiClient.get<Rules>(path)
    rules.value = result.data
    saved.value = JSON.stringify(result.data)
    message.value = action === 'save' ? 'saved' : action === 'cleanup' ? 'cleaned' : ''
  } catch {
    message.value = 'error'
  } finally {
    busy.value = false
  }
}
onMounted(() => request('load'))
</script>
