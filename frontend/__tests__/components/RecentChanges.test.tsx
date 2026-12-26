import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import RecentChanges from '@/components/assistants/RecentChanges'
import { api } from '@/lib/api'
import { announceDashboardChange, onDashboardChange } from '@/lib/user-events'
import type { AssistantChange } from '@/types'

vi.mock('@/lib/api', () => ({
  api: { getAssistantChanges: vi.fn(), revertAssistantChange: vi.fn() },
}))

const change: AssistantChange = {
  id: 'c1',
  client: 'Claude',
  note: 'Adds Plex and a darker theme',
  items: [
    { kind: 'service', id: 's1', name: 'Plex', action: 'created' },
    { kind: 'preferences', id: 'p1', name: '', action: 'changed', fields: ['theme', 'wallpaper'] },
  ],
  created_at: new Date().toISOString(),
  undone_at: null,
  expires_at: '2099-01-01T00:00:00Z',
}

const conflict = (blocking: boolean) => ({
  error: {
    message: 'Newer edits are in the way',
    code: 'conflicts',
    details: [
      {
        kind: blocking ? 'board' : 'service',
        name: 'Media',
        reason: blocking ? 'board_not_empty' : 'changed',
        blocking,
      },
    ],
  },
})

describe('RecentChanges', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.getAssistantChanges).mockResolvedValue({ data: [change] })
  })

  it('says what changed, undoes it and tells the rest of the page', async () => {
    const undone = { ...change, undone_at: new Date().toISOString() }
    vi.mocked(api.revertAssistantChange).mockResolvedValue({ data: undone })
    const announced = vi.fn()
    const stop = onDashboardChange(announced)
    render(<RecentChanges />)

    expect(await screen.findByText('Adds Plex and a darker theme')).toBeInTheDocument()
    expect(screen.getByText(/Service “Plex”/)).toBeInTheDocument()
    expect(screen.getByText(/Your settings: theme, wallpaper/)).toBeInTheDocument()
    expect(screen.queryByText(/uptime history/)).not.toBeInTheDocument()

    vi.mocked(api.getAssistantChanges).mockResolvedValue({ data: [undone] })
    await userEvent.click(screen.getByRole('button', { name: /^Undo/ }))
    expect(api.revertAssistantChange).toHaveBeenCalledWith('c1', 'undo', false)
    expect(announced).toHaveBeenCalledOnce()
    stop()
    expect(await screen.findByText('Undone: Adds Plex and a darker theme')).toBeInTheDocument()

    await userEvent.click(await screen.findByRole('button', { name: /^Redo/ }))
    expect(api.revertAssistantChange).toHaveBeenLastCalledWith('c1', 'redo', false)
  })

  it('can redo at once, also when an older list comes in late or not at all', async () => {
    const undone = { ...change, undone_at: new Date().toISOString() }
    vi.mocked(api.revertAssistantChange).mockResolvedValue({ data: undone })
    render(<RecentChanges />)
    const undo = await screen.findByRole('button', { name: /^Undo/ })

    let late!: (response: { data: AssistantChange[] }) => void
    vi.mocked(api.getAssistantChanges)
      .mockReturnValueOnce(new Promise((resolve) => (late = resolve)))
      .mockResolvedValue({ error: { message: 'offline' } })
    act(() => announceDashboardChange()) // another change, whose list is slow
    await userEvent.click(undo)
    expect(await screen.findByRole('button', { name: /^Redo/ })).toBeEnabled()
    await act(async () => late({ data: [change] }))
    expect(screen.getByRole('button', { name: /^Redo/ })).toBeInTheDocument()
  })

  it('asks before overwriting newer edits', async () => {
    vi.mocked(api.revertAssistantChange).mockResolvedValueOnce(conflict(false))
    vi.mocked(api.revertAssistantChange).mockResolvedValueOnce({ data: change })
    render(<RecentChanges />)

    await userEvent.click(await screen.findByRole('button', { name: /^Undo/ }))
    expect(screen.getByRole('alertdialog')).toHaveTextContent('Service “Media” was edited again')
    expect(api.revertAssistantChange).toHaveBeenCalledTimes(1)

    await userEvent.click(screen.getByRole('button', { name: 'Overwrite' }))
    expect(api.revertAssistantChange).toHaveBeenLastCalledWith('c1', 'undo', true)
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  })

  it('does not offer to overwrite what can not be forced', async () => {
    vi.mocked(api.revertAssistantChange).mockResolvedValue(conflict(true))
    render(<RecentChanges />)

    await userEvent.click(await screen.findByRole('button', { name: /^Undo/ }))
    expect(await screen.findByText(/Move or delete those first/)).toBeInTheDocument()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('shows that there is nothing yet, and a failed load', async () => {
    vi.mocked(api.getAssistantChanges).mockResolvedValue({ data: [] })
    const { unmount } = render(<RecentChanges />)
    expect(await screen.findByText(/Nothing yet/)).toBeInTheDocument()
    unmount()

    vi.mocked(api.getAssistantChanges).mockResolvedValue({ error: { message: 'Server down' } })
    render(<RecentChanges />)
    expect(await screen.findByText('Server down')).toBeInTheDocument()
    expect(screen.queryByText(/Nothing yet/)).not.toBeInTheDocument()
  })
})
