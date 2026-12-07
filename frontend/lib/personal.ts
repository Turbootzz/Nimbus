import { useEffect, useSyncExternalStore } from 'react'
import { api } from '@/lib/api'
import { getBoardOnScreen, useBoardOnScreen } from '@/lib/dashboard-store'
import { parseLayout, type TabLayout } from '@/lib/layout'
import { NO_ACCOUNTS, parseAccounts, type LoginAccounts } from '@/lib/login-accounts'
import type { ApiResponse, Service, User } from '@/types'

// Personal fork (docs/PERSONAL.md): what this fork adds on top of services,
// groups and integrations, and a small store the dashboard reads it from.

export type CheckType = 'http' | 'tcp' | 'dns'

export interface ServiceCheck {
  service_id: string
  check_type: CheckType
  check_target: string
  interval_seconds: number
  accepted_codes: string
  maintenance_until: string | null
  cert_expires_at: string | null
  last_checked_at: string | null
}

export interface ServiceCheckRequest {
  check_type: CheckType
  check_target: string
  interval_seconds: number
  accepted_codes: string
}

export interface ServiceRelease {
  service_id: string
  repo: string
  latest_version: string
  latest_url: string
  seen_version: string
  checked_at: string | null
  last_error: string
  update_available: boolean
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
})

// The lists follow the board on screen: with the ID of a board someone
// else shares, the server answers with what is on that board
const onBoard = (board?: string) => (board ? `?board=${encodeURIComponent(board)}` : '')

export const personalApi = {
  getChecks: (board?: string) => api.call<ServiceCheck[]>(`/services/checks${onBoard(board)}`),
  getCheck: (id: string) => api.call<ServiceCheck>(`/services/${id}/checks`),
  updateCheck: (id: string, data: ServiceCheckRequest) =>
    api.call<ServiceCheck>(`/services/${id}/checks`, json('PUT', data)),
  // A check of one service now, whatever its interval or maintenance says
  checkNow: (id: string) => api.call<unknown>(`/services/${id}/check`, { method: 'POST' }),
  setMaintenance: (id: string, minutes: number) =>
    api.call<ServiceCheck>(`/services/${id}/maintenance`, json('PUT', { minutes })),
  setMaintenanceAll: (minutes: number) =>
    api.call<{ services: number; maintenance_until: string | null }>(
      '/services/maintenance',
      json('PUT', { minutes })
    ),

  getTags: (board?: string) =>
    api.call<Record<string, string[]>>(`/services/tags${onBoard(board)}`),
  setTags: (id: string, tags: string[]) =>
    api.call<{ service_id: string; tags: string[] }>(`/services/${id}/tags`, json('PUT', { tags })),

  getReleases: (board?: string) =>
    api.call<ServiceRelease[]>(`/services/releases${onBoard(board)}`),
  setRepo: (id: string, repo: string) =>
    api.call<ServiceRelease>(`/services/${id}/release`, json('PUT', { repo })),
  markReleaseSeen: (id: string) =>
    api.call<ServiceRelease>(`/services/${id}/release/seen`, { method: 'POST' }),

  getGroupParents: (board?: string) =>
    api.call<Record<string, string>>(`/groups/parents${onBoard(board)}`),
  setGroupParent: (id: string, parentId: string) =>
    api.call<{ group_id: string; parent_id: string }>(
      `/groups/${id}/parent`,
      json('PUT', { parent_id: parentId })
    ),

  // The free layout of tabs, by the ID of the group of the tab
  getLayouts: (board?: string) =>
    api.call<Record<string, unknown>>(`/groups/layouts${onBoard(board)}`),
  setLayout: (groupId: string, layout: TabLayout) =>
    api.call<{ group_id: string }>(`/groups/${groupId}/layout`, json('PUT', layout)),
  deleteLayout: (groupId: string) =>
    api.call<{ group_id: string }>(`/groups/${groupId}/layout`, { method: 'DELETE' }),

  // The accounts the user signs in to their services with: always their own
  getAccounts: () => api.call<unknown>('/login-accounts'),
  setAccounts: (accounts: LoginAccounts) =>
    api.call<{ saved: boolean }>('/login-accounts', json('PUT', accounts)),

  runAction: (integrationId: string, action: string) =>
    api.call<{ message: string }>(`/integrations/${integrationId}/actions/${action}`, {
      method: 'POST',
    }),

  guestStatus: () => api.call<{ available: boolean }>('/guest/session'),
  guestLogin: () =>
    api.call<{ user: User; redirect: string }>('/guest/session', { method: 'POST' }),
}

// What the dashboard shows of it, by service or group ID
export interface PersonalData {
  checks: Record<string, ServiceCheck>
  tags: Record<string, string[]>
  releases: Record<string, ServiceRelease>
  groupParents: Record<string, string>
  // The free layout of the tabs that have one, by group ID
  layouts: Record<string, TabLayout>
  // The accounts the user signs in with, and the one of each service
  accounts: LoginAccounts
}

const empty: PersonalData = {
  checks: {},
  tags: {},
  releases: {},
  groupParents: {},
  layouts: {},
  accounts: NO_ACCOUNTS,
}
let state: PersonalData = empty
let loading: Promise<void> | null = null
let loadingBoard = ''
// One more load after the one on its way, for whoever asked meanwhile
let queued: Promise<void> | null = null
let loadedAt = 0
// The board the state is about; null before the first load
let loadedBoard: string | null = null
const listeners = new Set<() => void>()

function publish(next: PersonalData) {
  state = next
  listeners.forEach((listener) => listener())
}

const byService = <T extends { service_id: string }>(response: ApiResponse<T[]>) =>
  Object.fromEntries((response.data ?? []).map((item) => [item.service_id, item]))

// The extras never break the dashboard: a request that throws (no network, an
// older server) counts as an empty answer
async function quiet<T>(request: () => Promise<ApiResponse<T>>): Promise<ApiResponse<T>> {
  try {
    return await request()
  } catch {
    return {}
  }
}

// Loads what the board on screen needs: the user's own extras, or those of
// a board someone else shares. Reloads at most every few seconds, however
// many components ask; force skips that wait after a change.
export function loadPersonalData(force = false): Promise<void> {
  const board = getBoardOnScreen() ?? ''
  if (loading) {
    if (!force && board === loadingBoard) return loading
    // A change made meanwhile, or another board: what is on its way is
    // already old, so one more load follows it
    queued ??= loading.then(() => {
      queued = null
      return loadPersonalData(true)
    })
    return queued
  }
  if (!force && board === loadedBoard && Date.now() - loadedAt < 15000) return Promise.resolve()
  loadingBoard = board
  loading = Promise.all([
    quiet(() => personalApi.getChecks(board)),
    quiet(() => personalApi.getTags(board)),
    quiet(() => personalApi.getReleases(board)),
    quiet(() => personalApi.getGroupParents(board)),
    quiet(() => personalApi.getLayouts(board)),
    quiet(() => personalApi.getAccounts()),
  ])
    .then(([checks, tags, releases, parents, layouts, accounts]) => {
      loadedAt = Date.now()
      loadedBoard = board
      // A request that failed (an older server, no network) leaves its part empty
      publish({
        checks: byService(checks),
        tags: tags.data ?? {},
        releases: byService(releases),
        groupParents: parents.data ?? {},
        layouts: withUnsaved(readLayouts(layouts.data)),
        // What was changed here and is still on its way wins
        accounts: unsavedAccounts ?? parseAccounts(accounts.data),
      })
    })
    .finally(() => {
      loading = null
    })
  return loading
}

// Layouts as the server has them; one that does not read is left out, and
// its tab shows the standard grid
function readLayouts(stored: Record<string, unknown> | undefined): Record<string, TabLayout> {
  const layouts: Record<string, TabLayout> = {}
  for (const [groupId, document] of Object.entries(stored ?? {})) {
    const layout = parseLayout(document)
    if (layout) layouts[groupId] = layout
  }
  return layouts
}

// Layout changes shown but not saved yet (null: the layout was removed). A
// load that comes back meanwhile must not show the older layout again.
const unsavedLayouts = new Map<string, TabLayout | null>()
const layoutTimers = new Map<string, ReturnType<typeof setTimeout>>()
const LAYOUT_SAVE_MS = 500

function withUnsaved(layouts: Record<string, TabLayout>): Record<string, TabLayout> {
  const next = { ...layouts }
  unsavedLayouts.forEach((layout, groupId) => {
    if (layout) next[groupId] = layout
    else delete next[groupId]
  })
  return next
}

async function sendLayout(groupId: string) {
  clearTimeout(layoutTimers.get(groupId))
  layoutTimers.delete(groupId)
  const layout = unsavedLayouts.get(groupId)
  if (layout === undefined) return
  const response = await quiet(() =>
    layout ? personalApi.setLayout(groupId, layout) : personalApi.deleteLayout(groupId)
  )
  // A newer change waits for its own save
  if (unsavedLayouts.get(groupId) !== layout) return
  unsavedLayouts.delete(groupId)
  if (!response.data) {
    console.error('Failed to save the layout:', response.error?.message ?? 'no answer')
    // Show what the server has
    await loadPersonalData(true)
  }
}

// The accounts as last changed here, until the server has them
let unsavedAccounts: LoginAccounts | null = null

// Shows the accounts at once and saves them. False when the server did not
// take them: what it has is shown again.
export async function saveAccounts(accounts: LoginAccounts): Promise<boolean> {
  unsavedAccounts = accounts
  publish({ ...state, accounts })
  const response = await quiet(() => personalApi.setAccounts(accounts))
  // A newer change waits for its own save
  if (unsavedAccounts !== accounts) return !!response.data
  unsavedAccounts = null
  if (response.data) return true
  console.error('Failed to save the accounts:', response.error?.message ?? 'no answer')
  await loadPersonalData(true)
  return false
}

// Shows a group inside another one (or as a tab of its own, with '') before
// the server has saved it; the next load brings what the server has
export function showGroupParent(groupId: string, parentId: string) {
  const groupParents = { ...state.groupParents }
  if (parentId) groupParents[groupId] = parentId
  else delete groupParents[groupId]
  publish({ ...state, groupParents })
}

// Shows a layout at once and saves it shortly after, so a drag that changes
// it many times is one request. null removes the layout of the tab.
export function saveLayout(groupId: string, layout: TabLayout | null) {
  unsavedLayouts.set(groupId, layout)
  publish({ ...state, layouts: withUnsaved(state.layouts) })
  clearTimeout(layoutTimers.get(groupId))
  layoutTimers.set(
    groupId,
    setTimeout(() => void sendLayout(groupId), LAYOUT_SAVE_MS)
  )
}

// Saves what waits, now: before the page goes away, and in tests
export function flushLayouts(): Promise<void> {
  return Promise.all([...layoutTimers.keys()].map(sendLayout)).then(() => undefined)
}

if (typeof window !== 'undefined') {
  window.addEventListener('pagehide', () => void flushLayouts())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

const getSnapshot = () => state
const getServerSnapshot = () => empty

export function getPersonalData(): PersonalData {
  return state
}

// The extras of the board on screen. Whoever reads them keeps them loaded:
// on first use, and again when another board comes on screen.
export function usePersonalData(): PersonalData {
  const board = useBoardOnScreen()
  useEffect(() => {
    loadPersonalData()
  }, [board])
  return useSyncExternalStore(subscribe, getSnapshot, getServerSnapshot)
}

// Days until a date, rounded down; negative once it has passed
export function daysUntil(date: string, now = Date.now()): number {
  return Math.floor((new Date(date).getTime() - now) / 86_400_000)
}

export const CERT_WARNING_DAYS = 15

export function inMaintenance(check: ServiceCheck | undefined, now = Date.now()): boolean {
  return !!check?.maintenance_until && new Date(check.maintenance_until).getTime() > now
}

export function certExpiring(check: ServiceCheck | undefined, now = Date.now()): boolean {
  return !!check?.cert_expires_at && daysUntil(check.cert_expires_at, now) < CERT_WARNING_DAYS
}

// Tags as typed in one text field: split on commas and spaces, without #
export function parseTags(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((tag) => tag.replace(/^#/, '').toLowerCase())
    .filter(Boolean)
}

// A palette query that asks for tags: every word starts with #. Returns the
// tags, or null for an ordinary query.
export function tagQuery(query: string): string[] | null {
  const words = query.trim().split(/\s+/).filter(Boolean)
  if (words.length === 0 || !words.every((word) => word.startsWith('#'))) return null
  return words.map((word) => word.slice(1).toLowerCase()).filter(Boolean)
}

// Whether a service carries every tag asked for; the last one may be a prefix,
// so results show while it is still being typed
export function matchesTags(
  service: Pick<Service, 'id'>,
  wanted: string[],
  tags: Record<string, string[]>
): boolean {
  const own = tags[service.id] ?? []
  return wanted.every((tag, i) =>
    i === wanted.length - 1 ? own.some((t) => t.startsWith(tag)) : own.includes(tag)
  )
}

// Groups ordered so that every child follows its parent. A group is only
// nested under a parent that is in the list and is itself top-level; with
// anything else (another board, a deleted parent, parents that name each
// other) it stays a top-level group. No group is ever left out.
export function nestGroups<G extends { id: string }>(
  groups: G[],
  parents: Record<string, string>
): { group: G; parentId: string | null }[] {
  const ids = new Set(groups.map((g) => g.id))
  const named = (id: string) => (parents[id] && ids.has(parents[id]) ? parents[id] : null)
  const parentOf = (g: G) => {
    const parent = named(g.id)
    return parent && parent !== g.id && !named(parent) ? parent : null
  }
  const ordered: { group: G; parentId: string | null }[] = []
  for (const group of groups) {
    if (parentOf(group)) continue
    ordered.push({ group, parentId: null })
    for (const child of groups) {
      if (parentOf(child) === group.id) ordered.push({ group: child, parentId: group.id })
    }
  }
  return ordered
}

// What the tabs view shows when groups sit inside groups: one tab per
// top-level group, and under each tab the groups inside it. Follows
// nestGroups, so tabs and sections agree on what is nested.
export interface GroupTabTree<G> {
  // The groups that get a tab, in order
  tabs: G[]
  // Group ID -> the ID of the group whose tab shows it (its own, or its parent's)
  tabOf: Record<string, string>
  // Tab group ID -> the groups inside it, in order
  inside: Record<string, G[]>
}

export function groupTabs<G extends { id: string }>(
  groups: G[],
  parents: Record<string, string>
): GroupTabTree<G> {
  const tree: GroupTabTree<G> = { tabs: [], tabOf: {}, inside: {} }
  for (const { group, parentId } of nestGroups(groups, parents)) {
    if (parentId === null) {
      tree.tabs.push(group)
      tree.tabOf[group.id] = group.id
      tree.inside[group.id] = []
    } else {
      tree.tabOf[group.id] = parentId
      tree.inside[parentId].push(group)
    }
  }
  return tree
}
