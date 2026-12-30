import { apiClient } from './client'
import type { WorkBuddyLogin } from './admin/cnProviders'

export async function contributionLogin(action: 'start' | 'poll' | 'cancel', input: {
  region?: string
  session_id?: string
}): Promise<WorkBuddyLogin> {
  const { data } = await apiClient.post<WorkBuddyLogin>('/user/workbuddy/login/' + action, {
    region: input.region, session_id: input.session_id
  })
  return data
}

const endpoint = '/user/workbuddy/contributions'

export async function getContributionPoints() {
  const { data } = await apiClient.get<{ points: number }>(endpoint)
  return data.points
}

export async function contributeWorkBuddy(sessionId: string) {
  const { data } = await apiClient.post<{ awarded: number }>(endpoint, {
    session_id: sessionId, consent: true
  })
  return data.awarded
}
