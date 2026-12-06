'use client'

import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type ReactNode,
} from 'react'
import { createPortal } from 'react-dom'
import { useTranslations } from 'next-intl'
import {
  ArrowUturnLeftIcon,
  ArrowUturnRightIcon,
  Bars3Icon,
  ChevronDownIcon,
  LockClosedIcon,
  PencilIcon,
  TrashIcon,
} from '@heroicons/react/24/solid'
import type { CardScale, CardSize, Group, Tile, TileStyle } from '@/types'
import { tileGroupId, tileKey } from '@/lib/tiles'
import { groupColor } from '@/lib/tile-styles'
import {
  LAYOUT_COLS,
  MAX_NOTE_TEXT,
  MAX_NOTES,
  MAX_ROWS,
  ROW_HEIGHTS,
  TEMPLATES,
  addNote,
  applyTemplate,
  compactSection,
  dropTile,
  isNoteKey,
  moveSection,
  nextWidth,
  noteKey,
  nudgeTile,
  placed,
  reconcile,
  removeNote,
  resizeTile,
  sectionOf,
  setCollapsed,
  setCols,
  setNoteText,
  setRow,
  setSectionMode,
  setSectionWidth,
  setWidgetSections,
  shareLabel,
  sizeOfCard,
  sizeVariant,
  togglePin,
  type LayoutCols,
  type PlacedSection,
  type PlacedTile,
  type RowHeight,
  type TabContent,
  type TabLayout,
  type TemplateName,
} from '@/lib/layout'

// Pixels between tiles and between sections. The pointer maths below count on them.
const TILE_GAP = 12
const PAGE_GAP = 16
// Below this width the board stacks: there is no room for a page grid
const NARROW = 640
// The height of a row: that of the standard grid for each card scale
// (ServicesGrid gridClasses), times what the tab chose
const ROW_BASE: Record<CardScale, number> = { small: 144, medium: 168, large: 208 }
const ROW_FACTOR: Record<RowHeight, number> = { compact: 0.75, normal: 1, tall: 1.25 }
const HISTORY = 50

interface LayoutBoardProps {
  // The group of the tab, the groups inside it, and the tiles of all of them
  group: Group
  subgroups: Group[]
  tiles: Tile[]
  layout: TabLayout
  // Edit mode, on a dashboard that is the user's
  editing: boolean
  // The dashboard is the user's: folding a section is remembered
  canSave: boolean
  cardScale: CardScale
  // The card of a tile, in the design that suits its cell
  renderCard: (tile: Tile, size: CardSize) => ReactNode
  // The tiles of a section whose style is not cards: it keeps its own arrangement
  renderGrid: (tiles: Tile[], tileStyle?: TileStyle) => ReactNode
  onChange: (layout: TabLayout) => void
  // A tile was dropped on another section: it joins that group
  onMoveTile: (tile: Tile, groupId: string) => void
  onEditTile?: (tile: Tile) => void
  onDeleteTile?: (tile: Tile) => void
  // Opens the form of the group of a section: name, color, tile style
  onEditSection?: (group: Group) => void
  // Adds a group inside the group of the tab
  onAddSection?: (name: string) => void
  // Back to the standard grid
  onRemove?: () => void
  // Where the controls of the layout go instead of a toolbar of their own:
  // undo and redo, the settings of the layout, and what it adds (EditBar).
  // An element that is not there yet shows nothing.
  slots?: LayoutSlots
}

export interface LayoutSlots {
  history: HTMLElement | null
  layout: HTMLElement | null
  add: HTMLElement | null
}

// A step of the history: the layout, and the section each tile was in
interface Step {
  layout: TabLayout
  homes: Record<string, string>
}

interface Ghost {
  section: string
  x: number
  y: number
  w: number
  h: number
}

const onGrid = (group: Group | undefined) => !group?.tile_style || group.tile_style === 'cards'
const clamp = (n: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, n))
const contains = (rect: DOMRect, x: number, y: number) =>
  x >= rect.left && x <= rect.right && y >= rect.top && y <= rect.bottom

// Follows the pointer until it is released; end gets null when the gesture is cancelled
function track(move: (event: PointerEvent) => void, end: (event: PointerEvent | null) => void) {
  const stop = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', up)
    window.removeEventListener('pointercancel', cancel)
    document.body.style.userSelect = ''
  }
  const up = (event: PointerEvent) => {
    stop()
    end(event)
  }
  const cancel = () => {
    stop()
    end(null)
  }
  document.body.style.userSelect = 'none'
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', up)
  window.addEventListener('pointercancel', cancel)
}

const controlClass =
  'border-card-border bg-card text-text-secondary hover:text-text-primary rounded border px-1.5 py-0.5 text-xs font-medium normal-case tracking-normal disabled:opacity-40'
const toolClass = 'bg-card/90 text-text-muted hover:text-text-primary rounded p-1 transition-colors'
const fieldClass =
  'border-card-border bg-card text-text-primary rounded border px-1.5 py-1 text-xs disabled:opacity-40'

// Personal fork (docs/PERSONAL.md): a tab with a free layout. Its sections
// take the share of the page the layout gives them and sit side by side;
// inside, each tile has its own cell. In edit mode everything can be moved
// and resized, with the pointer or the keyboard. All the arithmetic is in
// lib/layout.ts.
export default function LayoutBoard({
  group,
  subgroups,
  tiles,
  layout,
  editing,
  canSave,
  cardScale,
  renderCard,
  renderGrid,
  onChange,
  onMoveTile,
  onEditTile,
  onDeleteTile,
  onEditSection,
  onAddSection,
  onRemove,
  slots,
}: LayoutBoardProps) {
  const t = useTranslations('personal.layout')
  const rootRef = useRef<HTMLDivElement>(null)
  const pageRef = useRef<HTMLDivElement>(null)
  const sectionEls = useRef(new Map<string, HTMLElement>())
  const gridEls = useRef(new Map<string, HTMLElement>())
  const tileEls = useRef(new Map<string, HTMLElement>())

  const [narrow, setNarrow] = useState(false)
  // The layout while a corner or an edge is being pulled
  const [preview, setPreview] = useState<TabLayout | null>(null)
  const [history, setHistory] = useState<{ past: Step[]; future: Step[] }>({ past: [], future: [] })
  const [drag, setDrag] = useState<{ key: string; ghost: Ghost | null } | null>(null)
  const [sectionDrag, setSectionDrag] = useState<{ id: string; over?: string } | null>(null)
  const [picker, setPicker] = useState<{ key: string; anchor: DOMRect } | null>(null)
  // Sections folded by someone who can't save the layout
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  const [newSection, setNewSection] = useState<string | null>(null)
  const [confirmRemove, setConfirmRemove] = useState(false)

  useEffect(() => {
    const root = rootRef.current
    if (!root || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => setNarrow(entry.contentRect.width < NARROW))
    observer.observe(root)
    return () => observer.disconnect()
  }, [])

  // What is on the tab. Only sections of cards lay their tiles on the grid.
  // With widgetSections every widget leaves its group for a section of its own.
  const widgetSections = !!layout.widgetSections
  const { tab, bySection, byKey, groups } = useMemo(() => {
    const groups = new Map([group, ...subgroups].map((g) => [g.id, g]))
    const inside = new Set(subgroups.map((g) => g.id))
    const bySection = new Map<string, Tile[]>()
    const byKey = new Map<string, Tile>()
    const alone: Tile[] = widgetSections ? tiles.filter((tile) => tile.kind === 'widget') : []
    const grouped = tiles.filter((tile) => !alone.includes(tile))
    tiles.forEach((tile) => byKey.set(tileKey(tile), tile))
    const tab: TabContent = [...groups.values()].map((g) => {
      const own =
        g.id === group.id
          ? grouped.filter((tile) => !inside.has(tileGroupId(tile) ?? ''))
          : grouped.filter((tile) => tileGroupId(tile) === g.id)
      bySection.set(g.id, own)
      return {
        id: g.id,
        tiles: onGrid(g)
          ? own.map((tile) => ({
              key: tileKey(tile),
              ...sizeOfCard(
                tile.kind === 'service' ? tile.service.card_size : tile.widget.card_size
              ),
            }))
          : [],
      }
    })
    for (const tile of alone) {
      const key = tileKey(tile)
      bySection.set(key, [tile])
      tab.push({
        id: key,
        tiles: [{ key, ...sizeOfCard(tile.kind === 'widget' ? tile.widget.card_size : undefined) }],
        solo: true,
        // A third of the page until it is given another width
        width: 2,
      })
    }
    return { tab, bySection, byKey, groups }
  }, [group, subgroups, tiles, widgetSections])

  const board = useMemo(() => {
    const current = reconcile(preview ?? layout, tab)
    return { layout: current, sections: placed(current, tab) }
  }, [preview, layout, tab])

  const cols = board.layout.cols
  const rowPx = Math.round(ROW_BASE[cardScale] * ROW_FACTOR[board.layout.row])
  // Arranging needs the page grid: on a narrow screen edit mode only edits the tiles
  const arranging = editing && !narrow

  const homes = () =>
    Object.fromEntries(
      tab.flatMap((section) => section.tiles.map((tile) => [tile.key, section.id]))
    )

  // Saves a change as one step of the history
  const commit = (before: TabLayout, next: TabLayout, move?: { tile: Tile; section: string }) => {
    if (next === before) return
    const step = { layout: before, homes: homes() }
    setHistory((h) => ({ past: [...h.past.slice(1 - HISTORY), step], future: [] }))
    onChange(next)
    if (move) onMoveTile(move.tile, move.section)
  }
  const change = (next: TabLayout) => commit(board.layout, next)

  // One step back or forward: the layout, and the tiles that changed section
  const travel = (back: boolean) => {
    const steps = back ? history.past : history.future
    const target = steps[steps.length - 1]
    if (!target) return
    const here = { layout: board.layout, homes: homes() }
    setHistory((h) =>
      back
        ? { past: h.past.slice(0, -1), future: [...h.future, here] }
        : { past: [...h.past, here], future: h.future.slice(0, -1) }
    )
    onChange(target.layout)
    for (const [key, sectionId] of Object.entries(target.homes)) {
      const tile = byKey.get(key)
      if (tile && here.homes[key] && here.homes[key] !== sectionId && groups.has(sectionId)) {
        onMoveTile(tile, sectionId)
      }
    }
  }
  const travelRef = useRef(travel)
  useEffect(() => {
    travelRef.current = travel
  })
  useEffect(() => {
    if (!arranging) return
    const onKey = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.altKey) return
      // In a field the keys undo the typing
      const target = event.target
      if (
        target instanceof Element &&
        target.closest('input, textarea, select, [contenteditable="true"]')
      ) {
        return
      }
      const key = event.key.toLowerCase()
      if (key !== 'z' && key !== 'y') return
      event.preventDefault()
      travelRef.current(key === 'z' && !event.shiftKey)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [arranging])

  const nameOf = (key: string) => {
    const tile = byKey.get(key)
    if (!tile) return t('note.name')
    return tile.kind === 'service' ? tile.service.name : tile.widget.title || tile.widget.type
  }

  // The cell of a section under the pointer, for a tile grabbed at one of its
  // own cells. A grid is measured by the rows its tiles take, not by its
  // element: the ghost of the drag makes the element grow, and a grid that
  // followed the pointer down would never let a tile leave. Just under a
  // grid counts as its next row, unless another section is there.
  const cellAt = (
    clientX: number,
    clientY: number,
    tile: PlacedTile,
    grab: { dx: number; dy: number }
  ): Ghost | null => {
    const rowStep = rowPx + TILE_GAP
    const within = [...sectionEls.current].find(([, el]) =>
      contains(el.getBoundingClientRect(), clientX, clientY)
    )?.[0]
    for (const spare of [0, 1]) {
      for (const placedSection of board.sections) {
        const grid = gridEls.current.get(placedSection.id)
        // A section that is one widget takes nothing else
        if (!grid || !groups.has(placedSection.id)) continue
        // Over another section, the row under this grid is that section's
        if (spare && within && within !== placedSection.id) continue
        const rect = grid.getBoundingClientRect()
        const rows =
          Math.max(placedSection.rows, 1) + (placedSection.mode === 'free' ? 1 : 0) + spare
        if (
          clientX < rect.left ||
          clientX > rect.right ||
          clientY < rect.top ||
          clientY > rect.top + rows * rowStep
        ) {
          continue
        }
        const w = Math.min(tile.w, placedSection.width)
        const column = Math.floor(
          (clientX - rect.left) / ((rect.width + TILE_GAP) / placedSection.width)
        )
        return {
          section: placedSection.id,
          x: clamp(column - grab.dx, 0, placedSection.width - w),
          y: Math.max(0, Math.floor((clientY - rect.top) / rowStep) - grab.dy),
          w,
          h: tile.h,
        }
      }
    }
    return null
  }

  const startMove = (event: ReactPointerEvent, tile: PlacedTile) => {
    if (event.button !== 0) return
    event.preventDefault()
    setPicker(null)
    const rect = tileEls.current.get(tile.key)?.getBoundingClientRect()
    const grab = rect
      ? {
          dx: clamp(Math.floor((event.clientX - rect.left) / (rect.width / tile.w)), 0, tile.w - 1),
          dy: clamp(Math.floor((event.clientY - rect.top) / (rect.height / tile.h)), 0, tile.h - 1),
        }
      : { dx: 0, dy: 0 }
    const before = board.layout
    // The ghost shows where the tile would end up, not the cell under the
    // pointer: in an ordered section those differ, and a ghost on a row the
    // tile will not take would push the sections below down and up again
    const landing = (target: Ghost | null): Ghost | null => {
      if (!target) return null
      const cell = dropTile(before, tab, tile.key, target.section, target.x, target.y).tiles[
        tile.key
      ]
      return cell ? { section: target.section, x: cell.x, y: cell.y, w: cell.w, h: cell.h } : target
    }
    setDrag({ key: tile.key, ghost: null })
    track(
      (e) => setDrag({ key: tile.key, ghost: landing(cellAt(e.clientX, e.clientY, tile, grab)) }),
      (e) => {
        setDrag(null)
        const target = e && cellAt(e.clientX, e.clientY, tile, grab)
        if (!target) return
        const from = sectionOf(before, tab, tile.key)
        const moved = byKey.get(tile.key)
        commit(
          before,
          dropTile(before, tab, tile.key, target.section, target.x, target.y),
          moved && from !== target.section ? { tile: moved, section: target.section } : undefined
        )
      }
    )
  }

  // Pulling the corner of a tile. The size is counted from where the tile
  // was when the pull began: in an auto section it may move as it grows.
  const startResize = (event: ReactPointerEvent, tile: PlacedTile, section: PlacedSection) => {
    if (event.button !== 0) return
    event.preventDefault()
    event.stopPropagation()
    setPicker(null)
    const rect = tileEls.current.get(tile.key)?.getBoundingClientRect()
    const grid = gridEls.current.get(section.id)?.getBoundingClientRect()
    if (!rect || !grid) return
    const before = board.layout
    const room = section.mode === 'free' ? section.width - tile.x : section.width
    const columnPx = (grid.width + TILE_GAP) / section.width
    let last = before
    track(
      (e) => {
        const w = clamp(Math.round((e.clientX - rect.left + TILE_GAP) / columnPx), 1, room)
        const h = clamp(
          Math.round((e.clientY - rect.top + TILE_GAP) / (rowPx + TILE_GAP)),
          1,
          MAX_ROWS
        )
        last = resizeTile(before, tab, tile.key, w, h)
        setPreview(last === before ? null : last)
      },
      (e) => {
        setPreview(null)
        if (e) commit(before, last)
      }
    )
  }

  // Pulling the right edge of a section, a column at a time
  const startEdge = (event: ReactPointerEvent, sectionId: string) => {
    if (event.button !== 0) return
    event.preventDefault()
    const left = sectionEls.current.get(sectionId)?.getBoundingClientRect().left
    const page = pageRef.current?.getBoundingClientRect()
    if (left === undefined || !page) return
    const before = board.layout
    const columnPx = (page.width + PAGE_GAP) / cols
    let last = before
    track(
      (e) => {
        last = setSectionWidth(before, tab, sectionId, (e.clientX - left + PAGE_GAP) / columnPx)
        setPreview(last === before ? null : last)
      },
      (e) => {
        setPreview(null)
        if (e) commit(before, last)
      }
    )
  }

  // Dragging a section by its handle onto another one: it takes its place
  const startSectionMove = (event: ReactPointerEvent, sectionId: string) => {
    if (event.button !== 0) return
    event.preventDefault()
    const before = board.layout
    const under = (e: PointerEvent) =>
      [...sectionEls.current].find(
        ([id, el]) => id !== sectionId && contains(el.getBoundingClientRect(), e.clientX, e.clientY)
      )?.[0]
    setSectionDrag({ id: sectionId })
    track(
      (e) => setSectionDrag({ id: sectionId, over: under(e) }),
      (e) => {
        setSectionDrag(null)
        const target = e && under(e)
        if (target)
          commit(before, moveSection(before, tab, sectionId, before.order.indexOf(target)))
      }
    )
  }

  const onTileKey = (event: ReactKeyboardEvent, tile: PlacedTile, section: PlacedSection) => {
    if (event.target !== event.currentTarget || event.ctrlKey || event.metaKey || event.altKey) {
      return
    }
    const step = (
      { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] } as Record<
        string,
        [number, number]
      >
    )[event.key]
    let next: TabLayout
    // The tile of a section of its own only changes height
    if (section.solo && !(step && event.shiftKey && step[1])) return
    if (step) {
      next = event.shiftKey
        ? resizeTile(board.layout, tab, tile.key, tile.w + step[0], tile.h + step[1])
        : nudgeTile(board.layout, tab, tile.key, step[0], step[1])
    } else if (event.key.toLowerCase() === 'f' && section.mode === 'free') {
      next = togglePin(board.layout, tab, tile.key)
    } else {
      return
    }
    event.preventDefault()
    change(next)
  }

  const fold = (section: PlacedSection, collapsed: boolean) => {
    // Folding is not a step of the history: it is how the page is looked at
    if (canSave) onChange(setCollapsed(board.layout, tab, section.id, collapsed))
    else setFolded((f) => ({ ...f, [section.id]: collapsed }))
  }

  const noteSection = board.sections.find(
    (section) => groups.has(section.id) && onGrid(groups.get(section.id))
  )
  const addNoteHere = () => {
    if (!noteSection) return
    const id =
      typeof crypto !== 'undefined' && 'randomUUID' in crypto
        ? crypto.randomUUID()
        : `${Date.now()}-${board.layout.notes.length}`
    let next = addNote(board.layout, tab, noteSection.id, id)
    // A note added to a folded section would not be seen
    if (next !== board.layout) next = setCollapsed(next, tab, noteSection.id, false)
    change(next)
  }

  const cellStyle = (cell: { x: number; y: number; w: number; h: number }): CSSProperties =>
    narrow
      ? { gridColumn: `span ${(cell.w * 6) / cols >= 1.5 ? 2 : 1}`, gridRow: `span ${cell.h}` }
      : { gridColumn: `${cell.x + 1} / span ${cell.w}`, gridRow: `${cell.y + 1} / span ${cell.h}` }

  const renderTile = (tile: PlacedTile, section: PlacedSection) => {
    const note = isNoteKey(tile.key)
      ? board.layout.notes.find((n) => noteKey(n.id) === tile.key)
      : undefined
    const real = byKey.get(tile.key)
    if (!note && !real) return null
    // An empty note shows only where it can be written
    if (note && !editing && !note.text.trim()) return null
    const name = nameOf(tile.key)
    const size = `${tile.w}x${tile.h}`
    return (
      <div
        key={tile.key}
        ref={(el) => {
          if (el) tileEls.current.set(tile.key, el)
          else tileEls.current.delete(tile.key)
        }}
        data-layout-tile={tile.key}
        className={`relative min-w-0 rounded-lg ${
          arranging ? 'focus-visible:ring-primary outline-none focus-visible:ring-2' : ''
        } ${drag?.key === tile.key ? 'opacity-40' : ''}`}
        style={cellStyle(tile)}
        {...(arranging && {
          tabIndex: 0,
          role: 'group',
          'aria-label': t(tile.pin ? 'tile.labelPinned' : 'tile.label', { name, size }),
          onKeyDown: (event: ReactKeyboardEvent) => onTileKey(event, tile, section),
        })}
      >
        {/* In edit mode the card is looked at, not used: links and iframes take no clicks */}
        <div
          className={`layout-slot absolute inset-0 ${editing && real ? 'pointer-events-none' : ''}`}
        >
          {note ? (
            <NoteCard
              key={note.text}
              text={note.text}
              editing={editing}
              label={t('note.name')}
              placeholder={t('note.placeholder')}
              onSave={(text) => change(setNoteText(board.layout, note.id, text))}
            />
          ) : (
            real && renderCard(real, sizeVariant(tile.w, tile.h, cols))
          )}
        </div>
        {editing && (
          <div className="absolute top-1 right-1 left-1 z-10 flex items-center justify-between gap-1">
            {arranging && !section.solo ? (
              <button
                type="button"
                tabIndex={-1}
                aria-label={t('tile.move', { name })}
                title={t('tile.move', { name })}
                className={`${toolClass} cursor-grab touch-none active:cursor-grabbing`}
                onPointerDown={(event) => startMove(event, tile)}
              >
                <Bars3Icon className="h-4 w-4" />
              </button>
            ) : (
              <span />
            )}
            {/* On a patch of the card's colour: its own badges are underneath */}
            <div className="bg-card/90 flex items-center gap-1 rounded">
              {arranging && section.mode === 'free' && (
                <button
                  type="button"
                  aria-pressed={!!tile.pin}
                  aria-label={t(tile.pin ? 'tile.unpin' : 'tile.pin', { name })}
                  title={t(tile.pin ? 'tile.unpin' : 'tile.pin', { name })}
                  className={tile.pin ? 'bg-primary rounded p-1 text-white' : toolClass}
                  onClick={() => change(togglePin(board.layout, tab, tile.key))}
                >
                  <LockClosedIcon className="h-4 w-4" />
                </button>
              )}
              {real && onEditTile && (
                <button
                  type="button"
                  aria-label={t('tile.edit', { name })}
                  title={t('tile.edit', { name })}
                  className={toolClass}
                  onClick={() => onEditTile(real)}
                >
                  <PencilIcon className="h-4 w-4" />
                </button>
              )}
              {(note || (real?.kind === 'widget' && onDeleteTile)) && (
                <button
                  type="button"
                  aria-label={t('tile.delete', { name })}
                  title={t('tile.delete', { name })}
                  className={toolClass}
                  onClick={() => {
                    if (note) change(removeNote(board.layout, tab, note.id))
                    else if (real) onDeleteTile?.(real)
                  }}
                >
                  <TrashIcon className="h-4 w-4" />
                </button>
              )}
              {arranging && !section.solo && (
                <button
                  type="button"
                  aria-label={t('tile.size', { name, size })}
                  title={t('tile.size', { name, size })}
                  className="bg-primary rounded px-1.5 py-0.5 text-xs text-white tabular-nums"
                  onClick={(event) =>
                    setPicker({
                      key: tile.key,
                      anchor: event.currentTarget.getBoundingClientRect(),
                    })
                  }
                >
                  {size}
                </button>
              )}
            </div>
          </div>
        )}
        {arranging && (
          <div
            className="layout-corner"
            title={t('tile.resize')}
            aria-hidden="true"
            onPointerDown={(event) => startResize(event, tile, section)}
          />
        )}
      </div>
    )
  }

  const renderSection = (section: PlacedSection, index: number) => {
    const sectionGroup = groups.get(section.id)
    // A widget as a section: named after it, in the color of the tab
    const alone = section.solo ? bySection.get(section.id)?.[0] : undefined
    if (!sectionGroup && !alone) return null
    const own = section.id === group.id
    const gridSection = onGrid(sectionGroup)
    const styled = gridSection ? [] : (bySection.get(section.id) ?? [])
    const shownNotes = section.tiles.filter(
      (tile) =>
        isNoteKey(tile.key) &&
        (editing || board.layout.notes.some((n) => noteKey(n.id) === tile.key && n.text.trim()))
    ).length
    const count = (bySection.get(section.id)?.length ?? 0) + shownNotes
    // A section with nothing in it shows only where something can be dropped on it
    if (!editing && count === 0) return null
    const collapsed = !own && (folded[section.id] ?? !!section.collapsed)
    const ghost = drag?.ghost?.section === section.id ? drag.ghost : null
    const rows =
      Math.max(section.rows, ghost ? ghost.y + ghost.h : 0, arranging ? 1 : 0) +
      (arranging && section.mode === 'free' && !alone ? 1 : 0)
    const name = sectionGroup?.name ?? nameOf(section.id)
    const color = sectionGroup?.color ?? group.color
    const share = shareLabel(section.width, cols)

    return (
      <section
        key={section.id}
        ref={(el) => {
          if (el) sectionEls.current.set(section.id, el)
          else sectionEls.current.delete(section.id)
        }}
        aria-label={name}
        data-layout-section={section.id}
        className={`relative min-w-0 ${
          arranging ? 'rounded-lg border border-dashed p-2' : ''
        } ${arranging && sectionDrag?.over === section.id ? 'border-primary' : arranging ? 'border-card-border' : ''} ${
          sectionDrag?.id === section.id ? 'opacity-50' : ''
        }`}
        style={{
          ...groupColor(color),
          ...(!narrow && { gridColumn: `span ${section.width}` }),
        }}
      >
        {(editing || !own) && (
          <h3 className="mb-3 flex flex-wrap items-center gap-2">
            {arranging && (
              <button
                type="button"
                aria-label={t('section.move', { name })}
                title={t('section.move', { name })}
                className="text-text-muted hover:text-text-primary cursor-grab touch-none active:cursor-grabbing"
                onPointerDown={(event) => startSectionMove(event, section.id)}
                onKeyDown={(event) => {
                  const by = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 }[event.key]
                  if (!by) return
                  event.preventDefault()
                  change(moveSection(board.layout, tab, section.id, index + by))
                }}
              >
                <Bars3Icon className="h-4 w-4" />
              </button>
            )}
            {!own && (
              <button
                type="button"
                aria-expanded={!collapsed}
                aria-label={t(collapsed ? 'section.unfold' : 'section.fold', { name })}
                title={t(collapsed ? 'section.unfold' : 'section.fold', { name })}
                className="text-text-muted hover:text-text-primary"
                onClick={() => fold(section, !collapsed)}
              >
                <ChevronDownIcon className={`h-4 w-4 ${collapsed ? '-rotate-90' : ''}`} />
              </button>
            )}
            <span
              className="h-2.5 w-2.5 shrink-0 rounded-full"
              style={{ backgroundColor: color }}
              aria-hidden="true"
            />
            <span className="text-text-secondary truncate text-xs font-semibold tracking-wider uppercase">
              {name}
            </span>
            {!alone && <span className="text-text-muted text-xs tabular-nums">{count}</span>}
            <span className="border-card-border h-px min-w-3 flex-1 border-t" aria-hidden="true" />
            {editing && sectionGroup && onEditSection && (
              <button
                type="button"
                aria-label={t('section.edit', { name })}
                title={t('section.edit', { name })}
                className="text-text-muted hover:text-text-primary"
                onClick={() => onEditSection(sectionGroup)}
              >
                <PencilIcon className="h-3.5 w-3.5" />
              </button>
            )}
            {arranging && gridSection && !alone && (
              <button
                type="button"
                aria-pressed={section.mode === 'free'}
                title={t(section.mode === 'free' ? 'section.freeHint' : 'section.autoHint')}
                className={`${controlClass} ${section.mode === 'free' ? 'border-primary text-primary' : ''}`}
                onClick={() =>
                  change(
                    setSectionMode(
                      board.layout,
                      tab,
                      section.id,
                      section.mode === 'free' ? 'auto' : 'free'
                    )
                  )
                }
              >
                {t(section.mode === 'free' ? 'section.free' : 'section.auto')}
              </button>
            )}
            {arranging && gridSection && !alone && section.mode === 'free' && (
              <button
                type="button"
                title={t('section.compactHint')}
                className={controlClass}
                onClick={() => change(compactSection(board.layout, tab, section.id))}
              >
                {t('section.compact')}
              </button>
            )}
            {arranging && (
              <button
                type="button"
                aria-label={t('section.width', { name, width: section.width, cols })}
                title={t('section.width', { name, width: section.width, cols })}
                className={`${controlClass} tabular-nums`}
                onClick={() =>
                  change(
                    setSectionWidth(board.layout, tab, section.id, nextWidth(section.width, cols))
                  )
                }
              >
                {share ?? t('section.full')}
              </button>
            )}
          </h3>
        )}
        {arranging && (
          <div
            role="separator"
            aria-orientation="vertical"
            title={t('section.edge', { name })}
            className="layout-edge"
            onPointerDown={(event) => startEdge(event, section.id)}
          />
        )}
        {!collapsed && styled.length > 0 && renderGrid(styled, sectionGroup?.tile_style)}
        {!collapsed && (section.tiles.length > 0 || (arranging && gridSection)) && (
          <div
            ref={(el) => {
              if (el) gridEls.current.set(section.id, el)
              else gridEls.current.delete(section.id)
            }}
            data-layout-grid={section.id}
            className={`grid ${arranging ? 'layout-grid-lines rounded-lg' : ''} ${styled.length > 0 ? 'mt-3' : ''}`}
            style={
              narrow
                ? {
                    gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                    gridAutoRows: `minmax(${rowPx}px, auto)`,
                    gridAutoFlow: 'dense',
                    gap: TILE_GAP,
                  }
                : ({
                    gridTemplateColumns: `repeat(${section.width}, minmax(0, 1fr))`,
                    gridTemplateRows: `repeat(${rows}, ${rowPx}px)`,
                    gap: TILE_GAP,
                    '--layout-cols': section.width,
                    '--layout-row': `${rowPx}px`,
                  } as CSSProperties)
            }
          >
            {section.tiles.map((tile) => renderTile(tile, section))}
            {ghost && (
              <div
                aria-hidden="true"
                className="border-primary bg-primary/10 pointer-events-none rounded-lg border-2 border-dashed"
                style={cellStyle(ghost)}
              />
            )}
          </div>
        )}
      </section>
    )
  }

  const picked = picker && board.layout.tiles[picker.key]
  const pickedSection = picker && sectionOf(board.layout, tab, picker.key)

  return (
    <div ref={rootRef} data-layout-board={group.id}>
      {/* The controls of the layout. On their own they are a toolbar over the
          page; given slots, each kind goes where the edit bar keeps it. */}
      {arranging &&
        (slots ? (
          <>
            {slots.history &&
              createPortal(
                <>
                  <button
                    type="button"
                    className={`${fieldClass} flex items-center gap-1`}
                    disabled={history.past.length === 0}
                    onClick={() => travel(true)}
                  >
                    <ArrowUturnLeftIcon className="h-3.5 w-3.5" />
                    {t('toolbar.undo')}
                  </button>
                  <button
                    type="button"
                    className={`${fieldClass} flex items-center gap-1`}
                    disabled={history.future.length === 0}
                    onClick={() => travel(false)}
                  >
                    <ArrowUturnRightIcon className="h-3.5 w-3.5" />
                    {t('toolbar.redo')}
                  </button>
                </>,
                slots.history
              )}
            {slots.layout &&
              createPortal(
                <>
                  <label className="flex items-center gap-1">
                    {t('toolbar.template')}
                    <select
                      className={fieldClass}
                      value=""
                      onChange={(event) => {
                        const name = event.target.value as TemplateName
                        if (name in TEMPLATES) change(applyTemplate(board.layout, tab, name))
                      }}
                    >
                      <option value="">{t('toolbar.choose')}</option>
                      {(Object.keys(TEMPLATES) as TemplateName[]).map((name) => (
                        <option key={name} value={name}>
                          {t(`templates.${name}`)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="flex items-center gap-1">
                    {t('toolbar.row')}
                    <select
                      className={fieldClass}
                      value={board.layout.row}
                      onChange={(event) =>
                        change(setRow(board.layout, event.target.value as RowHeight))
                      }
                    >
                      {ROW_HEIGHTS.map((row) => (
                        <option key={row} value={row}>
                          {t(`rows.${row}`)}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="flex items-center gap-1">
                    {t('toolbar.cols')}
                    <select
                      className={fieldClass}
                      value={cols}
                      onChange={(event) =>
                        change(setCols(board.layout, tab, Number(event.target.value) as LayoutCols))
                      }
                    >
                      {LAYOUT_COLS.map((n) => (
                        <option key={n} value={n}>
                          {n}
                        </option>
                      ))}
                    </select>
                  </label>
                  <label
                    className="flex items-center gap-1"
                    title={t('toolbar.widgetSectionsHint')}
                  >
                    <input
                      type="checkbox"
                      checked={widgetSections}
                      onChange={(event) =>
                        change(setWidgetSections(board.layout, event.target.checked))
                      }
                    />
                    {t('toolbar.widgetSections')}
                  </label>
                  {onRemove && (
                    <button
                      type="button"
                      className={`${fieldClass} ml-auto ${confirmRemove ? 'border-error text-error' : ''}`}
                      onClick={() => (confirmRemove ? onRemove() : setConfirmRemove(true))}
                      onBlur={() => setConfirmRemove(false)}
                    >
                      {t(confirmRemove ? 'toolbar.removeConfirm' : 'toolbar.remove')}
                    </button>
                  )}
                </>,
                slots.layout
              )}
            {slots.add &&
              createPortal(
                <>
                  {noteSection && (
                    <button
                      type="button"
                      className={fieldClass}
                      disabled={board.layout.notes.length >= MAX_NOTES}
                      onClick={addNoteHere}
                    >
                      {t('toolbar.noteItem')}
                    </button>
                  )}
                </>,
                slots.add
              )}
          </>
        ) : (
          <div
            role="toolbar"
            aria-label={t('toolbar.label')}
            className="glass-card border-card-border text-text-secondary mb-4 flex flex-wrap items-center gap-2 rounded-lg border p-2 text-xs"
          >
            <button
              type="button"
              className={`${fieldClass} flex items-center gap-1`}
              disabled={history.past.length === 0}
              onClick={() => travel(true)}
            >
              <ArrowUturnLeftIcon className="h-3.5 w-3.5" />
              {t('toolbar.undo')}
            </button>
            <button
              type="button"
              className={`${fieldClass} flex items-center gap-1`}
              disabled={history.future.length === 0}
              onClick={() => travel(false)}
            >
              <ArrowUturnRightIcon className="h-3.5 w-3.5" />
              {t('toolbar.redo')}
            </button>
            <label className="flex items-center gap-1">
              {t('toolbar.template')}
              <select
                className={fieldClass}
                value=""
                onChange={(event) => {
                  const name = event.target.value as TemplateName
                  if (name in TEMPLATES) change(applyTemplate(board.layout, tab, name))
                }}
              >
                <option value="">{t('toolbar.choose')}</option>
                {(Object.keys(TEMPLATES) as TemplateName[]).map((name) => (
                  <option key={name} value={name}>
                    {t(`templates.${name}`)}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex items-center gap-1">
              {t('toolbar.row')}
              <select
                className={fieldClass}
                value={board.layout.row}
                onChange={(event) => change(setRow(board.layout, event.target.value as RowHeight))}
              >
                {ROW_HEIGHTS.map((row) => (
                  <option key={row} value={row}>
                    {t(`rows.${row}`)}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex items-center gap-1">
              {t('toolbar.cols')}
              <select
                className={fieldClass}
                value={cols}
                onChange={(event) =>
                  change(setCols(board.layout, tab, Number(event.target.value) as LayoutCols))
                }
              >
                {LAYOUT_COLS.map((n) => (
                  <option key={n} value={n}>
                    {n}
                  </option>
                ))}
              </select>
            </label>
            <label className="flex items-center gap-1" title={t('toolbar.widgetSectionsHint')}>
              <input
                type="checkbox"
                checked={widgetSections}
                onChange={(event) => change(setWidgetSections(board.layout, event.target.checked))}
              />
              {t('toolbar.widgetSections')}
            </label>
            {noteSection && (
              <button
                type="button"
                className={fieldClass}
                disabled={board.layout.notes.length >= MAX_NOTES}
                onClick={addNoteHere}
              >
                {t('toolbar.addNote')}
              </button>
            )}
            {onAddSection &&
              (newSection === null ? (
                <button type="button" className={fieldClass} onClick={() => setNewSection('')}>
                  {t('toolbar.addSection')}
                </button>
              ) : (
                <form
                  className="flex items-center gap-1"
                  onSubmit={(event) => {
                    event.preventDefault()
                    const name = newSection.trim()
                    if (name) onAddSection(name)
                    setNewSection(null)
                  }}
                >
                  <input
                    ref={(el) => el?.focus()}
                    className={fieldClass}
                    value={newSection}
                    maxLength={50}
                    aria-label={t('toolbar.sectionName')}
                    placeholder={t('toolbar.sectionName')}
                    onChange={(event) => setNewSection(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === 'Escape') setNewSection(null)
                    }}
                  />
                  <button type="submit" className={fieldClass} disabled={!newSection.trim()}>
                    {t('toolbar.add')}
                  </button>
                </form>
              ))}
            {onRemove && (
              <button
                type="button"
                className={`${fieldClass} ml-auto ${confirmRemove ? 'border-error text-error' : ''}`}
                onClick={() => (confirmRemove ? onRemove() : setConfirmRemove(true))}
                onBlur={() => setConfirmRemove(false)}
              >
                {t(confirmRemove ? 'toolbar.removeConfirm' : 'toolbar.remove')}
              </button>
            )}
          </div>
        ))}
      <div
        ref={pageRef}
        className="grid items-start"
        style={{
          gridTemplateColumns: narrow ? 'minmax(0, 1fr)' : `repeat(${cols}, minmax(0, 1fr))`,
          gap: narrow ? PAGE_GAP + 8 : PAGE_GAP,
        }}
      >
        {board.sections.map(renderSection)}
      </div>
      {arranging && picker && picked && pickedSection && (
        <SizePicker
          columns={board.layout.sections[pickedSection].width}
          w={picked.w}
          h={picked.h}
          anchor={picker.anchor}
          title={nameOf(picker.key)}
          label={(size) => t('picker.size', { size })}
          onPick={(w, h) => {
            setPicker(null)
            change(resizeTile(board.layout, tab, picker.key, w, h))
          }}
          onClose={() => setPicker(null)}
        />
      )}
    </div>
  )
}

interface NoteCardProps {
  text: string
  editing: boolean
  label: string
  placeholder: string
  onSave: (text: string) => void
}

// A note: text that lives in the layout. Written in edit mode, saved when the
// writer leaves it.
function NoteCard({ text, editing, label, placeholder, onSave }: NoteCardProps) {
  const [draft, setDraft] = useState(text)
  if (!editing) {
    return (
      <div className="glass-card border-card-border overflow-auto rounded-lg border p-3">
        <p className="text-text-primary text-sm break-words whitespace-pre-wrap">{text}</p>
      </div>
    )
  }
  return (
    <textarea
      aria-label={label}
      placeholder={placeholder}
      maxLength={MAX_NOTE_TEXT}
      value={draft}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={() => onSave(draft)}
      className="glass-card border-card-border text-text-primary placeholder:text-text-muted focus:border-primary w-full resize-none rounded-lg border-2 border-dashed p-3 pt-9 text-sm outline-none"
    />
  )
}

interface SizePickerProps {
  // The widest a tile can be: the columns of its section
  columns: number
  w: number
  h: number
  anchor: DOMRect
  title: string
  label: (size: string) => string
  onPick: (w: number, h: number) => void
  onClose: () => void
}

const PICKER_CELL = 16
const PICKER_GAP = 2

// The size of a tile, picked on a grid of cells like the table of a text editor
function SizePicker({ columns, w, h, anchor, title, label, onPick, onClose }: SizePickerProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [hover, setHover] = useState({ w, h })
  useEffect(() => {
    const outside = (event: PointerEvent) => {
      if (!ref.current?.contains(event.target as Node)) onClose()
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    // After the click that opened it
    const timer = setTimeout(() => window.addEventListener('pointerdown', outside), 0)
    window.addEventListener('keydown', escape)
    window.addEventListener('scroll', onClose, true)
    return () => {
      clearTimeout(timer)
      window.removeEventListener('pointerdown', outside)
      window.removeEventListener('keydown', escape)
      window.removeEventListener('scroll', onClose, true)
    }
  }, [onClose])

  const width = columns * (PICKER_CELL + PICKER_GAP) + 16
  const height = MAX_ROWS * (PICKER_CELL + PICKER_GAP) + 44
  const top = Math.max(8, Math.min(anchor.bottom + 6, window.innerHeight - height - 8))
  const left = clamp(anchor.right - width, 8, Math.max(8, window.innerWidth - width - 8))
  const cells = []
  for (let row = 1; row <= MAX_ROWS; row++) {
    for (let column = 1; column <= columns; column++) {
      const inside = column <= hover.w && row <= hover.h
      const current = column === w && row === h
      cells.push(
        <button
          key={`${column}x${row}`}
          type="button"
          aria-label={`${column}x${row}`}
          aria-pressed={current}
          className={`rounded-sm border ${
            current
              ? 'border-primary bg-primary'
              : inside
                ? 'border-primary bg-primary/20'
                : 'border-card-border'
          }`}
          style={{ width: PICKER_CELL, height: PICKER_CELL }}
          onMouseEnter={() => setHover({ w: column, h: row })}
          onFocus={() => setHover({ w: column, h: row })}
          onClick={() => onPick(column, row)}
        />
      )
    }
  }
  return (
    <div
      ref={ref}
      role="dialog"
      aria-label={label(`${w}x${h}`) + ' · ' + title}
      className="border-card-border bg-card fixed z-50 rounded-lg border p-2 shadow-lg"
      style={{ top, left }}
    >
      <p className="text-text-secondary mb-1.5 text-xs tabular-nums">
        {label(`${hover.w}x${hover.h}`)}
      </p>
      <div
        className="grid"
        style={{ gridTemplateColumns: `repeat(${columns}, ${PICKER_CELL}px)`, gap: PICKER_GAP }}
        onMouseLeave={() => setHover({ w, h })}
      >
        {cells}
      </div>
    </div>
  )
}
