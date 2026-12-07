'use client'

import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { useTranslations } from 'next-intl'
import { CheckIcon, ClipboardDocumentIcon } from '@heroicons/react/24/outline'
import { usePersonalData } from '@/lib/personal'
import { accountOf, type LoginAccount } from '@/lib/login-accounts'

// The account a service is signed in to with, if the user has said so
export function useLoginAccount(serviceId: string): LoginAccount | undefined {
  const { accounts } = usePersonalData()
  return accountOf(accounts, serviceId)
}

interface LoginAccountLineProps {
  account: LoginAccount
  // line: the email alone, and the whole line copies it (cards).
  // row: the label of the account, the email in fixed-width letters and a
  // button that says what it does (the detail style).
  variant?: 'line' | 'row'
  // Shown, but nothing to press: in edit mode a click on the tile is for
  // moving it or changing its size
  inert?: boolean
  className?: string
}

const COPIED_MS = 1500

// Personal fork (docs/PERSONAL.md): the email the user signs in to a
// service with, on its tile, with a way to copy it. It sits inside the link
// of the tile, so copying must not also open the service.
export default function LoginAccountLine({
  account,
  variant = 'line',
  inert = false,
  className = '',
}: LoginAccountLineProps) {
  const t = useTranslations('personal.accounts')
  const [result, setResult] = useState<'copied' | 'failed' | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])

  const copy = async (event: MouseEvent) => {
    event.preventDefault()
    event.stopPropagation()
    let copied = true
    try {
      await navigator.clipboard.writeText(account.email)
    } catch {
      // No clipboard: an http page, or the browser said no
      copied = false
    }
    setResult(copied ? 'copied' : 'failed')
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setResult(null), COPIED_MS)
  }

  const dot = (
    <span
      className="h-2 w-2 shrink-0 rounded-full"
      style={{ backgroundColor: account.color }}
      aria-hidden="true"
    />
  )
  const icon =
    result === 'copied' ? (
      <CheckIcon className="text-success h-3.5 w-3.5 shrink-0" aria-hidden="true" />
    ) : (
      <ClipboardDocumentIcon className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
    )
  const said = result === 'copied' ? t('copied') : result === 'failed' ? t('copyFailed') : null
  const title = t('title', { name: account.name, email: account.email })

  if (variant === 'row') {
    const button =
      'border-card-border text-text-secondary inline-flex shrink-0 items-center gap-1 rounded-md border px-2 py-1 text-xs transition-colors'
    return (
      <span className={`flex min-w-0 items-center gap-2 ${className}`} title={title}>
        {dot}
        <span className="text-text-secondary max-w-[40%] shrink-0 truncate text-xs font-semibold tracking-wide uppercase">
          {account.name}
        </span>
        <span className="text-text-primary min-w-0 flex-1 truncate font-mono text-xs">
          {account.email}
        </span>
        {!inert && (
          <button
            type="button"
            onClick={copy}
            className={`${button} hover:text-text-primary hover:border-text-muted`}
            aria-label={t('copy', { email: account.email })}
          >
            {icon}
            <span aria-live="polite">{said ?? t('copyShort')}</span>
          </button>
        )}
      </span>
    )
  }

  const line = `flex w-full min-w-0 items-center gap-1.5 text-left ${className}`
  if (inert) {
    return (
      <span className={`text-text-secondary ${line}`} title={title}>
        {dot}
        <span className="min-w-0 flex-1 truncate">{account.email}</span>
      </span>
    )
  }
  return (
    <button
      type="button"
      onClick={copy}
      title={title}
      aria-label={t('copy', { email: account.email })}
      className={`text-text-secondary hover:text-text-primary rounded transition-colors ${line}`}
    >
      {dot}
      <span className="min-w-0 flex-1 truncate" aria-live="polite">
        {said ?? account.email}
      </span>
      <span className="text-text-muted flex">{icon}</span>
    </button>
  )
}
