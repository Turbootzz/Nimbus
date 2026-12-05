'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import { personalApi } from '@/lib/personal'

const SIGNED_OUT_KEY = 'nimbus-guest-signed-out'

// Called on sign-out: whoever signs out wants the login form, not to be
// let straight back in as a guest
export function rememberSignOut() {
  try {
    sessionStorage.setItem(SIGNED_OUT_KEY, '1')
  } catch {
    // sessionStorage is blocked: the guest session then starts by itself again
  }
}

function signedOut(): boolean {
  try {
    return sessionStorage.getItem(SIGNED_OUT_KEY) === '1'
  } catch {
    return false
  }
}

// Personal fork (docs/PERSONAL.md): on the home network the server offers a
// read-only guest session without a password. The login page takes it by
// itself, unless the user just signed out; then it is a button.
export default function GuestAccess() {
  const t = useTranslations('personal.guest')
  const [available, setAvailable] = useState(false)
  const [entering, setEntering] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const enter = async () => {
    setEntering(true)
    setError(null)
    const response = await personalApi.guestLogin()
    if (response.error || !response.data) {
      setError(response.error?.message || t('failed'))
      setEntering(false)
      return
    }
    window.location.href = response.data.redirect || '/dashboard'
  }

  useEffect(() => {
    let cancelled = false
    personalApi.guestStatus().then((response) => {
      if (cancelled || !response.data?.available) return
      setAvailable(true)
      if (!signedOut()) enter()
    })
    return () => {
      cancelled = true
    }
    // Once, when the page opens
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  if (!available) return null
  return (
    <div className="mb-4 text-center">
      <button
        type="button"
        onClick={enter}
        disabled={entering}
        className="border-card-border text-text-primary hover:bg-card-hover w-full rounded-md border px-3 py-2 text-sm transition-colors disabled:opacity-50"
      >
        {entering ? t('entering') : t('enter')}
      </button>
      <p className="text-text-muted mt-1 text-xs">{t('hint')}</p>
      {error && <p className="text-error mt-1 text-xs">{error}</p>}
    </div>
  )
}
