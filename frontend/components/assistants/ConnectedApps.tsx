'use client'

import { useEffect, useState } from 'react'
import { useLocale, useTranslations } from 'next-intl'
import { api } from '@/lib/api'
import ConfirmDialog from '@/components/ui/ConfirmDialog'
import type { ConnectedApp } from '@/types'

// The AI apps that signed in to /mcp, and a way to throw them out
export default function ConnectedApps() {
  const t = useTranslations('assistants.apps')
  const locale = useLocale()
  const [apps, setApps] = useState<ConnectedApp[] | null>(null)
  const [error, setError] = useState('')
  const [asking, setAsking] = useState<ConnectedApp | null>(null)

  useEffect(() => {
    api.getConnectedApps().then(({ data, error }) => {
      if (data) setApps(data)
      else if (error) setError(error.message)
    })
  }, [])

  const disconnect = async (app: ConnectedApp) => {
    setAsking(null)
    const { error } = await api.disconnectApp(app.id)
    if (error) {
      setError(error.message)
      return
    }
    setError('')
    setApps((current) => current && current.filter((other) => other.id !== app.id))
  }

  const formatDate = (date: string | null) =>
    date ? new Date(date).toLocaleDateString(locale) : t('never')

  return (
    <section className="mb-8">
      <h2 className="text-text-primary mb-4 text-lg font-semibold">{t('title')}</h2>
      {error && (
        <div
          role="alert"
          className="mb-4 rounded-lg border border-red-500/20 bg-red-500/10 p-4 text-red-500"
        >
          {error}
        </div>
      )}
      {apps?.length === 0 && (
        <div className="glass-card border-card-border rounded-lg border p-8 text-center">
          <p className="text-text-secondary">{t('empty')}</p>
        </div>
      )}
      <ul className="space-y-4">
        {apps?.map((app) => (
          <li
            key={app.id}
            className="glass-card border-card-border flex items-center justify-between gap-4 rounded-lg border p-4"
          >
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-text-primary font-medium break-all">{app.name}</span>
                <span className="bg-primary/10 text-primary rounded-full px-2 py-0.5 text-xs">
                  {app.write ? t('write') : t('read')}
                </span>
              </div>
              <p className="text-text-secondary mt-1 text-xs break-all">
                {app.verified ? app.host : t('unverified', { host: app.host })}
              </p>
              <p className="text-text-secondary mt-1 text-xs">
                {t('dates', {
                  created: formatDate(app.created_at),
                  lastUsed: formatDate(app.last_used_at),
                })}
              </p>
            </div>
            <button
              onClick={() => setAsking(app)}
              aria-label={t('disconnectLabel', { name: app.name })}
              className="shrink-0 rounded-lg border border-red-500/30 px-3 py-1.5 text-sm font-medium text-red-500 transition-colors hover:bg-red-500/10"
            >
              {t('disconnect')}
            </button>
          </li>
        ))}
      </ul>
      {asking && (
        <ConfirmDialog
          title={t('confirm.title', { name: asking.name })}
          message={t('confirm.message')}
          confirmLabel={t('disconnect')}
          onConfirm={() => disconnect(asking)}
          onCancel={() => setAsking(null)}
        />
      )}
    </section>
  )
}
