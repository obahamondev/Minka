import { expect } from '@playwright/test'
import { join } from 'node:path'
import assert from 'node:assert/strict'
import { auditPage } from './accessibility.mjs'

// Break one read, then reconnect to the real packaged API. No replacement
// responses or successful authentication are injected into this journey.
export async function checkEntry(page, origin, out, checks) {
  const capture = async (name) => {
    await page.evaluate(() => document.fonts.ready)
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true)
    await page.screenshot({
      path: join(out, 'minka-' + name + '.png'),
      fullPage: true,
      animations: 'disabled',
    })
  }
  const waiting = Promise.withResolvers()
  await page.route(
    origin + '/api/v1/capabilities',
    async (route) => {
      await waiting.promise
      await route.abort('failed')
    },
    { times: 1 },
  )
  try {
    await page.goto(origin, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('status')).toContainText('Connecting to the control plane')
  } finally {
    waiting.resolve()
  }
  await expect(page.getByRole('alert')).toContainText('private console is unavailable')
  await expect(page.getByLabel('Password')).toHaveCount(0)
  await expect(page.locator('[data-open-pilot]')).toBeVisible()
  await page.getByRole('button', { name: 'Retry connection' }).press('Enter')
  await expect(page.getByRole('heading', { name: 'Welcome back' })).toBeVisible()
  await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1)
  await expect(page.locator('.entry-proof')).toContainText('1,373 tokens')
  await expect(page.locator('.entry-proof')).toContainText('3/3 checks passed')
  await expect(page.locator('.login-panel')).toContainText('Private console')
  await capture('entry')
  await auditPage(page, 'entry')
  checks.push(
    'The failed capabilities read exposes no form. Keyboard retry restores the private sign-in screen.',
  )
  await page.setViewportSize({ width: 390, height: 844 })
  await page.getByRole('button', { name: 'ES · Switch to Spanish', exact: true }).press('Enter')
  await page.getByRole('button', { name: 'Cambiar tema' }).press('Enter')
  await expect(page.locator('html')).toHaveAttribute('lang', 'es')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light')
  await expect(page.getByRole('heading', { name: 'Bienvenido' })).toBeVisible()
  await expect(page.getByLabel('Contraseña local de Minka', { exact: true })).toHaveAttribute('type', 'password')
  await expect(page.getByRole('button', { name: 'Iniciar sesión' })).toBeInViewport()
  await capture('entry-mobile-es')
  await auditPage(page, 'entry-mobile-es')
  await page.setViewportSize({ width: 1440, height: 950 })
  await page.getByRole('button', { name: 'EN · Cambiar a inglés', exact: true }).press('Space')
  await page.getByRole('button', { name: 'Change theme' }).press('Space')
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  checks.push('Private access and a read-only recording remain distinct at 390px in Spanish and light mode')
}

// One negative test against the disposable local owner. Never include
// credentials, attempted values or response bodies in the evidence.
export async function checkRejectedLogin(page, origin, generated) {
  const done = Promise.withResolvers()
  await page.route(
    origin + '/api/v1/auth/login',
    async (route) => {
      await done.promise
      await route.continue()
    },
    { times: 1 },
  )
  await page.getByLabel('Username').fill('operator')
  const field = page.getByLabel('Local Minka password', { exact: true })
  await field.fill(generated)
  try {
    await field.press('Enter')
    await expect(page.locator('.login-panel form')).toHaveAttribute('aria-busy', 'true')
    await expect(page.getByRole('button', { name: 'Signing in…' })).toBeDisabled()
    await expect(field).toHaveValue('')
  } finally {
    done.resolve()
  }
  await expect(page.getByRole('alert')).toContainText('ask the operator to check the sign-in report')
  assert.equal((await page.getByRole('alert').innerText()).includes(generated), false)
  await expect(page.getByRole('alert')).not.toContainText(/credential_check|account_read|session_commit|audit_read/)
  await expect(field).toBeFocused()
  await expect(page.locator('.sidebar')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Sign in', exact: true })).toBeEnabled()
}

export async function checkRejectedLink(page, origin, generated) {
  const responses = []
  let external = 0
  const block = async route => {
    external++
    await route.abort()
  }
  const observe = response => {
    const { pathname } = new URL(response.url())
    if (pathname === '/api/v1/auth/link/github/start' || pathname === '/api/v1/session')
      responses.push([response.request().method(), response.status()])
  }
  await page.route('https://github.com/**', block)
  page.on('response', observe)
  try {
    await page.getByRole('button', { name: 'Link identity' }).click()
    const field = page.getByLabel('Current Minka password')
    await field.fill(generated)
    await field.press('Enter')
    await expect(page.getByRole('alert')).toContainText('Minka session is still active')
    await expect(field).toHaveValue('')
    await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
    assert.equal(new URL(page.url()).origin, origin)
    assert.equal(external, 0)
    assert.deepEqual(responses, [['POST', 401], ['GET', 200]])
    await page.locator('.provider').getByRole('button', { name: 'Cancel' }).click()
  } finally {
    page.off('response', observe)
    await page.unroute('https://github.com/**', block)
  }
}
