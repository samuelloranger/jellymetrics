<script lang="ts">
  import Icon from './Icon.svelte'
  import { PRIMARY_NAV } from '$lib/routes'
  import { handleRouteClick, route } from '$lib/router'
  import { navIcon } from '$lib/nav'
</script>

<nav
  aria-label="Primary"
  class="fixed inset-x-0 bottom-0 z-40 bg-surface px-2 pb-[calc(8px+env(safe-area-inset-bottom))] pt-2 md:hidden"
>
  <ul class="grid grid-cols-4">
    {#each PRIMARY_NAV as item (item.id)}
      <li>
        <a
          href={item.path}
          data-route
          onclick={handleRouteClick}
          class="nav-link bottom-link flex min-h-12 flex-col items-center justify-center gap-1 rounded-xl px-1 py-2 text-[11px] leading-none"
          aria-current={$route.path === item.path ? 'page' : undefined}
        >
          <Icon name={navIcon(item.id)} class="nav-icon size-5" />
          <span>{item.label}</span>
        </a>
      </li>
    {/each}
  </ul>
</nav>
