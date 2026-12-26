import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import AuthorizePage from '@/app/(auth)/oauth/authorize/page'
import { api } from '@/lib/api'
import type { ConnectRequest } from '@/types'

vi.mock('@/lib/api', () => ({
  api: { getConnectRequest: vi.fn(), answerConnectRequest: vi.fn() },
}))

const query = '?client_id=https%3A%2F%2Fclaude.example%2Fclient.json&state=a%2Bb&scope=mcp%20x'
const request: ConnectRequest = {
  app_name: 'Claude',
  app_host: 'claude.example',
  return_host: 'claude.example',
  local: false,
  write: true,
  email: 'alice@example.com',
}
const assign = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('location', { ...window.location, search: query, assign })
  vi.mocked(api.getConnectRequest).mockResolvedValue({ data: request })
  vi.mocked(api.answerConnectRequest).mockResolvedValue({
    data: { redirect_to: 'https://claude.example/callback?code=1' },
  })
})
afterEach(() => vi.unstubAllGlobals())

const open = async (changes: Partial<ConnectRequest> = {}) => {
  vi.mocked(api.getConnectRequest).mockResolvedValue({ data: { ...request, ...changes } })
  render(<AuthorizePage />)
  await screen.findByRole('button', { name: 'Connect' })
}

describe('AuthorizePage', () => {
  it('shows who asks, where the browser goes and who is signed in', async () => {
    await open({ return_host: 'other.example' })
    expect(screen.getByRole('heading', { name: 'Connect Claude?' })).toBeInTheDocument()
    expect(screen.getByText('claude.example')).toBeInTheDocument()
    expect(screen.getByText('other.example')).toBeInTheDocument()
    expect(screen.getByText('alice@example.com')).toBeInTheDocument()
    expect(screen.queryByText(/can’t check its name/)).not.toBeInTheDocument()
    expect(screen.queryByText(/your own device/)).not.toBeInTheDocument()
    expect(document.querySelector('img')).toBeNull() // no logo of the app
    expect(api.getConnectRequest).toHaveBeenCalledWith(query)
  })

  it('warns about an app without proof, and one on this device', async () => {
    await open({ app_host: '', return_host: 'localhost:3118', local: true })
    expect(screen.getByText(/can’t check its name/)).toBeInTheDocument()
    expect(screen.getByText(/your own device/)).toBeInTheDocument()
    expect(screen.queryByText('App from')).not.toBeInTheDocument()
  })

  it('starts with what the app asked for', async () => {
    await open()
    expect(screen.getByRole('radio', { name: /Read and change/ })).toBeChecked()
  })

  it('starts with reading when the app asked for no more', async () => {
    await open({ write: false })
    expect(screen.getByRole('radio', { name: /Read only/ })).toBeChecked()
  })

  it('sends the choice and goes where the backend says', async () => {
    await open()
    await userEvent.click(screen.getByRole('radio', { name: /Read only/ }))
    await userEvent.click(screen.getByRole('button', { name: 'Connect' }))
    expect(api.answerConnectRequest).toHaveBeenCalledExactlyOnceWith(query, {
      approve: true,
      write: false,
    })
    await waitFor(() =>
      expect(assign).toHaveBeenCalledExactlyOnceWith('https://claude.example/callback?code=1')
    )
    // For an app that opens itself and leaves this page behind. Without the
    // address: following it twice would end the connection.
    expect(screen.getByText(/Go back to Claude/)).toBeInTheDocument()
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('can be refused', async () => {
    await open()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(api.answerConnectRequest).toHaveBeenCalledWith(
      query,
      expect.objectContaining({ approve: false })
    )
  })

  it('goes nowhere when the app or its address is not right', async () => {
    for (const [code, text] of [
      ['unknown_app', /doesn’t know this app/],
      ['app_unreadable', /couldn’t read/],
      ['redirect_mismatch', /trying to trick you/],
      ['constructor', /Something went wrong/],
    ] as const) {
      vi.mocked(api.getConnectRequest).mockResolvedValue({ error: { message: 'x', code } })
      const { unmount } = render(<AuthorizePage />)
      expect(await screen.findByText(text)).toBeInTheDocument()
      expect(screen.queryByRole('button')).not.toBeInTheDocument()
      expect(screen.queryByRole('link', { name: 'Back to the app' })).not.toBeInTheDocument()
      unmount()
    }
    expect(assign).not.toHaveBeenCalled()
  })

  it('offers the way back for a request that is wrong otherwise, without following it', async () => {
    const back = 'https://claude.example/callback?error=invalid_request'
    vi.mocked(api.getConnectRequest).mockResolvedValue({
      error: { message: 'PKCE is required', code: 'invalid_request', details: { return_to: back } },
    })
    render(<AuthorizePage />)
    expect(await screen.findByRole('link', { name: 'Back to the app' })).toHaveAttribute(
      'href',
      back
    )
    expect(screen.getByText('PKCE is required')).toBeInTheDocument()
    expect(assign).not.toHaveBeenCalled()
  })
})
