import type { CardSize } from '@/types'

// Personal fork (docs/PERSONAL.md): the free layout of a tab. The page of a
// tab is a grid of `cols` columns. Its sections (the group of the tab and the
// groups inside it) each take some of those columns and sit side by side;
// inside a section every tile has a cell of that section's own grid.
//
// The layout is a document the server stores as it is (table group_layouts).
// Which tile is in which section is not in it: that is the group of the
// service or widget, as everywhere else. Notes are the exception: they exist
// only here.
//
// Everything in this file is a pure function of a layout and of what is on
// the tab (TabContent); LayoutBoard draws the result.

// A tile is at most this many rows tall
export const MAX_ROWS = 12
// A section is at least this many columns wide
export const MIN_SECTION = 2
export const MAX_NOTES = 50
export const MAX_NOTE_TEXT = 500

export const LAYOUT_COLS = [6, 8, 12] as const
export type LayoutCols = (typeof LAYOUT_COLS)[number]
export const ROW_HEIGHTS = ['compact', 'normal', 'tall'] as const
export type RowHeight = (typeof ROW_HEIGHTS)[number]
// auto: the tiles pack themselves in reading order, without gaps.
// free: a tile stays in the cell it was dropped on.
export type SectionMode = 'auto' | 'free'

export interface Cell {
  x: number
  y: number
  w: number
  h: number
  // Free sections: other tiles go around it instead of pushing it
  pin?: boolean
}

export interface SectionLayout {
  // Columns of the page it takes
  width: number
  mode: SectionMode
  collapsed?: boolean
  // A section whose tiles are drawn in a style of its own (chips, detail…)
  // arranges them itself, as that style does on the standard grid. With
  // this, each tile has a cell instead, like the cards of any other section.
  cells?: boolean
}

export interface LayoutNote {
  id: string
  // The section it is in
  section: string
  text: string
}

export interface TabLayout {
  v: 1
  cols: LayoutCols
  row: RowHeight
  // Section IDs, in the order they flow on the page
  order: string[]
  sections: Record<string, SectionLayout>
  // By tile key (lib/tiles tileKey, or noteKey)
  tiles: Record<string, Cell>
  notes: LayoutNote[]
  // Every widget of the tab is a section of its own, instead of a tile of
  // the section of its group
  widgetSections?: boolean
}

// A tile of the tab and the size it has without a layout, in columns of the
// standard six-column grid
export interface ContentTile {
  key: string
  w: number
  h: number
}

// A section of the tab and its tiles in dashboard order. A solo section is
// one tile shown as a section (a widget, with widgetSections): the tile is
// as wide as the section, nothing else can be in it, and `width` is how wide
// it starts, in columns of the six-column grid.
export interface ContentSection {
  id: string
  tiles: ContentTile[]
  solo?: boolean
  width?: number
}

// What is on the tab: its sections, the tab's own group first
export type TabContent = ContentSection[]

export interface PlacedTile extends Cell {
  key: string
}

export interface PlacedSection extends SectionLayout {
  id: string
  solo?: boolean
  // In reading order
  tiles: PlacedTile[]
  // Rows the tiles take
  rows: number
}

// Widths a click on a section's width button steps through, and the page
// templates, as shares of the page
export const WIDTH_STOPS = [1 / 4, 1 / 3, 1 / 2, 2 / 3, 3 / 4, 1]
export const TEMPLATES = {
  main: [2 / 3, 1 / 3],
  halves: [1 / 2, 1 / 2],
  thirds: [1 / 3, 1 / 3, 1 / 3],
  stack: [1],
} as const
export type TemplateName = keyof typeof TEMPLATES

const NOTE_PREFIX = 'note:'
export const noteKey = (id: string) => NOTE_PREFIX + id
export const isNoteKey = (key: string) => key.startsWith(NOTE_PREFIX)
// A note is this size until someone changes it, in six-column units
const NOTE_SIZE = { w: 2, h: 1 }

const clamp = (n: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, n))
const whole = (value: unknown, fallback: number) =>
  typeof value === 'number' && Number.isFinite(value) ? Math.round(value) : fallback
const byPos = (a: Cell, b: Cell) => a.y - b.y || a.x - b.x

export function overlap(a: Cell, b: Cell): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
}

// Columns a share of the page comes to
export function part(share: number, cols: number): number {
  return clamp(Math.round(share * cols), Math.min(MIN_SECTION, cols), cols)
}

// "2/3" for 4 of 6 columns; null for the whole page
export function shareLabel(width: number, cols: number): string | null {
  if (width >= cols) return null
  let a = width
  let b = cols
  while (b) [a, b] = [b, a % b]
  return `${width / a}/${cols / a}`
}

// The next wider stop, and the narrowest after the widest
export function nextWidth(width: number, cols: number): number {
  const stops = WIDTH_STOPS.map((share) => part(share, cols))
  return stops.find((stop) => stop > width) ?? stops[0]
}

// The size of a tile without a layout, from its card size
export function sizeOfCard(size: CardSize | undefined): { w: number; h: number } {
  switch (size) {
    case '1x1':
      return { w: 1, h: 1 }
    case '1x2':
      return { w: 1, h: 2 }
    case '2x2':
      return { w: 2, h: 2 }
    default:
      return { w: 2, h: 1 }
  }
}

// Which of the card designs suits a cell: they exist for one or two columns
// of the six-column grid, one or two rows tall
export function sizeVariant(w: number, h: number, cols: number): CardSize {
  const wide = (w * 6) / cols >= 1.5
  if (h >= 2) return wide ? '2x2' : '1x2'
  return wide ? '2x1' : '1x1'
}

// Keeps a cell inside a section `width` columns wide
function fit(cell: Cell, width: number) {
  cell.w = clamp(cell.w, 1, width)
  cell.h = clamp(cell.h, 1, MAX_ROWS)
  cell.x = clamp(cell.x, 0, width - cell.w)
  cell.y = Math.max(0, cell.y)
}

// Free sections: nothing overlaps. The moved tile keeps its cell and what it
// lands on moves down; a pinned tile moves for no one, the moved one included.
function settle(cells: Cell[], moved?: Cell, ignorePins = false) {
  const fixed = ignorePins ? [] : cells.filter((cell) => cell.pin && cell !== moved)
  if (moved) {
    while (fixed.some((cell) => overlap(cell, moved))) moved.y++
    fixed.push(moved)
  }
  cells
    .filter((cell) => !fixed.includes(cell))
    .sort(byPos)
    .forEach((cell) => {
      while (fixed.some((other) => overlap(other, cell))) cell.y++
      fixed.push(cell)
    })
}

// Puts a cell on the first free place, reading row by row
function seat(cell: Cell, done: Cell[], width: number) {
  cell.w = clamp(cell.w, 1, width)
  cell.x = 0
  cell.y = 0
  while (cell.x + cell.w > width || done.some((other) => overlap(other, cell))) {
    cell.x++
    if (cell.x + cell.w > width) {
      cell.x = 0
      cell.y++
    }
  }
}

// Auto sections: every cell on the first free place, in the order given
function pack(cells: Cell[], width: number) {
  const done: Cell[] = []
  cells.forEach((cell) => {
    seat(cell, done, width)
    done.push(cell)
  })
}

// Tiles go up until they touch another one; pinned ones stay
function gravity(cells: Cell[]) {
  const done = cells.filter((cell) => cell.pin)
  cells
    .filter((cell) => !cell.pin)
    .sort(byPos)
    .forEach((cell) => {
      while (done.some((other) => overlap(other, cell))) cell.y++
      while (cell.y > 0 && !done.some((other) => overlap(other, { ...cell, y: cell.y - 1 }))) {
        cell.y--
      }
      done.push(cell)
    })
}

// A solo section: its tile is the section
function fill(cells: Cell[], width: number) {
  cells.forEach((cell) => {
    cell.x = 0
    cell.y = 0
    cell.w = width
  })
}

// Reads a stored document. Anything that is not a layout of this version is
// null, and the tab shows the standard grid.
export function parseLayout(raw: unknown): TabLayout | null {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return null
  const doc = raw as Record<string, unknown>
  if (doc.v !== 1) return null
  const record = (value: unknown): Record<string, unknown> =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? (value as Record<string, unknown>)
      : {}

  const sections: Record<string, SectionLayout> = {}
  for (const [id, value] of Object.entries(record(doc.sections))) {
    const section = record(value)
    sections[id] = {
      width: whole(section.width, 0),
      mode: section.mode === 'free' ? 'free' : 'auto',
      ...(section.collapsed === true && { collapsed: true }),
      ...(section.cells === true && { cells: true }),
    }
  }
  const tiles: Record<string, Cell> = {}
  for (const [key, value] of Object.entries(record(doc.tiles))) {
    const cell = record(value)
    tiles[key] = {
      x: Math.max(0, whole(cell.x, 0)),
      y: Math.max(0, whole(cell.y, 0)),
      w: Math.max(1, whole(cell.w, 1)),
      h: clamp(whole(cell.h, 1), 1, MAX_ROWS),
      ...(cell.pin === true && { pin: true }),
    }
  }
  const notes: LayoutNote[] = []
  for (const value of Array.isArray(doc.notes) ? doc.notes : []) {
    const note = record(value)
    if (typeof note.id !== 'string' || !note.id || notes.some((n) => n.id === note.id)) continue
    notes.push({
      id: note.id,
      section: typeof note.section === 'string' ? note.section : '',
      text: typeof note.text === 'string' ? note.text.slice(0, MAX_NOTE_TEXT) : '',
    })
  }
  return {
    v: 1,
    cols: LAYOUT_COLS.includes(doc.cols as LayoutCols) ? (doc.cols as LayoutCols) : 6,
    row: ROW_HEIGHTS.includes(doc.row as RowHeight) ? (doc.row as RowHeight) : 'normal',
    order: Array.isArray(doc.order)
      ? doc.order.filter((id): id is string => typeof id === 'string')
      : [],
    sections,
    tiles,
    notes: notes.slice(0, MAX_NOTES),
    ...(doc.widgetSections === true && { widgetSections: true }),
  }
}

// The layout a tab starts with: what it looks like without one. Every section
// the whole width, the tiles packed in dashboard order at their card size.
export function newLayout(content: TabContent): TabLayout {
  return reconcile(
    { v: 1, cols: 6, row: 'normal', order: [], sections: {}, tiles: {}, notes: [] },
    content
  )
}

// The keys of what is in a section: its tiles, then its notes
function members(layout: TabLayout, content: TabContent, sectionId: string): ContentTile[] {
  return [
    ...(content.find((section) => section.id === sectionId)?.tiles ?? []),
    ...layout.notes
      .filter((note) => note.section === sectionId)
      .map((note) => ({ key: noteKey(note.id), ...NOTE_SIZE })),
  ]
}

// The section a tile or note is in
export function sectionOf(layout: TabLayout, content: TabContent, key: string): string | undefined {
  if (isNoteKey(key)) return layout.notes.find((note) => noteKey(note.id) === key)?.section
  return content.find((section) => section.tiles.some((tile) => tile.key === key))?.id
}

// Makes a layout agree with what is on the tab now. Sections and tiles that
// are gone lose their entry; new ones get a place after the others; nothing
// overlaps or sticks out. The result has a cell for every tile, shares
// nothing with the layout given, and reconciling it again changes nothing.
export function reconcile(layout: TabLayout, content: TabContent): TabLayout {
  const cols = layout.cols
  const ids = content.map((section) => section.id)
  const order = [...new Set(layout.order.filter((id) => ids.includes(id)))]
  order.push(...ids.filter((id) => !order.includes(id)))
  // A note of a section that is gone moves to the first one that takes notes
  const homes = order.filter((id) => !content.find((section) => section.id === id)?.solo)
  const notes = homes.length
    ? layout.notes.map((note) => ({
        ...note,
        section: homes.includes(note.section) ? note.section : homes[0],
      }))
    : []
  const next: TabLayout = { v: 1, cols, row: layout.row, order, sections: {}, tiles: {}, notes }
  if (layout.widgetSections) next.widgetSections = true

  for (const { id, solo, width: hint } of content) {
    const saved = layout.sections[id]
    const start = hint ? Math.round((hint * cols) / 6) : cols
    const width = clamp(whole(saved?.width, 0) || start, Math.min(MIN_SECTION, cols), cols)
    const mode: SectionMode = saved?.mode === 'free' ? 'free' : 'auto'
    next.sections[id] = {
      width,
      mode,
      ...(saved?.collapsed && { collapsed: true }),
      ...(saved?.cells && { cells: true }),
    }

    const known: Cell[] = []
    const fresh: Cell[] = []
    for (const member of members(next, content, id)) {
      const stored = layout.tiles[member.key]
      const cell: Cell = stored
        ? { ...stored }
        : { x: 0, y: 0, w: Math.max(1, Math.round((member.w * cols) / 6)), h: member.h }
      fit(cell, width)
      if (stored) known.push(cell)
      else fresh.push(cell)
      next.tiles[member.key] = cell
    }
    if (solo) {
      fill([...known, ...fresh], width)
      continue
    }
    if (mode === 'free') {
      settle(known)
      // Two pinned tiles on the same cells (one came from another section):
      // the pins can't both hold
      if (known.some((a) => known.some((b) => a !== b && overlap(a, b)))) {
        settle(known, undefined, true)
      }
      fresh.forEach((cell) => {
        seat(cell, known, width)
        known.push(cell)
      })
    } else {
      pack([...known.sort(byPos), ...fresh], width)
    }
  }
  return next
}

// The sections of a reconciled layout in page order, with their tiles
export function placed(layout: TabLayout, content: TabContent): PlacedSection[] {
  return layout.order.flatMap((id) => {
    const section = layout.sections[id]
    if (!section) return []
    const tiles = members(layout, content, id)
      .flatMap(({ key }) => (layout.tiles[key] ? [{ key, ...layout.tiles[key] }] : []))
      .sort(byPos)
    return [
      {
        id,
        ...section,
        ...(content.find((s) => s.id === id)?.solo && { solo: true }),
        tiles,
        rows: tiles.reduce((rows, tile) => Math.max(rows, tile.y + tile.h), 0),
      },
    ]
  })
}

// Puts a section in order again after a change. In a free section the moved
// tile keeps its cell; in an auto section it takes its place in reading order.
function rearrange(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  moved?: Cell,
  ignorePins = false
) {
  const section = layout.sections[sectionId]
  if (!section) return
  const cells = members(layout, content, sectionId).flatMap(({ key }) =>
    layout.tiles[key] ? [layout.tiles[key]] : []
  )
  cells.forEach((cell) => fit(cell, section.width))
  if (content.find((s) => s.id === sectionId)?.solo) {
    fill(cells, section.width)
    return
  }
  if (section.mode === 'free') {
    settle(cells, moved, ignorePins)
    return
  }
  pack(
    cells.sort((a, b) => byPos(a, b) || (a === moved ? -1 : b === moved ? 1 : 0)),
    section.width
  )
}

// What is on the tab once a tile is in another section. A drop across
// sections is worked out with it, before the dashboard has moved the tile.
export function withTileIn(content: TabContent, key: string, sectionId: string): TabContent {
  const tile = content.flatMap((section) => section.tiles).find((t) => t.key === key)
  if (!tile || !content.some((section) => section.id === sectionId)) return content
  return content.map((section) => {
    const tiles = section.tiles.filter((t) => t.key !== key)
    return { ...section, tiles: section.id === sectionId ? [...tiles, tile] : tiles }
  })
}

// Every change below takes the layout and what is on the tab, and gives the
// layout after it. A change that changes nothing gives the same layout back.

// Drops a tile on a cell of a section, its own or another one
export function dropTile(
  layout: TabLayout,
  content: TabContent,
  key: string,
  sectionId: string,
  x: number,
  y: number
): TabLayout {
  const from = sectionOf(layout, content, key)
  const solo = (id: string) => !!content.find((section) => section.id === id)?.solo
  if (!from || !content.some((section) => section.id === sectionId)) return layout
  // Nothing lands on a solo section, and its tile does not leave it
  if (solo(sectionId) || solo(from)) return layout
  const next = reconcile(layout, content)
  let inside = content
  if (from !== sectionId) {
    if (isNoteKey(key)) {
      next.notes = next.notes.map((note) =>
        noteKey(note.id) === key ? { ...note, section: sectionId } : note
      )
    } else {
      inside = withTileIn(content, key, sectionId)
    }
  }
  const cell = next.tiles[key]
  const width = next.sections[sectionId].width
  cell.w = Math.min(cell.w, width)
  cell.x = clamp(Math.round(x), 0, width - cell.w)
  cell.y = Math.max(0, Math.round(y))
  rearrange(next, inside, sectionId, cell)
  if (from !== sectionId) rearrange(next, inside, from)
  return next
}

export function resizeTile(
  layout: TabLayout,
  content: TabContent,
  key: string,
  w: number,
  h: number
): TabLayout {
  const sectionId = sectionOf(layout, content, key)
  if (!sectionId) return layout
  const next = reconcile(layout, content)
  const cell = next.tiles[key]
  // The tile of a solo section is as wide as the section: only its height changes
  const width = content.find((section) => section.id === sectionId)?.solo
    ? cell.w
    : clamp(Math.round(w), 1, next.sections[sectionId].width)
  const height = clamp(Math.round(h), 1, MAX_ROWS)
  if (width === cell.w && height === cell.h) return layout
  cell.w = width
  cell.h = height
  rearrange(next, content, sectionId, cell)
  return next
}

// One step with the keyboard. In a free section the tile moves a cell; in an
// auto section it swaps places with the tile before or after it.
export function nudgeTile(
  layout: TabLayout,
  content: TabContent,
  key: string,
  dx: number,
  dy: number
): TabLayout {
  const sectionId = sectionOf(layout, content, key)
  if (!sectionId) return layout
  const next = reconcile(layout, content)
  const section = next.sections[sectionId]
  const cell = next.tiles[key]
  if (content.find((s) => s.id === sectionId)?.solo) return layout
  if (section.mode === 'free') {
    const x = clamp(cell.x + dx, 0, section.width - cell.w)
    const y = Math.max(0, cell.y + dy)
    if (x === cell.x && y === cell.y) return layout
    cell.x = x
    cell.y = y
    rearrange(next, content, sectionId, cell)
    return next
  }
  const cells = members(next, content, sectionId)
    .map((member) => next.tiles[member.key])
    .sort(byPos)
  const at = cells.indexOf(cell)
  const to = at + (dx || dy)
  if (to < 0 || to >= cells.length) return layout
  cells.splice(at, 1)
  cells.splice(to, 0, cell)
  pack(cells, section.width)
  return next
}

export function togglePin(layout: TabLayout, content: TabContent, key: string): TabLayout {
  if (!sectionOf(layout, content, key)) return layout
  const next = reconcile(layout, content)
  const cell = next.tiles[key]
  if (cell.pin) delete cell.pin
  else cell.pin = true
  return next
}

export function setSectionWidth(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  width: number
): TabLayout {
  const next = reconcile(layout, content)
  const section = next.sections[sectionId]
  if (!section) return layout
  const columns = clamp(Math.round(width), Math.min(MIN_SECTION, next.cols), next.cols)
  if (columns === section.width) return layout
  section.width = columns
  // A narrower section can't keep every pinned tile where it was
  rearrange(next, content, sectionId, undefined, true)
  return next
}

export function setSectionMode(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  mode: SectionMode
): TabLayout {
  const next = reconcile(layout, content)
  const section = next.sections[sectionId]
  if (!section || section.mode === mode) return layout
  section.mode = mode
  rearrange(next, content, sectionId)
  return next
}

// The styles whose tiles stand each on its own, so that each can have a cell.
// A table, a dock and the featured style are one piece made of all of them.
export const CELL_STYLES = [
  'chips',
  'list',
  'icons',
  'compact',
  'monitor',
  'banner',
  'pill',
  'status',
  'detail',
  'actions',
] as const
export type CellStyle = (typeof CELL_STYLES)[number]

export function isCellStyle(style: string | undefined): style is CellStyle {
  return CELL_STYLES.includes(style as CellStyle)
}

// What a tile of each style needs: the height of a row of its section, in
// pixels, and how many of six columns it takes until it is given a size
const STYLE_CELLS: Record<CellStyle, { row: number; w: number }> = {
  chips: { row: 40, w: 1 },
  list: { row: 44, w: 3 },
  icons: { row: 104, w: 1 },
  compact: { row: 60, w: 2 },
  monitor: { row: 60, w: 2 },
  banner: { row: 76, w: 6 },
  pill: { row: 36, w: 1 },
  status: { row: 32, w: 1 },
  detail: { row: 104, w: 2 },
  actions: { row: 132, w: 2 },
}

export function styleRow(style: CellStyle): number {
  return STYLE_CELLS[style].row
}

// The cell of a tile of a style, on a page of `cols` columns: as wide in
// pixels whatever the columns are, which is what its text needs
export function styleCell(style: CellStyle, cols: number): { w: number; h: number } {
  return { w: Math.max(1, Math.round((STYLE_CELLS[style].w * cols) / 6)), h: 1 }
}

// Gives the tiles of a section with a style of its own a cell each, or
// hands them back to the style. The cells come with the content the section
// has from then on (reconcile); going back, they are forgotten.
export function setSectionCells(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  cells: boolean,
  mode: SectionMode = 'auto'
): TabLayout {
  const next = reconcile(layout, content)
  const section = next.sections[sectionId]
  if (!section) return layout
  if (!!section.cells === cells && section.mode === mode) return layout
  if (cells) section.cells = true
  else delete section.cells
  section.mode = mode
  return next
}

// Free sections: closes the gaps, upwards
export function compactSection(
  layout: TabLayout,
  content: TabContent,
  sectionId: string
): TabLayout {
  const next = reconcile(layout, content)
  if (next.sections[sectionId]?.mode !== 'free') return layout
  gravity(members(next, content, sectionId).map((member) => next.tiles[member.key]))
  return next
}

export function setCollapsed(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  collapsed: boolean
): TabLayout {
  const next = reconcile(layout, content)
  const section = next.sections[sectionId]
  if (!section || !!section.collapsed === collapsed) return layout
  if (collapsed) section.collapsed = true
  else delete section.collapsed
  return next
}

// Moves a section to a place in the page order
export function moveSection(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  index: number
): TabLayout {
  const next = reconcile(layout, content)
  const from = next.order.indexOf(sectionId)
  const to = clamp(index, 0, next.order.length - 1)
  if (from < 0 || from === to) return layout
  next.order.splice(from, 1)
  next.order.splice(to, 0, sectionId)
  return next
}

// Gives every section the width a template has for its place
export function applyTemplate(
  layout: TabLayout,
  content: TabContent,
  name: TemplateName
): TabLayout {
  const next = reconcile(layout, content)
  const shares = TEMPLATES[name]
  next.order.forEach((id, i) => {
    next.sections[id].width = part(shares[i % shares.length], next.cols)
    rearrange(next, content, id, undefined, true)
  })
  return next
}

// A finer or coarser page grid. Everything keeps its share of the page, as
// near as whole columns allow.
export function setCols(layout: TabLayout, content: TabContent, cols: LayoutCols): TabLayout {
  if (cols === layout.cols) return layout
  const next = reconcile(layout, content)
  const k = cols / next.cols
  next.cols = cols
  for (const id of next.order) {
    const section = next.sections[id]
    section.width = clamp(Math.round(section.width * k), Math.min(MIN_SECTION, cols), cols)
  }
  for (const cell of Object.values(next.tiles)) {
    cell.x = Math.round(cell.x * k)
    cell.w = Math.max(1, Math.round(cell.w * k))
  }
  next.order.forEach((id) => rearrange(next, content, id, undefined, true))
  return next
}

// Widgets as sections of their own, or back as tiles of their group. What is
// on the tab changes with it: the caller works out the new content.
export function setWidgetSections(layout: TabLayout, on: boolean): TabLayout {
  if (!!layout.widgetSections === on) return layout
  const next = { ...layout }
  if (on) next.widgetSections = true
  else delete next.widgetSections
  return next
}

export function setRow(layout: TabLayout, row: RowHeight): TabLayout {
  return row === layout.row ? layout : { ...layout, row }
}

// Adds an empty note to a section, on its first free place
export function addNote(
  layout: TabLayout,
  content: TabContent,
  sectionId: string,
  id: string
): TabLayout {
  if (
    layout.notes.length >= MAX_NOTES ||
    layout.notes.some((note) => note.id === id) ||
    !content.some((section) => section.id === sectionId && !section.solo)
  ) {
    return layout
  }
  return reconcile(
    { ...layout, notes: [...layout.notes, { id, section: sectionId, text: '' }] },
    content
  )
}

export function setNoteText(layout: TabLayout, id: string, text: string): TabLayout {
  const value = text.slice(0, MAX_NOTE_TEXT)
  if (!layout.notes.some((note) => note.id === id && note.text !== value)) return layout
  return {
    ...layout,
    notes: layout.notes.map((note) => (note.id === id ? { ...note, text: value } : note)),
  }
}

export function removeNote(layout: TabLayout, content: TabContent, id: string): TabLayout {
  if (!layout.notes.some((note) => note.id === id)) return layout
  const next = reconcile(layout, content)
  const section = next.notes.find((note) => note.id === id)?.section
  next.notes = next.notes.filter((note) => note.id !== id)
  delete next.tiles[noteKey(id)]
  if (section) rearrange(next, content, section)
  return next
}
