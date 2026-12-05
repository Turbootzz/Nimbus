'use client'

import { useEffect, useState } from 'react'
import { useTranslations } from 'next-intl'
import type { Group } from '@/types'
import { api } from '@/lib/api'
import { loadPersonalData, personalApi, usePersonalData } from '@/lib/personal'
import { inputClass, labelClass } from '@/components/widgets/forms/fieldStyles'

// Personal fork (docs/PERSONAL.md): puts a group under another group of its
// board, one level deep. Saves on change, apart from the rest of the group form.
export default function GroupParentField({ group }: { group: Group }) {
  const t = useTranslations('personal.groups')
  const { groupParents } = usePersonalData()
  const [groups, setGroups] = useState<Group[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    api.getGroups(group.board_id).then((response) => {
      if (!cancelled) setGroups(response.data ?? [])
    })
    loadPersonalData()
    return () => {
      cancelled = true
    }
  }, [group.board_id])

  // Only top-level groups can be a parent, and a group with groups inside it can't move
  const hasChildren = Object.values(groupParents).includes(group.id)
  const candidates = groups.filter((g) => g.id !== group.id && !groupParents[g.id])
  const current = groupParents[group.id] ?? ''

  const change = async (parentId: string) => {
    setSaving(true)
    setError(null)
    const response = await personalApi.setGroupParent(group.id, parentId)
    if (response.error) setError(response.error.message)
    await loadPersonalData(true)
    setSaving(false)
  }

  return (
    <div className="mb-4">
      <label htmlFor="group-parent" className={labelClass}>
        {t('parent')}
      </label>
      <select
        id="group-parent"
        value={current}
        disabled={saving || hasChildren}
        onChange={(e) => change(e.target.value)}
        className={inputClass}
      >
        <option value="">{t('noParent')}</option>
        {candidates.map((candidate) => (
          <option key={candidate.id} value={candidate.id}>
            {candidate.name}
          </option>
        ))}
      </select>
      <p className="text-text-muted mt-1 text-xs">
        {hasChildren ? t('parentHasChildren') : t('parentHint')}
      </p>
      {error && <p className="text-error mt-1 text-xs">{error}</p>}
    </div>
  )
}
