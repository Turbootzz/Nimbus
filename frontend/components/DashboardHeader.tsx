'use client'

import Link from 'next/link'
import { useTranslations } from 'next-intl'
import {
  PlusIcon,
  PencilIcon,
  CheckIcon,
  Squares2X2Icon,
  LockClosedIcon,
} from '@heroicons/react/24/outline'
import type { Group } from '@/types'
import GroupTabs from '@/components/GroupTabs'
import type { TabBar } from '@/lib/tab-bar'

interface DashboardHeaderProps {
  groups: Group[]
  selectedGroupId: string | null
  onSelectGroup: (groupId: string | null) => void
  onCreateGroup: () => void
  onEditGroup: (group: Group) => void
  onDeleteGroup: (group: Group) => void
  isEditMode: boolean
  onToggleEditMode: () => void
  enableServiceGrouping: boolean
  activeId: string | null
  isDraggingTab: boolean
  addServiceHref: string
  onAddWidget: () => void
  // The dashboard is locked by a config file, shared by someone else or in
  // a kiosk: no edit or add buttons, but readOnlyNote (none when null, the
  // config file note when undefined)
  readOnly?: boolean
  readOnlyNote?: string | null
  // Personal fork: how the tabs are laid out, and the tiles of each
  tabBar?: TabBar
  tabCounts?: Record<string, number>
  // Edit mode: the groups inside the open tab, and that tab
  tabSections?: Group[]
  openTabId?: string | null
  // Edit mode with the edit bar: Done and the add buttons are in it, and
  // the tabs carry no buttons
  editBar?: boolean
}

export default function DashboardHeader({
  groups,
  selectedGroupId,
  onSelectGroup,
  onCreateGroup,
  onEditGroup,
  onDeleteGroup,
  isEditMode,
  onToggleEditMode,
  enableServiceGrouping,
  activeId,
  isDraggingTab,
  addServiceHref,
  onAddWidget,
  readOnly = false,
  readOnlyNote,
  tabBar,
  tabCounts,
  tabSections,
  openTabId,
  editBar = false,
}: DashboardHeaderProps) {
  const t = useTranslations('dashboard.header')
  const note = readOnlyNote === undefined ? t('readOnlyConfig') : readOnlyNote
  return (
    <div className="mb-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0 flex-1">
        {enableServiceGrouping && groups.length > 0 && (
          <GroupTabs
            groups={groups}
            selectedGroupId={selectedGroupId}
            onSelectGroup={onSelectGroup}
            onCreateGroup={onCreateGroup}
            onEditGroup={onEditGroup}
            onDeleteGroup={onDeleteGroup}
            isEditMode={isEditMode}
            isDraggingService={!!activeId && !isDraggingTab}
            isDraggingTab={isDraggingTab}
            variant={tabBar}
            counts={tabCounts}
            subgroups={tabSections}
            openGroupId={openTabId}
            plain={editBar}
          />
        )}
      </div>

      {editBar ? null : readOnly ? (
        note && (
          <p className="text-text-muted wallpaper-panel inline-flex shrink-0 items-center gap-2 text-sm">
            <LockClosedIcon className="h-4 w-4" aria-hidden="true" />
            {note}
          </p>
        )
      ) : (
        <div className="flex shrink-0 items-center gap-2">
          {isEditMode ? (
            <button
              onClick={onToggleEditMode}
              className="bg-success hover:bg-success/80 inline-flex items-center rounded-md px-3 py-2 text-sm font-medium text-white transition-colors sm:px-4"
            >
              <CheckIcon className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">{t('done')}</span>
            </button>
          ) : (
            <button
              onClick={onToggleEditMode}
              className="border-card-border text-text-primary hover:bg-card-hover wallpaper-surface wallpaper:hover:bg-card-hover inline-flex items-center rounded-md border px-3 py-2 text-sm font-medium transition-colors sm:px-4"
            >
              <PencilIcon className="h-4 w-4 sm:mr-2" />
              <span className="hidden sm:inline">{t('edit')}</span>
            </button>
          )}
          <button
            onClick={onAddWidget}
            className="border-card-border text-text-primary hover:bg-card-hover wallpaper-surface wallpaper:hover:bg-card-hover inline-flex items-center rounded-md border px-3 py-2 text-sm font-medium transition-colors sm:px-4"
          >
            <Squares2X2Icon className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline">{t('addWidget')}</span>
          </button>
          <Link
            href={addServiceHref}
            className="bg-primary hover:bg-primary-hover inline-flex items-center rounded-md px-3 py-2 text-sm font-medium text-white transition-colors sm:px-4"
          >
            <PlusIcon className="h-4 w-4 sm:mr-2" />
            <span className="hidden sm:inline">{t('addService')}</span>
          </Link>
        </div>
      )}
    </div>
  )
}
