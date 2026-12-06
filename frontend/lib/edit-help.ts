import { useSyncExternalStore } from 'react'

// Personal fork (docs/PERSONAL.md): the tips of edit mode. Shown until they
// are closed, and then only when asked for; a choice of this browser, kept
// in localStorage.
const KEY = 'nimbus-edit-help'
let current: boolean | null = null
const listeners = new Set<() => void>()

function read(): boolean {
  try {
    return localStorage.getItem(KEY) !== 'closed'
  } catch {
    return true
  }
}

export function setEditHelp(shown: boolean) {
  current = shown
  try {
    localStorage.setItem(KEY, shown ? 'open' : 'closed')
  } catch {
    // No storage (private mode): the choice lasts while the page is open
  }
  listeners.forEach((listener) => listener())
}

// Forgets what was read, for tests that change the storage
export function resetEditHelp() {
  current = null
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useEditHelp(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => (current ??= read()),
    () => false
  )
}
