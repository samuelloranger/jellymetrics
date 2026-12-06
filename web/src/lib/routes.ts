export type RouteId =
  | 'overview'
  | 'activity'
  | 'insights'
  | 'catalog'
  | 'quality'
  | 'settings'
  | 'setup'

export type RouteDef = {
  id: RouteId
  path: string
  label: string
  title: string
  subtitle: string
  /** Rendered inside the app shell with navigation. */
  shell: boolean
}

export const ROUTES: readonly RouteDef[] = [
  {
    id: 'overview',
    path: '/overview',
    label: 'Overview',
    title: 'Overview',
    subtitle: 'Plays, watch time, and what the server is serving lately.',
    shell: true,
  },
  {
    id: 'activity',
    path: '/activity',
    label: 'Activity',
    title: 'Activity',
    subtitle: 'Playback starts and stops, newest first.',
    shell: true,
  },
  {
    id: 'insights',
    path: '/insights',
    label: 'Insights',
    title: 'Insights',
    subtitle: 'Who watches most, and when the house is busiest.',
    shell: true,
  },
  {
    id: 'catalog',
    path: '/catalog',
    label: 'Catalog',
    title: 'Catalog',
    subtitle: 'What the library holds and how well it is described.',
    shell: true,
  },
  {
    id: 'quality',
    path: '/quality',
    label: 'Quality',
    title: 'Quality review',
    subtitle: 'A shortlist for a human to check, never an automatic verdict.',
    shell: true,
  },
  {
    id: 'settings',
    path: '/settings',
    label: 'Settings',
    title: 'Settings',
    subtitle: 'Connection, timezone, and sync. No app login.',
    shell: true,
  },
  {
    id: 'setup',
    path: '/setup',
    label: 'Setup',
    title: 'Set up JellyMetrics',
    subtitle: 'One-time setup. After this, the app opens without a login.',
    shell: false,
  },
] as const

/** Fixed four-item mobile bottom navigation, in order. */
export const PRIMARY_NAV: readonly RouteDef[] = ROUTES.filter((route) =>
  ['overview', 'activity', 'insights', 'catalog'].includes(route.id),
)

/** Desktop sidebar: primary destinations plus the read-only quality review. */
export const SIDEBAR_NAV: readonly RouteDef[] = ROUTES.filter((route) =>
  ['overview', 'activity', 'insights', 'catalog', 'quality'].includes(route.id),
)

export const SETTINGS_ROUTE = ROUTES.find((route) => route.id === 'settings') as RouteDef
const OVERVIEW_ROUTE = ROUTES[0] as RouteDef

export type RouteMatch = {
  route: RouteDef
  /** True when the path is unknown and the shell fell back to Overview. */
  fallback: boolean
}

/** Normalizes a pathname: leading slash, no trailing slash, no empty value. */
export function normalizePath(pathname: string): string {
  const withSlash = pathname.startsWith('/') ? pathname : `/${pathname}`
  const trimmed = withSlash.replace(/\/+$/, '')
  return trimmed === '' ? '/' : trimmed
}

export function matchRoute(pathname: string): RouteMatch {
  const path = normalizePath(pathname.split('?')[0] ?? '/')
  const route = ROUTES.find((candidate) => candidate.path === path)
  if (route) return { route, fallback: false }
  if (path === '/') return { route: OVERVIEW_ROUTE, fallback: false }
  return { route: OVERVIEW_ROUTE, fallback: true }
}

export function routePath(id: RouteId): string {
  return (ROUTES.find((route) => route.id === id) as RouteDef).path
}
