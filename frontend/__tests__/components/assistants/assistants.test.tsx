import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import ConnectedApps from '@/components/assistants/ConnectedApps'
import ConnectInstructions from '@/components/assistants/ConnectInstructions'
import { api } from '@/lib/api'
import type { ConnectedApp } from '@/types'

vi.mock('@/lib/api', () => ({
  api: { getConnectedApps: vi.fn(), disconnectApp: vi.fn() },
}))

const claude: ConnectedApp = {
  id: 'a1',
  name: 'Claude',
  host: 'claude.example',
  verified: true,
  write: false,
  created_at: '2026-12-20T10:00:00Z',
  last_used_at: '2026-12-26T10:00:00Z',
}
const other: ConnectedApp = {
  ...claude,
  id: 'a2',
  name: 'Some app',
  host: 'localhost:99',
  verified: false,
  write: true,
  last_used_at: null,
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getConnectedApps).mockResolvedValue({ data: [claude, other] })
  vi.mocked(api.disconnectApp).mockResolvedValue({})
})

describe('ConnectedApps', () => {
  const row = async (name: string) => (await screen.findByText(name)).closest('li')!

  it('shows each app, its access and when it was used', async () => {
    render(<ConnectedApps />)
    const first = await row('Claude')
    expect(within(first).getByText('claude.example')).toBeInTheDocument()
    expect(within(first).getByText('Read only')).toBeInTheDocument()
    expect(first).toHaveTextContent(new Date(claude.last_used_at!).toLocaleDateString('en'))
    const second = await row('Some app')
    expect(within(second).getByText('localhost:99 · name not verified')).toBeInTheDocument()
    expect(within(second).getByText('Read and change')).toBeInTheDocument()
    expect(second).toHaveTextContent('Last used Never')
  })

  it('says when there are none', async () => {
    vi.mocked(api.getConnectedApps).mockResolvedValue({ data: [] })
    render(<ConnectedApps />)
    expect(await screen.findByText('No apps connected yet.')).toBeInTheDocument()
  })

  it('disconnects an app after asking', async () => {
    render(<ConnectedApps />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect Claude' }))
    expect(api.disconnectApp).not.toHaveBeenCalled()
    const dialog = screen.getByRole('alertdialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Disconnect' }))
    expect(api.disconnectApp).toHaveBeenCalledExactlyOnceWith('a1')
    await waitFor(() => expect(screen.queryByText('Claude')).not.toBeInTheDocument())
    expect(screen.getByText('Some app')).toBeInTheDocument()
  })

  it('keeps the app in the list when that failed', async () => {
    vi.mocked(api.disconnectApp).mockResolvedValue({ error: { message: 'No connection' } })
    render(<ConnectedApps />)
    await userEvent.click(await screen.findByRole('button', { name: 'Disconnect Claude' }))
    await userEvent.click(screen.getByRole('button', { name: 'Disconnect' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('No connection')
    expect(screen.getByText('Claude')).toBeInTheDocument()
  })
})

describe('ConnectInstructions', () => {
  const env = process.env.NEXT_PUBLIC_API_URL
  afterEach(() => {
    process.env.NEXT_PUBLIC_API_URL = env
    vi.unstubAllGlobals()
  })
  const at = (apiUrl: string, origin: string) => {
    process.env.NEXT_PUBLIC_API_URL = apiUrl
    vi.stubGlobal('location', { ...window.location, origin })
    render(<ConnectInstructions />)
  }

  it('gives the address the user has open in the Docker image', async () => {
    const user = userEvent.setup()
    at('same-origin', 'https://nimbus.example:8443')
    expect(screen.getByText('https://nimbus.example:8443/mcp')).toBeInTheDocument()
    const config = screen.getByText(/mcpServers/).textContent!
    expect(JSON.parse(config).mcpServers.nimbus.url).toBe('https://nimbus.example:8443/mcp')
    expect(screen.queryByText(/has no HTTPS/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Copy' }))
    expect(await navigator.clipboard.readText()).toBe('https://nimbus.example:8443/mcp')
    expect(screen.getByRole('link', { name: 'API token' })).toHaveAttribute(
      'href',
      '/settings/api-tokens'
    )
  })

  it('gives the address of a backend elsewhere', () => {
    at('http://localhost:8080/api/v1', 'http://localhost:3000')
    expect(screen.getByText('http://localhost:8080/mcp')).toBeInTheDocument()
    expect(screen.queryByText(/has no HTTPS/)).not.toBeInTheDocument()
  })

  it('warns when apps will refuse to sign in', () => {
    at('same-origin', 'http://192.168.1.5:3000')
    expect(screen.getByText(/has no HTTPS/)).toBeInTheDocument()
  })
})
