'use client'

import { useEffect } from 'react'
import { backdropStops, useBackdrop } from '@/lib/group-backdrop'

interface GroupBackdropProps {
  // The color of the group whose tab is open; none, no backdrop
  color?: string
  // The cards are see-through already (Settings → Appearance): theirs is kept
  glass?: boolean
}

const STOPS = [1, 2, 3, 4]

// Personal fork (docs/PERSONAL.md): paints the page behind the open tab with
// a gradient made from the color of its group. It only hands the colors to
// styles/globals.css, which draws them in place of the wallpaper and, when
// the cards are opaque, makes them see-through so the gradient shows.
// Renders nothing; what it sets on <html> goes when it does.
export default function GroupBackdrop({ color, glass }: GroupBackdropProps) {
  const backdrop = useBackdrop()

  useEffect(() => {
    const stops = backdropStops(color, backdrop)
    if (!stops) return
    const root = document.documentElement
    for (const at of STOPS) {
      root.style.setProperty(`--backdrop-light-${at}`, stops.light[at - 1])
      root.style.setProperty(`--backdrop-dark-${at}`, stops.dark[at - 1])
    }
    root.setAttribute('data-group-backdrop', glass ? '' : 'glass')
    return () => {
      root.removeAttribute('data-group-backdrop')
      for (const at of STOPS) {
        root.style.removeProperty(`--backdrop-light-${at}`)
        root.style.removeProperty(`--backdrop-dark-${at}`)
      }
    }
  }, [color, backdrop, glass])

  return null
}
