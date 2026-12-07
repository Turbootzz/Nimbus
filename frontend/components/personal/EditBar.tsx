'use client'

import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import Link from 'next/link'
import { useTranslations } from 'next-intl'
import {
  ArrowUturnLeftIcon,
  ArrowUturnRightIcon,
  CheckIcon,
  ChevronDownIcon,
  QuestionMarkCircleIcon,
} from '@heroicons/react/24/solid'
import type { Group } from '@/types'
import { TAB_BARS, type TabBar } from '@/lib/tab-bar'
import { setEditHelp, useEditHelp } from '@/lib/edit-help'
import { BACKDROPS, setBackdrop, useBackdrop } from '@/lib/group-backdrop'

interface EditBarProps {
  // The group on screen, and the tab it is or is inside of
  group?: Group
  tab?: Group
  addServiceHref: string
  onAddWidget: () => void
  // A new tab (opens the form of a group)
  onAddTab: () => void
  // A new section inside `tab`
  onAddSection: (name: string) => void
  onEditGroup: (group: Group) => void
  onDeleteGroup: (group: Group) => void
  // The free layout of the tab: off (with the way to start it), or on, and
  // then its controls arrive through the slots. Undefined when the group on
  // screen is a section (the layout belongs to its tab) or the view has none.
  layout?: { on: boolean; start: () => void }
  onOrganize: () => void
  // Opens the accounts the user signs in to their services with
  onAccounts: () => void
  tabBar: TabBar
  onTabBar: (bar: TabBar) => void
  onDone: () => void
  // The elements where the layout of the tab puts its own controls
  // (LayoutBoard slots): undo and redo, its settings, and what it adds
  historySlot: (el: HTMLElement | null) => void
  layoutSlot: (el: HTMLElement | null) => void
  addSlot: (el: HTMLElement | null) => void
}

const barButton =
  'border-card-border bg-card text-text-primary hover:bg-card-hover inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-sm transition-colors disabled:opacity-40'
const itemClass =
  'text-text-primary hover:bg-card-hover block w-full rounded px-2 py-1.5 text-left text-sm'
const headingClass =
  'text-text-muted px-2 pt-2 pb-1 text-[11px] font-semibold tracking-wider uppercase'

interface MenuProps {
  label: string
  // Gets the way to close the menu, for the items that end what it was opened for
  children: (close: () => void) => ReactNode
}

// A button that opens a panel under it. The panel stays in the page while
// closed, hidden: the layout of the tab draws its controls inside one.
function Menu({ label, children }: MenuProps) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const id = useId()
  useEffect(() => {
    if (!open) return
    const outside = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false)
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    window.addEventListener('pointerdown', outside)
    window.addEventListener('keydown', escape)
    return () => {
      window.removeEventListener('pointerdown', outside)
      window.removeEventListener('keydown', escape)
    }
  }, [open])
  return (
    <div ref={root} className="relative">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        className={`${barButton} ${open ? 'border-primary' : ''}`}
        onClick={() => setOpen((now) => !now)}
      >
        {label}
        <ChevronDownIcon className="h-3.5 w-3.5" aria-hidden="true" />
      </button>
      <div
        id={id}
        hidden={!open}
        className="border-card-border bg-card absolute top-full left-0 z-40 mt-1 w-64 rounded-lg border p-1.5 shadow-lg"
      >
        {children(() => setOpen(false))}
      </div>
    </div>
  )
}

interface SlotProps {
  place: (el: HTMLElement | null) => void
  // A press on a button drawn in it ends what the menu was opened for
  onPick?: () => void
}

// A place of a menu where the layout of the tab draws its own controls.
// They are drawn from another part of the page (a portal), so their clicks
// reach this element in the document but not through React: it listens there.
function Slot({ place, onPick }: SlotProps) {
  const ref = useRef<HTMLDivElement>(null)
  const pick = useRef(onPick)
  useEffect(() => {
    pick.current = onPick
  })
  useEffect(() => {
    const el = ref.current
    place(el)
    const onClick = (event: MouseEvent) => {
      if ((event.target as Element).closest('button')) pick.current?.()
    }
    el?.addEventListener('click', onClick)
    return () => {
      el?.removeEventListener('click', onClick)
      place(null)
    }
  }, [place])
  return <div ref={ref} className="layout-menu-slot" />
}

// Personal fork (docs/PERSONAL.md): everything edit mode offers, in one bar
// with three menus by what it acts on. Add: what can be created. This tab:
// the layout and the group of what is on screen. Dashboard: what concerns
// all the tabs. Undo, redo and Done are always in the same place.
export default function EditBar({
  group,
  tab,
  addServiceHref,
  onAddWidget,
  onAddTab,
  onAddSection,
  onEditGroup,
  onDeleteGroup,
  layout,
  onOrganize,
  onAccounts,
  tabBar,
  onTabBar,
  onDone,
  historySlot,
  layoutSlot,
  addSlot,
}: EditBarProps) {
  const t = useTranslations('personal.editBar')
  const tBar = useTranslations('personal.tabBar')
  const tBackdrop = useTranslations('personal.backdrop')
  const tAccounts = useTranslations('personal.accounts')
  const backdrop = useBackdrop()
  const tLayout = useTranslations('personal.layout')
  const [naming, setNaming] = useState(false)
  const isSection = !!group && !!tab && group.id !== tab.id
  const help = useEditHelp()
  // What can be done with the tiles on screen: on a free layout, or on the
  // grid of always. Starting a layout is only offered where there can be one.
  const tips = (
    layout?.on
      ? (['layoutMove', 'layoutSize', 'layoutMenu', 'layoutUndo'] as const)
      : layout
        ? (['gridMove', 'gridEdit', 'gridLayout', 'gridOrganize'] as const)
        : (['gridMove', 'gridEdit', 'gridOrganize'] as const)
  ).map((tip) => ({ tip, title: t(`help.${tip}Title`), text: t(`help.${tip}`) }))

  return (
    <>
      <div
        role="toolbar"
        aria-label={t('label')}
        // Above what follows it on the page: with blurred cards (Appearance)
        // every card is a layer of its own, and the menus of the bar open
        // over them
        className="glass-card border-card-border relative z-30 mb-4 flex flex-wrap items-center gap-2 rounded-lg border p-2"
      >
        <Menu label={t('add')}>
          {(close) => (
            <>
              <Link href={addServiceHref} className={itemClass} onClick={close}>
                {t('service')}
              </Link>
              <button
                type="button"
                className={itemClass}
                onClick={() => {
                  close()
                  onAddWidget()
                }}
              >
                {t('widget')}
              </button>
              {/* The note of a tab with a free layout */}
              <Slot place={addSlot} onPick={close} />
              {tab &&
                (naming ? (
                  <form
                    className="flex items-center gap-1 px-2 py-1"
                    onSubmit={(event) => {
                      event.preventDefault()
                      const name = new FormData(event.currentTarget).get('name')?.toString().trim()
                      if (name) onAddSection(name)
                      setNaming(false)
                      close()
                    }}
                  >
                    <input
                      ref={(el) => el?.focus()}
                      name="name"
                      maxLength={50}
                      aria-label={t('sectionName')}
                      placeholder={t('sectionName')}
                      className="border-card-border bg-card text-text-primary min-w-0 flex-1 rounded border px-1.5 py-1 text-sm"
                      onKeyDown={(event) => {
                        if (event.key === 'Escape') {
                          event.stopPropagation()
                          setNaming(false)
                        }
                      }}
                    />
                    <button type="submit" className={`${barButton} px-2 py-1`}>
                      {t('create')}
                    </button>
                  </form>
                ) : (
                  <button type="button" className={itemClass} onClick={() => setNaming(true)}>
                    {t('section', { name: tab.name })}
                  </button>
                ))}
              <button
                type="button"
                className={itemClass}
                onClick={() => {
                  close()
                  onAddTab()
                }}
              >
                {t('tab')}
              </button>
            </>
          )}
        </Menu>

        {/* Without a group on screen (a dashboard with none) there is nothing to offer */}
        {group && (
          <Menu label={t(isSection ? 'thisSection' : 'thisTab')}>
            {(close) => (
              <>
                {/* Nothing about the layout where there is none to have (the list view) */}
                {(layout || isSection) && <p className={headingClass}>{t('layout')}</p>}
                {!layout && isSection && (
                  <p className="text-text-muted px-2 pb-1 text-xs">{t('layoutOfTab')}</p>
                )}
                {layout && !layout.on && (
                  <button
                    type="button"
                    title={tLayout('startHint')}
                    className={itemClass}
                    onClick={() => {
                      close()
                      layout.start()
                    }}
                  >
                    {tLayout('start')}
                  </button>
                )}
                {/* Columns, row height, template, widgets as sections, and removing it */}
                <Slot place={layoutSlot} />
                <p className={headingClass}>{isSection ? t('sectionGroup') : t('tabGroup')}</p>
                <button
                  type="button"
                  className={itemClass}
                  onClick={() => {
                    close()
                    onEditGroup(group)
                  }}
                >
                  {t('editGroup')}
                </button>
                {!group.is_default && (
                  <button
                    type="button"
                    className={`${itemClass} text-error`}
                    onClick={() => {
                      close()
                      onDeleteGroup(group)
                    }}
                  >
                    {t('deleteGroup', { name: group.name })}
                  </button>
                )}
              </>
            )}
          </Menu>
        )}

        <Menu label={t('dashboard')}>
          {(close) => (
            <>
              <p className={headingClass}>{t('structure')}</p>
              <button
                type="button"
                className={itemClass}
                onClick={() => {
                  close()
                  onOrganize()
                }}
              >
                {t('organize')}
              </button>
              <button
                type="button"
                className={itemClass}
                onClick={() => {
                  close()
                  onAccounts()
                }}
              >
                {tAccounts('manage')}
              </button>
              <p className={headingClass} id="edit-bar-tabs">
                {tBar('label')}
              </p>
              <div role="radiogroup" aria-labelledby="edit-bar-tabs">
                {TAB_BARS.map((name) => (
                  <button
                    key={name}
                    type="button"
                    role="radio"
                    aria-checked={tabBar === name}
                    className={`${itemClass} flex items-center gap-2`}
                    onClick={() => onTabBar(name)}
                  >
                    <span
                      className={`h-2.5 w-2.5 rounded-full border ${
                        tabBar === name ? 'border-primary bg-primary' : 'border-card-border'
                      }`}
                      aria-hidden="true"
                    />
                    {tBar(name)}
                  </button>
                ))}
              </div>
              <p className={headingClass} id="edit-bar-backdrop">
                {tBackdrop('label')}
              </p>
              <div role="radiogroup" aria-labelledby="edit-bar-backdrop">
                {BACKDROPS.map((name) => (
                  <button
                    key={name}
                    type="button"
                    role="radio"
                    aria-checked={backdrop === name}
                    className={`${itemClass} flex items-center gap-2`}
                    onClick={() => setBackdrop(name)}
                  >
                    <span
                      className={`h-2.5 w-2.5 rounded-full border ${
                        backdrop === name ? 'border-primary bg-primary' : 'border-card-border'
                      }`}
                      aria-hidden="true"
                    />
                    {tBackdrop(name)}
                  </button>
                ))}
              </div>
              <p className="text-text-muted px-2 pb-1 text-xs">{tBackdrop('hint')}</p>
            </>
          )}
        </Menu>

        {/* Undo and redo are the layout's own; without one there is nothing to undo */}
        <div ref={historySlot} className="layout-history-slot flex items-center gap-2" />
        {!layout?.on && (
          <>
            <button type="button" className={barButton} disabled title={t('undoHint')}>
              <ArrowUturnLeftIcon className="h-3.5 w-3.5" aria-hidden="true" />
              {tLayout('toolbar.undo')}
            </button>
            <button type="button" className={barButton} disabled title={t('undoHint')}>
              <ArrowUturnRightIcon className="h-3.5 w-3.5" aria-hidden="true" />
              {tLayout('toolbar.redo')}
            </button>
          </>
        )}

        <button
          type="button"
          aria-pressed={help}
          aria-label={t('help.toggle')}
          title={t('help.toggle')}
          className={`${barButton} ml-auto px-2 ${help ? 'border-primary' : ''}`}
          onClick={() => setEditHelp(!help)}
        >
          <QuestionMarkCircleIcon className="h-4 w-4" aria-hidden="true" />
        </button>
        <button
          type="button"
          onClick={onDone}
          className="bg-success hover:bg-success/80 inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm font-medium text-white transition-colors"
        >
          <CheckIcon className="h-4 w-4" aria-hidden="true" />
          {t('done')}
        </button>
      </div>
      {help && (
        <div
          role="note"
          aria-label={t('help.label')}
          className="glass-card border-card-border mb-4 flex items-start gap-3 rounded-lg border px-4 py-3"
        >
          <ul className="text-text-secondary grid flex-1 gap-x-8 gap-y-1.5 text-sm sm:grid-cols-2">
            {tips.map(({ tip, title, text }) => (
              <li key={tip}>
                <span className="text-text-primary font-semibold">{title}</span> {text}
              </li>
            ))}
          </ul>
          <button
            type="button"
            className={`${barButton} shrink-0`}
            onClick={() => setEditHelp(false)}
          >
            {t('help.close')}
          </button>
        </div>
      )}
    </>
  )
}
