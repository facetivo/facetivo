import { ESLint } from 'eslint'
import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../', import.meta.url))

export function fingerprint(file, message, source) {
  const lines = source.split('\n')
  const first = message.line - 1
  const last = (message.endLine ?? message.line) - 1
  const span = lines.slice(first, last + 1)
  if (span.length === 1) span[0] = span[0].slice(message.column - 1, (message.endColumn ?? message.column) - 1)
  else {
    span[0] = span[0].slice(message.column - 1)
    span[span.length - 1] = span.at(-1).slice(0, (message.endColumn ?? lines[last].length + 1) - 1)
  }
  const diagnostic = message.message.replace(/\(at line \d+\)/g, '(at line)')
  const hash = createHash('sha256').update(JSON.stringify([diagnostic, span.join('\n')])).digest('hex')
  return `${file}|${message.ruleId}|${hash}`
}

export function newViolations(results, baseline) {
  const remaining = new Map(Object.entries(baseline))
  const errors = []
  let legacy = 0
  for (const result of results) {
    const file = relative(root, result.filePath)
    for (const message of result.messages) {
      if (message.fatal || !message.ruleId) {
        errors.push(`${file}:${message.line ?? 1}:${message.column ?? 1} parse ${message.message}`)
        continue
      }
      const key = fingerprint(file, message, result.source ?? '')
      const budget = remaining.get(key) ?? 0
      if (budget > 0) {
        remaining.set(key, budget - 1)
        legacy++
      } else errors.push(`${file}:${message.line}:${message.column} ${message.ruleId ?? 'parse'} ${message.message}`)
    }
  }
  return { errors, legacy }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const { entries: baseline } = JSON.parse(await readFile(new URL('./eslint-baseline.json', import.meta.url), 'utf8'))
  const eslint = new ESLint({ cwd: root, allowInlineConfig: false })
  const results = await eslint.lintFiles(['apps', 'packages', 'scripts', 'vitest.config.ts'])
  const { errors, legacy } = newViolations(results, baseline)
  for (const error of errors) console.error(error)
  console.log(`ESLint: ${legacy} exactly matched legacy violations, ${errors.length} new violations. The baseline is not updated automatically.`)
  if (errors.length) process.exitCode = 1
}
