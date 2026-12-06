import { cleanup, render, screen, within } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import ShellHarness from '../test/ShellHarness.svelte'

afterEach(() => {
  cleanup()
})

describe('app shell', () => {
  it('renders four mobile destinations and a settings gear link', () => {
    render(ShellHarness)

    const mobileNav = screen.getByRole('navigation', { name: 'Primary' })
    const links = within(mobileNav).getAllByRole('link')
    expect(links.map((link) => link.textContent?.trim())).toEqual([
      'Overview',
      'Activity',
      'Insights',
      'Catalog',
    ])
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      '/overview',
      '/activity',
      '/insights',
      '/catalog',
    ])

    const gear = screen.getByRole('link', { name: 'Settings' })
    expect(gear.getAttribute('href')).toBe('/settings')
  })

  it('keeps the quality review in the desktop sidebar', () => {
    render(ShellHarness)

    const sidebar = screen.getByRole('navigation', { name: 'Sections' })
    const labels = within(sidebar)
      .getAllByRole('link')
      .map((link) => link.textContent?.trim())
    expect(labels).toContain('Quality')
    expect(labels).not.toContain('Settings')
  })

  it('provides a skip link to the main landmark', () => {
    render(ShellHarness)

    const skip = screen.getByRole('link', { name: 'Skip to content' })
    expect(skip.getAttribute('href')).toBe('#main')
    expect(screen.getByRole('main').id).toBe('main')
  })

  it('shows connection context when setup status is known', () => {
    render(ShellHarness, {
      setup: {
        setup_required: false,
        setup_complete: true,
        server_version: '12.4.0',
        tracking_started_at: '2026-12-01T15:30:00Z',
      },
    })

    expect(screen.getByText('Jellyfin 12.4.0').textContent).toContain('12.4.0')
  })
})
