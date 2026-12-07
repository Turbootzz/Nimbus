'use client'

import { useEffect, useState, type ReactNode } from 'react'
import { useTranslations } from 'next-intl'
import { useSortable } from '@dnd-kit/sortable'
import {
  ArrowPathIcon,
  ArrowTopRightOnSquareIcon,
  ChevronDownIcon,
  ChevronUpIcon,
  ClipboardIcon,
  PencilIcon,
  WrenchIcon,
} from '@heroicons/react/24/outline'
import { Bars3Icon } from '@heroicons/react/24/solid'
import type { CardSize, MetricsResponse, PersonalTileStyle, Service } from '@/types'
import ServiceIcon from '@/components/ServiceIcon'
import ServiceBadges from '@/components/personal/ServiceBadges'
import LoginAccountLine, { useLoginAccount } from '@/components/personal/LoginAccountLine'
import { useServiceDetail } from '@/components/ServiceHoverDetail'
import { useBoardReadOnly } from '@/lib/dashboard-store'
import { isServiceEffectivelyMonitored, type GroupMonitoringMap } from '@/lib/monitoring'
import { inMaintenance, loadPersonalData, personalApi, usePersonalData } from '@/lib/personal'
import { loadServiceDetail } from '@/lib/service-detail'
import { getResponseTimeColor, getStatusBgColor, getStatusColor } from '@/lib/status-utils'
import { hostOf, isWide, otherWidth } from '@/lib/tile-styles'
import { tileKey } from '@/lib/tiles'

// Personal fork (docs/PERSONAL.md): twelve more ways to draw the services of
// a group, chosen per group like cards and chips. All of them are links to
// the service; they differ in how much they show around the name. In edit
// mode every tile gets a handle to drag it and a pencil to edit it.

interface StyledTilesProps {
  tileStyle: PersonalTileStyle
  services: Service[]
  openInNewTab: boolean
  isEditMode?: boolean
  enableCardResizing?: boolean
  groupMonitoringMap?: GroupMonitoringMap
  onEditService?: (service: Service) => void
  onSizeChange?: (id: string, newSize: CardSize) => void
}

// What a tile needs besides its service
interface TileProps {
  service: Service
  monitored: boolean
  openInNewTab: boolean
  // Set in edit mode
  edit?: EditProps
}

interface EditProps {
  dragHandleProps: Record<string, unknown>
  onEdit?: (service: Service) => void
}

// The layout of the tiles of each style. The columns follow the width the
// tiles are given, not the width of the screen (container queries, on the
// wrapper StyledTiles draws): a group may be the whole page, or a section of
// a free layout that takes a third of it. Wide, they are what they were
// when they followed the screen.
const containers: Record<PersonalTileStyle, string> = {
  list: 'grid grid-cols-1 gap-x-3 gap-y-1 @3xl:grid-cols-2',
  icons:
    'grid grid-cols-3 gap-2 @md:grid-cols-4 @xl:grid-cols-6 @6xl:grid-cols-8 @7xl:grid-cols-10',
  compact: 'grid grid-cols-2 gap-2 @xl:grid-cols-4 @5xl:grid-cols-6 @7xl:grid-cols-8',
  monitor: 'grid grid-cols-1 gap-2 @2xl:grid-cols-2 @5xl:grid-cols-3',
  banner: 'flex flex-col gap-2',
  dock: 'glass-card border-card-border inline-flex max-w-full flex-wrap items-center gap-1 rounded-2xl border p-2',
  pill: 'flex flex-wrap gap-2',
  status: 'grid grid-cols-2 gap-x-4 gap-y-1 @lg:grid-cols-3 @3xl:grid-cols-4 @6xl:grid-cols-6',
  detail: 'grid grid-cols-1 gap-3 @xl:grid-cols-2 @5xl:grid-cols-3',
  featured: 'grid grid-cols-1 gap-3 @4xl:grid-cols-3',
  table: 'glass-card border-card-border overflow-hidden rounded-xl border',
  actions: 'grid grid-cols-1 gap-3 @xl:grid-cols-2 @5xl:grid-cols-3',
}

// ---------------------------------------------------------------- pieces

function StatusDot({
  service,
  monitored,
  className = 'h-2 w-2',
}: {
  service: Service
  monitored: boolean
  className?: string
}) {
  const t = useTranslations('services')
  return (
    <>
      <span
        className={`shrink-0 rounded-full ${className} ${monitored ? getStatusBgColor(service.status) : 'bg-gray-400'}`}
        aria-hidden="true"
      />
      <span className="sr-only">
        {monitored ? t(`status.${service.status}`) : t('status.notMonitored')}
      </span>
    </>
  )
}

function Handle({ edit, name }: { edit: EditProps; name: string }) {
  const t = useTranslations('services')
  return (
    <div
      {...edit.dragHandleProps}
      aria-label={t('tile.move', { name })}
      className="shrink-0 cursor-grab touch-none active:cursor-grabbing"
      onClick={(e) => e.stopPropagation()}
      onTouchStart={(e) => e.stopPropagation()}
    >
      <Bars3Icon className="text-text-muted h-4 w-4" />
    </div>
  )
}

function Pencil({ edit, service }: { edit: EditProps; service: Service }) {
  const t = useTranslations('services')
  if (!edit.onEdit) return null
  return (
    <button
      type="button"
      onClick={() => edit.onEdit?.(service)}
      className="text-text-muted hover:text-text-primary shrink-0 transition-colors"
      aria-label={t('tile.edit', { name: service.name })}
    >
      <PencilIcon className="h-4 w-4" />
    </button>
  )
}

// A tile that is one link: in edit mode the same box with a dashed border,
// a handle before the content and a pencil after it
function LinkTile({
  service,
  monitored,
  openInNewTab,
  edit,
  className,
  idle = 'hover:border-primary',
  title,
  extra,
  children,
}: TileProps & {
  className: string
  // Classes only for the tile as a link (hover, a border that is not drawn)
  idle?: string
  title?: string
  extra?: ReactNode
  children: ReactNode
}) {
  // URL, latency, uptime and last error, on hover, focus or a long press
  const detail = useServiceDetail(service, monitored, !edit)
  if (edit) {
    return (
      <div className={`${className} border-card-border border-dashed`}>
        <Handle edit={edit} name={service.name} />
        {children}
        {extra}
        <Pencil edit={edit} service={service} />
      </div>
    )
  }
  return (
    <>
      <a
        href={service.url}
        target={openInNewTab ? '_blank' : '_self'}
        {...(openInNewTab && { rel: 'noopener noreferrer' })}
        {...detail.triggerProps}
        title={title}
        className={`${className} ${idle} transition-colors`}
      >
        {children}
      </a>
      {detail.popover}
    </>
  )
}

// A tile that can be dragged in edit mode. className is the place of the
// tile in the layout of its style (a column span, for instance).
function Sortable({
  id,
  className = 'max-w-full min-w-0',
  children,
}: {
  id: string
  className?: string
  children: (dragHandleProps: Record<string, unknown>) => ReactNode
}) {
  const { attributes, listeners, setNodeRef, isDragging } = useSortable({ id })
  return (
    <div
      ref={setNodeRef}
      style={{ opacity: isDragging ? 0.4 : 1, transition: 'opacity 150ms ease' }}
      className={className}
    >
      {children({ ...attributes, ...listeners })}
    </div>
  )
}

const box = 'glass-card border-card-border border'

// ---------------------------------------------------------------- styles

// One row each: icon, name, what it is, status
function ListTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile {...props} className={`${box} flex min-w-0 items-center gap-3 rounded-lg px-3 py-2`}>
      <ServiceIcon service={service} size="xs" className="shrink-0" />
      <span className="text-text-primary truncate text-sm font-medium">{service.name}</span>
      <ServiceBadges serviceId={service.id} />
      <span className="text-text-muted ml-auto min-w-0 truncate pl-2 text-xs">
        {service.description}
      </span>
      <StatusDot service={service} monitored={monitored} />
    </LinkTile>
  )
}

// A launcher: the icon with the name under it
function IconTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile
      {...props}
      idle="hover:bg-card-hover wallpaper:hover:bg-card-hover border-transparent"
      className="wallpaper-surface relative flex min-w-0 flex-col items-center gap-2 rounded-xl border p-3 text-center"
    >
      <ServiceIcon service={service} size="sm" className="shrink-0" />
      <span className="text-text-primary line-clamp-2 text-xs font-medium break-words">
        {service.name}
      </span>
      {monitored && (
        <span className="absolute top-2 right-2 flex">
          <StatusDot service={service} monitored />
        </span>
      )}
    </LinkTile>
  )
}

// Half the height of a card: icon, name and one line of description. Takes
// one or two columns, like the width of a card.
function CompactTile({
  wide,
  onToggleWidth,
  ...props
}: TileProps & { wide: boolean; onToggleWidth?: () => void }) {
  const t = useTranslations('personal.tiles')
  const { service, monitored } = props
  const width = onToggleWidth && (
    <button
      type="button"
      onClick={onToggleWidth}
      className="bg-primary shrink-0 rounded px-1.5 py-0.5 text-xs font-medium text-white"
      aria-label={t('width', { name: service.name })}
    >
      {wide ? '2x' : '1x'}
    </button>
  )
  return (
    <LinkTile
      {...props}
      extra={width}
      className={`${box} flex h-full min-w-0 items-center gap-3 rounded-lg px-3 py-2`}
    >
      <ServiceIcon service={service} size="s" className="shrink-0" />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1">
          <span className="text-text-primary truncate text-sm font-medium">{service.name}</span>
          <ServiceBadges serviceId={service.id} />
        </span>
        {wide && service.description && (
          <span className="text-text-secondary block truncate text-xs">{service.description}</span>
        )}
      </span>
      <StatusDot service={service} monitored={monitored} />
    </LinkTile>
  )
}

// How a service did in each of the last 24 hours
function UptimeBars({ service }: { service: Service }) {
  const t = useTranslations('personal.tiles')
  // undefined while loading, null when it can't be loaded
  const [detail, setDetail] = useState<MetricsResponse | null | undefined>(undefined)
  useEffect(() => {
    let current = true
    loadServiceDetail(service.id).then((loaded) => {
      if (current) setDetail(loaded)
    })
    return () => {
      current = false
    }
    // A change of status is a new check: what was loaded is a point behind
  }, [service.id, service.status])

  if (detail === undefined) return <span className="block h-3" />
  if (!detail || detail.total_checks === 0) {
    return <span className="text-text-muted block h-3 text-xs leading-3">{t('noHistory')}</span>
  }
  const uptime = Math.round(detail.uptime_percentage * 10) / 10
  return (
    <span
      role="img"
      aria-label={t('uptime', { percent: uptime })}
      title={t('uptime', { percent: uptime })}
      className="flex h-3 items-stretch gap-px"
    >
      {detail.data_points.map((point) => (
        <span
          key={point.timestamp}
          className={`w-1 rounded-sm ${
            point.check_count === 0
              ? 'bg-gray-400/40'
              : point.uptime_percentage >= 100
                ? 'bg-success'
                : point.uptime_percentage > 0
                  ? 'bg-warning'
                  : 'bg-error'
          }`}
        />
      ))}
    </span>
  )
}

// A row per service with its last 24 hours and its latency
function MonitorTile(props: TileProps) {
  const t = useTranslations('services')
  const { service, monitored } = props
  return (
    <LinkTile {...props} className={`${box} flex min-w-0 items-center gap-3 rounded-lg px-3 py-2`}>
      <ServiceIcon service={service} size="s" className="shrink-0" />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1">
          <span className="text-text-primary truncate text-sm font-medium">{service.name}</span>
          <ServiceBadges serviceId={service.id} />
        </span>
        {monitored ? (
          <UptimeBars service={service} />
        ) : (
          <span className="text-text-muted block h-3 text-xs leading-3">
            {t('tile.notMonitored')}
          </span>
        )}
      </span>
      {monitored && typeof service.response_time === 'number' && service.status === 'online' && (
        <span
          className={`shrink-0 text-xs tabular-nums ${getResponseTimeColor(service.response_time)}`}
        >
          {service.response_time}ms
        </span>
      )}
      <StatusDot service={service} monitored={monitored} />
    </LinkTile>
  )
}

// The status of a service in words, with its latency when it answers
function StatusText({ service, monitored }: { service: Service; monitored: boolean }) {
  const t = useTranslations('services')
  if (!monitored) {
    return <span className="text-text-muted shrink-0 text-xs">{t('tile.notMonitored')}</span>
  }
  return (
    <span className={`shrink-0 text-xs font-medium ${getStatusColor(service.status)}`}>
      {t(`status.${service.status}`)}
      {service.status === 'online' && typeof service.response_time === 'number' && (
        <span className="text-text-muted font-normal tabular-nums">
          {' '}
          · {service.response_time}ms
        </span>
      )}
    </span>
  )
}

// A row as wide as the page, for the few services that matter most
function BannerTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile {...props} className={`${box} flex min-w-0 items-center gap-4 rounded-xl px-4 py-3`}>
      <ServiceIcon service={service} size="sm" className="shrink-0" />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          <span className="text-text-primary truncate text-lg font-semibold">{service.name}</span>
          <ServiceBadges serviceId={service.id} />
        </span>
        {service.description && (
          <span className="text-text-secondary block truncate text-sm">{service.description}</span>
        )}
      </span>
      <StatusText service={service} monitored={monitored} />
    </LinkTile>
  )
}

// Only the icon; the name is its tooltip
function DockTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile
      {...props}
      title={service.name}
      idle="hover:bg-card-hover border-transparent"
      className="relative flex items-center gap-1 rounded-xl border p-2"
    >
      <ServiceIcon service={service} size="s" className="shrink-0" />
      <span className="sr-only">{service.name}</span>
      {monitored && (
        <span className="absolute top-1 right-1 flex">
          <StatusDot service={service} monitored />
        </span>
      )}
    </LinkTile>
  )
}

// The name on the color of its group (--group-color, set around the tiles)
function PillTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile
      {...props}
      idle=""
      className="personal-pill flex max-w-full items-center gap-2 rounded-full border px-3 py-1 text-sm"
    >
      <span className="text-text-primary truncate font-medium">{service.name}</span>
      {monitored && <StatusDot service={service} monitored />}
    </LinkTile>
  )
}

// Status and name, as many as fit: what is down shows at a glance
function StatusTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile
      {...props}
      idle="hover:bg-card-hover wallpaper:hover:bg-card-hover border-transparent"
      className="wallpaper-surface flex min-w-0 items-center gap-2 rounded-md border px-1.5 py-1 text-sm"
    >
      <StatusDot service={service} monitored={monitored} className="h-2.5 w-2.5" />
      <span
        className={`truncate ${monitored && service.status === 'offline' ? 'text-error font-medium' : 'text-text-primary'}`}
      >
        {service.name}
      </span>
      <ServiceBadges serviceId={service.id} />
    </LinkTile>
  )
}

function Tags({ serviceId }: { serviceId: string }) {
  const { tags } = usePersonalData()
  const own = tags[serviceId] ?? []
  if (own.length === 0) return null
  return (
    <span className="flex flex-wrap gap-1">
      {own.map((tag) => (
        <span key={tag} className="bg-card-hover text-text-secondary rounded px-1.5 py-0.5 text-xs">
          #{tag}
        </span>
      ))}
    </span>
  )
}

// A card that says what the service is for: the whole description, its
// tags and where it goes
function DetailTile(props: TileProps) {
  const { service, monitored } = props
  const account = useLoginAccount(service.id)
  return (
    <LinkTile {...props} className={`${box} flex h-full min-w-0 gap-3 rounded-xl p-4`}>
      <ServiceIcon service={service} size="s" className="shrink-0" />
      <span className="flex min-w-0 flex-1 flex-col gap-1.5">
        <span className="flex items-center gap-1.5">
          <span className="text-text-primary truncate font-semibold">{service.name}</span>
          <ServiceBadges serviceId={service.id} />
          <span className="ml-auto flex">
            <StatusDot service={service} monitored={monitored} />
          </span>
        </span>
        {service.description && (
          <span className="text-text-secondary line-clamp-3 text-sm">{service.description}</span>
        )}
        <Tags serviceId={service.id} />
        <span className="text-text-muted truncate text-xs">{hostOf(service.url)}</span>
        {/* The account it is signed in to with, and a button to copy its email */}
        {account && (
          <LoginAccountLine
            account={account}
            variant="row"
            inert={!!props.edit}
            className="mt-auto"
          />
        )}
      </span>
    </LinkTile>
  )
}

// The first service of the group, large
function FeaturedTile(props: TileProps) {
  const { service, monitored } = props
  return (
    <LinkTile {...props} className={`${box} flex h-full min-w-0 flex-col gap-3 rounded-xl p-5`}>
      <span className="flex items-start justify-between gap-2">
        <ServiceIcon service={service} size="md" className="shrink-0" />
        <StatusText service={service} monitored={monitored} />
      </span>
      <span className="flex items-center gap-1.5">
        <span className="text-text-primary truncate text-xl font-semibold">{service.name}</span>
        <ServiceBadges serviceId={service.id} />
      </span>
      {service.description && (
        <span className="text-text-secondary line-clamp-3 text-sm">{service.description}</span>
      )}
      <span className="text-text-muted mt-auto truncate text-xs">{hostOf(service.url)}</span>
    </LinkTile>
  )
}

const tableColumns =
  'grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-3 @xl:grid-cols-[minmax(0,2fr)_minmax(0,1.5fr)_minmax(0,1.5fr)_auto]'

// A row of the table: name, host, tags and status
function TableRow({ service, monitored, openInNewTab, edit }: TileProps) {
  const detail = useServiceDetail(service, monitored, !edit)
  return (
    <div role="row" className={`${tableColumns} border-card-border border-t py-2`}>
      <span role="cell" className="flex min-w-0 items-center gap-2">
        {edit && <Handle edit={edit} name={service.name} />}
        <ServiceIcon service={service} size="xs" className="shrink-0" />
        {edit ? (
          <span className="text-text-primary truncate text-sm font-medium">{service.name}</span>
        ) : (
          <a
            href={service.url}
            target={openInNewTab ? '_blank' : '_self'}
            {...(openInNewTab && { rel: 'noopener noreferrer' })}
            {...detail.triggerProps}
            className="text-text-primary hover:text-primary truncate text-sm font-medium"
          >
            {service.name}
          </a>
        )}
        <ServiceBadges serviceId={service.id} />
        {edit && <Pencil edit={edit} service={service} />}
      </span>
      <span role="cell" className="text-text-secondary hidden truncate text-xs @xl:block">
        {hostOf(service.url)}
      </span>
      <span role="cell" className="hidden min-w-0 @xl:block">
        <Tags serviceId={service.id} />
      </span>
      <span role="cell" className="flex items-center justify-end gap-2">
        <StatusText service={service} monitored={monitored} />
      </span>
      {!edit && detail.popover}
    </div>
  )
}

type SortKey = 'name' | 'host' | 'status'
// Offline first: it is what one looks for
const statusRank = { offline: 0, unknown: 1, online: 2 }

export function sortServices(
  services: Service[],
  key: SortKey,
  descending: boolean,
  isMonitored: (service: Service) => boolean
): Service[] {
  const rank = (service: Service) => (isMonitored(service) ? statusRank[service.status] : 3)
  const compare = (a: Service, b: Service) =>
    key === 'status'
      ? rank(a) - rank(b)
      : (key === 'host' ? hostOf(a.url) : a.name).localeCompare(
          key === 'host' ? hostOf(b.url) : b.name,
          undefined,
          { sensitivity: 'base' }
        )
  const sorted = [...services].sort(compare)
  return descending ? sorted.reverse() : sorted
}

// A card with the things one does to a service under it: open it, copy its
// address and, for its owner, check it now or pause its checks
function ActionsTile({ service, monitored, openInNewTab, edit }: TileProps) {
  const t = useTranslations('personal.tiles.actions')
  const readOnly = useBoardReadOnly()
  const { checks } = usePersonalData()
  const paused = inMaintenance(checks[service.id])
  const detail = useServiceDetail(service, monitored, !edit)
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState<'check' | 'maintenance' | null>(null)
  const [failed, setFailed] = useState(false)

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(service.url)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      setFailed(true)
    }
  }
  // Runs one request; the dashboard's own stream brings the new status
  const run = async (what: 'check' | 'maintenance') => {
    setBusy(what)
    setFailed(false)
    const response =
      what === 'check'
        ? await personalApi.checkNow(service.id)
        : await personalApi.setMaintenance(service.id, paused ? 0 : 60)
    if (response.error) setFailed(true)
    if (what === 'maintenance') await loadPersonalData(true)
    setBusy(null)
  }

  const button =
    'border-card-border text-text-secondary hover:text-text-primary hover:border-text-muted inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors disabled:opacity-50'
  const head = (
    <>
      <ServiceIcon service={service} size="s" className="shrink-0" />
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          <span className="text-text-primary truncate text-sm font-semibold">{service.name}</span>
          <ServiceBadges serviceId={service.id} />
        </span>
        {service.description && (
          <span className="text-text-secondary block truncate text-xs">{service.description}</span>
        )}
      </span>
      <StatusDot service={service} monitored={monitored} />
    </>
  )

  if (edit) {
    return (
      <div className={`${box} flex h-full min-w-0 items-center gap-3 rounded-xl border-dashed p-3`}>
        <Handle edit={edit} name={service.name} />
        {head}
        <Pencil edit={edit} service={service} />
      </div>
    )
  }
  return (
    <div className={`${box} flex h-full min-w-0 flex-col gap-3 rounded-xl p-3`}>
      <a
        href={service.url}
        target={openInNewTab ? '_blank' : '_self'}
        {...(openInNewTab && { rel: 'noopener noreferrer' })}
        {...detail.triggerProps}
        className="flex min-w-0 items-center gap-3"
      >
        {head}
      </a>
      {detail.popover}
      <div className="flex flex-wrap items-center gap-1.5">
        <a href={service.url} target="_blank" rel="noopener noreferrer" className={button}>
          <ArrowTopRightOnSquareIcon className="h-3.5 w-3.5" aria-hidden="true" />
          {t('open')}
        </a>
        <button type="button" onClick={copy} className={button}>
          <ClipboardIcon className="h-3.5 w-3.5" aria-hidden="true" />
          {copied ? t('copied') : t('copy')}
        </button>
        {!readOnly && monitored && (
          <>
            <button
              type="button"
              onClick={() => run('check')}
              disabled={busy !== null}
              className={button}
            >
              <ArrowPathIcon
                className={`h-3.5 w-3.5 ${busy === 'check' ? 'animate-spin' : ''}`}
                aria-hidden="true"
              />
              {t('check')}
            </button>
            <button
              type="button"
              onClick={() => run('maintenance')}
              disabled={busy !== null}
              aria-pressed={paused}
              className={`${button} ${paused ? 'border-warning text-warning' : ''}`}
            >
              <WrenchIcon className="h-3.5 w-3.5" aria-hidden="true" />
              {paused ? t('resume') : t('pause')}
            </button>
          </>
        )}
        {failed && (
          <span role="alert" className="text-error text-xs">
            {t('failed')}
          </span>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- the group

export default function StyledTiles(props: StyledTilesProps) {
  // What the columns of every style are measured against
  return (
    <div className="@container">
      <StyledGrid {...props} />
    </div>
  )
}

function StyledGrid({
  tileStyle,
  services,
  openInNewTab,
  isEditMode = false,
  enableCardResizing = false,
  groupMonitoringMap,
  onEditService,
  onSizeChange,
}: StyledTilesProps) {
  const t = useTranslations('personal.tiles')
  const [sort, setSort] = useState<{ key: SortKey; descending: boolean } | null>(null)
  const isMonitored = (service: Service) =>
    isServiceEffectivelyMonitored(service, groupMonitoringMap)

  // One tile, wrapped so that it can be dragged in edit mode. place is its
  // spot in the layout, for the styles where tiles differ in size.
  const tile = (
    service: Service,
    render: (props: TileProps) => ReactNode,
    place?: string
  ): ReactNode => {
    const key = tileKey({ kind: 'service', id: service.id })
    const props = { service, monitored: isMonitored(service), openInNewTab }
    if (!isEditMode) {
      return place ? (
        <div key={key} className={place}>
          {render(props)}
        </div>
      ) : (
        <TileSlot key={key}>{render(props)}</TileSlot>
      )
    }
    return (
      <Sortable key={key} id={key} className={place}>
        {(dragHandleProps) =>
          render({ ...props, edit: { dragHandleProps, onEdit: onEditService } })
        }
      </Sortable>
    )
  }

  if (tileStyle === 'compact') {
    return (
      <div className={containers.compact}>
        {services.map((service) => {
          // Without card resizing every tile has the standard width
          const wide = enableCardResizing ? isWide(service.card_size) : true
          const toggle =
            isEditMode && enableCardResizing && onSizeChange
              ? () => onSizeChange(service.id, otherWidth(service.card_size))
              : undefined
          return tile(
            service,
            (props) => <CompactTile {...props} wide={wide} onToggleWidth={toggle} />,
            `min-w-0 ${wide ? 'col-span-2' : 'col-span-1'}`
          )
        })}
      </div>
    )
  }

  if (tileStyle === 'featured') {
    const [first, ...rest] = services
    return (
      <div className={containers.featured}>
        {first && tile(first, (props) => <FeaturedTile {...props} />, 'min-w-0')}
        {rest.length > 0 && (
          <div className="grid grid-cols-1 content-start gap-2 @xl:grid-cols-2 @4xl:col-span-2">
            {rest.map((service) =>
              tile(service, (props) => <CompactTile {...props} wide />, 'min-w-0')
            )}
          </div>
        )}
      </div>
    )
  }

  if (tileStyle === 'table') {
    // The order of the dashboard until a column is clicked; in edit mode
    // always, because there the rows are dragged into that order
    const rows =
      sort && !isEditMode
        ? sortServices(services, sort.key, sort.descending, isMonitored)
        : services
    const header = (key: SortKey, className = '') => {
      const active = !isEditMode && sort?.key === key
      const Arrow = active && sort.descending ? ChevronDownIcon : ChevronUpIcon
      return (
        <span
          role="columnheader"
          aria-sort={active ? (sort.descending ? 'descending' : 'ascending') : 'none'}
          className={className}
        >
          <button
            type="button"
            disabled={isEditMode}
            onClick={() =>
              setSort((current) =>
                current?.key === key
                  ? current.descending
                    ? null
                    : { key, descending: true }
                  : { key, descending: false }
              )
            }
            className="text-text-muted hover:text-text-primary disabled:hover:text-text-muted inline-flex items-center gap-1 text-xs font-semibold tracking-wider uppercase"
          >
            {t(`table.${key}`)}
            <Arrow className={`h-3 w-3 ${active ? '' : 'invisible'}`} aria-hidden="true" />
          </button>
        </span>
      )
    }
    return (
      <div role="table" className={containers.table}>
        <div role="row" className={`${tableColumns} py-2`}>
          {header('name')}
          {header('host', 'hidden @xl:block')}
          <span
            role="columnheader"
            className="text-text-muted hidden text-xs font-semibold tracking-wider uppercase @xl:block"
          >
            {t('table.tags')}
          </span>
          {header('status', 'text-right')}
        </div>
        {rows.map((service) => tile(service, (props) => <TableRow {...props} />))}
      </div>
    )
  }

  const tiles: Record<
    Exclude<PersonalTileStyle, 'compact' | 'featured' | 'table'>,
    (props: TileProps) => ReactNode
  > = {
    list: (props) => <ListTile {...props} />,
    icons: (props) => <IconTile {...props} />,
    monitor: (props) => <MonitorTile {...props} />,
    banner: (props) => <BannerTile {...props} />,
    dock: (props) => <DockTile {...props} />,
    pill: (props) => <PillTile {...props} />,
    status: (props) => <StatusTile {...props} />,
    detail: (props) => <DetailTile {...props} />,
    actions: (props) => <ActionsTile {...props} />,
  }
  return (
    <div className={containers[tileStyle]}>
      {services.map((service) => tile(service, tiles[tileStyle]))}
    </div>
  )
}

// One tile of a style, for where each has a place of its own: a section of a
// free layout that gives its tiles cells (LayoutBoard). Always as it is
// looked at; the layout puts its own controls over it.
export function StyledTile({
  tileStyle,
  service,
  openInNewTab,
  groupMonitoringMap,
}: {
  tileStyle: Exclude<PersonalTileStyle, 'dock' | 'featured' | 'table'>
  service: Service
  openInNewTab: boolean
  groupMonitoringMap?: StyledTilesProps['groupMonitoringMap']
}) {
  const props = {
    service,
    monitored: isServiceEffectivelyMonitored(service, groupMonitoringMap),
    openInNewTab,
  }
  switch (tileStyle) {
    case 'list':
      return <ListTile {...props} />
    case 'icons':
      return <IconTile {...props} />
    case 'compact':
      return <CompactTile {...props} wide />
    case 'monitor':
      return <MonitorTile {...props} />
    case 'banner':
      return <BannerTile {...props} />
    case 'pill':
      return <PillTile {...props} />
    case 'status':
      return <StatusTile {...props} />
    case 'detail':
      return <DetailTile {...props} />
    case 'actions':
      return <ActionsTile {...props} />
  }
}

// A tile outside edit mode needs no wrapper of its own
function TileSlot({ children }: { children: ReactNode }) {
  return <>{children}</>
}
