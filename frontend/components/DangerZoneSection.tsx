'use client'

import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useRouter } from 'next/navigation'
import { useTranslations } from 'next-intl'
import { ThemedInput } from '@/components/ui/ThemedInput'
import { api } from '@/lib/api'

interface DangerZoneSectionProps {
  email: string
  role: 'admin' | 'user'
}

export default function DangerZoneSection({ email, role }: DangerZoneSectionProps) {
  const t = useTranslations('settings.dangerZone')
  const router = useRouter()
  const [isModalOpen, setIsModalOpen] = useState(false)
  const [confirmText, setConfirmText] = useState('')
  const [isDeleting, setIsDeleting] = useState(false)
  const [error, setError] = useState('')
  const [isLastAdmin, setIsLastAdmin] = useState(false)
  const [isCheckingAdmins, setIsCheckingAdmins] = useState(role === 'admin')
  const [statsError, setStatsError] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const openerRef = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (role !== 'admin') return
    let cancelled = false
    api
      .getUserStats()
      .then((res) => {
        if (cancelled) return
        if (res.error || !res.data) {
          console.error('Failed to load admin count:', res.error?.message)
          setStatsError(true)
        } else if (res.data.admins <= 1) {
          setIsLastAdmin(true)
        }
        setIsCheckingAdmins(false)
      })
      .catch((err) => {
        if (cancelled) return
        console.error('Failed to load admin count:', err)
        setStatsError(true)
        setIsCheckingAdmins(false)
      })
    return () => {
      cancelled = true
    }
  }, [role])

  const closeModal = () => {
    if (isDeleting) return
    setIsModalOpen(false)
    setConfirmText('')
    setError('')
    openerRef.current?.focus()
  }

  useEffect(() => {
    if (!isModalOpen) return
    inputRef.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeModal()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
    // closeModal reads isDeleting; we re-bind on open/close which is enough
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isModalOpen])

  const handleDelete = async () => {
    setError('')
    setIsDeleting(true)
    try {
      const response = await api.deleteAccount()
      if (response.error) {
        setError(response.error.message)
        setIsDeleting(false)
        return
      }
      router.push('/login')
    } catch {
      setError(t('unexpected'))
      setIsDeleting(false)
    }
  }

  const isConfirmed = confirmText === email

  return (
    <div>
      <h3 className="mb-2 text-sm font-medium" style={{ color: 'var(--color-error)' }}>
        {t('title')}
      </h3>
      {isLastAdmin ? (
        <p className="text-sm" style={{ color: 'var(--color-text-secondary)' }}>
          {t('lastAdmin')}
        </p>
      ) : (
        <>
          <p className="mb-3 text-sm" style={{ color: 'var(--color-text-secondary)' }}>
            {t('description')}
          </p>
          {statsError && (
            <p className="mb-3 text-sm" style={{ color: 'var(--color-error)' }}>
              {t('statsError')}
            </p>
          )}
          <button
            ref={openerRef}
            type="button"
            onClick={() => setIsModalOpen(true)}
            disabled={isCheckingAdmins}
            className="rounded-lg px-4 py-2 text-sm font-medium text-white transition hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
            style={{ backgroundColor: 'var(--color-error)' }}
          >
            {t('deleteMine')}
          </button>
        </>
      )}

      {/* On the body: the card around this section can have a backdrop filter,
          which would keep a fixed dialog inside the card */}
      {isModalOpen &&
        !isLastAdmin &&
        createPortal(
          <div className="fixed inset-0 z-50 flex items-center justify-center p-4">
            <div className="absolute inset-0 bg-black/50" onClick={closeModal} />
            <div
              role="dialog"
              aria-modal="true"
              aria-labelledby="dangerzone-dialog-title"
              className="relative z-10 w-full max-w-md rounded-lg border p-6 shadow-lg"
              style={{
                backgroundColor: 'var(--color-card)',
                borderColor: 'var(--color-card-border)',
              }}
            >
              <h3
                id="dangerzone-dialog-title"
                className="mb-2 text-lg font-semibold"
                style={{ color: 'var(--color-text-primary)' }}
              >
                {t('deleteAccount')}
              </h3>
              <p className="mb-4 text-sm" style={{ color: 'var(--color-text-secondary)' }}>
                {t('dialogBody')}
              </p>
              <p className="mb-2 text-sm" style={{ color: 'var(--color-text-secondary)' }}>
                {t.rich('typeToConfirm', {
                  email,
                  mono: (chunks) => <span className="font-mono font-semibold">{chunks}</span>,
                })}
              </p>
              <ThemedInput
                ref={inputRef}
                type="text"
                value={confirmText}
                onChange={(e) => setConfirmText(e.target.value)}
                placeholder={email}
                autoComplete="off"
                disabled={isDeleting}
              />

              {error && (
                <div
                  className="mt-3 rounded-lg p-3 text-sm"
                  style={{
                    backgroundColor: 'var(--color-error)',
                    color: 'white',
                    opacity: 0.9,
                  }}
                >
                  {error}
                </div>
              )}

              <div className="mt-4 flex justify-end gap-2">
                <button
                  type="button"
                  onClick={closeModal}
                  disabled={isDeleting}
                  className="rounded-lg px-4 py-2 text-sm font-medium transition disabled:cursor-not-allowed disabled:opacity-50"
                  style={{ color: 'var(--color-text-secondary)' }}
                >
                  {t('cancel')}
                </button>
                <button
                  type="button"
                  onClick={handleDelete}
                  disabled={!isConfirmed || isDeleting}
                  className="rounded-lg px-4 py-2 text-sm font-medium text-white transition hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
                  style={{ backgroundColor: 'var(--color-error)' }}
                >
                  {isDeleting ? t('deleting') : t('deleteAccount')}
                </button>
              </div>
            </div>
          </div>,
          document.body
        )}
    </div>
  )
}
