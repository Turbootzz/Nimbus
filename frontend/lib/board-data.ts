import { api } from '@/lib/api'
import { boardKeys, boardParam } from '@/lib/boards'
import { mergeNewer } from '@/hooks/useDashboardStream'
import { pageMemory } from '@/lib/page-memory'
import type { Board } from '@/types'

export const requestBoard = (boardId?: string) =>
  Promise.all([api.getServices(boardId), api.getGroups(boardId), api.getWidgets(boardId)])

/**
 * Loads a board the user is about to open (the pointer is on its link), so it
 * is there when they do. The board itself loads again once it is open.
 */
export async function preloadBoard(board: Board) {
  const boardId = boardParam(board)
  const keys = boardKeys(boardId)
  const memory = pageMemory()
  if (memory.has(keys.services) || memory.has(keys.loading)) return

  const load = requestBoard(boardId)
  memory.set(keys.loading, load)
  const live = api.getDashboardData(boardId)
  const [services, groups, widgets] = await load
  memory.delete(keys.loading)
  // Opened meanwhile: what is on screen is newer
  if (memory.has(keys.services)) return
  if (!services.data || !groups.data || !widgets.data) return
  memory.set(keys.services, services.data)
  memory.set(keys.groups, groups.data)
  memory.set(keys.widgets, widgets.data)

  const { data: snapshots } = await live
  if (snapshots && !memory.has(keys.snapshots)) {
    memory.set(keys.snapshots, mergeNewer({}, snapshots))
  }
}

/** The first load of a board that opens: the one preloadBoard started, if any */
export function loadBoard(boardId?: string): ReturnType<typeof requestBoard> {
  const started = pageMemory().get(boardKeys(boardId).loading)
  return (started as ReturnType<typeof requestBoard> | undefined) ?? requestBoard(boardId)
}
