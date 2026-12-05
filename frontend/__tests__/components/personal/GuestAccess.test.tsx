import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import GuestAccess, { rememberSignOut } from '@/components/personal/GuestAccess'
import { personalApi } from '@/lib/personal'

vi.mock('@/lib/personal', () => ({
  personalApi: { guestStatus: vi.fn(), guestLogin: vi.fn() },
}))

const status = vi.mocked(personalApi.guestStatus)
const login = vi.mocked(personalApi.guestLogin)

describe('GuestAccess', () => {
  let went: string[]
  const location = window.location

  beforeEach(() => {
    sessionStorage.clear()
    went = []
    // The page leaves by setting location.href
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        get href() {
          return 'http://localhost/login'
        },
        set href(to: string) {
          went.push(to)
        },
      },
    })
    status.mockResolvedValue({ data: { available: true } })
    login.mockResolvedValue({
      data: { user: {} as never, redirect: '/board/casa' },
    })
  })

  afterEach(() => {
    Object.defineProperty(window, 'location', { configurable: true, value: location })
    vi.clearAllMocks()
  })

  it('shows nothing away from home', async () => {
    status.mockResolvedValue({ data: { available: false } })
    const { container } = render(<GuestAccess />)
    await act(async () => {})
    expect(container).toBeEmptyDOMElement()
    expect(login).not.toHaveBeenCalled()
  })

  it('shows nothing when the server does not answer', async () => {
    status.mockResolvedValue({ error: { message: 'offline' } })
    const { container } = render(<GuestAccess />)
    await act(async () => {})
    expect(container).toBeEmptyDOMElement()
  })

  it('enters by itself at home and opens the page the server names', async () => {
    render(<GuestAccess />)
    await waitFor(() => expect(went).toEqual(['/board/casa']))
    expect(login).toHaveBeenCalledTimes(1)
  })

  it('is a button after a sign-out, not an automatic entry', async () => {
    rememberSignOut()
    render(<GuestAccess />)
    const button = await screen.findByRole('button', { name: 'Enter as guest' })
    expect(login).not.toHaveBeenCalled()

    fireEvent.click(button)
    await waitFor(() => expect(went).toEqual(['/board/casa']))
  })

  it('does not enter by itself twice in a row: no going round in circles', async () => {
    const first = render(<GuestAccess />)
    await waitFor(() => expect(login).toHaveBeenCalledTimes(1))
    first.unmount()

    // Back on the login page a moment later: the session did not stick
    render(<GuestAccess />)
    await screen.findByRole('button', { name: 'Enter as guest' })
    expect(login).toHaveBeenCalledTimes(1)
  })

  it('says so when the server refuses', async () => {
    rememberSignOut()
    login.mockResolvedValue({ error: { message: 'The guest account does not exist' } })
    render(<GuestAccess />)
    fireEvent.click(await screen.findByRole('button', { name: 'Enter as guest' }))
    expect(await screen.findByText('The guest account does not exist')).toBeInTheDocument()
    expect(went).toEqual([])
  })
})
