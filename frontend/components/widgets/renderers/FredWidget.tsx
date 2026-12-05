'use client'

import { useTranslations } from 'next-intl'
import type { FredPayload, FredWidgetConfig } from '@/types'
import type { WidgetRendererProps } from '@/components/widgets/registry'

const WIDTH = 100
const HEIGHT = 28

// The line of a series, old to new, scaled to its own range
export function sparklinePoints(points: number[]): string {
  if (points.length < 2) return ''
  const min = Math.min(...points)
  const max = Math.max(...points)
  const range = max - min || 1
  return points
    .map((value, i) => {
      const x = (i / (points.length - 1)) * WIDTH
      const y = HEIGHT - 2 - ((value - min) / range) * (HEIGHT - 4)
      return `${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')
}

// At most three decimals, without trailing zeros: 4.21, 13.5, 1250
export function formatFredValue(value: number): string {
  return String(Math.round(value * 1000) / 1000)
}

// Personal fork (docs/PERSONAL.md): FRED series with their latest value,
// the change since the value before, and a sparkline
export default function FredWidget({ snapshot }: WidgetRendererProps<FredWidgetConfig>) {
  const t = useTranslations('widgets.fred')
  const fred = snapshot?.payload as FredPayload | null | undefined
  if (!fred) return null // WidgetCard shows loading and errors

  return (
    <ul className="space-y-2">
      {fred.series.map((series) => {
        const change =
          series.value !== null && series.previous !== null ? series.value - series.previous : null
        const line = sparklinePoints(series.points)
        return (
          <li key={series.id} className="flex items-center gap-3">
            <div className="min-w-0 flex-1">
              <p className="text-text-muted truncate text-xs" title={series.id}>
                {series.label}
              </p>
              {series.value === null ? (
                <p className="text-text-muted text-sm">{series.error || t('noData')}</p>
              ) : (
                <p className="text-text-primary text-sm font-semibold tabular-nums">
                  {formatFredValue(series.value)}
                  {change !== null && change !== 0 && (
                    <span
                      className={`ml-2 text-xs font-normal ${change > 0 ? 'text-success' : 'text-error'}`}
                    >
                      {change > 0 ? '+' : ''}
                      {formatFredValue(change)}
                    </span>
                  )}
                </p>
              )}
            </div>
            {line && (
              <svg
                viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
                preserveAspectRatio="none"
                className="text-primary h-7 w-24 shrink-0"
                role="img"
                aria-label={t('sparkline', { name: series.label, count: series.points.length })}
              >
                <polyline
                  points={line}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  vectorEffect="non-scaling-stroke"
                />
              </svg>
            )}
            {series.date && (
              <span className="text-text-muted hidden shrink-0 text-xs tabular-nums sm:inline">
                {series.date}
              </span>
            )}
          </li>
        )
      })}
    </ul>
  )
}
