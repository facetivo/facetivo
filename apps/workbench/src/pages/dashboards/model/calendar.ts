import type { MessageKey } from '@console/i18n'

export const days = ['1', '2', '3', '4', '5', '6', '7'] as const
export const dayNames: Record<string, MessageKey> = {
  1: 'dashboards.dayMon', 2: 'dashboards.dayTue', 3: 'dashboards.dayWed', 4: 'dashboards.dayThu',
  5: 'dashboards.dayFri', 6: 'dashboards.daySat', 7: 'dashboards.daySun',
}
