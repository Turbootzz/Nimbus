import { useSyncExternalStore } from 'react'

// Personal fork (docs/PERSONAL.md): how the group tabs are laid out.
// row: one line that scrolls, as upstream. wrap: as many lines as the tabs
// need. side: a list beside the tiles. A choice of this browser, kept in
// localStorage; `wrap` until one is made, so no tab is ever cut off.
export type TabBar = 'wrap' | 'side' | 'row'
export const TAB_BARS: TabBar[] = ['wrap', 'side', 'row']

const KEY = 'nimbus-tab-bar'
const DEFAULT: TabBar = 'wrap'
let current: TabBar | null = null
const listeners = new Set<() => void>()

function read(): TabBar {
  try {
    const stored = localStorage.getItem(KEY) as TabBar | null
    return stored && TAB_BARS.includes(stored) ? stored : DEFAULT
  } catch {
    return DEFAULT
  }
}

export function setTabBar(next: TabBar) {
  current = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    // No storage (private mode): the choice lasts while the page is open
  }
  listeners.forEach((listener) => listener())
}

// Forgets what was read, for tests that change the storage
export function resetTabBar() {
  current = null
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useTabBar(): TabBar {
  return useSyncExternalStore(
    subscribe,
    () => (current ??= read()),
    () => DEFAULT
  )
}
