import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@testing-library/jest-dom'
import GroupOrganizer from '@/components/personal/GroupOrganizer'
import type { Group } from '@/types'

const group = (id: string, name: string, extra: Partial<Group> = {}): Group =>
  ({
    id,
    board_id: 'b-home',
    name,
    color: '#ef4444',
    position: 0,
    is_default: false,
    monitoring_enabled: true,
    tile_style: 'cards',
    created_at: '',
    updated_at: '',
    ...extra,
  }) as Group

const groups = [
  group('infra', 'Infraestructura', { is_default: true }),
  group('plat', 'Plataforma'),
  group('seg', 'Seguridad'),
  group('osint', 'OSINT', { tile_style: 'chips' }),
  group('phish', 'Phishing'),
  group('suelto', 'Personal'),
]
const parents = { plat: 'infra', osint: 'seg', phish: 'seg' }
const counts = { infra: 9, plat: 7, osint: 21, phish: 12, suelto: 3 }
const widgets = { infra: [{ key: 'widget:pve', name: 'Proxmox' }] }

function open(extra: Partial<Parameters<typeof GroupOrganizer>[0]> = {}) {
  const props = {
    onPlan: vi.fn(),
    onUpdate: vi.fn(),
    onGo: vi.fn(),
    onClose: vi.fn(),
  }
  render(
    <GroupOrganizer
      groups={groups}
      parents={parents}
      counts={counts}
      widgetSections={widgets}
      {...props}
      {...extra}
    />
  )
  return props
}
const tab = (id: string) => document.querySelector<HTMLElement>(`[data-organizer-tab="${id}"]`)!
const section = (id: string) =>
  document.querySelector<HTMLElement>(`[data-organizer-section="${id}"]`)!
const sections = () =>
  [...document.querySelectorAll('[data-organizer-section]')].map((el) =>
    el.getAttribute('data-organizer-section')
  )
// Drags one element onto another the way a browser reports it
const drag = (from: Element, onto: Element) => {
  fireEvent.dragStart(from)
  fireEvent.dragOver(onto)
  fireEvent.drop(onto)
}

describe('GroupOrganizer, as a list', () => {
  it('lists every tab with its sections, tiles and widget sections', () => {
    open()
    expect(screen.getByRole('dialog', { name: 'Organize tabs and sections' })).toBeInTheDocument()
    expect(within(tab('infra')).getByText('1 section · 16')).toBeInTheDocument()
    expect(within(tab('seg')).getByText('2 sections · 33')).toBeInTheDocument()
    expect(within(tab('suelto')).getByText('no sections · 3')).toBeInTheDocument()
    expect(sections()).toEqual(['plat', 'osint', 'phish'])
    expect(within(section('osint')).getByText('21')).toBeInTheDocument()
    expect(within(tab('infra')).getByText('Proxmox')).toBeInTheDocument()
    expect(within(tab('infra')).getByText('widget')).toBeInTheDocument()
  })

  it('filters by the name of a section or of its tab', () => {
    open()
    const filter = screen.getByRole('searchbox', { name: 'Filter tabs and sections…' })
    expect(filter).toHaveFocus()
    fireEvent.change(filter, { target: { value: 'osi' } })
    expect(sections()).toEqual(['osint'])
    expect(tab('infra')).toBeNull()
    // The name of a tab keeps all its sections
    fireEvent.change(filter, { target: { value: 'segur' } })
    expect(sections()).toEqual(['osint', 'phish'])
    fireEvent.change(filter, { target: { value: 'zzz' } })
    expect(screen.getByText('Nothing matches “zzz”.')).toBeInTheDocument()
  })

  it('folds a tab', () => {
    open()
    fireEvent.click(screen.getByRole('button', { name: 'Fold Seguridad' }))
    expect(sections()).toEqual(['plat'])
    fireEvent.click(screen.getByRole('button', { name: 'Unfold Seguridad' }))
    expect(sections()).toEqual(['plat', 'osint', 'phish'])
  })

  it('renames and restyles without leaving', () => {
    const { onUpdate } = open()
    fireEvent.click(screen.getByRole('button', { name: 'Rename OSINT' }))
    const name = screen.getByRole('textbox', { name: 'Name' })
    fireEvent.change(name, { target: { value: ' OSINT y rastreo ' } })
    fireEvent.blur(name)
    expect(onUpdate).toHaveBeenCalledWith(groups[3], { name: 'OSINT y rastreo' })

    // Escape, an empty name and the same name change nothing
    fireEvent.click(screen.getByRole('button', { name: 'Rename Phishing' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Name' }), { target: { value: 'Otro' } })
    fireEvent.keyDown(screen.getByRole('textbox', { name: 'Name' }), { key: 'Escape' })
    expect(screen.queryByRole('textbox', { name: 'Name' })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Rename Phishing' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Name' }), { target: { value: '  ' } })
    fireEvent.blur(screen.getByRole('textbox', { name: 'Name' }))
    expect(onUpdate).toHaveBeenCalledTimes(1)

    const style = screen.getByRole('combobox', { name: 'Tile style of OSINT' })
    expect(style).toHaveValue('chips')
    fireEvent.change(style, { target: { value: 'list' } })
    expect(onUpdate).toHaveBeenLastCalledWith(groups[3], { tile_style: 'list' })
  })

  it('moves a section with the tab select of its row', () => {
    const { onPlan } = open()
    const select = screen.getByRole('combobox', { name: 'Tab of OSINT' })
    expect(select).toHaveValue('seg')
    fireEvent.change(select, { target: { value: 'infra' } })
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'osint', 'seg', 'phish', 'suelto'],
      parent: { id: 'osint', parentId: 'infra' },
    })
    // A tab of its own
    fireEvent.change(select, { target: { value: '' } })
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'seg', 'phish', 'suelto', 'osint'],
      parent: { id: 'osint', parentId: '' },
    })
    // A tab goes inside another only if it has no sections and is not the default one
    expect(screen.getByRole('combobox', { name: 'Tab of Personal' })).toHaveValue('')
    expect(screen.queryByRole('combobox', { name: 'Tab of Seguridad' })).toBeNull()
    expect(screen.queryByRole('combobox', { name: 'Tab of Infraestructura' })).toBeNull()
  })

  it('moves by dragging the handle', () => {
    const { onPlan } = open()
    const handle = (name: string) => screen.getByTitle(`Move ${name}`)
    // A section onto another tab
    drag(handle('Phishing'), tab('infra').firstElementChild!)
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'phish', 'seg', 'osint', 'suelto'],
      parent: { id: 'phish', parentId: 'infra' },
    })
    // A section before another of its tab
    drag(handle('Phishing'), section('osint'))
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'seg', 'phish', 'osint', 'suelto'],
    })
    // A tab takes the place of another
    drag(handle('Personal'), tab('infra').firstElementChild!)
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['suelto', 'infra', 'plat', 'seg', 'osint', 'phish'],
    })
    // A tab is not dropped on a section, nor a section where it already is
    drag(handle('Personal'), section('osint'))
    drag(handle('Phishing'), tab('seg').firstElementChild!)
    expect(onPlan).toHaveBeenCalledTimes(3)
  })

  it('goes to a group and closes', () => {
    const { onGo, onClose } = open()
    fireEvent.click(screen.getByRole('button', { name: 'Go to OSINT' }))
    expect(onGo).toHaveBeenCalledWith(groups[3])
    fireEvent.keyDown(window, { key: 'Escape' })
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})

describe('GroupOrganizer, as a board', () => {
  it('shows a column per tab and moves sections between them', () => {
    const { onPlan } = open()
    fireEvent.click(screen.getByRole('button', { name: 'Board' }))
    expect(screen.getByRole('button', { name: 'Board' })).toHaveAttribute('aria-pressed', 'true')
    const column = within(screen.getByRole('region', { name: 'Seguridad' }))
    expect(column.getByText('OSINT')).toBeInTheDocument()
    expect(column.getByText('Chips')).toBeInTheDocument()
    expect(within(tab('infra')).getByText('Loose tiles')).toBeInTheDocument()
    expect(within(tab('infra')).getByText('Proxmox')).toBeInTheDocument()

    drag(section('osint'), tab('suelto'))
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'seg', 'phish', 'suelto', 'osint'],
      parent: { id: 'osint', parentId: 'suelto' },
    })
    drag(section('plat'), section('phish'))
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'seg', 'osint', 'plat', 'phish', 'suelto'],
      parent: { id: 'plat', parentId: 'seg' },
    })
  })

  it('offers a place to make a section a tab while one is dragged', () => {
    const { onPlan } = open()
    fireEvent.click(screen.getByRole('button', { name: 'Board' }))
    expect(screen.queryByText('Drop here: a tab of its own')).toBeNull()
    fireEvent.dragStart(section('osint'))
    const zone = screen.getByText('Drop here: a tab of its own')
    fireEvent.dragOver(zone)
    fireEvent.drop(zone)
    expect(onPlan).toHaveBeenLastCalledWith({
      order: ['infra', 'plat', 'seg', 'phish', 'suelto', 'osint'],
      parent: { id: 'osint', parentId: '' },
    })
    expect(screen.queryByText('Drop here: a tab of its own')).toBeNull()
  })
})
