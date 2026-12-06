'use client'

import type { ReactNode } from 'react'
import type { Group, Tile, TileStyle } from '@/types'
import { tileGroupId } from '@/lib/tiles'
import { groupColor } from '@/lib/tile-styles'

interface SubgroupSectionsProps {
  // The group of the tab
  group: Group
  // The groups inside it, in order
  subgroups: Group[]
  // The tiles of the tab: those of the group and of the groups inside it
  tiles: Tile[]
  // Renders a grid of tiles
  children: (tiles: Tile[], tileStyle?: TileStyle) => ReactNode
}

// Personal fork (docs/PERSONAL.md): in the tabs view, the groups inside the
// group of a tab show on its page, each under a heading with its name. The
// tiles of the group itself come first, without a heading.
export default function SubgroupSections({
  group,
  subgroups,
  tiles,
  children,
}: SubgroupSectionsProps) {
  const inside = new Set(subgroups.map((subgroup) => subgroup.id))
  const own = tiles.filter((tile) => !inside.has(tileGroupId(tile) ?? ''))
  const blocks = subgroups
    .map((subgroup) => ({
      subgroup,
      tiles: tiles.filter((tile) => tileGroupId(tile) === subgroup.id),
    }))
    // A group with nothing in it gets no heading: there is nothing to label
    .filter((block) => block.tiles.length > 0)

  return (
    <div>
      {own.length > 0 && (
        <div style={groupColor(group.color)}>{children(own, group.tile_style)}</div>
      )}
      {blocks.map(({ subgroup, tiles: subgroupTiles }) => (
        <section key={subgroup.id} aria-label={subgroup.name} className="mt-6 first:mt-0">
          <h3 className="wallpaper-surface wallpaper:rounded-lg wallpaper:px-2 wallpaper:py-1.5 mb-3 flex items-center gap-2">
            <span
              className="h-2.5 w-2.5 shrink-0 rounded-full"
              style={{ backgroundColor: subgroup.color }}
              aria-hidden="true"
            />
            <span className="text-text-secondary truncate text-xs font-semibold tracking-wider uppercase">
              {subgroup.name}
            </span>
            <span className="text-text-muted text-xs tabular-nums">{subgroupTiles.length}</span>
            <span className="border-card-border h-px flex-1 border-t" aria-hidden="true" />
          </h3>
          <div style={groupColor(subgroup.color)}>
            {children(subgroupTiles, subgroup.tile_style)}
          </div>
        </section>
      ))}
    </div>
  )
}
