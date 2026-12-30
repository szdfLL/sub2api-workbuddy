import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import UserModelDiscountModal from '../UserModelDiscountModal.vue'
import ModelDiscountCard from '@/components/user/profile/ModelDiscountCard.vue'
import { getModelDiscount, saveModelDiscount } from '@/api/modelDiscount'
import type { AdminUser } from '@/types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/api/modelDiscount', () => ({ getModelDiscount: vi.fn(), saveModelDiscount: vi.fn() }))

describe('per-user model discounts', () => {
  afterEach(() => vi.resetAllMocks())

  it('saves unique model names for the selected user and validates times', async () => {
    vi.mocked(getModelDiscount).mockResolvedValue({
      enabled: false, multiplier: 0.5, models: [], windows: [], active: false, timezone: 'Asia/Shanghai'
    })
    const wrapper = mount(UserModelDiscountModal, {
      props: { user: { id: 42, email: 'a@example.com' } as AdminUser },
      global: { stubs: { BaseDialog: { template: '<div><slot/><slot name="footer"/></div>' } } }
    })
    await flushPromises()
    expect(getModelDiscount).toHaveBeenCalledWith(42)
    await wrapper.get('input[type="checkbox"]').setValue(true)
    const save = wrapper.get('[data-testid="discount-save"]')
    expect(save.attributes('disabled')).toBeDefined()
    await wrapper.get('textarea').setValue('alpha, beta\nalpha')
    const times = wrapper.findAll('input[type="time"]')
    await times[0].setValue('08:00')
    expect(save.attributes('disabled')).toBeDefined()
    await times[0].setValue('22:00')
    expect(wrapper.text()).toContain('profile.discount.next')
    await save.trigger('click')
    expect(saveModelDiscount).toHaveBeenCalledWith(42, {
      enabled: true, multiplier: 0.5, windows: [{ start: '22:00', end: '08:00' }], models: ['alpha', 'beta']
    })
    wrapper.unmount()
  })

  it('only loads the signed-in user policy and renders it read-only', async () => {
    vi.mocked(getModelDiscount).mockResolvedValue({
      enabled: true, multiplier: 0.4, windows: [{ start: '23:00', end: '02:00' }],
      active: true, timezone: 'Asia/Shanghai', models: ['sample-model']
    })
    const wrapper = mount(ModelDiscountCard)
    await flushPromises()
    expect(getModelDiscount).toHaveBeenCalledWith()
    for (const value of ['profile.discount.active', 'Asia/Shanghai', '23:00', '02:00', '×0.4', 'sample-model']) {
      expect(wrapper.text()).toContain(value)
    }
    expect(wrapper.find('input').exists()).toBe(false)
    wrapper.unmount()
  })
})
