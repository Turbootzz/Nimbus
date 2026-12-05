'use client'

import { useEffect } from 'react'
import { useTranslations } from 'next-intl'
import { ArrowUpCircleIcon, ShieldExclamationIcon, WrenchIcon } from '@heroicons/react/24/solid'
import {
  certExpiring,
  daysUntil,
  inMaintenance,
  loadPersonalData,
  usePersonalData,
} from '@/lib/personal'

// Personal fork (docs/PERSONAL.md): small marks on a tile for what the
// status dot can't say: checks paused for maintenance, a certificate about
// to end, a new release of the app. Nothing when there is nothing to say.
export default function ServiceBadges({ serviceId }: { serviceId: string }) {
  const t = useTranslations('personal.badges')
  const { checks, releases } = usePersonalData()
  // One request for the whole dashboard: the store waits and shares it
  useEffect(() => {
    loadPersonalData()
  }, [])
  const check = checks[serviceId]
  const release = releases[serviceId]

  const maintenance = inMaintenance(check)
  const expiring = certExpiring(check)
  const update = !!release?.update_available
  if (!maintenance && !expiring && !update) return null

  const certDays = check?.cert_expires_at ? daysUntil(check.cert_expires_at) : 0
  return (
    <span className="inline-flex shrink-0 items-center gap-0.5">
      {maintenance && (
        <span title={t('maintenance')}>
          <WrenchIcon className="text-warning h-3.5 w-3.5" aria-hidden="true" />
          <span className="sr-only">{t('maintenance')}</span>
        </span>
      )}
      {expiring && (
        <span title={certDays < 0 ? t('certExpired') : t('certExpiring', { count: certDays })}>
          <ShieldExclamationIcon className="text-error h-3.5 w-3.5" aria-hidden="true" />
          <span className="sr-only">
            {certDays < 0 ? t('certExpired') : t('certExpiring', { count: certDays })}
          </span>
        </span>
      )}
      {update && (
        <span title={t('update', { version: release.latest_version })}>
          <ArrowUpCircleIcon className="text-primary h-3.5 w-3.5" aria-hidden="true" />
          <span className="sr-only">{t('update', { version: release.latest_version })}</span>
        </span>
      )}
    </span>
  )
}
