import { expect, test, type Page } from '@playwright/test'

// Every page must load without browser errors.
test.beforeEach(({ page }) => {
  page.on('pageerror', (error) => {
    throw error
  })
})

test('main page to a file', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: '4 repositories' })).toBeVisible()
  await page.getByRole('link', { name: 'api', exact: true }).click()
  await expect(page.getByText('Add the docs folder')).toBeVisible()
  await page.getByRole('list', { name: 'Files' }).getByRole('link', { name: 'src' }).click()
  await page.getByRole('link', { name: 'app.go' }).click()
  await expect(page).toHaveURL('/acme/api/blob/main/src/app.go')
  await expect(page.locator('.lines')).toContainText('const Name = "api"')
  await page.goBack()
  await expect(page).toHaveURL('/acme/api/tree/main/src')
  await page.reload()
  await expect(page.getByRole('link', { name: 'app.go' })).toBeVisible()
})

test('switch branch', async ({ page }) => {
  await page.goto('/acme/api/tree/main/src')
  await page.getByRole('button', { name: 'main' }).click()
  await page.getByRole('option', { name: 'feature/login' }).click()
  await expect(page).toHaveURL('/acme/api/tree/feature/login/src')
  await expect(page.getByRole('link', { name: 'login.go' })).toBeVisible()
})

test('pasted URL to a pull request and its changes', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Open a GitHub URL').fill('https://github.com/acme/api/pull/40')
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { name: 'Add login #40' })).toBeVisible()
  await expect(page.getByText('requested changes')).toBeVisible()
  await page.getByRole('link', { name: /Files changed/ }).click()
  await expect(page.getByRole('region', { name: 'src/login.go' })).toContainText('+func Login() {}')
})

test('pasted URL that is not supported', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Open a GitHub URL').fill('https://github.com/acme/api/issues/1')
  await page.getByRole('button', { name: 'Open' }).click()
  await expect(page.getByRole('link', { name: 'Open the repository' })).toBeVisible()
})

test('failed run to its log, which scrolls smoothly', async ({ page }) => {
  await page.goto('/acme/api/actions?status=failure')
  await page.getByRole('link', { name: 'Commit for run 1029' }).click()
  await expect(page.getByRole('list', { name: 'Steps of test' })).toContainText('Run tests')
  await page.getByRole('list', { name: 'Jobs', exact: true }).getByRole('link', { name: 'test', exact: true }).click()
  await expect(page.getByText('2,000 earlier lines are omitted')).toBeVisible()
  await expect(page.locator('.line').first()).toContainText('line 2001')
  // Only rows near the screen exist.
  expect(await page.locator('.line').count()).toBeLessThan(200)
  const slowest = await page.evaluate(async () => {
    const frame = () => new Promise<number>(requestAnimationFrame)
    let last = await frame()
    let worst = 0
    for (let i = 0; i < 60; i++) {
      window.scrollBy(0, 1500)
      const now = await frame()
      worst = Math.max(worst, now - last)
      last = now
    }
    return worst
  })
  expect(slowest).toBeLessThan(150)
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight))
  await expect(page.getByText('TestLogin failed')).toBeVisible()
})

test('pipeline graph', async ({ page }) => {
  await page.goto('/acme/api/actions/runs/1027')
  const graph = page.getByRole('list', { name: 'Pipeline graph' })
  await expect(graph.getByText('Matrix: test')).toBeVisible()
  // Cards are as tall as the layout assumes, so nothing sticks out.
  const overflow = await page.locator('.graph-card').evaluateAll((cards) => cards.filter((c) => c.scrollHeight > c.clientHeight).length)
  expect(overflow).toBe(0)
  await graph.getByRole('link', { name: /verify/ }).click()
  await expect(page).toHaveURL('/acme/api/actions/runs/1027/job/10278')
})

test('line link scrolls to the lines', async ({ page }) => {
  await page.goto('/acme/api/blob/main/main.go#L5-L6')
  await expect(page.locator('[data-selected]')).toHaveCount(2)
  await expect(page.locator('[data-selected]').first()).toBeInViewport()
})

test('repository content cannot run scripts', async ({ page }) => {
  await page.goto('/acme/api')
  const readme = page.locator('.markdown')
  await expect(readme.getByRole('heading', { name: 'API' })).toBeVisible()
  await expect(readme.getByAltText('Logo')).toHaveJSProperty('naturalWidth', 1)
  await readme.getByText('bad link').click()
  await page.goto('/acme/api/blob/main/assets/icon.svg')
  await expect(page.getByRole('img', { name: 'assets/icon.svg' })).toBeVisible()
  const pwned = () => page.evaluate(() => (window as unknown as { pwned?: boolean }).pwned)
  expect(await pwned()).toBeUndefined()
  await page.goto('/_api/repos/api/raw?refpath=main/assets/icon.svg')
  expect(await pwned()).toBeUndefined()
})

test('README links open in Octoview', async ({ page }) => {
  await page.goto('/acme/api')
  await page.getByRole('link', { name: 'docs folder' }).click()
  await expect(page).toHaveURL('/acme/api/tree/main/docs') // a directory, although the link looks like a file
  await page.goBack()
  await page.getByRole('link', { name: 'guide' }).click()
  await expect(page.getByRole('heading', { name: 'Guide' })).toBeVisible()
})

test('theme follows the system and can be changed', async ({ page }) => {
  const background = () => page.evaluate(() => getComputedStyle(document.documentElement).backgroundColor)
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.goto('/')
  const dark = await background()
  await page.getByLabel('Theme').selectOption('light')
  expect(await background()).toBe('rgb(255, 255, 255)')
  expect(dark).not.toBe('rgb(255, 255, 255)')
})

const pages = [
  '/', '/acme/api', '/acme/api/tree/main/many', '/acme/api/blob/main/main.go', '/acme/api/blob/main/README.md', '/acme/api/blob/main/assets/large.txt',
  '/acme/api/pulls', '/acme/api/pull/40', '/acme/api/pull/40/commits', '/acme/api/pull/40/checks', '/acme/api/pull/40/files',
  '/acme/api/actions', '/acme/api/actions/runs/1029', '/acme/api/actions/runs/1027', '/acme/api/actions/runs/1029/job/10292', '/acme/empty', '/nope',
]

test.describe('375 pixels wide', () => {
  test.use({ viewport: { width: 375, height: 700 } })
  for (const path of pages) {
    test(path, async ({ page }) => {
      await page.goto(path)
      await page.waitForLoadState('networkidle')
      const [content, view] = await page.evaluate(() => [document.documentElement.scrollWidth, window.innerWidth])
      expect(content).toBeLessThanOrEqual(view)
    })
  }
})

async function tabTo(page: Page, name: RegExp) {
  for (let i = 0; i < 60; i++) {
    await page.keyboard.press('Tab')
    const focused = page.locator(':focus')
    if ((await focused.count()) === 0) continue // after the last control, before wrapping around
    const label = await focused.evaluate((e) => e.getAttribute('aria-label') ?? e.textContent ?? '')
    if (name.test(label.trim())) {
      const outline = await focused.evaluate((e) => getComputedStyle(e).outlineStyle + getComputedStyle(e).boxShadow)
      expect(outline).not.toBe('nonenone') // focus is visible
      return
    }
  }
  throw new Error(`${name} cannot be reached with Tab`)
}

test('keyboard only', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: '4 repositories' })).toBeVisible()
  await tabTo(page, /^api$/)
  await page.keyboard.press('Enter')
  await expect(page.getByText('Add the docs folder')).toBeVisible()

  await tabTo(page, /^main$/)
  await page.keyboard.press('Enter')
  await page.getByRole('option', { name: 'feature/login' }).waitFor()
  await page.keyboard.type('login')
  await expect(page.getByRole('listbox').getByRole('option')).toHaveCount(1)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL('/acme/api/tree/feature/login')

  await tabTo(page, /^Pipelines$/)
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL('/acme/api/actions')
  await expect(page.getByRole('list', { name: 'Pipeline runs' })).toBeVisible()
  await tabTo(page, /^Commit for run 1029$/)
  await page.keyboard.press('Enter')
  await expect(page.getByRole('list', { name: 'Jobs', exact: true })).toBeVisible()
  await tabTo(page, /^Show steps of build$/)
  await page.keyboard.press('Space')
  await expect(page.getByRole('list', { name: 'Steps of build' })).toBeVisible()
})
