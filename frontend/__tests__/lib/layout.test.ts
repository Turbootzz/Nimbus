import { describe, expect, it } from 'vitest'
import {
  CELL_STYLES,
  MAX_ROWS,
  addNote,
  applyTemplate,
  compactSection,
  dropTile,
  isCellStyle,
  moveSection,
  newLayout,
  nextWidth,
  noteKey,
  nudgeTile,
  overlap,
  parseLayout,
  placed,
  reconcile,
  removeNote,
  resizeTile,
  sectionOf,
  setCollapsed,
  setCols,
  setNoteText,
  setRow,
  setSectionCells,
  setSectionMode,
  setSectionWidth,
  setWidgetSections,
  shareLabel,
  sizeOfCard,
  sizeVariant,
  styleCell,
  styleRow,
  togglePin,
  withTileIn,
  type TabContent,
  type TabLayout,
} from '@/lib/layout'

// A tab with its own tiles and two groups inside it
const content: TabContent = [
  {
    id: 'tab',
    tiles: [
      { key: 'service:a', w: 2, h: 1 },
      { key: 'service:b', w: 2, h: 1 },
      { key: 'service:c', w: 1, h: 1 },
    ],
  },
  { id: 'media', tiles: [{ key: 'service:plex', w: 2, h: 1 }] },
  { id: 'news', tiles: [{ key: 'widget:web', w: 2, h: 2 }] },
]

const at = (layout: TabLayout, key: string) => {
  const { x, y, w, h } = layout.tiles[key]
  return `${x},${y} ${w}x${h}`
}

// Nothing overlaps, nothing sticks out, every tile has a cell
function expectSound(layout: TabLayout, tab: TabContent = content) {
  expect(reconcile(layout, tab)).toEqual(layout)
  for (const section of placed(layout, tab)) {
    for (const tile of section.tiles) {
      expect(tile.x).toBeGreaterThanOrEqual(0)
      expect(tile.y).toBeGreaterThanOrEqual(0)
      expect(tile.w).toBeGreaterThanOrEqual(1)
      expect(tile.x + tile.w).toBeLessThanOrEqual(section.width)
      expect(tile.h).toBeLessThanOrEqual(MAX_ROWS)
      for (const other of section.tiles) {
        if (other !== tile) expect(overlap(tile, other), `${tile.key} / ${other.key}`).toBe(false)
      }
    }
  }
}

const free = (layout: TabLayout, section = 'tab') =>
  setSectionMode(layout, content, section, 'free')

describe('a new layout', () => {
  it('is the tab as it looks without one', () => {
    const layout = newLayout(content)
    expect(layout.cols).toBe(6)
    expect(layout.order).toEqual(['tab', 'media', 'news'])
    expect(layout.sections.tab).toEqual({ width: 6, mode: 'auto' })
    expect(at(layout, 'service:a')).toBe('0,0 2x1')
    expect(at(layout, 'service:b')).toBe('2,0 2x1')
    expect(at(layout, 'service:c')).toBe('4,0 1x1')
    expect(at(layout, 'widget:web')).toBe('0,0 2x2')
    expectSound(layout)
  })

  it('reads card sizes and picks the card design for a cell', () => {
    expect(sizeOfCard('1x1')).toEqual({ w: 1, h: 1 })
    expect(sizeOfCard('1x2')).toEqual({ w: 1, h: 2 })
    expect(sizeOfCard(undefined)).toEqual({ w: 2, h: 1 })
    expect(sizeVariant(1, 1, 6)).toBe('1x1')
    expect(sizeVariant(6, 1, 6)).toBe('2x1')
    expect(sizeVariant(1, 3, 6)).toBe('1x2')
    expect(sizeVariant(5, 8, 6)).toBe('2x2')
    // Two columns of twelve are one of six
    expect(sizeVariant(2, 1, 12)).toBe('1x1')
    expect(sizeVariant(4, 1, 12)).toBe('2x1')
  })
})

describe('reconcile', () => {
  it('drops what is gone and seats what is new', () => {
    const layout = free(newLayout(content))
    const later: TabContent = [
      { id: 'tab', tiles: [content[0].tiles[1], { key: 'service:new', w: 2, h: 2 }] },
      { id: 'games', tiles: [{ key: 'service:steam', w: 1, h: 1 }] },
    ]
    const next = reconcile(layout, later)
    expect(next.order).toEqual(['tab', 'games'])
    expect(Object.keys(next.tiles).sort()).toEqual(['service:b', 'service:new', 'service:steam'])
    // b stays where it was; the new one takes the first free place
    expect(at(next, 'service:b')).toBe('2,0 2x1')
    expect(at(next, 'service:new')).toBe('0,0 2x2')
    expect(next.sections.games).toEqual({ width: 6, mode: 'auto' })
    expectSound(next, later)
  })

  it('repairs a document with overlaps and cells outside the section', () => {
    const broken: TabLayout = {
      ...newLayout(content),
      sections: { tab: { width: 99, mode: 'free' }, media: { width: 1, mode: 'auto' } },
      tiles: {
        'service:a': { x: 0, y: 0, w: 4, h: 1, pin: true },
        'service:b': { x: 2, y: 0, w: 9, h: 40, pin: true },
        'service:c': { x: -3, y: 0, w: 1, h: 1 },
      },
    }
    const next = reconcile(broken, content)
    expect(next.sections.tab.width).toBe(6)
    expect(next.sections.media.width).toBe(2)
    expect(next.tiles['service:b'].h).toBe(MAX_ROWS)
    expectSound(next)
  })

  it('reads stored documents defensively', () => {
    expect(parseLayout(null)).toBeNull()
    expect(parseLayout([1])).toBeNull()
    expect(parseLayout({ v: 2 })).toBeNull()
    const parsed = parseLayout({
      v: 1,
      cols: 7,
      row: 'huge',
      order: ['tab', 5],
      sections: { tab: { width: '4', mode: 'free', collapsed: true }, media: null },
      tiles: { 'service:a': { x: 1.4, y: -2, w: 0, h: 99, pin: true }, 'service:b': 'no' },
      notes: [{ id: 'n1', section: 'tab', text: 'x'.repeat(900) }, { id: 'n1' }, { text: 'no id' }],
    })
    expect(parsed).toMatchObject({ cols: 6, row: 'normal', order: ['tab'] })
    expect(parsed?.sections.tab).toEqual({ width: 0, mode: 'free', collapsed: true })
    expect(parsed?.tiles['service:a']).toEqual({ x: 1, y: 0, w: 1, h: MAX_ROWS, pin: true })
    expect(parsed?.notes).toHaveLength(1)
    expect(parsed?.notes[0].text).toHaveLength(500)
    // What the page saves reads back as it was
    const layout = free(newLayout(content))
    expect(parseLayout(JSON.parse(JSON.stringify(layout)))).toEqual(layout)
  })
})

describe('free sections', () => {
  it('a dropped tile keeps its cell and pushes down what it lands on', () => {
    const layout = dropTile(free(newLayout(content)), content, 'service:c', 'tab', 0, 0)
    expect(at(layout, 'service:c')).toBe('0,0 1x1')
    expect(at(layout, 'service:a')).toBe('0,1 2x1')
    expect(at(layout, 'service:b')).toBe('2,0 2x1')
    expectSound(layout)
  })

  it('leaves gaps until the section is compacted', () => {
    let layout = dropTile(free(newLayout(content)), content, 'service:a', 'tab', 3, 5)
    expect(at(layout, 'service:a')).toBe('3,5 2x1')
    layout = compactSection(layout, content, 'tab')
    expect(at(layout, 'service:a')).toBe('3,1 2x1')
    expectSound(layout)
    // Nothing to do in an auto section
    const auto = newLayout(content)
    expect(compactSection(auto, content, 'tab')).toBe(auto)
  })

  it('a pinned tile moves for no one', () => {
    let layout = togglePin(free(newLayout(content)), content, 'service:a')
    expect(layout.tiles['service:a'].pin).toBe(true)
    layout = dropTile(layout, content, 'service:b', 'tab', 1, 0)
    expect(at(layout, 'service:a')).toBe('0,0 2x1')
    expect(at(layout, 'service:b')).toBe('1,1 2x1')
    layout = compactSection(dropTile(layout, content, 'service:a', 'tab', 0, 4), content, 'tab')
    expect(at(layout, 'service:a')).toBe('0,4 2x1')
    expect(togglePin(layout, content, 'service:a').tiles['service:a'].pin).toBeUndefined()
    expectSound(layout)
  })

  it('resizes up to the width of the section and twelve rows', () => {
    let layout = resizeTile(free(newLayout(content)), content, 'service:a', 5, 3)
    expect(at(layout, 'service:a')).toBe('0,0 5x3')
    expect(at(layout, 'service:b')).toBe('2,3 2x1')
    layout = resizeTile(layout, content, 'service:a', 40, 40)
    expect(at(layout, 'service:a')).toBe(`0,0 6x${MAX_ROWS}`)
    expect(resizeTile(layout, content, 'service:a', 6, MAX_ROWS)).toBe(layout)
    expectSound(layout)
  })

  it('moves a cell at a time with the keyboard', () => {
    const start = free(newLayout(content))
    const layout = nudgeTile(start, content, 'service:a', 0, 1)
    expect(at(layout, 'service:a')).toBe('0,1 2x1')
    expect(nudgeTile(start, content, 'service:a', -1, 0)).toBe(start)
    expect(nudgeTile(start, content, 'service:a', 0, -1)).toBe(start)
    expectSound(nudgeTile(layout, content, 'service:a', 1, 0))
  })
})

describe('auto sections', () => {
  it('packs again after every change', () => {
    let layout = resizeTile(newLayout(content), content, 'service:a', 5, 2)
    expect(at(layout, 'service:a')).toBe('0,0 5x2')
    // c fits beside it, b goes below
    expect(at(layout, 'service:c')).toBe('5,0 1x1')
    expect(at(layout, 'service:b')).toBe('0,2 2x1')
    layout = dropTile(layout, content, 'service:b', 'tab', 0, 0)
    expect(at(layout, 'service:b')).toBe('0,0 2x1')
    expect(at(layout, 'service:a')).toBe('0,1 5x2')
    expectSound(layout)
  })

  it('swaps neighbours with the keyboard', () => {
    const start = newLayout(content)
    const layout = nudgeTile(start, content, 'service:a', 1, 0)
    expect(at(layout, 'service:b')).toBe('0,0 2x1')
    expect(at(layout, 'service:a')).toBe('2,0 2x1')
    expect(nudgeTile(start, content, 'service:a', -1, 0)).toBe(start)
    expect(nudgeTile(start, content, 'service:c', 0, 1)).toBe(start)
  })

  it('keeps the places when it becomes free, and closes gaps when it becomes auto', () => {
    const auto = newLayout(content)
    const loose = free(auto)
    expect(loose.tiles).toEqual(auto.tiles)
    const gaps = dropTile(loose, content, 'service:a', 'tab', 0, 7)
    const again = setSectionMode(gaps, content, 'tab', 'auto')
    expect(again.tiles['service:a'].y).toBe(0)
    expect(setSectionMode(again, content, 'tab', 'auto')).toBe(again)
    expectSound(again)
  })
})

describe('sections', () => {
  it('a tile dropped on another section lands there', () => {
    const start = free(newLayout(content), 'media')
    const layout = dropTile(start, content, 'service:a', 'media', 3, 2)
    const after = withTileIn(content, 'service:a', 'media')
    expect(sectionOf(layout, after, 'service:a')).toBe('media')
    expect(at(layout, 'service:a')).toBe('3,2 2x1')
    // The auto section it left closed the gap
    expect(at(layout, 'service:b')).toBe('0,0 2x1')
    expectSound(layout, after)
    expect(dropTile(start, content, 'service:a', 'nowhere', 0, 0)).toBe(start)
    expect(dropTile(start, content, 'service:nobody', 'media', 0, 0)).toBe(start)
  })

  it('narrows and widens, keeping the tiles inside', () => {
    let layout = resizeTile(free(newLayout(content)), content, 'service:b', 4, 1)
    layout = togglePin(layout, content, 'service:b')
    layout = setSectionWidth(layout, content, 'tab', 3)
    expect(layout.sections.tab.width).toBe(3)
    expect(layout.tiles['service:b'].w).toBe(3)
    expectSound(layout)
    expect(setSectionWidth(layout, content, 'tab', 0).sections.tab.width).toBe(2)
    expect(setSectionWidth(layout, content, 'tab', 99).sections.tab.width).toBe(6)
    expect(setSectionWidth(layout, content, 'tab', 3)).toBe(layout)
    expect(setSectionWidth(layout, content, 'nowhere', 3)).toBe(layout)
  })

  it('steps through widths and names them', () => {
    expect([2, 3, 4, 5, 6].map((width) => nextWidth(width, 6))).toEqual([3, 4, 5, 6, 2])
    expect(nextWidth(12, 12)).toBe(3)
    expect(shareLabel(4, 6)).toBe('2/3')
    expect(shareLabel(5, 12)).toBe('5/12')
    expect(shareLabel(6, 6)).toBeNull()
  })

  it('reorders, collapses and follows templates', () => {
    let layout = moveSection(newLayout(content), content, 'news', 0)
    expect(layout.order).toEqual(['news', 'tab', 'media'])
    expect(moveSection(layout, content, 'news', -4)).toBe(layout)
    expect(moveSection(layout, content, 'tab', 99).order).toEqual(['news', 'media', 'tab'])
    layout = setCollapsed(layout, content, 'media', true)
    expect(layout.sections.media.collapsed).toBe(true)
    expect(setCollapsed(layout, content, 'media', true)).toBe(layout)
    expect(setCollapsed(layout, content, 'media', false).sections.media.collapsed).toBeUndefined()
    layout = applyTemplate(layout, content, 'main')
    expect(layout.order.map((id) => layout.sections[id].width)).toEqual([4, 2, 4])
    layout = applyTemplate(layout, content, 'thirds')
    expect(layout.order.map((id) => layout.sections[id].width)).toEqual([2, 2, 2])
    expectSound(layout)
  })

  it('changes the page grid keeping the shares', () => {
    let layout = applyTemplate(free(newLayout(content)), content, 'main')
    layout = setCols(layout, content, 12)
    expect(layout.cols).toBe(12)
    expect(layout.sections.news.width).toBe(8)
    expect(at(layout, 'service:a')).toBe('0,0 4x1')
    expect(at(layout, 'service:b')).toBe('4,0 4x1')
    expectSound(layout)
    expect(setCols(layout, content, 12)).toBe(layout)
    for (const cols of [8, 6, 12, 8] as const) {
      layout = setCols(layout, content, cols)
      expectSound(layout)
    }
    expect(setRow(layout, 'tall').row).toBe('tall')
    expect(setRow(layout, 'normal')).toBe(layout)
    // A new tile on a fine grid is as big as on the standard one
    const fine = reconcile(setCols(newLayout([]), [], 12), content)
    expect(at(fine, 'service:a')).toBe('0,0 4x1')
  })
})

describe('notes', () => {
  it('are tiles that live in the layout', () => {
    let layout = addNote(free(newLayout(content)), content, 'tab', 'n1')
    expect(sectionOf(layout, content, noteKey('n1'))).toBe('tab')
    expect(at(layout, noteKey('n1'))).toBe('0,1 2x1')
    expect(addNote(layout, content, 'tab', 'n1')).toBe(layout)
    expect(addNote(layout, content, 'nowhere', 'n2')).toBe(layout)
    layout = setNoteText(layout, 'n1', 'x'.repeat(900))
    expect(layout.notes[0].text).toHaveLength(500)
    expect(setNoteText(layout, 'n1', 'x'.repeat(500))).toBe(layout)
    expect(setNoteText(layout, 'gone', 'hello')).toBe(layout)

    layout = dropTile(layout, content, noteKey('n1'), 'media', 4, 0)
    expect(layout.notes[0].section).toBe('media')
    expect(placed(layout, content)[1].tiles.map((tile) => tile.key)).toContain(noteKey('n1'))
    expectSound(layout)

    // The section goes away: the note moves to the first one
    const without = content.filter((section) => section.id !== 'media')
    expect(reconcile(layout, without).notes[0].section).toBe('tab')

    layout = removeNote(layout, content, 'n1')
    expect(layout.notes).toEqual([])
    expect(layout.tiles[noteKey('n1')]).toBeUndefined()
    expect(removeNote(layout, content, 'n1')).toBe(layout)
    expectSound(layout)
  })

  it('stop at fifty', () => {
    let layout = newLayout(content)
    for (let i = 0; i < 60; i++) layout = addNote(layout, content, 'tab', `n${i}`)
    expect(layout.notes).toHaveLength(50)
    expectSound(layout)
  })
})

describe('widgets as sections', () => {
  // The same tab once its widget is a section of its own
  const solo: TabContent = [
    content[0],
    content[1],
    { id: 'news', tiles: [] },
    { id: 'widget:web', tiles: [{ key: 'widget:web', w: 2, h: 2 }], solo: true, width: 2 },
  ]

  it('is a switch of the layout that reads back', () => {
    const on = setWidgetSections(newLayout(content), true)
    expect(on.widgetSections).toBe(true)
    expect(setWidgetSections(on, true)).toBe(on)
    expect(parseLayout(JSON.parse(JSON.stringify(on)))).toEqual(on)
    const off = setWidgetSections(on, false)
    expect('widgetSections' in off).toBe(false)
    expect(reconcile(on, content).widgetSections).toBe(true)
  })

  it('gives the widget a section it fills', () => {
    let layout = reconcile(setWidgetSections(newLayout(content), true), solo)
    expect(layout.order).toEqual(['tab', 'media', 'news', 'widget:web'])
    // A third of the page to start with, and the tile as wide as the section
    expect(layout.sections['widget:web'].width).toBe(2)
    expect(at(layout, 'widget:web')).toBe('0,0 2x2')
    expect(placed(layout, solo)[3]).toMatchObject({ id: 'widget:web', solo: true, rows: 2 })
    expectSound(layout, solo)

    layout = setSectionWidth(layout, solo, 'widget:web', 5)
    expect(at(layout, 'widget:web')).toBe('0,0 5x2')
    // Only the height is the tile's own
    layout = resizeTile(layout, solo, 'widget:web', 1, 6)
    expect(at(layout, 'widget:web')).toBe('0,0 5x6')
    expect(nudgeTile(layout, solo, 'widget:web', 0, 1)).toBe(layout)
    layout = setCols(layout, solo, 12)
    expect(at(layout, 'widget:web')).toBe('0,0 10x6')
    layout = applyTemplate(layout, solo, 'thirds')
    expect(at(layout, 'widget:web')).toBe('0,0 4x6')
    layout = moveSection(layout, solo, 'widget:web', 0)
    expect(layout.order[0]).toBe('widget:web')
    expectSound(layout, solo)
  })

  it('takes nothing else in, and keeps the notes elsewhere', () => {
    let layout = reconcile(setWidgetSections(newLayout(content), true), solo)
    expect(dropTile(layout, solo, 'service:a', 'widget:web', 0, 0)).toBe(layout)
    expect(dropTile(layout, solo, 'widget:web', 'tab', 0, 0)).toBe(layout)
    expect(addNote(layout, solo, 'widget:web', 'n1')).toBe(layout)
    layout = moveSection(addNote(layout, solo, 'media', 'n1'), solo, 'widget:web', 0)
    // The section of the note goes away: not to the widget, though it is first
    const fewer = solo.filter((section) => section.id !== 'media')
    expect(reconcile(layout, fewer).notes[0].section).toBe('tab')
    expect(reconcile(layout, [solo[3]]).notes).toEqual([])
  })

  it('goes back to a tile of its group', () => {
    let layout = reconcile(setWidgetSections(newLayout(content), true), solo)
    layout = setSectionWidth(layout, solo, 'widget:web', 6)
    layout = reconcile(setWidgetSections(layout, false), content)
    expect(layout.order).toEqual(['tab', 'media', 'news'])
    expect(at(layout, 'widget:web')).toBe('0,0 6x2')
    expectSound(layout)
  })
})

describe('many random changes', () => {
  it('never leave an overlap', () => {
    let seed = 7
    const random = (n: number) => {
      seed = (seed * 1103515245 + 12345) % 2147483648
      return seed % n
    }
    let tab = content
    let layout = newLayout(tab)
    const sections = ['tab', 'media', 'news']
    for (let step = 0; step < 400; step++) {
      const keys = Object.keys(layout.tiles)
      const key = keys[random(keys.length)]
      const section = sections[random(3)]
      const before = layout
      switch (random(10)) {
        case 0:
          layout = dropTile(layout, tab, key, section, random(12), random(9))
          if (layout !== before && !key.startsWith('note:')) tab = withTileIn(tab, key, section)
          break
        case 1:
          layout = resizeTile(layout, tab, key, 1 + random(12), 1 + random(14))
          break
        case 2:
          layout = nudgeTile(layout, tab, key, random(3) - 1, random(3) - 1)
          break
        case 3:
          layout = togglePin(layout, tab, key)
          break
        case 4:
          layout = setSectionWidth(layout, tab, section, 1 + random(12))
          break
        case 5:
          layout = setSectionMode(layout, tab, section, random(2) ? 'free' : 'auto')
          break
        case 6:
          layout = compactSection(layout, tab, section)
          break
        case 7:
          layout = setCols(layout, tab, ([6, 8, 12] as const)[random(3)])
          break
        case 8:
          layout = random(2)
            ? addNote(layout, tab, section, `n${step}`)
            : moveSection(layout, tab, section, random(3))
          break
        default:
          layout = applyTemplate(
            layout,
            tab,
            (['main', 'halves', 'thirds', 'stack'] as const)[random(4)]
          )
      }
      expectSound(layout, tab)
    }
  })
})

describe('sections with a style of their own', () => {
  it('knows which styles have tiles that stand on their own', () => {
    expect(CELL_STYLES).toContain('chips')
    expect(CELL_STYLES).toContain('detail')
    expect(isCellStyle('detail')).toBe(true)
    for (const style of ['cards', 'table', 'dock', 'featured', undefined]) {
      expect(isCellStyle(style), String(style)).toBe(false)
    }
  })

  it('gives a tile of a style the same width whatever the columns of the page', () => {
    expect(styleCell('chips', 6)).toEqual({ w: 1, h: 1 })
    expect(styleCell('chips', 12)).toEqual({ w: 2, h: 1 })
    expect(styleCell('detail', 6)).toEqual({ w: 2, h: 1 })
    expect(styleCell('detail', 8)).toEqual({ w: 3, h: 1 })
    expect(styleCell('banner', 12)).toEqual({ w: 12, h: 1 })
    // Low rows for what is low, taller for what holds more
    expect(styleRow('chips')).toBeLessThan(styleRow('detail'))
    for (const style of CELL_STYLES) expect(styleRow(style)).toBeGreaterThan(20)
  })

  it('keeps the choice of cells through reading and reconciling', () => {
    const start = newLayout(content)
    const id = content[0].id
    const withCells = setSectionCells(start, content, id, true)
    expect(withCells.sections[id].cells).toBe(true)
    expect(withCells.sections[id].mode).toBe('auto')
    expect(setSectionCells(withCells, content, id, true)).toBe(withCells)
    expect(parseLayout(JSON.parse(JSON.stringify(withCells)))!.sections[id].cells).toBe(true)
    expect(reconcile(withCells, content).sections[id].cells).toBe(true)
    // Free, and back to the style: the flag goes, and nothing is left of it
    const free = setSectionCells(withCells, content, id, true, 'free')
    expect(free.sections[id]).toMatchObject({ cells: true, mode: 'free' })
    const back = setSectionCells(free, content, id, false)
    expect('cells' in back.sections[id]).toBe(false)
    expect(back.sections[id].mode).toBe('auto')
    expect(parseLayout(JSON.parse(JSON.stringify(back)))!.sections[id].cells).toBeUndefined()
    // Anything but true is not a choice
    const odd = JSON.parse(JSON.stringify(withCells))
    odd.sections[id].cells = 'yes'
    expect(parseLayout(odd)!.sections[id].cells).toBeUndefined()
    expect(setSectionCells(start, content, 'nope', true)).toBe(start)
  })
})
