<template>
  <BaseDialog :show="true" :title="t('profile.discount.title')" @close="close">
    <p class="mb-4 break-all text-sm font-medium">{{ user.email }}</p>
    <p v-if="failed" role="alert">{{ t('profile.discount.failed') }}</p>
    <p v-else-if="!policy">{{ t('common.loading') }}</p>
    <fieldset v-else class="space-y-5" :disabled="saving">
      <label class="flex items-center gap-2 text-sm font-medium">
        <input v-model="policy.enabled" type="checkbox" />
        {{ t('profile.discount.enable') }}
      </label>
      <div>
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <span class="text-sm font-medium">{{ t('profile.discount.daily') }} · {{ policy.timezone }}</span>
          <button class="btn btn-secondary btn-sm" type="button" :disabled="policy.windows.length >= 24"
                  @click="policy.windows.push({ start: '00:00', end: '08:00' })">
            + {{ t('profile.discount.add') }}
          </button>
        </div>
        <div v-for="(w, index) in policy.windows" :key="index" class="mb-2 flex flex-wrap items-center gap-2">
          <input v-model="w.start" class="input w-auto" type="time" :aria-label="t('profile.discount.start')" />
          <span>–</span>
          <input v-model="w.end" class="input w-auto" type="time" :aria-label="t('profile.discount.end')" />
          <span v-if="w.end < w.start" class="text-xs text-primary-600">{{ t('profile.discount.next') }}</span>
          <button type="button" class="text-sm text-red-600" @click="policy.windows.splice(index, 1)">
            {{ t('profile.discount.remove') }}
          </button>
        </div>
        <p class="input-hint">{{ t('profile.discount.timeHint') }}</p>
      </div>
      <label class="block text-sm font-medium">
        {{ t('profile.discount.models') }}
        <textarea v-model="modelText" class="input mt-2 font-mono" rows="4" placeholder="gpt-5.1&#10;deepseek-v4.1-flash" />
        <span class="input-hint">{{ t('profile.discount.modelHint') }}</span>
      </label>
      <label class="block text-sm font-medium">
        {{ t('profile.discount.factor') }}
        <input v-model.number="policy.multiplier" type="number" min="0.0001" max="1" step="any" class="input mt-2" />
        <span class="input-hint">{{ t('profile.discount.example') }}</span>
      </label>
      <p v-if="!valid" class="text-sm text-amber-600">{{ t('profile.discount.invalid') }}</p>
    </fieldset>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" :disabled="saving" @click="close">{{ t('common.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="!valid || saving" data-testid="discount-save" @click="save">
          {{ t('common.save') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { getModelDiscount, saveModelDiscount, type ModelDiscountView } from '@/api/modelDiscount'
import { useAppStore } from '@/stores/app'
import type { AdminUser } from '@/types'

const props = defineProps<{ user: AdminUser }>()
const emit = defineEmits<{ close: [] }>()
const { t } = useI18n()
const app = useAppStore()
const policy = ref<ModelDiscountView>()
const failed = ref(false)
const saving = ref(false)
const modelText = ref('')
const models = computed(() => [...new Set(modelText.value.split(/[\n,，]/).map(id => id.trim()).filter(Boolean))])
const valid = computed(() => {
  const p = policy.value
  if (!p || !(p.multiplier > 0 && p.multiplier <= 1)) return false
  if (p.enabled && (!p.windows.length || !models.value.length)) return false
  return models.value.length <= 200 && models.value.every(id => !id.includes('*') && id.length <= 256) &&
    p.windows.every(w => w.start && w.end && w.start !== w.end)
})

onMounted(async () => {
  try {
    const data = await getModelDiscount(props.user.id)
    modelText.value = data.models.join('\n')
    if (!data.windows.length) data.windows.push({ start: '00:00', end: '08:00' })
    policy.value = data
  } catch {
    failed.value = true
  }
})

function close() {
  if (!saving.value) emit('close')
}

async function save() {
  if (!policy.value || !valid.value || saving.value) return
  saving.value = true
  try {
    const { enabled, multiplier, windows } = policy.value
    await saveModelDiscount(props.user.id, { enabled, multiplier, windows, models: models.value })
    app.showSuccess(t('profile.discount.saved'))
    emit('close')
  } catch {
    app.showError(t('profile.discount.failed'))
  } finally {
    saving.value = false
  }
}
</script>
