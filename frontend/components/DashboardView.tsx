'use client'

import { useState, useEffect, useMemo, useCallback, useRef, type ReactNode } from 'react'
import { ServerIcon, PlusIcon } from '@heroicons/react/24/outline'
import Link from 'next/link'
import { useRouter } from 'next/navigation'
import { useTranslations } from 'next-intl'
import {
  DndContext,
  DragEndEvent,
  DragStartEvent,
  DragOverlay,
  PointerSensor,
  TouchSensor,
  useSensor,
  useSensors,
} from '@dnd-kit/core'
import { arrayMove, SortableContext, rectSortingStrategy } from '@dnd-kit/sortable'
import { api } from '@/lib/api'
import { mergeHealthData, mergeServicesHealth, shouldSkipPoll } from '@/lib/polling'
import { snapshotKey, useDashboardStream } from '@/hooks/useDashboardStream'
import { kpisForIntegration } from '@/lib/kpis'
import { useIntegrations } from '@/hooks/useIntegrations'
import type {
  Board,
  BoardIntegration,
  Service,
  CardSize,
  Group,
  GroupUpdateRequest,
  ServiceStatusEvent,
  Tile,
  TileStyle,
  WeatherPayload,
  Widget,
  WidgetTypeMeta,
} from '@/types'
import { useTheme } from '@/contexts/ThemeContext'
import { useLayoutMode } from '@/lib/layout-store'
import {
  setBoardOnScreen,
  setBoardReadOnly,
  setEditMode,
  setTopBarWeather,
  toggleEditMode,
  useEditMode,
} from '@/lib/dashboard-store'
import { refreshBoards, useBoards } from '@/hooks/useBoards'
import { useKiosk } from '@/hooks/useKiosk'
import { BOARD_NOT_FOUND, boardHref, defaultBoard, getLastBoard, homeRedirect } from '@/lib/boards'
import StatusStrip from '@/components/StatusStrip'
import DiscoveredTray from '@/components/DiscoveredTray'
import ServiceCard from '@/components/ServiceCard'
import ServiceChip from '@/components/ServiceChip'
import ServiceListItem from '@/components/ServiceListItem'
import GroupForm from '@/components/GroupForm'
import DashboardHeader from '@/components/DashboardHeader'
import DashboardStats from '@/components/DashboardStats'
import GroupSections from '@/components/GroupSections'
import GroupTabs from '@/components/GroupTabs'
import GroupOrganizer, {
  type OrganizerTile,
  type WidgetSection,
} from '@/components/personal/GroupOrganizer'
import EditBar from '@/components/personal/EditBar'
import LayoutBoard, { boardSectionAt } from '@/components/personal/LayoutBoard'
import LayoutCard from '@/components/personal/LayoutCard'
import { StyledTile } from '@/components/personal/StyledTiles'
import SubgroupSections from '@/components/personal/SubgroupSections'
import { newLayout } from '@/lib/layout'
import type { GroupPlan } from '@/lib/organizer'
import { setTabBar, useTabBar } from '@/lib/tab-bar'
import GroupBackdrop from '@/components/personal/GroupBackdrop'
import LoginAccountsDialog from '@/components/personal/LoginAccountsDialog'
import {
  groupTabs,
  loadPersonalData,
  personalApi,
  saveLayout,
  showGroupParent,
  usePersonalData,
} from '@/lib/personal'
import { groupColor } from '@/lib/tile-styles'
import ServicesGrid from '@/components/ServicesGrid'
import WidgetCard from '@/components/widgets/WidgetCard'
import WidgetModal from '@/components/widgets/WidgetModal'
import ServiceModal from '@/components/ServiceModal'
import ConfirmDialog from '@/components/ui/ConfirmDialog'
import { useConfigFile } from '@/hooks/useConfigFile'
import { canEdit } from '@/lib/config-file'
import { isServiceEffectivelyMonitored } from '@/lib/monitoring'
import { createCollisionDetection } from '@/lib/tile-collision'
import {
  GROUP_DROP_PREFIX,
  filterTilesByGroup,
  groupTilesBySection,
  mergeTiles,
  moveTile,
  reorderTiles,
  resolveGroupDisplay,
  sortableOrder,
  splitTiles,
  tileGroupId,
  tileKey,
  tileStyleOf,
  toTilePositions,
  undoMove,
  withGroup,
} from '@/lib/tiles'

function toStringId(id: string | number): string {
  return typeof id === 'string' ? id : String(id)
}

// The spinner of a board that is loading
export function DashboardLoading() {
  const t = useTranslations('dashboard.view')
  return (
    <div className="flex min-h-96 items-center justify-center">
      <div className="wallpaper-panel text-center">
        <div className="border-primary mx-auto mb-4 h-12 w-12 animate-spin rounded-full border-t-2 border-b-2"></div>
        <p className="text-text-secondary">{t('loading')}</p>
      </div>
    </div>
  )
}

// A kiosk refetches everything this often, quietly
const KIOSK_REFRESH_MS = 5 * 60 * 1000

interface DashboardViewProps {
  // The board to show; the user's default board (/dashboard) when undefined.
  // Mount one view per board (key it by board ID).
  board?: Board
}

// One board: its tiles, groups and live data, editable when it is the
// user's own. /dashboard and /board/<slug> both show it.
export default function DashboardView({ board }: DashboardViewProps) {
  const t = useTranslations('dashboard.view')
  const {
    openInNewTab,
    enableCardResizing,
    enableServiceGrouping,
    cardScale,
    viewMode,
    statusStrip,
    groupDisplay,
    glass,
    loading: preferencesLoading,
  } = useTheme()
  const layoutMode = useLayoutMode()
  const router = useRouter()
  const kiosk = useKiosk()
  // The default board is read without a board ID, exactly as before boards
  // existed (and as the offline cache stores it)
  const boardId = board && !(board.owned && board.is_default) ? board.id : undefined
  const viewer = !!board && !board.owned
  const [services, setServices] = useState<Service[]>([])
  const [widgets, setWidgets] = useState<Widget[]>([])
  // Reordering saves every tile, so it waits until widgets are loaded
  const [widgetsLoaded, setWidgetsLoaded] = useState(false)
  const [widgetTypes, setWidgetTypes] = useState<WidgetTypeMeta[]>([])
  const [groups, setGroups] = useState<Group[]>([])
  const [selectedGroupId, setSelectedGroupId] = useState<string | null>(null)
  const [isLoading, setIsLoading] = useState(true)
  // Shared with the canvas top bar, whose user menu also toggles it
  // A dashboard locked by a config file, a board someone else shares and a
  // kiosk never enter edit mode, which is what shows every edit, delete,
  // add-group and drag control; nor does a board whose config file status
  // has not loaded
  const configFile = useConfigFile()
  const readOnly = !canEdit(configFile) || viewer || kiosk
  const editModeOn = useEditMode()
  const isEditMode = editModeOn && !readOnly
  useEffect(() => setBoardReadOnly(readOnly), [readOnly])
  useEffect(() => setBoardOnScreen(board?.id ?? ''), [board?.id])
  const [activeId, setActiveId] = useState<string | null>(null)
  const [resizingId, setResizingId] = useState<string | null>(null)
  const [isDraggingTab, setIsDraggingTab] = useState(false)

  // Track last fetch time for polling coordination
  const lastPollTime = useRef<number>(Date.now())

  // Group form modal state
  const [showGroupForm, setShowGroupForm] = useState(false)
  const [editingGroup, setEditingGroup] = useState<Group | null>(null)
  const [groupFormLoading, setGroupFormLoading] = useState(false)

  // Delete confirmation state
  const [deletingGroup, setDeletingGroup] = useState<Group | null>(null)
  const [deleteGroupServices, setDeleteGroupServices] = useState(false)

  // Widget modal: open for a new widget, or for editing an existing one
  const [showWidgetModal, setShowWidgetModal] = useState(false)
  const [editingWidget, setEditingWidget] = useState<Widget | null>(null)
  const [deletingWidget, setDeletingWidget] = useState<Widget | null>(null)

  // Service being edited in the modal
  const [editingService, setEditingService] = useState<Service | null>(null)

  // Services and widgets in one grid, ordered by their shared positions
  const tiles = useMemo(() => mergeTiles(services, widgets), [services, widgets])

  // Sections stack every group on the page; tabs show one group at a time
  const sectioned =
    enableServiceGrouping &&
    groups.length > 0 &&
    resolveGroupDisplay(groupDisplay, layoutMode) === 'sections'
  const tabbed = enableServiceGrouping && !sectioned

  // Personal fork (docs/PERSONAL.md): outside edit mode, a group that sits
  // inside another one has no tab of its own; the tab of its parent shows
  // it under a heading. Edit mode keeps one tab per group, as upstream.
  const { groupParents, layouts } = usePersonalData()
  const tabTree = useMemo(
    () => groupTabs(groups, tabbed && !isEditMode ? groupParents : {}),
    [groups, tabbed, isEditMode, groupParents]
  )
  const shownGroupId = selectedGroupId
    ? (tabTree.tabOf[selectedGroupId] ?? selectedGroupId)
    : selectedGroupId
  const shownGroup = groups.find((g) => g.id === shownGroupId)
  const subgroups = useMemo(
    () => (shownGroupId ? (tabTree.inside[shownGroupId] ?? []) : []),
    [tabTree, shownGroupId]
  )

  // Tiles of the selected group, with those of the groups inside it; the
  // default group also shows ungrouped tiles (backwards compat). Sections,
  // and no grouping, show everything.
  const filteredTiles = useMemo(() => {
    if (!tabbed) return tiles
    const own = filterTilesByGroup(tiles, shownGroupId, groups)
    if (subgroups.length === 0) return own
    const shown = new Set(own)
    const inside = new Set(subgroups.map((g) => g.id))
    return tiles.filter((tile) => shown.has(tile) || inside.has(tileGroupId(tile) ?? ''))
  }, [tiles, shownGroupId, tabbed, groups, subgroups])

  // Personal fork (docs/PERSONAL.md): a tab with a free layout shows on a
  // LayoutBoard, with the groups inside it, in edit mode too. The layout
  // belongs to the group of the tab, so a group inside another has none.
  const nestedTree = useMemo(
    () => groupTabs(groups, tabbed ? groupParents : {}),
    [groups, tabbed, groupParents]
  )
  const layoutGroup =
    tabbed && viewMode === 'grid' && shownGroup && nestedTree.tabOf[shownGroup.id] === shownGroup.id
      ? shownGroup
      : undefined
  const tabLayout = layoutGroup ? layouts[layoutGroup.id] : undefined
  const layoutSubgroups = useMemo(
    () => (layoutGroup ? (nestedTree.inside[layoutGroup.id] ?? []) : []),
    [nestedTree, layoutGroup]
  )
  const layoutTiles = useMemo(() => {
    if (!layoutGroup || !tabLayout) return []
    const own = new Set(filterTilesByGroup(tiles, layoutGroup.id, groups))
    const inside = new Set(layoutSubgroups.map((g) => g.id))
    return tiles.filter((tile) => own.has(tile) || inside.has(tileGroupId(tile) ?? ''))
  }, [tiles, groups, layoutGroup, tabLayout, layoutSubgroups])

  // Where a tile of the layout can be sent outside its tab: every other tab,
  // with the groups inside it
  const layoutDestinations = useMemo(
    () =>
      layoutGroup && tabLayout
        ? nestedTree.tabs
            .filter((tab) => tab.id !== layoutGroup.id)
            .map((tab) => ({
              label: tab.name,
              options: [tab, ...(nestedTree.inside[tab.id] ?? [])].map((g) => ({
                id: g.id,
                name: g.id === tab.id ? g.name : `${tab.name} › ${g.name}`,
              })),
            }))
        : [],
    [nestedTree, layoutGroup, tabLayout]
  )
  // The section of the layout a tile dragged by the dashboard is over (the
  // tiles of sections with a style of their own), and where the pointer is
  const [boardDropOver, setBoardDropOver] = useState<string | null>(null)
  const dragPointer = useRef<{ x: number; y: number } | null>(null)

  // Personal fork: every tab on screen, on several lines or in a column
  // beside the tiles, with the tiles each one holds
  const tabBar = useTabBar()
  const tabCounts = useMemo(() => {
    const counts: Record<string, number> = {}
    const fallback = groups.find((g) => g.is_default)?.id
    for (const tile of tiles) {
      const groupId = tileGroupId(tile) || fallback
      const tabId = groupId && (tabTree.tabOf[groupId] ?? groupId)
      if (tabId) counts[tabId] = (counts[tabId] ?? 0) + 1
    }
    return counts
  }, [tiles, groups, tabTree])

  // Personal fork: in edit mode every group has a tab, and with many groups
  // inside groups they are too many to tell apart. Off the one line of
  // upstream, the bar shows the groups that are tabs of their own and, apart,
  // the groups inside the open one.
  const twoLevels = isEditMode && tabBar !== 'row'
  const barTabs = twoLevels ? nestedTree.tabs : tabTree.tabs
  const openTabId =
    twoLevels && shownGroupId ? (nestedTree.tabOf[shownGroupId] ?? shownGroupId) : null
  const barSections = openTabId ? nestedTree.inside[openTabId] : undefined

  // Personal fork: where the layout of the tab draws its controls in the edit bar
  const [historySlot, setHistorySlot] = useState<HTMLElement | null>(null)
  const [layoutSlot, setLayoutSlot] = useState<HTMLElement | null>(null)
  const [addSlot, setAddSlot] = useState<HTMLElement | null>(null)
  const layoutSlots = useMemo(
    () => ({ history: historySlot, layout: layoutSlot, add: addSlot }),
    [historySlot, layoutSlot, addSlot]
  )
  // In edit mode with tabs, one bar (EditBar) holds what was spread over the
  // header, the tabs and the toolbar of the layout
  const usesEditBar = isEditMode && tabbed && !readOnly

  // Personal fork: the organizer lists every tab with its sections
  const [organizing, setOrganizing] = useState(false)
  const closeOrganizer = useCallback(() => setOrganizing(false), [])
  // Personal fork: the accounts the user signs in to their services with
  const [accountsOpen, setAccountsOpen] = useState(false)
  const organizerData = useMemo(() => {
    const byGroup: Record<string, OrganizerTile[]> = {}
    const widgetSections: Record<string, WidgetSection[]> = {}
    if (!organizing) return { byGroup, widgetSections }
    const fallback = groups.find((g) => g.is_default)?.id
    for (const tile of tiles) {
      // The default group holds the tiles without a group
      const groupId = tileGroupId(tile) || fallback
      if (!groupId) continue
      const key = tileKey(tile)
      const name =
        tile.kind === 'service' ? tile.service.name : tile.widget.title || tile.widget.type
      ;(byGroup[groupId] ??= []).push({
        key,
        name,
        ...(tile.kind === 'widget' && { widget: true }),
      })
      const tabId = nestedTree.tabOf[groupId]
      if (tile.kind === 'widget' && tabId && layouts[tabId]?.widgetSections) {
        ;(widgetSections[tabId] ??= []).push({ key, name })
      }
    }
    return { byGroup, widgetSections }
  }, [organizing, tiles, groups, nestedTree, layouts])

  const filteredServices = useMemo(
    () => filteredTiles.flatMap((t) => (t.kind === 'service' ? [t.service] : [])),
    [filteredTiles]
  )

  // Tiles that can be dragged: list view only shows services
  const sortableTiles = useMemo(
    () => (viewMode === 'list' ? filteredTiles.filter((t) => t.kind === 'service') : filteredTiles),
    [filteredTiles, viewMode]
  )

  const sections = useMemo(
    () => (sectioned ? groupTilesBySection(filteredTiles, groups) : []),
    [sectioned, filteredTiles, groups]
  )
  // Sections with only the tiles that can be dragged, for drops
  const sortableSections = useMemo(
    () => (sectioned ? groupTilesBySection(sortableTiles, groups) : []),
    [sectioned, sortableTiles, groups]
  )

  const widgetTypeMap = useMemo(
    () => Object.fromEntries(widgetTypes.map((t) => [t.type, t])),
    [widgetTypes]
  )

  // Create a map of group IDs to their monitoring status
  const groupMonitoringMap = useMemo(() => {
    const map = new Map<string, boolean>()
    groups.forEach((g) => {
      map.set(g.id, g.monitoring_enabled)
    })
    return map
  }, [groups])

  // Only effectively monitored services count (both service and group flag on)
  const monitoredOnly = useCallback(
    (list: Service[]) => list.filter((s) => isServiceEffectivelyMonitored(s, groupMonitoringMap)),
    [groupMonitoringMap]
  )

  // Up and down across all groups, for the status strip pill
  const allStatuses = useMemo(() => {
    const monitored = monitoredOnly(services)
    return {
      up: monitored.filter((s) => s.status === 'online').length,
      down: monitored.filter((s) => s.status === 'offline').length,
    }
  }, [services, monitoredOnly])

  // Calculate stats from filtered services using useMemo for efficiency
  // Only count monitored services for online/offline/response stats
  const stats = useMemo(() => {
    const servicesToCount = enableServiceGrouping ? filteredServices : services
    const monitoredServices = monitoredOnly(servicesToCount)

    const online = monitoredServices.filter((s) => s.status === 'online').length
    const offline = monitoredServices.filter((s) => s.status === 'offline').length
    const responseTimes = monitoredServices
      .filter(
        (s) => s.status === 'online' && s.response_time !== undefined && s.response_time !== null
      )
      .map((s) => s.response_time as number)
    const avgResponseTime =
      responseTimes.length > 0
        ? Math.round(responseTimes.reduce((a, b) => a + b, 0) / responseTimes.length)
        : 0

    return {
      total: servicesToCount.length,
      online,
      offline,
      avgResponseTime,
    }
  }, [services, filteredServices, enableServiceGrouping, monitoredOnly])

  // Memoize active tile for drag overlay
  const activeTile = useMemo(
    () => (activeId ? tiles.find((t) => tileKey(t) === activeId) : null),
    [activeId, tiles]
  )

  // Create collision detection that handles both tab and service drags
  const groupIds = useMemo(() => groups.map((g) => g.id), [groups])
  const collisionDetection = useMemo(() => {
    const sectionOfTile = sectioned
      ? new Map(sortableSections.flatMap((s) => s.tiles.map((t) => [tileKey(t), s.group.id])))
      : undefined
    return createCollisionDetection(isDraggingTab, groupIds, sectionOfTile)
  }, [isDraggingTab, groupIds, sectioned, sortableSections])

  // DnD sensors for mouse and touch
  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: 8 },
    }),
    useSensor(TouchSensor, {
      activationConstraint: { delay: 150, tolerance: 5 },
    })
  )

  // Every board remembers its own group
  const groupKey = boardId ? `selectedGroupId:${boardId}` : 'selectedGroupId'

  // Load selected group from localStorage
  useEffect(() => {
    const saved = localStorage.getItem(groupKey)
    if (saved) {
      setSelectedGroupId(saved)
    }
  }, [groupKey])

  // Save selected group to localStorage
  useEffect(() => {
    if (selectedGroupId) {
      localStorage.setItem(groupKey, selectedGroupId)
    } else {
      localStorage.removeItem(groupKey)
    }
  }, [selectedGroupId, groupKey])

  // Fetch services and groups
  useEffect(() => {
    fetchData()
  }, [])

  // A kiosk refetches now and then, quietly. Keyed on kiosk: a hydrated page
  // learns it is one only after its first render.
  useEffect(() => {
    if (!kiosk) return
    const timer = setInterval(() => fetchData(true), KIOSK_REFRESH_MS)
    return () => clearInterval(timer)
  }, [kiosk])

  // Live updates: health checks and widget data arrive over SSE; while the
  // stream is down the hook falls back to polling every 30 seconds
  const resyncServices = useCallback(async () => {
    // Skip if we just did a full fetch (within last 5 seconds)
    if (shouldSkipPoll(lastPollTime.current)) return
    try {
      const response = await api.getServices(boardId)
      if (response.data) {
        // Only update status and response_time to avoid disrupting UI state
        setServices((prev) => mergeServicesHealth(prev, response.data!))
      } else if (response.error?.message === BOARD_NOT_FOUND) {
        // The board was unshared or deleted while open
        await refreshBoards()
        router.replace(kiosk ? '/dashboard?kiosk=1' : '/dashboard')
      }
    } catch (error) {
      console.error('Failed to poll health:', error)
    }
  }, [boardId, kiosk, router])

  const applyServiceStatus = useCallback((event: ServiceStatusEvent) => {
    setServices((prev) =>
      prev.map((s) =>
        s.id === event.id
          ? mergeHealthData(s, { status: event.status, response_time: event.response_time })
          : s
      )
    )
  }, [])

  // KPI definitions per integration, for service tiles linked to one. A
  // viewer gets them with the owner's integrations on the board.
  const { integrations: ownIntegrations, kinds } = useIntegrations()
  const [boardIntegrations, setBoardIntegrations] = useState<BoardIntegration[]>([])
  const viewedBoard = viewer ? board.id : undefined
  useEffect(() => {
    if (!viewedBoard) return
    api.getBoardIntegrations(viewedBoard).then((response) => {
      if (response.data) setBoardIntegrations(response.data)
    })
  }, [viewedBoard])
  const integrationKpis = useMemo(
    () =>
      Object.fromEntries(
        viewer
          ? boardIntegrations.map((i) => [i.id, kpisForIntegration(i, [i])])
          : ownIntegrations.map((i) => [i.id, kpisForIntegration(i, kinds)])
      ),
    [viewer, boardIntegrations, ownIntegrations, kinds]
  )

  const { snapshots } = useDashboardStream({
    boardId,
    onServiceStatus: applyServiceStatus,
    onResync: resyncServices,
  })

  // The canvas top bar shows the weather of the first weather widget
  const weatherWidget = useMemo(
    () => widgets.find((w) => w.type === 'weather' && w.enabled),
    [widgets]
  )
  const weatherSnapshot = weatherWidget && snapshots[snapshotKey('widget', weatherWidget.id)]
  useEffect(() => {
    const weather = weatherSnapshot?.payload as WeatherPayload | null | undefined
    setTopBarWeather(
      weatherWidget && weather
        ? { location: String(weatherWidget.config.location ?? ''), weather }
        : null
    )
  }, [weatherWidget, weatherSnapshot])

  // Leaving the dashboard ends what it shared with the top bar
  useEffect(
    () => () => {
      setEditMode(false)
      setBoardReadOnly(false)
      setBoardOnScreen(null)
      setTopBarWeather(null)
    },
    []
  )

  // /dashboard opens the board the user chose last, or, on a first visit
  // with nothing on their own board, the board shared with them. Once, on
  // arrival; never in a kiosk, whose URL says which board it shows.
  const { boards, loaded: boardsLoaded } = useBoards()
  const homeChecked = useRef(false)
  useEffect(() => {
    if (board || kiosk || homeChecked.current || !boardsLoaded) return
    const lastBoard = getLastBoard()
    // An empty board is only known once it is loaded
    if (lastBoard === null && isLoading) return
    homeChecked.current = true
    const target = homeRedirect(boards, lastBoard, services.length + widgets.length === 0)
    if (target) router.replace(boardHref(target, boards))
  }, [board, kiosk, boards, boardsLoaded, isLoading, services, widgets, router])

  // Auto-select default group when groups load
  useEffect(() => {
    if (enableServiceGrouping && groups.length > 0 && !selectedGroupId) {
      const defaultGroup = groups.find((g) => g.is_default)
      if (defaultGroup) {
        setSelectedGroupId(defaultGroup.id)
      } else {
        setSelectedGroupId(groups[0].id)
      }
    }
  }, [groups, enableServiceGrouping, selectedGroupId])

  // Validate selected group still exists
  useEffect(() => {
    if (selectedGroupId && groups.length > 0) {
      const exists = groups.some((g) => g.id === selectedGroupId)
      if (!exists) {
        const defaultGroup = groups.find((g) => g.is_default)
        setSelectedGroupId(defaultGroup?.id || groups[0]?.id || null)
      }
    }
  }, [groups, selectedGroupId])

  // silent: keep showing the board while it loads (kiosk refresh)
  const fetchData = async (silent = false) => {
    if (!silent) setIsLoading(true)
    try {
      const [servicesResponse, groupsResponse, widgetsResponse, widgetTypesResponse] =
        await Promise.all([
          api.getServices(boardId),
          api.getGroups(boardId),
          api.getWidgets(boardId),
          api.getWidgetTypes(),
        ])

      if (servicesResponse.data) {
        setServices(servicesResponse.data)
      }
      if (groupsResponse.data) {
        setGroups(groupsResponse.data)
      }
      if (widgetsResponse.data) {
        setWidgets(widgetsResponse.data)
        setWidgetsLoaded(true)
      } else {
        console.error('Failed to fetch widgets:', widgetsResponse.error?.message)
      }
      if (widgetTypesResponse.data) {
        setWidgetTypes(widgetTypesResponse.data)
      }
      // Track when we did a full fetch to avoid immediate poll overlap
      lastPollTime.current = Date.now()
    } catch (error) {
      console.error('Failed to fetch data:', error)
    } finally {
      setIsLoading(false)
    }
  }

  const handleDragStart = (event: DragStartEvent) => {
    const id = toStringId(event.active.id)

    // Check if dragging a tab (ID matches a group ID)
    const isTabDrag = groupIds.includes(id)
    setIsDraggingTab(isTabDrag)

    if (!isTabDrag) {
      // Tile drag - set active ID for drag overlay
      setActiveId(id)
    }
  }

  const handleDragCancel = () => {
    setActiveId(null)
    setIsDraggingTab(false)
  }

  // Personal fork: on a tab with a free layout, the sections of the board
  // also take the tiles the dashboard drags. Which one is under the pointer
  // is asked of the page, so the pointer is followed here.
  // The section of the layout a tile is in: its group if it is one inside
  // the tab, or the group of the tab
  const boardSectionOf = (tile: Tile) => {
    const current = tileGroupId(tile)
    return current && layoutSubgroups.some((g) => g.id === current) ? current : layoutGroup?.id
  }
  const boardDropTarget = (key: string, point: { x: number; y: number } | null) => {
    if (!point || !layoutGroup || !tabLayout) return null
    const sectionId = boardSectionAt(point.x, point.y)
    const target = sectionId ? groups.find((g) => g.id === sectionId) : undefined
    const tile = tiles.find((t) => tileKey(t) === key)
    if (!target || !tile) return null
    // Its own section: nothing to change, the tiles are reordered as always
    return boardSectionOf(tile) === target.id ? null : { tile, target }
  }
  const boardDrag = !!activeId && !!layoutGroup && !!tabLayout
  useEffect(() => {
    if (!boardDrag || !activeId) return
    const onMove = (event: PointerEvent) => {
      dragPointer.current = { x: event.clientX, y: event.clientY }
      const over = boardDropTarget(activeId, dragPointer.current)?.target.id ?? null
      setBoardDropOver((now) => (now === over ? now : over))
    }
    window.addEventListener('pointermove', onMove)
    return () => {
      window.removeEventListener('pointermove', onMove)
      dragPointer.current = null
      setBoardDropOver(null)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [boardDrag, activeId])

  // Handle tab reorder
  const handleTabReorder = async (activeId: string, overId: string) => {
    const oldIndex = groups.findIndex((g) => g.id === activeId)
    const newIndex = groups.findIndex((g) => g.id === overId)

    if (oldIndex === -1 || newIndex === -1 || oldIndex === newIndex) return

    const reorderedGroups = arrayMove(groups, oldIndex, newIndex)

    // Optimistic update
    const previousGroups = groups
    setGroups(reorderedGroups)

    try {
      await api.reorderGroups({
        groups: reorderedGroups.map((g, index) => ({
          id: g.id,
          position: index,
        })),
      })
    } catch (error) {
      console.error('Failed to reorder groups:', error)
      setGroups(previousGroups)
    }
  }

  const handleDragEnd = async (event: DragEndEvent) => {
    const { active, over } = event
    const point = dragPointer.current
    setActiveId(null)
    setIsDraggingTab(false)

    const activeId = toStringId(active.id)
    // Personal fork: dropped on a section of the free layout that is not its
    // own. A tab of the bar under the pointer comes first, as always.
    if (
      !groupIds.includes(activeId) &&
      !(over && toStringId(over.id).startsWith(GROUP_DROP_PREFIX))
    ) {
      const drop = boardDropTarget(activeId, point)
      if (drop) {
        moveTileToGroup(drop.tile, drop.target.id)
        return
      }
    }
    if (!over) return

    const overId = toStringId(over.id)

    // Check if this is a tab reorder (both active and over are group IDs)
    const isTabDrag = groupIds.includes(activeId)
    const isTabTarget = groupIds.includes(overId)

    if (isTabDrag && isTabTarget && activeId !== overId) {
      await handleTabReorder(activeId, overId)
      return
    }

    // Skip if it was a tab drag that didn't land on another tab
    if (isTabDrag) return

    if (sectioned) {
      if (activeId !== overId && widgetsLoaded) dropInSections(activeId, overId)
      return
    }

    // Check if dropped on a group tab (IDs prefixed with "group-")
    if (overId.startsWith(GROUP_DROP_PREFIX)) {
      const draggedTile = tiles.find((t) => tileKey(t) === activeId)
      if (draggedTile) {
        moveTileToGroup(draggedTile, overId.replace(GROUP_DROP_PREFIX, ''))
      }
      return
    }

    // Normal reorder within the visible tiles; hidden tiles keep their slots
    if (activeId === overId || !widgetsLoaded) return
    // Personal fork: on a free layout the tiles dragged here are those of a
    // section with a style of its own, reordered among themselves
    const dragged = tiles.find((t) => tileKey(t) === activeId)
    const visible =
      layoutGroup && tabLayout && dragged
        ? layoutTiles.filter((t) => boardSectionOf(t) === boardSectionOf(dragged))
        : sortableTiles
    const reordered = reorderTiles(tiles, visible, activeId, overId)
    if (reordered) saveTileMove(activeId, reordered)
  }

  // Tile moves save one at a time, so they reach the server in the order
  // they were made. A save that fails undoes its move on the latest tiles.
  const tileSaves = useRef(Promise.resolve())
  const queuedSaves = useRef(0)
  const saveFailed = useRef(false)
  const tilesRef = useRef(tiles)
  useEffect(() => {
    tilesRef.current = tiles
  }, [tiles])

  const showTiles = (order: Tile[]) => {
    tilesRef.current = order
    const next = splitTiles(order)
    setServices(next.services)
    setWidgets(next.widgets)
  }

  // Shows the move of tile `key` at once, then saves the group it joined, if
  // any, and every position if the order changed, so services and widgets
  // never share one
  const saveTileMove = (key: string, order: Tile[], group?: Group) => {
    let before = tiles
    const moved = order.find((tile) => tileKey(tile) === key)
    const reordered = order.some((tile, i) => tileKey(tile) !== tileKey(tiles[i]))
    showTiles(order)
    queuedSaves.current++
    tileSaves.current = tileSaves.current.then(async () => {
      try {
        if (group && moved) {
          await saveTileGroup(moved, group.is_default ? '' : group.id)
          // If the order can't be saved, the tile is still in its new group
          before = before.map((tile) => (tileKey(tile) === key ? moved : tile))
        }
        if (reordered) {
          const response = await api.reorderTiles({ tiles: toTilePositions(tilesRef.current) })
          if (response.error) throw new Error(response.error.message)
        }
      } catch (error) {
        console.error('Failed to move tile:', error)
        showTiles(undoMove(tilesRef.current, order, before, key))
        saveFailed.current = true
      }
      // An undo after newer moves only guesses the order the server has:
      // once no move waits, show what it has
      if (--queuedSaves.current === 0 && saveFailed.current) {
        saveFailed.current = false
        await fetchData(true)
      }
    })
  }

  // A drop in sections mode: a reorder, or a move to another section
  const dropInSections = (activeKey: string, overId: string) => {
    const move = moveTile(tiles, sortableSections, activeKey, overId)
    if (move) saveTileMove(activeKey, move.tiles, move.regrouped?.group)
  }

  // Saves the group of a service or widget; '' clears it (the default group).
  // The API client returns errors instead of throwing, so this throws them.
  const saveTileGroup = async (tile: Tile, groupId: string) => {
    const response =
      tile.kind === 'widget'
        ? await api.updateWidget(tile.id, { group_id: groupId })
        : // Only the group: other fields keep what is stored
          await api.updateService(tile.id, { group_id: groupId })
    if (response.error) throw new Error(response.error.message)
  }

  // Moves a service or widget to another group (dropped on a group tab)
  const moveTileToGroup = (asked: Tile, targetGroupId: string) => {
    // As it is now: the layout hands back tiles it saw before they left the tab
    const tile = tilesRef.current.find((t) => tileKey(t) === tileKey(asked)) ?? asked
    const group = groups.find((g) => g.id === targetGroupId)
    // The default group holds the ungrouped tiles
    const currentGroupId = tileGroupId(tile)
    if (!group || (group.is_default ? !currentGroupId : currentGroupId === group.id)) return
    const key = tileKey(tile)
    saveTileMove(
      key,
      tiles.map((t) => (tileKey(t) === key ? withGroup(t, group) : t)),
      group
    )
  }

  // Personal fork: sends several tiles to a group at once (the organizer).
  // Shown at once; saved one by one after the moves already waiting.
  const moveTilesToGroup = (keys: string[], targetGroupId: string) => {
    const group = groups.find((g) => g.id === targetGroupId)
    if (!group) return
    const moving = new Set(keys)
    const moved = tilesRef.current.filter((tile) => moving.has(tileKey(tile)))
    if (moved.length === 0) return
    showTiles(
      tilesRef.current.map((tile) => (moving.has(tileKey(tile)) ? withGroup(tile, group) : tile))
    )
    queuedSaves.current++
    tileSaves.current = tileSaves.current.then(async () => {
      try {
        for (const tile of moved) await saveTileGroup(tile, group.is_default ? '' : group.id)
      } catch (error) {
        console.error('Failed to move tiles:', error)
        saveFailed.current = true
      }
      // What the server has, if any of them could not be saved
      if (--queuedSaves.current === 0 && saveFailed.current) {
        saveFailed.current = false
        await fetchData(true)
      }
    })
  }

  const handleSizeChange = async (id: string, newSize: CardSize) => {
    // Prevent rapid clicks while already resizing
    if (resizingId) return

    // Capture current state for rollback
    const previousServices = services

    // Optimistic update with loading state
    setResizingId(id)
    setServices(services.map((s) => (s.id === id ? { ...s, card_size: newSize } : s)))

    // Only the size: an edit saved meanwhile keeps its other fields
    try {
      const updated = await api.updateService(id, { card_size: newSize })
      if (updated.error) throw new Error(updated.error.message)
    } catch (error) {
      console.error('Failed to update card size:', error)
      setServices(previousServices)
    } finally {
      setResizingId(null)
    }
  }

  // Group handlers
  const handleSelectGroup = useCallback((groupId: string | null) => {
    setSelectedGroupId(groupId)
  }, [])

  const handleCreateGroup = useCallback(() => {
    setEditingGroup(null)
    setShowGroupForm(true)
  }, [])

  const handleEditGroup = useCallback((group: Group) => {
    setEditingGroup(group)
    setShowGroupForm(true)
  }, [])

  const handleDeleteGroup = useCallback((group: Group) => {
    setDeletingGroup(group)
  }, [])

  // Widget handlers
  const handleAddWidget = useCallback(() => {
    setEditingWidget(null)
    setShowWidgetModal(true)
  }, [])

  const handleEditWidget = useCallback((widget: Widget) => {
    setEditingWidget(widget)
    setShowWidgetModal(true)
  }, [])

  // A tile saved onto another board leaves this one
  const shownBoardId = board?.id ?? defaultBoard(boards)?.id
  const isElsewhere = (tileBoard?: string) =>
    !!shownBoardId && !!tileBoard && tileBoard !== shownBoardId

  const handleWidgetSaved = (saved: Widget) => {
    setWidgets((prev) =>
      isElsewhere(saved.board_id)
        ? prev.filter((w) => w.id !== saved.id)
        : prev.some((w) => w.id === saved.id)
          ? prev.map((w) => (w.id === saved.id ? saved : w))
          : [...prev, saved]
    )
    setShowWidgetModal(false)
    setEditingWidget(null)
  }

  const closeServiceModal = useCallback(() => setEditingService(null), [])

  // The response is the whole service, health included
  const handleServiceSaved = (saved: Service) => {
    setServices((prev) =>
      isElsewhere(saved.board_id)
        ? prev.filter((s) => s.id !== saved.id)
        : prev.map((s) => (s.id === saved.id ? saved : s))
    )
    setEditingService(null)
  }

  const handleWidgetSizeChange = async (widget: Widget, size: CardSize) => {
    if (resizingId) return
    const previousWidgets = widgets
    setResizingId(widget.id)
    setWidgets(widgets.map((w) => (w.id === widget.id ? { ...w, card_size: size } : w)))
    try {
      const response = await api.updateWidget(widget.id, { card_size: size })
      if (response.error) throw new Error(response.error.message)
    } catch (error) {
      console.error('Failed to update widget size:', error)
      setWidgets(previousWidgets)
    } finally {
      setResizingId(null)
    }
  }

  const handleRefreshWidget = useCallback(async (widget: Widget) => {
    const response = await api.refreshWidget(widget.id)
    if (response.error) console.error('Failed to refresh widget:', response.error.message)
  }, [])

  const handleConfirmDeleteWidget = async () => {
    if (!deletingWidget) return
    try {
      const response = await api.deleteWidget(deletingWidget.id)
      if (response.error) {
        console.error('Failed to delete widget:', response.error.message)
        return
      }
      setWidgets((prev) => prev.filter((w) => w.id !== deletingWidget.id))
    } finally {
      setDeletingWidget(null)
    }
  }

  // Memoize add service href to avoid recalculating on every render.
  // `from=dashboard` tells /services/new where to redirect after create.
  const addServiceHref = useMemo(() => {
    const params = new URLSearchParams()
    if (tabbed && shownGroupId) params.set('group', shownGroupId)
    params.set('from', 'dashboard')
    if (boardId) params.set('board', boardId)
    return `/services/new?${params.toString()}`
  }, [tabbed, shownGroupId, boardId])

  // Sections have no tabs to drag, so a group swaps places with its neighbour
  const handleMoveGroup = (group: Group, direction: -1 | 1) => {
    const neighbour = groups[groups.findIndex((g) => g.id === group.id) + direction]
    if (neighbour) handleTabReorder(group.id, neighbour.id)
  }

  const handleGroupFormSubmit = async (data: GroupUpdateRequest) => {
    setGroupFormLoading(true)
    try {
      if (editingGroup) {
        const response = await api.updateGroup(editingGroup.id, data)
        if (response.error) {
          throw new Error(response.error.message)
        }
        if (response.data) {
          setGroups(groups.map((g) => (g.id === editingGroup.id ? response.data! : g)))
        }
      } else {
        const response = await api.createGroup({
          name: data.name!,
          board_id: boardId,
          color: data.color,
          monitoring_enabled: data.monitoring_enabled,
          tile_style: data.tile_style,
        })
        if (response.error) {
          throw new Error(response.error.message)
        }
        if (response.data) {
          setGroups([...groups, response.data])
          // Select the newly created group
          setSelectedGroupId(response.data.id)
        }
      }
      setShowGroupForm(false)
      setEditingGroup(null)
    } finally {
      setGroupFormLoading(false)
    }
  }

  // Personal fork: a move made in the organizer. Shown at once; if the server
  // refuses it, the dashboard goes back to what the server has.
  const applyGroupPlan = async (plan: GroupPlan) => {
    const byId = new Map(groups.map((g) => [g.id, g]))
    setGroups(plan.order.flatMap((id) => byId.get(id) ?? []))
    if (plan.parent) showGroupParent(plan.parent.id, plan.parent.parentId)
    try {
      if (plan.parent) {
        const nested = await personalApi.setGroupParent(plan.parent.id, plan.parent.parentId)
        if (nested.error) throw new Error(nested.error.message)
      }
      const reordered = await api.reorderGroups({
        groups: plan.order.map((id, position) => ({ id, position })),
      })
      if (reordered.error) throw new Error(reordered.error.message)
    } catch (error) {
      console.error('Failed to reorganize the groups:', error)
      await fetchData(true)
    }
    await loadPersonalData(true)
  }

  // Personal fork: a name or a tile style changed in the organizer
  const updateGroupFromOrganizer = async (
    group: Group,
    change: { name?: string; tile_style?: TileStyle }
  ) => {
    setGroups((current) => current.map((g) => (g.id === group.id ? { ...g, ...change } : g)))
    try {
      const response = await api.updateGroup(group.id, change)
      if (response.error) throw new Error(response.error.message)
    } catch (error) {
      console.error('Failed to update the group:', error)
      await fetchData(true)
    }
  }

  // Personal fork: a new group from the organizer or from a layout: a tab,
  // or a section of the tab `parent`, whose color it takes
  const createGroup = async (name: string, parent?: Group) => {
    try {
      const response = await api.createGroup({
        name,
        board_id: boardId,
        ...(parent && { color: parent.color, monitoring_enabled: parent.monitoring_enabled }),
        tile_style: 'cards',
      })
      if (response.error || !response.data) {
        throw new Error(response.error?.message ?? 'no group came back')
      }
      const created = response.data
      if (parent) {
        const nested = await personalApi.setGroupParent(created.id, parent.id)
        if (nested.error) throw new Error(nested.error.message)
        showGroupParent(created.id, parent.id)
      }
      setGroups((current) => [...current, created])
      await loadPersonalData(true)
    } catch (error) {
      console.error('Failed to add the group:', error)
      await fetchData(true)
    }
  }
  const handleAddLayoutSection = async (name: string) => {
    if (layoutGroup) await createGroup(name, layoutGroup)
  }

  const handleConfirmDeleteGroup = async () => {
    if (!deletingGroup) return

    try {
      const response = await api.deleteGroup(deletingGroup.id, deleteGroupServices)
      if (response.error) {
        console.error('Failed to delete group:', response.error.message)
        return
      }

      // Remove from state
      const newGroups = groups.filter((g) => g.id !== deletingGroup.id)
      setGroups(newGroups)

      // If deleted group was selected, select default
      if (selectedGroupId === deletingGroup.id) {
        const defaultGroup = newGroups.find((g) => g.is_default)
        setSelectedGroupId(defaultGroup?.id || newGroups[0]?.id || null)
      }

      // Update services state based on whether they were deleted or moved
      if (deleteGroupServices) {
        // Remove services and widgets that were in the deleted group
        setServices(services.filter((s) => s.group_id !== deletingGroup.id))
        setWidgets(widgets.filter((w) => w.group_id !== deletingGroup.id))
      } else {
        // Move services and widgets from deleted group to ungrouped locally
        setServices(
          services.map((s) => (s.group_id === deletingGroup.id ? { ...s, group_id: undefined } : s))
        )
        setWidgets(
          widgets.map((w) => (w.group_id === deletingGroup.id ? { ...w, group_id: null } : w))
        )
      }
    } finally {
      setDeletingGroup(null)
      setDeleteGroupServices(false)
    }
  }

  // Without a cached choice, tabs or sections is only known once the
  // preferences are in; waiting avoids showing one and then the other
  if (isLoading || (preferencesLoading && enableServiceGrouping && groupDisplay === null)) {
    return <DashboardLoading />
  }

  // Personal fork: the page behind the open tab wears the color of its group,
  // the tab's even while one of its sections is the one on screen
  const backdropGroup =
    tabbed && shownGroupId
      ? groups.find((g) => g.id === (nestedTree.tabOf[shownGroupId] ?? shownGroupId))
      : undefined
  const backdrop = (
    <GroupBackdrop color={backdropGroup?.color} glass={!!glass && glass.cardOpacity < 100} />
  )

  const header = (
    <DashboardHeader
      readOnly={readOnly}
      // undefined: the header's own config file note; none while it loads
      readOnlyNote={
        kiosk ? null : viewer ? t('readOnlyShared') : configFile === undefined ? null : undefined
      }
      groups={barTabs}
      tabSections={barSections}
      openTabId={openTabId}
      selectedGroupId={shownGroupId}
      onSelectGroup={handleSelectGroup}
      onCreateGroup={handleCreateGroup}
      onEditGroup={handleEditGroup}
      onDeleteGroup={handleDeleteGroup}
      isEditMode={isEditMode}
      onToggleEditMode={toggleEditMode}
      // With the tabs in a column, the header keeps only its buttons
      enableServiceGrouping={tabbed && tabBar !== 'side'}
      editBar={usesEditBar}
      tabBar={tabBar}
      tabCounts={tabCounts}
      activeId={activeId}
      isDraggingTab={isDraggingTab}
      addServiceHref={addServiceHref}
      onAddWidget={handleAddWidget}
    />
  )

  // A grid (or list) of tiles; sortable in edit mode
  const renderTiles = (gridTiles: Tile[], tileStyle?: TileStyle) => {
    const grid = (
      <ServicesGrid
        tiles={gridTiles}
        tileStyle={tileStyle}
        openInNewTab={openInNewTab}
        enableCardResizing={enableCardResizing}
        cardScale={cardScale}
        viewMode={viewMode}
        groupMonitoringMap={groupMonitoringMap}
        widgetTypes={widgetTypeMap}
        snapshots={snapshots}
        integrationKpis={integrationKpis}
        {...(isEditMode && {
          isEditMode,
          onSizeChange: handleSizeChange,
          onEditService: setEditingService,
          onWidgetSizeChange: handleWidgetSizeChange,
          onEditWidget: handleEditWidget,
          onDeleteWidget: setDeletingWidget,
          onRefreshWidget: handleRefreshWidget,
        })}
      />
    )
    if (!isEditMode) return grid
    const sortable = sortableOrder(gridTiles, viewMode, tileStyle)
    return (
      <SortableContext items={sortable.map(tileKey)} strategy={rectSortingStrategy}>
        {grid}
      </SortableContext>
    )
  }

  const tileArea = sectioned ? (
    <GroupSections
      sections={sections}
      isEditMode={isEditMode}
      isDraggingTile={!!activeId}
      onCreateGroup={handleCreateGroup}
      onEditGroup={handleEditGroup}
      onDeleteGroup={handleDeleteGroup}
      onMoveGroup={handleMoveGroup}
    >
      {(section) => (
        <div style={groupColor(section.group.color)}>
          {renderTiles(section.tiles, section.group.tile_style)}
        </div>
      )}
    </GroupSections>
  ) : layoutGroup && tabLayout ? (
    <LayoutBoard
      // A board per tab: the history of one is not that of another
      key={layoutGroup.id}
      group={layoutGroup}
      subgroups={layoutSubgroups}
      tiles={layoutTiles}
      layout={tabLayout}
      editing={isEditMode}
      canSave={!readOnly}
      cardScale={cardScale}
      renderCard={(tile, size, tileStyle) =>
        // A service of a section with a style of its own that has cells
        tile.kind === 'service' && tileStyle && tileStyle !== 'cards' ? (
          tileStyle === 'chips' ? (
            <ServiceChip
              service={tile.service}
              openInNewTab={openInNewTab}
              cardScale={cardScale}
              isMonitored={isServiceEffectivelyMonitored(tile.service, groupMonitoringMap)}
            />
          ) : tileStyle === 'dock' || tileStyle === 'featured' || tileStyle === 'table' ? null : (
            <StyledTile
              tileStyle={tileStyle}
              service={tile.service}
              openInNewTab={openInNewTab}
              groupMonitoringMap={groupMonitoringMap}
            />
          )
        ) : (
          <LayoutCard
            tile={tile}
            size={size}
            openInNewTab={openInNewTab}
            cardScale={cardScale}
            groupMonitoringMap={groupMonitoringMap}
            widgetTypes={widgetTypeMap}
            snapshots={snapshots}
            integrationKpis={integrationKpis}
          />
        )
      }
      renderGrid={renderTiles}
      onChange={(next) => saveLayout(layoutGroup.id, next)}
      onMoveTile={moveTileToGroup}
      destinations={layoutDestinations}
      dropOver={boardDropOver}
      slots={usesEditBar ? layoutSlots : undefined}
      {...(isEditMode && {
        onEditTile: (tile: Tile) =>
          tile.kind === 'service' ? setEditingService(tile.service) : handleEditWidget(tile.widget),
        onDeleteTile: (tile: Tile) => {
          if (tile.kind === 'widget') setDeletingWidget(tile.widget)
        },
        onEditSection: handleEditGroup,
        onAddSection: handleAddLayoutSection,
        onRemove: () => saveLayout(layoutGroup.id, null),
      })}
    />
  ) : shownGroup && subgroups.length > 0 ? (
    <SubgroupSections group={shownGroup} subgroups={subgroups} tiles={filteredTiles}>
      {renderTiles}
    </SubgroupSections>
  ) : (
    <div style={tabbed ? groupColor(shownGroup?.color) : undefined}>
      {renderTiles(filteredTiles, tabbed ? shownGroup?.tile_style : undefined)}
    </div>
  )

  // Personal fork: the edit bar
  const openTab = openTabId ? groups.find((g) => g.id === openTabId) : undefined
  const editBar = usesEditBar && (
    <EditBar
      group={shownGroup}
      tab={openTab}
      addServiceHref={addServiceHref}
      onAddWidget={handleAddWidget}
      onAddTab={handleCreateGroup}
      onAddSection={(name) => createGroup(name, openTab)}
      onEditGroup={handleEditGroup}
      onDeleteGroup={handleDeleteGroup}
      layout={
        layoutGroup && {
          on: !!tabLayout,
          start: () => saveLayout(layoutGroup.id, newLayout([])),
        }
      }
      onOrganize={() => setOrganizing(true)}
      onAccounts={() => setAccountsOpen(true)}
      tabBar={tabBar}
      onTabBar={setTabBar}
      onDone={toggleEditMode}
      historySlot={setHistorySlot}
      layoutSlot={setLayoutSlot}
      addSlot={setAddSlot}
    />
  )

  // Personal fork: the tabs as a list beside the tiles; above them, on
  // several lines, while the screen is narrow
  const tabColumn = tabbed && tabBar === 'side' && tabTree.tabs.length > 0 && (
    <aside className="mb-4 lg:mb-0 lg:w-56 lg:shrink-0">
      <GroupTabs
        groups={barTabs}
        subgroups={barSections}
        openGroupId={openTabId}
        selectedGroupId={shownGroupId}
        onSelectGroup={handleSelectGroup}
        onCreateGroup={handleCreateGroup}
        onEditGroup={handleEditGroup}
        onDeleteGroup={handleDeleteGroup}
        isEditMode={isEditMode}
        isDraggingService={!!activeId && !isDraggingTab}
        isDraggingTab={isDraggingTab}
        variant="side"
        counts={tabCounts}
        plain={usesEditBar}
      />
    </aside>
  )
  const besideTabs = (content: ReactNode) =>
    tabColumn ? (
      <div className="lg:flex lg:items-start lg:gap-4">
        {tabColumn}
        <div className="min-w-0 flex-1">{content}</div>
      </div>
    ) : (
      content
    )

  return (
    <div>
      {backdrop}
      {accountsOpen && (
        <LoginAccountsDialog
          groups={groups}
          parents={groupParents}
          services={services}
          onClose={() => setAccountsOpen(false)}
        />
      )}
      {/* Discovered services are added to the default board */}
      {!readOnly && !boardId && <DiscoveredTray variant="link" />}
      {statusStrip.enabled && (
        <StatusStrip
          // The strip's chips are the user's own; a viewer sees only the pill
          strip={viewer ? { ...statusStrip, chips: [] } : statusStrip}
          snapshots={snapshots}
          integrations={ownIntegrations}
          kinds={kinds}
          widgets={widgets}
          up={allStatuses.up}
          down={allStatuses.down}
        />
      )}

      {/* Stats cards; the canvas layout leaves them out */}
      {layoutMode === 'classic' && <DashboardStats stats={stats} />}

      {!widgetsLoaded && (
        <p className="text-error wallpaper-panel mb-4 text-sm">{t('widgetsFailed')}</p>
      )}

      {/* Header with group tabs and action buttons, then the tiles */}
      {isEditMode ? (
        <DndContext
          sensors={sensors}
          collisionDetection={collisionDetection}
          onDragStart={handleDragStart}
          onDragEnd={handleDragEnd}
          onDragCancel={handleDragCancel}
        >
          {editBar}
          {besideTabs(
            <>
              {header}
              {organizing && (
                <GroupOrganizer
                  groups={groups}
                  parents={groupParents}
                  tiles={organizerData.byGroup}
                  onMoveTiles={moveTilesToGroup}
                  onCreate={(name, parentId) =>
                    createGroup(
                      name,
                      groups.find((g) => g.id === parentId)
                    )
                  }
                  widgetSections={organizerData.widgetSections}
                  onPlan={applyGroupPlan}
                  onUpdate={updateGroupFromOrganizer}
                  onGo={(group) => {
                    setOrganizing(false)
                    setSelectedGroupId(group.id)
                  }}
                  onClose={closeOrganizer}
                />
              )}
              {tileArea}
            </>
          )}

          <DragOverlay dropAnimation={null}>
            {activeTile?.kind === 'widget' && (
              <WidgetCard
                widget={activeTile.widget}
                snapshot={snapshots[snapshotKey('widget', activeTile.widget.id)]}
                openInNewTab={openInNewTab}
                cardScale={cardScale}
                isEditMode
                isDragging
              />
            )}
            {activeTile?.kind === 'service' &&
              (enableServiceGrouping && tileStyleOf(activeTile, groups) === 'chips' ? (
                <ServiceChip
                  service={activeTile.service}
                  openInNewTab={openInNewTab}
                  cardScale={cardScale}
                  isEditMode
                  isDragging
                  isMonitored={isServiceEffectivelyMonitored(
                    activeTile.service,
                    groupMonitoringMap
                  )}
                />
              ) : viewMode === 'list' ? (
                <ServiceListItem
                  service={activeTile.service}
                  openInNewTab={openInNewTab}
                  isEditMode={true}
                  isDragging={true}
                  isMonitored={isServiceEffectivelyMonitored(
                    activeTile.service,
                    groupMonitoringMap
                  )}
                />
              ) : (
                <ServiceCard
                  service={activeTile.service}
                  openInNewTab={openInNewTab}
                  isEditMode={true}
                  onSizeChange={() => {}}
                  isDragging={true}
                  enableCardResizing={enableCardResizing}
                  cardScale={cardScale}
                  isMonitored={isServiceEffectivelyMonitored(
                    activeTile.service,
                    groupMonitoringMap
                  )}
                />
              ))}
          </DragOverlay>
        </DndContext>
      ) : (
        besideTabs(
          <>
            {header}
            {tileArea}
          </>
        )
      )}

      {/* Empty state for groups with no tiles; sections have their own */}
      {tabbed && filteredTiles.length === 0 && layoutTiles.length === 0 && !isLoading && (
        <div className="glass-card border-card-border rounded-lg border p-12 text-center">
          <ServerIcon className="text-text-muted mx-auto mb-4 h-12 w-12" />
          <h3 className="text-text-primary mb-2 text-lg font-medium">{t('emptyGroup.title')}</h3>
          <p className="text-text-secondary mb-4">{t('emptyGroup.description')}</p>
          {!readOnly && (
            <Link
              href={addServiceHref}
              className="bg-primary hover:bg-primary-hover inline-flex items-center rounded-md px-4 py-2 text-sm font-medium text-white transition-colors"
            >
              <PlusIcon className="mr-2 h-4 w-4" />
              {t('emptyGroup.addService')}
            </Link>
          )}
        </div>
      )}

      {/* Group form modal */}
      {showGroupForm && (
        <GroupForm
          group={editingGroup}
          onSubmit={handleGroupFormSubmit}
          onClose={() => {
            setShowGroupForm(false)
            setEditingGroup(null)
          }}
          isLoading={groupFormLoading}
        />
      )}

      {/* Widget add/edit modal */}
      {showWidgetModal && (
        <WidgetModal
          types={widgetTypes}
          widget={editingWidget}
          groupId={tabbed ? shownGroupId : null}
          boardId={boardId}
          onClose={() => {
            setShowWidgetModal(false)
            setEditingWidget(null)
          }}
          onSaved={handleWidgetSaved}
        />
      )}

      {/* Service edit modal */}
      {editingService && (
        <ServiceModal
          service={editingService}
          boardId={boardId}
          onClose={closeServiceModal}
          onSaved={handleServiceSaved}
        />
      )}

      {/* Widget delete confirmation */}
      {deletingWidget && (
        <ConfirmDialog
          title={t('deleteWidget.title')}
          message={t('deleteWidget.message')}
          confirmLabel={t('deleteWidget.confirm')}
          onConfirm={handleConfirmDeleteWidget}
          onCancel={() => setDeletingWidget(null)}
        />
      )}

      {/* Delete confirmation modal */}
      {deletingGroup && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
          <div
            className="absolute inset-0 bg-black/50"
            onClick={() => {
              setDeletingGroup(null)
              setDeleteGroupServices(false)
            }}
            aria-hidden="true"
          />
          <div className="bg-card border-card-border relative z-10 w-full max-w-md rounded-lg border p-6 shadow-lg">
            <h3 className="text-text-primary mb-2 text-lg font-semibold">
              {t('deleteGroup.title')}
            </h3>
            <p className="text-text-secondary mb-4">
              {t('deleteGroup.confirm', { name: deletingGroup.name })}
              {!deleteGroupServices && ` ${t('deleteGroup.moveNote')}`}
            </p>

            {/* Checkbox to delete services */}
            <label className="mb-4 flex cursor-pointer items-start gap-3">
              <input
                type="checkbox"
                checked={deleteGroupServices}
                onChange={(e) => setDeleteGroupServices(e.target.checked)}
                className="text-error focus:ring-error mt-0.5 h-4 w-4 rounded border-gray-300"
              />
              <span className="text-text-secondary text-sm">{t('deleteGroup.deleteContents')}</span>
            </label>

            {deleteGroupServices && (
              <p className="text-error mb-4 text-sm">{t('deleteGroup.warning')}</p>
            )}

            <div className="flex justify-end gap-2">
              <button
                onClick={() => {
                  setDeletingGroup(null)
                  setDeleteGroupServices(false)
                }}
                className="text-text-secondary hover:text-text-primary hover:bg-card-hover rounded-md px-4 py-2 text-sm font-medium transition-colors"
              >
                {t('deleteGroup.cancel')}
              </button>
              <button
                onClick={handleConfirmDeleteGroup}
                className="bg-error hover:bg-error/80 rounded-md px-4 py-2 text-sm font-medium text-white transition-colors"
              >
                {t('deleteGroup.delete')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
