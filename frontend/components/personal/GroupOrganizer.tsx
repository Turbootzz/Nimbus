'use client'

import { useEffect, useMemo, useRef, useState, type DragEvent } from 'react'
import { useTranslations } from 'next-intl'
import { Bars3Icon, ChevronDownIcon, XMarkIcon } from '@heroicons/react/24/solid'
import type { Group, TileStyle } from '@/types'
import { groupTabs } from '@/lib/personal'
import { planSection, planTab, type GroupPlan } from '@/lib/organizer'
import { PERSONAL_TILE_STYLES } from '@/lib/tile-styles'

// A widget that shows as a section of its tab (free layout, widgets as sections)
export interface WidgetSection {
  key: string
  name: string
}

// A service or widget of a group, as the organizer lists it
export interface OrganizerTile {
  key: string
  name: string
  widget?: boolean
}

interface GroupOrganizerProps {
  groups: Group[]
  // Group ID -> the group it is inside
  parents: Record<string, string>
  // The tiles of each group, by group ID; those without a group are with the default group
  tiles: Record<string, OrganizerTile[]>
  // Tab group ID -> its widgets that are sections of their own
  widgetSections: Record<string, WidgetSection[]>
  // A move: the new order of the groups and, maybe, a new parent for one
  onPlan: (plan: GroupPlan) => void
  onUpdate: (group: Group, change: { name?: string; tile_style?: TileStyle }) => void
  // Sends tiles, by key, to a group
  onMoveTiles: (keys: string[], groupId: string) => void
  // A new group: a tab, or a section of the tab `parentId`
  onCreate: (name: string, parentId: string) => void
  // Shows the group on the dashboard
  onGo: (group: Group) => void
  onClose: () => void
}

type View = 'list' | 'board'
// What is being dragged: a group (a tab or a section of one), or tiles
type Dragged = { kind: 'group'; id: string; tab: boolean } | { kind: 'tiles'; keys: string[] }

const STYLES: TileStyle[] = ['cards', 'chips', ...PERSONAL_TILE_STYLES]
const fieldClass =
  'border-card-border bg-card text-text-primary rounded border px-1.5 py-0.5 text-xs font-normal disabled:opacity-40'
const tagClass = 'bg-card-hover text-text-secondary rounded-full px-2 text-[11px] whitespace-nowrap'
const widgetTagClass = 'rounded-full bg-gray-800 px-2 text-[11px] whitespace-nowrap text-gray-50'

// Personal fork (docs/PERSONAL.md): every tab and the sections inside it on
// one screen, as a list or as a board with a column per tab. From here
// sections are created, renamed, restyled and moved to another tab, and the
// tiles of any of them are sent to another one, one by one or several at
// once, without opening each tab. Moving is by dragging or with the selects.
// What a move of groups means is worked out in lib/organizer.ts.
export default function GroupOrganizer({
  groups,
  parents,
  tiles,
  widgetSections,
  onPlan,
  onUpdate,
  onMoveTiles,
  onCreate,
  onGo,
  onClose,
}: GroupOrganizerProps) {
  const t = useTranslations('personal.organizer')
  const tStyles = useTranslations('dashboard.groups.form.tileStyles')
  const [view, setView] = useState<View>('list')
  const [query, setQuery] = useState('')
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  // Groups whose tiles show
  const [opened, setOpened] = useState<Record<string, boolean>>({})
  // Tile keys marked to be sent together
  const [picked, setPicked] = useState<string[]>([])
  const [renaming, setRenaming] = useState<string | null>(null)
  // Where a new group is being named: '' a tab, a tab ID a section of it
  const [creating, setCreating] = useState<string | null>(null)
  const [dragged, setDragged] = useState<Dragged | null>(null)
  const [over, setOver] = useState<string | null>(null)
  const filter = useRef<HTMLInputElement>(null)
  // Escape leaves a name as it was, though the field loses the focus too
  const keepName = useRef(false)

  useEffect(() => {
    filter.current?.focus()
  }, [])
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  const tree = useMemo(() => groupTabs(groups, parents), [groups, parents])
  const homeOf = useMemo(() => {
    const homes = new Map<string, string>()
    for (const [groupId, list] of Object.entries(tiles)) {
      list.forEach((tile) => homes.set(tile.key, groupId))
    }
    return homes
  }, [tiles])
  // Marks of tiles that are gone do not count
  const marked = picked.filter((key) => homeOf.has(key))

  const needle = query.trim().toLowerCase()
  const matches = (text: string) => !needle || text.toLowerCase().includes(needle)
  const count = (groupId: string) => tiles[groupId]?.length ?? 0
  const tileMatches = (groupId: string) =>
    !!needle && (tiles[groupId] ?? []).some((tile) => matches(tile.name))
  // The tiles of a group the filter leaves: all of them when its name, or its tab's, matches
  const tilesOf = (group: Group, tab: Group) => {
    const all = tiles[group.id] ?? []
    if (!needle || matches(group.name) || matches(tab.name)) return all
    return all.filter((tile) => matches(tile.name))
  }
  // A filter that finds tiles shows them, until the group is closed by hand
  const isOpen = (groupId: string) => opened[groupId] ?? tileMatches(groupId)
  const sectionsOf = (tab: Group) =>
    tree.inside[tab.id].filter(
      (section) => matches(section.name) || matches(tab.name) || tileMatches(section.id)
    )
  const widgetsOf = (tab: Group) =>
    (widgetSections[tab.id] ?? []).filter((widget) => matches(widget.name) || matches(tab.name))
  const shownTabs = tree.tabs.filter(
    (tab) =>
      !needle ||
      matches(tab.name) ||
      tileMatches(tab.id) ||
      sectionsOf(tab).length > 0 ||
      widgetsOf(tab).length > 0
  )
  const total = (tab: Group) =>
    count(tab.id) + tree.inside[tab.id].reduce((sum, section) => sum + count(section.id), 0)

  // Sends tiles to a group; null when they are all there already
  const sendTiles = (keys: string[], groupId: string) => {
    const moving = keys.filter((key) => homeOf.has(key) && homeOf.get(key) !== groupId)
    if (moving.length === 0) return null
    return () => {
      onMoveTiles(moving, groupId)
      setPicked((now) => now.filter((key) => !moving.includes(key)))
    }
  }

  // Dragging. A target says what dropping the dragged thing on it would do;
  // nothing to do means it does not take the drop.
  const startDrag = (what: Dragged, id: string) => ({
    draggable: true,
    onDragStart: (event: DragEvent) => {
      event.stopPropagation()
      if (event.dataTransfer) {
        event.dataTransfer.effectAllowed = 'move'
        event.dataTransfer.setData('text/plain', id)
      }
      setDragged(what)
    },
    onDragEnd: () => {
      setDragged(null)
      setOver(null)
    },
  })
  // A target inside another one swallows what it refuses: a tile dropped back
  // on its own section must not fall through to the tab around it.
  const dropProps = (
    key: string,
    action: (what: Dragged) => (() => void) | null,
    swallow = false
  ) => ({
    onDragOver: (event: DragEvent) => {
      if (dragged && swallow) event.stopPropagation()
      if (!dragged || !action(dragged)) return
      event.preventDefault()
      event.stopPropagation()
      if (over !== key) setOver(key)
    },
    onDragLeave: (event: DragEvent) => {
      if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
        setOver((current) => (current === key ? null : current))
      }
    },
    onDrop: (event: DragEvent) => {
      if (dragged && swallow) event.stopPropagation()
      const run = dragged && action(dragged)
      if (!run) return
      event.preventDefault()
      event.stopPropagation()
      setDragged(null)
      setOver(null)
      run()
    },
  })
  const planned = (plan: GroupPlan | null) => (plan ? () => onPlan(plan) : null)
  // On a tab: another tab takes its place, a section goes inside it, tiles join it
  const ontoTab = (tab: Group) => (what: Dragged) =>
    what.kind === 'tiles'
      ? sendTiles(what.keys, tab.id)
      : planned(
          what.tab
            ? planTab(groups, parents, what.id, tab.id)
            : planSection(groups, parents, what.id, tab.id)
        )
  // On a section: a section goes before it, tiles join it
  const ontoSection = (tab: Group, section: Group) => (what: Dragged) =>
    what.kind === 'tiles'
      ? sendTiles(what.keys, section.id)
      : what.tab
        ? null
        : planned(planSection(groups, parents, what.id, tab.id, section.id))
  // On the loose tiles of a tab: tiles join the tab itself
  const ontoLoose = (tab: Group) => (what: Dragged) =>
    what.kind === 'tiles' ? sendTiles(what.keys, tab.id) : null
  const overClass = (key: string) =>
    over === key ? 'outline-primary bg-primary/10 outline-2 outline-dashed' : ''

  const nameOf = (group: Group) =>
    renaming === group.id ? (
      <input
        ref={(el) => el?.focus()}
        defaultValue={group.name}
        maxLength={50}
        aria-label={t('name')}
        className={`${fieldClass} min-w-0 flex-1`}
        onKeyDown={(event) => {
          if (event.key === 'Enter') event.currentTarget.blur()
          if (event.key === 'Escape') {
            event.stopPropagation()
            keepName.current = true
            setRenaming(null)
          }
        }}
        onBlur={(event) => {
          const name = event.target.value.trim()
          if (!keepName.current && name && name !== group.name) onUpdate(group, { name })
          keepName.current = false
          setRenaming(null)
        }}
      />
    ) : (
      <button
        type="button"
        title={t('rename', { name: group.name })}
        aria-label={t('rename', { name: group.name })}
        className="min-w-0 flex-1 truncate text-left"
        onClick={() => {
          keepName.current = false
          setRenaming(group.id)
        }}
      >
        {group.name}
      </button>
    )

  const stylePicker = (group: Group) => (
    <select
      aria-label={t('style', { name: group.name })}
      className={fieldClass}
      value={group.tile_style ?? 'cards'}
      onChange={(event) => onUpdate(group, { tile_style: event.target.value as TileStyle })}
    >
      {STYLES.map((style) => (
        <option key={style} value={style}>
          {tStyles(`${style}.label`)}
        </option>
      ))}
    </select>
  )

  // The tab a group is in, to change without dragging. A tab with sections,
  // and the default group, stay tabs.
  const tabPicker = (group: Group, tabId: string) => (
    <select
      aria-label={t('tabOf', { name: group.name })}
      className={`${fieldClass} max-w-32`}
      value={tabId}
      onChange={(event) => {
        const plan = event.target.value
          ? planSection(groups, parents, group.id, event.target.value)
          : planTab(groups, parents, group.id)
        if (plan) onPlan(plan)
      }}
    >
      <option value="">{t('ownTab')}</option>
      {tree.tabs
        .filter((tab) => tab.id !== group.id)
        .map((tab) => (
          <option key={tab.id} value={tab.id}>
            {tab.name}
          </option>
        ))}
    </select>
  )

  const dot = (color: string) => (
    <span
      className="h-2.5 w-2.5 shrink-0 rounded-full"
      style={{ backgroundColor: color }}
      aria-hidden="true"
    />
  )
  const goButton = (group: Group) => (
    <button
      type="button"
      aria-label={t('goTo', { name: group.name })}
      className={fieldClass}
      onClick={() => onGo(group)}
    >
      {t('go')}
    </button>
  )
  const grip = (group: Group, tab: boolean) => (
    <span
      {...startDrag({ kind: 'group', id: group.id, tab }, group.id)}
      title={t('move', { name: group.name })}
      className="text-text-muted cursor-grab active:cursor-grabbing"
    >
      <Bars3Icon className="h-4 w-4" />
    </span>
  )
  // Shows or hides the tiles of a group; nothing to show, nothing to press
  const tilesToggle = (groupId: string, name: string) =>
    count(groupId) > 0 ? (
      <button
        type="button"
        aria-expanded={isOpen(groupId)}
        aria-label={t(isOpen(groupId) ? 'hideTiles' : 'showTiles', { name })}
        title={t(isOpen(groupId) ? 'hideTiles' : 'showTiles', { name })}
        className="text-text-muted hover:text-text-primary flex items-center gap-0.5 text-xs tabular-nums"
        onClick={() => setOpened((now) => ({ ...now, [groupId]: !isOpen(groupId) }))}
      >
        {count(groupId)}
        <ChevronDownIcon className={`h-3.5 w-3.5 ${isOpen(groupId) ? '' : '-rotate-90'}`} />
      </button>
    ) : (
      <span className="text-text-muted text-xs tabular-nums">0</span>
    )
  // The tiles of a group: marked with their box, dragged alone or with the other marked ones
  const tileList = (list: OrganizerTile[], className: string) => (
    <ul className={className}>
      {list.map((tile) => (
        <li
          key={tile.key}
          data-organizer-tile={tile.key}
          {...startDrag(
            { kind: 'tiles', keys: marked.includes(tile.key) ? marked : [tile.key] },
            tile.key
          )}
          className="hover:bg-card-hover flex cursor-grab items-center gap-2 rounded px-1 py-0.5 text-sm active:cursor-grabbing"
        >
          <input
            type="checkbox"
            aria-label={t('pick', { name: tile.name })}
            checked={marked.includes(tile.key)}
            onChange={(event) =>
              setPicked((now) =>
                event.target.checked ? [...now, tile.key] : now.filter((key) => key !== tile.key)
              )
            }
          />
          <span className="min-w-0 flex-1 truncate">{tile.name}</span>
          {tile.widget && <span className={widgetTagClass}>{t('widget')}</span>}
        </li>
      ))}
    </ul>
  )
  const widgetRow = (widget: WidgetSection, className: string) => (
    <li key={widget.key} className={className}>
      <span className="min-w-0 flex-1 truncate">{widget.name}</span>
      <span className={widgetTagClass}>{t('widget')}</span>
    </li>
  )
  // The name of a new tab, or of a new section of a tab
  const nameForm = (parentId: string) => (
    <form
      className="flex items-center gap-1"
      onSubmit={(event) => {
        event.preventDefault()
        const name = new FormData(event.currentTarget).get('name')?.toString().trim()
        if (name) onCreate(name, parentId)
        setCreating(null)
      }}
    >
      <input
        ref={(el) => el?.focus()}
        name="name"
        maxLength={50}
        aria-label={t(parentId ? 'sectionName' : 'tabName')}
        placeholder={t(parentId ? 'sectionName' : 'tabName')}
        className={`${fieldClass} min-w-0 flex-1`}
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            event.stopPropagation()
            setCreating(null)
          }
        }}
      />
      <button type="submit" className={fieldClass}>
        {t('add')}
      </button>
    </form>
  )
  const addSection = (tab: Group) => (
    <button
      type="button"
      aria-label={t('addSectionTo', { name: tab.name })}
      title={t('addSectionTo', { name: tab.name })}
      className={fieldClass}
      onClick={() => {
        setFolded((now) => ({ ...now, [tab.id]: false }))
        setCreating(tab.id)
      }}
    >
      {t('addSection')}
    </button>
  )
  const nothing = shownTabs.length === 0 && (
    <p className="text-text-muted p-3 text-sm">{t('nothing', { query: query.trim() })}</p>
  )

  const list = (
    <ul className="space-y-0.5" aria-label={t('views.list')}>
      {shownTabs.map((tab) => {
        const closed = !!folded[tab.id] && !needle
        const canNest = !tab.is_default && tree.inside[tab.id].length === 0
        const loose = tilesOf(tab, tab)
        return (
          <li key={tab.id} data-organizer-tab={tab.id}>
            <div
              {...dropProps(tab.id, ontoTab(tab))}
              className={`hover:bg-card-hover flex items-center gap-2 rounded-md px-2 py-1 text-sm font-semibold ${overClass(tab.id)}`}
            >
              {grip(tab, true)}
              <button
                type="button"
                aria-expanded={!closed}
                aria-label={t(closed ? 'unfold' : 'fold', { name: tab.name })}
                className="text-text-muted"
                onClick={() => setFolded((f) => ({ ...f, [tab.id]: !closed }))}
              >
                <ChevronDownIcon className={`h-4 w-4 ${closed ? '-rotate-90' : ''}`} />
              </button>
              {dot(tab.color)}
              {nameOf(tab)}
              <span className="text-text-muted text-xs font-normal tabular-nums">
                {t('summary', { sections: tree.inside[tab.id].length, tiles: total(tab) })}
              </span>
              {addSection(tab)}
              {stylePicker(tab)}
              {canNest && tabPicker(tab, '')}
              {goButton(tab)}
            </div>
            {!closed && (
              <ul>
                {/* The tiles of the tab itself, outside any section */}
                {count(tab.id) > 0 && (!needle || loose.length > 0) && (
                  <li
                    data-organizer-loose={tab.id}
                    {...dropProps(`loose:${tab.id}`, ontoLoose(tab), true)}
                    className={`rounded-md ${overClass(`loose:${tab.id}`)}`}
                  >
                    <div className="text-text-secondary flex items-center gap-2 py-1 pr-2 pl-15 text-sm">
                      <span className="min-w-0 flex-1 truncate">{t('loose')}</span>
                      {tilesToggle(tab.id, t('looseOf', { name: tab.name }))}
                    </div>
                    {isOpen(tab.id) && tileList(loose, 'pb-1 pl-15')}
                  </li>
                )}
                {sectionsOf(tab).map((section) => (
                  <li
                    key={section.id}
                    data-organizer-section={section.id}
                    {...dropProps(section.id, ontoSection(tab, section), true)}
                    className={`rounded-md ${overClass(section.id)}`}
                  >
                    <div className="hover:bg-card-hover flex items-center gap-2 rounded-md py-1 pr-2 pl-9 text-sm">
                      {grip(section, false)}
                      {nameOf(section)}
                      {tilesToggle(section.id, section.name)}
                      {stylePicker(section)}
                      {tabPicker(section, tab.id)}
                      {goButton(section)}
                    </div>
                    {isOpen(section.id) && tileList(tilesOf(section, tab), 'pb-1 pl-15')}
                  </li>
                ))}
                {widgetsOf(tab).map((widget) =>
                  widgetRow(
                    widget,
                    'text-text-secondary flex items-center gap-2 py-1 pr-2 pl-15 text-sm'
                  )
                )}
                {creating === tab.id && <li className="py-1 pr-2 pl-15">{nameForm(tab.id)}</li>}
              </ul>
            )}
          </li>
        )
      })}
    </ul>
  )

  const board = (
    <div
      className="grid items-start gap-3"
      style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(200px, 1fr))' }}
      aria-label={t('views.board')}
    >
      {shownTabs.map((tab) => {
        const loose = tilesOf(tab, tab)
        return (
          <section
            key={tab.id}
            data-organizer-tab={tab.id}
            aria-label={tab.name}
            {...dropProps(tab.id, ontoTab(tab))}
            className={`border-card-border bg-card min-w-0 rounded-lg border p-2 ${overClass(tab.id)}`}
          >
            <h3 className="mb-2 flex items-center gap-1.5 text-sm font-semibold">
              {grip(tab, true)}
              {dot(tab.color)}
              <span className="min-w-0 flex-1 truncate">{tab.name}</span>
              <span className="text-text-muted text-xs font-normal tabular-nums">{total(tab)}</span>
            </h3>
            <ul className="space-y-1.5">
              {count(tab.id) > 0 && (!needle || loose.length > 0) && (
                <li
                  data-organizer-loose={tab.id}
                  {...dropProps(`loose:${tab.id}`, ontoLoose(tab), true)}
                  className={`border-card-border text-text-secondary rounded-md border border-dashed px-2 py-1 text-sm ${overClass(`loose:${tab.id}`)}`}
                >
                  <div className="flex items-center gap-2">
                    <span className="min-w-0 flex-1 truncate">{t('loose')}</span>
                    {tilesToggle(tab.id, t('looseOf', { name: tab.name }))}
                  </div>
                  {isOpen(tab.id) && tileList(loose, 'mt-1')}
                </li>
              )}
              {sectionsOf(tab).map((section) => (
                <li
                  key={section.id}
                  data-organizer-section={section.id}
                  {...startDrag({ kind: 'group', id: section.id, tab: false }, section.id)}
                  {...dropProps(section.id, ontoSection(tab, section), true)}
                  className={`border-card-border bg-background cursor-grab rounded-md border px-2 py-1 text-sm active:cursor-grabbing ${overClass(section.id)}`}
                >
                  <div className="flex items-center gap-1">
                    <span className="min-w-0 flex-1 truncate">{section.name}</span>
                    {goButton(section)}
                  </div>
                  <div className="mt-0.5 flex items-center gap-2">
                    <span className={tagClass}>
                      {tStyles(`${section.tile_style ?? 'cards'}.label`)}
                    </span>
                    <span className="flex-1" />
                    {tilesToggle(section.id, section.name)}
                  </div>
                  {isOpen(section.id) && tileList(tilesOf(section, tab), 'mt-1')}
                </li>
              ))}
              {widgetsOf(tab).map((widget) =>
                widgetRow(
                  widget,
                  'border-card-border text-text-secondary flex items-center gap-2 rounded-md border px-2 py-1 text-sm'
                )
              )}
              <li>{creating === tab.id ? nameForm(tab.id) : addSection(tab)}</li>
            </ul>
          </section>
        )
      })}
      {/* A section dropped here becomes a tab */}
      {dragged?.kind === 'group' && !dragged.tab && (
        <div
          {...dropProps('new-tab', (what) =>
            what.kind === 'group' ? planned(planTab(groups, parents, what.id)) : null
          )}
          className={`border-card-border text-text-muted grid min-h-20 place-items-center rounded-lg border border-dashed p-2 text-center text-xs ${overClass('new-tab')}`}
        >
          {t('newTab')}
        </div>
      )}
    </div>
  )

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/40 p-4 sm:p-8"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t('title')}
        className="bg-background border-card-border text-text-primary w-full max-w-6xl rounded-xl border p-4 shadow-xl"
      >
        <div className="mb-3 flex flex-wrap items-center gap-2">
          <h2 className="mr-auto text-base font-semibold">{t('title')}</h2>
          <input
            ref={filter}
            type="search"
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t('filter')}
            aria-label={t('filter')}
            className="border-card-border bg-card text-text-primary w-64 rounded-md border px-2 py-1 text-sm"
          />
          {creating === '' ? (
            nameForm('')
          ) : (
            <button
              type="button"
              className="border-card-border bg-card rounded-md border px-3 py-1 text-sm"
              onClick={() => setCreating('')}
            >
              {t('addTab')}
            </button>
          )}
          <div className="flex" role="group" aria-label={t('views.label')}>
            {(['list', 'board'] as const).map((name) => (
              <button
                key={name}
                type="button"
                aria-pressed={view === name}
                className={`border-card-border border px-3 py-1 text-sm first:rounded-l-md last:-ml-px last:rounded-r-md ${
                  view === name ? 'bg-primary border-primary text-white' : 'bg-card'
                }`}
                onClick={() => setView(name)}
              >
                {t(`views.${name}`)}
              </button>
            ))}
          </div>
          <button
            type="button"
            aria-label={t('close')}
            title={t('close')}
            className="text-text-muted hover:text-text-primary p-1"
            onClick={onClose}
          >
            <XMarkIcon className="h-5 w-5" />
          </button>
        </div>
        <p className="text-text-muted mb-3 text-xs">
          {t(view === 'list' ? 'hintList' : 'hintBoard')}
        </p>
        {/* The marked tiles, sent together to any tab or section */}
        {marked.length > 0 && (
          <div className="border-primary bg-primary/10 sticky top-0 z-10 mb-3 flex flex-wrap items-center gap-2 rounded-md border px-3 py-1.5 text-sm">
            <span>{t('picked', { count: marked.length })}</span>
            <select
              aria-label={t('sendTo')}
              className={fieldClass}
              value=""
              onChange={(event) => {
                if (event.target.value) sendTiles(marked, event.target.value)?.()
              }}
            >
              <option value="">{t('sendTo')}</option>
              {tree.tabs.map((tab) => (
                <optgroup key={tab.id} label={tab.name}>
                  <option value={tab.id}>{t('looseOf', { name: tab.name })}</option>
                  {tree.inside[tab.id].map((section) => (
                    <option key={section.id} value={section.id}>
                      {section.name}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
            <button type="button" className={fieldClass} onClick={() => setPicked([])}>
              {t('clear')}
            </button>
          </div>
        )}
        {nothing || (view === 'list' ? list : board)}
      </div>
    </div>
  )
}
