import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import BoardManager, { openBoardManager } from '@/components/boards/BoardManager'
import BoardSwitcher from '@/components/boards/BoardSwitcher'
import DashboardView from '@/components/DashboardView'
import ServiceForm from '@/components/ServiceForm'
import WidgetModal from '@/components/widgets/WidgetModal'
import BoardPage from '@/app/(dashboard)/board/[slug]/page'
import NewServicePage from '@/app/(dashboard)/services/new/page'
import { getBoardsSnapshot, refreshBoards, resetBoards, useHomeHref } from '@/hooks/useBoards'
import { setBoardOnScreen, useBoardReadOnly } from '@/lib/dashboard-store'
import { api } from '@/lib/api'
import { announceDashboardChange } from '@/lib/user-events'
import type { Board, CardSize, Group, Service, Tile, Widget } from '@/types'

const replace = vi.fn()
const push = vi.fn()
let params: Record<string, string> = {}
let searchParams = new URLSearchParams()
vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace, push }),
  useParams: () => params,
  useSearchParams: () => searchParams,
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
    createService: vi.fn(),
    updateService: vi.fn(),
    updateWidget: vi.fn(),
    reorderTiles: vi.fn(),
    getCurrentUser: vi.fn(),
    createBoard: vi.fn(),
    updateBoard: vi.fn(),
    reorderBoards: vi.fn(),
    deleteBoard: vi.fn(),
  },
}))
// Polls right away instead of waiting for the full fetch to age
vi.mock('@/lib/polling', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/polling')>()),
  shouldSkipPoll: () => false,
}))
// The live data has its own tests
let stream: { boardId?: string; onResync: () => Promise<void> | void }
vi.mock('@/hooks/useDashboardStream', () => ({
  useDashboardStream: (options: typeof stream) => {
    stream = options
    return { snapshots: {} }
  },
  snapshotKey: (kind: string, id: string) => `${kind}:${id}`,
}))
// Lets a test drop a tile without a pointer
let dnd: { onDragEnd?: (event: never) => void } = {}
vi.mock('@dnd-kit/core', async (importOriginal) => {
  const original = await importOriginal<typeof import('@dnd-kit/core')>()
  return {
    ...original,
    DndContext: (props: Parameters<typeof original.DndContext>[0]) => {
      dnd = props
      return <original.DndContext {...props} />
    },
  }
})
vi.mock('@/components/DiscoveredTray', () => ({ default: () => <div data-testid="tray" /> }))
// Each tile shows its name and size; in edit mode it can be edited or made 1x1
vi.mock('@/components/ServicesGrid', () => ({
  default: ({
    tiles,
    onEditService,
    onSizeChange,
    onEditWidget,
    onWidgetSizeChange,
  }: {
    tiles: Tile[]
    onEditService?: (service: Service) => void
    onSizeChange?: (id: string, size: CardSize) => void
    onEditWidget?: (widget: Widget) => void
    onWidgetSizeChange?: (widget: Widget, size: CardSize) => void
  }) => (
    <ul>
      {tiles.map((tile) => (
        <li key={tile.id}>
          {tile.id}
          {tile.kind === 'service' ? (
            <>
              <span>{`${tile.service.name} ${tile.service.card_size}`}</span>
              {onEditService && (
                <button onClick={() => onEditService(tile.service)}>Edit {tile.id}</button>
              )}
              {onSizeChange && (
                <button onClick={() => onSizeChange(tile.id, '1x1')}>Resize {tile.id}</button>
              )}
            </>
          ) : (
            <>
              <span>{`${tile.widget.title} ${tile.widget.card_size}`}</span>
              {onEditWidget && (
                <button onClick={() => onEditWidget(tile.widget)}>Edit {tile.id}</button>
              )}
              {onWidgetSizeChange && (
                <button onClick={() => onWidgetSizeChange(tile.widget, '1x1')}>
                  Resize {tile.id}
                </button>
              )}
            </>
          )}
        </li>
      ))}
    </ul>
  ),
}))
vi.mock('@/components/IconSelector', () => ({ default: () => null }))
const theme = {
  openInNewTab: false,
  enableCardResizing: true,
  enableServiceGrouping: false,
  cardScale: 'medium',
  viewMode: 'grid',
  statusStrip: { enabled: false, chips: [] },
  groupDisplay: 'tabs',
  loading: false,
}
vi.mock('@/contexts/ThemeContext', () => ({ useTheme: () => theme }))

// happy-dom's localStorage has no clear()
const store: Record<string, string> = {}
Object.defineProperty(window, 'localStorage', {
  value: {
    getItem: (key: string) => store[key] ?? null,
    setItem: (key: string, value: string) => {
      store[key] = String(value)
    },
    removeItem: (key: string) => {
      delete store[key]
    },
  },
})

const board = (id: string, name: string, extra: Partial<Board> = {}): Board => ({
  id,
  name,
  slug: name.toLowerCase(),
  position: 0,
  is_default: false,
  is_shared: false,
  visibility: 'all',
  owned: true,
  can_edit: true,
  ...extra,
})
const home = board('b-home', 'Home', { is_default: true })
const lab = board('b-lab', 'Lab')
const family = board('b-family', 'Family', { owned: false, can_edit: false, is_shared: true })

const service: Service = {
  id: 's1',
  board_id: 'b-home',
  name: 'Plex',
  url: 'https://plex.test',
  icon: '🎬',
  icon_type: 'emoji',
  status: 'online',
  position: 0,
  card_size: '2x1',
  group_id: 'g1',
  monitoring_enabled: true,
  created_at: '2026-01-01T00:00:00Z',
}

async function loadBoards(boards: Board[]) {
  vi.mocked(api.getBoards).mockResolvedValue({ data: boards })
  await act(() => refreshBoards())
}

beforeEach(() => {
  vi.clearAllMocks()
  resetBoards()
  Object.keys(store).forEach((key) => delete store[key])
  window.history.replaceState(null, '', '/')
  params = {}
  searchParams = new URLSearchParams()
  vi.mocked(api.getBoards).mockResolvedValue({ data: [home] })
  vi.mocked(api.getServices).mockResolvedValue({ data: [service] })
  vi.mocked(api.getGroups).mockResolvedValue({ data: [] })
  vi.mocked(api.getWidgets).mockResolvedValue({ data: [] })
  vi.mocked(api.getWidgetTypes).mockResolvedValue({ data: [] })
  vi.mocked(api.getBoardIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrationKinds).mockResolvedValue({ data: [] })
})

afterEach(() => {
  vi.useRealTimers()
  act(() => setBoardOnScreen(null))
})

describe('BoardSwitcher', () => {
  it('is not there with one board', async () => {
    await loadBoards([home])
    const { container } = render(<BoardSwitcher variant="menu" />)
    expect(container).toBeEmptyDOMElement()
    render(<BoardSwitcher variant="list" />)
    expect(screen.queryByRole('group', { name: 'Boards' })).not.toBeInTheDocument()
  })

  it('links every board and marks the one on screen', async () => {
    await loadBoards([home, lab, family])
    act(() => setBoardOnScreen('b-lab'))
    render(<BoardSwitcher variant="list" />)
    const links = screen.getAllByRole('link')
    expect(links.map((l) => l.getAttribute('href'))).toEqual([
      '/dashboard',
      '/board/lab',
      '/board/family',
    ])
    expect(screen.getByRole('link', { name: 'Lab' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByRole('link', { name: 'Family · shared' })).toBeInTheDocument()

    // Choosing the default board makes /dashboard stay there
    fireEvent.click(screen.getByRole('link', { name: 'Home' }))
    expect(store['nimbus-last-board']).toBe('')
  })

  it("marks its owner's shared board too", async () => {
    await loadBoards([home, { ...lab, is_shared: true }])
    render(<BoardSwitcher variant="list" collapsed />)
    expect(screen.getByRole('link', { name: 'Lab · shared' })).toBeInTheDocument()
  })

  it('opens a menu in the canvas top bar', async () => {
    await loadBoards([home, family])
    act(() => setBoardOnScreen(''))
    render(<BoardSwitcher variant="menu" />)
    fireEvent.click(screen.getByRole('button', { name: /Home/ }))
    expect(screen.getByRole('link', { name: /Family/ })).toHaveAttribute('href', '/board/family')
    expect(screen.getByRole('button', { name: 'Manage boards' })).toBeInTheDocument()
  })
})

describe('moving a tile to another board', () => {
  it('offers nothing with one board of your own, even with a shared one', async () => {
    await loadBoards([home, family])
    render(<ServiceForm service={service} variant="modal" onSaved={vi.fn()} onCancel={vi.fn()} />)
    await waitFor(() => expect(api.getIntegrations).toHaveBeenCalled())
    expect(screen.queryByLabelText('Board')).not.toBeInTheDocument()
  })

  it('moves a service out of its group', async () => {
    await loadBoards([home, lab, family])
    vi.mocked(api.updateService).mockResolvedValue({ data: { ...service, board_id: 'b-lab' } })
    const onSaved = vi.fn()
    render(<ServiceForm service={service} variant="modal" onSaved={onSaved} onCancel={vi.fn()} />)
    const select = await screen.findByLabelText('Board')
    expect(Array.from(select.querySelectorAll('option')).map((o) => o.textContent)).toEqual([
      'Home (this board)',
      'Lab',
    ])
    fireEvent.change(select, { target: { value: 'b-lab' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(vi.mocked(api.updateService).mock.calls[0][1]).toMatchObject({
      board_id: 'b-lab',
      group_id: '',
    })
  })

  it('edits a service with the groups of its own board', async () => {
    await loadBoards([home, lab])
    theme.enableServiceGrouping = true
    try {
      render(
        <ServiceForm
          service={{ ...service, board_id: 'b-lab' }}
          variant="modal"
          onSaved={vi.fn()}
          onCancel={vi.fn()}
        />
      )
      await waitFor(() => expect(api.getGroups).toHaveBeenCalledWith('b-lab'))
    } finally {
      theme.enableServiceGrouping = false
    }
  })

  it('leaves the board alone when it is not changed', async () => {
    await loadBoards([home, lab])
    vi.mocked(api.updateService).mockResolvedValue({ data: service })
    const onSaved = vi.fn()
    render(<ServiceForm service={service} variant="modal" onSaved={onSaved} onCancel={vi.fn()} />)
    await screen.findByLabelText('Board')
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(vi.mocked(api.updateService).mock.calls[0][1]).not.toHaveProperty('board_id')
  })

  it('moves a widget', async () => {
    await loadBoards([home, lab])
    const widget = {
      id: 'w1',
      board_id: 'b-lab',
      type: 'clock',
      title: 'Clock',
      group_id: null,
      config: {},
      enabled: true,
    } as unknown as Widget
    vi.mocked(api.updateWidget).mockResolvedValue({ data: { ...widget, board_id: 'b-home' } })
    const onSaved = vi.fn()
    render(<WidgetModal types={[]} widget={widget} onClose={vi.fn()} onSaved={onSaved} />)
    fireEvent.change(await screen.findByLabelText('Board'), { target: { value: 'b-home' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(onSaved).toHaveBeenCalled())
    expect(vi.mocked(api.updateWidget).mock.calls[0][1]).toMatchObject({ board_id: 'b-home' })
  })
})

function ReadOnlyProbe() {
  return <p>{useBoardReadOnly() ? 'locked' : 'editable'}</p>
}

describe('DashboardView', () => {
  it('reads the default board as before boards existed', async () => {
    render(<DashboardView />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    for (const call of [api.getServices, api.getGroups, api.getWidgets]) {
      expect(vi.mocked(call).mock.calls).toEqual([[undefined]])
    }
    expect(screen.getByRole('button', { name: /Edit/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Add Service/ })).toHaveAttribute(
      'href',
      '/services/new?from=dashboard'
    )
    expect(screen.getByTestId('tray')).toBeInTheDocument()
    expect(api.getBoardIntegrations).not.toHaveBeenCalled()
  })

  it('shows a shared board read-only', async () => {
    render(
      <>
        <DashboardView board={family} />
        <ReadOnlyProbe />
      </>
    )
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(api.getServices).toHaveBeenCalledWith('b-family')
    expect(api.getBoardIntegrations).toHaveBeenCalledWith('b-family')
    expect(screen.getByText('Read-only: shared board')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Edit/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /Add Service/ })).not.toBeInTheDocument()
    expect(screen.queryByTestId('tray')).not.toBeInTheDocument()
    expect(screen.getByText('locked'), 'the user menu offers no "Edit layout"').toBeInTheDocument()
  })

  it('adds to the board it shows', async () => {
    render(<DashboardView board={lab} />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Add Service/ })).toHaveAttribute(
      'href',
      '/services/new?from=dashboard&board=b-lab'
    )
    expect(screen.queryByTestId('tray'), 'discovery adds to the default board').toBeNull()
  })

  it('shows a kiosk without buttons or notes', async () => {
    window.history.replaceState(null, '', '/board/lab?kiosk=1')
    render(<DashboardView board={lab} />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(screen.queryByText(/Read-only/)).not.toBeInTheDocument()
  })

  it('drops a service moved to another board from the default board', async () => {
    await loadBoards([home, lab])
    vi.mocked(api.updateService).mockResolvedValue({ data: { ...service, board_id: 'b-lab' } })
    store['nimbus-last-board'] = ''
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Edit s1' }))
    fireEvent.change(await screen.findByLabelText('Board'), { target: { value: 'b-lab' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save Changes' }))
    await waitFor(() => expect(screen.queryByText('s1')).not.toBeInTheDocument())
  })

  it('sends a new user with an empty board to the shared board', async () => {
    vi.mocked(api.getBoards).mockResolvedValue({ data: [home, family] })
    vi.mocked(api.getServices).mockResolvedValue({ data: [] })
    render(<DashboardView />)
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/board/family'))
  })

  it('stays when the user chose the default board, or in a kiosk', async () => {
    vi.mocked(api.getBoards).mockResolvedValue({ data: [home, family] })
    vi.mocked(api.getServices).mockResolvedValue({ data: [] })
    store['nimbus-last-board'] = ''
    const { unmount } = render(<DashboardView />)
    await screen.findByText(/Edit/)
    await act(() => refreshBoards())
    unmount()

    delete store['nimbus-last-board']
    window.history.replaceState(null, '', '/dashboard?kiosk=1')
    render(<DashboardView />)
    await waitFor(() => expect(api.getBoards).toHaveBeenCalled())
    expect(replace).not.toHaveBeenCalled()
  })

  it('shows a board that was open before at once, to edit once it is refreshed', async () => {
    const s2 = { ...service, id: 's2', position: 1 }
    vi.mocked(api.getServices).mockResolvedValueOnce({ data: [service, s2] })
    const first = render(<DashboardView board={lab} />)
    await screen.findByText('s1')
    first.unmount()

    let refresh!: (response: { data: Service[] }) => void
    vi.mocked(api.getServices).mockReturnValueOnce(new Promise((resolve) => (refresh = resolve)))
    render(<DashboardView board={lab} />)
    expect(shown()).toEqual(['s1', 's2'])
    fireEvent.click(screen.getByRole('button', { name: /^Edit$/ }))
    expect(screen.queryByRole('button', { name: 'Edit s1' })).not.toBeInTheDocument()

    await act(async () => refresh({ data: [s2] }))
    expect(shown()).toEqual(['s2'])
    expect(screen.getByRole('button', { name: 'Edit s2' })).toBeInTheDocument()
  })

  it.each([
    ['services', () => vi.mocked(api.getServices)],
    ['groups', () => vi.mocked(api.getGroups)],
    ['widgets', () => vi.mocked(api.getWidgets)],
  ])('lets nobody edit a remembered board without its %s, and says so', async (_, request) => {
    const first = render(<DashboardView board={lab} />)
    await screen.findByText('s1')
    first.unmount()

    request().mockResolvedValue({ error: { message: 'Server error' } })
    render(<DashboardView board={lab} />)
    expect(screen.queryByText(/could not be/)).not.toBeInTheDocument()
    expect(await screen.findByText(/board could not be refreshed/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Edit$/ }))
    expect(shown()).toEqual(['s1'])
    expect(screen.queryByRole('button', { name: 'Edit s1' })).not.toBeInTheDocument()
  })

  it('leaves a remembered board that was withdrawn meanwhile', async () => {
    const first = render(<DashboardView board={family} />)
    await screen.findByText('s1')
    first.unmount()

    vi.mocked(api.getServices).mockResolvedValue({ error: { message: 'Board not found' } })
    store['nimbus-last-board'] = 'b-family'
    render(<DashboardView board={family} />)
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/dashboard'))
    // Or /dashboard would send them back
    expect(store['nimbus-last-board']).toBe('')
  })

  it('moves the user on when the page of a withdrawn board drops the view first', async () => {
    await loadBoards([home, family])
    params = { slug: 'family' }
    vi.mocked(api.getServices).mockResolvedValue({ error: { message: 'Board not found' } })
    vi.mocked(api.getBoards).mockResolvedValue({ data: [home] })
    render(<BoardPage />)
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/dashboard'))
  })

  it('leaves the user where they went while the boards load again', async () => {
    let boardsIn!: (response: { data: Board[] }) => void
    await loadBoards([home, family])
    vi.mocked(api.getBoards).mockReturnValueOnce(new Promise((resolve) => (boardsIn = resolve)))
    vi.mocked(api.getServices).mockResolvedValue({ error: { message: 'Board not found' } })
    render(<DashboardView board={family} />)
    await waitFor(() => expect(boardsIn).toBeDefined())
    window.history.replaceState(null, '', '/services')
    await act(async () => boardsIn({ data: [home] }))
    expect(replace).not.toHaveBeenCalled()
  })

  it('moves nobody who left before a board turns out to be withdrawn', async () => {
    let answer!: (response: { error: { message: string } }) => void
    vi.mocked(api.getServices).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
    store['nimbus-last-board'] = 'b-lab'
    render(<DashboardView board={family} />).unmount()
    await act(async () => answer({ error: { message: 'Board not found' } }))
    expect(replace).not.toHaveBeenCalled()
    expect(store['nimbus-last-board']).toBe('b-lab')
  })

  it('does not trust what is left of a board that never loaded in full', async () => {
    vi.mocked(api.getGroups).mockResolvedValueOnce({ error: { message: 'Server error' } })
    const first = render(<DashboardView board={lab} />)
    await screen.findByText('s1')
    first.unmount()

    vi.mocked(api.getServices).mockResolvedValue({ error: { message: 'Server error' } })
    render(<DashboardView board={lab} />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    expect(shown()).toEqual(['s1'])
    expect(screen.queryByRole('button', { name: 'Edit s1' })).not.toBeInTheDocument()
  })

  it('waits for what an assistant changed while a remembered board was refreshed', async () => {
    const first = render(<DashboardView board={lab} />)
    await screen.findByText('s1')
    first.unmount()

    const answers: ((response: { data: Service[] }) => void)[] = []
    vi.mocked(api.getServices).mockImplementation(
      () => new Promise((resolve) => answers.push(resolve))
    )
    render(<DashboardView board={lab} />)
    fireEvent.click(screen.getByRole('button', { name: /^Edit$/ }))
    await act(async () => announceDashboardChange())
    await act(async () => answers[0]({ data: [service] }))
    expect(screen.queryByRole('button', { name: 'Edit s1' })).not.toBeInTheDocument()
    await act(async () => answers[1]({ data: [{ ...service, id: 's2' }] }))
    expect(screen.getByRole('button', { name: 'Edit s2' })).toBeInTheDocument()
  })

  it('shows nothing of the default board on the way to the board opened last', async () => {
    await loadBoards([home, lab])
    store['nimbus-last-board'] = 'b-lab'
    render(<DashboardView />)
    await waitFor(() => expect(replace).toHaveBeenCalledWith('/board/lab'))
    await waitFor(() => expect(api.getServices).toHaveBeenCalled())
    await act(async () => {})
    expect(screen.queryByText('s1')).not.toBeInTheDocument()
  })

  it('refetches a kiosk every five minutes without the spinner', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    window.history.replaceState(null, '', '/board/lab?kiosk=1')
    render(<DashboardView board={lab} />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(api.getServices).toHaveBeenCalledTimes(1)
    let answer!: (response: { data: Service[] }) => void
    vi.mocked(api.getServices).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
    await act(() => vi.advanceTimersByTimeAsync(5 * 60 * 1000))
    expect(api.getServices).toHaveBeenCalledTimes(2)
    // While the refetch is out, the board stays on screen
    expect(screen.queryByText('Loading dashboard...')).not.toBeInTheDocument()
    expect(screen.getByText('s1')).toBeInTheDocument()
    await act(async () => answer({ data: [{ ...service, id: 's2' }] }))
    expect(screen.getByText('s2')).toBeInTheDocument()
    expect(screen.queryByText('s1')).not.toBeInTheDocument()
  })

  it("shows the server's order after a move it could not save", async () => {
    vi.mocked(api.getServices).mockResolvedValue({
      data: [service, { ...service, id: 's2', position: 1 }],
    })
    vi.mocked(api.reorderTiles).mockResolvedValue({ error: { message: 'Server error' } })
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    expect(api.getServices).toHaveBeenCalledTimes(1)
    await act(async () =>
      dnd.onDragEnd?.({ active: { id: 'service:s1' }, over: { id: 'service:s2' } } as never)
    )
    await waitFor(() => expect(api.getServices).toHaveBeenCalledTimes(2))
    expect(api.reorderTiles).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Loading dashboard...')).not.toBeInTheDocument()
  })

  // The tiles in the order they are shown
  const shown = () => screen.getAllByRole('listitem').map((item) => item.firstChild?.textContent)
  const drop = (active: string, over: string) =>
    act(async () => dnd.onDragEnd?.({ active: { id: active }, over: { id: over } } as never))

  it("shows the server's tiles after a group move that failed behind another save", async () => {
    theme.enableServiceGrouping = true
    const group = (id: string, name: string, isDefault: boolean) =>
      ({ id, name, board_id: 'b-home', is_default: isDefault, tile_style: 'cards' }) as Group
    vi.mocked(api.getGroups).mockResolvedValue({
      data: [group('g1', 'Services', true), group('g2', 'Media', false)],
    })
    const s2 = { ...service, id: 's2', position: 1 }
    vi.mocked(api.getServices)
      .mockResolvedValueOnce({ data: [service, s2] })
      // The reorder reached the server, the group move did not
      .mockResolvedValueOnce({
        data: [
          { ...s2, position: 0 },
          { ...service, position: 1 },
        ],
      })
    let saveOrder!: (response: { data: undefined }) => void
    vi.mocked(api.reorderTiles).mockReturnValueOnce(new Promise((resolve) => (saveOrder = resolve)))
    vi.mocked(api.updateService).mockResolvedValue({ error: { message: 'Server error' } })
    try {
      render(<DashboardView />)
      fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
      await waitFor(() => expect(shown()).toEqual(['s1', 's2']))
      await drop('service:s1', 'service:s2')
      expect(shown()).toEqual(['s2', 's1'])
      // Queued behind the reorder, which is still out
      await drop('service:s2', 'group-g2')
      expect(shown()).toEqual(['s1'])
      expect(api.updateService).not.toHaveBeenCalled()

      await act(async () => saveOrder({ data: undefined }))
      await waitFor(() => expect(api.getServices).toHaveBeenCalledTimes(2))
      expect(api.updateService).toHaveBeenCalledWith('s2', { group_id: 'g2' })
      await waitFor(() => expect(shown()).toEqual(['s2', 's1']))
      expect(api.reorderTiles).toHaveBeenCalledTimes(1)
    } finally {
      theme.enableServiceGrouping = false
    }
  })

  it('drops a first load that an assistant overtook', async () => {
    let first!: (response: { data: Service[] }) => void
    vi.mocked(api.getServices)
      .mockReturnValueOnce(new Promise((resolve) => (first = resolve)))
      .mockResolvedValue({ data: [{ ...service, id: 's2' }] })
    render(<DashboardView />)
    await act(async () => announceDashboardChange())
    expect(await screen.findByText('s2')).toBeInTheDocument()
    await act(async () => first({ data: [service] }))
    expect(shown()).toEqual(['s2'])
  })

  it('loads what an assistant changed after a size that is still being saved', async () => {
    let save!: (response: { data: Service }) => void
    vi.mocked(api.updateService).mockReturnValueOnce(new Promise((resolve) => (save = resolve)))
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Resize s1' }))
    expect(await screen.findByText('Plex 1x1')).toBeInTheDocument()

    await act(async () => announceDashboardChange())
    expect(api.getServices).toHaveBeenCalledTimes(1)
    const resized: Service = { ...service, card_size: '1x1' }
    vi.mocked(api.getServices).mockResolvedValue({ data: [resized] })
    await act(async () => save({ data: resized }))
    await waitFor(() => expect(api.getServices).toHaveBeenCalledTimes(2))
    expect(await screen.findByText('Plex 1x1')).toBeInTheDocument()
  })

  it('takes no move while the order is reloaded after a failed save', async () => {
    const s2 = { ...service, id: 's2', position: 1 }
    let reload!: (response: { data: Service[] }) => void
    vi.mocked(api.getServices)
      .mockResolvedValueOnce({ data: [service, s2] })
      .mockReturnValueOnce(new Promise((resolve) => (reload = resolve)))
    vi.mocked(api.reorderTiles).mockResolvedValueOnce({ error: { message: 'Server error' } })
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    await drop('service:s1', 'service:s2')
    await waitFor(() => expect(api.getServices).toHaveBeenCalledTimes(2))

    // Made while the reload is out: its order would replace this move
    await drop('service:s1', 'service:s2')
    expect(shown()).toEqual(['s1', 's2'])
    await act(async () => reload({ data: [service, s2] }))
    expect(shown()).toEqual(['s1', 's2'])
    expect(api.reorderTiles).toHaveBeenCalledTimes(1)

    // Once it is in, tiles move again
    vi.mocked(api.reorderTiles).mockResolvedValueOnce({ data: undefined })
    await drop('service:s1', 'service:s2')
    expect(shown()).toEqual(['s2', 's1'])
    await waitFor(() => expect(api.reorderTiles).toHaveBeenCalledTimes(2))
  })

  it('shows what an assistant changed, after the moves still being saved', async () => {
    const s2 = { ...service, id: 's2', position: 1 }
    vi.mocked(api.getServices)
      .mockResolvedValueOnce({ data: [service, s2] })
      .mockResolvedValueOnce({ data: [{ ...service, id: 's3' }] })
    let saved!: (response: { data: undefined }) => void
    vi.mocked(api.reorderTiles).mockReturnValueOnce(new Promise((resolve) => (saved = resolve)))
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    await drop('service:s1', 'service:s2')
    await act(async () => announceDashboardChange())
    expect(api.getServices).toHaveBeenCalledTimes(1)

    await act(async () => saved({ data: undefined }))
    await waitFor(() => expect(shown()).toEqual(['s3']))
    expect(screen.queryByText('Loading dashboard...')).not.toBeInTheDocument()
  })

  it('undoes only the size of a resize that failed after an edit was saved', async () => {
    let failResize!: (response: { error: { message: string } }) => void
    vi.mocked(api.updateService)
      .mockReturnValueOnce(new Promise((resolve) => (failResize = resolve)))
      .mockResolvedValueOnce({ data: { ...service, name: 'Jellyfin' } })
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Resize s1' }))
    expect(screen.getByText('Plex 1x1')).toBeInTheDocument()
    // Saved while the resize is out
    fireEvent.click(screen.getByRole('button', { name: 'Edit s1' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Save Changes' }))
    expect(await screen.findByText(/^Jellyfin/)).toBeInTheDocument()
    await act(async () => failResize({ error: { message: 'Server error' } }))
    expect(screen.getByText('Jellyfin 2x1')).toBeInTheDocument()
  })

  it('undoes only the size of a widget resize that failed after an edit was saved', async () => {
    const clock = {
      id: 'w1',
      board_id: 'b-home',
      type: 'clock',
      title: 'Clock',
      group_id: null,
      integration_id: null,
      config: {},
      card_size: '2x1',
      position: 1,
      refresh_seconds: 300,
      enabled: true,
    } as unknown as Widget
    vi.mocked(api.getWidgets).mockResolvedValue({ data: [clock] })
    let failResize!: (response: { error: { message: string } }) => void
    vi.mocked(api.updateWidget)
      .mockReturnValueOnce(new Promise((resolve) => (failResize = resolve)))
      .mockResolvedValueOnce({ data: { ...clock, title: 'Kitchen' } })
    render(<DashboardView />)
    fireEvent.click(await screen.findByRole('button', { name: /^Edit$/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Resize w1' }))
    expect(screen.getByText('Clock 1x1')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Edit w1' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Save Changes' }))
    expect(await screen.findByText(/^Kitchen/)).toBeInTheDocument()
    await act(async () => failResize({ error: { message: 'Server error' } }))
    expect(screen.getByText('Kitchen 2x1')).toBeInTheDocument()
  })

  it('leaves a board that is no longer shared', async () => {
    render(<DashboardView board={family} />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(stream.boardId).toBe('b-family')
    vi.mocked(api.getServices).mockResolvedValue({ error: { message: 'Board not found' } })
    vi.mocked(api.getBoards).mockClear()
    await act(() => stream.onResync())
    expect(api.getBoards).toHaveBeenCalled()
    expect(replace).toHaveBeenCalledWith('/dashboard')
  })
})

describe('the boards list', () => {
  it('links the dashboard to the board opened last', async () => {
    await loadBoards([home, lab])
    const Probe = () => <a href={useHomeHref()}>Dashboard</a>
    store['nimbus-last-board'] = 'b-lab'
    const { unmount } = render(<Probe />)
    expect(screen.getByRole('link')).toHaveAttribute('href', '/board/lab')
    unmount()

    store['nimbus-last-board'] = ''
    render(<Probe />)
    expect(screen.getByRole('link')).toHaveAttribute('href', '/dashboard')
  })

  it('loads again when the boards changed during a load', async () => {
    let answer!: (response: { data: Board[] }) => void
    vi.mocked(api.getBoards).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)))
    vi.mocked(api.getBoards).mockResolvedValueOnce({ data: [home, lab] })
    const first = refreshBoards()
    // A board was created while the first load was out
    const second = refreshBoards()
    expect(refreshBoards()).toBe(second)
    answer({ data: [home] })
    await first
    await second
    expect(api.getBoards).toHaveBeenCalledTimes(2)
    expect(getBoardsSnapshot()).toEqual([home, lab])
  })

  it('tells a failed load from a missing board, and loads again on the next visit', async () => {
    vi.mocked(api.getBoards).mockResolvedValue({ error: { message: 'Server error' } })
    params = { slug: 'lab' }
    const { unmount } = render(<BoardPage />)
    expect(await screen.findByText(/Boards could not be loaded/)).toBeInTheDocument()
    expect(screen.queryByText('Board not found')).not.toBeInTheDocument()
    unmount()

    vi.mocked(api.getBoards).mockResolvedValue({ data: [home, lab] })
    render(<BoardPage />)
    expect(await screen.findByText('s1')).toBeInTheDocument()
    expect(api.getServices).toHaveBeenCalledWith('b-lab')
  })
})

describe('adding a service to a board', () => {
  it('only offers the form for a board of the user', async () => {
    await loadBoards([home, lab, family])
    searchParams = new URLSearchParams('board=b-family&from=dashboard')
    const { unmount } = render(<NewServicePage />)
    expect(await screen.findByText('Board not found')).toBeInTheDocument()
    expect(screen.queryByLabelText(/Service Name/)).not.toBeInTheDocument()
    unmount()

    searchParams = new URLSearchParams('board=b-lab&from=dashboard')
    render(<NewServicePage />)
    expect(await screen.findByLabelText(/Service Name/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /Back to Dashboard/ })).toHaveAttribute(
      'href',
      '/board/lab'
    )
  })

  it('shows the groups of the board it was given last', async () => {
    theme.enableServiceGrouping = true
    const group = (id: string, name: string, boardId: string) =>
      ({ id, name, board_id: boardId, is_default: false }) as Group
    let answerLab!: (response: { data: Group[] }) => void
    vi.mocked(api.getGroups).mockImplementation((boardId) =>
      boardId === 'b-lab'
        ? new Promise((resolve) => (answerLab = resolve))
        : Promise.resolve({ data: [group('g-home', 'Home apps', 'b-home')] })
    )
    try {
      const { rerender } = render(<ServiceForm boardId="b-lab" onSaved={() => {}} />)
      rerender(<ServiceForm boardId="b-home" onSaved={() => {}} />)
      expect(await screen.findByRole('option', { name: /Home apps/ })).toBeInTheDocument()
      await act(async () => answerLab({ data: [group('g-lab', 'Lab apps', 'b-lab')] }))
      expect(screen.queryByRole('option', { name: /Lab apps/ })).not.toBeInTheDocument()
      expect(screen.getByRole('option', { name: /Home apps/ })).toBeInTheDocument()
    } finally {
      theme.enableServiceGrouping = false
    }
  })

  it('sends no group of the board it was given before while the new groups load', async () => {
    theme.enableServiceGrouping = true
    const homeApps = { id: 'g-home', name: 'Home apps', board_id: 'b-home', is_default: true }
    vi.mocked(api.getGroups).mockImplementation((boardId) =>
      boardId === 'b-lab' ? new Promise(() => {}) : Promise.resolve({ data: [homeApps as Group] })
    )
    vi.mocked(api.createService).mockResolvedValue({ data: { ...service, board_id: 'b-lab' } })
    const onSaved = vi.fn()
    try {
      const { rerender } = render(<ServiceForm boardId="b-home" onSaved={onSaved} />)
      // The select shows before the default group is picked in it
      await waitFor(() => expect(screen.getByLabelText('Group')).toHaveValue('g-home'))
      rerender(<ServiceForm boardId="b-lab" onSaved={onSaved} />)
      fireEvent.change(screen.getByLabelText(/Service Name/), { target: { value: 'Grafana' } })
      fireEvent.change(screen.getByLabelText(/Service URL/), {
        target: { value: 'https://grafana.lan' },
      })
      fireEvent.click(screen.getByRole('button', { name: 'Create Service' }))
      await waitFor(() => expect(onSaved).toHaveBeenCalled())
      const sent = vi.mocked(api.createService).mock.calls[0][0]
      expect(sent.board_id).toBe('b-lab')
      expect(sent.group_id).toBeUndefined()
    } finally {
      theme.enableServiceGrouping = false
    }
  })
})

describe('BoardManager', () => {
  beforeEach(async () => {
    vi.mocked(api.getCurrentUser).mockResolvedValue({ data: { role: 'admin' } as never })
    vi.mocked(api.createBoard).mockResolvedValue({ data: lab })
    vi.mocked(api.deleteBoard).mockResolvedValue({ data: undefined })
    await loadBoards([home, lab])
  })

  const open = async () => {
    render(<BoardManager />)
    act(() => openBoardManager())
    return screen.findByRole('dialog', { name: 'Boards' })
  }

  it('creates a shared board', async () => {
    await open()
    fireEvent.change(screen.getByLabelText('New board'), { target: { value: ' Family ' } })
    fireEvent.click(await screen.findByLabelText('Share with every user, read-only'))
    vi.mocked(api.getBoards).mockClear()
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() =>
      expect(api.createBoard).toHaveBeenCalledWith({ name: 'Family', is_shared: true })
    )
    await waitFor(() => expect(api.getBoards).toHaveBeenCalled())
    expect(screen.getByLabelText('New board')).toHaveValue('')
  })

  it('deletes a board and moves its tiles, or deletes them too', async () => {
    await open()
    expect(screen.queryByRole('button', { name: 'Delete Home' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Delete Lab' }))
    expect(screen.getByLabelText('Board to move them to')).toHaveValue('b-home')
    fireEvent.click(screen.getByRole('button', { name: 'Delete board' }))
    await waitFor(() => expect(api.deleteBoard).toHaveBeenCalledWith('b-lab', 'b-home'))
    expect(push, 'the board was not on screen').not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Delete Lab' }))
    fireEvent.click(screen.getByLabelText('Delete them with the board'))
    fireEvent.click(screen.getByRole('button', { name: 'Delete board' }))
    await waitFor(() => expect(api.deleteBoard).toHaveBeenLastCalledWith('b-lab', undefined))
  })

  it('leaves the deleted board when it is on screen', async () => {
    act(() => setBoardOnScreen('b-lab'))
    await open()
    fireEvent.click(screen.getByRole('button', { name: 'Delete Lab' }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete board' }))
    await waitFor(() => expect(push).toHaveBeenCalledWith('/dashboard'))
    expect(store['nimbus-last-board']).toBe('')
  })
})
