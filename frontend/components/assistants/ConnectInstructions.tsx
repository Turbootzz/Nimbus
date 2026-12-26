'use client'

import { useSyncExternalStore, useState } from 'react'
import Link from 'next/link'
import { useTranslations } from 'next-intl'
import { mcpUrl } from '@/lib/utils/api-url'

const codeStyle =
  'bg-card border-card-border text-text-primary block overflow-x-auto rounded border px-3 py-2 font-mono text-sm break-all'

// Apps refuse to sign in over plain http, except to the computer they run on
function canSignIn(url: string): boolean {
  const { protocol, hostname } = new URL(url)
  return protocol === 'https:' || ['localhost', '127.0.0.1', '[::1]'].includes(hostname)
}

// How to connect an AI app: the address, and the steps for Claude
export default function ConnectInstructions() {
  const t = useTranslations('assistants.connect')
  const [copied, setCopied] = useState(false)
  // Depends on the address in the browser, which the server doesn't know
  const url = useSyncExternalStore(
    () => () => {},
    mcpUrl,
    () => ''
  )

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url)
      setCopied(true)
    } catch {
      // Clipboard unavailable (e.g. non-secure context); the address stays visible to copy
    }
  }

  return (
    <section className="glass-card border-card-border mb-8 rounded-lg border p-6">
      <h2 className="text-text-primary mb-1 text-lg font-semibold">{t('title')}</h2>
      <p className="text-text-secondary mb-4 text-sm">{t('description')}</p>

      <div className="mb-4 flex items-center gap-2">
        <code className={`${codeStyle} flex-1`}>{url}</code>
        <button
          onClick={copy}
          className="bg-primary hover:bg-primary/90 shrink-0 rounded-lg px-3 py-2 text-sm font-medium text-white transition-colors"
        >
          {copied ? t('copied') : t('copy')}
        </button>
      </div>
      {url && !canSignIn(url) && (
        <p className="text-text-primary mb-4 rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-sm">
          {t('needsHttps')}
        </p>
      )}

      <div className="grid gap-6 sm:grid-cols-2">
        <div>
          <h3 className="text-text-primary mb-2 text-sm font-semibold">{t('claude.title')}</h3>
          <ol className="text-text-secondary list-decimal space-y-1 pl-5 text-sm">
            <li>{t('claude.add')}</li>
            <li>{t('claude.paste')}</li>
            <li>{t('claude.signIn')}</li>
          </ol>
          <p className="text-text-muted mt-2 text-xs">{t('claude.reachable')}</p>
        </div>
        <div className="min-w-0">
          <h3 className="text-text-primary mb-2 text-sm font-semibold">Claude Code</h3>
          <p className="text-text-secondary mb-2 text-sm">{t('claudeCode')}</p>
          <code className={codeStyle}>claude mcp add --transport http nimbus {url}</code>
          <code className={`${codeStyle} mt-2`}>claude mcp login nimbus</code>
        </div>
      </div>

      <p className="text-text-secondary mt-6 text-sm">
        {t.rich('token', {
          link: (chunks) => (
            <Link href="/settings/api-tokens" className="text-primary hover:underline">
              {chunks}
            </Link>
          ),
        })}
      </p>
    </section>
  )
}
