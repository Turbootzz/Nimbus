import { act, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import DashboardView from '@/components/DashboardView'
import SubgroupSections from '@/components/personal/SubgroupSections'
import { resetBoards } from '@/hooks/useBoards'
import { setBoardOnScreen, setEditMode } from '@/lib/dashboard-store'
import { groupTabs } from '@/lib/personal'
import { api } from '@/lib/api'
import type { Group, Service, Tile } from '@/types'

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
    // The requests of lib/personal.ts
    call: vi.fn(),
  },
}))
vi.mock('@/hooks/useDashboardStream', () => ({
  useDashboardStream: () => ({ snapshots: {} }),
  snapshotKey: (kind: string, id: string) => `${kind}:${id}`,
}))
vi.mock('@/components/DiscoveredTray', () => ({ default: () => null }))
// A grid is the list of its tiles and the style it was given
vi.mock('@/components/ServicesGrid', () => ({
  default: ({ tiles, tileStyle }: { tiles: { id: string }[]; tileStyle?: string }) => (
    <ul data-testid="grid" data-style={tileStyle ?? ''}>
      {tiles.map((tile) => (
        <li key={tile.id}>{tile.id}</li>
      ))}
    </ul>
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
const service = (id: string, group_id?: string): Service =>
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
  group('seg', 'Seguridad', { is_default: true }),
  group('rail', 'Railway'),
  group('phish', 'Phishing y malware', { tile_style: 'chips' }),
  group('osint', 'OSINT'),
  group('vacio', 'Sin nada'),
]
const parents = { phish: 'seg', osint: 'seg', vacio: 'seg' }
const services = [
  service('whois', 'seg'),
  service('phishtank', 'phish'),
  service('shodan', 'osint'),
  service('urlscan', 'phish'),
  service('n8n', 'rail'),
  service('suelto'),
]

const tabNames = () =>
  screen.getAllByRole('tab').map((tab) => tab.querySelector('span')?.textContent)
// Every grid on the page, as "heading: tiles"
const blocks = () =>
  screen.getAllByTestId('grid').map((grid) => {
    const section = grid.closest('section')
    const heading = section ? within(section).getByRole('heading', { level: 3 }).textContent : ''
    const tiles = within(grid)
      .getAllByRole('listitem')
      .map((item) => item.textContent)
    return `${heading}: ${tiles.join(' ')}`
  })

beforeEach(() => {
  vi.clearAllMocks()
  resetBoards()
  Object.keys(store).forEach((key) => delete store[key])
  window.history.replaceState(null, '', '/')
  vi.mocked(api.getBoards).mockResolvedValue({ data: [] })
  vi.mocked(api.getServices).mockResolvedValue({ data: services })
  vi.mocked(api.getGroups).mockResolvedValue({ data: groups })
  vi.mocked(api.getWidgets).mockResolvedValue({ data: [] })
  vi.mocked(api.getWidgetTypes).mockResolvedValue({ data: [] })
  vi.mocked(api.getBoardIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrations).mockResolvedValue({ data: [] })
  vi.mocked(api.getIntegrationKinds).mockResolvedValue({ data: [] })
  vi.mocked(api.call).mockImplementation(async (endpoint: string) => ({
    data: (endpoint.startsWith('/groups/parents')
      ? parents
      : endpoint.startsWith('/services/tags')
        ? {}
        : []) as never,
  }))
})

afterEach(() => {
  act(() => {
    setEditMode(false)
    setBoardOnScreen(null)
  })
})

describe('groupTabs', () => {
  it('gives a tab to the groups that are not inside another', () => {
    const tree = groupTabs(groups, parents)
    expect(tree.tabs.map((g) => g.id)).toEqual(['seg', 'rail'])
    expect(tree.inside.seg.map((g) => g.id)).toEqual(['phish', 'osint', 'vacio'])
    expect(tree.inside.rail).toEqual([])
    expect(tree.tabOf).toEqual({
      seg: 'seg',
      rail: 'rail',
      phish: 'seg',
      osint: 'seg',
      vacio: 'seg',
    })
  })

  it('gives every group its own tab without parents', () => {
    const tree = groupTabs(groups, {})
    expect(tree.tabs).toEqual(groups)
    expect(Object.values(tree.inside).every((inside) => inside.length === 0)).toBe(true)
  })

  it('keeps a group whose parent is gone as a tab', () => {
    const tree = groupTabs(groups, { osint: 'borrado' })
    expect(tree.tabs.map((g) => g.id)).toContain('osint')
    expect(tree.tabOf.osint).toBe('osint')
  })
})

describe('SubgroupSections', () => {
  const tile = (id: string, group_id?: string): Tile =>
    ({ kind: 'service', id, service: service(id, group_id) }) as unknown as Tile

  it('shows the tiles of the group first, then each group inside it under its name', () => {
    render(
      <SubgroupSections
        group={groups[0]}
        subgroups={[groups[2], groups[3], groups[4]]}
        tiles={[tile('whois', 'seg'), tile('phishtank', 'phish'), tile('shodan', 'osint')]}
      >
        {(tiles, style) => (
          <ul data-testid="grid" data-style={style ?? ''}>
            {tiles.map((t) => (
              <li key={t.id}>{t.id}</li>
            ))}
          </ul>
        )}
      </SubgroupSections>
    )
    expect(blocks()).toEqual([': whois', 'Phishing y malware1: phishtank', 'OSINT1: shodan'])
    // Each block in the style of its own group
    expect(screen.getAllByTestId('grid').map((grid) => grid.dataset.style)).toEqual([
      'cards',
      'chips',
      'cards',
    ])
    // A group with nothing in it gets no heading
    expect(screen.queryByText('Sin nada')).not.toBeInTheDocument()
  })
})

describe('DashboardView: groups inside groups, in tabs', () => {
  it('shows one tab per top-level group, and the groups inside as headed blocks', async () => {
    render(<DashboardView />)
    await screen.findByRole('heading', { level: 3, name: /OSINT/ })

    expect(tabNames()).toEqual(['Seguridad', 'Railway'])
    expect(screen.getByRole('tab', { name: 'Seguridad' })).toHaveAttribute('aria-selected', 'true')
    // The default group also shows the tiles without a group, as before
    expect(blocks()).toEqual([
      ': whois suelto',
      'Phishing y malware2: phishtank urlscan',
      'OSINT1: shodan',
    ])
    // A new service goes to the group of the tab
    expect(screen.getByRole('link', { name: /Add Service/ })).toHaveAttribute(
      'href',
      '/services/new?group=seg&from=dashboard'
    )
  })

  it('shows a group without groups inside as before', async () => {
    render(<DashboardView />)
    await screen.findByRole('heading', { level: 3, name: /OSINT/ })
    fireEvent.click(screen.getByRole('tab', { name: 'Railway' }))
    expect(blocks()).toEqual([': n8n'])
    expect(screen.queryByRole('heading', { level: 3 })).not.toBeInTheDocument()
  })

  it('keeps one tab per group in edit mode', async () => {
    render(<DashboardView />)
    await screen.findByRole('heading', { level: 3, name: /OSINT/ })

    act(() => setEditMode(true))
    expect(tabNames()).toEqual(['Seguridad', 'Railway', 'Phishing y malware', 'OSINT', 'Sin nada'])
    expect(blocks()).toEqual([': whois suelto'])

    // Back from a tab that only exists in edit mode: its parent's tab
    fireEvent.click(screen.getByRole('tab', { name: 'OSINT' }))
    expect(blocks()).toEqual([': shodan'])
    act(() => setEditMode(false))
    expect(screen.getByRole('tab', { name: 'Seguridad' })).toHaveAttribute('aria-selected', 'true')
    expect(blocks()).toHaveLength(3)
  })
})
