'use client'

import { useTranslations } from 'next-intl'
import { PlusIcon, TrashIcon } from '@heroicons/react/24/outline'
import type { FredWidgetConfig } from '@/types'
import type { WidgetFormProps } from '@/components/widgets/registry'
import {
  addRowClass,
  inputClass,
  labelClass,
  removeRowClass,
} from '@/components/widgets/forms/fieldStyles'

const MAX_SERIES = 4

export default function FredForm({
  config,
  onChange,
  disabled,
}: WidgetFormProps<FredWidgetConfig>) {
  const t = useTranslations('widgets.fred.form')
  const series = config.series
  const setSeries = (next: FredWidgetConfig['series']) => onChange({ ...config, series: next })

  return (
    <div className="space-y-4">
      <fieldset>
        <legend className={labelClass}>{t('series')}</legend>
        <div className="space-y-2">
          {series.map((item, index) => (
            <div key={index} className="flex items-center gap-2">
              <input
                value={item.id}
                onChange={(e) =>
                  setSeries(series.map((s, i) => (i === index ? { ...s, id: e.target.value } : s)))
                }
                placeholder="DGS10"
                aria-label={t('seriesId', { number: index + 1 })}
                disabled={disabled}
                className={inputClass}
              />
              <input
                value={item.label}
                onChange={(e) =>
                  setSeries(
                    series.map((s, i) => (i === index ? { ...s, label: e.target.value } : s))
                  )
                }
                placeholder={t('labelPlaceholder')}
                aria-label={t('seriesLabel', { number: index + 1 })}
                disabled={disabled}
                className={inputClass}
              />
              <button
                type="button"
                onClick={() => setSeries(series.filter((_, i) => i !== index))}
                disabled={disabled || series.length === 1}
                className={removeRowClass}
                aria-label={t('remove', { number: index + 1 })}
              >
                <TrashIcon className="h-4 w-4" />
              </button>
            </div>
          ))}
        </div>
        {series.length < MAX_SERIES && (
          <button
            type="button"
            onClick={() => setSeries([...series, { id: '', label: '' }])}
            disabled={disabled}
            className={addRowClass}
          >
            <PlusIcon className="mr-1 h-4 w-4" />
            {t('add')}
          </button>
        )}
        <p className="text-text-muted mt-1 text-xs">{t('seriesHint')}</p>
      </fieldset>

      <div>
        <label htmlFor="fred-points" className={labelClass}>
          {t('points')}
        </label>
        <select
          id="fred-points"
          value={config.points}
          onChange={(e) => onChange({ ...config, points: Number(e.target.value) })}
          disabled={disabled}
          className={inputClass}
        >
          {[30, 90, 250].map((points) => (
            <option key={points} value={points}>
              {t('pointsOption', { count: points })}
            </option>
          ))}
        </select>
      </div>
    </div>
  )
}
