'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import { announceUser } from '@/lib/user-events'
import { api } from '@/lib/api'
import type { User } from '@/types'
import UserAvatar from '@/components/UserAvatar'
import ChangePasswordSection from '@/components/ChangePasswordSection'
import ConnectProviders from '@/components/ConnectProviders'
import DangerZoneSection from '@/components/DangerZoneSection'
import LanguageSettings from '@/components/LanguageSettings'
import GoogleIcon from '@/components/icons/GoogleIcon'
import GitHubIcon from '@/components/icons/GitHubIcon'
import DiscordIcon from '@/components/icons/DiscordIcon'
import OIDCIcon from '@/components/icons/OIDCIcon'

export default function ProfilePage() {
  const t = useTranslations('settings.profile')
  const [user, setUser] = useState<User | null>(null)
  const [isLoading, setIsLoading] = useState(true)
  const [isUploading, setIsUploading] = useState(false)
  const [uploadError, setUploadError] = useState('')

  useEffect(() => {
    const fetchUser = async () => {
      try {
        const response = await api.getCurrentUser()
        if (response.data) {
          setUser(response.data)
        }
      } catch (error) {
        console.error('Failed to fetch user:', error)
        // Consider adding error state to show user-friendly message
      } finally {
        setIsLoading(false)
      }
    }
    fetchUser()
  }, [])

  const handleAvatarUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return

    // Validate file type
    if (!file.type.startsWith('image/')) {
      setUploadError(t('notImage'))
      return
    }

    // Validate file size (max 5MB)
    if (file.size > 5 * 1024 * 1024) {
      setUploadError(t('tooLarge'))
      return
    }

    setIsUploading(true)
    setUploadError('')

    const formData = new FormData()
    formData.append('avatar', file)

    const response = await api.uploadAvatar(formData)
    if (response.data) {
      setUser(response.data)
      announceUser(response.data)
    } else if (response.error) {
      setUploadError(response.error.message)
    }

    setIsUploading(false)
  }

  const getProviderIcon = (provider: string) => {
    switch (provider) {
      case 'google':
        return <GoogleIcon className="h-5 w-5" />
      case 'github':
        return <GitHubIcon className="h-5 w-5" />
      case 'discord':
        return <DiscordIcon className="h-5 w-5" />
      case 'oidc':
        return <OIDCIcon className="h-5 w-5" />
      default:
        return null
    }
  }

  const getProviderName = (provider: string) => {
    switch (provider) {
      case 'google':
        return 'Google'
      case 'github':
        return 'GitHub'
      case 'discord':
        return 'Discord'
      case 'local':
        return t('emailPassword')
      case 'oidc':
        return 'SSO'
      default:
        return provider
    }
  }

  if (isLoading) {
    return (
      <div className="animate-appear-late p-4 sm:p-6">
        <h1
          className="wallpaper-panel mb-4 text-2xl font-bold sm:text-3xl"
          style={{ color: 'var(--color-text-primary)' }}
        >
          {t('title')}
        </h1>
        <p className="wallpaper-panel" style={{ color: 'var(--color-text-secondary)' }}>
          {t('loading')}
        </p>
      </div>
    )
  }

  return (
    <div className="p-4 sm:p-6">
      <h1
        className="wallpaper-panel mb-4 text-2xl font-bold sm:text-3xl"
        style={{ color: 'var(--color-text-primary)' }}
      >
        {t('title')}
      </h1>

      <div className="glass-card border-card-border max-w-2xl rounded-lg border p-6">
        <div className="space-y-6">
          {/* Profile Picture Section */}
          <div>
            <label
              className="mb-3 block text-sm font-medium"
              style={{ color: 'var(--color-text-secondary)' }}
            >
              {t('picture')}
            </label>
            <div className="flex items-center space-x-4">
              <UserAvatar
                avatarUrl={user?.avatar_url}
                name={user?.name || t('defaultName')}
                size={80}
                className="h-20 w-20"
              />

              {/* An account with a password keeps its own picture, also next to a provider */}
              {(user?.has_password ?? user?.provider === 'local') ? (
                <div className="flex-1">
                  <label
                    htmlFor="avatar-upload"
                    className="inline-flex cursor-pointer items-center rounded-lg border px-4 py-2 text-sm font-medium transition-colors"
                    style={{
                      backgroundColor: 'var(--color-card)',
                      borderColor: 'var(--color-card-border)',
                      color: 'var(--color-text-primary)',
                    }}
                  >
                    {isUploading ? t('uploading') : t('upload')}
                  </label>
                  <input
                    id="avatar-upload"
                    type="file"
                    accept="image/*"
                    onChange={handleAvatarUpload}
                    disabled={isUploading}
                    className="hidden"
                  />
                  <p className="mt-1 text-xs" style={{ color: 'var(--color-text-muted)' }}>
                    {t('pictureHint')}
                  </p>
                  {uploadError && (
                    <p className="mt-1 text-xs" style={{ color: 'var(--color-error)' }}>
                      {uploadError}
                    </p>
                  )}
                </div>
              ) : (
                <div className="flex-1">
                  <p className="text-sm" style={{ color: 'var(--color-text-secondary)' }}>
                    {t('syncedFrom', { provider: getProviderName(user?.provider || '') })}
                  </p>
                  <p className="mt-1 text-xs" style={{ color: 'var(--color-text-muted)' }}>
                    {t('updateIn', { provider: getProviderName(user?.provider || '') })}
                  </p>
                </div>
              )}
            </div>
          </div>

          <div className="border-t" style={{ borderColor: 'var(--color-card-border)' }} />

          {/* Account Provider */}
          <div>
            <label
              className="mb-1 block text-sm font-medium"
              style={{ color: 'var(--color-text-secondary)' }}
            >
              {t('signInMethod')}
            </label>
            <div className="flex items-center space-x-2">
              {getProviderIcon(user?.provider || 'local')}
              <p className="text-lg" style={{ color: 'var(--color-text-primary)' }}>
                {getProviderName(user?.provider || 'local')}
              </p>
            </div>
            {user && <ConnectProviders current={user.provider} />}
          </div>

          {/* Name */}
          <div>
            <label
              className="mb-1 block text-sm font-medium"
              style={{ color: 'var(--color-text-secondary)' }}
            >
              {t('name')}
            </label>
            <p className="text-lg" style={{ color: 'var(--color-text-primary)' }}>
              {user?.name}
            </p>
          </div>

          {/* Email */}
          <div>
            <label
              className="mb-1 block text-sm font-medium"
              style={{ color: 'var(--color-text-secondary)' }}
            >
              {t('email')}
            </label>
            <p className="text-lg" style={{ color: 'var(--color-text-primary)' }}>
              {user?.email}
            </p>
          </div>

          {/* Role */}
          <div>
            <label
              className="mb-1 block text-sm font-medium"
              style={{ color: 'var(--color-text-secondary)' }}
            >
              {t('role')}
            </label>
            <p className="text-lg capitalize" style={{ color: 'var(--color-text-primary)' }}>
              {user && t(`roles.${user.role}`)}
            </p>
          </div>

          <div className="border-t" style={{ borderColor: 'var(--color-card-border)' }} />
          <LanguageSettings />

          {/* Change Password: for an account that has one, also next to a provider */}
          {(user?.has_password ?? user?.provider === 'local') && (
            <>
              <div className="border-t" style={{ borderColor: 'var(--color-card-border)' }} />
              <ChangePasswordSection />
            </>
          )}

          {user && (
            <>
              <div className="border-t" style={{ borderColor: 'var(--color-card-border)' }} />
              <DangerZoneSection email={user.email} role={user.role} />
            </>
          )}
        </div>
      </div>
    </div>
  )
}
