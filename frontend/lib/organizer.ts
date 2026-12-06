import { groupTabs } from '@/lib/personal'

// Personal fork (docs/PERSONAL.md): the organizer shows every tab with the
// sections inside it and lets them be moved around. A move is worked out
// here as a plan: the new order of all the groups and, when a group changes
// tab, its new parent. The dashboard carries the plan out.

export interface GroupPlan {
  // Every group ID, tabs in order, each followed by its sections
  order: string[]
  // The group that changes parent; '' makes it a tab of its own
  parent?: { id: string; parentId: string }
}

interface Movable {
  id: string
  is_default?: boolean
}

interface Branch {
  id: string
  sections: string[]
}

function tree<G extends Movable>(groups: G[], parents: Record<string, string>): Branch[] {
  const tabs = groupTabs(groups, parents)
  return tabs.tabs.map((tab) => ({
    id: tab.id,
    sections: tabs.inside[tab.id].map((section) => section.id),
  }))
}

const flat = (branches: Branch[]) => branches.flatMap((branch) => [branch.id, ...branch.sections])

// null when nothing would change
function plan<G extends Movable>(
  groups: G[],
  parents: Record<string, string>,
  branches: Branch[],
  id: string,
  parentId: string
): GroupPlan | null {
  const before = tree(groups, parents)
  const was = before.find((branch) => branch.sections.includes(id))?.id ?? ''
  const order = flat(branches)
  const moved = order.some((groupId, i) => groupId !== flat(before)[i])
  if (!moved && was === parentId) return null
  return { order, ...(was !== parentId && { parent: { id, parentId } }) }
}

// Takes a group out of where it is; null if it can't move (not there, or the
// default group, which is always a tab)
function lift(branches: Branch[], id: string): Branch | null {
  const at = branches.findIndex((branch) => branch.id === id)
  if (at >= 0) return branches.splice(at, 1)[0]
  for (const branch of branches) {
    const index = branch.sections.indexOf(id)
    if (index >= 0) {
      branch.sections.splice(index, 1)
      return { id, sections: [] }
    }
  }
  return null
}

// Makes a group a section of a tab, before another of its sections or last.
// A tab that has sections can't go inside another: groups nest one level deep.
export function planSection<G extends Movable>(
  groups: G[],
  parents: Record<string, string>,
  id: string,
  tabId: string,
  beforeId?: string
): GroupPlan | null {
  const branches = tree(groups, parents)
  if (id === tabId || id === beforeId || groups.find((group) => group.id === id)?.is_default) {
    return null
  }
  if (branches.find((branch) => branch.id === id)?.sections.length) return null
  if (!lift(branches, id)) return null
  const target = branches.find((branch) => branch.id === tabId)
  if (!target) return null
  const at = beforeId ? target.sections.indexOf(beforeId) : -1
  if (at < 0) target.sections.push(id)
  else target.sections.splice(at, 0, id)
  return plan(groups, parents, branches, id, tabId)
}

// Makes a group a tab, or moves a tab: before another tab, or last. Its
// sections go with it.
export function planTab<G extends Movable>(
  groups: G[],
  parents: Record<string, string>,
  id: string,
  beforeId?: string
): GroupPlan | null {
  const branches = tree(groups, parents)
  if (id === beforeId) return null
  const branch = lift(branches, id)
  if (!branch) return null
  const at = beforeId ? branches.findIndex((other) => other.id === beforeId) : -1
  if (at < 0) branches.push(branch)
  else branches.splice(at, 0, branch)
  return plan(groups, parents, branches, id, '')
}
