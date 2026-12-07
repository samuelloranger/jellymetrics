import { get, writable } from 'svelte/store'

/**
 * The page-owned part of the shell heading (a user's name on /users/<id>).
 * Null means the route's static title is used; the document title follows it.
 */
export const pageTitle = writable<string | null>(null)

export function documentTitleFor(title: string): string {
  return title === 'Overview' ? 'JellyMetrics' : `${title} · JellyMetrics`
}

/** Document title for a route, preferring the page's own title when set. */
export function resolveDocumentTitle(routeTitle: string): string {
  return documentTitleFor(get(pageTitle) ?? routeTitle)
}
