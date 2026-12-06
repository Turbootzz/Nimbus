'use client'

import { useRef, useEffect } from 'react'
import { useDroppable } from '@dnd-kit/core'
import {
  useSortable,
  SortableContext,
  horizontalListSortingStrategy,
  rectSortingStrategy,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import { useTranslations } from 'next-intl'
import { PlusIcon, PencilIcon, TrashIcon, EyeSlashIcon } from '@heroicons/react/24/outline'
import type { Group } from '@/types'
import ScrollArea from '@/components/ui/ScrollArea'
import type { TabBar } from '@/lib/tab-bar'

interface GroupTabsProps {
  groups: Group[]
  selectedGroupId: string | null
  onSelectGroup: (groupId: string | null) => void
  onCreateGroup: () => void
  onEditGroup: (group: Group) => void
  onDeleteGroup: (group: Group) => void
  isEditMode: boolean
  isDraggingService?: boolean
  isDraggingTab?: boolean
  // Personal fork (docs/PERSONAL.md): how the tabs are laid out. row is one
  // line that scrolls, as upstream; wrap takes the lines it needs; side is a
  // list, for a column beside the tiles (it wraps too while the screen is
  // narrow).
  variant?: TabBar
  // Tiles of each tab, shown beside its name in wrap and side
  counts?: Record<string, number>
}

// Sortable + Droppable tab component
// - Sortable: allows reordering tabs in edit mode
// - Droppable: accepts service drops to move services between groups
function SortableDroppableTab({
  group,
  isSelected,
  isEditMode,
  isDraggingService,
  isDraggingTab,
  onSelect,
  onEdit,
  onDelete,
  variant,
  count,
}: {
  group: Group
  variant: TabBar
  count?: number
  isSelected: boolean
  isEditMode: boolean
  isDraggingService?: boolean
  isDraggingTab?: boolean
  onSelect: () => void
  onEdit: () => void
  onDelete: () => void
}) {
  const t = useTranslations('dashboard.groups')
  // Sortable hook for tab reordering (only in edit mode)
  const {
    attributes,
    listeners,
    setNodeRef: setSortableRef,
    transform,
    transition,
    isDragging,
  } = useSortable({
    id: group.id,
    disabled: !isEditMode,
  })

  // Droppable hook for receiving service drops (group- prefix to distinguish)
  const { setNodeRef: setDroppableRef, isOver } = useDroppable({
    id: `group-${group.id}`,
    data: { type: 'group', groupId: group.id },
  })

  // Combine refs for both sortable and droppable
  const setNodeRef = (node: HTMLElement | null) => {
    setSortableRef(node)
    setDroppableRef(node)
  }

  // Apply transform for tab dragging
  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
    opacity: isDragging ? 0.5 : 1,
  }

  // Show drop indicator when a service (not a tab) is being dragged over this tab
  const showDropIndicator = isDraggingService && !isDraggingTab && isOver

  // Handle keyboard navigation for accessibility
  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      onSelect()
    }
  }

  return (
    <div
      ref={setNodeRef}
      style={style}
      {...(isEditMode ? { ...attributes, ...listeners } : {})}
      role="tab"
      tabIndex={0}
      aria-selected={isSelected}
      data-group-id={group.id}
      className={`group relative flex shrink-0 items-center gap-2 px-3 py-2 whitespace-nowrap transition-colors sm:px-4 ${
        variant === 'row'
          ? `rounded-t-lg ${isSelected ? 'bg-card border-card-border border-b-card border-t border-r border-l' : ''}`
          : `rounded-lg border ${isSelected ? 'bg-card border-primary' : 'border-transparent'} ${
              variant === 'side' ? 'lg:w-full lg:shrink' : ''
            }`
      } ${
        isSelected
          ? ''
          : 'bg-card-hover/50 hover:bg-card-hover wallpaper-surface wallpaper:hover:bg-card-hover'
      } ${showDropIndicator ? 'ring-primary ring-2' : ''} ${isDragging ? 'z-50' : ''} cursor-pointer`}
      onClick={onSelect}
      onKeyDown={handleKeyDown}
    >
      {/* Color indicator */}
      <div className="h-3 w-3 shrink-0 rounded-full" style={{ backgroundColor: group.color }} />

      {/* Group name */}
      <span
        className={`text-sm font-medium ${isSelected ? 'text-text-primary' : 'text-text-secondary'} ${
          variant === 'side' ? 'lg:min-w-0 lg:flex-1 lg:truncate' : ''
        }`}
      >
        {group.name}
      </span>
      {/* Beside the name, not part of it: the tab is still called as its group */}
      {variant !== 'row' && count !== undefined && (
        <span className="text-text-muted text-xs tabular-nums" aria-hidden="true">
          {count}
        </span>
      )}

      {/* Monitoring disabled indicator */}
      {!group.monitoring_enabled && (
        <EyeSlashIcon
          className="text-text-muted h-3.5 w-3.5 shrink-0"
          title={t('monitoringDisabled')}
        />
      )}

      {/* Edit/delete buttons in edit mode */}
      {isEditMode && (
        <div className="ml-2 flex items-center gap-1">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation()
              onEdit()
            }}
            className="text-text-muted hover:text-primary p-1 transition-colors"
            title={t('tabs.edit')}
          >
            <PencilIcon className="h-3.5 w-3.5" />
          </button>
          {!group.is_default && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                onDelete()
              }}
              className="text-text-muted hover:text-error p-1 transition-colors"
              title={t('tabs.delete')}
            >
              <TrashIcon className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      )}
    </div>
  )
}

export default function GroupTabs({
  groups,
  selectedGroupId,
  onSelectGroup,
  onCreateGroup,
  onEditGroup,
  onDeleteGroup,
  isEditMode,
  isDraggingService,
  isDraggingTab,
  variant = 'row',
  counts,
}: GroupTabsProps) {
  const t = useTranslations('dashboard.groups')
  const scrollRef = useRef<HTMLDivElement>(null)

  // Scroll selected tab into view
  useEffect(() => {
    if (selectedGroupId && scrollRef.current) {
      const selectedTab = scrollRef.current.querySelector(`[data-group-id="${selectedGroupId}"]`)
      if (selectedTab) {
        selectedTab.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'center' })
      }
    }
  }, [selectedGroupId])

  if (groups.length === 0) {
    return null
  }

  const tabs = (
    <SortableContext
      items={groups.map((g) => g.id)}
      strategy={variant === 'row' ? horizontalListSortingStrategy : rectSortingStrategy}
    >
      {groups.map((group) => (
        <SortableDroppableTab
          key={group.id}
          group={group}
          variant={variant}
          count={counts?.[group.id]}
          isSelected={selectedGroupId === group.id}
          isEditMode={isEditMode}
          isDraggingService={isDraggingService}
          isDraggingTab={isDraggingTab}
          onSelect={() => onSelectGroup(group.id)}
          onEdit={() => onEditGroup(group)}
          onDelete={() => onDeleteGroup(group)}
        />
      ))}
    </SortableContext>
  )

  // Personal fork: every tab on screen, on as many lines as they need, or
  // as a list when there is a column for it
  if (variant !== 'row') {
    return (
      <div
        ref={scrollRef}
        data-tab-bar={variant}
        className={`flex flex-wrap items-center gap-1.5 ${
          variant === 'side' ? 'lg:flex-col lg:flex-nowrap lg:items-stretch' : ''
        }`}
      >
        {tabs}
        {isEditMode && (
          <button
            type="button"
            onClick={onCreateGroup}
            className="text-text-muted hover:text-primary hover:bg-card-hover wallpaper-surface wallpaper:hover:bg-card-hover flex shrink-0 items-center gap-1 rounded-lg px-3 py-2 transition-colors"
            title={t('tabs.addNew')}
          >
            <PlusIcon className="h-4 w-4" />
            <span className="text-sm">{t('tabs.add')}</span>
          </button>
        )}
      </div>
    )
  }

  return (
    // The tabs scroll without a bar, which would sit between them and their
    // baseline; Add stays outside the scroll, so it is never cut off
    <div className="border-card-border -mx-4 flex items-end gap-1 border-b px-4 sm:mx-0 sm:px-0">
      <ScrollArea
        ref={scrollRef}
        orientation="horizontal"
        hideScrollbar
        className="flex min-w-0 items-end gap-1"
      >
        {tabs}
      </ScrollArea>

      {isEditMode && (
        <button
          type="button"
          onClick={onCreateGroup}
          className="text-text-muted hover:text-primary hover:bg-card-hover wallpaper-surface wallpaper:hover:bg-card-hover flex shrink-0 items-center gap-1 rounded-t-lg px-3 py-2 transition-colors"
          title={t('tabs.addNew')}
        >
          <PlusIcon className="h-4 w-4" />
          <span className="text-sm">{t('tabs.add')}</span>
        </button>
      )}
    </div>
  )
}
