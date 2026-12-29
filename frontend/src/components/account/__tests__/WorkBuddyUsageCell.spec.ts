import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import WorkBuddyUsageCell from '../WorkBuddyUsageCell.vue'
import type { Account } from '@/types'
import { workBuddyAction } from '@/api/admin/cnProviders'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/api/admin/cnProviders', () => ({ workBuddyAction: vi.fn() }))

describe('WorkBuddyUsageCell', () => {
  beforeEach(() => vi.resetAllMocks())

  it('renders cached credits without polling and checks in on demand', async () => {
    const account = {
      id: 19, credentials_status: { has_refresh_token: true },
      extra: { workbuddy_usage: { credits: { remaining: 15, total: 20 } } }
    } as unknown as Account
    const wrapper = mount(WorkBuddyUsageCell, { props: { account } })
    expect(wrapper.text()).toContain('15 / 20')
    expect(workBuddyAction).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="workbuddy-refresh"]').exists()).toBe(true)
    vi.mocked(workBuddyAction).mockResolvedValue({ checkin: { day: '2026-01-01', status: 'claimed', reward: 3 } })
    await wrapper.get('[data-testid="workbuddy-checkin"]').trigger('click')
    await flushPromises()
    expect(workBuddyAction).toHaveBeenCalledWith(19, 'checkin')
    expect(wrapper.text()).toContain('+3')
    await wrapper.setProps({ account: { id: 23 } as Account })
    expect(wrapper.text()).not.toContain('+3')
  })

  it('hides unavailable actions and displays upstream errors', async () => {
    const account = { id: 1, credentials: { workbuddy_enterprise_id: 'org' } } as Account
    const wrapper = mount(WorkBuddyUsageCell, { props: { account } })
    expect(wrapper.findAll('button')).toHaveLength(1)
    vi.mocked(workBuddyAction).mockResolvedValue({ balance_error: 'invalid response' })
    await wrapper.get('[data-testid="workbuddy-usage"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('invalid response')
  })
})
