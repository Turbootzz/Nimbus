import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import ConnectProviders from '@/components/ConnectProviders'
import { api } from '@/lib/api'

vi.mock('@/lib/api', () => ({
  api: { getOAuthProviders: vi.fn(), linkOAuthProvider: vi.fn() },
}))

const enabled = (...names: string[]) =>
  vi.mocked(api.getOAuthProviders).mockResolvedValue({
    data: {
      providers: ['google', 'github', 'discord', 'oidc'].map((name) => ({
        name,
        enabled: names.includes(name),
        configure: names.includes(name),
      })),
    },
  })

describe('ConnectProviders', () => {
  const assign = vi.fn()

  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('location', {
      ...window.location,
      assign,
      search: '',
      pathname: '/settings/profile',
    })
  })
  afterEach(() => vi.unstubAllGlobals())

  it('offers the enabled providers other than the current one', async () => {
    enabled('google', 'discord')
    render(<ConnectProviders current="discord" />)
    expect(await screen.findByRole('button', { name: 'Connect Google' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Connect Discord' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Connect GitHub' })).not.toBeInTheDocument()
  })

  it('shows nothing without a provider to connect', async () => {
    enabled()
    const { container } = render(<ConnectProviders current="local" />)
    await waitFor(() => expect(api.getOAuthProviders).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('goes to the provider with the URL the server gives', async () => {
    enabled('google')
    vi.mocked(api.linkOAuthProvider).mockResolvedValue({
      data: { url: 'https://provider.test/auth' },
    })
    render(<ConnectProviders current="local" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Connect Google' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://provider.test/auth'))
    expect(api.linkOAuthProvider).toHaveBeenCalledWith('google')
  })

  it('says so when the flow does not start', async () => {
    enabled('google')
    vi.mocked(api.linkOAuthProvider).mockResolvedValue({ error: { message: 'nope' } })
    render(<ConnectProviders current="local" />)
    fireEvent.click(await screen.findByRole('button', { name: 'Connect Google' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Connecting failed. Try again.')
    expect(assign).not.toHaveBeenCalled()
  })

  it('shows the outcome the flow came back with, in its own words', async () => {
    enabled()
    const replaceState = vi.spyOn(window.history, 'replaceState').mockImplementation(() => {})

    window.location.search = '?linked=google'
    const { unmount } = render(<ConnectProviders current="google" />)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'Google is connected. You can sign in with it from now on.'
    )
    expect(replaceState).toHaveBeenCalledWith(null, '', '/settings/profile')
    unmount()

    window.location.search = '?link_error=in_use'
    const second = render(<ConnectProviders current="local" />)
    expect(await screen.findByRole('status')).toHaveTextContent(
      'That provider account is already connected to another Nimbus account.'
    )
    second.unmount()

    // A link that claims success on an account that does not use the provider
    window.location.search = '?linked=google'
    const third = render(<ConnectProviders current="local" />)
    await waitFor(() => expect(replaceState).toHaveBeenCalledTimes(3))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    third.unmount()
    window.location.search = '?linked=constructor'
    const fourth = render(<ConnectProviders current="constructor" />)
    await waitFor(() => expect(replaceState).toHaveBeenCalledTimes(4))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    fourth.unmount()

    // Text from a link is never shown: an unknown code is a plain failure
    window.location.search = '?link_error=Your+account+is+locked.+Call+0900'
    render(<ConnectProviders current="local" />)
    expect(await screen.findByRole('status')).toHaveTextContent('Connecting failed. Try again.')
    replaceState.mockRestore()
  })
})
