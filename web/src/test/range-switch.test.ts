import { cleanup, fireEvent, render, screen } from '@testing-library/svelte'
import { afterEach, describe, expect, it, vi } from 'vitest'
import RangeSwitch from '$components/RangeSwitch.svelte'
import { presetSelection } from '$lib/range'

afterEach(() => {
  cleanup()
})

describe('range switch', () => {
  it('keeps the tabs in an internal horizontal scroller and reports preset picks', async () => {
    const onchange = vi.fn()
    render(RangeSwitch, { value: presetSelection('7d'), onchange })

    const group = screen.getByRole('group', { name: 'Time period' })
    const track = group.querySelector('div')
    expect(track?.className).toContain('overflow-x-auto')

    await fireEvent.click(screen.getByRole('button', { name: '30 days' }))
    expect(onchange).toHaveBeenCalledWith({ kind: 'preset', range: '30d' })
    expect(
      screen.getByRole('button', { name: '7 days' }).getAttribute('aria-pressed'),
    ).toBe('true')
  })

  it('opens the custom date form and applies the drafted range', async () => {
    const onchange = vi.fn()
    render(RangeSwitch, { value: presetSelection('7d'), onchange })

    await fireEvent.click(screen.getByRole('button', { name: 'Custom' }))
    expect(screen.getByLabelText('From')).toBeTruthy()
    expect(screen.getByLabelText('To')).toBeTruthy()

    await fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(onchange).toHaveBeenCalledTimes(1)
    const selection = onchange.mock.calls[0]?.[0]
    expect(selection.kind).toBe('custom')
    expect(selection.from).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(selection.to).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(selection.from <= selection.to).toBe(true)
  })
})
