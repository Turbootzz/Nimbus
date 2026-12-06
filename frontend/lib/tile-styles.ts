import type { CSSProperties } from 'react'
import type { CardSize, PersonalTileStyle, TileStyle } from '@/types'

// Personal fork (docs/PERSONAL.md): the tile styles on top of upstream's
// cards and chips, in the order the group form offers them. The server has
// the same list (models.PersonalTileStyles, migration 900006).
export const PERSONAL_TILE_STYLES: PersonalTileStyle[] = [
  'compact',
  'list',
  'detail',
  'banner',
  'featured',
  'actions',
  'icons',
  'dock',
  'pill',
  'status',
  'monitor',
  'table',
]

export function isPersonalTileStyle(style: TileStyle | undefined): style is PersonalTileStyle {
  return !!style && (PERSONAL_TILE_STYLES as string[]).includes(style)
}

// Cards are the only style whose tiles share one grid with the widgets; in
// every other style the services come first and the widgets after them
export function servicesComeFirst(style: TileStyle | undefined): boolean {
  return !!style && style !== 'cards'
}

// The compact style keeps the width of a card and drops its height
export function isWide(size: CardSize | undefined): boolean {
  return (size ?? '2x1').startsWith('2')
}

// The size that gives a service the other width. Only 1x1 and 2x1: a
// service has no 1x2, so a 2x2 card that is made narrow comes back as 2x1.
export function otherWidth(size: CardSize | undefined): CardSize {
  return isWide(size) ? '1x1' : '2x1'
}

// The host of a service's address, for the styles that show where a link goes
export function hostOf(url: string): string {
  try {
    return new URL(url).host
  } catch {
    return url
  }
}

// The color of a group, for the tiles drawn inside the element that carries
// it; the pill style paints with it (styles/globals.css)
export function groupColor(color: string | undefined): CSSProperties | undefined {
  return color ? ({ '--group-color': color } as CSSProperties) : undefined
}
