'use client'

import { useState } from 'react'
import { useTranslations } from 'next-intl'
import ConfirmDialog from '@/components/ui/ConfirmDialog'
import { personalApi } from '@/lib/personal'

interface IntegrationActionButtonProps {
  integrationId: string
  // Key of the action, as the integration kind names it
  action: string
  label: string
  // Question asked before running; without one the action runs at once
  confirm?: string
  className?: string
  // Shown but not usable, like on a board someone else shares
  disabled?: boolean
  // Where the outcome goes; the button shows it itself when this is missing
  onResult?: (message: string, failed: boolean) => void
}

// Personal fork (docs/PERSONAL.md): runs one action of an integration
export default function IntegrationActionButton({
  integrationId,
  action,
  label,
  confirm,
  className,
  disabled = false,
  onResult,
}: IntegrationActionButtonProps) {
  const t = useTranslations('personal.actions')
  const [asking, setAsking] = useState(false)
  const [running, setRunning] = useState(false)
  const [result, setResult] = useState<{ text: string; failed: boolean } | null>(null)

  const run = async () => {
    setAsking(false)
    setRunning(true)
    setResult(null)
    try {
      const response = await personalApi.runAction(integrationId, action)
      const failed = !!response.error || !response.data
      const text = failed ? response.error?.message || t('failed') : response.data!.message
      if (onResult) onResult(text, failed)
      else setResult({ text, failed })
    } finally {
      setRunning(false)
    }
  }

  return (
    <>
      <button
        type="button"
        onClick={() => (confirm ? setAsking(true) : run())}
        disabled={running || disabled}
        className={
          className ??
          'border-card-border text-text-primary hover:bg-card-hover rounded-md border px-3 py-1.5 text-sm transition-colors disabled:opacity-50'
        }
      >
        {running ? t('running') : label}
      </button>
      {result && (
        <p
          role="status"
          className={`mt-1 text-xs break-words ${result.failed ? 'text-error' : 'text-text-secondary'}`}
        >
          {result.text}
        </p>
      )}
      {asking && confirm && (
        <ConfirmDialog
          title={label}
          message={confirm}
          confirmLabel={t('confirm')}
          onConfirm={run}
          onCancel={() => setAsking(false)}
        />
      )}
    </>
  )
}
