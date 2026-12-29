export function workBuddySettings(credentials?: Record<string, unknown>) {
  return {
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
    ...(token || settings.removeToken ? { refresh_token: token } : {}),
    workbuddy_auto_refresh: settings.autoRefresh && (!!token || !settings.removeToken),
    workbuddy_auto_checkin: !enterprise.trim() && settings.autoCheckin,
    workbuddy_auto_balance: settings.autoBalance
  }
}
