'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslations } from 'next-intl'
import { ArrowUturnLeftIcon, ArrowUturnRightIcon } from '@heroicons/react/24/outline'
import ConfirmDialog from '@/components/ui/ConfirmDialog'
import { useRelativeTime } from '@/hooks/useRelativeTime'
import { api } from '@/lib/api'
import { announceDashboardChange, onDashboardChange } from '@/lib/user-events'
import type { AssistantChange, AssistantChangeConflict } from '@/types'

type Action = 'undo' | 'redo'

// Names shown before "and 3 more"
const NAMES_SHOWN = 5

const revertAction = (change: AssistantChange): Action => (change.undone_at ? 'redo' : 'undo')

// What AI assistants changed on the dashboard, with a way back
export default function RecentChanges() {
  const t = useTranslations('assistants.changes')
  const relativeTime = useRelativeTime()
  const [changes, setChanges] = useState<AssistantChange[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  // For screen readers: the list only shows it
  const [done, setDone] = useState('')
  const [busy, setBusy] = useState(false)
  // Undoing this one overwrites newer edits: asked first
  const [asking, setAsking] = useState<{
    change: AssistantChange
    conflicts: AssistantChangeConflict[]
  } | null>(null)

  // An answer that a newer load overtook is dropped
  const loads = useRef(0)
  const load = useCallback(async () => {
    const current = ++loads.current
    const response = await api.getAssistantChanges()
    if (current !== loads.current) return
    if (response.data) {
      setChanges(response.data)
      setError(null)
    } else setError(response.error?.message ?? t('loadFailed'))
  }, [t])

  useEffect(() => {
    load()
    return onDashboardChange(load)
  }, [load])

  const describeConflicts = (conflicts: AssistantChangeConflict[]) =>
    [
      ...conflicts
        .slice(0, NAMES_SHOWN)
        .map(({ kind, name, reason }) =>
          t(`conflicts.${reason}`, { item: kind ? itemName(kind, name) : '' })
        ),
      ...(conflicts.length > NAMES_SHOWN
        ? [t('more', { count: conflicts.length - NAMES_SHOWN })]
        : []),
    ].join(' ')

  const itemName = (kind: AssistantChange['items'][number]['kind'], name: string) =>
    kind === 'preferences' ? t('kinds.preferences') : `${t(`kinds.${kind}`)} “${name}”`

  const titleOf = (change: AssistantChange) =>
    change.note || t('untitled', { count: change.items.length })

  const revert = async (change: AssistantChange, force = false) => {
    setBusy(true)
    setError(null)
    setDone('')
    setAsking(null)
    const response = await api.revertAssistantChange(change.id, revertAction(change), force)
    setBusy(false)
    const reverted = response.data
    if (reverted) {
      setChanges((prev) => prev && prev.map((c) => (c.id === reverted.id ? reverted : c)))
      setDone(t(`${revertAction(change)}Done`, { title: titleOf(change) }))
      // Reloads this list too
      announceDashboardChange()
      return
    }
    if (response.error?.code !== 'conflicts') {
      setError(response.error?.message ?? t('failed'))
      return
    }
    const conflicts = response.error.details as AssistantChangeConflict[]
    const blocking = conflicts.filter((conflict) => conflict.blocking)
    if (blocking.length > 0) setError(describeConflicts(blocking))
    else setAsking({ change, conflicts })
  }

  return (
    <>
      <section className="glass-card border-card-border mb-8 rounded-lg border p-6">
        <h2 className="text-text-primary mb-1 text-lg font-semibold">{t('title')}</h2>
        <p className="text-text-secondary mb-4 text-sm">{t('description')}</p>

        <div aria-live="polite">
          {error && <p className="text-error mb-4 text-sm">{error}</p>}
          <p className="sr-only">{done}</p>
        </div>

        {changes?.length === 0 && <p className="text-text-muted text-sm">{t('empty')}</p>}
        <ul className="divide-card-border divide-y">
          {changes?.map((change) => {
            const action = revertAction(change)
            const Icon = action === 'undo' ? ArrowUturnLeftIcon : ArrowUturnRightIcon
            const title = titleOf(change)
            return (
              <li key={change.id} className="py-4 first:pt-0 last:pb-0">
                <div className="flex items-start justify-between gap-4">
                  <div className="min-w-0">
                    <p
                      className={`font-medium break-words ${change.undone_at ? 'text-text-muted line-through' : 'text-text-primary'}`}
                    >
                      {title}
                    </p>
                    <p className="text-text-secondary text-sm">
                      {change.client} · {relativeTime(change.created_at)}
                      {change.undone_at && ` · ${t('undone')}`}
                    </p>
                  </div>
                  <button
                    type="button"
                    onClick={() => revert(change)}
                    disabled={busy}
                    aria-label={`${t(action)}: ${title}`}
                    className="border-card-border text-text-primary hover:bg-card-hover focus-visible:ring-primary inline-flex shrink-0 items-center gap-2 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors focus-visible:ring-2 focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <Icon className="h-4 w-4" aria-hidden="true" />
                    {t(action)}
                  </button>
                </div>
                <details className="mt-1 text-sm">
                  <summary className="text-text-secondary hover:text-text-primary cursor-pointer">
                    {t('details', { count: change.items.length })}
                  </summary>
                  <ul className="text-text-secondary mt-2 space-y-1">
                    {change.items.map((item) => (
                      <li key={`${item.kind}:${item.id}`} className="break-words">
                        <span className="text-text-primary font-medium">
                          {t(`actions.${item.action}`)}
                        </span>{' '}
                        {itemName(item.kind, item.name)}
                        {item.fields &&
                          `: ${item.fields.map((field) => t(`fields.${field}`)).join(', ')}`}
                      </li>
                    ))}
                  </ul>
                </details>
                {!change.undone_at &&
                  change.items.some((i) => i.action === 'deleted' && i.kind === 'service') && (
                    <p className="text-text-muted mt-1 text-sm">{t('notRestored')}</p>
                  )}
              </li>
            )
          })}
        </ul>
      </section>

      {/* Outside the glass card, which would keep the backdrop to itself */}
      {asking && (
        <ConfirmDialog
          title={t(`confirm.${revertAction(asking.change)}Title`)}
          message={`${describeConflicts(asking.conflicts)} ${t('confirm.message')}`}
          confirmLabel={t('confirm.overwrite')}
          onConfirm={() => revert(asking.change, true)}
          onCancel={() => setAsking(null)}
        />
      )}
    </>
  )
}
