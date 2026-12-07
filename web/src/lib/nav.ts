import type { IconName } from '../components/Icon.svelte'
import type { RouteId } from './routes'

const NAV_ICONS: Record<RouteId, IconName> = {
  overview: 'overview',
  activity: 'activity',
  insights: 'insights',
  catalog: 'catalog',
  quality: 'quality',
  settings: 'settings',
  user: 'user',
  setup: 'lock',
}

export function navIcon(id: RouteId): IconName {
  return NAV_ICONS[id]
}
