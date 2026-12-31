<script lang="ts">
  import Mark from './Mark.svelte'
  import Icon from './Icon.svelte'
  import { SIDEBAR_NAV } from '$lib/routes'
  import { handleRouteClick, route } from '$lib/router'
  import { navIcon } from '$lib/nav'
  import { formatDateTime } from '$lib/format'
  import type { SetupStatus } from '$lib/types'

  let { setup }: { setup: SetupStatus | null } = $props()
</script>

<aside class="hidden border-r border-rule bg-ground md:flex md:min-h-dvh md:flex-col">
  <div class="sticky top-0 flex h-dvh flex-col px-[18px] py-[26px]">
    <a
      href="/overview"
      data-route
      onclick={handleRouteClick}
      class="group mb-[34px] flex min-h-11 items-center gap-[11px] rounded-xl px-2.5 text-ink"
      aria-label="JellyMetrics overview"
    >
      <Mark class="size-[30px] text-accent transition-transform duration-300 group-hover:-rotate-6" />
      <span>
        <span class="block text-[14px] font-semibold leading-tight tracking-[-0.02em]">JellyMetrics</span>
        <span class="block text-[12px] text-faint">Private analytics</span>
      </span>
    </a>

    <nav aria-label="Sections" class="flex-1">
      <ul class="grid gap-1.5">
        {#each SIDEBAR_NAV as item (item.id)}
          <li>
            <a
              href={item.path}
              data-route
              onclick={handleRouteClick}
              class="nav-link relative flex min-h-10 items-center gap-3 rounded-[10px] px-3 text-[14px]"
              aria-current={$route.path === item.path ? 'page' : undefined}
            >
              <span class="nav-marker absolute left-0 top-1/2 h-4 w-[3px] rounded-full bg-ink" aria-hidden="true"></span>
              <Icon name={navIcon(item.id)} class="size-[18px]" />
              <span>{item.label}</span>
            </a>
          </li>
        {/each}
      </ul>
    </nav>

    <div class="mt-6 border-t border-rule pt-4 text-[12px] leading-relaxed text-faint">
      <p class="flex items-center gap-2">
        <span class="inline-block size-[7px] animate-pulse rounded-full bg-positive" aria-hidden="true"></span>
        {#if setup?.server_version}
          Jellyfin {setup.server_version}
        {:else}
          Local server
        {/if}
      </p>
      {#if setup?.tracking_started_at}
        <p class="mt-1">Tracking since {formatDateTime(setup.tracking_started_at)}</p>
      {:else}
        <p class="mt-1">No app login. LAN or VPN only.</p>
      {/if}
    </div>
  </div>
</aside>
