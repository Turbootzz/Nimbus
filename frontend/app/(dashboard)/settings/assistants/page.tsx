'use client'

import { useTranslations } from 'next-intl'
import ConnectInstructions from '@/components/assistants/ConnectInstructions'
import ConnectedApps from '@/components/assistants/ConnectedApps'
import RecentChanges from '@/components/assistants/RecentChanges'

export default function AssistantsPage() {
  const t = useTranslations('assistants.page')

  return (
    <div className="max-w-4xl p-4 sm:p-6">
      <div className="wallpaper-panel mb-8">
        <h1 className="text-text-primary mb-2 text-2xl font-bold sm:text-3xl">{t('title')}</h1>
        <p className="text-text-secondary text-sm sm:text-base">{t('description')}</p>
      </div>
      <ConnectInstructions />
      <ConnectedApps />
      <RecentChanges />
    </div>
  )
}
