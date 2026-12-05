'use client'

import { useTranslations } from 'next-intl'
import type { ActionWidgetConfig } from '@/types'
import type { WidgetRendererProps } from '@/components/widgets/registry'
import IntegrationActionButton from '@/components/personal/IntegrationActionButton'
import { useBoardReadOnly } from '@/lib/dashboard-store'

// Personal fork (docs/PERSONAL.md): a button that runs an action of the
// widget's integration. The server only runs it for the integration's
// owner, and always after a confirmation here; on a board someone else
// shares, or in a kiosk view, the button is there but off.
export default function ActionWidget({ widget, config }: WidgetRendererProps<ActionWidgetConfig>) {
  const t = useTranslations('widgets.action')
  const readOnly = useBoardReadOnly()
  if (!widget.integration_id || !config.action) {
    return <p className="text-text-muted text-sm">{t('notConfigured')}</p>
  }
  const label = config.label || config.action
  return (
    <div className="flex h-full flex-col items-stretch justify-center">
      <IntegrationActionButton
        integrationId={widget.integration_id}
        action={config.action}
        label={label}
        confirm={t('confirm', { label })}
        disabled={readOnly}
        className="bg-primary hover:bg-primary-hover w-full rounded-md px-3 py-2 text-sm font-medium text-white transition-colors disabled:opacity-50"
      />
    </div>
  )
}
