import assert from 'node:assert/strict'
import { access, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const origin = new URL(process.env.WORKBENCH_PREVIEW || 'http://127.0.0.1:5174').origin
assert.equal(new URL(origin).hostname, '127.0.0.1')
const user = process.env.WORKBENCH_SMOKE_USER
const password = process.env.WORKBENCH_SMOKE_PASSWORD
const home = process.env.WORKBENCH_SMOKE_HOME
assert.ok(user && password && home, 'An explicit local verification account and space are required')
await access(path.join(root, '.workbuddy'))
const browser = await chromium.launch({ executablePath: process.env.WORKBENCH_CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', headless: true })
const results = [], errors = [], prohibited = [], screenshots = []
const check = (name, valid, detail) => {
  results.push({ name, passed: Boolean(valid), detail })
  console.log(`${valid ? 'PASS' : 'FAIL'} ${name}${detail === undefined ? '' : ` ${JSON.stringify(detail)}`}`)
}

try {
  for (const theme of ['light', 'dark']) {
    for (const width of [1440, 1024, 390]) {
      const context = await browser.newContext({ viewport: { width, height: width === 390 ? 844 : 1000 } })
      await context.addInitScript(theme => {
        localStorage.setItem('facetivo.theme', theme)
        localStorage.setItem('facetivo.locale', 'en')
        for (const key of ['docs', 'handbook', 'datasets', 'explore.fields', 'explore.config']) localStorage.setItem(`wb.pane.${key}`, '1')
      }, theme)
      await context.route('**/*', async route => {
        const request = route.request(), url = new URL(request.url())
        if (url.hostname !== '127.0.0.1' && !['data:', 'blob:'].includes(url.protocol) || request.method() === 'POST' && /\/(turns|generate|complete)(\/|$)/.test(url.pathname)) {
          prohibited.push(url.pathname)
          await route.abort('blockedbyclient')
        } else await route.continue()
      })
      const page = await context.newPage()
      page.setDefaultTimeout(12000)
      page.on('pageerror', error => errors.push(error.message))
      const label = `${width} ${theme}`
      const go = async route => page.goto(`${origin}/s/${home}${route}`, { waitUntil: 'domcontentloaded' })
      const get = async (route, params = {}) => {
        const response = await context.request.get(`${origin}/api${route}?${new URLSearchParams(params)}`, { maxRedirects: 0 })
        assert.equal(response.status(), 200, route)
        return response.json()
      }
      const shot = async name => {
        const file = path.join(root, '.workbuddy', `skeleton-${name}-${width}-${theme}.png`)
        await page.screenshot({ path: file })
        screenshots.push(file)
      }
      const geometry = async name => {
        await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
        const size = await page.evaluate(() => {
          const head = document.querySelector('.wb-main-head')?.getBoundingClientRect()
          const rail = document.querySelector('#wb-navigation')?.getBoundingClientRect()
          const content = document.querySelector('.wb-page-host')?.getBoundingClientRect()
          const controls = [...document.querySelectorAll('.wb-main-head button, .wb-main-head input')].map(node => node.getBoundingClientRect()).filter(rect => rect.width && rect.height)
          return { page: document.documentElement.scrollWidth, viewport: innerWidth, head: head?.height, rail: rail?.width, content: content?.width,
            controlsContained: controls.every(rect => head && rect.top >= head.top - 1 && rect.bottom <= head.bottom + 1 && rect.left >= head.left - 1 && rect.right <= head.right + 1) }

        })
        check(`${label} ${name} has no horizontal overflow`, size.page <= size.viewport + 1, size)
        check(`${label} ${name} keeps a usable page header`, size.head >= 48 && size.head <= (width < 768 ? 140 : 50), size)
        check(`${label} ${name} keeps actions inside the header`, size.controlsContained, size)
        if (width < 768) check(`${label} ${name} has full-width content without a left rail`, size.rail === 0 && size.content === width, size)
      }
      try {
        await page.goto(`${origin}/login`)
        await page.locator('#identifier').fill(user)
        await page.locator('#password').fill(password)
        await page.locator('button[type=submit]').click()
        await page.waitForURL('**/s/me')
        const [docs, presets, dashboards, datasets] = await Promise.all([
          get('/documents', { group: home, pageSize: '100' }), get('/presets', { home, pageSize: '100' }),
          get('/dashboards', { group: home, pageSize: '100' }), get('/datasets', { home, pageSize: '100' }),
        ])
        const doc = docs.items.find(one => one.title.includes('Document A'))
        const preset = presets.items.find(one => one.key.endsWith('-same'))
        const dashboard = dashboards.items.find(one => one.name.includes('Dashboard A'))
        const dataset = datasets.items.find(one => one.name.includes('content-rich'))
        assert.ok(doc && preset && dashboard && dataset, 'Existing isolated verification resources are required')
        if (width === 390) {
          const trigger = page.getByRole('button', { name: 'Navigation', exact: true })
          await trigger.click()
          const nav = page.getByRole('dialog', { name: 'Navigation', exact: true })
          await nav.waitFor()
          const bounds = await nav.boundingBox()
          check(`${label} navigation opens as a full-width view, not a side panel`, bounds.x === 0 && bounds.width === width, bounds)
          check(`${label} navigation preserves the current content underneath`, await page.locator('.wb-page-host').getAttribute('inert') !== null)
          await page.keyboard.press('Escape')
          await nav.waitFor({ state: 'hidden' })
          check(`${label} closing navigation restores the top trigger`, await trigger.evaluate(node => node === document.activeElement))
        }

        await go('')
        const more = page.getByRole('button', { name: 'More actions', exact: true })
        await more.waitFor()
        const writing = await page.locator('.wb-rich-input').boundingBox(), toolbar = await page.locator('.wb-composer-bar').boundingBox()
        check(`${label} chat writing remains larger than the toolbar`, writing.height > toolbar.height && writing.height >= 112, { writing, toolbar })
        check(`${label} chat toolbar stays on one row with unprefixed pickers`, toolbar.height <= 44 && await page.locator('.wb-composer-bar .wb-picker').count() === 2 && await page.locator('.wb-composer-bar .wb-picker-kind').count() === 0, toolbar)
        for (const name of ['Agent', 'Model']) {
          const trigger = page.getByRole('button', { name: new RegExp(`^${name}:`) })
          await trigger.waitFor()
          await trigger.click()
          const dialog = page.getByRole('dialog', { name, exact: true })
          await dialog.waitFor()
          const bounds = await dialog.boundingBox()
          check(`${label} ${name} picker stays inside the viewport`, bounds.x >= 8 && bounds.x + bounds.width <= width - 8 && bounds.y >= 8 && bounds.y + bounds.height <= (width === 390 ? 844 : 1000) - 8, bounds)
          const triggerBounds = await trigger.boundingBox()
          check(`${label} ${name} picker prefers left alignment and only shifts to fit`, Math.abs(bounds.x - Math.max(8, Math.min(triggerBounds.x, width - bounds.width - 8))) < 1, { trigger: triggerBounds, popup: bounds })
          await page.keyboard.press('Escape')
          check(`${label} ${name} picker returns focus to its own trigger`, await trigger.evaluate(node => node === document.activeElement))
        }
        await geometry('chat'); await shot('chat')

        await go(`/datasets/${dataset.id}`)
        const fieldSearch = page.locator('.wb-dataset-field-toolbar input')
        await fieldSearch.waitFor()
        const fieldIdentity = await fieldSearch.elementHandle()
        await fieldSearch.fill('revenue')
        if (width === 390) {
          await page.getByRole('button', { name: 'Back to Datasets', exact: true }).click()
          await page.locator('.wb-dataset-directory').waitFor()
          check(`${label} dataset list view keeps the resource address`, page.url().endsWith(`/datasets/${dataset.id}`))
          await page.getByRole('button', { name: 'Back to content', exact: true }).click()
        } else {
          const handle = page.locator('.wb-datasets-body > .wb-pane-resize')
          await handle.waitFor()
          const initial = Number(await handle.getAttribute('aria-valuenow'))
          await handle.focus(); await page.keyboard.press('ArrowRight')
          check(`${label} dataset separator adjusts width`, Number(await handle.getAttribute('aria-valuenow')) === initial + 16)
          const box = await handle.boundingBox()
          await page.mouse.move(box.x + 4, box.y + 100); await page.mouse.down()
          await page.mouse.move(box.x + 68, box.y + 100, { steps: 6 }); await page.mouse.up()
          const preferred = await handle.getAttribute('aria-valuenow')
          check(`${label} dataset separator supports pointer resize`, Number(preferred) > initial + 16)
          await page.getByRole('button', { name: 'Hide Datasets', exact: true }).click()
          check(`${label} dataset content expands without a directory`, await page.locator('.wb-dataset-directory').isHidden())
          await page.getByRole('button', { name: 'Show Datasets', exact: true }).click()
          check(`${label} dataset directory restores its chosen width`, await handle.getAttribute('aria-valuenow') === preferred)
        }
        check(`${label} dataset inspector keeps its local state and DOM`, await fieldSearch.inputValue() === 'revenue' && await fieldSearch.evaluate((node, previous) => node === previous, fieldIdentity))
        await fieldSearch.fill('')
        await geometry('datasets'); await shot('datasets')

        await go(`/handbook/${encodeURIComponent(preset.id)}?tab=${preset.kind}s&edit=1`)
        const title = page.locator('#preset-title')
        await title.waitFor()
        const original = await title.inputValue(), draft = `${original} layout draft`, identity = await title.elementHandle()
        await title.fill(draft)
        if (width === 390) {
          await page.getByRole('button', { name: 'Back to Handbook', exact: true }).click()
          check(`${label} list switch does not open an unsaved dialog`, await page.getByRole('dialog').count() === 0)
          await page.getByRole('button', { name: 'Back to content', exact: true }).click()
        } else {
          await page.getByRole('button', { name: 'Hide Handbook', exact: true }).click()
          await page.getByRole('button', { name: 'Show Handbook', exact: true }).click()
        }
        check(`${label} editor survives directory switching`, await title.inputValue() === draft && await title.evaluate((node, previous) => node === previous, identity))
        const primary = await page.locator('.preset-actions .btn-primary').evaluate(node => ({ bg: getComputedStyle(node).backgroundColor, fg: getComputedStyle(node).color }))
        check(`${label} primary action is neutral and readable`, primary.bg !== primary.fg, primary)
        await geometry('presets'); await shot('presets')
        await title.fill(original)

        await go(`/doc/${doc.id}`)
        await page.locator('.wb-doc-reading-text').waitFor()
        if (width === 390) {
          await page.getByRole('button', { name: 'Back to Document tree', exact: true }).click()
          await page.getByRole('button', { name: 'Back to content', exact: true }).click()
        } else {
          const handle = page.locator('.wb-pane-resize')
          await handle.focus(); await page.keyboard.press('ArrowRight')
        }
        await geometry('documents'); await shot('documents')

        await go(`/dashboard/${dashboard.id}/explore/contentbar`)
        if (width === 390) {
          await page.locator('.wb-dashboard-flow[data-reading-phone]').waitFor()
          check(`${label} editor link opens the read-only dashboard`, await page.locator('.wb-explore-title, .wb-dashboard-name').count() === 0)
          await geometry('dashboards'); await shot('dashboards')
          continue
        }
        await page.locator('.wb-explore-title').waitFor()
        if (!(await page.locator('.wb-explore-mobile-tabs').isVisible())) {
          const handles = page.locator('.wb-explore-body > .wb-pane-resize')
          await handles.first().waitFor()
          check(`${label} canvas has two adjustable boundaries`, await handles.count() === 2)
          await handles.first().focus(); await page.keyboard.press('ArrowRight')
          await handles.last().focus(); await page.keyboard.press('ArrowLeft')
          const chosen = await handles.evaluateAll(nodes => nodes.map(node => node.getAttribute('aria-valuenow')))
          await page.getByRole('button', { name: 'Focus canvas', exact: true }).click()
          check(`${label} focus removes both auxiliary panels`, await page.locator('.wb-explore-fields').isHidden() && await page.locator('.wb-explore-config').isHidden())
          await page.getByRole('button', { name: 'Exit focus', exact: true }).click()
          check(`${label} focus restores panel widths`, JSON.stringify(await handles.evaluateAll(nodes => nodes.map(node => node.getAttribute('aria-valuenow')))) === JSON.stringify(chosen))
        } else {
          const tabs = page.locator('.wb-explore-mobile-tabs [role=tab]')
          await tabs.first().waitFor()
          check(`${label} limited-width canvas uses three working views`, await tabs.count() === 3)
          await tabs.first().click()
          const field = page.locator('.wb-explore-search input')
          await field.fill('region')
          await tabs.last().click(); await tabs.first().click()
          check(`${label} canvas view switching keeps field search`, await field.inputValue() === 'region')
          await tabs.nth(1).click()
        }
        await geometry('explore'); await shot('explore')
      } catch (error) {
        check(`${label} acceptance flow`, false, error.message)
      } finally { await context.close() }
    }
  }
} finally {
  check('No browser pageerrors', errors.length === 0, errors)
  check('No AI or external requests', prohibited.length === 0, prohibited)
  await writeFile(path.join(root, '.workbuddy', 'skeleton-browser-results.json'), JSON.stringify({ results, errors, prohibited, screenshots }, null, 2))
  const passed = results.filter(one => one.passed).length
  console.log(`SUMMARY ${passed}/${results.length} passed`)
  process.exitCode = passed === results.length ? 0 : 1
  await browser.close()
}
