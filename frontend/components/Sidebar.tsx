'use client'

import { useEffect, useMemo, useCallback } from 'react'
import Link from 'next/link'
import NimbusLogo from '@/components/NimbusLogo'
import { usePathname, useRouter } from 'next/navigation'
import { useTranslations } from 'next-intl'
import {
  ArrowRightStartOnRectangleIcon,
  XMarkIcon,
  PlusIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
} from '@heroicons/react/24/outline'
import { api } from '@/lib/api'
import { mainNavigation } from '@/lib/navigation'
import { isDashboardPath } from '@/lib/boards'
import { useHomeHref } from '@/hooks/useBoards'
import { useRemembered } from '@/lib/page-memory'
import BoardSwitcher from '@/components/boards/BoardSwitcher'
import type { User } from '@/types'

interface SidebarProps {
  isOpen: boolean
  setIsOpen: (open: boolean) => void
  isDesktopCollapsed: boolean
  setIsDesktopCollapsed: (collapsed: boolean) => void
}

export default function Sidebar({
  isOpen,
  setIsOpen,
  isDesktopCollapsed,
  setIsDesktopCollapsed,
}: SidebarProps) {
  const t = useTranslations('layout')
  const pathname = usePathname()
  const router = useRouter()
  const [currentUser, setCurrentUser] = useRemembered<User | null>('user', null)

  // Load current user to check role
  useEffect(() => {
    const loadUser = async () => {
      try {
        const response = await api.getCurrentUser()
        if (response.data) {
          setCurrentUser(response.data)
        }
      } catch (error) {
        console.error('Failed to load user:', error)
      }
    }
    loadUser()
  }, [setCurrentUser])

  const home = useHomeHref()
  const navigation = useMemo(
    () => mainNavigation(currentUser?.role === 'admin', home),
    [currentUser?.role, home]
  )

  const handleLogout = useCallback(async () => {
    // Clears the httpOnly cookie and the offline copy; never throws
    await api.logout()
    router.push('/login')
  }, [router])

  const isActive = useCallback(
    ({ id, href }: (typeof navigation)[number]) => {
      // Dashboard matches every board, but not /dashboard-something
      if (id === 'dashboard') {
        return isDashboardPath(pathname)
      }
      // Other routes should match if pathname starts with href (e.g., /services matches /services/123)
      return pathname.startsWith(href)
    },
    [pathname]
  )

  // Unified navigation renderer
  // collapsed: whether icons-only mode is active
  // onNavigate: optional callback when a link is clicked (used to close mobile sidebar)
  const renderNavigation = (collapsed: boolean, onNavigate?: () => void) => (
    <>
      {navigation.map((item) => (
        <Link
          key={item.id}
          href={item.href}
          prefetch
          onClick={onNavigate}
          title={collapsed ? t(`nav.${item.id}`) : undefined}
          className={`group flex items-center rounded-md px-3 py-2 text-sm font-medium transition-colors ${
            collapsed ? 'justify-center' : ''
          } ${isActive(item) ? 'text-white' : 'hover:bg-card-border hover:text-text-primary'}`}
          style={{
            backgroundColor: isActive(item) ? 'var(--color-primary)' : undefined,
            // A theme preset names the colour that reads on its accent
            color: isActive(item)
              ? 'var(--color-on-primary, white)'
              : 'var(--color-text-secondary)',
          }}
        >
          <item.icon
            className="h-5 w-5 shrink-0"
            style={{
              color: isActive(item) ? 'var(--color-on-primary, white)' : 'var(--color-text-muted)',
            }}
            aria-hidden="true"
          />
          <span
            className={`overflow-hidden whitespace-nowrap transition-all duration-300 ${
              collapsed ? 'ml-0 max-w-0 opacity-0' : 'ml-3 max-w-40 opacity-100 delay-150'
            }`}
          >
            {t(`nav.${item.id}`)}
          </span>
        </Link>
      ))}

      {/* Add Service Button */}
      <Link
        href="/services/new"
        onClick={onNavigate}
        title={collapsed ? t('sidebar.addService') : undefined}
        className={`group text-text-secondary hover:text-text-primary hover:bg-card-border flex items-center rounded-md px-3 py-2 text-sm font-medium transition-colors ${
          collapsed ? 'justify-center' : ''
        }`}
      >
        <PlusIcon
          className="text-text-muted group-hover:text-text-secondary h-5 w-5 shrink-0"
          aria-hidden="true"
        />
        <span
          className={`overflow-hidden whitespace-nowrap transition-all duration-300 ${
            collapsed ? 'ml-0 max-w-0 opacity-0' : 'ml-3 max-w-40 opacity-100 delay-150'
          }`}
        >
          {t('sidebar.addService')}
        </span>
      </Link>

      <BoardSwitcher variant="list" collapsed={collapsed} onNavigate={onNavigate} />
    </>
  )

  // Nimbus Cloud badge (shown when deployed on Nimbus Cloud)
  const cloudBadge = process.env.NEXT_PUBLIC_NIMBUS_CLOUD === 'true' && (
    <div className="border-sidebar-border flex items-center justify-center gap-1.5 border-t px-4 py-2">
      <a
        href="https://nimbusapp.dev"
        target="_blank"
        rel="noopener noreferrer"
        className="flex items-center gap-1.5 whitespace-nowrap transition-opacity hover:opacity-80"
      >
        <span
          className="inline-block h-1.5 w-1.5 rounded-full"
          style={{ backgroundColor: 'var(--color-primary)' }}
        />
        <span className="text-text-muted text-xs">{t('hostedByNimbusCloud')}</span>
      </a>
    </div>
  )

  // Unified logout button renderer
  const renderLogout = (collapsed: boolean) => (
    <div className="border-sidebar-border shrink-0 border-t p-4">
      <button
        onClick={handleLogout}
        title={collapsed ? t('sidebar.signOut') : undefined}
        className={`group text-text-secondary hover:text-text-primary hover:bg-card-border flex w-full items-center rounded-md px-3 py-2 text-sm font-medium transition-colors ${
          collapsed ? 'justify-center' : ''
        }`}
      >
        <ArrowRightStartOnRectangleIcon
          className="text-text-muted group-hover:text-text-secondary h-5 w-5 shrink-0"
          aria-hidden="true"
        />
        <span
          className={`overflow-hidden whitespace-nowrap transition-all duration-300 ${
            collapsed ? 'ml-0 max-w-0 opacity-0' : 'ml-3 max-w-40 opacity-100 delay-150'
          }`}
        >
          {t('sidebar.signOut')}
        </span>
      </button>
    </div>
  )

  return (
    <>
      {/* Desktop sidebar */}
      <div
        data-sidebar="desktop"
        data-chrome
        className={`hidden transition-all duration-300 lg:fixed lg:inset-y-0 lg:flex lg:flex-col ${isDesktopCollapsed ? 'lg:w-16' : 'lg:w-52'}`}
      >
        <div className="border-sidebar-border bg-sidebar flex grow flex-col overflow-y-auto border-r">
          {/* Logo */}
          <div
            className={`border-sidebar-border flex h-16 shrink-0 items-center border-b ${isDesktopCollapsed ? 'justify-center px-3' : 'px-6'}`}
          >
            <NimbusLogo size={30} />
            <span
              className={`text-text-primary overflow-hidden text-xl font-semibold whitespace-nowrap transition-all duration-300 ${
                isDesktopCollapsed
                  ? 'ml-0 max-w-0 opacity-0'
                  : 'ml-2 max-w-24 opacity-100 delay-150'
              }`}
            >
              Nimbus
            </span>
          </div>

          {/* Navigation */}
          <nav className={`flex-1 space-y-1 py-4 ${isDesktopCollapsed ? 'px-2' : 'px-4'}`}>
            {renderNavigation(isDesktopCollapsed)}
          </nav>

          {process.env.NEXT_PUBLIC_NIMBUS_CLOUD === 'true' && (
            <div
              className={`overflow-hidden transition-opacity duration-200 ${
                isDesktopCollapsed ? 'max-h-0 opacity-0' : 'max-h-10 opacity-100 delay-150'
              }`}
            >
              {cloudBadge}
            </div>
          )}

          {/* Collapse toggle */}
          <div className="border-sidebar-border border-t p-2">
            <button
              onClick={() => setIsDesktopCollapsed(!isDesktopCollapsed)}
              className="hover:bg-card-border focus-visible:ring-primary flex w-full items-center justify-center rounded-md p-2 transition-colors focus-visible:ring-2 focus-visible:outline-none"
              aria-label={isDesktopCollapsed ? t('sidebar.expand') : t('sidebar.collapse')}
            >
              {isDesktopCollapsed ? (
                <ChevronRightIcon
                  className="h-5 w-5"
                  style={{ color: 'var(--color-text-muted)' }}
                />
              ) : (
                <ChevronLeftIcon className="h-5 w-5" style={{ color: 'var(--color-text-muted)' }} />
              )}
            </button>
          </div>

          {/* Logout button */}
          {renderLogout(isDesktopCollapsed)}
        </div>
      </div>

      {/* Mobile sidebar */}
      <div
        data-chrome
        className={`bg-sidebar border-sidebar-border fixed inset-y-0 left-0 z-50 w-64 transform border-r transition-transform lg:hidden ${isOpen ? 'translate-x-0' : '-translate-x-full'} `}
      >
        <div className="flex h-full flex-col">
          {/* Logo and close button */}
          <div className="border-sidebar-border flex h-16 items-center justify-between border-b px-6">
            <div className="flex items-center">
              <NimbusLogo size={32} />
              <span className="text-text-primary ml-2 text-xl font-semibold">Nimbus</span>
            </div>
            <button
              onClick={() => setIsOpen(false)}
              className="text-text-secondary hover:text-text-primary rounded-md focus:outline-none"
              aria-label={t('sidebar.close')}
            >
              <XMarkIcon className="h-6 w-6" aria-hidden="true" />
            </button>
          </div>

          {/* Navigation */}
          <nav className="flex-1 space-y-1 overflow-y-auto px-4 py-4">
            {renderNavigation(false, () => setIsOpen(false))}
          </nav>

          {cloudBadge}

          {/* Logout button */}
          {renderLogout(false)}
        </div>
      </div>
    </>
  )
}
