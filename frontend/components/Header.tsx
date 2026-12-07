'use client'

import { Bars3Icon } from '@heroicons/react/24/outline'
import { useTranslations } from 'next-intl'
import UserMenu from './UserMenu'
import ThemeToggle from './ThemeToggle'
import SearchButton from './SearchButton'
import { useHoverStyle, hoverStyles } from '@/hooks/useHoverStyle'

interface HeaderProps {
  onMenuClick: () => void
  title?: string
}

export default function Header({ onMenuClick, title }: HeaderProps) {
  const t = useTranslations('layout')
  const iconHover = useHoverStyle(hoverStyles.iconButton)

  return (
    <header
      data-classic-chrome
      data-chrome
      className="sticky top-0 z-30 border-b"
      style={{
        backgroundColor: 'var(--color-card)',
        borderColor: 'var(--color-card-border)',
      }}
    >
      <div className="flex h-16 items-center justify-between px-4 sm:px-6 lg:px-8">
        {/* Mobile menu button */}
        <button
          onClick={onMenuClick}
          className="rounded-md p-2 focus:outline-none lg:hidden"
          aria-label={t('header.openMenu')}
          aria-expanded={false}
          style={{ color: 'var(--color-text-secondary)' }}
          {...iconHover}
        >
          <Bars3Icon className="h-6 w-6" />
        </button>

        {/* Page title (desktop) */}
        <div className="hidden lg:block">
          <h1 className="text-xl font-semibold" style={{ color: 'var(--color-text-primary)' }}>
            {title ?? t('routes.dashboard')}
          </h1>
        </div>

        {/* Right section */}
        <div className="flex items-center space-x-4">
          <SearchButton />

          {/* Theme toggle */}
          <ThemeToggle />

          {/* User menu */}
          <UserMenu />
        </div>
      </div>
    </header>
  )
}
