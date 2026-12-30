<template>
  <div class="space-y-3 rounded-lg border border-gray-200 p-3 dark:border-dark-600">
    <label v-if="!authorized" class="input-label">
      Refresh Token
      <input
        v-model.trim="refreshToken"
        autocomplete="new-password"
        type="password"
        data-testid="workbuddy-refresh-token"
        class="input mt-1 font-mono"
        :placeholder="hasToken ? t('admin.accounts.leaveEmptyToKeep') : t('admin.accounts.workbuddy.optional')"
      />
    </label>
    <label v-if="!authorized && hasToken && !refreshToken" class="flex items-center gap-2 text-sm">
      <input v-model="removeToken" type="checkbox" />
      {{ t('admin.accounts.workbuddy.remove') }}
    </label>
    <label class="flex items-center gap-2 text-sm">
      <input v-model="autoRefresh" type="checkbox" :disabled="!canRefresh" data-testid="workbuddy-auto-refresh" />
      {{ t('admin.accounts.workbuddy.autoRefresh') }}
    </label>
    <label v-if="!enterprise" class="flex items-center gap-2 text-sm">
      <input v-model="autoCheckin" type="checkbox" data-testid="workbuddy-auto-checkin" />
      {{ t('admin.accounts.workbuddy.autoCheckin') }}
    </label>
    <label class="flex items-center gap-2 text-sm">
      <input v-model="autoBalance" type="checkbox" data-testid="workbuddy-auto-balance" />
      {{ t('admin.accounts.workbuddy.autoBalance') }}
    </label>
    <p class="input-hint">{{ t('admin.accounts.workbuddy.scheduleHint') }}</p>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const props = defineProps<{ hasToken?: boolean; authorized?: boolean; enterprise: string }>()
const refreshToken = defineModel<string>('refreshToken', { required: true })
const removeToken = defineModel<boolean>('removeToken', { required: true })
const autoRefresh = defineModel<boolean>('autoRefresh', { required: true })
const autoBalance = defineModel<boolean>('autoBalance', { required: true })
const autoCheckin = defineModel<boolean>('autoCheckin', { required: true })
const canRefresh = computed(() => !!refreshToken.value || (props.hasToken && !removeToken.value))
watch(canRefresh, enabled => {
  if (!enabled) autoRefresh.value = false
})
</script>
