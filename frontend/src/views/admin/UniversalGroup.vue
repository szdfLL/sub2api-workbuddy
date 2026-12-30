<template>
  <BaseDialog :show="true" :title="t(key + 'title')" width="wide" @close="!busy && emit('close')">
    <div class="space-y-3 text-sm">
      <p class="text-gray-500">{{ t(key + 'hint') }}</p>
      <p v-if="catalog?.unknown_accounts" class="text-amber-600">{{ t(key + 'unknown', { n: catalog.unknown_accounts }) }}</p>
      <p v-if="missing" class="text-amber-600">{{ t(key + 'missing', { n: missing }) }}</p>
      <div class="flex flex-wrap items-center gap-2">
        <input v-model="query" type="search" class="input flex-1" :placeholder="t(key + 'search')" />
        <button class="btn btn-secondary" :disabled="busy" @click="mark(true)">{{ t(key + 'all') }}</button>
        <button class="btn btn-secondary" :disabled="busy" @click="mark(false)">{{ t(key + 'none') }}</button>
      </div>
      <div class="max-h-[45vh] overflow-y-auto divide-y dark:divide-gray-700">
        <label v-for="item in filtered" :key="item.public_model" class="flex items-center gap-3 py-2 cursor-pointer">
          <input v-model="selected" type="checkbox" :value="item.public_model" :disabled="busy" />
          <code class="flex-1 break-all">{{ item.public_model }}</code>
          <small v-if="item.estimated" class="text-amber-600">{{ t(key + 'estimated') }}</small>
          <span class="text-gray-500">{{ item.platform }}</span>
        </label>
        <p v-if="!filtered.length && !busy">{{ t(key + 'empty') }}</p>
      </div>
    </div>
    <template #footer>
      <span class="mr-auto">{{ t(key + 'count', { n: selected.size }) }}</span>
      <button class="btn btn-secondary" :disabled="busy" @click="sync(false)">{{ t(key + 'refresh') }}</button>
      <button class="btn btn-primary" :disabled="busy || !selected.size" @click="sync(true)">{{ t(key + 'save') }}</button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { apiClient } from '@/api/client'
import { useAppStore } from '@/stores/app'

interface Catalog {
  group_id: number
  models: string[] | null
  unknown_accounts: number
  candidates: { public_model: string; platform: string; estimated: boolean }[]
}

const emit = defineEmits(['close', 'saved'])
const { t } = useI18n()
const app = useAppStore()
const key = 'admin.groups.universal.'
const catalog = ref<Catalog>()
const busy = ref(false)
const query = ref('')
const missing = ref(0)
const selected = ref(new Set<string>())
const filtered = computed(() => (catalog.value?.candidates ?? []).filter(item =>
  (item.platform + ' ' + item.public_model).toLowerCase().includes(query.value.trim().toLowerCase())
))

function mark(on: boolean) {
  for (const item of filtered.value) {
    if (on) selected.value.add(item.public_model)
    else selected.value.delete(item.public_model)
  }
}

async function sync(save: boolean) {
  busy.value = true
  const path = '/admin/groups/universal'
  try {
    if (save) {
      const { data } = await apiClient.put<Catalog>(path, {
        group_id: catalog.value?.group_id, models: [...selected.value]
      })
      app.showSuccess(t(key + 'done', { id: data.group_id }))
      emit('saved')
      emit('close')
      return
    }
    const { data } = await apiClient.get<Catalog>(path)
    catalog.value = data
    const available = new Set(data.candidates.map(item => item.public_model))
    const previous = data.models ?? []
    selected.value = data.group_id ? new Set(previous.filter(id => available.has(id))) : available
    missing.value = data.group_id ? previous.length - selected.value.size : 0
  } catch (error) {
    app.showError((error as { message?: string }).message || t(key + 'error'))
  } finally {
    busy.value = false
  }
}

onMounted(() => sync(false))
</script>
