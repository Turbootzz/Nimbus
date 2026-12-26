'use client'

import { useEffect, useState } from 'react'
import Link from 'next/link'
import { useTranslations } from 'next-intl'
import { api } from '@/lib/api'
import type { ApiError, ConnectRequest } from '@/types'

const PROBLEMS = ['unknown_app', 'app_unreadable', 'redirect_mismatch', 'invalid_request'] as const

const cardStyle = {
  backgroundColor: 'var(--color-card)',
  borderColor: 'var(--color-card-border)',
}

// Where a user lets an AI app connect to /mcp. The app's request is in the
// query string; the backend checks it, and says where the browser goes next.
export default function AuthorizePage() {
  const t = useTranslations('assistants.consent')
  const [request, setRequest] = useState<ConnectRequest | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [write, setWrite] = useState(false)
  const [answering, setAnswering] = useState(false)
  const [answered, setAnswered] = useState(false)

  useEffect(() => {
    api.getConnectRequest(window.location.search).then(({ data, error }) => {
      if (data) {
        setRequest(data)
        setWrite(data.write)
      } else if (error) setError(error)
    })
  }, [])

  const answer = async (approve: boolean) => {
    setAnswering(true)
    const { data, error } = await api.answerConnectRequest(window.location.search, {
      approve,
      write,
    })
    if (data) {
      // An app's own scheme (cursor://) opens the app and leaves this page
      setAnswered(true)
      window.location.assign(data.redirect_to)
    } else if (error) {
      setError(error)
    }
    setAnswering(false)
  }

  if (error) return <RequestProblem error={error} />

  if (!request) {
    return (
      <div className="rounded-2xl p-8 text-center shadow-xl" style={cardStyle} role="status">
        <span className="sr-only">{t('loading')}</span>
        <div className="border-primary inline-block h-8 w-8 animate-spin rounded-full border-4 border-t-transparent" />
      </div>
    )
  }

  if (answered) {
    return (
      <div className="rounded-2xl p-8 text-center shadow-xl" style={cardStyle} role="status">
        <h2 className="text-text-primary text-2xl font-bold">{t('done.title')}</h2>
        <p className="text-text-secondary mt-2">{t('done.message', { app: request.app_name })}</p>
      </div>
    )
  }

  const facts = [
    [t('from'), request.app_host],
    [t('returnsTo'), request.return_host],
    [t('account'), request.email],
  ].filter(([, value]) => value)
  const warnings = [
    request.app_host ? '' : t('unverified'),
    request.local ? t('local') : '',
  ].filter(Boolean)

  return (
    <div className="rounded-2xl p-8 shadow-xl" style={cardStyle}>
      <div className="mb-6 text-center">
        <h2 className="text-text-primary text-2xl font-bold break-words">
          {t('title', { app: request.app_name })}
        </h2>
        <p className="text-text-secondary mt-1">{t('subtitle')}</p>
      </div>

      <dl className="border-card-border mb-4 space-y-2 rounded-lg border p-3 text-sm">
        {facts.map(([label, value]) => (
          <div key={label} className="flex justify-between gap-4">
            <dt className="text-text-secondary shrink-0">{label}</dt>
            <dd className="text-text-primary min-w-0 text-right font-medium break-all">{value}</dd>
          </div>
        ))}
      </dl>

      {warnings.map((text) => (
        <p
          key={text}
          className="text-text-primary mb-4 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-sm"
        >
          {text}
        </p>
      ))}

      <fieldset className="mb-6 space-y-2" disabled={answering}>
        <legend className="text-text-primary mb-2 text-sm font-medium">{t('access')}</legend>
        {[false, true].map((value) => {
          const name = value ? 'write' : 'read'
          return (
            <label
              key={name}
              className="border-card-border flex cursor-pointer items-start gap-3 rounded-lg border p-3"
            >
              <input
                type="radio"
                name="access"
                checked={write === value}
                onChange={() => setWrite(value)}
                aria-describedby={`access-${name}`}
                className="accent-primary mt-0.5 h-4 w-4 shrink-0"
              />
              <span className="min-w-0">
                <span className="text-text-primary block text-sm font-medium">
                  {t(`${name}.label`)}
                </span>
                <span id={`access-${name}`} className="text-text-secondary block text-xs">
                  {t(`${name}.description`)}
                </span>
              </span>
            </label>
          )
        })}
      </fieldset>

      <div className="flex gap-3">
        <button
          type="button"
          onClick={() => answer(false)}
          disabled={answering}
          className="border-card-border text-text-primary hover:bg-card-hover flex-1 rounded-lg border py-2.5 font-medium transition-colors disabled:opacity-50"
        >
          {t('cancel')}
        </button>
        <button
          type="button"
          onClick={() => answer(true)}
          disabled={answering}
          className="bg-primary hover:bg-primary/90 flex-1 rounded-lg py-2.5 font-medium transition-colors disabled:opacity-50"
          style={{ color: 'var(--color-on-primary, white)' }}
        >
          {t('connect')}
        </button>
      </div>
      <p className="text-text-secondary mt-4 text-center text-xs">{t('manage')}</p>
    </div>
  )
}

function RequestProblem({ error }: { error: ApiError }) {
  const t = useTranslations('assistants.consent.problem')
  const problem = PROBLEMS.find((code) => code === error.code)
  // Only given when the app and this address of it are fine. A link, so nobody
  // is sent there without asking.
  const returnTo = (error.details as { return_to?: string } | undefined)?.return_to

  return (
    <div className="rounded-2xl p-8 text-center shadow-xl" style={cardStyle} role="alert">
      <h2 className="text-text-primary text-2xl font-bold">{t('title')}</h2>
      <p className="text-text-secondary mt-2">{t(problem ?? 'other')}</p>
      {problem === 'invalid_request' && (
        <p className="text-text-secondary mt-2 text-xs break-words">{error.message}</p>
      )}
      <div className="mt-6 flex flex-col gap-2 text-sm font-medium">
        {returnTo && (
          <a href={returnTo} className="text-primary hover:underline">
            {t('back')}
          </a>
        )}
        <Link href="/dashboard" className="text-primary hover:underline">
          {t('dashboard')}
        </Link>
      </div>
    </div>
  )
}
