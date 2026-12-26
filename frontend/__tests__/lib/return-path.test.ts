import { beforeAll, describe, expect, it, vi } from 'vitest'
import { NextRequest } from 'next/server'
import { SignJWT } from 'jose'
import { api } from '@/lib/api'
import { loginUrl, returnPath } from '@/lib/return-path'

const SECRET = 'test-jwt-secret-key-for-middleware-minimum-32-characters'
const consent =
  '/oauth/authorize?client_id=https%3A%2F%2Fclaude.ai%2Fclient.json&state=a%2Bb&scope=mcp%20write%3Adashboard'

describe('returnPath', () => {
  it('goes back to the consent page', () => {
    expect(returnPath(consent)).toBe(consent)
  })

  it('goes nowhere else', () => {
    for (const next of [
      null,
      undefined,
      '',
      '/dashboard',
      '/settings/profile',
      '/oauth/authorize',
      '/oauth/authorize/../../evil?x',
      'https://evil.example',
      'https://evil.example/oauth/authorize?x',
      '//evil.example/oauth/authorize?x',
      '/\\evil.example/oauth/authorize?x',
      '\\\\evil.example/oauth/authorize?x',
      ' /oauth/authorize?x',
      '\t//evil.example/oauth/authorize?x',
      'javascript:alert(1)//oauth/authorize?x',
    ]) {
      expect(returnPath(next), String(next)).toBe('/dashboard')
    }
  })

  // Whatever follows the prefix, a browser stays on this site
  it('never leaves the site', () => {
    for (const rest of [
      '',
      '@evil.example',
      '//evil.example',
      '\\evil.example',
      '#//evil',
      '\n/x',
    ]) {
      const url = new URL(returnPath('/oauth/authorize?' + rest), 'https://nimbus.example')
      expect(url.origin).toBe('https://nimbus.example')
      expect(url.pathname).toBe('/oauth/authorize')
    }
  })
})

describe('loginUrl', () => {
  it('keeps the request of an app, and nothing of other pages', () => {
    const url = new URL(loginUrl(consent), 'http://localhost')
    expect(url.pathname).toBe('/login')
    expect(url.searchParams.get('next')).toBe(consent)
    expect(loginUrl('/settings?tab=1')).toBe('/login')
  })
})

describe('proxy on the consent page', () => {
  beforeAll(() => {
    process.env.JWT_SECRET = SECRET
  })

  async function request(path: string, token?: string) {
    const { default: proxy } = await import('@/proxy')
    const req = new NextRequest(`http://localhost${path}`)
    if (token) req.cookies.set('auth_token', token)
    return proxy(req)
  }

  it('sends a visitor to the login page and remembers the request', async () => {
    for (const token of [undefined, 'not-a-jwt']) {
      const response = await request(consent, token)
      const location = new URL(response.headers.get('location')!)
      expect(location.origin + location.pathname).toBe('http://localhost/login')
      expect(location.searchParams.get('next')).toBe(consent)
    }
  })

  it('lets a signed-in user through', async () => {
    const token = await new SignJWT({ sub: 'user-1' })
      .setProtectedHeader({ alg: 'HS256' })
      .setExpirationTime('1h')
      .sign(new TextEncoder().encode(SECRET))
    expect((await request(consent, token)).headers.get('location')).toBeNull()
  })
})

// A session that ended while the page was open
describe('api on the consent page', () => {
  it('goes to the login page with the request on a 401', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async () => Response.json({ error: 'x' }, { status: 401 }))
    )
    const location = { pathname: '/oauth/authorize', search: consent.slice(16), href: '' }
    vi.stubGlobal('location', location)
    try {
      await api.getConnectRequest(location.search)
      expect(location.href).toBe(loginUrl(consent))
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
