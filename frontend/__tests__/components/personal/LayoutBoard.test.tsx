import { useState } from 'react'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import LayoutBoard from '@/components/personal/LayoutBoard'
import {
  addNote,
  dropTile,
  newLayout,
  setCollapsed,
  setNoteText,
  setSectionMode,
  setSectionWidth,
  setWidgetSections,
  type TabContent,
  type TabLayout,
} from '@/lib/layout'
import type { Group, Service, Tile, Widget } from '@/types'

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
const service = (id: string, group_id: string, card_size = '2x1'): Tile =>
  ({
    kind: 'service',
    id,
    position: 0,
    service: { id, name: id, url: `https://${id}.test`, card_size, group_id } as Service,
  }) as Tile
const widget = (id: string, group_id: string): Tile =>
  ({
    kind: 'widget',
    id,
    position: 0,
    widget: { id, title: id, type: 'embed', card_size: '2x2', group_id } as Widget,
  }) as Tile

const tab = group('ocio', 'Ocio')
const media = group('media', 'Multimedia')
const news = group('news', 'Noticias')
const links = group('links', 'Enlaces', { tile_style: 'chips' })
const empty = group('vacia', 'Vacía')
const subgroups = [media, news, links, empty]
const tiles = [
  service('calibre', 'ocio'),
  service('kavita', 'ocio'),
  service('plex', 'media'),
  service('stremio', 'media', '1x1'),
  widget('web', 'news'),
  service('reddit', 'links'),
]
// What LayoutBoard works out from the groups and tiles above
const content: TabContent = [
  {
    id: 'ocio',
    tiles: [
      { key: 'service:calibre', w: 2, h: 1 },
      { key: 'service:kavita', w: 2, h: 1 },
    ],
  },
  {
    id: 'media',
    tiles: [
      { key: 'service:plex', w: 2, h: 1 },
      { key: 'service:stremio', w: 1, h: 1 },
    ],
  },
  { id: 'news', tiles: [{ key: 'widget:web', w: 2, h: 2 }] },
  { id: 'links', tiles: [] },
  { id: 'vacia', tiles: [] },
]

interface HarnessProps {
  start?: TabLayout
  editing?: boolean
  canSave?: boolean
  onChange?: (layout: TabLayout) => void
  onMoveTile?: (tile: Tile, groupId: string) => void
  onEditTile?: (tile: Tile) => void
  onDeleteTile?: (tile: Tile) => void
  onEditSection?: (group: Group) => void
  onAddSection?: (name: string) => void
  onRemove?: () => void
}

// The board with the layout kept the way the dashboard keeps it
function Harness({
  start,
  onChange,
  onMoveTile = () => {},
  editing = false,
  canSave = true,
  ...rest
}: HarnessProps) {
  const [layout, setLayout] = useState(start ?? newLayout(content))
  return (
    <LayoutBoard
      group={tab}
      subgroups={subgroups}
      tiles={tiles}
      layout={layout}
      editing={editing}
      canSave={canSave}
      cardScale="medium"
      renderCard={(tile, size) => (
        <a href="#card" data-card={`${tile.id} ${size}`}>
          {tile.id}
        </a>
      )}
      renderGrid={(gridTiles, style) => (
        <ul data-testid="styled" data-style={style}>
          {gridTiles.map((tile) => (
            <li key={tile.id}>{tile.id}</li>
          ))}
        </ul>
      )}
      onChange={(next) => {
        setLayout(next)
        onChange?.(next)
      }}
      onMoveTile={onMoveTile}
      {...rest}
    />
  )
}

const tileOf = (key: string) => document.querySelector<HTMLElement>(`[data-layout-tile="${key}"]`)!
const cell = (key: string) => `${tileOf(key).style.gridColumn} | ${tileOf(key).style.gridRow}`
const section = (id: string) =>
  document.querySelector<HTMLElement>(`[data-layout-section="${id}"]`)!
const press = (key: string, name: string, shiftKey = false) =>
  fireEvent.keyDown(tileOf(key), { key: name, shiftKey })

describe('LayoutBoard, looked at', () => {
  it('gives each section its share of the page and each tile its cell', () => {
    let layout = setSectionWidth(newLayout(content), content, 'ocio', 4)
    layout = setSectionWidth(layout, content, 'news', 2)
    layout = setSectionMode(layout, content, 'media', 'free')
    layout = dropTile(layout, content, 'service:plex', 'media', 3, 2)
    render(<Harness start={layout} />)

    expect(section('ocio').style.gridColumn).toBe('span 4')
    expect(section('news').style.gridColumn).toBe('span 2')
    expect(cell('service:calibre')).toBe('1 / span 2 | 1 / span 1')
    expect(cell('service:kavita')).toBe('3 / span 2 | 1 / span 1')
    expect(cell('service:plex')).toBe('4 / span 2 | 3 / span 1')
    expect(cell('widget:web')).toBe('1 / span 2 | 1 / span 2')
    // The card design follows the cell
    expect(tileOf('service:stremio').querySelector('[data-card]')).toHaveAttribute(
      'data-card',
      'stremio 1x1'
    )
    expect(tileOf('widget:web').querySelector('[data-card]')).toHaveAttribute(
      'data-card',
      'web 2x2'
    )

    // The groups inside have a heading; the tab's own tiles and an empty group don't
    expect(screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent)).toEqual([
      'Multimedia2',
      'Noticias1',
      'Enlaces1',
    ])
    expect(section('vacia')).toBeNull()
    // Nothing to arrange with
    expect(screen.queryByRole('toolbar')).toBeNull()
    expect(tileOf('service:plex')).not.toHaveAttribute('tabindex')
    expect(tileOf('service:plex').querySelector('.layout-slot')).not.toHaveClass(
      'pointer-events-none'
    )
  })

  it('leaves a section that is not of cards its own arrangement', () => {
    render(<Harness />)
    const styled = within(section('links')).getByTestId('styled')
    expect(styled).toHaveAttribute('data-style', 'chips')
    expect(within(styled).getByText('reddit')).toBeInTheDocument()
    expect(section('links').querySelector('[data-layout-grid]')).toBeNull()
  })

  it('folds a section, and remembers it when the dashboard is the user’s', () => {
    const onChange = vi.fn()
    const { unmount } = render(<Harness onChange={onChange} />)
    fireEvent.click(screen.getByRole('button', { name: 'Fold Multimedia' }))
    expect(tileOf('service:plex')).toBeNull()
    expect(onChange.mock.calls[0][0].sections.media.collapsed).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Unfold Multimedia' }))
    expect(tileOf('service:plex')).not.toBeNull()
    unmount()

    // Someone looking at a shared dashboard folds for themselves
    const seen = vi.fn()
    render(
      <Harness
        start={setCollapsed(newLayout(content), content, 'media', true)}
        canSave={false}
        onChange={seen}
      />
    )
    expect(tileOf('service:plex')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Unfold Multimedia' }))
    expect(tileOf('service:plex')).not.toBeNull()
    expect(seen).not.toHaveBeenCalled()
  })

  it('shows the notes that say something', () => {
    let layout = addNote(newLayout(content), content, 'ocio', 'n1')
    layout = addNote(layout, content, 'ocio', 'n2')
    layout = setNoteText(layout, 'n1', 'Renovar el dominio')
    render(<Harness start={layout} />)
    expect(screen.getByText('Renovar el dominio')).toBeInTheDocument()
    expect(tileOf('note:n2')).toBeNull()
  })
})

describe('LayoutBoard, in edit mode', () => {
  it('moves and resizes a tile with the keyboard', () => {
    const onChange = vi.fn()
    render(
      <Harness
        start={setSectionMode(newLayout(content), content, 'ocio', 'free')}
        editing
        onChange={onChange}
      />
    )
    expect(tileOf('service:calibre')).toHaveAccessibleName('calibre, 2x1')
    // In edit mode the card takes no clicks
    expect(tileOf('service:calibre').querySelector('.layout-slot')).toHaveClass(
      'pointer-events-none'
    )

    press('service:calibre', 'ArrowDown')
    expect(cell('service:calibre')).toBe('1 / span 2 | 2 / span 1')
    press('service:calibre', 'ArrowRight', true)
    press('service:calibre', 'ArrowDown', true)
    expect(cell('service:calibre')).toBe('1 / span 3 | 2 / span 2')
    expect(tileOf('service:calibre')).toHaveAccessibleName('calibre, 3x2')
    press('service:calibre', 'f')
    expect(tileOf('service:calibre')).toHaveAccessibleName('calibre, 3x2, pinned')
    expect(onChange).toHaveBeenCalledTimes(4)
    // Nowhere to go: nothing is saved
    press('service:kavita', 'ArrowUp')
    press('service:calibre', 'x')
    expect(onChange).toHaveBeenCalledTimes(4)
  })

  it('swaps neighbours in an ordered section, where nothing is pinned', () => {
    render(<Harness editing />)
    press('service:calibre', 'ArrowRight')
    expect(cell('service:kavita')).toBe('1 / span 2 | 1 / span 1')
    expect(cell('service:calibre')).toBe('3 / span 2 | 1 / span 1')
    press('service:calibre', 'f')
    expect(tileOf('service:calibre')).toHaveAccessibleName('calibre, 2x1')
    expect(screen.queryByRole('button', { name: 'Pin calibre' })).toBeNull()
  })

  it('undoes and redoes, with the buttons and the keyboard', () => {
    render(<Harness editing />)
    const undo = screen.getByRole('button', { name: 'Undo' })
    const redo = screen.getByRole('button', { name: 'Redo' })
    expect(undo).toBeDisabled()
    press('service:calibre', 'ArrowRight')
    press('service:calibre', 'ArrowRight', true)
    expect(cell('service:calibre')).toBe('3 / span 3 | 1 / span 1')
    fireEvent.click(undo)
    expect(cell('service:calibre')).toBe('3 / span 2 | 1 / span 1')
    fireEvent.keyDown(window, { key: 'z', ctrlKey: true })
    expect(cell('service:calibre')).toBe('1 / span 2 | 1 / span 1')
    expect(undo).toBeDisabled()
    fireEvent.keyDown(window, { key: 'z', ctrlKey: true, shiftKey: true })
    fireEvent.click(redo)
    expect(cell('service:calibre')).toBe('3 / span 3 | 1 / span 1')
    expect(redo).toBeDisabled()
    // A new change forgets what was undone
    fireEvent.click(undo)
    press('service:calibre', 'ArrowDown', true)
    expect(redo).toBeDisabled()
  })

  it('changes a section: free or ordered, compacted, wider', () => {
    render(<Harness editing />)
    const media = within(section('media'))
    expect(media.queryByRole('button', { name: 'Compact' })).toBeNull()
    fireEvent.click(media.getByRole('button', { name: 'Ordered' }))
    expect(media.getByRole('button', { name: 'Free' })).toHaveAttribute('aria-pressed', 'true')
    press('service:plex', 'ArrowDown')
    press('service:plex', 'ArrowDown')
    expect(cell('service:plex')).toBe('1 / span 2 | 3 / span 1')
    fireEvent.click(media.getByRole('button', { name: 'Compact' }))
    expect(cell('service:plex')).toBe('1 / span 2 | 1 / span 1')
    fireEvent.click(media.getByRole('button', { name: 'Pin plex' }))
    expect(media.getByRole('button', { name: 'Unpin plex' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )

    const width = media.getByRole('button', { name: /^Width of Multimedia: 6 of 6 columns/ })
    expect(width).toHaveTextContent('Full')
    fireEvent.click(width)
    expect(section('media').style.gridColumn).toBe('span 2')
    expect(media.getByRole('button', { name: /^Width of Multimedia: 2 of 6/ })).toHaveTextContent(
      '1/3'
    )

    // A section that is not of cards has a width, and no way to place tiles
    const links = within(section('links'))
    expect(links.getByRole('button', { name: /^Width of Enlaces/ })).toBeInTheDocument()
    expect(links.queryByRole('button', { name: 'Ordered' })).toBeNull()
    // An empty section shows, to drop on
    expect(section('vacia').querySelector('[data-layout-grid]')).not.toBeNull()
  })

  it('moves a section with the keyboard', () => {
    const onChange = vi.fn()
    render(<Harness editing onChange={onChange} />)
    const order = () =>
      [...document.querySelectorAll('[data-layout-section]')].map((el) =>
        el.getAttribute('data-layout-section')
      )
    expect(order()).toEqual(['ocio', 'media', 'news', 'links', 'vacia'])
    fireEvent.keyDown(screen.getByRole('button', { name: 'Move the section Noticias' }), {
      key: 'ArrowLeft',
    })
    expect(order()).toEqual(['ocio', 'news', 'media', 'links', 'vacia'])
    fireEvent.keyDown(screen.getByRole('button', { name: 'Move the section Ocio' }), {
      key: 'ArrowLeft',
    })
    expect(onChange).toHaveBeenCalledTimes(1)
  })

  it('picks a size on the grid of cells, up to the width of the section', () => {
    let layout = setSectionWidth(newLayout(content), content, 'news', 3)
    layout = setSectionMode(layout, content, 'news', 'free')
    render(<Harness start={layout} editing />)
    fireEvent.click(screen.getByRole('button', { name: /^Size of web: 2x2/ }))
    const picker = screen.getByRole('dialog')
    expect(within(picker).getAllByRole('button')).toHaveLength(3 * 12)
    expect(within(picker).getByRole('button', { name: '2x2' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
    fireEvent.mouseEnter(within(picker).getByRole('button', { name: '3x8' }))
    expect(within(picker).getByText('Width × height: 3x8')).toBeInTheDocument()
    fireEvent.click(within(picker).getByRole('button', { name: '3x8' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(cell('widget:web')).toBe('1 / span 3 | 1 / span 8')
    expect(tileOf('widget:web').querySelector('[data-card]')).toHaveAttribute(
      'data-card',
      'web 2x2'
    )

    fireEvent.click(screen.getByRole('button', { name: /^Size of web: 3x8/ }))
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('follows the toolbar: template, row height, columns', () => {
    const onChange = vi.fn()
    render(<Harness editing onChange={onChange} />)
    const toolbar = within(screen.getByRole('toolbar'))
    fireEvent.change(toolbar.getByLabelText('Template'), { target: { value: 'main' } })
    expect(section('ocio').style.gridColumn).toBe('span 4')
    expect(section('media').style.gridColumn).toBe('span 2')
    fireEvent.change(toolbar.getByLabelText('Row height'), { target: { value: 'tall' } })
    expect(onChange.mock.calls[1][0].row).toBe('tall')
    expect(
      section('ocio').querySelector<HTMLElement>('[data-layout-grid]')!.style.gridTemplateRows
    ).toBe('repeat(1, 210px)')
    fireEvent.change(toolbar.getByLabelText('Columns'), { target: { value: '12' } })
    expect(section('ocio').style.gridColumn).toBe('span 8')
    expect(cell('service:calibre')).toBe('1 / span 4 | 1 / span 1')
    // A tile that is two columns of twelve wide gets the small card
    expect(tileOf('service:stremio').querySelector('[data-card]')).toHaveAttribute(
      'data-card',
      'stremio 1x1'
    )
  })

  it('writes, moves and deletes notes', () => {
    const onChange = vi.fn()
    render(<Harness editing onChange={onChange} />)
    fireEvent.click(screen.getByRole('button', { name: '+ Note' }))
    const text = screen.getByRole('textbox', { name: 'Note' })
    fireEvent.change(text, { target: { value: 'Comprar discos' } })
    expect(onChange).toHaveBeenCalledTimes(1)
    fireEvent.blur(text)
    const saved: TabLayout = onChange.mock.calls[1][0]
    expect(saved.notes).toEqual([
      { id: saved.notes[0].id, section: 'ocio', text: 'Comprar discos' },
    ])
    expect(screen.getByRole('textbox', { name: 'Note' })).toHaveValue('Comprar discos')
    fireEvent.click(screen.getByRole('button', { name: 'Delete Note' }))
    expect(screen.queryByRole('textbox', { name: 'Note' })).toBeNull()
    expect(onChange.mock.calls[2][0].notes).toEqual([])
  })

  it('edits and deletes tiles through the dashboard', () => {
    const onEditTile = vi.fn()
    const onDeleteTile = vi.fn()
    render(<Harness editing onEditTile={onEditTile} onDeleteTile={onDeleteTile} />)
    fireEvent.click(screen.getByRole('button', { name: 'Edit plex' }))
    expect(onEditTile.mock.calls[0][0].id).toBe('plex')
    // Services are deleted from their form; widgets here
    expect(screen.queryByRole('button', { name: 'Delete plex' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Delete web' }))
    expect(onDeleteTile.mock.calls[0][0].id).toBe('web')
  })

  it('adds a section and removes the layout, asking first', () => {
    const onAddSection = vi.fn()
    const onRemove = vi.fn()
    render(<Harness editing onAddSection={onAddSection} onRemove={onRemove} />)
    fireEvent.click(screen.getByRole('button', { name: '+ Section' }))
    const name = screen.getByRole('textbox', { name: 'Name of the section' })
    expect(screen.getByRole('button', { name: 'Add' })).toBeDisabled()
    fireEvent.change(name, { target: { value: '  Juegos ' } })
    fireEvent.submit(name.closest('form')!)
    expect(onAddSection).toHaveBeenCalledWith('Juegos')
    expect(screen.getByRole('button', { name: '+ Section' })).toBeInTheDocument()

    const remove = screen.getByRole('button', { name: 'Remove layout' })
    fireEvent.click(remove)
    expect(onRemove).not.toHaveBeenCalled()
    fireEvent.blur(screen.getByRole('button', { name: 'Remove it? Click again' }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove layout' }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove it? Click again' }))
    expect(onRemove).toHaveBeenCalledTimes(1)
  })
})

describe('LayoutBoard, widgets as sections', () => {
  const withWidgets = () => setWidgetSections(newLayout(content), true)

  it('gives every widget of the tab a section of its own', () => {
    render(<Harness start={withWidgets()} />)
    // Out of the section of its group, which is left with nothing to show
    expect(section('news')).toBeNull()
    const own = section('widget:web')
    expect(own.style.gridColumn).toBe('span 2')
    expect(within(own).getByRole('heading', { level: 3 })).toHaveTextContent('web')
    expect(cell('widget:web')).toBe('1 / span 2 | 1 / span 2')
    expect(tileOf('service:plex').closest('[data-layout-section]')).toBe(section('media'))
  })

  it('is switched on and off from the toolbar', () => {
    const onChange = vi.fn()
    render(<Harness editing onChange={onChange} />)
    expect(section('widget:web')).toBeNull()
    const toggle = screen.getByRole('checkbox', { name: 'Widgets as sections' })
    fireEvent.click(toggle)
    expect(onChange.mock.calls[0][0].widgetSections).toBe(true)
    expect(section('widget:web')).not.toBeNull()
    expect(tileOf('widget:web').closest('[data-layout-section]')).toBe(section('widget:web'))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Widgets as sections' }))
    expect(section('widget:web')).toBeNull()
    expect(tileOf('widget:web').closest('[data-layout-section]')).toBe(section('news'))
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(section('widget:web')).not.toBeNull()
  })

  it('moves and sizes the section, not the tile inside it', () => {
    render(<Harness start={withWidgets()} editing onEditTile={() => {}} onDeleteTile={() => {}} />)
    const own = within(section('widget:web'))
    // The section has its handle and its width; no free or ordered, no count
    expect(own.getByRole('button', { name: 'Move the section web' })).toBeInTheDocument()
    expect(own.queryByRole('button', { name: 'Ordered' })).toBeNull()
    fireEvent.click(own.getByRole('button', { name: /^Width of web: 2 of 6/ }))
    expect(section('widget:web').style.gridColumn).toBe('span 3')
    expect(cell('widget:web')).toBe('1 / span 3 | 1 / span 2')
    // The tile keeps the pencil and the bin, without handle, lock or size
    expect(own.getByRole('button', { name: 'Edit web' })).toBeInTheDocument()
    expect(own.getByRole('button', { name: 'Delete web' })).toBeInTheDocument()
    expect(own.queryByRole('button', { name: 'Move web' })).toBeNull()
    expect(own.queryByRole('button', { name: /^Size of web/ })).toBeNull()
    // Only its height changes with the keyboard
    press('widget:web', 'ArrowDown', true)
    expect(cell('widget:web')).toBe('1 / span 3 | 1 / span 3')
    press('widget:web', 'ArrowRight', true)
    press('widget:web', 'ArrowDown')
    expect(cell('widget:web')).toBe('1 / span 3 | 1 / span 3')
    // Notes go to a section of a group
    fireEvent.keyDown(own.getByRole('button', { name: 'Move the section web' }), {
      key: 'ArrowLeft',
    })
    fireEvent.click(screen.getByRole('button', { name: '+ Note' }))
    expect(screen.getByRole('textbox', { name: 'Note' }).closest('[data-layout-section]')).toBe(
      section('ocio')
    )
  })
})

describe('LayoutBoard, the heading of a section', () => {
  it('opens the form of its group', () => {
    const onEditSection = vi.fn()
    render(<Harness editing onEditSection={onEditSection} />)
    fireEvent.click(screen.getByRole('button', { name: 'Edit the section Multimedia' }))
    expect(onEditSection).toHaveBeenCalledWith(media)
    fireEvent.click(screen.getByRole('button', { name: 'Edit the section Ocio' }))
    expect(onEditSection).toHaveBeenLastCalledWith(tab)
  })
})
