import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import DashboardView from '@/components/DashboardView'
import { resetBoards } from '@/hooks/useBoards'
import { setBoardOnScreen, setEditMode } from '@/lib/dashboard-store'
import { newLayout, setSectionWidth, type TabContent } from '@/lib/layout'
import { flushLayouts, loadPersonalData } from '@/lib/personal'
import { resetTabBar } from '@/lib/tab-bar'
import { backdropStops, resetBackdrop } from '@/lib/group-backdrop'
import { resetEditHelp } from '@/lib/edit-help'
import { api } from '@/lib/api'
import type { Group, Service } from '@/types'

vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() }),
  useParams: () => ({}),
  useSearchParams: () => new URLSearchParams(),
}))
vi.mock('@/hooks/useConfigFile', () => ({ useConfigFile: () => null }))
vi.mock('@/lib/api', () => ({
  api: {
    getBoards: vi.fn(),
    getServices: vi.fn(),
    getGroups: vi.fn(),
    getWidgets: vi.fn(),
    getWidgetTypes: vi.fn(),
    getBoardIntegrations: vi.fn(),
    getIntegrations: vi.fn(),
    getIntegrationKinds: vi.fn(),
    getCurrentUser: vi.fn(),
    createGroup: vi.fn(),
    updateGroup: vi.fn(),
    reorderGroups: vi.fn(),
    updateService: vi.fn(),
    reorderTiles: vi.fn(),
    // The requests of lib/personal.ts
    call: vi.fn(),
  },
}))
vi.mock('@/hooks/useDashboardStream', () => ({
  useDashboardStream: () => ({ snapshots: {} }),
  snapshotKey: (kind: string, id: string) => `${kind}:${id}`,
}))
vi.mock('@/components/DiscoveredTray', () => ({ default: () => null }))
// The standard grid is the list of its tiles; a card of the layout is its name
vi.mock('@/components/ServicesGrid', () => ({
  default: ({ tiles }: { tiles: { id: string }[] }) => (
    <ul data-testid="grid">
      {tiles.map((tile) => (
        <li key={tile.id}>{tile.id}</li>
      ))}
    </ul>
  ),
}))
vi.mock('@/components/personal/LayoutCard', () => ({
  default: ({ tile, size }: { tile: { id: string }; size: string }) => (
    <span data-card={size}>{tile.id}</span>
  ),
}))
vi.mock('@/components/IconSelector', () => ({ default: () => null }))
const theme = {
  openInNewTab: false,
  enableCardResizing: true,
  enableServiceGrouping: true,
  cardScale: 'medium',
  viewMode: 'grid',
  statusStrip: { enabled: false, chips: [] },
  groupDisplay: 'tabs',
  loading: false,
}
vi.mock('@/contexts/ThemeContext', () => ({ useTheme: () => theme }))

// The tab that was open is remembered here: every test starts without one
const remembered: Record<string, string> = {}
Object.defineProperty(window, 'localStorage', {
  value: {
    getItem: (key: string) => remembered[key] ?? null,
    setItem: (key: string, value: string) => {
      remembered[key] = String(value)
    },
    removeItem: (key: string) => {
      delete remembered[key]
    },
  },
})

const group = (id: string, name: string, extra: Partial<Group> = {}): Group =>
  ({
    id,
    board_id: 'b-home',
    name,
    color: '#ef4444',
    position: 0,
    is_default: false,
    monitoring_enabled: true,
    tile_style: 'cards',
    created_at: '',
    updated_at: '',
    ...extra,
  }) as Group
const service = (id: string, group_id: string): Service =>
  ({
    id,
    board_id: 'b-home',
    name: id,
    url: `https://${id}.test`,
    icon: '🔗',
    icon_type: 'emoji',
    status: 'online',
    position: 0,
    card_size: '2x1',
    group_id,
    monitoring_enabled: true,
    created_at: '',
  }) as Service

const groups = [
  group('ocio', 'Ocio', { is_default: true }),
  group('rail', 'Railway'),
  group('media', 'Multimedia'),
]
const parents = { media: 'ocio' }
const services = [service('calibre', 'ocio'), service('plex', 'media'), service('n8n', 'rail')]
const content: TabContent = [
  { id: 'ocio', tiles: [{ key: 'service:calibre', w: 2, h: 1 }] },
  { id: 'media', tiles: [{ key: 'service:plex', w: 2, h: 1 }] },
]

// The layouts the server has, and what was sent to it
let stored: Record<string, unknown>
let sent: { method: string; endpoint: string; body?: unknown }[]

const board = () => document.querySelector<HTMLElement>('[data-layout-board]')
const sectionOf = (id: string) =>
  document.querySelector<HTMLElement>(`[data-layout-section="${id}"]`)
// Opens one of the menus of the edit bar
const menu = (name: '+ Add' | 'This tab' | 'This section' | 'Dashboard') =>
  fireEvent.click(
    within(screen.getByRole('toolbar', { name: 'Edit bar' })).getByRole('button', { name })
  )
// Closes whatever menu is open, the way a press outside it does
const closeMenu = () => fireEvent.keyDown(window, { key: 'Escape' })
const edit = async () => {
  act(() => setEditMode(true))
  await screen.findByRole('toolbar', { name: 'Edit bar' })
}
const open = async () => {
  render(<DashboardView />)
  await screen.findByRole('tab', { name: 'Ocio' })
  await act(async () => {
    await loadPersonalData(true)
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  resetBoards()
  Object.keys(remembered).forEach((key) => delete remembered[key])
  resetTabBar()
  resetBackdrop()
  resetEditHelp()
  window.history.replaceState(null, '', '/')
  stored = {}
  sent = []
  vi.mocked(api.getBoards).mockResolvedValue({ data: [] })
  vi.mocked(api.getServices).mockResolvedValue({ data: services })
  vi.mocked(api.getGroups).mockResolvedValue({ data: groups })
  vi.mocked(api.getWidgets).mockResolvedValue({ data: [] })
  vi.mocked(api.getWidgetTypes).mockResolvedValue({ data: [] })
  vi.mocked(api.getBoardIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrationKinds).mockResolvedValue({ data: [] })
  vi.mocked(api.reorderGroups).mockResolvedValue({ data: { message: 'ok' } })
  vi.mocked(api.updateService).mockResolvedValue({ data: services[0] })
  vi.mocked(api.updateGroup).mockImplementation(async (id, change) => ({
    data: { ...groups.find((g) => g.id === id)!, ...change },
  }))
  vi.mocked(api.call).mockImplementation(async (endpoint: string, init?: RequestInit) => {
    const method = init?.method ?? 'GET'
    if (method !== 'GET') {
      const body = init?.body ? JSON.parse(String(init.body)) : undefined
      sent.push({ method, endpoint, body })
      const id = endpoint.split('/')[2]
      if (endpoint.endsWith('/layout')) {
        if (method === 'PUT') stored[id] = body
        else delete stored[id]
      }
      return { data: { group_id: id } as never }
    }
    return {
      data: (endpoint.startsWith('/groups/layouts')
        ? { ...stored }
        : endpoint.startsWith('/groups/parents')
          ? parents
          : endpoint.startsWith('/services/tags')
            ? {}
            : []) as never,
    }
  })
})

afterEach(async () => {
  await flushLayouts()
  act(() => {
    setEditMode(false)
    setBoardOnScreen(null)
  })
})

describe('a tab with a free layout', () => {
  it('shows the standard grid while it has none', async () => {
    await open()
    expect(board()).toBeNull()
    expect(screen.getAllByTestId('grid').length).toBeGreaterThan(0)
    // Offered only in edit mode
    expect(screen.queryByRole('button', { name: 'Free layout' })).toBeNull()
  })

  it('shows its sections on the board, each as wide as the layout says', async () => {
    stored.ocio = setSectionWidth(newLayout(content), content, 'media', 2)
    await open()
    expect(board()).not.toBeNull()
    expect(screen.queryByTestId('grid')).toBeNull()
    expect(sectionOf('ocio')?.style.gridColumn).toBe('span 6')
    expect(sectionOf('media')?.style.gridColumn).toBe('span 2')
    expect(sectionOf('media')).toHaveTextContent('plex')
    // Another tab has no layout: the standard grid
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    expect(board()).toBeNull()
    expect(screen.getByTestId('grid')).toHaveTextContent('n8n')
  })

  it('is started, changed and removed in edit mode, and saved', async () => {
    await open()
    await edit()
    menu('This tab')
    fireEvent.click(screen.getByRole('button', { name: 'Free layout' }))
    // The board shows the groups inside the tab too, though edit mode gives them a tab
    expect(board()).not.toBeNull()
    expect(sectionOf('media')).toHaveTextContent('plex')
    expect(screen.queryByRole('button', { name: 'Free layout' })).toBeNull()

    fireEvent.click(screen.getByRole('button', { name: /^Width of Multimedia/ }))
    expect(sectionOf('media')?.style.gridColumn).toBe('span 2')
    await act(async () => {
      await flushLayouts()
    })
    const saved = sent.filter((request) => request.endpoint === '/groups/ocio/layout')
    expect(saved).toHaveLength(1)
    expect(saved[0]).toMatchObject({ method: 'PUT', body: { v: 1, cols: 6 } })
    expect(
      (stored.ocio as { sections: Record<string, { width: number }> }).sections.media.width
    ).toBe(2)

    // A group inside another has no layout of its own
    fireEvent.click(screen.getByRole('tab', { name: 'Multimedia' }))
    expect(board()).toBeNull()
    menu('This section')
    expect(screen.queryByRole('button', { name: 'Free layout' })).toBeNull()
    expect(screen.getByText('The free layout belongs to the tab, not to a section.')).toBeVisible()
    closeMenu()
    fireEvent.click(screen.getByRole('tab', { name: 'Ocio' }))

    // Its settings are in the menu of the tab, and so is removing it
    menu('This tab')
    expect(screen.getByRole('combobox', { name: 'Columns' })).toHaveValue('6')
    fireEvent.click(screen.getByRole('button', { name: 'Remove layout' }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove it? Click again' }))
    expect(board()).toBeNull()
    await act(async () => {
      await flushLayouts()
    })
    expect(sent[sent.length - 1]).toMatchObject({
      method: 'DELETE',
      endpoint: '/groups/ocio/layout',
    })
    expect(stored).toEqual({})
  })

  it('adds a section as a group inside the group of the tab', async () => {
    stored.ocio = newLayout(content)
    vi.mocked(api.createGroup).mockResolvedValue({ data: group('juegos', 'Juegos') })
    await open()
    await edit()
    menu('+ Add')
    fireEvent.click(screen.getByRole('button', { name: 'Section in Ocio' }))
    const name = screen.getByRole('textbox', { name: 'Name of the section' })
    fireEvent.change(name, { target: { value: 'Juegos' } })
    await act(async () => {
      fireEvent.submit(name.closest('form')!)
    })
    expect(api.createGroup).toHaveBeenCalledWith(
      expect.objectContaining({ name: 'Juegos', tile_style: 'cards' })
    )
    expect(sent).toContainEqual({
      method: 'PUT',
      endpoint: '/groups/juegos/parent',
      body: { parent_id: 'ocio' },
    })
  })
})

describe('the organizer', () => {
  const openOrganizer = async () => {
    await open()
    expect(screen.queryByRole('toolbar', { name: 'Edit bar' })).toBeNull()
    await edit()
    menu('Dashboard')
    fireEvent.click(screen.getByRole('button', { name: 'Organize tabs and sections…' }))
    return screen.getByRole('dialog', { name: 'Organize tabs and sections' })
  }
  const tabNames = () =>
    screen.getAllByRole('tab').map((tab) => tab.querySelector('span')?.textContent)

  it('moves a section to another tab and saves the new order', async () => {
    const dialog = await openOrganizer()
    expect(tabNames()).toEqual(['Ocio', 'Railway', 'Multimedia'])
    await act(async () => {
      fireEvent.change(within(dialog).getByRole('combobox', { name: 'Tab of Multimedia' }), {
        target: { value: 'rail' },
      })
    })
    expect(sent).toContainEqual({
      method: 'PUT',
      endpoint: '/groups/media/parent',
      body: { parent_id: 'rail' },
    })
    expect(api.reorderGroups).toHaveBeenCalledWith({
      groups: [
        { id: 'ocio', position: 0 },
        { id: 'rail', position: 1 },
        { id: 'media', position: 2 },
      ],
    })
  })

  it('renames a section, restyles it, and goes to it', async () => {
    const dialog = await openOrganizer()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Rename Multimedia' }))
    const name = within(dialog).getByRole('textbox', { name: 'Name' })
    fireEvent.change(name, { target: { value: 'Cine y series' } })
    await act(async () => {
      fireEvent.blur(name)
    })
    expect(api.updateGroup).toHaveBeenCalledWith('media', { name: 'Cine y series' })
    expect(tabNames()).toContain('Cine y series')
    await act(async () => {
      fireEvent.change(
        within(dialog).getByRole('combobox', { name: 'Tile style of Cine y series' }),
        {
          target: { value: 'chips' },
        }
      )
    })
    expect(api.updateGroup).toHaveBeenLastCalledWith('media', { tile_style: 'chips' })

    fireEvent.click(within(dialog).getByRole('button', { name: 'Go to Railway' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('tab', { name: 'Railway' })).toHaveAttribute('aria-selected', 'true')
  })
})

describe('the organizer, tiles and new groups', () => {
  const openOrganizer = async () => {
    await open()
    await edit()
    menu('Dashboard')
    fireEvent.click(screen.getByRole('button', { name: 'Organize tabs and sections…' }))
    return within(screen.getByRole('dialog', { name: 'Organize tabs and sections' }))
  }

  it('sends the marked tiles to another section and saves each one', async () => {
    const dialog = await openOrganizer()
    fireEvent.click(dialog.getByRole('button', { name: 'Show the tiles of Ocio · loose tiles' }))
    fireEvent.click(dialog.getByRole('button', { name: 'Show the tiles of Railway · loose tiles' }))
    fireEvent.click(dialog.getByRole('checkbox', { name: 'Mark calibre' }))
    fireEvent.click(dialog.getByRole('checkbox', { name: 'Mark n8n' }))
    await act(async () => {
      fireEvent.change(dialog.getByRole('combobox', { name: 'Send to…' }), {
        target: { value: 'media' },
      })
    })
    expect(api.updateService).toHaveBeenCalledWith('calibre', { group_id: 'media' })
    expect(api.updateService).toHaveBeenCalledWith('n8n', { group_id: 'media' })
    // Shown at once: Multimedia holds the three
    expect(dialog.getByRole('button', { name: 'Show the tiles of Multimedia' })).toHaveTextContent(
      '3'
    )
    expect(dialog.queryByText(/marked/)).toBeNull()

    // To the default group: without a group
    fireEvent.click(dialog.getByRole('button', { name: 'Show the tiles of Multimedia' }))
    fireEvent.click(dialog.getByRole('checkbox', { name: 'Mark plex' }))
    await act(async () => {
      fireEvent.change(dialog.getByRole('combobox', { name: 'Send to…' }), {
        target: { value: 'ocio' },
      })
    })
    expect(api.updateService).toHaveBeenLastCalledWith('plex', { group_id: '' })
  })

  it('creates a tab, and a section inside one', async () => {
    vi.mocked(api.createGroup)
      .mockResolvedValueOnce({ data: group('viajes', 'Viajes') })
      .mockResolvedValueOnce({ data: group('bases', 'Bases de datos') })
    const dialog = await openOrganizer()
    fireEvent.click(dialog.getByRole('button', { name: '+ Tab' }))
    const tabName = dialog.getByRole('textbox', { name: 'Name of the tab' })
    fireEvent.change(tabName, { target: { value: 'Viajes' } })
    await act(async () => {
      fireEvent.submit(tabName.closest('form')!)
    })
    expect(api.createGroup).toHaveBeenLastCalledWith(
      expect.objectContaining({ name: 'Viajes', tile_style: 'cards' })
    )
    expect(sent.filter((request) => request.endpoint.endsWith('/parent'))).toEqual([])
    expect(dialog.getByRole('button', { name: 'Rename Viajes' })).toBeInTheDocument()

    fireEvent.click(dialog.getByRole('button', { name: 'Add a section to Railway' }))
    const sectionName = dialog.getByRole('textbox', { name: 'Name of the section' })
    fireEvent.change(sectionName, { target: { value: 'Bases de datos' } })
    await act(async () => {
      fireEvent.submit(sectionName.closest('form')!)
    })
    expect(sent).toContainEqual({
      method: 'PUT',
      endpoint: '/groups/bases/parent',
      body: { parent_id: 'rail' },
    })
  })
})

describe('the bar of tabs', () => {
  const bars = () =>
    [...document.querySelectorAll('[data-tab-bar]')].map((el) => el.getAttribute('data-tab-bar'))

  it('shows every tab on as many lines as they need, with the tiles of each', async () => {
    await open()
    expect(bars()).toEqual(['wrap'])
    // Ocio counts what is in the group inside it too
    expect(screen.getByRole('tab', { name: 'Ocio' })).toHaveTextContent('Ocio2')
    expect(screen.getByRole('tab', { name: 'Railway' })).toHaveTextContent('Railway1')
    expect(screen.queryByRole('radio', { name: 'In a column' })).toBeNull()
  })

  it('moves to a column beside the tiles, or back to one line, and remembers it', async () => {
    await open()
    await edit()
    menu('Dashboard')
    expect(screen.getByRole('radio', { name: 'On several lines' })).toBeChecked()

    fireEvent.click(screen.getByRole('radio', { name: 'In a column' }))
    expect(screen.getByRole('radio', { name: 'In a column' })).toBeChecked()
    expect(bars()).toEqual(['side'])
    expect(document.querySelector('aside [data-tab-bar="side"]')).not.toBeNull()
    expect(screen.getAllByRole('tab')).toHaveLength(3)
    expect(remembered['nimbus-tab-bar']).toBe('side')
    // The tabs still work from there
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    expect(screen.getByRole('tab', { name: 'Railway' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByTestId('grid')).toHaveTextContent('n8n')

    // The menu stays open while the bar is being chosen
    fireEvent.click(screen.getByRole('radio', { name: 'One line' }))
    expect(bars()).toEqual([])
    expect(document.querySelector('aside')).toBeNull()
    expect(screen.getByRole('tab', { name: 'Railway' })).toHaveTextContent(/^Railway$/)
  })

  it('in edit mode sets the groups with a tab apart from the groups inside the open one', async () => {
    const levels = () =>
      screen
        .getAllByRole('tab')
        .map(
          (tab) => `${tab.getAttribute('data-tab-level')}:${tab.querySelector('span')?.textContent}`
        )
    await open()
    // Looked at: only the groups with a tab of their own
    expect(levels()).toEqual(['tab:Ocio', 'tab:Railway'])
    await edit()
    // The groups first, in their color; the sections of the open one on their own line
    expect(levels()).toEqual(['tab:Ocio', 'tab:Railway', 'section:Multimedia'])
    const line = document.querySelector<HTMLElement>('[data-tab-sections="ocio"]')!
    expect(line).toHaveTextContent('Sections of Ocio')
    expect(screen.getByRole('tab', { name: 'Multimedia' }).closest('[data-tab-sections]')).toBe(
      line
    )
    expect(screen.getByRole('tab', { name: 'Ocio' })).toHaveClass('personal-tab')
    expect(screen.getByRole('tab', { name: 'Multimedia' })).not.toHaveClass('personal-tab')

    // A section selected: its group stays marked as the open one
    fireEvent.click(screen.getByRole('tab', { name: 'Multimedia' }))
    expect(screen.getByRole('tab', { name: 'Multimedia' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: 'Ocio' })).toHaveAttribute('data-open')
    expect(screen.getByTestId('grid')).toHaveTextContent('plex')
    // Another group: its sections, here none
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    expect(levels()).toEqual(['tab:Ocio', 'tab:Railway'])
    expect(document.querySelector('[data-tab-sections]')).toBeNull()

    // In a column the sections hang under their group
    fireEvent.click(screen.getByRole('tab', { name: 'Ocio' }))
    menu('Dashboard')
    fireEvent.click(screen.getByRole('radio', { name: 'In a column' }))
    expect(levels()).toEqual(['tab:Ocio', 'section:Multimedia', 'tab:Railway'])
    // The one line of upstream keeps a tab per group, all alike
    fireEvent.click(screen.getByRole('radio', { name: 'One line' }))
    expect(levels()).toEqual(['null:Ocio', 'null:Railway', 'null:Multimedia'])
  })

  it('reads the choice of this browser', async () => {
    remembered['nimbus-tab-bar'] = 'side'
    await open()
    expect(bars()).toEqual(['side'])
    remembered['nimbus-tab-bar'] = 'nonsense'
    resetTabBar()
  })
})

describe('the accounts the user signs in with', () => {
  it('are opened from the menu of the dashboard, which closes', async () => {
    await open()
    await edit()
    menu('Dashboard')
    fireEvent.click(screen.getByRole('button', { name: 'Sign-in accounts…' }))
    const dialog = screen.getByRole('dialog', { name: 'Sign-in accounts' })
    expect(within(dialog).getByText('No accounts yet.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Sign-in accounts…' })).toBeNull()
    // With accounts, the groups of the board are there to give one to
    fireEvent.click(within(dialog).getByRole('button', { name: 'Add account' }))
    expect(
      within(within(dialog).getByLabelText('Tab or section'))
        .getAllByRole('option')
        .map((option) => option.textContent?.trim())
    ).toEqual(['—', 'Ocio', 'Multimedia', 'Railway'])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog', { name: 'Sign-in accounts' })).toBeNull()
  })
})

describe('the backdrop of the open tab', () => {
  const root = document.documentElement
  const second = () => root.style.getPropertyValue('--backdrop-dark-2')

  it('wears the color of the group of the tab, and that of the next one opened', async () => {
    vi.mocked(api.getGroups).mockResolvedValue({
      data: groups.map((g) => (g.id === 'rail' ? { ...g, color: '#8b5cf6' } : g)),
    })
    await open()
    expect(root.getAttribute('data-group-backdrop')).toBe('glass')
    expect(second()).toBe(backdropStops('#ef4444', 'contrast')!.dark[1])
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    expect(second()).toBe(backdropStops('#8b5cf6', 'contrast')!.dark[1])
    // Nothing of it is left on the other pages
    cleanup()
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
  })

  it('is chosen in the menu of the dashboard, and remembered', async () => {
    await open()
    await edit()
    menu('Dashboard')
    expect(screen.getByRole('radio', { name: 'Group color, with contrast' })).toBeChecked()
    fireEvent.click(screen.getByRole('radio', { name: 'Group color alone' }))
    expect(screen.getByRole('radio', { name: 'Group color alone' })).toBeChecked()
    expect(remembered['nimbus-group-backdrop']).toBe('mono')
    expect(second()).toBe(backdropStops('#ef4444', 'mono')!.dark[1])

    fireEvent.click(screen.getByRole('radio', { name: 'None' }))
    expect(root.hasAttribute('data-group-backdrop')).toBe(false)
    expect(remembered['nimbus-group-backdrop']).toBe('off')
  })

  it('keeps the glass set in Settings', async () => {
    Object.assign(theme, { glass: { cardOpacity: 70 } })
    try {
      await open()
      expect(root.getAttribute('data-group-backdrop')).toBe('')
    } finally {
      Reflect.deleteProperty(theme, 'glass')
    }
  })
})

describe('the edit bar', () => {
  const bar = () => within(screen.getByRole('toolbar', { name: 'Edit bar' }))

  it('takes the place of the buttons of the header and of the tabs', async () => {
    await open()
    // Looked at: the header of always
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    await edit()
    // One Done, in the bar; no pencil or bin on the tabs, no Add after them
    expect(screen.getAllByRole('button', { name: 'Done' })).toHaveLength(1)
    expect(bar().getByRole('button', { name: 'Done' })).toBeInTheDocument()
    expect(within(screen.getByRole('tab', { name: 'Railway' })).queryAllByRole('button')).toEqual(
      []
    )
    expect(screen.queryByTitle('Add new group')).toBeNull()
    fireEvent.click(bar().getByRole('button', { name: 'Done' }))
    expect(await screen.findByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(screen.queryByRole('toolbar', { name: 'Edit bar' })).toBeNull()
  })

  // With blurred cards (Appearance) every card is a layer of its own, and what
  // comes later on the page is drawn over what comes before: the bar has to
  // be lifted over the tabs and the tiles, or its menus open under them
  it('is lifted over the rest of the page, for its menus', async () => {
    await open()
    await edit()
    const classes = screen.getByRole('toolbar', { name: 'Edit bar' }).className.split(' ')
    expect(classes).toContain('relative')
    expect(classes).toContain('z-30')
  })

  it('adds from one menu, closed again after choosing', async () => {
    await open()
    await edit()
    const toggle = bar().getByRole('button', { name: '+ Add' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    // Closed: its items are not there to press
    expect(screen.queryByRole('link', { name: 'Service' })).toBeNull()
    menu('+ Add')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('link', { name: 'Service' })).toHaveAttribute(
      'href',
      expect.stringContaining('/services/new')
    )
    expect(screen.getByRole('button', { name: 'Widget' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Section in Ocio' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Tab' })).toBeInTheDocument()
    // A note needs a free layout
    expect(screen.queryByRole('button', { name: 'Note' })).toBeNull()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
  })

  it('keeps the name of the menu of the tab to what is on screen', async () => {
    await open()
    await edit()
    menu('This tab')
    // The default group is not deleted
    expect(screen.getByRole('button', { name: 'Name, color and tile style…' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Delete Ocio/ })).toBeNull()
    closeMenu()
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    menu('This tab')
    expect(screen.getByRole('button', { name: 'Delete Railway…' })).toBeInTheDocument()
    closeMenu()
    // A section: reached through its tab, and the menu is named after what it is
    fireEvent.click(screen.getByRole('tab', { name: 'Ocio' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Multimedia' }))
    expect(bar().getByRole('button', { name: 'This section' })).toBeInTheDocument()
  })

  it('holds undo, redo and the note of a tab with a free layout', async () => {
    stored.ocio = newLayout(content)
    await open()
    await edit()
    const undo = bar().getByRole('button', { name: 'Undo' })
    expect(undo).toBeDisabled()
    // No toolbar of the layout over the page: the bar is the only one
    expect(screen.getAllByRole('toolbar')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: /^Width of Multimedia/ }))
    expect(sectionOf('media')?.style.gridColumn).toBe('span 2')
    fireEvent.click(bar().getByRole('button', { name: 'Undo' }))
    expect(sectionOf('media')?.style.gridColumn).toBe('span 6')
    fireEvent.click(bar().getByRole('button', { name: 'Redo' }))
    expect(sectionOf('media')?.style.gridColumn).toBe('span 2')

    menu('+ Add')
    fireEvent.click(screen.getByRole('button', { name: 'Note' }))
    expect(screen.getByRole('textbox', { name: 'Note' })).toBeInTheDocument()
    expect(bar().getByRole('button', { name: '+ Add' })).toHaveAttribute('aria-expanded', 'false')
    menu('This tab')
    fireEvent.click(screen.getByRole('checkbox', { name: 'Widgets as sections' }))
    expect(screen.getByRole('checkbox', { name: 'Widgets as sections' })).toBeChecked()
  })

  it('leaves the layout out of the list view, which has none', async () => {
    theme.viewMode = 'list'
    try {
      await open()
      await edit()
      menu('This tab')
      expect(
        screen.getByRole('button', { name: 'Name, color and tile style…' })
      ).toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Free layout' })).toBeNull()
      expect(screen.queryByText('The free layout belongs to the tab, not to a section.')).toBeNull()
      expect(screen.queryByText('Layout')).toBeNull()
    } finally {
      theme.viewMode = 'grid'
    }
  })

  it('sends a tile of the layout to another tab from its menu, and back with undo', async () => {
    stored.ocio = newLayout(content)
    await open()
    await edit()
    fireEvent.click(screen.getByRole('button', { name: 'Actions of calibre' }))
    const places = screen.getByRole('combobox', { name: 'Move calibre to' })
    // The sections of its tab, then every other tab
    expect(
      [...places.querySelectorAll('optgroup')].map(
        (g) =>
          `${g.label}: ${[...g.querySelectorAll('option')].map((o) => o.textContent).join(', ')}`
      )
    ).toEqual(['This tab: Multimedia', 'Railway: Railway'])
    fireEvent.change(places, { target: { value: 'rail' } })
    await act(async () => {})
    expect(api.updateService).toHaveBeenLastCalledWith('calibre', { group_id: 'rail' })
    expect(document.querySelector('[data-layout-tile="service:calibre"]')).toBeNull()
    // It is on the other tab now, and one step back brings it home: the
    // default group, which is no group
    fireEvent.click(bar().getByRole('button', { name: 'Undo' }))
    await act(async () => {})
    expect(api.updateService).toHaveBeenLastCalledWith('calibre', { group_id: '' })
    expect(document.querySelector('[data-layout-tile="service:calibre"]')).not.toBeNull()
  })

  it('explains itself until told it is understood, and again when asked', async () => {
    await open()
    await edit()
    // The first time, the tips are there: those of the grid of always
    const help = screen.getByRole('note', { name: 'How to edit' })
    expect(within(help).getByText('Place freely.')).toBeInTheDocument()
    expect(within(help).queryByText('Size.')).toBeNull()
    expect(bar().getByRole('button', { name: 'Help' })).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(within(help).getByRole('button', { name: 'Got it' }))
    expect(screen.queryByRole('note')).toBeNull()
    expect(remembered['nimbus-edit-help']).toBe('closed')
    // On a section there is no layout to start
    fireEvent.click(bar().getByRole('button', { name: 'Help' }))
    fireEvent.click(screen.getByRole('tab', { name: 'Multimedia' }))
    expect(within(screen.getByRole('note')).queryByText('Place freely.')).toBeNull()
    expect(within(screen.getByRole('note')).getByText('All at once.')).toBeInTheDocument()
  })

  it('gives the tips of the free layout on a tab that has one, and stays closed once closed', async () => {
    stored.ocio = newLayout(content)
    remembered['nimbus-edit-help'] = 'closed'
    await open()
    await edit()
    expect(screen.queryByRole('note')).toBeNull()
    fireEvent.click(bar().getByRole('button', { name: 'Help' }))
    const help = within(screen.getByRole('note', { name: 'How to edit' }))
    expect(help.getByText('Size.')).toBeInTheDocument()
    expect(help.getByText(/right click/)).toBeInTheDocument()
    expect(help.queryByText('Place freely.')).toBeNull()
  })

  it('says why there is nothing to undo on a tab without a layout', async () => {
    await open()
    await edit()
    expect(bar().getByRole('button', { name: 'Undo' })).toBeDisabled()
    expect(bar().getByRole('button', { name: 'Undo' })).toHaveAttribute(
      'title',
      'Undo works on tabs with a free layout'
    )
  })
})
