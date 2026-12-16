import { renderHook } from '@testing-library/react'
import { expect, it } from 'vitest'
import { I18nProvider, useI18n } from './index'

it('localizes every permission segment and falls back to the supplied text for unknown keys', () => {
  localStorage.setItem('facetivo.locale', 'zh')
  const { result } = renderHook(useI18n, { wrapper: I18nProvider })
  const { permLabel, permDescription, t } = result.current
  expect(permLabel('platform:users:create', 'Create accounts')).toBe('创建账号')
  expect(permLabel('analytics:read', 'Read analytics')).toBe('查看汇总数据')
  expect(permDescription('data:datasets:update', 'Edit datasets')).toBe(t('perm.data.datasets.update.desc'))
  expect(permLabel('custom:resource:read', 'Custom permission')).toBe('Custom permission')
  expect(permDescription('custom:resource:read', 'Custom help')).toBe('Custom help')
})
