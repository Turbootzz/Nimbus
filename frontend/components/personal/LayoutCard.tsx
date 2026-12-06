'use client'

import type { CardScale, CardSize, Kpi, Tile, WidgetTypeMeta } from '@/types'
import ServiceCard from '@/components/ServiceCard'
import WidgetCard from '@/components/widgets/WidgetCard'
import { isServiceEffectivelyMonitored, type GroupMonitoringMap } from '@/lib/monitoring'
import { snapshotKey, type SnapshotMap } from '@/hooks/useDashboardStream'

interface LayoutCardProps {
  tile: Tile
  // The card design that suits the cell of the tile (lib/layout sizeVariant)
  size: CardSize
  openInNewTab: boolean
  cardScale: CardScale
  groupMonitoringMap?: GroupMonitoringMap
  widgetTypes?: Record<string, WidgetTypeMeta>
  snapshots?: SnapshotMap
  integrationKpis?: Record<string, Kpi[]>
}

// Personal fork (docs/PERSONAL.md): the card of a tile on a tab with a free
// layout. The same cards as the standard grid, never in their own edit mode:
// LayoutBoard puts its controls over them and gives them their cell.
export default function LayoutCard({
  tile,
  size,
  openInNewTab,
  cardScale,
  groupMonitoringMap,
  widgetTypes,
  snapshots,
  integrationKpis,
}: LayoutCardProps) {
  if (tile.kind === 'widget') {
    const meta = widgetTypes?.[tile.widget.type]
    const allowed = meta?.allowed_sizes
    // A widget draws itself for the sizes its type allows
    const cardSize = !allowed || allowed.includes(size) ? size : tile.widget.card_size
    return (
      <WidgetCard
        widget={{ ...tile.widget, card_size: cardSize }}
        meta={meta}
        snapshot={snapshots?.[snapshotKey('widget', tile.widget.id)]}
        openInNewTab={openInNewTab}
        cardScale={cardScale}
      />
    )
  }

  const service = tile.service
  const integrationId = service.integration_id
  const kpiDefs = integrationId ? integrationKpis?.[integrationId] : undefined
  const kpis =
    integrationId && kpiDefs
      ? { kpis: kpiDefs, snapshot: snapshots?.[snapshotKey('integration', integrationId)] }
      : undefined
  return (
    <ServiceCard
      // Services have no 1x2 design; the compact one suits a narrow cell of any height
      service={{ ...service, card_size: size === '1x2' ? '1x1' : size }}
      openInNewTab={openInNewTab}
      cardScale={cardScale}
      isMonitored={isServiceEffectivelyMonitored(service, groupMonitoringMap)}
      kpis={kpis}
    />
  )
}
