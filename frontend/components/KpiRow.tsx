'use client'

import { useLocale, useTranslations } from 'next-intl'
import type { Kpi, Snapshot, IntegrationPayload } from '@/types'
import { liveKpi, tileKpis } from '@/lib/kpis'

// Tailwind needs full class names, so no template strings here
export const kpiColumns: Record<number, string> = {
  1: 'grid-cols-1',
  2: 'grid-cols-2',
  3: 'grid-cols-3',
  4: 'grid-cols-4',
}

export interface ServiceKpis {
  // Those of the integration, in display order (see kpisForIntegration)
  kpis: Kpi[]
  snapshot?: Snapshot
}

// No value in the snapshot: shown as "-", muted like old data
export const kpiMissing = (value: unknown) => value === undefined || value === null

// locale: the UI's (useLocale()); the browser's when undefined
export function formatKpiValue(value: unknown, unit?: string, locale?: string): string {
  if (kpiMissing(value)) return '-'
  const text = typeof value === 'number' ? value.toLocaleString(locale) : String(value)
  return unit ? `${text} ${unit}` : text
}

// Up to four numbers from a linked integration, shown on a service tile
export default function KpiRow({ kpis, snapshot }: ServiceKpis) {
  const t = useTranslations('dashboard.kpis')
  const locale = useLocale()
  const payload = snapshot?.payload as IntegrationPayload | null | undefined
  // The same KPIs before and after the first snapshot; only labels change
  const shown = tileKpis(kpis).map((kpi) => liveKpi(kpi, payload))
  if (shown.length === 0) return null

  const values = payload?.kpis
  const loading = !snapshot
  const problem = snapshot?.error
    ? t('lastUpdateFailed', { error: snapshot.error })
    : snapshot?.stale
      ? t('stale')
      : undefined

  return (
    <dl className={`grid gap-2 ${kpiColumns[shown.length]}`} title={problem}>
      {shown.map((kpi) => (
        <div key={kpi.key} className="min-w-0">
          <dt className="kpi-label text-text-muted truncate text-[10px] font-semibold tracking-wide uppercase">
            {kpi.label}
          </dt>
          <dd
            className={`text-sm font-semibold tabular-nums ${problem || kpiMissing(values?.[kpi.key]) ? 'text-text-muted italic' : 'text-text-primary'}`}
          >
            {loading ? (
              <span className="bg-background inline-block h-4 w-8 animate-pulse rounded align-middle">
                <span className="sr-only">{t('loading')}</span>
              </span>
            ) : (
              formatKpiValue(values?.[kpi.key], kpi.unit, locale)
            )}
          </dd>
        </div>
      ))}
    </dl>
  )
}
