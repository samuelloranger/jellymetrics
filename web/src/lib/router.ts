import { get, writable } from 'svelte/store'
import { matchRoute, type RouteDef, type RouteMatch } from './routes'
import { documentTitleFor, pageTitle, resolveDocumentTitle } from './page-title'

function readLocation(): { pathname: string; search: string } {
  if (typeof window === 'undefined') return { pathname: '/', search: '' }
  return { pathname: window.location.pathname, search: window.location.search }
}

const initialMatch = matchRoute(readLocation().pathname)

/** The route currently rendered by the shell. */
export const route = writable<RouteDef>(initialMatch.route)

/** Dynamic segment of the current route (the user id on /users/<id>), else null. */
export const routeParam = writable<string | null>(initialMatch.param ?? null)

export function currentPath(): string {
  const { pathname, search } = readLocation()
  return `${pathname}${search}`
}

export function navigate(to: string, options: { replace?: boolean } = {}): void {
  if (typeof window === 'undefined') return
  const url = new URL(to, window.location.origin)
  const target = `${url.pathname}${url.search}${url.hash}`
  const same = target === currentPath()
  if (same && !options.replace) return

  if (options.replace) window.history.replaceState({}, '', target)
  else window.history.pushState({}, '', target)

  applyMatch(matchRoute(url.pathname))
  window.scrollTo(0, 0)
}

function syncDocumentTitle(routeTitle: string): void {
  if (typeof document === 'undefined') return
  document.title = resolveDocumentTitle(routeTitle)
}

function applyMatch(match: RouteMatch): void {
  route.set(match.route)
  routeParam.set(match.param ?? null)
  // A page title belongs to the page that set it; navigation starts fresh.
  pageTitle.set(null)
  syncDocumentTitle(match.route.title)
}

export function applyLocation(): void {
  const { pathname } = readLocation()
  applyMatch(matchRoute(pathname))
}

/** Starts history navigation; returns the teardown for Svelte's onMount. */
export function initRouter(): () => void {
  if (typeof window === 'undefined') return () => {}
  applyLocation()
  const onPopState = () => applyLocation()
  window.addEventListener('popstate', onPopState)
  // Detail pages set their own heading after loading; keep the document title
  // in step when they set or clear it.
  const unsubscribeTitle = pageTitle.subscribe((title) => {
    if (typeof document === 'undefined') return
    document.title = title ? documentTitleFor(title) : resolveDocumentTitle(get(route).title)
  })
  return () => {
    window.removeEventListener('popstate', onPopState)
    unsubscribeTitle()
  }
}

/**
 * Click handler for `<a data-route href="...">`. Plain left-clicks stay inside
 * the SPA; modifier-clicks and off-origin links keep the browser's behaviour.
 */
export function handleRouteClick(event: MouseEvent): void {
  if (event.defaultPrevented || event.button !== 0) return
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  const anchor = event.currentTarget
  if (!(anchor instanceof HTMLAnchorElement)) return
  if (anchor.target && anchor.target !== '_self') return

  const url = new URL(anchor.href, window.location.origin)
  if (url.origin !== window.location.origin) return
  event.preventDefault()
  const next = `${url.pathname}${url.search}`
  if (next === currentPath()) return
  navigate(next)
}

/** Navigates after a setup or fallback flow, replacing the history entry. */
export function replaceRoute(to: string): void {
  navigate(to, { replace: true })
}
