import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import CombinedMetricsChart from '@/components/graphs/CombinedMetricsChart'

vi.mock('@/components/graphs/UptimeChart', () => ({ default: () => null }))

const metrics = (checks: number) => ({
  total_checks: checks,
  online_count: checks,
  offline_count: 0,
  uptime_percentage: 100,
  avg_response_time: 1,
  min_response_time: 1,
  max_response_time: 1,
  data_points: [],
})
const answers: { url: string; answer: (checks: number) => void }[] = []
const chart = (ids: string[]) => <CombinedMetricsChart serviceIds={ids} serviceNames={{}} />
const LOADING = 'Loading combined metrics...'

describe('CombinedMetricsChart', () => {
  beforeEach(() => {
    answers.length = 0
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (url: string) =>
          new Promise((resolve) =>
            answers.push({
              url,
              answer: (checks) => resolve({ ok: true, json: async () => metrics(checks) }),
            })
          )
      )
    )
  })

  it('loads once for the same services, and drops the answer for an older list', async () => {
    const { rerender } = render(chart(['a']))
    rerender(chart(['a']))
    expect(answers).toHaveLength(1)

    rerender(chart(['a', 'b']))
    expect(answers).toHaveLength(3)
    await act(async () => answers.slice(1).forEach(({ answer }) => answer(7)))
    expect(await screen.findByText('14')).toBeInTheDocument()
    await act(async () => answers[0].answer(5))
    expect(screen.getByText('14')).toBeInTheDocument()

    // A service that is gone does not count while the rest loads again
    rerender(chart(['a']))
    expect(screen.queryByText('14')).not.toBeInTheDocument()
    expect(screen.queryByText(LOADING)).not.toBeInTheDocument()
    // One that is new does: no total without it
    rerender(chart(['a', 'c']))
    expect(screen.getByText(LOADING)).toBeInTheDocument()
  })

  it('shows what it had when it opens again, but not under another range', async () => {
    const first = render(chart(['a']))
    await act(async () => answers[0].answer(7))
    first.unmount()

    const second = render(chart(['a']))
    expect(screen.queryByText(LOADING)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Last 7 Days' }))
    expect(screen.getByText(LOADING)).toBeInTheDocument()
    second.unmount()

    render(chart(['a']))
    expect(screen.getByText(LOADING)).toBeInTheDocument()
    await waitFor(() => expect(answers.at(-1)!.url).toContain('range=7d'))
  })
})
