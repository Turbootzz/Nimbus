'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { useRemembered } from '@/lib/page-memory'
import { onDashboardChange } from '@/lib/user-events'
import type { Integration, IntegrationKindMeta } from '@/types'

/**
 * The user's integrations and the kinds the server supports. While they load,
 * these are the ones a page had before; isLoading is still true then, so what
 * edits them can wait for the current ones. When that load fails, they go: an
 * edit would save old settings over newer ones.
 */
export function useIntegrations() {
  const [integrations, setIntegrations] = useRemembered<Integration[]>('integrations', [])
  const [kinds, setKinds] = useRemembered<IntegrationKindMeta[]>('integration-kinds', [])
  const [isLoading, setIsLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  // An answer that a newer load overtook is dropped
  const loads = useRef(0)
  const confirmed = useRef(false)
  const reload = useCallback(async () => {
    const current = ++loads.current
    try {
      const [integrationsResponse, kindsResponse] = await Promise.all([
        api.getIntegrations(),
        api.getIntegrationKinds(),
      ])
      if (current !== loads.current) return
      const failed = integrationsResponse.error || kindsResponse.error
      setError(failed ? failed.message : null)
      if (integrationsResponse.data) {
        confirmed.current = true
        setIntegrations(integrationsResponse.data)
      } else if (!confirmed.current) {
        setIntegrations([])
      }
      if (kindsResponse.data) setKinds(kindsResponse.data)
    } catch (err) {
      if (current !== loads.current) return
      setError(err instanceof Error ? err.message : 'Failed to load integrations')
    } finally {
      if (current === loads.current) setIsLoading(false)
    }
  }, [setIntegrations, setKinds])

  useEffect(() => {
    reload()
    return onDashboardChange(reload)
  }, [reload])

  return { integrations, setIntegrations, kinds, isLoading, error, reload }
}

// Name of a kind, falling back to its id for kinds this server doesn't know
export function kindName(kinds: IntegrationKindMeta[], kind: string): string {
  return kinds.find((k) => k.kind === kind)?.name ?? kind
}
