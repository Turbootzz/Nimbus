'use client'

import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from 'react'

export interface TileMenuDestinations {
  // The heading of a group of destinations: this tab, or the name of another
  label: string
  options: { id: string; name: string }[]
}

interface TileMenuProps {
  // Where it opens: under a button, or at the pointer
  at: { x: number; y: number }
  // The name of the tile, and of the menu for who can't see it
  title: string
  label: string
  children: ReactNode
  onClose: () => void
}

const WIDTH = 232

// Personal fork (docs/PERSONAL.md): the actions of a tile of a free layout,
// in words. Opens from its button, with the right button of the mouse, or
// with Enter on the tile.
export default function TileMenu({ at, title, label, children, onClose }: TileMenuProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [place, setPlace] = useState({ top: at.y, left: at.x })

  // Kept on screen: its height is only known once drawn
  useLayoutEffect(() => {
    const height = ref.current?.offsetHeight ?? 0
    setPlace({
      top: Math.max(8, Math.min(at.y, window.innerHeight - height - 8)),
      left: Math.max(8, Math.min(at.x, window.innerWidth - WIDTH - 8)),
    })
  }, [at.x, at.y])

  useEffect(() => {
    const outside = (event: PointerEvent) => {
      if (!ref.current?.contains(event.target as Node)) onClose()
    }
    const escape = (event: globalThis.KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    // After the click that opened it
    const timer = setTimeout(() => window.addEventListener('pointerdown', outside), 0)
    window.addEventListener('keydown', escape)
    window.addEventListener('scroll', onClose, true)
    ref.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus()
    return () => {
      clearTimeout(timer)
      window.removeEventListener('pointerdown', outside)
      window.removeEventListener('keydown', escape)
      window.removeEventListener('scroll', onClose, true)
    }
  }, [onClose])

  // Up and down walk its items, as in any menu
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    if ((event.target as HTMLElement).tagName === 'SELECT') return
    const items = [
      ...(ref.current?.querySelectorAll<HTMLElement>('[role="menuitem"], select') ?? []),
    ].filter((item) => !(item as HTMLButtonElement).disabled)
    if (items.length === 0) return
    event.preventDefault()
    const at = items.indexOf(document.activeElement as HTMLElement)
    const next = event.key === 'ArrowDown' ? at + 1 : at - 1
    items[(next + items.length) % items.length].focus()
  }

  return (
    <div
      ref={ref}
      role="menu"
      aria-label={label}
      className="border-card-border bg-card fixed z-50 rounded-lg border p-1.5 shadow-lg"
      style={{ top: place.top, left: place.left, width: WIDTH }}
      onKeyDown={onKeyDown}
      onContextMenu={(event) => event.preventDefault()}
    >
      <p className="text-text-muted truncate px-2 pt-1 pb-1.5 text-[11px] font-semibold tracking-wider uppercase">
        {title}
      </p>
      {children}
    </div>
  )
}

export const tileMenuItem =
  'text-text-primary hover:bg-card-hover focus-visible:bg-card-hover flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-sm outline-none disabled:opacity-40'
