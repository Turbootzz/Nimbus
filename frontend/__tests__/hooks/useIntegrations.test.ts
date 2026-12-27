import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { useIntegrations } from '@/hooks/useIntegrations'
import { announceDashboardChange } from '@/lib/user-events'
import type { Integration } from '@/types'

vi.mock('@/lib/api', () => ({
  api: { getIntegrations: vi.fn(), getIntegrationKinds: vi.fn() },
}))

const plex = { id: 'i1', name: 'Plex' } as Integration
const failed = { error: { message: 'Server error' } }

describe('useIntegrations', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getIntegrations).mockResolvedValue({ data: [plex] })
    vi.mocked(api.getIntegrationKinds).mockResolvedValue({ data: [] })
  })

  it('has the remembered ones while it loads, and drops them when that fails', async () => {
    const first = renderHook(() => useIntegrations())
    await waitFor(() => expect(first.result.current.integrations).toEqual([plex]))
    first.unmount()

    vi.mocked(api.getIntegrations).mockResolvedValue(failed)
    const { result } = renderHook(() => useIntegrations())
    expect(result.current).toMatchObject({ integrations: [plex], isLoading: true })
    await waitFor(() => expect(result.current.isLoading).toBe(false))
    expect(result.current).toMatchObject({ integrations: [], error: 'Server error' })
  })

  it('keeps what this page loaded itself when a later load fails', async () => {
    const { result } = renderHook(() => useIntegrations())
    await waitFor(() => expect(result.current.isLoading).toBe(false))
    vi.mocked(api.getIntegrations).mockResolvedValue(failed)
    announceDashboardChange()
    await waitFor(() => expect(result.current.error).toBe('Server error'))
    expect(result.current.integrations).toEqual([plex])
  })
})
