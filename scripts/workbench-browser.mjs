import assert from 'node:assert/strict'
import { access } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const preview = process.env.WORKBENCH_PREVIEW || 'http://127.0.0.1:5174'
const api = 'http://127.0.0.1:8099/api'
const username = process.env.WORKBENCH_SMOKE_USER || 'wb17956097806b44-owner'
const prefix = username.replace(/-owner$/, '')
const password = process.env.WORKBENCH_SMOKE_PASSWORD
const spaceA = '0c36c57d-9556-4cb9-92f7-477a2f6d43bf'
const spaceB = '5b131f81-b440-44c6-8ea3-b85bf78a149f'
const results = []
const runtime = []
const responses = []
const aiRequests = []
let fixture

assert.ok(password, 'WORKBENCH_SMOKE_PASSWORD is required')
assert.equal(new URL(preview).hostname, '127.0.0.1', 'Use only the local verification preview')
await access(path.join(root, 'scripts'))
await access(path.join(root, '.workbuddy'))
const browser = await chromium.launch({ executablePath: '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: true })
const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, locale: 'en-US', colorScheme: 'light' })
await context.addInitScript(() => { localStorage.setItem('facetivo.locale', 'en'); localStorage.setItem('facetivo.theme', 'light') })
const page = await context.newPage()
page.setDefaultTimeout(10000)
page.on('pageerror', error => runtime.push({ type: 'pageerror', message: error.message }))
page.on('console', message => {
  if (message.type() === 'error') runtime.push({ type: 'console', message: message.text(), url: message.location().url })
})
page.on('response', response => {
  if (response.url().includes('/api/')) responses.push({ url: response.url(), status: response.status(), method: response.request().method() })
})
page.on('request', request => {
  if (request.method() === 'POST' && /\/(turns|chat|complete|completions)(\/|$)/.test(new URL(request.url()).pathname)) {
    aiRequests.push({ url: request.url(), method: request.method() })
  }
})

function check(name, valid, detail = undefined) {
  results.push({ name, passed: Boolean(valid), detail })
  console.log(`${valid ? 'PASS' : 'FAIL'} ${name}${detail === undefined ? '' : `: ${JSON.stringify(detail)}`}`)
}
async function test(name, action) {
  try { await action() } catch (error) {
    check(name, false, error.message.replace(/\u001b\[[0-9;]*m/g, '').split('\n').slice(0, 3).join(' '))
    console.log('DIAGNOSTIC ' + JSON.stringify(await page.locator('[role="dialog"], .wb-explore-config, .wb-global-head').evaluateAll(nodes => nodes.map(node => ({ cls: node.className,
      text: node.textContent?.slice(0, 450), hidden: node.hidden, inert: node.inert, width: node.getBoundingClientRect().width })))))
  }
}
async function get(endpoint, query = {}) {
  const response = await context.request.get(`${api}${endpoint}?${new URLSearchParams(query)}`)
  assert.equal(response.status(), 200, `GET ${endpoint} returned ${response.status()}`)
  return response.json()
}
async function go(route) {
  await page.goto(preview + route, { waitUntil: 'domcontentloaded' })
  await page.locator('.wb-global-head').waitFor()
}
async function ready(selector) { await page.locator(selector).first().waitFor({ state: 'visible' }) }
async function screenshot(name) {
  const target = path.join(root, '.workbuddy', `workbench-opt-${name}.png`)
  await page.screenshot({ path: target, fullPage: true })
  console.log(`SCREENSHOT ${target}`)
}
async function login() {
  await page.goto(`${preview}/login?returnTo=${encodeURIComponent(`/s/${spaceA}/datasets`)}`)
  await page.locator('#identifier').fill(username)
  await page.locator('#password').fill(password)
  const logged = page.waitForResponse(response => response.url().endsWith('/auth/login') && response.request().method() === 'POST')
  await page.locator('button[type=submit]').click()
  assert.equal((await logged).status(), 200, 'Real browser login must succeed')
  await page.waitForURL(`**/s/${spaceA}/datasets`)
  await ready('.wb-global-head')
  check('Real login with fixture account', true)
  const [docs, presets, dashboards, datasets, providers, groups] = await Promise.all([
    get('/documents', { group: spaceA, pageSize: '100' }),
    get('/presets', { home: spaceA, q: prefix, pageSize: '100' }),
    get('/dashboards', { group: spaceA, q: prefix, pageSize: '100' }),
    get('/datasets', { home: spaceA, q: prefix, pageSize: '100' }),
    get('/providers', { q: prefix, pageSize: '100' }),
    get('/groups', { q: prefix, pageSize: '100' }),
  ])
  fixture = { docs: docs.items, presets: presets.items, dashboards: dashboards.items, datasets: datasets.items,
    providers: providers.items, groups: groups.items }
  assert.ok(fixture.groups.some(group => group.id === spaceA) && fixture.groups.some(group => group.id === spaceB), 'Fixture groups must match')
  check('Document fixture list stays in space A', docs.items.length > 0 && docs.items.every(document => document.groupId === spaceA))
  console.log('FIXTURES ' + JSON.stringify({ docs: docs.items.map(({ id, title, ownerId, format }) => ({ id, title, ownerId, format })),
    presets: presets.items.map(({ id, key, title }) => ({ id, key, title })), dashboards: dashboards.items.map(({ id, name }) => ({ id, name })),
    datasets: datasets.items.map(({ id, slug, name }) => ({ id, slug, name })),
    providers: providers.items.map(({ id, name, models, ownerId }) => ({ id, name, models, ownerId })) }))
}

async function filterDatasets(value, expectedCount) {
  const search = page.getByRole('textbox', { name: 'Search datasets' })
  const finished = page.waitForResponse(response => {
    const url = new URL(response.url())
    return url.pathname === '/api/workbench/datasets' && url.searchParams.get('q') === value && response.status() === 200
  })
  await search.fill(value)
  await finished
  await page.waitForFunction(count => document.querySelectorAll('.wb-dataset-entry').length === count, expectedCount)
}
async function layout(label) {
  const geometry = await page.evaluate(() => {
    const rect = selector => {
      const node = document.querySelector(selector)
      if (!node) return null
      const box = node.getBoundingClientRect()
      return { x: box.x, y: box.y, w: box.width, h: box.height, right: box.right, bottom: box.bottom }
    }
    return { viewport: innerWidth, pageWidth: document.documentElement.scrollWidth,
      title: rect('.wb-main-head .wb-page-title'), input: rect('.wb-dataset-toolbar input'),
      tools: rect('.wb-dataset-toolbar'), account: rect('.wb-global-account'), host: rect('.wb-page-host') }
  })
  const { title, input, account } = geometry
  check(`${label} no horizontal overflow`, geometry.pageWidth <= geometry.viewport + 1, geometry)
  if (title && input) check(`${label} dataset title/search do not overlap`,
    title.right <= input.x + 1 || input.right <= title.x + 1 || title.bottom <= input.y + 1 || input.bottom <= title.y + 1,
    { title, input })
  check(`${label} account remains at top right`, account.x > geometry.viewport * 0.55 && account.right <= geometry.viewport + 1 && account.y < 60,
    account)
}
async function closeModal() {
  const dialog = page.getByRole('dialog')
  if (await dialog.count()) { await dialog.getByRole('button', { name: 'Close', exact: true }).first().click(); await dialog.waitFor({ state: 'hidden' }) }
}
function effectiveRuntimeErrors() {
  return runtime.filter(error => {
    if (error.type === 'pageerror') return true
    if (/\.(png|jpg|jpeg|webp|gif|svg)(\?|$)/i.test(error.url || '')) return false
    if (error.url?.includes('/auth/me') && /401/.test(error.message)) return false
    if (/403/.test(error.message) && /\/api\/(datasources|providers|groups)/.test(error.url || '')) return false
    return true
  })
}

try {
  await login()
  const document = fixture.docs.find(one => one.title.includes('Document A'))
  const preset = fixture.presets.find(one => one.key === `${prefix}-same`)
  const dashboard = fixture.dashboards.find(one => one.name === `${prefix} Dashboard A`)
  assert.ok(document && preset && dashboard, 'Required fixture resources must exist')

  await test('Desktop top navigation and account preferences', async () => {
    check('Sidebar has no account menu', await page.locator('#wb-navigation [aria-label="Account menu"]').count() === 0)
    check('Account menu appears once in global header', await page.locator('.wb-global-head [aria-label="Account menu"]').count() === 1)
    check('Global header has no Platform entry', await page.locator('.wb-global-head a, .wb-global-head button').filter({ hasText: /\bPlatform\b/ }).count() === 0)
    await page.getByRole('button', { name: 'Account menu', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Account preferences' }).click()
    await ready('[role="dialog"]')
    check('Account preferences opens from top-right account', await page.getByRole('dialog').getByText('Account preferences', { exact: true }).count() === 1)
    await closeModal()
    await page.locator('.wb-people-link').click()
    await page.waitForURL(`**/s/${spaceA}/members`)
    await page.waitForFunction(() => /AAA Filler|Owner/.test(document.querySelector('.wb-page-host')?.textContent || ''))
    check('Top-right People opens current space roster', page.url().endsWith(`/s/${spaceA}/members`))
  })

  for (const width of [1440, 1024, 390]) {
    await test(`Dataset layout ${width}`, async () => {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
      await go(`/s/${spaceA}/datasets`)
      await page.getByRole('textbox', { name: 'Search datasets' }).waitFor()
      const data = await get('/workbench/datasets', { home: spaceA, q: prefix, groupBy: 'domain', pageSize: '20' })
      await filterDatasets(prefix, data.sections.reduce((count, section) => count + section.items.length, 0))
      await layout(`${width}px`)
      check(`${width}px dataset filtering stays in space A`, page.url().includes(`/s/${spaceA}/datasets`) &&
        (await page.locator('.wb-dataset-entry .dataset-row-name').allTextContents()).every(text => text.includes(prefix)))
      if (width === 1440) await screenshot('desktop')
      if (width === 390) {
        const button = page.getByRole('button', { name: 'Open navigation', exact: true })
        const fallback = page.locator('.wb-global-head .wb-pane-switch')
        await (await button.count() ? button : fallback).click()
        await ready('.wb-mobile-navigation:not([hidden])')
        check('Phone navigation drawer opens without account duplication',
          await page.locator('.wb-mobile-navigation [aria-label="Account menu"]').count() === 0)
        await page.keyboard.press('Escape')
        await page.locator('.wb-mobile-navigation:not([hidden])').waitFor({ state: 'hidden' })
        check('Phone Escape closes drawer and restores trigger focus',
          await fallback.evaluate(node => node === document.activeElement))
      }
    })
  }

  await test('Document editing preserves draft across preview layouts', async () => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await go(`/s/${spaceA}/doc/${document.id}`)
    await ready('.wb-doc-head')
    const edit = page.locator('.wb-doc-mode')
    if (await edit.count()) await edit.click()
    await ready('.wb-doc-title')
    await ready('.monaco-editor')
    const title = page.locator('.wb-doc-title')
    const original = await title.inputValue()
    const drafted = `${prefix} Browser document draft`
    await title.fill(drafted)
    check('Document editor accepts dirty draft', await title.inputValue() === drafted)
    await page.locator('.wb-main-head > .wb-pane-switch').click()
    check('Document draft survives tree panel toggle', await title.inputValue() === drafted)
    await page.locator('.wb-main-head > .wb-pane-switch').click()
    const preview = page.getByRole('button', { name: 'Preview', exact: true })
    await preview.focus()
    await page.keyboard.press('Enter')
    await ready('.wb-doc-preview')
    check('Keyboard preview selects its control', await preview.getAttribute('aria-pressed') === 'true')
    await page.getByRole('button', { name: 'Source', exact: true }).click()
    await ready('.monaco-editor')
    check('Returning to source preserves the dirty title', await title.inputValue() === drafted)
    await title.fill(original)
    const quit = page.locator('.wb-doc-quit')
    await quit.click()
    await ready('.wb-doc-mode')
    await page.locator('#wb-navigation a').filter({ hasText: 'Datasets' }).click()
    if (await page.getByRole('dialog').count()) await page.getByRole('dialog').getByRole('button', { name: /Save changes/ }).click()
    await page.waitForURL(`**/s/${spaceA}/datasets`)
    await ready('.wb-main-head input')
    check('Switching away from document leaves nonblank workbench', await page.locator('.wb-main-head input').isVisible())
  })

  for (const width of [1024, 390]) {
    await test(`Compact document keyboard preview ${width}`, async () => {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
      await go(`/s/${spaceA}/doc/${document.id}`)
      await ready('.wb-doc-head')
      if (await page.locator('.wb-doc-mode').count()) await page.locator('.wb-doc-mode').click()
      await ready('.monaco-editor')
      const preview = page.getByRole('button', { name: 'Preview', exact: true })
      await preview.focus()
      await page.keyboard.press('Enter')
      await ready('.wb-doc-preview')
      check(`${width}px compact preview occupies the editor`, await page.locator('.wb-document-source').isHidden() && await preview.getAttribute('aria-pressed') === 'true')
      await page.getByRole('button', { name: 'Source', exact: true }).focus()
      await page.keyboard.press('Enter')
      await ready('.monaco-editor')
      check(`${width}px compact preview returns to the real editor`, await page.locator('.monaco-editor').isVisible())
      await page.locator('.wb-doc-quit').click()
      await ready('.wb-doc-mode')
    })
  }

  await test('Preset search preserves dirty editor', async () => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await go(`/s/${spaceA}/handbook/${encodeURIComponent(preset.id)}?tab=${preset.kind}s&edit=1`)
    await ready('#preset-title')
    const title = page.locator('#preset-title')
    const original = await title.inputValue()
    const dirty = `${prefix} Browser unsaved preset`
    await title.fill(dirty)
    const search = page.locator('.wb-pane-search input')
    if (!await search.isVisible()) await page.locator('.wb-main-head > .wb-pane-switch').click()
    await search.fill(`${prefix}-absent`)
    await page.waitForResponse(response => response.url().includes('/api/workbench/presets?') && new URL(response.url()).searchParams.get('q') === `${prefix}-absent`)
    check('Preset search changes list without dropping dirty detail', await title.inputValue() === dirty)
    check('Preset dirty Save remains enabled after zero-result search', await page.locator('.preset-actions').getByRole('button', { name: 'Save', exact: true }).isEnabled())
    await search.fill(prefix)
    await page.waitForResponse(response => response.url().includes('/api/workbench/presets?') && new URL(response.url()).searchParams.get('q') === prefix)
    check('Preset draft survives restoring search results', await title.inputValue() === dirty)
    await page.locator('#wb-navigation a').filter({ hasText: 'Documents' }).click()
    await ready('[role="dialog"]')
    check('Leaving dirty preset shows unsaved confirmation', await page.getByRole('dialog').isVisible())
    await page.getByRole('dialog').getByRole('button', { name: 'Keep editing', exact: true }).click()
    check('Keep editing preserves preset changes', await title.inputValue() === dirty)
    await title.fill(original)
  })

  await test('Dark danger button contrast and keyboard activation', async () => {
    await page.getByRole('button', { name: 'Account menu', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Account preferences' }).click()
    const modal = page.getByRole('dialog')
    await modal.getByLabel('Appearance', { exact: true }).selectOption('dark')
    check('Appearance preferences switch the real theme', await page.locator('html').getAttribute('data-theme') === 'dark')
    await closeModal()
    await page.locator('.preset-actions').getByRole('button', { name: 'Delete', exact: true }).focus()
    await page.keyboard.press('Enter')
    await ready('[role="dialog"] .btn-danger')
    const contrast = await page.locator('[role="dialog"] .btn-danger').evaluate(button => {
      const css = getComputedStyle(button)
      const rgb = color => color.match(/[\d.]+/g).slice(0, 3).map(Number)
      const lum = color => rgb(color).map(v => { const s = v / 255; return s <= .04045 ? s / 12.92 : ((s + .055) / 1.055) ** 2.4 })
        .reduce((sum, v, i) => sum + v * [.2126, .7152, .0722][i], 0)
      const a = lum(css.color), b = lum(css.backgroundColor)
      return { foreground: css.color, background: css.backgroundColor, ratio: (Math.max(a, b) + .05) / (Math.min(a, b) + .05) }
    })
    check('Dark danger button text contrast meets WCAG AA', contrast.ratio >= 4.5, contrast)
    const cancel = page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true })
    await cancel.focus(); await page.keyboard.press('Enter')
    await page.getByRole('dialog').waitFor({ state: 'hidden' })
    check('Keyboard cancels danger dialog without deletion', await page.locator('#preset-title').isVisible())
  })

  for (const width of [1440, 1024]) {
    await test(`Dashboard Explore draft ${width}`, async () => {
      await page.setViewportSize({ width, height: 1000 })
      await go(`/s/${spaceA}/dashboard/${dashboard.id}`)
      await ready('.wb-dashboard-name')
      const boardPath = new URL(page.url()).pathname
      const boardName = page.locator('.wb-dashboard-name')
      const original = await boardName.inputValue()
      const boardDraft = `${prefix} Browser dashboard ${width}`
      await boardName.fill(boardDraft)
      await page.getByRole('button', { name: 'Add to dashboard', exact: true }).click()
      await page.getByRole('menuitem', { name: 'Data panel', exact: true }).click()
      await page.waitForURL((url) => url.pathname === boardPath + '/explore')
      await ready('.wb-explore-title')
      if (await page.getByRole('dialog').count()) {
        await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click()
        await page.getByRole('dialog').waitFor({ state: 'hidden' })
      }
      await page.getByRole('tab', { name: 'Content', exact: true }).click()
      const field = page.locator('#wb-explore-config input').first()
      await field.waitFor()
      const panelDraft = `${prefix} Browser panel ${width}`
      await field.fill(panelDraft)
      await page.getByRole('button', { name: 'All dashboards', exact: true }).click()
      await ready('[role="dialog"]')
      await page.getByRole('dialog').getByRole('button', { name: 'Leave and keep draft', exact: true }).click()
      await page.waitForURL((url) => url.pathname === boardPath)
      await ready('.wb-dashboard-name')
      check(`${width}px Explore Back preserves dashboard dirty name`, await boardName.inputValue() === boardDraft)
      await page.getByRole('button', { name: 'Add to dashboard', exact: true }).click()
      await page.getByRole('menuitem', { name: 'Data panel', exact: true }).click()
      await ready('.wb-explore-title')
      if (await page.getByRole('dialog').count()) {
        await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click()
        await page.getByRole('dialog').waitFor({ state: 'hidden' })
      }
      await page.getByRole('tab', { name: 'Content', exact: true }).click()
      await ready('#wb-explore-config input')
      check(`${width}px reentering Explore restores panel draft`, await field.inputValue() === panelDraft)
      await page.getByRole('button', { name: 'All dashboards', exact: true }).click()
      await ready('[role="dialog"]')
      await page.getByRole('dialog').getByRole('button', { name: 'Leave and keep draft', exact: true }).click()
      await ready('.wb-dashboard-name')
      await boardName.fill(original)
    })
  }

  await test('Phones open document and dashboard editor links in the reader', async () => {
    await page.setViewportSize({ width: 390, height: 844 })
    await go(`/s/${spaceA}/dashboard/${dashboard.id}/explore`)
    await ready('.wb-dashboard-flow[data-reading-phone]')
    check('Dashboard reader excludes editing and retains export', await page.locator('.wb-explore-title, .wb-dashboard-name').count() === 0 &&
      await page.getByRole('button', { name: 'Export', exact: true }).isVisible())
    await go(`/s/${spaceA}/doc/${document.id}?edit=1`)
    await ready('.wb-doc-reading-text')
    check('Document reader excludes editing and strips the edit flag', await page.locator('.wb-doc-mode, .wb-document-toolbar, .monaco-editor').count() === 0 &&
      !new URL(page.url()).searchParams.has('edit'))
  })

  await test('Conversation artifact route and maximized auxiliary pane', async () => {
    const provider = fixture.providers.find(one => one.name === `${prefix} Provider`)
    assert.ok(provider, 'Use only the owner fixture provider')
    const model = provider.models.find(one => one.id === 'smoke-model')
    assert.ok(model, 'Use only the non-LLM smoke model')
    const response = await context.request.post(`${api}/conversations`, { data: { title: `${prefix} Browser artifact verification`, providerId: provider.id,
      modelId: model.id, contextWindow: model.contextWindows[0].value, reasoningEffort: '', groupId: spaceA } })
    assert.equal(response.status(), 201, 'Conversation API creates an empty fixture conversation')
    const { conversation } = await response.json()
    check('Artifact fixture conversation is created without any AI turn', true, { id: conversation.id })
    for (const width of [1440, 1024, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 })
      await go(`/s/${spaceA}/c/${conversation.id}?artifact=${document.id}`)
      await ready('.wb-doc-head')
      check(`${width}px documentID artifact route renders document`, await page.locator('.wb-doc-read-title').first().innerText() === document.title)
      if (width >= 768) {
        const panel = page.locator('.wb-artifacts')
        await panel.waitFor()
        check(`${width}px artifact toolbar offers one link to the full document`,
          await panel.getByRole('link', { name: 'Open as page', exact: true }).count() === 1 &&
          await panel.getByRole('link', { name: 'Open document', exact: true }).count() === 0)
        const bounds = () => page.evaluate(() => {
          const rect = selector => {
            const box = document.querySelector(selector).getBoundingClientRect()
            return { left: box.left, top: box.top, right: box.right, bottom: box.bottom }
          }
          return { pane: rect('.wb-artifacts'), tabs: rect('.wb-artifacts > .wb-tabs'),
            head: rect('.wb-chat-pane > .wb-main-head'), main: rect('.wb-chat-pane') }
        })
        const aligned = ({ pane, tabs, head, main }) => head.right <= pane.left &&
          Math.abs(head.top - tabs.top) <= 1 && Math.abs(head.bottom - tabs.bottom) <= 1 &&
          Math.abs(pane.bottom - main.bottom) <= 1
        const split = await bounds()
        check(`${width}px artifact tabs run alongside the conversation header`, aligned(split), split)
        await panel.getByRole('button', { name: 'Widen the right panel', exact: true }).click()
        await page.waitForFunction(() => document.querySelector('.wb-artifacts')?.getAttribute('data-expanded') === 'true')
        const expanded = await bounds()
        check(`${width}px maximized artifacts fill the workspace`, ['left', 'top', 'right', 'bottom'].every(edge =>
          Math.abs(expanded.pane[edge] - expanded.main[edge]) <= 1), expanded)
        await panel.getByRole('button', { name: 'Restore the panel width', exact: true }).click()
        const restored = await bounds()
        check(`${width}px restoring artifacts realigns the headers`, aligned(restored), restored)
        await panel.getByRole('button', { name: 'Widen the right panel', exact: true }).click()
        await page.locator('#wb-navigation a[href$="/doc"]').click()
        await ready('.wb-document-library')
        check(`${width}px switching to Documents after maximization opens the library`,
          await page.locator('.wb-document-library').isVisible() && await page.locator('.wb-artifacts').count() === 0)
      } else {
        check('Phone artifact route occupies primary content', await page.locator('.aui-artifact-route').isVisible())
        check('Phone readers have a single link to the full document', await page.getByRole('link', { name: 'Open document', exact: true }).count() === 1)
        await page.getByRole('button', { name: 'Back to conversation', exact: true }).click()
        await ready('.wb-composer')
        const attachments = page.getByRole('button', { name: 'Open attachments', exact: true })
        check('Phone artifact back returns focus to the attachments button', await attachments.evaluate(button => button === document.activeElement))
        await attachments.click()
        await ready('.wb-doc-head')
        await page.locator('.wb-global-head .wb-pane-switch').click()
        await ready('.wb-mobile-navigation:not([hidden])')
        await page.locator('#wb-navigation a[href$="/doc"]').click()
        await ready('.wb-pane-inner')
        check('Phone switching to Documents after artifact is not blank', await page.locator('.wb-pane-inner').isVisible())
      }
    }
  })

  const errors = effectiveRuntimeErrors()
  check('No unexpected browser pageerror or console error', errors.length === 0, errors)
  check('No real AI traffic was sent', aiRequests.length === 0, aiRequests)
  const passed = results.filter(one => one.passed).length
  console.log(`SUMMARY ${passed}/${results.length} passed; ${results.length - passed} failed; ${runtime.filter(one => one.type === 'pageerror').length} pageerrors; ${errors.filter(one => one.type === 'console').length} unexpected console errors`)
  console.log('REQUESTS ' + JSON.stringify({ total: responses.length, forbidden: responses.filter(one => one.status === 403).length, serverErrors: responses.filter(one => one.status >= 500) }))
  process.exitCode = passed === results.length ? 0 : 1
} finally {
  await browser.close()
}
