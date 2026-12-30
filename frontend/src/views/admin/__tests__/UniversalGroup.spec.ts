import { flushPromises, mount } from '@vue/test-utils'
import { expect, it, vi } from 'vitest'
import UniversalGroup from '../UniversalGroup.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

it('keeps saved aliases and submits only selected models across search filters', async () => {
  api.get.mockResolvedValue({ data: {
    group_id: 4, models: ['WB_a', 'obsolete'], candidates: [
      { public_model: 'WB_a', platform: 'workbuddy' }, { public_model: 'DS_a', platform: 'deepseek' }
    ]
  } })
  api.put.mockResolvedValue({ data: { group_id: 4 } })
  const wrapper = mount(UniversalGroup, { global: { stubs: {
    BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' }
  } } })
  await flushPromises()
  expect(wrapper.findAll<HTMLInputElement>('input[type=checkbox]').map(i => i.element.checked)).toEqual([true, false])
  await wrapper.get('input[type=search]').setValue('deepseek')
  await wrapper.findAll('button')[0].trigger('click')
  await wrapper.get('button.btn-primary').trigger('click')
  await flushPromises()
  expect(api.put).toHaveBeenCalledWith('/admin/groups/universal', { group_id: 4, models: ['WB_a', 'DS_a'] })
  expect(wrapper.emitted('saved')).toHaveLength(1)
})
