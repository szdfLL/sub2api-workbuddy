import { apiClient } from './client'

export interface ModelDiscount {
  enabled: boolean
  windows: { start: string; end: string }[]
  multiplier: number
  models: string[]
}

export interface ModelDiscountView extends ModelDiscount {
  timezone: string
  active: boolean
}

export async function getModelDiscount(userId?: number) {
  const url = userId === undefined ? '/user/model-discount' : '/admin/users/' + userId + '/model-discount'
  return (await apiClient.get<ModelDiscountView>(url)).data
}

export async function saveModelDiscount(userId: number, policy: ModelDiscount) {
  await apiClient.put('/admin/users/' + userId + '/model-discount', policy)
}
