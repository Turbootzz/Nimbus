import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import { DndContext } from '@dnd-kit/core'
import { SortableContext } from '@dnd-kit/sortable'
import StyledTiles, { StyledTile, sortServices } from '@/components/personal/StyledTiles'
import ServicesGrid from '@/components/ServicesGrid'
import { api } from '@/lib/api'
import { setBoardOnScreen, setBoardReadOnly } from '@/lib/dashboard-store'
import { loadPersonalData } from '@/lib/personal'
import { clearServiceDetailCache } from '@/lib/service-detail'
import {
  PERSONAL_TILE_STYLES,
  hostOf,
  isPersonalTileStyle,
  isWide,
  otherWidth,
  servicesComeFirst,
} from '@/lib/tile-styles'
import { sortableOrder, tileKey } from '@/lib/tiles'
import type { PersonalTileStyle, Service, Tile, Widget } from '@/types'

vi.mock('@/lib/api', () => ({ api: { call: vi.fn(), getServiceMetrics: vi.fn() } }))
vi.mock('@/components/ServiceIcon', () => ({
  default: ({ size }: { size: string }) => <span data-testid="icon" data-size={size} />,
}))
vi.mock('@/components/ServiceCard', () => ({
  default: ({ service }: { service: Service }) => <div data-testid="card">{service.name}</div>,
}))
vi.mock('@/components/widgets/WidgetCard', () => ({
  default: ({ widget }: { widget: Widget }) => <div data-testid="widget">{widget.title}</div>,
}))

const service = (id: string, extra: Partial<Service> = {}): Service => ({
  id,
  name: id,
  url: `https://${id}.home.arpa/`,
  icon: '🔗',
  icon_type: 'emoji',
  status: 'online',
  response_time: 12,
  position: 0,
  card_size: '2x1',
  monitoring_enabled: true,
  created_at: '',
  ...extra,
})

const services = [
  service('whois', { description: 'DNS, WHOIS y certificados' }),
  service('tor', { monitoring_enabled: false, description: 'Anonimato', card_size: '1x1' }),
  service('nas', { status: 'offline', url: 'https://alfa.home.arpa/' }),
]

// What lib/personal.ts gets from the server
let personal: { tags: Record<string, string[]>; checks: unknown[] }

function draw(
  tileStyle: PersonalTileStyle,
  props: Partial<React.ComponentProps<typeof StyledTiles>> = {}
) {
  const tiles = (
    <StyledTiles tileStyle={tileStyle} services={services} openInNewTab={false} {...props} />
  )
  // Edit mode drags, which needs dnd-kit around the tiles like the dashboard has
  return render(
    props.isEditMode ? (
      <DndContext>
        <SortableContext items={services.map((s) => tileKey({ kind: 'service', id: s.id }))}>
          {tiles}
        </SortableContext>
      </DndContext>
    ) : (
      tiles
    )
  )
}

const linkNames = () => screen.getAllByRole('link').map((link) => link.textContent)

beforeEach(async () => {
  vi.clearAllMocks()
  clearServiceDetailCache()
  personal = { tags: {}, checks: [] }
  vi.mocked(api.call).mockImplementation(async (endpoint: string) => ({
    data: (endpoint.startsWith('/services/tags')
      ? personal.tags
      : endpoint.startsWith('/services/checks')
        ? personal.checks
        : endpoint.startsWith('/groups/parents')
          ? {}
          : []) as never,
  }))
  vi.mocked(api.getServiceMetrics).mockResolvedValue({ error: { message: 'none' } })
  await act(() => loadPersonalData(true))
})

afterEach(() => {
  act(() => {
    setBoardReadOnly(false)
    setBoardOnScreen(null)
  })
})

describe('tile styles: helpers', () => {
  it('knows the styles of the fork from upstream ones', () => {
    expect(PERSONAL_TILE_STYLES).toHaveLength(12)
    expect(new Set(PERSONAL_TILE_STYLES).size).toBe(12)
    expect(isPersonalTileStyle('compact')).toBe(true)
    expect(isPersonalTileStyle('cards')).toBe(false)
    expect(isPersonalTileStyle('chips')).toBe(false)
    expect(isPersonalTileStyle(undefined)).toBe(false)
    expect(servicesComeFirst('cards')).toBe(false)
    expect(servicesComeFirst(undefined)).toBe(false)
    expect(servicesComeFirst('chips')).toBe(true)
    expect(servicesComeFirst('table')).toBe(true)
  })

  it('reads and flips the width of a card', () => {
    expect(isWide('2x1')).toBe(true)
    expect(isWide('2x2')).toBe(true)
    expect(isWide('1x1')).toBe(false)
    expect(isWide(undefined)).toBe(true)
    expect(otherWidth('2x1')).toBe('1x1')
    expect(otherWidth('1x1')).toBe('2x1')
    // A service has no 1x2
    expect(otherWidth('2x2')).toBe('1x1')
    expect(otherWidth('1x2')).toBe('2x1')
  })

  it('shows the host of an address, or the address when it is not one', () => {
    expect(hostOf('https://pve.home.arpa:8006/ui')).toBe('pve.home.arpa:8006')
    expect(hostOf('no es una dirección')).toBe('no es una dirección')
  })

  it('puts the services before the widgets when dragging, in every style but cards', () => {
    const tiles = [
      { kind: 'widget', id: 'w' },
      { kind: 'service', id: 's' },
    ] as unknown as Tile[]
    expect(sortableOrder(tiles, 'grid', 'cards').map((t) => t.id)).toEqual(['w', 's'])
    expect(sortableOrder(tiles, 'grid', undefined).map((t) => t.id)).toEqual(['w', 's'])
    for (const style of ['chips', ...PERSONAL_TILE_STYLES] as const) {
      expect(sortableOrder(tiles, 'grid', style).map((t) => t.id)).toEqual(['s', 'w'])
    }
  })

  it('sorts for the table: by name, by host, and what is down first', () => {
    const monitored = (s: Service) => s.monitoring_enabled
    const names = (key: 'name' | 'host' | 'status', descending = false) =>
      sortServices(services, key, descending, monitored).map((s) => s.id)
    expect(names('name')).toEqual(['nas', 'tor', 'whois'])
    expect(names('name', true)).toEqual(['whois', 'tor', 'nas'])
    expect(names('host')).toEqual(['nas', 'tor', 'whois']) // alfa, tor, whois
    // Offline, then online, then what is not checked
    expect(names('status')).toEqual(['nas', 'whois', 'tor'])
    // The list it was given stays as it was
    expect(services.map((s) => s.id)).toEqual(['whois', 'tor', 'nas'])
  })
})

describe('tile styles: every style', () => {
  it.each(PERSONAL_TILE_STYLES)('%s: a link to each service, with its name', (style) => {
    draw(style)
    const links = screen
      .getAllByRole('link')
      .filter((link) => link.getAttribute('href') !== null && link.textContent !== 'Open')
    for (const s of services) {
      const own = links.filter((link) => link.getAttribute('href') === s.url)
      expect(own.length, `${style}: ${s.id}`).toBeGreaterThan(0)
      expect(own.some((link) => link.textContent?.includes(s.name))).toBe(true)
    }
    // The status in words, for who can't see the dot
    expect(screen.getAllByText('offline').length).toBeGreaterThan(0)
  })

  it.each(PERSONAL_TILE_STYLES)('%s: opens in a new tab when the user asks for it', (style) => {
    draw(style, { openInNewTab: true })
    const link = screen
      .getAllByRole('link')
      .find((l) => l.getAttribute('href') === services[0].url && l.textContent !== 'Open')!
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it.each(PERSONAL_TILE_STYLES)(
    '%s: in edit mode, a handle and a pencil per service and no links',
    (style) => {
      const onEditService = vi.fn()
      draw(style, { isEditMode: true, onEditService })
      expect(screen.queryAllByRole('link')).toHaveLength(0)
      for (const s of services) {
        expect(screen.getByLabelText(`Move ${s.name}`)).toBeInTheDocument()
      }
      fireEvent.click(screen.getByRole('button', { name: 'Edit tor' }))
      expect(onEditService).toHaveBeenCalledWith(services[1])
    }
  )
})

describe('tile styles: the width they are given', () => {
  // A group can be the whole page or a section of a free layout that takes a
  // third of it. The columns of a style follow the width of its own wrapper
  // (a container query), never the width of the screen.
  it.each(PERSONAL_TILE_STYLES)('%s: counts its columns by its own width', (style) => {
    const { container } = draw(style)
    const wrapper = container.firstElementChild!
    expect(wrapper.className).toBe('@container')
    const byScreen = /(^|\s)(sm|md|lg|xl|2xl):/
    for (const el of [wrapper, ...wrapper.querySelectorAll('*')]) {
      const classes = el.getAttribute('class') ?? ''
      expect(byScreen.test(classes), `${style}: "${classes}"`).toBe(false)
    }
  })

  it('has columns to add where the style is a grid of several', () => {
    for (const style of [
      'list',
      'icons',
      'compact',
      'monitor',
      'status',
      'detail',
      'actions',
    ] as const) {
      const { container, unmount } = draw(style)
      expect(container.querySelector('.grid')!.className, style).toMatch(/@\w+:grid-cols-\d/)
      unmount()
    }
  })
})

describe('tile styles: one tile on its own', () => {
  // For a section of a free layout that gives each tile a cell
  it.each([
    'list',
    'icons',
    'compact',
    'monitor',
    'banner',
    'pill',
    'status',
    'detail',
    'actions',
  ] as const)('%s: the tile of one service, as it is looked at', (style) => {
    render(<StyledTile tileStyle={style} service={services[0]} openInNewTab />)
    const link = screen
      .getAllByRole('link')
      .find((l) => l.getAttribute('href') === services[0].url && l.textContent !== 'Open')!
    expect(link).toHaveTextContent(services[0].name)
    expect(link).toHaveAttribute('target', '_blank')
    // No handle and no pencil of its own: the layout has its own over it
    expect(screen.queryByLabelText(`Move ${services[0].name}`)).toBeNull()
  })
})

describe('tile styles: compact', () => {
  it('gives a wide card two columns and its description, a narrow one neither', () => {
    draw('compact', { enableCardResizing: true })
    const wide = screen.getByRole('link', { name: /whois/ })
    const narrow = screen.getByRole('link', { name: /tor/ })
    expect(wide.parentElement).toHaveClass('col-span-2')
    expect(narrow.parentElement).toHaveClass('col-span-1')
    expect(wide).toHaveTextContent('DNS, WHOIS y certificados')
    expect(narrow).not.toHaveTextContent('Anonimato')
  })

  it('has every tile wide when card resizing is off', () => {
    draw('compact')
    expect(screen.getByRole('link', { name: /tor/ }).parentElement).toHaveClass('col-span-2')
  })

  it('changes the width from the tile in edit mode', () => {
    const onSizeChange = vi.fn()
    draw('compact', { isEditMode: true, enableCardResizing: true, onSizeChange })
    const wide = screen.getByRole('button', { name: 'Change the width of whois' })
    expect(wide).toHaveTextContent('2x')
    fireEvent.click(wide)
    expect(onSizeChange).toHaveBeenLastCalledWith('whois', '1x1')
    const narrow = screen.getByRole('button', { name: 'Change the width of tor' })
    expect(narrow).toHaveTextContent('1x')
    fireEvent.click(narrow)
    expect(onSizeChange).toHaveBeenLastCalledWith('tor', '2x1')
  })

  it('offers no width when card resizing is off', () => {
    draw('compact', { isEditMode: true, onSizeChange: vi.fn() })
    expect(screen.queryByRole('button', { name: /Change the width/ })).not.toBeInTheDocument()
  })
})

describe('tile styles: featured', () => {
  it('draws the first service large and the rest small', () => {
    draw('featured')
    expect(linkNames()).toHaveLength(3)
    const [first, second] = screen.getAllByRole('link')
    expect(within(first).getByTestId('icon')).toHaveAttribute('data-size', 'md')
    expect(first).toHaveTextContent('whois.home.arpa')
    expect(within(second).getByTestId('icon')).toHaveAttribute('data-size', 's')
  })
})

describe('tile styles: detail', () => {
  it('shows the description, the tags and the host', async () => {
    personal.tags = { whois: ['osint', 'seguridad'] }
    await act(() => loadPersonalData(true))
    draw('detail')
    const tile = screen.getByRole('link', { name: /whois/ })
    expect(tile).toHaveTextContent('DNS, WHOIS y certificados')
    expect(tile).toHaveTextContent('#osint')
    expect(tile).toHaveTextContent('#seguridad')
    expect(tile).toHaveTextContent('whois.home.arpa')
  })
})

describe('tile styles: table', () => {
  const rowNames = () =>
    screen
      .getAllByRole('row')
      .slice(1)
      .map((row) => within(row).getAllByRole('cell')[0].textContent)

  it('keeps the order of the dashboard until a column is clicked', async () => {
    personal.tags = { nas: ['infra'] }
    await act(() => loadPersonalData(true))
    draw('table')
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual([
      'Name',
      'Address',
      'Tags',
      'Status',
    ])
    expect(rowNames()).toEqual(['whois', 'tor', 'nas'])
    expect(within(screen.getAllByRole('row')[3]).getByText('#infra')).toBeInTheDocument()
    expect(within(screen.getAllByRole('row')[3]).getByText('alfa.home.arpa')).toBeInTheDocument()

    const name = screen.getByRole('button', { name: 'Name' })
    fireEvent.click(name)
    expect(rowNames()).toEqual(['nas', 'tor', 'whois'])
    expect(screen.getAllByRole('columnheader')[0]).toHaveAttribute('aria-sort', 'ascending')
    fireEvent.click(name)
    expect(rowNames()).toEqual(['whois', 'tor', 'nas'])
    expect(screen.getAllByRole('columnheader')[0]).toHaveAttribute('aria-sort', 'descending')
    // A third click goes back to the order of the dashboard
    fireEvent.click(name)
    expect(rowNames()).toEqual(['whois', 'tor', 'nas'])
    expect(screen.getAllByRole('columnheader')[0]).toHaveAttribute('aria-sort', 'none')

    fireEvent.click(screen.getByRole('button', { name: 'Status' }))
    expect(rowNames()).toEqual(['nas', 'whois', 'tor'])
  })

  it('does not sort in edit mode, where the rows are dragged into their order', () => {
    draw('table', { isEditMode: true })
    expect(screen.getByRole('button', { name: 'Name' })).toBeDisabled()
    expect(
      screen.getAllByLabelText(/^Move /).map((handle) => handle.getAttribute('aria-label'))
    ).toEqual(['Move whois', 'Move tor', 'Move nas'])
  })
})

describe('tile styles: monitor', () => {
  it('draws the last hours of a monitored service and its latency', async () => {
    vi.mocked(api.getServiceMetrics).mockImplementation(async (id: string) =>
      id === 'whois'
        ? {
            data: {
              service_id: id,
              uptime_percentage: 66.666,
              total_checks: 3,
              data_points: [
                { timestamp: 'a', check_count: 1, uptime_percentage: 100 },
                { timestamp: 'b', check_count: 2, uptime_percentage: 50 },
                { timestamp: 'c', check_count: 1, uptime_percentage: 0 },
                { timestamp: 'd', check_count: 0, uptime_percentage: 0 },
              ],
            } as never,
          }
        : { data: { service_id: id, total_checks: 0, data_points: [] } as never }
    )
    draw('monitor')
    const bars = await screen.findByRole('img', { name: 'Online 66.7% of the last 24 hours' })
    expect([...bars.children].map((bar) => bar.className.match(/bg-[\w/-]+/)?.[0])).toEqual([
      'bg-success',
      'bg-warning',
      'bg-error',
      'bg-gray-400/40',
    ])
    expect(screen.getByRole('link', { name: /whois/ })).toHaveTextContent('12ms')
    // Monitored, without checks yet
    expect(await screen.findByText('No checks yet')).toBeInTheDocument()
    // Not monitored: nothing is asked
    expect(screen.getByRole('link', { name: /tor/ })).toHaveTextContent('Not monitored')
    expect(api.getServiceMetrics).not.toHaveBeenCalledWith(
      'tor',
      expect.anything(),
      expect.anything()
    )
  })

  it('says so when the history can not be loaded', async () => {
    draw('monitor')
    await waitFor(() => expect(screen.getAllByText('No checks yet').length).toBe(2))
  })
})

describe('tile styles: with actions', () => {
  const tileOf = (name: string) =>
    screen.getAllByRole('link', { name: new RegExp(name) })[0].parentElement as HTMLElement

  it('copies the address', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    draw('actions')
    fireEvent.click(within(tileOf('whois')).getByRole('button', { name: 'Copy address' }))
    expect(writeText).toHaveBeenCalledWith('https://whois.home.arpa/')
    expect(
      await within(tileOf('whois')).findByRole('button', { name: 'Copied' })
    ).toBeInTheDocument()
  })

  it('checks a service now and pauses its checks for an hour', async () => {
    draw('actions')
    const tile = within(tileOf('whois'))
    fireEvent.click(tile.getByRole('button', { name: 'Check now' }))
    await waitFor(() =>
      expect(api.call).toHaveBeenCalledWith('/services/whois/check', { method: 'POST' })
    )
    await waitFor(() => expect(tile.getByRole('button', { name: 'Check now' })).toBeEnabled())

    fireEvent.click(tile.getByRole('button', { name: 'Pause 1 h' }))
    await waitFor(() =>
      expect(api.call).toHaveBeenCalledWith(
        '/services/whois/maintenance',
        expect.objectContaining({ method: 'PUT', body: JSON.stringify({ minutes: 60 }) })
      )
    )
  })

  it('offers to resume a service that is paused', async () => {
    personal.checks = [
      {
        service_id: 'whois',
        check_type: 'http',
        maintenance_until: new Date(Date.now() + 3_600_000).toISOString(),
      },
    ]
    await act(() => loadPersonalData(true))
    draw('actions')
    const resume = within(tileOf('whois')).getByRole('button', { name: 'Resume checks' })
    expect(resume).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(resume)
    await waitFor(() =>
      expect(api.call).toHaveBeenCalledWith(
        '/services/whois/maintenance',
        expect.objectContaining({ body: JSON.stringify({ minutes: 0 }) })
      )
    )
  })

  it('only opens and copies for a service that is not monitored', () => {
    draw('actions')
    const tile = within(tileOf('tor'))
    expect(tile.getByRole('link', { name: 'Open' })).toHaveAttribute('target', '_blank')
    expect(tile.getByRole('button', { name: 'Copy address' })).toBeInTheDocument()
    expect(tile.queryByRole('button', { name: 'Check now' })).not.toBeInTheDocument()
    expect(tile.queryByRole('button', { name: 'Pause 1 h' })).not.toBeInTheDocument()
  })

  it('only opens and copies on a board someone else shares', () => {
    act(() => setBoardReadOnly(true))
    draw('actions')
    expect(screen.queryByRole('button', { name: 'Check now' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Pause 1 h' })).not.toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: 'Copy address' })).toHaveLength(3)
  })

  it('says so when the server refuses', async () => {
    draw('actions')
    vi.mocked(api.call).mockResolvedValueOnce({ error: { message: 'no' } })
    fireEvent.click(within(tileOf('whois')).getByRole('button', { name: 'Check now' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('That did not work.')
  })
})

describe('ServicesGrid with a style of the fork', () => {
  const tiles = [
    {
      kind: 'widget',
      id: 'w1',
      widget: { id: 'w1', title: 'Reloj', card_size: '1x1', type: 'clock' },
    },
    { kind: 'service', id: 'whois', service: services[0] },
  ] as unknown as Tile[]
  const grid = (props: Partial<React.ComponentProps<typeof ServicesGrid>>) =>
    render(
      <ServicesGrid
        tiles={tiles}
        openInNewTab={false}
        enableCardResizing
        cardScale="medium"
        viewMode="grid"
        {...props}
      />
    )

  it('draws the services in the style and keeps the widgets as cards below', () => {
    grid({ tileStyle: 'list' })
    expect(screen.queryByTestId('card')).not.toBeInTheDocument()
    const link = screen.getByRole('link', { name: /whois/ })
    const widget = screen.getByTestId('widget')
    expect(link.compareDocumentPosition(widget) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('keeps cards as they were', () => {
    grid({ tileStyle: 'cards' })
    expect(screen.getByTestId('card')).toHaveTextContent('whois')
  })

  it("keeps the group's style in the list view of the whole dashboard", () => {
    grid({ tileStyle: 'pill', viewMode: 'list' })
    expect(screen.getByRole('link', { name: /whois/ })).toHaveClass('personal-pill')
    // Like with chips, widgets need the grid
    expect(screen.queryByTestId('widget')).not.toBeInTheDocument()
  })
})
