'use client'

import { useState } from 'react'
import { useTranslations } from 'next-intl'
import type { OAuthProvider } from '@/types'
import { api } from '@/lib/api'
import GoogleIcon from './icons/GoogleIcon'
import GitHubIcon from './icons/GitHubIcon'
import DiscordIcon from './icons/DiscordIcon'
import OIDCIcon from './icons/OIDCIcon'

interface OAuthButtonProps {
  provider: OAuthProvider
  redirectTo?: string
  rememberMe?: boolean
  className?: string
}

export const providerConfig = {
  google: {
    name: 'Google',
    icon: GoogleIcon,
    iconSize: 'h-5 w-5',
    bgColor: 'bg-white hover:bg-gray-50',
    textColor: 'text-gray-700',
    borderColor: 'border-gray-300',
  },
  github: {
    name: 'GitHub',
    icon: GitHubIcon,
    iconSize: 'h-5 w-5',
    bgColor: 'bg-gray-900 hover:bg-gray-800',
    textColor: 'text-white',
    borderColor: 'border-gray-900',
  },
  discord: {
    name: 'Discord',
    icon: DiscordIcon,
    iconSize: 'h-5 w-5',
    bgColor: 'bg-[#5865F2] hover:bg-[#4752C4]',
    textColor: 'text-white',
    borderColor: 'border-[#5865F2]',
  },
  oidc: {
    name: 'SSO',
    icon: OIDCIcon,
    iconSize: 'h-5 w-5',
    bgColor: 'bg-gray-700 hover:bg-gray-600',
    textColor: 'text-white',
    borderColor: 'border-gray-700',
  },
}

export default function OAuthButton({
  provider,
  redirectTo,
  rememberMe,
  className = '',
}: OAuthButtonProps) {
  const t = useTranslations('auth.oauth')
  const [isLoading, setIsLoading] = useState(false)
  const config = providerConfig[provider]
  const Icon = config.icon

  const handleClick = () => {
    setIsLoading(true)
    api.initiateOAuth(provider, redirectTo, rememberMe)
  }

  return (
    <button
      type="button"
      onClick={handleClick}
      disabled={isLoading}
      className={`flex w-full items-center justify-center gap-3 rounded-lg border px-4 py-2.5 font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${config.bgColor} ${config.textColor} ${config.borderColor} ${className}`}
    >
      <span className="flex items-center">
        <Icon className={config.iconSize} />
      </span>
      <span>{isLoading ? t('connecting') : t('continueWith', { provider: config.name })}</span>
    </button>
  )
}
