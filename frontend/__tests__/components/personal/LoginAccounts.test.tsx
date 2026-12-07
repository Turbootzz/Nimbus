import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import LoginAccountLine from '@/components/personal/LoginAccountLine'
import LoginAccountsDialog, { servicesOfGroup } from '@/components/personal/LoginAccountsDialog'
import ServiceExtras from '@/components/personal/ServiceExtras'
import { StyledTile } from '@/components/personal/StyledTiles'
import ServiceCard from '@/components/ServiceCard'
import { api } from '@/lib/api'
import { getPersonalData, loadPersonalData } from '@/lib/personal'
import type { LoginAccounts } from '@/lib/login-accounts'
import type { CardSize, Group, Service } from '@/types'

vi.mock('@/lib/api', () => ({ api: { call: vi.fn(), getServiceMetrics: vi.fn() } }))
vi.mock('@/components/ServiceIcon', () => ({ default: () => <span data-testid="icon" /> }))

const games = { id: 'a1', name: 'Juegos', email: 'juegos@example.com', color: '#22c55e' }
const dev = { id: 'a2', name: 'Developer', email: 'dev@example.com', color: '#0ea5e9' }

const service = (id: string, extra: Partial<Service> = {}): Service => ({
  id,
  name: id,
  url: `https://${id}.test/`,
  description: `About ${id}`,
  icon: '🔗',
  icon_type: 'emoji',
  status: 'online',
  position: 0,
  card_size: '2x1',
  monitoring_enabled: true,
  created_at: '',
  ...extra,
})
const group = (id: string, extra: Partial<Group> = {}): Group =>
  ({
    id,
    name: id,
    color: '#ef4444',
    position: 0,
    is_default: false,
    monitoring_enabled: true,
    tile_style: 'cards',
    created_at: '',
    updated_at: '',
    ...extra,
  }) as Group

// What the server has, and what was sent to it
let stored: LoginAccounts
let sent: LoginAccounts[]
let refuse: boolean
let copied: string[]

beforeEach(async () => {
  vi.clearAllMocks()
  stored = { v: 1, accounts: [games, dev], services: { steam: 'a1', github: 'a2' } }
  sent = []
  refuse = false
  copied = []
  Object.defineProperty(navigator, 'clipboard', {
    configurable: true,
    value: { writeText: vi.fn(async (text: string) => void copied.push(text)) },
  })
  vi.mocked(api.call).mockImplementation(async (endpoint: string, init?: RequestInit) => {
    if (endpoint === '/login-accounts') {
      if (init?.method !== 'PUT') return { data: stored as never }
      sent.push(JSON.parse(String(init.body)))
      if (refuse) return { error: { message: 'no' } } as never
      stored = sent[sent.length - 1]
      return { data: { saved: true } as never }
    }
    if (endpoint.endsWith('/checks') && !endpoint.startsWith('/services/checks')) {
      return { error: { message: 'none' } } as never
    }
    return { data: (endpoint.startsWith('/groups/') ? {} : []) as never }
  })
  vi.mocked(api.getServiceMetrics).mockResolvedValue({ error: { message: 'none' } })
  await act(() => loadPersonalData(true))
})

describe('the email of the account on a tile', () => {
  it('copies it from the whole line, without opening the service', async () => {
    const visit = vi.fn()
    render(
      <a href="#service" onClick={visit}>
        <LoginAccountLine account={games} />
      </a>
    )
    const line = screen.getByRole('button', { name: 'Copy juegos@example.com' })
    expect(line).toHaveTextContent('juegos@example.com')
    expect(line).toHaveAttribute('title', 'Juegos · juegos@example.com')

    fireEvent.click(line)
    await screen.findByText('Copied')
    expect(copied).toEqual(['juegos@example.com'])
    expect(visit).not.toHaveBeenCalled()
  })

  it('says so when the browser does not let it copy', async () => {
    vi.mocked(navigator.clipboard.writeText).mockRejectedValueOnce(new Error('denied'))
    render(<LoginAccountLine account={games} />)
    fireEvent.click(screen.getByRole('button', { name: 'Copy juegos@example.com' }))
    await screen.findByText('Could not copy')
  })

  it('as a row names the account and has a button that says what it does', async () => {
    render(<LoginAccountLine account={dev} variant="row" />)
    expect(screen.getByText('Developer')).toBeInTheDocument()
    expect(screen.getByText('dev@example.com')).toBeInTheDocument()
    const button = screen.getByRole('button', { name: 'Copy dev@example.com' })
    expect(button).toHaveTextContent('Copy')
    fireEvent.click(button)
    await waitFor(() => expect(button).toHaveTextContent('Copied'))
    expect(copied).toEqual(['dev@example.com'])
  })

  it('is only shown, with nothing to press, while the tiles are being arranged', () => {
    const { rerender } = render(<LoginAccountLine account={games} inert />)
    expect(screen.getByText('juegos@example.com')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
    rerender(<LoginAccountLine account={games} variant="row" inert />)
    expect(screen.getByText('juegos@example.com')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })
})

describe('the tiles of a service that has an account', () => {
  const card = (id: string, size: CardSize, edit = false) =>
    render(
      <ServiceCard
        service={service(id, { card_size: size })}
        openInNewTab={false}
        isEditMode={edit}
      />
    )

  it('shows the email on a card in the place of its description', async () => {
    card('steam', '2x1')
    const copy = screen.getByRole('button', { name: 'Copy juegos@example.com' })
    expect(screen.queryByText('About steam')).toBeNull()
    // Inside the link of the card, and it does not follow it
    expect(copy.closest('a')).toHaveAttribute('href', 'https://steam.test/')
    fireEvent.click(copy)
    await screen.findByText('Copied')
    expect(copied).toEqual(['juegos@example.com'])
  })

  it('leaves a card without an account as it was', () => {
    card('plex', '2x1')
    expect(screen.getByText('About plex')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Copy/ })).toBeNull()
  })

  it('shows it on a large card in the place of the address, with its description', () => {
    card('github', '2x2')
    expect(screen.getByRole('button', { name: 'Copy dev@example.com' })).toBeInTheDocument()
    expect(screen.getByText('About github')).toBeInTheDocument()
    expect(screen.queryByText('https://github.test/')).toBeNull()
  })

  it('has no room for it on a small card', () => {
    card('steam', '1x1')
    expect(screen.queryByText('juegos@example.com')).toBeNull()
  })

  it('shows it without a button in edit mode', () => {
    card('steam', '2x1', true)
    expect(screen.getByText('juegos@example.com')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Copy/ })).toBeNull()
  })

  it('adds a row with the account and a button to a detail tile', async () => {
    render(<StyledTile tileStyle="detail" service={service('github')} openInNewTab={false} />)
    expect(screen.getByText('Developer')).toBeInTheDocument()
    expect(screen.getByText('About github')).toBeInTheDocument()
    const button = screen.getByRole('button', { name: 'Copy dev@example.com' })
    fireEvent.click(button)
    await waitFor(() => expect(button).toHaveTextContent('Copied'))
  })

  it('adds nothing to a detail tile without an account', () => {
    render(<StyledTile tileStyle="detail" service={service('plex')} openInNewTab={false} />)
    expect(screen.queryByRole('button', { name: /^Copy/ })).toBeNull()
  })
})

describe('the dialog of the accounts', () => {
  const juegos = group('juegos')
  const tiendas = group('tiendas')
  const desarrollo = group('desarrollo')
  const inicio = group('inicio', { is_default: true })
  const groups = [juegos, tiendas, desarrollo, inicio]
  const parents = { tiendas: 'juegos' }
  const services = [
    service('steam', { group_id: 'juegos' }),
    service('epic', { group_id: 'tiendas' }),
    service('github', { group_id: 'desarrollo' }),
    service('plex'),
  ]
  const open = (onClose = vi.fn()) => {
    render(
      <LoginAccountsDialog
        groups={groups}
        parents={parents}
        services={services}
        onClose={onClose}
      />
    )
    return onClose
  }
  const save = () => fireEvent.click(screen.getByRole('button', { name: 'Save' }))

  it('knows the services of a group: its own, those of its sections, and the loose ones of the default', () => {
    expect(servicesOfGroup(juegos, parents, services)).toEqual(['steam', 'epic'])
    expect(servicesOfGroup(tiendas, parents, services)).toEqual(['epic'])
    expect(servicesOfGroup(inicio, parents, services)).toEqual(['plex'])
  })

  it('lists the accounts with how many services use each', () => {
    open()
    const dialog = screen.getByRole('dialog', { name: 'Sign-in accounts' })
    expect(within(dialog).getByLabelText('Label of account 1')).toHaveValue('Juegos')
    expect(within(dialog).getByLabelText('Email of account 2')).toHaveValue('dev@example.com')
    expect(within(dialog).getAllByText('1 service')).toHaveLength(2)
    expect(within(dialog).getByText(/No passwords are kept here/)).toBeInTheDocument()
  })

  it('adds an account, and only saves what is a label and an email', async () => {
    const onClose = open()
    fireEvent.click(screen.getByRole('button', { name: 'Add account' }))
    save()
    expect(screen.getByRole('status')).toHaveTextContent('Every account needs a label.')
    fireEvent.change(screen.getByLabelText('Label of account 3'), {
      target: { value: ' Auxiliar ' },
    })
    fireEvent.change(screen.getByLabelText('Email of account 3'), {
      target: { value: 'aux@example' },
    })
    save()
    expect(screen.getByRole('status')).toHaveTextContent('“aux@example” is not an email address.')
    expect(sent).toEqual([])

    fireEvent.change(screen.getByLabelText('Email of account 3'), {
      target: { value: 'aux@example.com' },
    })
    save()
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(sent).toHaveLength(1)
    expect(sent[0].accounts).toHaveLength(3)
    expect(sent[0].accounts[2]).toMatchObject({
      id: 'a3',
      name: 'Auxiliar',
      email: 'aux@example.com',
    })
    expect(sent[0].accounts[2].color).toMatch(/^#[0-9a-f]{6}$/)
    expect(sent[0].services).toEqual({ steam: 'a1', github: 'a2' })
    expect(getPersonalData().accounts.accounts).toHaveLength(3)
  })

  it('gives an account to every service of a tab, its sections included', async () => {
    open()
    const assign = () => screen.getByRole('button', { name: /^Assign to its/ })
    expect(assign()).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Tab or section'), { target: { value: 'juegos' } })
    fireEvent.change(screen.getByLabelText('Account'), { target: { value: 'a2' } })
    expect(assign()).toHaveTextContent('Assign to its 2 services')
    fireEvent.click(assign())
    expect(screen.getByRole('status')).toHaveTextContent('2 services set. Save to keep it.')
    expect(screen.getByText('3 services')).toBeInTheDocument()
    expect(sent).toEqual([])
    save()
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0].services).toEqual({ steam: 'a2', epic: 'a2', github: 'a2' })
  })

  it('takes the account off a group with no account chosen', async () => {
    open()
    fireEvent.change(screen.getByLabelText('Tab or section'), { target: { value: 'desarrollo' } })
    fireEvent.click(screen.getByRole('button', { name: 'Assign to its 1 service' }))
    save()
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0].services).toEqual({ steam: 'a1' })
  })

  it('leaves the services of a removed account with none', async () => {
    open()
    fireEvent.click(screen.getByRole('button', { name: 'Remove account 1' }))
    save()
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0].accounts.map((account) => account.id)).toEqual(['a2'])
    expect(sent[0].services).toEqual({ github: 'a2' })
  })

  it('forgets the services that no longer exist when it saves', async () => {
    stored = { ...stored, services: { ...stored.services, deleted: 'a1' } }
    await act(() => loadPersonalData(true))
    open()
    save()
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0].services).toEqual({ steam: 'a1', github: 'a2' })
  })

  it('saves nothing when it is closed, and stays open when the server says no', async () => {
    const onClose = open()
    fireEvent.click(screen.getByRole('button', { name: 'Remove account 1' }))
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onClose).toHaveBeenCalledTimes(1)
    expect(sent).toEqual([])

    refuse = true
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    save()
    await waitFor(() =>
      expect(screen.getByRole('status')).toHaveTextContent('Could not save the accounts.')
    )
    expect(onClose).toHaveBeenCalledTimes(1)
    error.mockRestore()
  })
})

describe('the account of one service, on its page', () => {
  it('is chosen from the accounts and saved at once', async () => {
    render(<ServiceExtras service={service('plex')} />)
    const select = await screen.findByLabelText('Sign-in account')
    expect(select).toHaveValue('')
    expect(
      within(select)
        .getAllByRole('option')
        .map((option) => option.textContent)
    ).toEqual(['None', 'Juegos · juegos@example.com', 'Developer · dev@example.com'])
    fireEvent.change(select, { target: { value: 'a1' } })
    await waitFor(() => expect(sent).toHaveLength(1))
    expect(sent[0].services).toEqual({ steam: 'a1', github: 'a2', plex: 'a1' })
    await waitFor(() => expect(screen.getByLabelText('Sign-in account')).toHaveValue('a1'))
  })

  it('says where accounts are created when there are none', async () => {
    stored = { v: 1, accounts: [], services: {} }
    await act(() => loadPersonalData(true))
    render(<ServiceExtras service={service('plex')} />)
    expect(await screen.findByText(/Accounts are created in edit mode/)).toBeInTheDocument()
    expect(screen.queryByRole('combobox', { name: 'Sign-in account' })).toBeNull()
  })
})
