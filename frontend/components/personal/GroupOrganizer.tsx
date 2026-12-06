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

interface GroupOrganizerProps {
  groups: Group[]
  // Group ID -> the group it is inside
  parents: Record<string, string>
  // Tiles in each group, by group ID
  counts: Record<string, number>
  // Tab group ID -> its widgets that are sections of their own
  widgetSections: Record<string, WidgetSection[]>
  // A move: the new order of the groups and, maybe, a new parent for one
  onPlan: (plan: GroupPlan) => void
  onUpdate: (group: Group, change: { name?: string; tile_style?: TileStyle }) => void
  // Shows the group on the dashboard
  onGo: (group: Group) => void
  onClose: () => void
}

type View = 'list' | 'board'
interface Dragged {
  id: string
  // What it is now: a tab, or a section of one
  tab: boolean
}

const STYLES: TileStyle[] = ['cards', 'chips', ...PERSONAL_TILE_STYLES]
const fieldClass =
  'border-card-border bg-card text-text-primary rounded border px-1.5 py-0.5 text-xs disabled:opacity-40'
const tagClass = 'bg-card-hover text-text-secondary rounded-full px-2 text-[11px] whitespace-nowrap'
const widgetTagClass = 'rounded-full bg-gray-800 px-2 text-[11px] whitespace-nowrap text-gray-50'

// Personal fork (docs/PERSONAL.md): every tab and the sections inside it on
// one screen, as a list or as a board with a column per tab. Sections are
// renamed, restyled and moved to another tab from here, without opening
// each one. Moving is by dragging or, in the list, with the tab select of
// each row. What a move means is worked out in lib/organizer.ts.
export default function GroupOrganizer({
  groups,
  parents,
  counts,
  widgetSections,
  onPlan,
  onUpdate,
  onGo,
  onClose,
}: GroupOrganizerProps) {
  const t = useTranslations('personal.organizer')
  const tStyles = useTranslations('dashboard.groups.form.tileStyles')
  const [view, setView] = useState<View>('list')
  const [query, setQuery] = useState('')
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  const [renaming, setRenaming] = useState<string | null>(null)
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
  const needle = query.trim().toLowerCase()
  const matches = (text: string) => !needle || text.toLowerCase().includes(needle)
  // The sections of a tab the filter leaves; all of them when the tab itself matches
  const sectionsOf = (tab: Group) =>
    tree.inside[tab.id].filter((section) => matches(section.name) || matches(tab.name))
  const widgetsOf = (tab: Group) =>
    (widgetSections[tab.id] ?? []).filter((widget) => matches(widget.name) || matches(tab.name))
  const shownTabs = tree.tabs.filter(
    (tab) => !needle || matches(tab.name) || sectionsOf(tab).length > 0 || widgetsOf(tab).length > 0
  )
  const total = (tab: Group) =>
    (counts[tab.id] ?? 0) +
    tree.inside[tab.id].reduce((sum, section) => sum + (counts[section.id] ?? 0), 0)

  // Dragging. A target says what dropping the dragged group on it would do;
  // nothing to do means it does not take the drop.
  const dragProps = (group: Group, tab: boolean) => ({
    draggable: true,
    onDragStart: (event: DragEvent) => {
      event.stopPropagation()
      if (event.dataTransfer) {
        event.dataTransfer.effectAllowed = 'move'
        event.dataTransfer.setData('text/plain', group.id)
      }
      setDragged({ id: group.id, tab })
    },
    onDragEnd: () => {
      setDragged(null)
      setOver(null)
    },
  })
  const dropProps = (key: string, plan: (what: Dragged) => GroupPlan | null) => ({
    onDragOver: (event: DragEvent) => {
      if (!dragged || !plan(dragged)) return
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
      const change = dragged && plan(dragged)
      if (!change) return
      event.preventDefault()
      event.stopPropagation()
      setDragged(null)
      setOver(null)
      onPlan(change)
    },
  })
  // On a tab: another tab takes its place, a section goes inside it
  const ontoTab = (tab: Group) => (what: Dragged) =>
    what.tab
      ? planTab(groups, parents, what.id, tab.id)
      : planSection(groups, parents, what.id, tab.id)
  // On a section: a section goes before it
  const ontoSection = (tab: Group, section: Group) => (what: Dragged) =>
    what.tab ? null : planSection(groups, parents, what.id, tab.id, section.id)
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
      {...dragProps(group, tab)}
      title={t('move', { name: group.name })}
      className="text-text-muted cursor-grab active:cursor-grabbing"
    >
      <Bars3Icon className="h-4 w-4" />
    </span>
  )
  const widgetRow = (widget: WidgetSection, className: string) => (
    <li key={widget.key} className={className}>
      <span className="min-w-0 flex-1 truncate">{widget.name}</span>
      <span className={widgetTagClass}>{t('widget')}</span>
    </li>
  )
  const nothing = shownTabs.length === 0 && (
    <p className="text-text-muted p-3 text-sm">{t('nothing', { query: query.trim() })}</p>
  )

  const list = (
    <ul className="space-y-0.5" aria-label={t('views.list')}>
      {shownTabs.map((tab) => {
        const closed = !!folded[tab.id] && !needle
        const canNest = !tab.is_default && tree.inside[tab.id].length === 0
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
              {stylePicker(tab)}
              {canNest && tabPicker(tab, '')}
              {goButton(tab)}
            </div>
            {!closed && (
              <ul>
                {sectionsOf(tab).map((section) => (
                  <li
                    key={section.id}
                    data-organizer-section={section.id}
                    {...dropProps(section.id, ontoSection(tab, section))}
                    className={`hover:bg-card-hover flex items-center gap-2 rounded-md py-1 pr-2 pl-9 text-sm ${overClass(section.id)}`}
                  >
                    {grip(section, false)}
                    {nameOf(section)}
                    <span className="text-text-muted text-xs tabular-nums">
                      {counts[section.id] ?? 0}
                    </span>
                    {stylePicker(section)}
                    {tabPicker(section, tab.id)}
                    {goButton(section)}
                  </li>
                ))}
                {widgetsOf(tab).map((widget) =>
                  widgetRow(
                    widget,
                    'text-text-secondary flex items-center gap-2 py-1 pr-2 pl-15 text-sm'
                  )
                )}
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
      style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(190px, 1fr))' }}
      aria-label={t('views.board')}
    >
      {shownTabs.map((tab) => (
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
            {(counts[tab.id] ?? 0) > 0 && (
              <li className="border-card-border text-text-secondary flex items-center gap-2 rounded-md border border-dashed px-2 py-1 text-sm">
                <span className="min-w-0 flex-1 truncate">{t('loose')}</span>
                <span className="text-text-muted text-xs tabular-nums">{counts[tab.id]}</span>
              </li>
            )}
            {sectionsOf(tab).map((section) => (
              <li
                key={section.id}
                data-organizer-section={section.id}
                {...dragProps(section, false)}
                {...dropProps(section.id, ontoSection(tab, section))}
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
                  <span className="text-text-muted text-xs tabular-nums">
                    {counts[section.id] ?? 0}
                  </span>
                </div>
              </li>
            ))}
            {widgetsOf(tab).map((widget) =>
              widgetRow(
                widget,
                'border-card-border text-text-secondary flex items-center gap-2 rounded-md border px-2 py-1 text-sm'
              )
            )}
          </ul>
        </section>
      ))}
      {/* A section dropped here becomes a tab */}
      {dragged && !dragged.tab && (
        <div
          {...dropProps('new-tab', (what) => planTab(groups, parents, what.id))}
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
            className="border-card-border bg-card text-text-primary w-56 rounded-md border px-2 py-1 text-sm"
          />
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
        {nothing || (view === 'list' ? list : board)}
      </div>
    </div>
  )
}
