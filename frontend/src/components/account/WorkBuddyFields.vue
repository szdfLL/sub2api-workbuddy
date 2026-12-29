<template>
  <div class="space-y-2">
    <p class="input-hint">{{ t('admin.accounts.workbuddy.hint') }}</p>
    <div class="grid gap-4 sm:grid-cols-2">
      <label class="input-label">
        {{ t('admin.accounts.workbuddy.uid') }}
        <input v-model.trim="uid" class="input mt-1" autocomplete="off" data-testid="workbuddy-uid" />
      </label>
      <label class="input-label">
        {{ t('admin.accounts.workbuddy.enterprise') }}
        <input v-model.trim="enterprise" class="input mt-1" autocomplete="off" data-testid="workbuddy-enterprise" />
      </label>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

const { t } = useI18n()
const uid = defineModel<string>('uid', { required: true })
const enterprise = defineModel<string>('enterprise', { required: true })
</script>
