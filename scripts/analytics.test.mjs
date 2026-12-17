// @vitest-environment node
import { readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { pages, actions } from '../packages/console/src/lib/analyticsCatalog.ts'

it('keeps the Workbench vocabulary in sync with the ingest allowlists', () => {
  const file = readFileSync(new URL('../server/internal/business/analytics/catalog.go', import.meta.url), 'utf8')
  for (const [key, keys] of [['pageNames', pages], ['uiClickTargets', actions]]) {
    const section = file.split('var ' + key + ' = ')[1].split('\n}')[0]
    const allowed = [...section.matchAll(/"([^"]+)":\s*true/g)].map(match => match[1])
    expect(allowed.sort()).toEqual([...keys].sort())
  }
})
