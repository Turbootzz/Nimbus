import { useSyncExternalStore } from 'react'

// Personal fork (docs/PERSONAL.md): the page behind the open tab, painted
// with a gradient made from the color of its group. `contrast` goes from the
// color to one far from it on the color wheel, `analogous` to one near it,
// `mono` stays on it. A choice of this browser, kept in localStorage; on,
// with contrast, until one is made.
export type Backdrop = 'contrast' | 'analogous' | 'mono' | 'off'
export const BACKDROPS: Backdrop[] = ['contrast', 'analogous', 'mono', 'off']

const KEY = 'nimbus-group-backdrop'
const DEFAULT: Backdrop = 'contrast'
let current: Backdrop | null = null
const listeners = new Set<() => void>()

function read(): Backdrop {
  try {
    const stored = localStorage.getItem(KEY) as Backdrop | null
    return stored && BACKDROPS.includes(stored) ? stored : DEFAULT
  } catch {
    return DEFAULT
  }
}

export function setBackdrop(next: Backdrop) {
  current = next
  try {
    localStorage.setItem(KEY, next)
  } catch {
    // No storage (private mode): the choice lasts while the page is open
  }
  listeners.forEach((listener) => listener())
}

// Forgets what was read, for tests that change the storage
export function resetBackdrop() {
  current = null
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useBackdrop(): Backdrop {
  return useSyncExternalStore(
    subscribe,
    () => (current ??= read()),
    () => 'off' as Backdrop
  )
}

// A color as lightness (0 to 1), chroma (0 gray, about 0.3 the most vivid)
// and hue (degrees). In OKLCH, equal steps look equal: two colors of one
// lightness are as light as each other whatever their hue, which hex and
// HSL do not give (their yellow is far lighter than their blue).
export interface Lch {
  l: number
  c: number
  h: number
}

// toLch reads #rgb or #rrggbb; null for anything else
export function toLch(color: string | undefined): Lch | null {
  const hex = color?.trim().match(/^#([0-9a-f]{3}|[0-9a-f]{6})$/i)?.[1]
  if (!hex) return null
  const full = hex.length === 3 ? [...hex].map((digit) => digit + digit).join('') : hex
  const [r, g, b] = [0, 2, 4].map((at) => {
    const channel = parseInt(full.slice(at, at + 2), 16) / 255
    return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
  })
  const long = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const medium = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const short = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  const lightness = 0.2104542553 * long + 0.793617785 * medium - 0.0040720468 * short
  const greenRed = 1.9779984951 * long - 2.428592205 * medium + 0.4505937099 * short
  const blueYellow = 0.0259040371 * long + 0.7827717662 * medium - 0.808675766 * short
  const chroma = Math.hypot(greenRed, blueYellow)
  const hue = chroma < 0.0001 ? 0 : (Math.atan2(blueYellow, greenRed) * 180) / Math.PI
  return { l: lightness, c: chroma, h: (hue + 360) % 360 }
}

const clamp = (value: number, low: number, high: number) => Math.min(high, Math.max(low, value))
const css = ({ l, c, h }: Lch) =>
  `oklch(${+l.toFixed(3)} ${+c.toFixed(3)} ${+(((h % 360) + 360) % 360).toFixed(1)})`

// partnerHue is the hue the gradient ends on. A neighbor is a short step
// round the color wheel, always the same way. The contrast is a long one,
// short of the opposite (opposites meet in gray) and taken the way that
// ends well: the cool colors, from green to purple, go on to a warm one
// (violet to amber, blue to orange), and the warm ones back to a cool one
// (orange to violet, red to blue). The other way round gives red with green.
export function partnerHue(hue: number, backdrop: Backdrop): number {
  if (backdrop === 'analogous') return hue + 50
  if (backdrop !== 'contrast') return hue
  return hue >= 110 && hue < 330 ? hue + 135 : hue - 135
}

// backdropStops are the four colors of the gradient, from one corner of the
// page to the other, for the light theme and for the dark one: a deep shade
// of the color, the color, its partner, and a pale end. Null when there is
// no color to start from.
export function backdropStops(
  color: string | undefined,
  backdrop: Backdrop
): { light: string[]; dark: string[] } | null {
  const base = toLch(color)
  if (!base || backdrop === 'off') return null
  const { l, c, h } = base
  const partner = partnerHue(h, backdrop)
  // As vivid as the color lets it be: a group in gray gets a gray gradient,
  // not a color nobody chose
  const vivid = (low: number, high: number, share: number) =>
    Math.min(clamp(c * share, low, high), c * 1.5)
  return {
    // Under dark cards with light text: deep, and never near white
    dark: [
      { l: 0.18, c: Math.min(c * 0.5, 0.05), h },
      { l: clamp(l * 0.85, 0.38, 0.52), c: c * 0.9, h },
      { l: 0.65, c: vivid(0.1, 0.15, 0.65), h: partner },
      { l: 0.74, c: Math.min(c, 0.02), h: partner },
    ].map(css),
    // Under light cards with dark text: the same colors, washed out
    light: [
      { l: 0.93, c: Math.min(c, 0.04), h },
      { l: 0.8, c: Math.min(c, 0.12), h },
      { l: 0.86, c: vivid(0.07, 0.11, 0.5), h: partner },
      { l: 0.985, c: Math.min(c, 0.01), h: partner },
    ].map(css),
  }
}
