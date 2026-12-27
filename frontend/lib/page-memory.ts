import { useEffect, useRef, useState } from 'react'

// What pages showed last, so a page that was open before is there at once and
// refreshes behind that. In memory only: a reload forgets it, and so does a
// change of session, so nobody sees what someone else had on screen.

// Replaced, not emptied: a page that is still open when the session changes
// goes on with the memory it started with, and leaves nothing in the new one
let memory = new Map<string, unknown>()
let owner: string | null = null

export function forgetPages() {
  memory = new Map()
  owner = null
}

// Another tab can sign someone else in: this one finds out from its next
// answer about the current user
export const openedForAnother = (userId: string): boolean => !!owner && owner !== userId

export function bindPagesTo(userId: string) {
  if (openedForAnother(userId)) forgetPages()
  owner = userId
}

export const pageMemory = (): Map<string, unknown> => memory

/**
 * useState that starts with the value it had when this page was last open;
 * `known` tells whether there was one. Only what was set is remembered, not
 * `initial`: a load that failed is no answer. The key is read once.
 */
export function useRemembered<T>(key: string, initial: T) {
  const [slot] = useState(() => ({ key, initial, store: memory, known: memory.has(key) }))
  const [value, setValue] = useState<T>(slot.known ? (slot.store.get(slot.key) as T) : slot.initial)
  const seen = useRef(value)
  useEffect(() => {
    if (value === seen.current) return
    seen.current = value
    slot.store.set(slot.key, value)
  }, [slot, value])
  return [value, setValue, slot.known] as const
}
