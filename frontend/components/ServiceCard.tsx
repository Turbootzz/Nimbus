'use client'

import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { useTranslations } from 'next-intl'
import { ClockIcon, PencilIcon } from '@heroicons/react/24/outline'
import type { Service, CardSize, CardScale } from '@/types'
import {
  getStatusColor,
  getStatusBgColor,
  getStatusIcon,
  getResponseTimeColor,
} from '@/lib/status-utils'
import { sizeToGridSpan, getNextSize } from '@/lib/card-utils'
import ServiceIcon from '@/components/ServiceIcon'
import EditOverlay, { overlayActionClass } from '@/components/EditOverlay'
import KpiRow, { type ServiceKpis } from '@/components/KpiRow'
import { useServiceDetail } from '@/components/ServiceHoverDetail'
import ServiceBadges from '@/components/personal/ServiceBadges'
import LoginAccountLine, { useLoginAccount } from '@/components/personal/LoginAccountLine'

interface ServiceCardProps {
  service: Service
  openInNewTab: boolean
  isEditMode?: boolean
  onSizeChange?: (id: string, newSize: CardSize) => void
  // Shows a pencil in edit mode
  onEdit?: (service: Service) => void
  dragHandleProps?: Record<string, unknown>
  isDragging?: boolean
  enableCardResizing?: boolean
  cardScale?: CardScale
  // Effective monitoring state (accounts for the group's monitoring flag too).
  // Defaults to service.monitoring_enabled when not provided.
  isMonitored?: boolean
  // Numbers from the linked integration (standard and large cards)
  kpis?: ServiceKpis
}

export default function ServiceCard({
  service,
  openInNewTab,
  isEditMode = false,
  onSizeChange,
  onEdit,
  dragHandleProps,
  isDragging = false,
  enableCardResizing = true,
  cardScale = 'medium',
  isMonitored,
  kpis,
}: ServiceCardProps) {
  const t = useTranslations('services')
  const monitored = isMonitored ?? service.monitoring_enabled
  // When card resizing is disabled, always use 2x1
  const cardSize = enableCardResizing ? service.card_size || '2x1' : '2x1'
  // In edit mode, the wrapper div handles grid spanning, so card just fills container
  const gridSpan = isEditMode ? '' : sizeToGridSpan[cardSize]

  // Uptime and last error, on hover, focus or a long press
  const detail = useServiceDetail(service, monitored, !isEditMode)

  const linkProps = {
    href: service.url,
    target: openInNewTab ? '_blank' : '_self',
    ...(openInNewTab && { rel: 'noopener noreferrer' }),
    ...detail.triggerProps,
  }

  const handleClick = () => {
    // Only allow size change if resizing is enabled
    if (isEditMode && onSizeChange && enableCardResizing) {
      onSizeChange(service.id, getNextSize(cardSize))
    }
  }

  const editActions = onEdit && (
    <button
      type="button"
      onClick={(e) => {
        // A click on the tile itself changes its size
        e.stopPropagation()
        onEdit(service)
      }}
      className={overlayActionClass}
      aria-label={t('tile.edit', { name: service.name })}
    >
      <PencilIcon className="h-4 w-4" />
    </button>
  )

  const variantProps = {
    service,
    gridSpan,
    linkProps,
    isEditMode,
    onSizeChange: handleClick,
    editActions,
    dragHandleProps,
    isDragging,
    cardSize,
    showSizeBadge: enableCardResizing,
    cardScale,
    monitored,
    kpis,
  }

  // When resizing is disabled, cardSize is always 2x1 (StandardCard)
  const Variant = cardSize === '1x1' ? CompactCard : cardSize === '2x2' ? LargeCard : StandardCard

  return (
    <>
      <Variant {...variantProps} />
      {detail.popover}
    </>
  )
}

interface CardVariantProps {
  service: Service
  gridSpan: string
  linkProps: AnchorHTMLAttributes<HTMLAnchorElement>
  isEditMode: boolean
  onSizeChange: () => void
  editActions?: ReactNode
  dragHandleProps?: Record<string, unknown>
  isDragging: boolean
  cardSize: CardSize
  showSizeBadge: boolean
  cardScale: CardScale
  monitored: boolean
  kpis?: ServiceKpis
}

// Icon sizes based on cardScale - icons shrink with denser grids
const scaleIconSizes: Record<
  CardScale,
  { standard: 'sm' | 'md' | 'lg'; large: 'lg' | 'xl' | '2xl' }
> = {
  small: { standard: 'sm', large: 'lg' },
  medium: { standard: 'sm', large: 'xl' },
  large: { standard: 'md', large: '2xl' },
}

// Padding classes based on cardScale
// Mobile always uses large padding, scale-specific padding kicks in at sm breakpoint
const scalePadding: Record<CardScale, { standard: string; compact: string }> = {
  small: { standard: 'p-6 sm:p-3', compact: 'p-2 sm:p-1.5' },
  medium: { standard: 'p-6 sm:p-4', compact: 'p-2' },
  large: { standard: 'p-6', compact: 'p-2' },
}

// Text sizes based on cardScale
const scaleText: Record<CardScale, { title: string; description: string }> = {
  small: { title: 'text-sm', description: 'text-xs' },
  medium: { title: 'text-base', description: 'text-sm' },
  large: { title: 'text-lg', description: 'text-sm' },
}

// 1x1 - Compact: large icon centered, name below, status indicator dot
function CompactCard({
  service,
  gridSpan,
  linkProps,
  isEditMode,
  onSizeChange,
  editActions,
  dragHandleProps,
  isDragging,
  cardSize,
  showSizeBadge,
  cardScale,
  monitored,
}: CardVariantProps) {
  const padding = scalePadding[cardScale].compact
  const iconSize = scaleIconSizes[cardScale].large
  const titleSize = scaleText[cardScale].title
  const statusDotSize = cardScale === 'small' ? 'h-2 w-2' : 'h-3 w-3'

  const baseClasses = `${gridSpan} glass-card border-card-border flex h-full flex-col items-center justify-center rounded-lg border ${padding} transition-all relative`
  const editClasses = isEditMode
    ? 'border-dashed border-2 cursor-pointer hover:border-primary'
    : 'hover:border-primary hover:shadow-lg'
  const dragClasses = isDragging ? 'scale-105 shadow-2xl ring-2 ring-primary' : ''

  const content = (
    <>
      {isEditMode && (
        <EditOverlay
          dragHandleProps={dragHandleProps}
          cardSize={cardSize}
          showSizeBadge={showSizeBadge}
          actions={editActions}
          compact
        />
      )}
      <div className="flex flex-1 items-center justify-center">
        <ServiceIcon service={service} size={iconSize} />
      </div>
      {/* Title with inline status indicator */}
      <div className="flex w-full items-center justify-center gap-1.5">
        {monitored && (
          <div
            className={`${statusDotSize} shrink-0 rounded-full ${getStatusBgColor(service.status)}`}
          />
        )}
        <h3 className={`text-text-primary ${titleSize} truncate font-semibold`}>{service.name}</h3>
        <ServiceBadges serviceId={service.id} />
      </div>
    </>
  )

  if (isEditMode) {
    return (
      <div onClick={onSizeChange} className={`${baseClasses} ${editClasses} ${dragClasses}`}>
        {content}
      </div>
    )
  }

  return (
    <a {...linkProps} className={`${baseClasses} ${editClasses}`}>
      {content}
    </a>
  )
}

// 2x1 - Standard (current layout): icon, status, name, description, response time
function StandardCard({
  service,
  gridSpan,
  linkProps,
  isEditMode,
  onSizeChange,
  editActions,
  dragHandleProps,
  isDragging,
  cardSize,
  showSizeBadge,
  cardScale,
  monitored,
  kpis,
}: CardVariantProps) {
  const t = useTranslations('services')
  const padding = scalePadding[cardScale].standard
  const iconSize = scaleIconSizes[cardScale].standard
  const titleSize = scaleText[cardScale].title
  const descSize = scaleText[cardScale].description
  const marginBottom = cardScale === 'small' ? 'mb-2' : 'mb-4'
  // Personal fork: the email this service is signed in to with
  const account = useLoginAccount(service.id)

  const baseClasses = `${gridSpan} glass-card border-card-border flex h-full flex-col rounded-lg border ${padding} transition-all relative`
  const editClasses = isEditMode
    ? 'border-dashed border-2 cursor-pointer hover:border-primary'
    : 'hover:border-primary hover:shadow-lg'
  const dragClasses = isDragging ? 'scale-105 shadow-2xl ring-2 ring-primary' : ''

  const content = (
    <>
      {isEditMode && (
        <EditOverlay
          dragHandleProps={dragHandleProps}
          cardSize={cardSize}
          showSizeBadge={showSizeBadge}
          actions={editActions}
        />
      )}
      {/* Edit mode leaves room for the overlay, as widgets do */}
      <div
        className={`${marginBottom} ${isEditMode ? 'mt-7' : ''} flex items-start justify-between`}
      >
        <ServiceIcon service={service} size={iconSize} />
        {monitored ? (
          <div className={`flex items-center ${getStatusColor(service.status)}`}>
            {getStatusIcon(service.status)}
            <span className="ml-1 text-sm capitalize">{t(`status.${service.status}`)}</span>
          </div>
        ) : (
          <span className="text-text-muted text-xs">{t('tile.notMonitored')}</span>
        )}
      </div>

      <div className="mb-1 flex items-center gap-1.5">
        <h3 className={`text-text-primary truncate ${titleSize} font-semibold`}>{service.name}</h3>
        <ServiceBadges serviceId={service.id} />
      </div>
      {/* The email takes the line of the description: a card of this size has one */}
      {account ? (
        <LoginAccountLine account={account} inert={isEditMode} className={descSize} />
      ) : (
        service.description && (
          <p className={`text-text-secondary line-clamp-1 ${descSize}`}>{service.description}</p>
        )
      )}

      {kpis && (
        <div className="mt-2">
          <KpiRow {...kpis} />
        </div>
      )}

      {monitored && (
        <div
          className={`mt-auto flex items-center py-1 text-xs ${service.status === 'online' && service.response_time !== undefined && service.response_time !== null ? getResponseTimeColor(service.response_time) : 'text-transparent'}`}
        >
          <ClockIcon className="mr-1 h-3 w-3" />
          {service.status === 'online' &&
          service.response_time !== undefined &&
          service.response_time !== null
            ? `${service.response_time}ms`
            : '-'}
        </div>
      )}
    </>
  )

  if (isEditMode) {
    return (
      <div onClick={onSizeChange} className={`${baseClasses} ${editClasses} ${dragClasses}`}>
        {content}
      </div>
    )
  }

  return (
    <a {...linkProps} className={`${baseClasses} ${editClasses}`}>
      {content}
    </a>
  )
}

// 2x2 - Large: centered icon and title, status in corner, description and details below
function LargeCard({
  service,
  gridSpan,
  linkProps,
  isEditMode,
  onSizeChange,
  editActions,
  dragHandleProps,
  isDragging,
  cardSize,
  showSizeBadge,
  cardScale,
  monitored,
  kpis,
}: CardVariantProps) {
  const t = useTranslations('services')
  const padding = scalePadding[cardScale].standard
  const iconSize = scaleIconSizes[cardScale].large
  const largeTitleSizes: Record<CardScale, string> = {
    small: 'text-base',
    medium: 'text-xl',
    large: 'text-2xl',
  }
  const titleSize = largeTitleSizes[cardScale]
  const descSize = scaleText[cardScale].description
  const marginBottom = cardScale === 'small' ? 'mb-2' : 'mb-4'
  // Personal fork: the email this service is signed in to with
  const account = useLoginAccount(service.id)
  const marginTop = cardScale === 'small' ? 'mt-2' : 'mt-4'

  const baseClasses = `${gridSpan} glass-card border-card-border flex h-full flex-col rounded-lg border ${padding} transition-all relative`
  const editClasses = isEditMode
    ? 'border-dashed border-2 cursor-pointer hover:border-primary'
    : 'hover:border-primary hover:shadow-lg'
  const dragClasses = isDragging ? 'scale-105 shadow-2xl ring-2 ring-primary' : ''

  const content = (
    <>
      {isEditMode && (
        <EditOverlay
          dragHandleProps={dragHandleProps}
          cardSize={cardSize}
          showSizeBadge={showSizeBadge}
          actions={editActions}
        />
      )}
      {/* Status in top right, below the overlay in edit mode */}
      <div className={`${marginBottom} ${isEditMode ? 'mt-7' : ''} flex justify-end`}>
        {monitored ? (
          <div className={`flex items-center text-sm ${getStatusColor(service.status)}`}>
            {getStatusIcon(service.status)}
            <span className="ml-1 capitalize">{t(`status.${service.status}`)}</span>
          </div>
        ) : (
          <span className="text-text-muted text-xs">{t('tile.notMonitored')}</span>
        )}
      </div>

      {/* Centered icon and title */}
      <div className="flex flex-1 flex-col items-center justify-center">
        <ServiceIcon service={service} size={iconSize} />
        <h3 className={`text-text-primary ${marginTop} text-center ${titleSize} font-semibold`}>
          {service.name}
        </h3>
        <ServiceBadges serviceId={service.id} />
        {service.description && (
          <p className={`text-text-secondary mt-2 line-clamp-2 text-center ${descSize}`}>
            {service.description}
          </p>
        )}
      </div>

      {/* Footer with URL and response time */}
      <div className={`${marginTop} space-y-2`}>
        {kpis && <KpiRow {...kpis} />}
        {/* The email takes the place of the address */}
        {account ? (
          <LoginAccountLine account={account} inert={isEditMode} className="text-xs" />
        ) : (
          <div className="text-text-muted truncate text-center text-xs">{service.url}</div>
        )}
        {monitored &&
          service.status === 'online' &&
          service.response_time !== undefined &&
          service.response_time !== null && (
            <div
              className={`flex items-center justify-center text-sm ${getResponseTimeColor(service.response_time)}`}
            >
              <ClockIcon className="mr-1 h-4 w-4" />
              {service.response_time}ms
            </div>
          )}
      </div>
    </>
  )

  if (isEditMode) {
    return (
      <div onClick={onSizeChange} className={`${baseClasses} ${editClasses} ${dragClasses}`}>
        {content}
      </div>
    )
  }

  return (
    <a {...linkProps} className={`${baseClasses} ${editClasses}`}>
      {content}
    </a>
  )
}
