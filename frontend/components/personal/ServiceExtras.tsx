'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import type { Service } from '@/types'
import {
  CERT_WARNING_DAYS,
  daysUntil,
  inMaintenance,
  loadPersonalData,
  parseTags,
  personalApi,
  saveAccounts,
  usePersonalData,
  type CheckType,
  type ServiceCheck,
} from '@/lib/personal'
import { assignAccount } from '@/lib/login-accounts'
import { inputClass, labelClass } from '@/components/widgets/forms/fieldStyles'

const checkTypes: CheckType[] = ['http', 'tcp', 'dns']
const maintenanceOptions = [30, 120, 480]

const buttonClass =
  'border-card-border text-text-primary hover:bg-card-hover rounded-md border px-3 py-1.5 text-sm transition-colors disabled:opacity-50'
const primaryButtonClass =
  'bg-primary hover:bg-primary-hover rounded-md px-3 py-1.5 text-sm font-medium text-white transition-colors disabled:opacity-50'

// Personal fork (docs/PERSONAL.md): how a service is checked, its
// maintenance window, its tags and the GitHub repository of its app. Shown
// on the service page, to the owner of the service.
export default function ServiceExtras({ service }: { service: Service }) {
  const t = useTranslations('personal.service')
  const { tags, releases, accounts } = usePersonalData()
  const tAccount = useTranslations('personal.accounts.field')
  const [check, setCheck] = useState<ServiceCheck | null>(null)
  const [checkType, setCheckType] = useState<CheckType>('http')
  const [target, setTarget] = useState('')
  const [interval, setIntervalSeconds] = useState('0')
  const [codes, setCodes] = useState('')
  // null until the user types: the fields then show what is stored
  const [tagEdit, setTagText] = useState<string | null>(null)
  const [repoEdit, setRepo] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState<{ text: string; error: boolean } | null>(null)

  const release = releases[service.id]
  const tagText = tagEdit ?? (tags[service.id] ?? []).join(' ')
  const repo = repoEdit ?? release?.repo ?? ''

  const applyCheck = (next: ServiceCheck) => {
    setCheck(next)
    setCheckType(next.check_type)
    setTarget(next.check_target)
    setIntervalSeconds(String(next.interval_seconds))
    setCodes(next.accepted_codes)
  }

  useEffect(() => {
    let cancelled = false
    personalApi.getCheck(service.id).then((response) => {
      if (!cancelled && response.data) applyCheck(response.data)
    })
    loadPersonalData(true)
    return () => {
      cancelled = true
    }
  }, [service.id])

  // Runs one request and reports how it went
  const run = async <T,>(
    request: () => Promise<{ data?: T; error?: { message: string } }>,
    done: (data: T) => void
  ) => {
    setBusy(true)
    setMessage(null)
    try {
      const response = await request()
      if (response.error || response.data === undefined) {
        setMessage({ text: response.error?.message || t('failed'), error: true })
        return
      }
      done(response.data)
      setMessage({ text: t('saved'), error: false })
      await loadPersonalData(true)
    } finally {
      setBusy(false)
    }
  }

  const saveCheck = () =>
    run(
      () =>
        personalApi.updateCheck(service.id, {
          check_type: checkType,
          check_target: target,
          interval_seconds: Number(interval) || 0,
          accepted_codes: codes,
        }),
      applyCheck
    )

  const maintenance = inMaintenance(check ?? undefined)
  const certDays = check?.cert_expires_at ? daysUntil(check.cert_expires_at) : null

  return (
    <div className="border-card-border glass-card mb-6 rounded-lg border p-4 sm:p-6">
      <h2 className="text-text-primary mb-4 text-lg font-semibold">{t('title')}</h2>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <div className="space-y-3">
          <div>
            <label htmlFor="check-type" className={labelClass}>
              {t('checkType')}
            </label>
            <select
              id="check-type"
              value={checkType}
              onChange={(e) => setCheckType(e.target.value as CheckType)}
              className={inputClass}
            >
              {checkTypes.map((type) => (
                <option key={type} value={type}>
                  {t(`checkTypes.${type}`)}
                </option>
              ))}
            </select>
          </div>

          {checkType !== 'http' && (
            <div>
              <label htmlFor="check-target" className={labelClass}>
                {t('target')}
              </label>
              <input
                id="check-target"
                value={target}
                onChange={(e) => setTarget(e.target.value)}
                placeholder={
                  checkType === 'tcp' ? '192.168.1.75:47989' : 'nimbus.home.arpa@192.168.1.20'
                }
                className={inputClass}
              />
              <p className="text-text-muted mt-1 text-xs">
                {checkType === 'tcp' ? t('targetTcpHint') : t('targetDnsHint')}
              </p>
            </div>
          )}

          {checkType === 'http' && (
            <div>
              <label htmlFor="check-codes" className={labelClass}>
                {t('codes')}
              </label>
              <input
                id="check-codes"
                value={codes}
                onChange={(e) => setCodes(e.target.value)}
                placeholder="200-399"
                className={inputClass}
              />
              <p className="text-text-muted mt-1 text-xs">{t('codesHint')}</p>
            </div>
          )}

          <div>
            <label htmlFor="check-interval" className={labelClass}>
              {t('interval')}
            </label>
            <input
              id="check-interval"
              type="number"
              min={0}
              max={86400}
              step={30}
              value={interval}
              onChange={(e) => setIntervalSeconds(e.target.value)}
              className={inputClass}
            />
            <p className="text-text-muted mt-1 text-xs">{t('intervalHint')}</p>
          </div>

          <button type="button" onClick={saveCheck} disabled={busy} className={primaryButtonClass}>
            {t('saveCheck')}
          </button>
        </div>

        <div className="space-y-5">
          <div>
            <p className={labelClass}>{t('maintenance')}</p>
            <p className="text-text-secondary mb-2 text-sm">
              {maintenance && check?.maintenance_until
                ? t('maintenanceUntil', {
                    time: new Date(check.maintenance_until).toLocaleString(),
                  })
                : t('maintenanceOff')}
            </p>
            <div className="flex flex-wrap gap-2">
              {maintenanceOptions.map((minutes) => (
                <button
                  key={minutes}
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    run(() => personalApi.setMaintenance(service.id, minutes), applyCheck)
                  }
                  className={buttonClass}
                >
                  {minutes < 60
                    ? t('minutes', { count: minutes })
                    : t('hours', { count: minutes / 60 })}
                </button>
              ))}
              {maintenance && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => run(() => personalApi.setMaintenance(service.id, 0), applyCheck)}
                  className={buttonClass}
                >
                  {t('maintenanceEnd')}
                </button>
              )}
            </div>
          </div>

          {certDays !== null && (
            <div>
              <p className={labelClass}>{t('certificate')}</p>
              <p
                className={`text-sm ${certDays < CERT_WARNING_DAYS ? 'text-error font-medium' : 'text-text-secondary'}`}
              >
                {certDays < 0 ? t('certExpired') : t('certDays', { count: certDays })}
              </p>
            </div>
          )}

          <div>
            <label htmlFor="service-tags" className={labelClass}>
              {t('tags')}
            </label>
            <div className="flex gap-2">
              <input
                id="service-tags"
                value={tagText}
                onChange={(e) => setTagText(e.target.value)}
                placeholder="ia seguridad"
                className={inputClass}
              />
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  run(
                    () => personalApi.setTags(service.id, parseTags(tagText)),
                    (saved) => setTagText(saved.tags.join(' '))
                  )
                }
                className={buttonClass}
              >
                {t('save')}
              </button>
            </div>
            <p className="text-text-muted mt-1 text-xs">{t('tagsHint')}</p>
          </div>

          <div>
            <label htmlFor="service-account" className={labelClass}>
              {tAccount('label')}
            </label>
            {accounts.accounts.length > 0 && (
              <select
                id="service-account"
                value={accounts.services[service.id] ?? ''}
                disabled={busy}
                onChange={async (e) => {
                  setBusy(true)
                  setMessage(null)
                  const saved = await saveAccounts(
                    assignAccount(accounts, [service.id], e.target.value)
                  )
                  setMessage({ text: saved ? t('saved') : t('failed'), error: !saved })
                  setBusy(false)
                }}
                className={inputClass}
              >
                <option value="">{tAccount('none')}</option>
                {accounts.accounts.map((account) => (
                  <option key={account.id} value={account.id}>
                    {account.name} · {account.email}
                  </option>
                ))}
              </select>
            )}
            <p className="text-text-muted mt-1 text-xs">{tAccount('hint')}</p>
          </div>

          <div>
            <label htmlFor="service-repo" className={labelClass}>
              {t('repo')}
            </label>
            <div className="flex gap-2">
              <input
                id="service-repo"
                value={repo}
                onChange={(e) => setRepo(e.target.value)}
                placeholder="Kareadita/Kavita"
                className={inputClass}
              />
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  run(
                    () => personalApi.setRepo(service.id, repo),
                    (saved) => setRepo(saved.repo ?? '')
                  )
                }
                className={buttonClass}
              >
                {t('save')}
              </button>
            </div>
            <p className="text-text-muted mt-1 text-xs">{t('repoHint')}</p>
            {release?.latest_version && (
              <p className="text-text-secondary mt-2 flex flex-wrap items-center gap-2 text-sm">
                <a
                  href={release.latest_url || `https://github.com/${release.repo}/releases`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-primary hover:underline"
                >
                  {t('latestVersion', { version: release.latest_version })}
                </a>
                {release.update_available && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      run(
                        () => personalApi.markReleaseSeen(service.id),
                        () => {}
                      )
                    }
                    className={buttonClass}
                  >
                    {t('markSeen')}
                  </button>
                )}
              </p>
            )}
            {release?.last_error && (
              <p className="text-text-muted mt-1 text-xs">{release.last_error}</p>
            )}
          </div>
        </div>
      </div>

      {message && (
        <p
          role="status"
          className={`mt-4 text-sm ${message.error ? 'text-error' : 'text-text-secondary'}`}
        >
          {message.text}
        </p>
      )}
    </div>
  )
}
