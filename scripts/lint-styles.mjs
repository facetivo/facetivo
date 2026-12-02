import { readFile, readdir } from 'node:fs/promises'
import { fileURLToPath } from 'node:url'
import postcss from 'postcss'
import selectorParser from 'postcss-selector-parser'
import valueParser from 'postcss-value-parser'

const root = fileURLToPath(new URL('../', import.meta.url))

// Allow only dynamic properties set by source code, not prefix exemptions such as --wb-*.
export const dynamicProperties = new Map([
  ['--pic-hue', 'apps/workbench/src/pages/chat/thread/InlineMessage.tsx'],
  ['--wb-span', 'apps/workbench/src/chart-spec/render/ChartCard.tsx'],
])

const inlineOverrides = new Map([
  ['.wb-dashboard-grid', ['grid-template-columns', 'grid-auto-rows']],
  ['.wb-dashboard-card', ['grid-column', 'grid-row']],
  ['.wb-sql-editor .suggest-widget .monaco-list-row, .wb-sql-editor .suggest-widget .monaco-list-row .label-name, .wb-sql-editor .suggest-widget .monaco-list-row .details-label', ['color']],
  ['.wb-sql-editor .suggest-widget .monaco-list-row.focused, .wb-sql-editor .suggest-widget .monaco-list-row.focused .label-name', ['color']],
  ['.wb-sql-editor .suggest-widget .monaco-list-row .monaco-highlighted-label, .wb-sql-editor .suggest-widget .monaco-list-row span', ['color', 'opacity']],
])

// Legacy table overrides allow only these selectors/properties, not a global !important exemption.
const tableOverrides = new Map([
  ['.table-state', ['height', 'padding', 'white-space']],
  ['.cell-number', ['text-align']],
  ['.cell-actions', ['padding-right']],
  ['.cell-input-invalid', ['border-color']],
  ['.table-empty', ['padding']],
  ['.table-add-cell', ['padding', 'border-bottom']],
])

function selector(value) {
  const ast = selectorParser().astSync(value, { lossless: false })
  return ast.nodes.map((one) => one.toString()).join(', ')
}

function context(node) {
  const ancestors = []
  for (let parent = node.parent; parent && parent.type !== 'root'; parent = parent.parent) {
    if (parent.type === 'atrule') {
      const anonymousLayer = parent.name === 'layer' && !parent.params
        ? `:${parent.source.input.from}:${parent.source.start.offset}` : ''
      ancestors.unshift(`@${parent.name} ${parent.params}${anonymousLayer}`)
    }
    else if (parent.type === 'rule') ancestors.unshift(selector(parent.selector))
  }
  return ancestors
}

function importantAllowed(decl, file) {
  const rule = decl.parent
  if (rule.type !== 'rule') return false
  const full = selector(rule.selector)
  const ancestors = context(rule)
  if (ancestors.some((one) => /^@media\s+\(prefers-reduced-motion:\s*reduce\)$/.test(one)) &&
    ((['animation', 'transition'].includes(decl.prop) && decl.value === 'none') ||
      (decl.prop === 'scroll-behavior' && decl.value === 'auto'))) return true
  if (file === 'apps/workbench/src/app.css') {
    if (inlineOverrides.get(full)?.includes(decl.prop)) return true
    if (full === ".wb-conversation[data-stream-paused='true'] *, .wb-conversation[data-stream-paused='true'] *::before, .wb-conversation[data-stream-paused='true'] *::after" &&
      decl.prop === 'animation-play-state' && decl.value === 'paused') return true
  }
  if (file === 'packages/console/src/styles.css' && tableOverrides.get(full)?.includes(decl.prop)) return true
  const previous = decl.prev()
  return previous?.type === 'comment' && /^gate-allow-important:\s*\S.{8,}/.test(previous.text.trim())
}

export function checkStyles(sources, dynamic = new Set()) {
  const errors = []
  const roots = []
  const definitions = new Set(dynamic)
  const report = (file, node, rule, detail) => errors.push(`${file}:${node.source?.start?.line ?? 1} ${rule} ${detail}`)
  for (const { file, css } of sources) {
    try {
      const tree = postcss.parse(css, { from: file })
      tree.walkRules((rule) => selector(rule.selector))
      tree.walkDecls((decl) => { if (decl.prop.startsWith('--')) definitions.add(decl.prop) })
      tree.walkAtRules('property', (rule) => {
        if (rule.params.startsWith('--') && rule.nodes?.some((node) => node.type === 'decl' && node.prop === 'initial-value')) definitions.add(rule.params)
      })
      roots.push({ file, tree })
    } catch (error) { errors.push(`${file}:${error.line ?? 1} css-parse ${error.message}`) }
  }
  const seen = new Map()
  for (const { file, tree } of roots) {
    tree.walkRules((rule) => {
      // Compare only complete declaration blocks; additions and media/container/layer overrides for the same selector are valid.
      if (rule.nodes.some((node) => !['comment', 'decl'].includes(node.type))) return
      const declarations = rule.nodes.filter((node) => node.type === 'decl')
        .map((decl) => [decl.prop, decl.value, Boolean(decl.important)])
      if (!declarations.length) return
      const key = JSON.stringify([context(rule), selector(rule.selector), declarations])
      if (seen.has(key)) report(file, rule, 'duplicate-rule', `duplicate complete declaration block, first seen at ${seen.get(key)}`)
      else seen.set(key, `${file}:${rule.source.start.line}`)
    })
    tree.walkDecls((decl) => {
      valueParser(decl.value).walk((node) => {
        if (node.type !== 'function' || node.value.toLowerCase() !== 'var') return
        const args = node.nodes.filter((part) => !['space', 'comment'].includes(part.type))
        if (args.some((part) => part.type === 'div' && part.value === ',')) return
        const name = args[0]?.value
        if (name?.startsWith('--') && !definitions.has(name)) report(file, decl, 'undefined-var', `${name} is undefined and has no fallback`)
      })
      if (decl.important && !importantAllowed(decl, file)) report(file, decl, 'important-reason', '!important requires an explicit inline/third-party override, a reduced-motion rule or an adjacent gate-allow-important reason comment')
    })
  }
  return errors
}

async function cssSources(directory) {
  const sources = []
  for (const entry of await readdir(root + directory, { withFileTypes: true })) {
    const file = `${directory}/${entry.name}`
    if (entry.isDirectory()) sources.push(...await cssSources(file))
    else if (entry.name.endsWith('.css')) sources.push({ file, css: await readFile(root + file, 'utf8') })
  }
  return sources
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const shared = await cssSources('packages/console/src')
  const dynamic = new Set()
  for (const [name, file] of dynamicProperties) {
    const source = await readFile(root + file, 'utf8')
    if (!source.includes(`'${name}'`) && !source.includes(`"${name}"`)) throw new Error(`${file} no longer sets allowlisted property ${name}`)
    dynamic.add(name)
  }
  const errors = new Set()
  for (const app of ['admin', 'workbench']) {
    const sources = [...shared, ...await cssSources(`apps/${app}/src`)]
    for (const error of checkStyles(sources, app === 'workbench' ? dynamic : new Set())) errors.add(error)
  }
  for (const error of errors) console.error(error)
  console.log(`CSS: parsing, exact duplicate, variable and !important gates found ${errors.size} issues.`)
  if (errors.size) process.exitCode = 1
}
