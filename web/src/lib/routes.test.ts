import { describe, expect, it } from 'vitest'
import {
  PRIMARY_NAV,
  ROUTES,
  SETTINGS_ROUTE,
  SIDEBAR_NAV,
  matchRoute,
  normalizePath,
  routePath,
} from './routes'

describe('route table', () => {
  it('exposes every Wave 1 destination from the contract', () => {
    expect(ROUTES.map((route) => route.path)).toEqual([
      '/overview',
      '/activity',
      '/insights',
      '/catalog',
      '/quality',
      '/settings',
      '/users/:user_id',
      '/setup',
    ])
  })

  it('keeps the mobile bottom navigation to four items in order', () => {
    expect(PRIMARY_NAV.map((route) => route.id)).toEqual([
      'overview',
      'activity',
      'insights',
      'catalog',
    ])
    expect(PRIMARY_NAV).toHaveLength(4)
  })

  it('puts the quality review in the desktop sidebar and settings in the header only', () => {
    expect(SIDEBAR_NAV.map((route) => route.id)).toEqual([
      'overview',
      'activity',
      'insights',
      'catalog',
      'quality',
    ])
    expect(SIDEBAR_NAV.some((route) => route.id === 'settings')).toBe(false)
    expect(SETTINGS_ROUTE.path).toBe('/settings')
  })

  it('marks setup as the only route outside the app shell', () => {
    const outsideShell = ROUTES.filter((route) => !route.shell).map((route) => route.id)
    expect(outsideShell).toEqual(['setup'])
  })

  it('resolves each route id to its path', () => {
    expect(routePath('quality')).toBe('/quality')
    expect(routePath('settings')).toBe('/settings')
    expect(routePath('setup')).toBe('/setup')
    expect(routePath('user')).toBe('/users/:user_id')
  })
})

describe('route matching', () => {
  it('normalizes trailing slashes and empty paths', () => {
    expect(normalizePath('/activity/')).toBe('/activity')
    expect(normalizePath('activity')).toBe('/activity')
    expect(normalizePath('/')).toBe('/')
    expect(normalizePath('')).toBe('/')
  })

  it('matches known routes with and without a query string', () => {
    expect(matchRoute('/overview')).toMatchObject({ fallback: false })
    expect(matchRoute('/insights?range=30d').route.id).toBe('insights')
    expect(matchRoute('/catalog/').route.id).toBe('catalog')
  })

  it('sends the root path to the overview without a fallback', () => {
    expect(matchRoute('/')).toMatchObject({ fallback: false })
    expect(matchRoute('/').route.id).toBe('overview')
  })

  it('falls back to the overview for unknown paths so a hard refresh never 404s', () => {
    const match = matchRoute('/nope')
    expect(match.fallback).toBe(true)
    expect(match.route.id).toBe('overview')
  })

  it('never mistakes the setup route for a fallback', () => {
    expect(matchRoute('/setup').fallback).toBe(false)
    expect(matchRoute('/setup').route.id).toBe('setup')
  })

  it('matches the user detail route and exposes the encoded id as a param', () => {
    const match = matchRoute('/users/abc123?range=30d')
    expect(match.fallback).toBe(false)
    expect(match.route.id).toBe('user')
    expect(match.param).toBe('abc123')

    expect(matchRoute('/users/abc123/').param).toBe('abc123')
    expect(matchRoute('/users/a%20b').param).toBe('a b')
  })

  it('falls back to the overview for user paths without exactly one id segment', () => {
    expect(matchRoute('/users').fallback).toBe(true)
    expect(matchRoute('/users/').fallback).toBe(true)
    expect(matchRoute('/users/abc/extra').fallback).toBe(true)
    expect(matchRoute('/users/%').fallback).toBe(true)
  })
})
