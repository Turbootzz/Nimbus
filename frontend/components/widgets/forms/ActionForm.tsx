'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import type { ActionWidgetConfig, IntegrationKindMeta } from '@/types'
import type { WidgetFormProps } from '@/components/widgets/registry'
import { api } from '@/lib/api'
import { inputClass, labelClass } from '@/components/widgets/forms/fieldStyles'

export default function ActionForm({
  config,
  onChange,
  disabled,
}: WidgetFormProps<ActionWidgetConfig>) {
  const t = useTranslations('widgets.action.form')
  const [kinds, setKinds] = useState<IntegrationKindMeta[]>([])

  useEffect(() => {
    let cancelled = false
    api.getIntegrationKinds().then((response) => {
      if (!cancelled) setKinds((response.data ?? []).filter((kind) => kind.actions?.length))
    })
    return () => {
      cancelled = true
    }
  }, [])

  return (
    <div className="space-y-4">
      <div>
        <label htmlFor="action-key" className={labelClass}>
          {t('action')}
        </label>
        <select
          id="action-key"
          value={config.action}
          onChange={(e) => onChange({ ...config, action: e.target.value })}
          disabled={disabled}
          className={inputClass}
        >
          <option value="">{t('pick')}</option>
          {kinds.map((kind) => (
            <optgroup key={kind.kind} label={kind.name}>
              {(kind.actions ?? []).map((action) => (
                <option key={`${kind.kind}:${action.key}`} value={action.key}>
                  {action.label}
                </option>
              ))}
            </optgroup>
          ))}
        </select>
        <p className="text-text-muted mt-1 text-xs">{t('actionHint')}</p>
      </div>
      <div>
        <label htmlFor="action-label" className={labelClass}>
          {t('label')}
        </label>
        <input
          id="action-label"
          value={config.label}
          onChange={(e) => onChange({ ...config, label: e.target.value })}
          maxLength={40}
          disabled={disabled}
          className={inputClass}
        />
      </div>
    </div>
  )
}
