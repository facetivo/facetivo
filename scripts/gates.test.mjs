// @vitest-environment node
import { expect, it } from 'vitest'
import { checkStyles } from './lint-styles.mjs'
import { fingerprint, newViolations } from './lint-code.mjs'

const css = (value) => [{ file: 'fixture.css', css: value }]

it('CSS gates reject unparseable CSS and undefined variables without fallbacks', () => {
  expect(checkStyles(css('.a { color: red'))).toEqual([expect.stringContaining('css-parse')])
  expect(checkStyles(css('.a { color: var(--missing) }'))).toEqual([expect.stringContaining('undefined-var')])
  expect(checkStyles(css(':root { --known: red } .a { color: var(--known); background: var(--optional, blue) }'))).toEqual([])
  expect(checkStyles(css('.a { color: var(--dynamic) }'), new Set(['--dynamic']))).toEqual([])
  expect(checkStyles(css('.a { color: var(--dynamic-other) }'), new Set(['--dynamic']))).toEqual([expect.stringContaining('undefined-var')])
})

it('CSS gates reject only identical complete selectors, contexts and declaration blocks, not valid cascades', () => {
  expect(checkStyles(css('.a, .b { color: red } .a, .b { color: red }'))).toEqual([expect.stringContaining('duplicate-rule')])
  expect(checkStyles(css('.a { color: red } .a { background: blue } .a, .b { color: red }'))).toEqual([])
  expect(checkStyles(css('.a { color: red } @media (max-width: 768px) { .a { color: red } }'))).toEqual([])
  expect(checkStyles(css('@layer a { .a { color: red } } @layer b { .a { color: red } }'))).toEqual([])
  expect(checkStyles(css('@layer { .a { color: red } } @layer { .a { color: red } }'))).toEqual([])
  expect(checkStyles(css('[data-label="a,b"] { color: red } [data-label="a, b"] { color: red }'))).toEqual([])
  expect(checkStyles(css('@container a { .a { color: red } } @container b { .a { color: red } }'))).toEqual([])
  expect(checkStyles(css('@media (max-width: 768px) { .a { color: red } } @media (max-width: 768px) { .a { color: red } }'))).toEqual([expect.stringContaining('duplicate-rule')])
})

it('CSS !important requires a reason without flagging reduced motion or known inline overrides', () => {
  expect(checkStyles(css('.a { color: red !important }'))).toEqual([expect.stringContaining('important-reason')])
  expect(checkStyles(css('.a { /* gate-allow-important: override third-party inline styles to preserve readability */ color: red !important }'))).toEqual([])
  expect(checkStyles(css('@media (prefers-reduced-motion: reduce) { .a { animation: none !important; transition: none !important; scroll-behavior: auto !important } }'))).toEqual([])
  expect(checkStyles([{ file: 'apps/workbench/src/app.css', css: '.wb-dashboard-card { grid-column: 1 / -1 !important; grid-row: auto !important }' }])).toEqual([])
})

it('the exact ESLint baseline allows only original violations, not new duplicates or changed violations', () => {
  const file = 'apps/workbench/src/fixture.ts'
  const message = { ruleId: '@typescript-eslint/no-explicit-any', message: 'Unexpected any.', line: 1, column: 8, endLine: 1, endColumn: 11 }
  const source = 'let x: any'
  const result = { filePath: new URL('../' + file, import.meta.url).pathname, source, messages: [message] }
  const baseline = { [fingerprint(file, message, source)]: 1 }
  expect(newViolations([result], baseline)).toEqual({ errors: [], legacy: 1 })
  expect(newViolations([], {})).toEqual({ errors: [], legacy: 0 })
  expect(newViolations([result], {})).toEqual({ errors: [`${file}:1:8 @typescript-eslint/no-explicit-any Unexpected any.`], legacy: 0 })
  expect(newViolations([{ ...result, messages: [message, message] }], baseline).errors).toHaveLength(1)
  expect(newViolations([{ ...result, source: 'let x: bad' }], baseline).errors).toHaveLength(1)
  expect(newViolations([{ ...result, messages: [{ ...message, fatal: true }] }], baseline).errors).toHaveLength(1)
  expect(newViolations([{ ...result, messages: [{ fatal: true, message: 'Invalid TypeScript' }] }], baseline).errors).toEqual([`${file}:1:1 parse Invalid TypeScript`])
})
