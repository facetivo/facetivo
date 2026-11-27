import { execFileSync } from 'node:child_process'
import { readFile } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'

const cwd = fileURLToPath(new URL('../', import.meta.url))
const paths = ['apps', 'packages', 'scripts', 'package.json', 'vitest.config.ts', 'tsconfig.node.json', 'eslint.config.mjs', 'Makefile', '.github/workflows/ci.yml']
const base = process.env.FORMAT_BASE_REF || 'HEAD'
try {
  // Check whitespace and conflict markers incrementally without reformatting existing source.
  execFileSync('git', ['diff', '--check', base, '--', ...paths], { cwd, stdio: 'inherit' })
  const untracked = execFileSync('git', ['ls-files', '--others', '--exclude-standard', '-z', '--', ...paths], { cwd, encoding: 'utf8' }).split('\0').filter(Boolean)
  let errors = 0
  for (const file of untracked) {
    if (!/\.(?:tsx?|mjs|css|json|ya?ml)$/.test(file)) continue
    const lines = (await readFile(cwd + file, 'utf8')).split('\n')
    lines.forEach((line, index) => {
      if (/[\t ]+$/.test(line) || /^(?:<{7}|={7}|>{7})(?: |$)/.test(line)) {
        console.error(`${file}:${index + 1} new file contains trailing whitespace or conflict markers`)
        errors++
      }
    })
  }
  if (errors) process.exitCode = 1
  else console.log('Incremental format check passed (whitespace and conflict markers, without reformatting existing code).')
} catch (error) {
  if (!error.status) console.error(error.message)
  process.exitCode = 1
}
