import type { WorkBuddyLogin } from '@/api/admin/cnProviders'

export function workBuddySettings(credentials?: Record<string, unknown>) {
  return {
    login: undefined as WorkBuddyLogin | undefined,
    refreshToken: '',
    removeToken: false,
    autoRefresh: credentials?.workbuddy_auto_refresh === true,
    autoCheckin: credentials?.workbuddy_auto_checkin === true,
    autoBalance: credentials?.workbuddy_auto_balance === true
  }
}

export function workBuddyMaintenanceCredentials(settings: ReturnType<typeof workBuddySettings>, enterprise: string) {
  const token = settings.refreshToken.trim()
  return {
    ...(settings.login ? { workbuddy_login_ticket: settings.login.session_id } :
      token || settings.removeToken ? { refresh_token: token } : {}),
    workbuddy_auto_refresh: settings.autoRefresh && (settings.login ? settings.login.can_refresh : !!token || !settings.removeToken),
    workbuddy_auto_checkin: !enterprise.trim() && settings.autoCheckin,
    workbuddy_auto_balance: settings.autoBalance
  }
}
