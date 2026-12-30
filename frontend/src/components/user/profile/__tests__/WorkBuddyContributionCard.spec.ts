import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import WorkBuddyContributionCard from '../WorkBuddyContributionCard.vue'
import { contributionLogin, contributeWorkBuddy, getContributionPoints } from '@/api/workbuddy'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (k: string) => k }) }))
vi.mock('@/api/admin/cnProviders', () => ({ workBuddyLogin: vi.fn() }))
vi.mock('@/api/workbuddy', () => ({
  contributionLogin: vi.fn(), contributeWorkBuddy: vi.fn(), getContributionPoints: vi.fn()
}))

describe('WorkBuddyContributionCard', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.resetAllMocks()
  })
  it.each(['success', 'duplicate'])('requires consent and reads server totals: %s', async outcome => {
    vi.useFakeTimers()
    const success = outcome === 'success'
    vi.mocked(getContributionPoints).mockResolvedValueOnce(2).mockResolvedValueOnce(success ? 3 : 2)
    vi.mocked(contributionLogin)
      .mockResolvedValueOnce({ session_id: 'ticket', auth_url: 'https://www.workbuddy.ai/', can_refresh: false })
      .mockResolvedValueOnce({ session_id: 'ticket', uid: '123', can_refresh: true })
    if (success) vi.mocked(contributeWorkBuddy).mockResolvedValueOnce(1)
    else vi.mocked(contributeWorkBuddy).mockRejectedValueOnce({ reason: 'WORKBUDDY_DUPLICATE' })
    const wrapper = mount(WorkBuddyContributionCard)
    await wrapper.get('[data-testid="wb-add"]').trigger('click')
    await wrapper.get('input[value="global"]').setValue()
    await wrapper.get('[data-testid="wb-start"]').trigger('click')
    await flushPromises()
    expect(contributionLogin).toHaveBeenCalledWith('start', expect.objectContaining({ region: 'global' }))
    await vi.advanceTimersByTimeAsync(3000)
    const submit = wrapper.get('[data-testid="wb-submit"]')
    expect(submit.attributes('disabled')).toBeDefined()
    expect(contributeWorkBuddy).not.toHaveBeenCalled()
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await submit.trigger('click')
    await flushPromises()
    expect(contributeWorkBuddy).toHaveBeenCalledWith('ticket')
    expect(wrapper.text()).toContain('profile.wb.' + outcome)
    expect(wrapper.text()).toContain('profile.wb.points · ' + (success ? 3 : 2))
  })
})
