import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import LoginPage from '@/app/(auth)/login/page'
import { api } from '@/lib/api'

let search = ''
vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: vi.fn() }),
  useSearchParams: () => new URLSearchParams(search),
}))
vi.mock('@/lib/pwa', () => ({ clearApiCache: vi.fn(async () => {}) }))
vi.mock('@/lib/api', () => ({
  api: {
    getSetupStatus: vi.fn(async () => ({ data: { needs_setup: false } })),
    getRegistrationStatus: vi.fn(async () => ({ data: { enabled: false } })),
    getOAuthProviders: vi.fn(async () => ({
      data: { providers: [{ name: 'oidc', enabled: true }] },
    })),
    initiateOAuth: vi.fn(),
  },
}))

const consent = '/oauth/authorize?client_id=https%3A%2F%2Fclaude.ai%2Fclient.json&state=1'

// An app that connects to /mcp sends the user here first
describe('LoginPage', () => {
  let location: { href: string }
  beforeEach(() => {
    vi.clearAllMocks()
    location = { href: '' }
    vi.stubGlobal('location', location)
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ user: {} }))
    )
  })
  afterEach(() => vi.unstubAllGlobals())

  for (const [name, next, want] of [
    ['the consent page', consent, consent],
    ['the dashboard', '', '/dashboard'],
    ['the dashboard instead of another site', '//evil.example/oauth/authorize?x', '/dashboard'],
  ]) {
    it(`goes to ${name} after signing in`, async () => {
      search = new URLSearchParams({ next }).toString()
      render(<LoginPage />)
      await userEvent.type(await screen.findByLabelText('Email'), 'alice@example.com')
      await userEvent.type(screen.getByLabelText('Password'), 'secret-password')
      await userEvent.click(screen.getByRole('button', { name: 'Sign in' }))
      await waitFor(() => expect(location.href).toBe(want))
      await userEvent.click(screen.getByRole('button', { name: 'Continue with SSO' }))
      expect(api.initiateOAuth).toHaveBeenCalledWith('oidc', want, false)
    })
  }
})
