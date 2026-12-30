import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { access, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium, request } from '@playwright/test'
import { measureContentGrid } from './content-grid.mjs'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const previewUrl = new URL(process.env.WORKBENCH_PREVIEW || 'http://127.0.0.1:5174')
assert.equal(previewUrl.hostname, '127.0.0.1', 'Only a local preview on 127.0.0.1 is allowed')
const preview = previewUrl.origin
const api = `${preview}/api`
const username = process.env.WORKBENCH_SMOKE_USER
const password = process.env.WORKBENCH_SMOKE_PASSWORD
const home = process.env.WORKBENCH_SMOKE_HOME
assert.ok(username, 'WORKBENCH_SMOKE_USER is required')
assert.ok(password, 'WORKBENCH_SMOKE_PASSWORD is required')
assert.ok(home, 'WORKBENCH_SMOKE_HOME is required')
const prefix = username.replace(/-owner$/, '')
const results = [], runtime = [], responses = [], prohibited = [], screenshots = [], measurements = []
await access(path.join(root, 'scripts'))
await access(path.join(root, '.workbuddy'))
const browser = await chromium.launch({ executablePath: process.env.WORKBENCH_CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: true })
const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'en-US', colorScheme: 'light', permissions: ['clipboard-read', 'clipboard-write'] })
await context.addInitScript(() => {
  localStorage.setItem('facetivo.locale', 'en')
  if (!localStorage.getItem('facetivo.theme')) localStorage.setItem('facetivo.theme', 'light')
  for (const key of ['docs', 'agents', 'handbook']) localStorage.setItem(`wb.pane.${key}`, '1')
})
await context.route('**/*', async route => {
  const req = route.request(), url = new URL(req.url())
  if (url.hostname !== '127.0.0.1' && !['data:', 'blob:'].includes(url.protocol)) {
    prohibited.push({ kind: 'external', url: url.origin + url.pathname })
    await route.abort('blockedbyclient')
    return
  }
  if (req.method() === 'POST' && /\/(turns|chat|complete|completions|generate)(\/|$)/.test(url.pathname)) {
    prohibited.push({ kind: 'AI', url: url.pathname })
    await route.abort('blockedbyclient')
    return
  }
  await route.continue()
})
const page = await context.newPage()
page.setDefaultTimeout(10000)
page.on('pageerror', error => runtime.push({ type: 'pageerror', message: error.message, stack: error.stack }))
page.on('console', message => {
  if (message.type() === 'error') runtime.push({ type: 'console', message: message.text(), ...message.location() })
})
page.on('response', response => {
  if (response.url().includes('/api/')) responses.push({ url: response.url(), status: response.status(), method: response.request().method(), route: page.url().replace(preview, '') })
})
page.on('dialog', dialog => dialog.accept())

function check(name, valid, detail) {
  results.push({ name, passed: Boolean(valid), ...(detail === undefined ? {} : { detail }) })
  console.log(`${valid ? 'PASS' : 'FAIL'} ${name}${detail === undefined ? '' : ` ${JSON.stringify(detail)}`}`)
}
async function test(name, action) {
  try { await action() } catch (error) {
    check(name, false, error.message.replace(/\u001b\[[0-9;]*m/g, '').split('\n').slice(0, 6).join(' '))
    console.log('Diagnostics ' + JSON.stringify(await page.locator('.wb-main-head, [role="dialog"], .field-error').evaluateAll(nodes => nodes.map(node => ({ cls: node.className, text: node.textContent?.slice(0, 400), hidden: node.hidden }))).catch(() => [])))
  }
}
async function get(endpoint, query = {}) {
  const response = await context.request.get(`${api}${endpoint}?${new URLSearchParams(query)}`, { maxRedirects: 0 })
  assert.equal(response.status(), 200, `GET ${endpoint} returned status ${response.status()}`)
  return response.json()
}
async function patch(endpoint, data, method = 'PATCH') {
  const response = await context.request.fetch(api + endpoint, { method, data, maxRedirects: 0 })
  assert.equal(response.status(), 200, `${method} ${endpoint} returned status ${response.status()} ${response.status() === 200 ? '' : await response.text()}`)
  return response.json()
}
async function go(route) {
  await page.goto(preview + `/s/${home}` + route, { waitUntil: 'domcontentloaded' })
  await page.locator('.wb-global-head').waitFor()
}
async function ready(selector) { await page.locator(selector).first().waitFor({ state: 'visible' }) }
async function checkPageSurface(label, selector) {
  await ready(selector)
  const { actual, expected } = await page.locator(selector).first().evaluate((element) => {
    const host = element.closest('.wb-page-host')
    const expected = getComputedStyle(host).backgroundColor
    for (let node = element; node && host.contains(node); node = node.parentElement) {
      const actual = getComputedStyle(node).backgroundColor
      if (actual !== 'rgba(0, 0, 0, 0)') return { actual, expected }
    }
    return { actual: null, expected }
  })
  check(`${label} uses the primary page surface`, actual === expected, { actual, expected })
}
async function shot(name) {
  const target = path.join(root, '.workbuddy', `content-after-${name}.png`)
  await page.screenshot({ path: target, fullPage: true })
  screenshots.push(target)
  console.log(`Screenshot ${target}`)
}
async function checkGrid(label) {
  const result = await page.evaluate(measureContentGrid)
  check(`${label} keeps rows within their own viewport columns`, result.checked > 0 && result.errors.length === 0, result)
}
async function checkSQLSuggestions(label) {
  const editor = page.locator('.sql-workbench-editor .monaco-editor').first()
  const lines = editor.locator('.view-lines')
  await lines.filter({ hasText: /SELECT/i }).waitFor()
  await lines.click({ position: { x: 12, y: 10 } })
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.insertText('SELECT COUNT(*), ')
  await page.keyboard.type('Flo')
  const row = editor.locator('.suggest-widget .monaco-list-row.focused')
  await row.locator('.label-name').filter({ hasText: /^floor$/i }).waitFor()
  await row.locator('.details-label').filter({ hasText: /floor\(/i }).waitFor()
  // Clipped text still has a DOM box and can pass a plain visibility check.
  const readable = await row.evaluate(option => {
    const bounds = option.getBoundingClientRect()
    return ['.label-name', '.details-label'].every(selector => {
      const text = option.querySelector(selector)
      const rect = text.getBoundingClientRect()
      return rect.width > 0 && rect.height > 0 &&
        rect.left >= bounds.left - 1 && rect.right <= bounds.right + 1 &&
        rect.top >= bounds.top - 1 && rect.bottom <= bounds.bottom + 1 &&
        document.elementFromPoint(rect.right - 2, rect.y + rect.height / 2)?.closest('[role="option"]') === option
    })
  })
  check(`SQL suggestion name and signature are visible at ${label}`, readable)
  await page.keyboard.press('Tab')
  await lines.filter({ hasText: /floor\(/i }).waitFor()
}
async function geometry(label, rows, pageVariant = 'workspace') {
  const value = await page.evaluate(({ label, rows }) => {
    const box = node => {
      if (!node) return null
      const r = node.getBoundingClientRect(), s = getComputedStyle(node)
      return { x: r.x, y: r.y, width: r.width, height: r.height, padding: s.padding, fontSize: s.fontSize, lineHeight: s.lineHeight, display: s.display }
    }
    const rect = selector => box(document.querySelector(selector))
    const nodes = [...document.querySelectorAll(rows || '.wb-pane .wb-row')]
    const visible = nodes.filter(node => {
      const r = node.getBoundingClientRect()
      const scroller = node.closest('.wb-dataset-inspector-scroll, .wb-dataset-directory-scroll, .wb-pane-scroll, .wb-tree, .access-list')
      const clip = scroller?.getBoundingClientRect()
      return !node.closest('[inert], [hidden]') && r.width > 0 && r.height > 0 && r.left >= 0 && r.right <= innerWidth + 1 && r.top >= (clip?.top ?? 0) - 1 && r.bottom <= Math.min(clip?.bottom ?? innerHeight, innerHeight) + 1
    })
    return { label, viewport: innerWidth, pageWidth: document.documentElement.scrollWidth, header: rect('.wb-main-head'), pane: rect('.wb-pane'), directory: rect('.wb-dataset-directory'), inspector: rect('.wb-dataset-inspector'), landing: rect('.wb-resource-landing-head'), firstRow: box(nodes[0]), fieldRow: rect('.wb-dataset-inspector-scroll .dataset-field-row'), dashboardActions: rect('.wb-dashboard-actions'), loadedRows: nodes.length, readableRows: visible.length, accountCount: document.querySelectorAll('.wb-global-head [aria-label="Account menu"]').length, dialogs: document.querySelectorAll('[role="dialog"]').length }
  }, { label, rows })
  measurements.push(value)
  await checkGrid(label)
  check(`${label} has no page-level horizontal overflow`, value.pageWidth <= value.viewport + 1, value)
  const wrappingHeader = pageVariant === 'workspace' && value.viewport < 768 && /^(docs|dashboards) /.test(label)
  check(`${label} content header stays within its responsive height budget`, value.header && (wrappingHeader ? value.header.height >= 48 && value.header.height <= 100 : Math.abs(value.header.height - 48) < 0.1), value.header)
  check(`${label} keeps a single global account entry`, value.accountCount === 1)
  if (value.dashboardActions && value.header) {
    const actions = value.dashboardActions, head = value.header
    check(`${label} header actions stay within the header and clear of the body`, actions.y >= head.y && actions.y + actions.height <= head.y + head.height + 1 && actions.x >= head.x && actions.x + actions.width <= head.x + head.width + 1, { head, actions })
  }
  return value
}
async function filterDatasets(value) {
  const response = page.waitForResponse(response => {
    const url = new URL(response.url())
    return url.pathname === '/api/workbench/datasets' && url.searchParams.get('q') === value && response.status() === 200
  })
  await page.locator('.wb-dataset-directory input').first().fill(value)
  const answer = await (await response).json()
  await page.waitForFunction(count => document.querySelectorAll('.wb-dataset-entry').length === count, answer.items.length)
  return answer.items
}
async function changeTheme(theme) {
  await page.getByRole('button', { name: 'Account menu', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Account preferences' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Appearance', { exact: true }).selectOption(theme)
  await dialog.getByRole('button', { name: 'Close', exact: true }).first().click()
  await dialog.waitFor({ state: 'hidden' })
  assert.equal(await page.locator('html').getAttribute('data-theme'), theme)
}
async function resizePane(title, draft) {
  const handle = page.locator('.wb-pane-resize')
  await handle.waitFor()
  const initial = Number(await handle.getAttribute('aria-valuenow'))
  const pitch = await page.evaluate(() => innerWidth / Number(getComputedStyle(document.documentElement).getPropertyValue('--layout-column-count')))
  await handle.focus()
  await page.keyboard.press('ArrowRight')
  await page.waitForFunction(value => Math.abs(Number(document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuenow')) - value) < 1, initial + pitch)
  check('Keyboard resizing preserves the draft and directory handle focus', await title.inputValue() === draft && await handle.evaluate(node => node === document.activeElement))
  const before = await handle.boundingBox()
  await page.mouse.move(before.x + before.width / 2, before.y + before.height / 2)
  await page.mouse.down()
  await page.mouse.move(before.x + before.width / 2 + pitch, before.y + before.height / 2, { steps: 8 })
  await page.mouse.up()
  await page.waitForFunction(value => Number(document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuenow')) > value, initial + pitch)
  const changed = Number(await handle.getAttribute('aria-valuenow'))
  check('Dragging changes the directory width and preserves the draft', changed >= initial + 2 * pitch - 1 && await title.inputValue() === draft, { initial, changed })
  await handle.focus(); await page.keyboard.press('Home')
  await page.waitForFunction(() => document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuenow') === document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuemin'))
  await checkGrid('Minimum directory width')
  check('Home sets the minimum directory width without losing the draft', await title.inputValue() === draft)
  await page.keyboard.press('End')
  await page.waitForFunction(() => document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuenow') === document.querySelector('.wb-pane-resize')?.getAttribute('aria-valuemax'))
  await checkGrid('Maximum directory width')
  check('End sets the maximum directory width without losing the draft', await title.inputValue() === draft)
  await page.keyboard.press('Home')
  await handle.dblclick()
}

let fixture
async function prepare() {
  await page.goto(`${preview}/login?returnTo=${encodeURIComponent(`/s/${home}/datasets`)}`)
  await page.locator('#identifier').fill(username)
  await page.locator('#password').fill(password)
  const logged = page.waitForResponse(response => response.url().endsWith('/auth/login') && response.request().method() === 'POST')
  await page.locator('button[type=submit]').click()
  assert.equal((await logged).status(), 200, 'Browser login failed')
  await page.waitForURL(`**/s/${home}/datasets`)
  check('Local fixture account logs in through the browser', true)
  assert.match(username, /^[a-z0-9-]+$/)
  const databaseOwner = execFileSync('docker', ['exec', 'facetivo-db-1', 'psql', '-U', 'facetivo', '-d', 'facetivo_opt_1125', '-X', '-v', 'ON_ERROR_STOP=1', '-Atc', `SELECT id FROM users WHERE username='${username}' AND deleted_at IS NULL`], { encoding: 'utf8' }).trim()
  assert.equal((await get('/auth/me')).user.id, databaseOwner, 'The API account must belong to the isolated verification database; stop all writes on mismatch')
  check('API account matches the isolated verification database before writes', true)
  const [docs, presets, dashboards, agents] = await Promise.all([
    get('/documents', { group: home, pageSize: '100' }),
    get('/presets', { home, q: prefix, pageSize: '100' }),
    get('/dashboards', { group: home, q: prefix, pageSize: '100' }),
    get('/agents', { home, q: prefix, pageSize: '100' }),
  ])
  const document = docs.items.find(one => one.title.includes('Document A'))
  const preset = presets.items.find(one => one.key === `${prefix}-same`)
  const dashboard = dashboards.items.find(one => one.name === `${prefix} Dashboard A`)
  const agent = agents.items.find(one => one.access === 'owner')
  assert.ok(document && preset && dashboard && agent, 'Required acceptance fixtures are missing')
  assert.ok(document.title.startsWith(prefix) && document.groupId === home, 'The document must belong to the verification space')
  const sections = ['Workspace', 'Directory', 'Field definitions', 'Measures', 'Reading', 'Editing', 'Review checklist', 'Next steps']
  const body = `# ${document.title}\n\n` + sections.map((title, index) => `## ${index + 1}. ${title}\n\nThis verification document contains real saved Markdown. The content area should keep headings, paragraphs and lists readable beside its resource directory.\n\n- Review the loaded resource list.\n- Preserve unsaved edits while changing local views.\n- Use keyboard controls without sending any AI request.\n`).join('\n')
  await patch(`/documents/${document.id}`, { body, expectedVersion: document.version })
  check('Verification document saves eight Markdown sections through the API', true, { id: document.id, sections: sections.length })
  let datasets = await get('/datasets', { home, q: `${prefix}-content-rich`, pageSize: '100' })
  if (!datasets.items.length) {
    assert.ok(process.env.WORKBENCH_ADMIN_PASSWORD, 'WORKBENCH_ADMIN_PASSWORD is required to create the rich dataset using the local admin fixture')
    const admin = await request.newContext()
    try {
      const auth = await admin.post(`${api}/auth/login`, { data: { identifier: process.env.WORKBENCH_ADMIN_USER || 'admin', password: process.env.WORKBENCH_ADMIN_PASSWORD }, maxRedirects: 0 })
      assert.equal(auth.status(), 200, 'Local admin login failed')
      const names = ['record_id', 'region', 'category', 'status', 'revenue', 'quantity', 'cost', 'period']
      const columns = names.map((name, position) => ({ name, nativeType: position >= 4 && position <= 6 ? 'DOUBLE' : 'TEXT', dataType: position >= 4 && position <= 6 ? 'number' : 'text', expression: '', temporal: false, filterable: true, dimension: true, aggregatable: position >= 4 && position <= 6, format: {}, labels: { en: name.replaceAll('_', ' '), zh: `验证字段 ${position + 1}` }, description: { en: `Verification field ${name}: a saved semantic definition used to review inline disclosure and readable column density.`, zh: `字段 ${name} 的真实验证描述。` }, tags: ['verification'], position }))
      const measures = [{ name: 'total_revenue', expression: 'SUM(revenue)', description: { en: 'Sum of recorded revenue in the local verification table.' }, labels: { en: 'Total revenue' }, tags: ['verification'], position: 0 }, { name: 'total_quantity', expression: 'SUM(quantity)', description: { en: 'Sum of local verification quantities.' }, labels: { en: 'Total quantity' }, tags: ['verification'], position: 1 }]
      const created = await admin.post(`${api}/datasets`, { data: { slug: `${prefix}-content-rich`, name: `${prefix}-content-rich Dataset`, kind: 'table', dataSourceId: '', groupId: home, description: 'Local browser verification dataset; eight saved fields and two saved measures.', defaultLocale: 'en', enabled: true, restricted: false, columns, measures, rows: Array.from({ length: 8 }, (_, at) => [`R${at + 1}`, ['North', 'East', 'West', 'South'][at % 4], at % 2 ? 'Services' : 'Products', at % 2 ? 'Open' : 'Reviewed', (at + 1) * 125, at + 2, (at + 1) * 60, `2026-${String(at + 1).padStart(2, '0')}`]) }, maxRedirects: 0 })
      assert.equal(created.status(), 201, `Verification dataset creation failed: status ${created.status()} ${await created.text()}`)
      check('Rich dataset is created only in the verification database', true)
    } finally { await admin.dispose() }
    datasets = await get('/datasets', { home, q: `${prefix}-content-rich`, pageSize: '100' })
  }
  const dataset = datasets.items[0]
  assert.ok(dataset && dataset.groupId === home, 'The rich dataset must belong to the verification space')
  const rich = await get(`/datasets/${dataset.id}`, { group: home })
  assert.equal(rich.dataset.columns.length, 8)
  assert.equal(rich.dataset.measures.length, 2)
  check('API confirms eight fields and two measures without mocking the UI', true, { id: dataset.id })
  const fullAgent = (await get(`/agents/${agent.id}`)).agent
  assert.ok(fullAgent.groupId === home && (fullAgent.name.en || '').startsWith(prefix), 'Agent writes must be limited to the verification space')
  const configuredAgent = (await patch(`/agents/${agent.id}`, {
    ...Object.fromEntries(['name', 'description', 'defaultLocale', 'systemPrompt', 'icon', 'providerId', 'modelId', 'contextWindow', 'reasoningEffort', 'tools', 'asks', 'visibility'].map(key => [key, fullAgent[key]])),
    starters: { en: ['Review the loaded dataset field definitions.', 'Prepare a document review checklist.'], zh: ['检查数据集字段定义。'] },
    expectedVersion: fullAgent.version,
  })).agent
  check('Verification Agent saves starters without running a conversation', configuredAgent.starters.en.length === 2)
  const storedBoard = (await get(`/dashboards/${dashboard.id}`)).dashboard
  assert.ok(storedBoard.groupId === home && storedBoard.name.startsWith(prefix), 'Dashboard writes must be limited to the verification space')
  const amount = { kind: 'call', fn: 'sum', args: [{ kind: 'column', name: 'revenue' }] }
  const question = { select: [{ key: 'region', expr: { kind: 'column', name: 'region' } }, { key: 'sum_revenue', expr: amount }], group: [1] }
  const panels = [
    { id: 'contentbar', x: 0, y: 0, w: 6, h: 8, title: 'Recorded revenue by region', dataset: dataset.slug, question, filters: [{ field: 'region', op: 'contains', values: ['o'] }], viz: { kind: 'bar', x: 'region', y: 'sum_revenue' } },
    { id: 'contenttable', x: 6, y: 0, w: 6, h: 8, title: 'Regional verification rows', section: 'regional', question, viz: { kind: 'table' } },
    { id: 'contentnumber', x: 0, y: 8, w: 6, h: 5, title: 'Recorded revenue total', section: 'regional', question: { select: [{ key: 'sum_revenue', expr: amount }] }, viz: { kind: 'number' } },
  ]
  const localResponse = await context.request.post(`${api}/datasets/ask`, { data: { groupId: home, sql: `SELECT region, SUM(revenue) AS sum_revenue FROM "${dataset.slug}" GROUP BY region` }, maxRedirects: 0 })
  const localAnswer = await localResponse.json()
  check('Local table SQL returns four real groups without external access', localResponse.status() === 200 && localAnswer.rows?.length === 4, { status: localResponse.status(), rowCount: localAnswer.rows?.length, error: localAnswer.error })
  const queryResponse = await context.request.post(`${api}/panels/ask`, { data: { groupId: home, panel: { dataset: dataset.slug, question } }, maxRedirects: 0 })
  const answer = await queryResponse.json()
  check('Local table dataset panel query executes successfully', queryResponse.status() === 200 && answer.rows?.length === 4,
    { status: queryResponse.status(), ...(answer.error ? { error: answer.error, source: 'server/internal/business/dashboards/panel_sql.go:34' } : { rowCount: answer.rows.length }) })
  const configuredBoard = (await patch(`/dashboards/${dashboard.id}`, {
    name: storedBoard.name, description: 'Local saved verification dashboard: real table, bar and total cards.',
    body: { grid: { columns: 12, rowHeight: 32, gap: 12 }, panels, sections: [{ id: 'regional', title: 'Regional reporting', dataset: dataset.slug, filters: [{ id: 'contentregion', slot: { field: 'region' }, kind: 'text', op: 'contains', name: 'Region' }] }] }, expectedVersion: storedBoard.version,
  }, 'PUT')).dashboard
  check('Verification Dashboard saves three cards and filter conditions', configuredBoard.body.panels.length === 3)
  fixture = { document, preset, dashboard: configuredBoard, agent: configuredAgent, dataset: rich.dataset }
  console.log('Verification resources ' + JSON.stringify({ document: document.id, preset: preset.id, dashboard: dashboard.id, agent: agent.id, dataset: dataset.id }))
}

try {
  await prepare()
  await test('Global navigation and resource semantics are preserved', async () => {
    check('Sidebar does not add an account entry', await page.locator('#wb-navigation [aria-label="Account menu"]').count() === 0)
    check('Top navigation does not add a Platform entry', await page.locator('.wb-global-head a, .wb-global-head button').filter({ hasText: /\\bPlatform\\b/ }).count() === 0)
    const routes = await page.locator('#wb-navigation a').evaluateAll(nodes => nodes.map(node => node.getAttribute('href')))
    check('Primary resources keep their routes within the same space', ['/doc', '/dashboard', '/datasets', '/agents', '/handbook'].every(route => routes.includes(`/s/${home}${route}`)), routes)
  })
  await test('Top-level pages share the same compact header and content surface', async () => {
    for (const width of [390, 1440]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
      let reference
      for (const route of ['/handbook', '', '/history', '/datasets', '/doc', '/dashboard', '/agents', '/connectors', '/settings', '/members']) {
        await go(route)
        const heading = page.locator('.wb-main-head').getByRole('heading', { level: 1 })
        await heading.waitFor()
        const row = await heading.evaluate(title => {
          const header = title.closest('.wb-main-head')
          const box = title.getBoundingClientRect(), head = header.getBoundingClientRect()
          const style = getComputedStyle(title)
          const surface = title.closest('.wb-page-host')
          const content = surface.querySelector('.wb-pane:not([inert]), .wb-datasets-body, .wb-view')
          const nearestSurface = (element) => {
            while (element && surface.contains(element)) {
              const color = getComputedStyle(element).backgroundColor
              if (color !== 'rgba(0, 0, 0, 0)') return color
              element = element.parentElement
            }
            return null
          }
          return { height: head.height, inset: box.x - head.x, offset: box.y - head.y, font: style.fontSize,
            weight: style.fontWeight, divider: getComputedStyle(header).borderBottomWidth, background: nearestSurface(content) }
        })
        reference ??= row
        assert.deepEqual(row, reference, `Title row at ${route || '/'} (${width}px)`)
      }
    }
  })
  await test('Desktop dataset directory and inline inspector', async () => {
    await go('/datasets')
    const listed = await filterDatasets(prefix)
    check('Directory row count matches the API response', await page.locator('.wb-dataset-entry').count() === listed.length, { count: listed.length })
    await geometry('datasets 1440 light', '.wb-dataset-entry', 'page')
    await shot('datasets')
    await page.locator('.wb-dataset-entry').filter({ hasText: fixture.dataset.name }).click()
    await ready('.wb-dataset-inspector-scroll .dataset-field-tree')
    check('Selecting a dataset opens an inline inspector rather than a modal', await page.locator('.wb-dataset-inspector').isVisible() && await page.getByRole('dialog').count() === 0 && await page.locator('.wb-dataset-directory').isVisible())
    await checkGrid('Dataset detail')
    await checkPageSurface('Dataset directory beside the inspector', '.wb-dataset-directory')
    await checkPageSurface('Dataset directory title row', '.wb-directory-commands')
    check('All eight saved fields are readable', await page.locator('.wb-dataset-inspector-scroll .dataset-field-label').count() === 8)
    await shot('datasets-inspection-desktop')
    await page.locator('.wb-dataset-field-toolbar input').fill('revenue')
    await page.waitForFunction(() => document.querySelectorAll('.wb-dataset-inspector-scroll .dataset-field-label').length === 1)
    check('Field search filters saved definitions', (await page.locator('.wb-dataset-inspector-scroll .dataset-field-label').innerText()).includes('revenue'))
    await page.locator('.wb-dataset-inspector-scroll .dataset-field-label').click()
    await ready('.dataset-field-properties')
    await page.locator('.dataset-field-drawer').evaluate(drawer => Promise.all(drawer.getAnimations().map(animation => animation.finished)))
    await checkGrid('Dataset field drawer')
    check('Expanded field shows its saved description', (await page.locator('.dataset-field-properties').innerText()).includes('Verification field revenue'))
    await page.getByRole('dialog', { name: 'Field properties' }).getByRole('button', { name: /Copy field/ }).click()
    await page.waitForFunction(() => document.querySelector('.dataset-field-reference .icon-btn')?.getAttribute('aria-label') === 'Copied')
    check('Copying a field writes to the clipboard', await page.evaluate(() => navigator.clipboard.readText()) === '"revenue"')
    await page.keyboard.press('Escape')
    await page.locator('.wb-dataset-field-toolbar input').fill('')
    await page.locator('.wb-dataset-inspector [role="tab"]').nth(1).click()
    check('Measures tab shows both saved measures', await page.locator('.wb-dataset-inspector-scroll .dataset-field-label').count() === 2)
    await page.locator('.wb-dataset-inspector [role="tab"]').filter({ hasText: 'About' }).click()
    await ready('.wb-dataset-about')
    check('About tab shows the actual source and description', (await page.locator('.wb-dataset-about').innerText()).includes(fixture.dataset.description))
    await page.locator('.wb-dataset-about summary').last().click()
    check('Query constraints support progressive disclosure', await page.locator('.wb-dataset-about details').last().getAttribute('open') !== null)
    await page.locator('.wb-dataset-about-reference .icon-btn').click()
    check('Copying a dataset reference writes to the clipboard', await page.evaluate(() => navigator.clipboard.readText()) === fixture.dataset.slug)
    const previous = page.locator('.wb-dataset-inspector-actions button').nth(0), next = page.locator('.wb-dataset-inspector-actions button').nth(1)
    const oldUrl = page.url()
    const direction = await next.isEnabled() ? next : previous
    assert.ok(await direction.isEnabled(), 'Previous/next navigation requires multiple loaded datasets')
    await direction.click()
    await page.waitForURL(url => url.href !== oldUrl)
    check('Previous/next navigation changes the route and preserves search', page.url() !== oldUrl && await page.locator('.wb-dataset-directory input').first().inputValue() === prefix)
    await page.locator('.wb-dataset-inspector-actions button').nth(2).click()
    await page.locator('.wb-dataset-inspector').waitFor({ state: 'hidden' })
    check('Closing details preserves directory search', await page.locator('.wb-dataset-directory input').first().inputValue() === prefix)
    const refreshed = page.waitForResponse(response => new URL(response.url()).pathname === '/api/workbench/datasets' && response.status() === 200)
    await page.locator('.wb-main-head').getByRole('button', { name: 'Refresh', exact: true }).click()
    await refreshed
    check('Manual refresh requests the API', true)
  })

  await test('Document reading and editing workspace', async () => {
    await go('/doc')
    await page.getByRole('tab', { name: 'Document tree', selected: true }).waitFor()
    await ready('.doc-tree')
    await page.getByRole('tab', { name: 'List view', exact: true }).click()
    await ready('.wb-document-library')
    const librarySearch = page.getByRole('textbox', { name: 'Search documents…' })
    await ready('.wb-document-library .resource-directory-head')
    check('Document library shows only the title and last edit columns', await page.locator('.wb-document-library .resource-directory-head > span').count() === 2)
    await librarySearch.fill(fixture.document.slug)
    const allPagesTab = page.getByRole('tab', { name: 'List view' })
    await allPagesTab.focus()
    for (const view of ['My drafts', 'Document tree', 'List view']) {
      await page.keyboard.press('ArrowRight')
      const selected = page.getByRole('tab', { name: view, selected: true })
      await selected.waitFor()
      check(`Keyboard focus follows ${view}`, await selected.evaluate(element => document.activeElement === element))
      check(`${view} keeps the directory search`, await page.locator('.resource-directory-tools input').inputValue() === fixture.document.slug)
    }
    const docLink = page.locator('.wb-document-library').getByRole('link', { name: fixture.document.title, exact: true })
    await docLink.waitFor()
    check('A legacy reference finds the document without appearing in its row', await docLink.locator('.resource-directory-detail').count() === 0)
    await docLink.click()
    await ready('.wb-doc-reading-text h2')
    await page.goBack()
    await docLink.waitFor()
    check('Browser Back restores the filtered directory', await librarySearch.inputValue() === fixture.document.slug && new URL(page.url()).searchParams.get('q') === fixture.document.slug)
    await docLink.click()
    await ready('.wb-doc-reading-text h2')
    check('Read mode renders all eight saved Markdown sections', await page.locator('.wb-doc-reading-text h2').count() === 8)
    await geometry('docs 1440 light', '.doc-tree .wb-row')
    await shot('docs')
    check('Reading keeps source, preview and publication out of the article', await page.locator('.wb-document-toolbar, .wb-doc-save').count() === 0)
    await page.getByRole('button', { name: 'Document actions' }).click()
    await page.getByRole('menuitem', { name: 'Copy source' }).click()
    check('Read mode can copy the published Markdown', (await page.evaluate(() => navigator.clipboard.readText())).includes('## 8. Next steps'))
    await page.locator('.wb-doc-mode').click()
    await ready('.monaco-editor')
    await shot('docs-edit-before-desktop')
    const title = page.locator('.wb-doc-title'), original = await title.inputValue(), draft = `${original} content verification draft`
    await title.fill(draft)
    const requestsBefore = responses.filter(one => new URL(one.url).pathname === '/api/workbench/documents').length
    await page.locator('.wb-pane-search input').fill('content-no-match')
    check('Searching loaded documents locally preserves the editing draft', await title.inputValue() === draft && await page.locator('.monaco-editor').isVisible())
    await page.locator('.wb-search-clear').click()
    check('Clearing local search preserves edits without refetching documents', await title.inputValue() === draft && responses.filter(one => new URL(one.url).pathname === '/api/workbench/documents').length === requestsBefore)
    await resizePane(title, draft)
    for (const layout of ['Source', 'Split', 'Preview']) {
      await page.locator('.wb-document-views').getByRole('button', { name: layout, exact: true }).click()
      await checkGrid(`Document ${layout}`)
      check(`Document ${layout} preserves the draft and switches the layout`, await title.inputValue() === draft && await page.locator('.wb-document-views').getByRole('button', { name: layout, exact: true }).getAttribute('aria-pressed') === 'true')
    }
    check('Editing preview renders all eight Markdown sections', await page.locator('.wb-doc-preview h2').count() === 8)
    await shot('docs-edit-after-desktop')
    await page.locator('.wb-document-views').getByRole('button', { name: 'Split', exact: true }).click()
    await title.fill(original)
    await page.locator('.wb-doc-quit').click()
    await ready('.wb-doc-mode')
    check('Exiting edit mode returns to the rendered document', await page.locator('.wb-doc-reading-text').isVisible())
    await go('/doc?view=drafts')
    await docLink.click()
    await ready('.wb-doc-title')
    check('My drafts reopens the working copy in the editor', await title.inputValue() === original)
    const published = page.waitForResponse(response => response.url().includes(`/api/workbench/documents/${fixture.document.id}`) && response.request().method() === 'PATCH')
    await page.locator('.wb-doc-save').click()
    assert.equal((await published).status(), 200)
    check('Publishing the verification document draft returns it to the saved state', true)
  })

  await test('Preset Markdown, unsaved changes, and saving', async () => {
    await go(`/handbook/${encodeURIComponent(fixture.preset.id)}?tab=${fixture.preset.kind}s&edit=1`)
    await ready('#preset-body')
    await shot('preset-edit-before-desktop')
    const title = page.locator('#preset-title'), original = await title.inputValue()
    const body = `${fixture.preset.body}\n\n## Content verification\n\n- Preserve a **real Markdown** draft.\n- Review the rendered preview before saving.\n`
    await page.locator('#preset-body').fill(body)
    await title.fill(`${original} content verification`)
    check('Unsaved preset body changes enable Save', await page.locator('.preset-actions').getByRole('button', { name: 'Save', exact: true }).isEnabled())
    await page.locator('#preset-preview-tab').focus(); await page.keyboard.press('Enter')
    await ready('#preset-preview-panel h2')
    check('Preset Preview renders Markdown and hides the edit panel', await page.locator('#preset-preview-panel strong').innerText() === 'real Markdown' && await page.locator('#preset-edit-panel').isHidden())
    await page.locator('.wb-pane-search input').fill(`${prefix}-absent`)
    await page.waitForResponse(response => response.url().includes('/api/workbench/presets?') && new URL(response.url()).searchParams.get('q') === `${prefix}-absent`)
    check('Search with no results preserves unsaved changes and the preview', await title.inputValue() === `${original} content verification` && await page.locator('#preset-preview-panel h2').isVisible())
    await page.locator('.wb-search-clear').click()
    await shot('preset-edit-after-desktop')
    const saved = page.waitForResponse(response => response.url().includes(`/api/workbench/presets/${fixture.preset.id}`) && response.request().method() === 'PATCH')
    await page.locator('.preset-actions').getByRole('button', { name: 'Save', exact: true }).click()
    assert.equal((await saved).status(), 200)
    const persisted = await get(`/presets/${fixture.preset.id}`)
    check('Saving the preset persists changes in the verification database', persisted.preset.body === body && persisted.preset.title === `${original} content verification`)
    await patch(`/presets/${fixture.preset.id}`, { key: fixture.preset.key, kind: fixture.preset.kind, title: original, body: fixture.preset.body, expectedVersion: persisted.preset.version })
    await go(`/handbook/${encodeURIComponent(fixture.preset.id)}?tab=${fixture.preset.kind}s&edit=1`)
    await ready('#preset-body')
    await shot('preset')
  })

  await test('Agent configuration, keyboard tab navigation, and shared content language', async () => {
    await go(`/agents/${fixture.agent.id}`)
    await ready('#ag-name')
    const sections = page.getByRole('tablist', { name: 'Sections' })
    const configurationTab = sections.getByRole('tab', { name: 'Configuration', exact: true })
    const toolsTab = sections.getByRole('tab', { name: 'Tools', exact: true })
    const settingsTab = sections.getByRole('tab', { name: 'Settings', exact: true })
    const configuration = page.getByRole('tabpanel', { name: 'Configuration', exact: true })
    const tools = page.getByRole('tabpanel', { name: 'Tools', exact: true })
    const settings = page.getByRole('tabpanel', { name: 'Settings', exact: true })
    check('Agent opens on Configuration with identity, starters, model, and instructions', await configurationTab.getAttribute('aria-selected') === 'true' &&
      (await Promise.all(['#ag-identity', '#ag-starters', '#ag-model', '#ag-instructions'].map(selector => configuration.locator(selector).isVisible()))).every(Boolean))
    check('Only the selected Agent tab panel is visible by default', !await tools.isVisible() && !await settings.isVisible())
    await shot('agents')
    await configurationTab.press('ArrowRight')
    check('Right arrow selects Tools and moves focus', await toolsTab.getAttribute('aria-selected') === 'true' &&
      await toolsTab.evaluate(node => node === document.activeElement) &&
      await tools.getByRole('switch', { name: 'All tools', exact: true }).isVisible())
    await toolsTab.press('End')
    check('End selects Settings for visibility and sharing', await settingsTab.getAttribute('aria-selected') === 'true' &&
      await settings.locator('#ag-visibility').isVisible() &&
      await settings.getByRole('button', { name: 'Manage access' }).isVisible())
    await settingsTab.press('Home')
    const identity = configuration.locator('#ag-identity')
    const translations = identity.getByRole('tablist', { name: 'Content language' })
    check('Home returns to Configuration with one content language control', await configurationTab.getAttribute('aria-selected') === 'true' &&
      await configuration.getByRole('tablist', { name: 'Content language' }).count() === 1)
    const originalLanguage = await identity.locator('input[id^="ag-name"]').getAttribute('lang')
    const originalPrompt = await configuration.locator('#ag-prompt').inputValue()
    const target = originalLanguage === 'en' ? /中文/ : /English/
    const translatedTab = translations.getByRole('tab', { name: target })
    if (!(await translatedTab.count())) await identity.getByRole('button', { name: /^Add .* translation$/ }).click()
    await translatedTab.click()
    const translationLanguage = originalLanguage === 'en' ? 'zh' : 'en'
    check('Content language switches independently of the interface language',
      await translatedTab.getAttribute('aria-selected') === 'true' &&
      await identity.locator('input[id^="ag-name"]').getAttribute('lang') === translationLanguage &&
      await page.locator('html').getAttribute('lang') !== 'zh')
    check('Name, description and starters use the same content language and instructions remain shared',
      await identity.locator('textarea[id^="ag-description"]').getAttribute('lang') === translationLanguage &&
      JSON.stringify(await identity.locator('#ag-starters input').evaluateAll(nodes => nodes.map(node => ({ lang: node.lang, value: node.value })))) ===
        JSON.stringify(fixture.agent.starters[translationLanguage].map(value => ({ lang: translationLanguage, value }))) &&
      await configuration.locator('#ag-prompt').inputValue() === originalPrompt)
    const inactive = translations.getByRole('tab', { selected: false })
    if (await inactive.count()) await inactive.first().click()
    check('The original language remains available', await identity.locator('input[id^="ag-name"]').getAttribute('lang') === originalLanguage)
    await geometry('agents 1440 light', '.access-row, .wb-row')
  })

  await test('New Chat composer and saved Agent starters', async () => {
    await go('')
    await ready('.wb-composer')
    await page.getByRole('button', { name: 'More actions', exact: true }).waitFor()
    check('Workbench home has one task heading and no generic starters', await page.getByRole('heading', { name: 'What would you like to do?', exact: true }).count() === 1 && await page.locator('.wb-starter').count() === 0)
    const writing = await page.locator('.wb-rich-input').boundingBox(), toolbar = await page.locator('.wb-composer-bar').boundingBox()
    const pickers = await page.locator('.wb-composer-pickers').boundingBox()
    check('Agent and model share the toolbar below the writing area', writing.y + writing.height <= toolbar.y &&
      pickers.y >= toolbar.y && pickers.y + pickers.height <= toolbar.y + toolbar.height &&
      await page.locator('.wb-composer-bar .wb-picker').count() === 2, { pickers, writing, toolbar })
    await page.getByRole('button', { name: /^Agent:/ }).click()
    const agentName = fixture.agent.name.en || fixture.agent.name[fixture.agent.defaultLocale]
    await page.getByRole('dialog', { name: 'Agent', exact: true }).locator('.wb-popover-row').filter({ hasText: agentName }).click()
    const starters = fixture.agent.starters.en || fixture.agent.starters[fixture.agent.defaultLocale] || []
    assert.ok(starters.length, 'The verification Agent must have configured starters')
    await ready('.wb-starter')
    check('All starters come from the saved Agent configuration', JSON.stringify(await page.locator('.wb-starter').allTextContents()) === JSON.stringify(starters))
    await page.locator('.wb-starter').first().click()
    const input = page.locator('.wb-composer [contenteditable="true"]')
    await page.waitForFunction(text => document.querySelector('.wb-composer [contenteditable="true"]')?.textContent === text, starters[0])
    await input.press('End'); await input.press('Space'); await input.pressSequentially('review draft')
    check('Selecting a starter fills an editable draft without sending it', (await input.innerText()).includes('review draft') && prohibited.length === 0)
    check('Pictures remain inline content without a separate attachment button', await page.locator('.wb-composer-attach, .wb-composer-attachments, input[type=file]').count() === 0)
    await geometry('chat 1440 light', undefined, 'page')
    await shot('chat')
  })

  await test('Dashboard overview, view/edit modes, configuration, and cards', async () => {
    await go('/dashboard')
    const search = page.getByRole('textbox', { name: 'Search dashboards' })
    await search.fill(fixture.dashboard.name)
    await ready('.wb-dashboard-index .wb-leaf')
    check('Dashboard directory shows modification dates', await page.locator('.wb-dashboard-index .wb-leaf').filter({ hasText: fixture.dashboard.name }).locator('time').isVisible())
    await geometry('dashboards index 1440 light', '.wb-tree .wb-directory-entry', 'page')
    await shot('dashboards-index')
    await page.locator('.wb-dashboard-index .wb-leaf').getByRole('link', { name: fixture.dashboard.name }).click()
    await ready('.wb-dashboard-flow')
    await ready('.wb-dashboard-card')
    check('Initial Dashboard View hides editing and deletion controls', await page.locator('.wb-dashboard-name').count() === 0 && await page.locator('.wb-dashboard-card-head [aria-label="Edit panel"]').count() === 0)
    check('Dashboard chart content is rendered', await page.locator('.wb-dashboard-card canvas').count() > 0, await page.locator('.wb-dashboard-card-body').allTextContents())
    await shot('dashboards')
    await page.locator('.wb-dashboard-actions').getByRole('button', { name: 'Edit', exact: true }).click()
    await ready('.wb-dashboard-name')
    check('Dashboard Edit shows card editing and removal controls', await page.locator('.wb-dashboard-card-head [aria-label="Edit panel"]').count() > 0 && await page.locator('.wb-dashboard-card-head [aria-label="Remove panel"]').count() > 0)
    const group = page.locator('.wb-dashboard-section').filter({ hasText: 'Regional reporting' })
    check('Filter configuration is scoped to the panel group', await group.getByRole('button', { name: 'Add filter', exact: true }).isVisible()
      && await page.locator('.wb-dashboard-actions').getByRole('button', { name: 'Add filter', exact: true }).count() === 0)
    await checkGrid('Dashboard editor')
    await shot('dashboards-edit-desktop')
    const name = page.locator('.wb-dashboard-name')
    const original = await name.inputValue()
    await name.fill('Unsaved dashboard name')
    await page.getByRole('button', { name: 'All dashboards', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: 'Unsaved changes', exact: true })
    await dialog.waitFor()
    for (const width of [1920, 1280, 1024]) {
      await page.setViewportSize({ width, height: 1000 })
      const layout = await dialog.evaluate(async modal => {
        await Promise.all(modal.getAnimations().map(animation => animation.finished))
        const header = getComputedStyle(modal.querySelector('.modal-header'))
        const usable = modal.clientWidth - parseFloat(header.paddingLeft) - parseFloat(header.paddingRight)
        const row = [...modal.querySelectorAll('.modal-footer button')].map(button => button.offsetTop)
        return { usable, row, emptyHeight: modal.querySelector('.modal-body').offsetHeight }
      })
      check(`${width}px unsaved changes keeps the content width and both actions on one row`,
        layout.usable >= 352 && layout.row.length === 2 && layout.row[0] === layout.row[1] && layout.emptyHeight === 0, layout)
      await checkGrid(`${width}px unsaved changes dialog`)
    }
    await dialog.getByRole('button', { name: 'Keep editing', exact: true }).click()
    await page.getByRole('button', { name: 'Undo', exact: true }).click()
    check('Closing the dialog preserves the dashboard undo history', await name.inputValue() === original)
    await page.setViewportSize({ width: 768, height: 1000 })
    const arrange = page.locator('.wb-dashboard-edit-toolbar .wb-dashboard-arrange')
    await arrange.click()
    await ready('.wb-dashboard-flow[data-arranging]')
    await checkGrid('Dashboard editor while arranging on a narrow canvas')
    const overflow = await page.locator('.wb-dashboard-edit-toolbar, .wb-dashboard-card-head, .wb-chart-number').evaluateAll(rows =>
      rows.filter(row => row.scrollWidth > row.clientWidth + 1).map(row => row.className))
    check('Narrow layout keeps the toolbar, card actions and totals inside their containers', !overflow.length, overflow)
    await arrange.click()
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.locator('.wb-dashboard-edit-toolbar').getByRole('button', { name: 'Done', exact: true }).click()
    check('Returning to Dashboard View hides configuration and card editing', await page.locator('.wb-dashboard-name').count() === 0 && await page.locator('.wb-dashboard-card-head [aria-label="Edit panel"]').count() === 0)
  })

  for (const width of [1440, 1024, 860]) {
    await test(`Explore ${width} configuration on wide and compact workspaces`, async () => {
      await page.setViewportSize({ width, height: 1000 })
      await go(`/dashboard/${fixture.dashboard.id}/explore/contentbar`)
      await ready('.wb-explore-title')
      if (await page.getByRole('dialog').count()) {
        await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click()
        await page.getByRole('dialog').waitFor({ state: 'hidden' })
      }
      const compact = await page.locator('.wb-explore-mobile-tabs').isVisible()
      if (compact) await page.locator('#wb-explore-mobile-fields').click()
      await ready('.wb-explore-dataset button')
      check(`${width} Explore source shows the saved dataset`, (await page.locator('.wb-explore-dataset button').innerText()).includes(fixture.dataset.name))
      await page.locator('.wb-explore-dataset button').click()
      await ready('[role="dialog"]')
      check(`${width} Explore Source opens the configuration dialog`, await page.getByRole('dialog').getByRole('combobox').count() === 1)
      await page.getByRole('dialog').getByRole('button', { name: 'Close', exact: true }).first().click()
      if (compact) await page.locator('#wb-explore-mobile-preview').click()
      await ready('.wb-explore-condition-summary')
      await page.locator('.wb-explore-condition-summary').first().click()
      await ready('[role="dialog"]')
      check(`${width} Explore Condition loads the saved condition`, await page.getByRole('dialog').getByRole('combobox').first().inputValue() === 'region')
      await page.getByRole('dialog').getByRole('button', { name: 'Apply', exact: true }).click()
      if (compact) {
        const tabs = page.locator('.wb-explore-mobile-tabs [role="tab"]')
        check('Compact Explore keeps three accessible tabs', await tabs.count() === 3)
        for (const id of ['fields', 'preview', 'config']) {
          await page.locator(`#wb-explore-mobile-${id}`).click()
          const visibility = await page.locator('.wb-explore-body > aside, .wb-explore-body > section').evaluateAll(nodes => nodes.map(node => ({ id: node.id, visible: node.getBoundingClientRect().width > 0 && !node.hidden, inert: node.inert })))
          check(`Compact Explore ${id} isolates the selected panel`, visibility.filter(one => one.visible).length === 1 && visibility.find(one => one.id === `wb-explore-${id}`)?.visible, visibility)
        }
        await tabs.first().focus(); await page.keyboard.press('End')
        check('Compact Explore End key selects the configuration tab', await tabs.last().getAttribute('aria-selected') === 'true')
      }
      if (!compact) {
        const config = page.getByRole('button', { name: 'Panel settings', exact: true })
        if (await config.getAttribute('aria-expanded') === 'false') await config.click()
      }
      const configTabs = page.locator('#wb-explore-config').getByRole('tablist', { name: 'Panel settings', exact: true }).getByRole('tab')
      for (let index = 0; index < await configTabs.count(); index++) {
        const tab = configTabs.nth(index)
        await tab.click()
        check(`${width} Explore configuration tab ${index + 1} is selected`, await tab.getAttribute('aria-selected') === 'true')
      }
      await geometry(`explore ${width} light`, '.wb-explore-field')
      await shot(`explore-${width}-light`)
    })
  }

  await test('New Connector form uses only the default personal configuration', async () => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await go('/connectors/new')
    await ready('.connector-channel-grid')
    check('New Connector form does not bind an external channel by default', await page.locator('.connector-channel-grid').isVisible() && await page.locator('input[type="password"]').count() === 0)
    await page.locator('.connector-channel-grid button').first().click()
    await page.locator('.connector-type-grid button').first().click()
    await ready('#connector-bot-id')
    check('Connector defaults to personal use with group settings hidden', await page.locator('.connector-group-toggle').getAttribute('aria-expanded') === 'false' && await page.locator('#connector-group-fields').isHidden())
    check('New Connector form leaves credentials blank without saving or connecting externally', await page.locator('#connector-secret').inputValue() === '' && await page.locator('#connector-bot-id').inputValue() === '')
    await geometry('connector new 1440 light', '.wb-row')
    await shot('connectors-new')
  })

  for (const theme of ['light', 'dark']) {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await go('/datasets'); await ready('.wb-dataset-directory input')
    await changeTheme(theme)
    await test(`Open panes share the ${theme} page background`, async () => {
      await go(`/doc/${fixture.document.id}`)
      await ready('.wb-doc-reading')
      const outline = page.locator('.wb-main-body > .wb-pane')
      if (!(await outline.isVisible())) await page.locator('.wb-main-head .wb-pane-switch').first().click()
      await checkPageSurface('Document outline alongside the article', '.wb-main-body > .wb-pane')
      await checkPageSurface('Document outline title row', '.wb-directory-commands')

      await go(`/datasets/sql?dataset=${encodeURIComponent(fixture.dataset.slug)}`)
      for (const [name, selector] of [['Catalog', '.sql-workbench-catalog'], ['My queries', '.sql-workbench-history']]) {
        await ready('.sql-workbench-head')
        if (!(await page.locator(selector).isVisible())) await page.getByRole('button', { name, exact: true }).click()
        await checkGrid(`SQL with ${name}`)
        await checkPageSurface(`Open SQL ${name}`, selector)
      }
    })
    for (const width of [1440, 1024, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
      await test(`SQL completions are readable and insertable at ${width} in ${theme} mode`, async () => {
        await go(`/datasets/sql?dataset=${encodeURIComponent(fixture.dataset.slug)}`)
        await checkSQLSuggestions(`${width} ${theme}`)
      })
      for (const [name, route, selector, rows] of [
        ['datasets', '/datasets', '.wb-dataset-entry', '.wb-dataset-entry'],
        ['docs', `/doc/${fixture.document.id}`, '.wb-doc-reading-text h2', '.doc-tree .wb-row'],
        ['agents', `/agents/${fixture.agent.id}`, '#ag-name', '.access-row, .wb-row'],
        ['handbook', `/handbook/${encodeURIComponent(fixture.preset.id)}?tab=${fixture.preset.kind}s`, '.handbook-reader', '.wb-row'],
        ['chat', '', '.wb-composer', '.wb-row'],
        ['dashboards', `/dashboard/${fixture.dashboard.id}`, '.wb-dashboard-card', '.wb-tree .wb-directory-entry'],
        ['explore', `/dashboard/${fixture.dashboard.id}/explore/contentbar`,
          width === 390 ? '.wb-dashboard-flow[data-reading-phone]' : '.wb-explore-title',
          width === 390 ? '.wb-dashboard-card' : '.wb-explore-field'],
      ]) {
        await test(`${name} ${width} ${theme} layout`, async () => {
          await go(route); await ready(selector)
          await geometry(`${name} ${width} ${theme}`, rows, name === 'datasets' || name === 'chat' ? 'page' : 'workspace')
          if (name === 'chat') {
            const viewport = await page.locator('.wb-aui-viewport').boundingBox(), entry = await page.locator('.wb-chat-home-composer').boundingBox()
            check(`${width} ${theme} new chat entry stays vertically centered`, entry.y > viewport.y + viewport.height * 0.25 && entry.y + entry.height / 2 < viewport.y + viewport.height * 0.75, { entry, viewport })
            const writing = await page.locator('.wb-rich-input').boundingBox(), toolbar = await page.locator('.wb-composer-bar').boundingBox()
            check(`${width} ${theme} writing area remains larger than the toolbar`, writing.height >= 112 && writing.height > toolbar.height, { writing, toolbar })
          }
          await shot(`${name}-${width}-${theme}`)
          if (name === 'datasets') {
            await filterDatasets(prefix)
            await page.locator('.wb-dataset-entry').filter({ hasText: fixture.dataset.name }).click()
            await ready('.wb-dataset-inspector-scroll .dataset-field-tree')
            check(`${width} ${theme} dataset details have no modal overlay`, await page.getByRole('dialog').count() === 0)
            await geometry(`datasets inspection ${width} ${theme}`, '.wb-dataset-inspector-scroll .dataset-field-label')
            await shot(`datasets-inspection-${width}-${theme}`)
            await page.locator('.wb-dataset-inspector-actions button, .wb-datasets-workspace[data-compact] .wb-pane-switch').last().click()
            await ready('.wb-dataset-directory input')
            check(`${width} ${theme} single-column back navigation preserves directory search`, await page.locator('.wb-dataset-directory input').first().inputValue() === prefix)
          }
        })
      }
    }
  }

  await test('Resource routes open one searchable directory with real detail links', async () => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    for (const [route, entry] of [
      [`/handbook?tab=${fixture.preset.kind}s`, '.resource-directory-row'], ['/agents', '.resource-directory-row'],
      ['/doc', '.doc-tree .wb-row-main'], ['/dashboard', '.wb-leaf .wb-row-main'],
    ]) {
      await go(route)
      await ready(`[data-directory-index] ${entry}`)
      const directory = page.locator('[data-directory-index]')
      check(`${route} opens one searchable directory`, await directory.getByRole('textbox').count() > 0 && await directory.locator('.wb-view').count() === 0)
      await shot(`directory-${route.slice(1).split('?')[0]}`)
      await directory.locator(entry).first().click()
      await ready('.wb-view')
    }
  })

  await test('Resource rows keep their height and text alignment at desktop and phone widths', async () => {
    for (const width of [1440, 320]) {
      await page.setViewportSize({ width, height: 850 })
      for (const [route, entry] of [
        ['/doc', '.doc-tree .wb-directory-entry'],
        ['/dashboard', '.wb-tree .wb-leaf'],
        ['/datasets', '.wb-dataset-entry'],
        ['/agents', '.resource-directory-row'],
        [`/handbook?tab=${fixture.preset.kind}s`, '.resource-directory-row'],
      ]) {
        await go(route)
        await ready(entry)
        const actual = await page.locator(entry).first().evaluate((row) => {
          const label = row.querySelector('.wb-row-name')
          const labelStyle = getComputedStyle(label)
          const rowBox = row.getBoundingClientRect(), labelBox = label.getBoundingClientRect()
          return { height: rowBox.height, font: labelStyle.fontSize, line: labelStyle.lineHeight,
            viewportOverflow: document.documentElement.scrollWidth - innerWidth,
            verticalOffset: labelBox.top + labelBox.height / 2 - rowBox.top - rowBox.height / 2 }
        })
        const rowHeight = width === 320 && ['/doc', '/dashboard', '/handbook'].includes(route.split('?')[0]) ? 44 : 36
        check(`${route} at ${width}px uses a centered ${rowHeight}px directory row`,
          actual.height === rowHeight && actual.font === '14px' && actual.line === '20px' &&
          actual.viewportOverflow <= 1 && Math.abs(actual.verticalOffset) <= 1, actual)
      }
    }
    await page.setViewportSize({ width: 1440, height: 850 })
    await page.evaluate(() => localStorage.setItem('wb.pane.width:/dashboard', '220'))
    await go(`/dashboard/${fixture.dashboard.id}`)
    await ready('.wb-dashboard-flow')
    const sidebar = await page.locator('.wb-dashboard .wb-pane').boundingBox()
    const toolbar = page.locator('.wb-dashboard .resource-directory-tools')
    const search = toolbar.getByRole('textbox')
    const before = await toolbar.boundingBox()
    await search.fill(fixture.dashboard.name)
    const clear = toolbar.getByRole('button', { name: 'Clear', exact: true })
    await clear.waitFor()
    const after = await toolbar.boundingBox()
    const clearBox = await clear.boundingBox()
    check('The 220px dashboard sidebar search stays on one line with a clear button and no count',
      Math.abs(sidebar.width - 220) <= 1 && await toolbar.locator(':scope > *').count() === 1 && (await toolbar.innerText()).trim() === '' &&
      before.height === after.height && clearBox.x + clearBox.width <= after.x + after.width + 1,
      { sidebar, before, after, clearBox })
  })
} catch (error) {
  check('Acceptance setup or workflow', false, error.message)
} finally {
  const errors = runtime.map(error => {
    const response = responses.find(one => one.url === error.url && one.status >= 400)
    if (error.type === 'console' && /401/.test(error.message) && error.url?.includes('/auth/me')) return { ...error, explained: 'The auth/me request has no session before login; a 401 response is expected.' }
    if (error.type === 'console' && /403/.test(error.message) && /\/api\/datasources(\?|$)/.test(error.url || '')) return { ...error, explained: 'The verification space owner lacks datasource administration permission; the source-options request at DatasetsPage.tsx:37 is rejected by the backend. The dataset directory and details use independently authorized APIs.', response }
    if (error.type === 'console' && /422/.test(error.message) && /\/api\/panels\/ask$/.test(error.url || '')) return { ...error, response, issue: 'Unresolved: table datasets have no SourceEngine, so server/internal/business/dashboards/panel_sql.go:34 returns 422; apps/workbench/src/chart-spec/render/ChartCard.tsx:113 is the actual call site.' }
    return { ...error, response }
  })
  const unexplained = errors.filter(one => !one.explained)
  check('No unresolved pageerrors or console errors', unexplained.length === 0, { count: unexplained.length, examples: unexplained.slice(0, 2) })
  check('No AI or external requests', prohibited.length === 0, prohibited)
  check('No API server errors', responses.every(one => one.status < 500), responses.filter(one => one.status >= 500))
  console.log('Browser error summary ' + JSON.stringify({ count: errors.length, examples: errors.slice(0, 3), completeRecord: '.workbuddy/content-browser-results.json' }))
  console.log('Failed response summary ' + JSON.stringify({ count: responses.filter(one => one.status >= 400).length, examples: responses.filter(one => one.status >= 400).slice(0, 3) }))
  const passed = results.filter(one => one.passed).length
  console.log(`SUMMARY ${passed}/${results.length} passed; ${results.length - passed} failed; ${runtime.filter(one => one.type === 'pageerror').length} pageerrors; ${unexplained.filter(one => one.type === 'console').length} unexplained console errors`)
  await writeFile(path.join(root, '.workbuddy', 'content-browser-results.json'), JSON.stringify({ results, measurements, errors, responses: responses.filter(one => one.status >= 400), prohibited, screenshots }, null, 2))
  process.exitCode = passed === results.length ? 0 : 1
  await browser.close()
}
