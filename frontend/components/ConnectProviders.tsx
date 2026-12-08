'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import { api } from '@/lib/api'
import type { OAuthProvider } from '@/types'
import { providerConfig } from './OAuthButton'

const errorCodes = ['in_use', 'session', 'failed'] as const

const isProvider = (name: string): name is OAuthProvider => Object.hasOwn(providerConfig, name)

// Connects a sign-in provider to the signed-in account. Signing in with a
// provider does not claim an account by its email address, so this is how an
// account with a password gets one. The flow comes back to the page with
// ?linked=<provider> or ?link_error=<code>.
export default function ConnectProviders({ current }: { current: string }) {
  const t = useTranslations('settings.profile')
  const [providers, setProviders] = useState<OAuthProvider[]>([])
  const [startFailed, setStartFailed] = useState(false)
  // What the flow came back with. The page renders this once the user has
  // loaded, so only in the browser.
  const [outcome] = useState(() => {
    const params = new URLSearchParams(window.location.search)
    return { linked: params.get('linked'), code: params.get('link_error') }
  })

  useEffect(() => {
    api.getOAuthProviders().then((response) => {
      const enabled = response.data?.providers.filter((p) => p.enabled).map((p) => p.name) ?? []
      setProviders(enabled.filter(isProvider))
    })
  }, [])

  useEffect(() => {
    // A reload should not show the outcome again
    if (outcome.linked || outcome.code) {
      window.history.replaceState(null, '', window.location.pathname)
    }
  }, [outcome])

  const connect = async (provider: OAuthProvider) => {
    setStartFailed(false)
    const response = await api.linkOAuthProvider(provider)
    if (response.data?.url) {
      window.location.assign(response.data.url)
      return
    }
    setStartFailed(true)
  }

  let result: { ok: boolean; text: string } | null = null
  if (startFailed) {
    result = { ok: false, text: t('connectErrors.failed') }
  } else if (outcome.linked && outcome.linked === current && isProvider(outcome.linked)) {
    // Only when the account really signs in with it now: a link can say anything
    result = { ok: true, text: t('connected', { provider: providerConfig[outcome.linked].name }) }
  } else if (outcome.code) {
    const known = errorCodes.find((c) => c === outcome.code) ?? 'failed'
    result = { ok: false, text: t(`connectErrors.${known}`) }
  }

  const others = providers.filter((name) => name !== current)
  if (others.length === 0 && !result) return null

  return (
    <div className="mt-3">
      {others.length > 0 && (
        <>
          <div className="flex flex-wrap gap-2">
            {others.map((name) => {
              const { name: label, icon: Icon } = providerConfig[name]
              return (
                <button
                  key={name}
                  type="button"
                  onClick={() => connect(name)}
                  className="bg-card border-card-border text-text-primary inline-flex items-center gap-2 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors"
                >
                  <Icon className="h-4 w-4" />
                  {t('connect', { provider: label })}
                </button>
              )
            })}
          </div>
          <p className="text-text-muted mt-1 text-xs">{t('connectHint')}</p>
        </>
      )}
      {result && (
        <p role="status" className={`mt-2 text-sm ${result.ok ? 'text-success' : 'text-error'}`}>
          {result.text}
        </p>
      )}
    </div>
  )
}
