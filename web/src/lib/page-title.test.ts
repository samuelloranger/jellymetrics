import { afterEach, describe, expect, it } from 'vitest'
import { documentTitleFor, pageTitle, resolveDocumentTitle } from './page-title'

afterEach(() => {
  pageTitle.set(null)
})

describe('page title', () => {
  it('prefers the page-owned title and falls back to the route title', () => {
    expect(resolveDocumentTitle('Insights')).toBe('Insights · JellyMetrics')

    pageTitle.set('Alice')
    expect(resolveDocumentTitle('User')).toBe('Alice · JellyMetrics')

    pageTitle.set(null)
    expect(resolveDocumentTitle('User')).toBe('User · JellyMetrics')
  })

  it('keeps the overview as the bare product name', () => {
    expect(documentTitleFor('Overview')).toBe('JellyMetrics')
    expect(documentTitleFor('User')).toBe('User · JellyMetrics')
  })
})
