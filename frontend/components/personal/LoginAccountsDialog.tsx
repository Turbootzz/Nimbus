'use client'

import { useMemo, useState } from 'react'
import { useTranslations } from 'next-intl'
import { PlusIcon, TrashIcon, XMarkIcon } from '@heroicons/react/24/outline'
import type { Group, Service } from '@/types'
import { useModalLayer } from '@/hooks/useModalLayer'
import { getPersonalData, saveAccounts } from '@/lib/personal'
import {
  ACCOUNT_COLORS,
  MAX_ACCOUNTS,
  MAX_ACCOUNT_EMAIL,
  MAX_ACCOUNT_NAME,
  accountUse,
  assignAccount,
  newAccountId,
  pruneAccounts,
  validEmail,
  withAccounts,
  type LoginAccount,
  type LoginAccounts,
} from '@/lib/login-accounts'
import { inputClass, labelClass } from '@/components/widgets/forms/fieldStyles'

interface LoginAccountsDialogProps {
  // The groups of the board, tabs and sections alike, in the order of the page
  groups: Group[]
  // The tab each section is in, by the ID of the section
  parents: Record<string, string>
  services: Service[]
  onClose: () => void
}

// The services of a group and, when it is a tab, of the sections inside it.
// A service without a group is in the default one.
export function servicesOfGroup(
  group: Group,
  parents: Record<string, string>,
  services: Service[]
): string[] {
  return services
    .filter((service) => {
      const groupId = service.group_id ?? ''
      return groupId ? groupId === group.id || parents[groupId] === group.id : !!group.is_default
    })
    .map((service) => service.id)
}

// Personal fork (docs/PERSONAL.md): the accounts the user signs in to their
// services with, and a way to give one to every service of a group at once.
// Nothing is saved until "Save"; one service at a time is set on its page.
export default function LoginAccountsDialog({
  groups,
  parents,
  services,
  onClose,
}: LoginAccountsDialogProps) {
  const t = useTranslations('personal.accounts.dialog')
  const [doc, setDoc] = useState<LoginAccounts>(() =>
    pruneAccounts(
      getPersonalData().accounts,
      services.map((service) => service.id)
    )
  )
  const [groupId, setGroupId] = useState('')
  const [accountId, setAccountId] = useState('')
  const [note, setNote] = useState<{ text: string; error: boolean } | null>(null)
  const [saving, setSaving] = useState(false)
  const dialogRef = useModalLayer(onClose, !saving)

  const use = useMemo(() => accountUse(doc), [doc])
  // Tabs first, each followed by its sections
  const ordered = useMemo(() => {
    const tabs = groups.filter((group) => !parents[group.id])
    return tabs.flatMap((tab) => [
      { group: tab, nested: false },
      ...groups
        .filter((group) => parents[group.id] === tab.id)
        .map((group) => ({ group, nested: true })),
    ])
  }, [groups, parents])
  const picked = groups.find((group) => group.id === groupId)
  const inPicked = useMemo(
    () => (picked ? servicesOfGroup(picked, parents, services) : []),
    [picked, parents, services]
  )

  const setAccounts = (accounts: LoginAccount[]) => {
    setNote(null)
    setDoc((current) => withAccounts(current, accounts))
  }
  const change = (id: string, patch: Partial<LoginAccount>) =>
    setAccounts(
      doc.accounts.map((account) => (account.id === id ? { ...account, ...patch } : account))
    )
  const add = () =>
    setAccounts([
      ...doc.accounts,
      {
        id: newAccountId(doc.accounts),
        name: '',
        email: '',
        color: ACCOUNT_COLORS[doc.accounts.length % ACCOUNT_COLORS.length],
      },
    ])

  const assign = () => {
    if (inPicked.length === 0) return
    setDoc((current) => assignAccount(current, inPicked, accountId))
    setNote({ text: t('assigned', { count: inPicked.length }), error: false })
  }

  const save = async () => {
    const accounts = doc.accounts.map((account) => ({
      ...account,
      name: account.name.trim(),
      email: account.email.trim(),
    }))
    if (accounts.some((account) => !account.name)) {
      setNote({ text: t('errorName'), error: true })
      return
    }
    const wrong = accounts.find((account) => !validEmail(account.email))
    if (wrong) {
      setNote({ text: t('errorEmail', { email: wrong.email }), error: true })
      return
    }
    setSaving(true)
    const saved = await saveAccounts(withAccounts(doc, accounts))
    setSaving(false)
    if (saved) onClose()
    else setNote({ text: t('errorSave'), error: true })
  }

  const button =
    'border-card-border text-text-primary hover:bg-card-hover rounded-md border px-3 py-1.5 text-sm transition-colors disabled:opacity-50'
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div
        className={`absolute inset-0 bg-black/50 ${saving ? 'cursor-not-allowed' : ''}`}
        onClick={saving ? undefined : onClose}
        aria-hidden="true"
      />
      <div
        ref={dialogRef}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-labelledby="login-accounts-title"
        className="bg-card border-card-border relative z-10 flex max-h-full w-full max-w-2xl flex-col rounded-lg border shadow-lg focus:outline-none"
      >
        <div className="border-card-border flex items-center justify-between border-b p-4">
          <h3 id="login-accounts-title" className="text-text-primary text-lg font-semibold">
            {t('title')}
          </h3>
          <button
            type="button"
            onClick={onClose}
            disabled={saving}
            className="text-text-secondary hover:text-text-primary transition-colors"
            aria-label={t('close')}
          >
            <XMarkIcon className="h-5 w-5" />
          </button>
        </div>

        <div className="space-y-5 overflow-y-auto p-4">
          <p className="text-text-secondary text-sm">{t('intro')}</p>

          <div className="space-y-2">
            {doc.accounts.length === 0 && <p className="text-text-muted text-sm">{t('empty')}</p>}
            {doc.accounts.map((account, index) => (
              <div key={account.id} className="flex flex-wrap items-center gap-2">
                <input
                  type="color"
                  value={account.color}
                  onChange={(e) => change(account.id, { color: e.target.value })}
                  aria-label={t('colorOf', { n: index + 1 })}
                  className="border-card-border h-9 w-9 shrink-0 cursor-pointer rounded-md border bg-transparent p-0.5"
                />
                <input
                  type="text"
                  value={account.name}
                  maxLength={MAX_ACCOUNT_NAME}
                  onChange={(e) => change(account.id, { name: e.target.value })}
                  placeholder={t('namePlaceholder')}
                  aria-label={t('nameOf', { n: index + 1 })}
                  className={`${inputClass} !w-32 shrink-0`}
                />
                <input
                  type="email"
                  value={account.email}
                  maxLength={MAX_ACCOUNT_EMAIL}
                  onChange={(e) => change(account.id, { email: e.target.value })}
                  placeholder={t('emailPlaceholder')}
                  aria-label={t('emailOf', { n: index + 1 })}
                  autoComplete="off"
                  spellCheck={false}
                  className={`${inputClass} min-w-40 flex-1`}
                />
                <span className="text-text-muted w-24 shrink-0 text-xs">
                  {t('used', { count: use[account.id] ?? 0 })}
                </span>
                <button
                  type="button"
                  onClick={() =>
                    setAccounts(doc.accounts.filter((other) => other.id !== account.id))
                  }
                  className="text-text-muted hover:text-error shrink-0 p-1 transition-colors"
                  aria-label={t('remove', { n: index + 1 })}
                >
                  <TrashIcon className="h-4 w-4" />
                </button>
              </div>
            ))}
            <button
              type="button"
              onClick={add}
              disabled={doc.accounts.length >= MAX_ACCOUNTS}
              className="text-primary hover:text-primary-hover inline-flex items-center gap-1 text-sm font-medium disabled:opacity-50"
            >
              <PlusIcon className="h-4 w-4" />
              {t('add')}
            </button>
          </div>

          {doc.accounts.length > 0 && groups.length > 0 && (
            <div className="border-card-border space-y-3 border-t pt-4">
              <div>
                <h4 className="text-text-primary text-sm font-semibold">{t('assignTitle')}</h4>
                <p className="text-text-muted text-xs">{t('assignHint')}</p>
              </div>
              <div className="flex flex-wrap items-end gap-2">
                <div className="min-w-40 flex-1">
                  <label htmlFor="login-accounts-group" className={labelClass}>
                    {t('group')}
                  </label>
                  <select
                    id="login-accounts-group"
                    value={groupId}
                    onChange={(e) => setGroupId(e.target.value)}
                    className={inputClass}
                  >
                    <option value="">—</option>
                    {ordered.map(({ group, nested }) => (
                      <option key={group.id} value={group.id}>
                        {nested ? `   ${group.name}` : group.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="min-w-40 flex-1">
                  <label htmlFor="login-accounts-account" className={labelClass}>
                    {t('account')}
                  </label>
                  <select
                    id="login-accounts-account"
                    value={accountId}
                    onChange={(e) => setAccountId(e.target.value)}
                    className={inputClass}
                  >
                    <option value="">{t('none')}</option>
                    {doc.accounts.map((account) => (
                      <option key={account.id} value={account.id}>
                        {account.name || account.email || account.id}
                      </option>
                    ))}
                  </select>
                </div>
                <button
                  type="button"
                  onClick={assign}
                  disabled={inPicked.length === 0}
                  className={button}
                >
                  {t('assign', { count: inPicked.length })}
                </button>
              </div>
            </div>
          )}

          {note && (
            <p role="status" className={`text-sm ${note.error ? 'text-error' : 'text-success'}`}>
              {note.text}
            </p>
          )}
        </div>

        <div className="border-card-border flex justify-end gap-2 border-t p-4">
          <button type="button" onClick={onClose} disabled={saving} className={button}>
            {t('cancel')}
          </button>
          <button
            type="button"
            onClick={save}
            disabled={saving}
            className="bg-primary hover:bg-primary-hover rounded-md px-3 py-1.5 text-sm font-medium text-white transition-colors disabled:opacity-50"
          >
            {saving ? t('saving') : t('save')}
          </button>
        </div>
      </div>
    </div>
  )
}
