import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import GroupForm from '@/components/GroupForm'

describe('GroupForm: tile styles', () => {
  it('offers upstream styles and those of the fork, and saves the one chosen', async () => {
    const onSubmit = vi.fn().mockResolvedValue(undefined)
    render(<GroupForm onSubmit={onSubmit} onClose={vi.fn()} />)

    const styles = screen
      .getAllByRole('radio', { hidden: true })
      .filter((radio) => radio.getAttribute('name') === 'tile_style')
    expect(styles.map((radio) => radio.getAttribute('value'))).toEqual([
      'cards',
      'chips',
      'compact',
      'list',
      'detail',
      'banner',
      'featured',
      'actions',
      'icons',
      'dock',
      'pill',
      'status',
      'monitor',
      'table',
    ])
    // Every style has its own name and description
    expect(screen.getByText('Status wall')).toBeInTheDocument()
    expect(screen.getByText('Half-height tiles with icon, name and one line')).toBeInTheDocument()

    fireEvent.change(screen.getByRole('textbox', { name: /name/i }), {
      target: { value: 'Phishing' },
    })
    fireEvent.click(screen.getByText('Compact'))
    fireEvent.click(screen.getByRole('button', { name: /create|save|add/i }))
    await waitFor(() => expect(onSubmit).toHaveBeenCalled())
    expect(onSubmit.mock.calls[0][0]).toMatchObject({ name: 'Phishing', tile_style: 'compact' })
  })
})
