<script lang="ts">
  import { onMount, type Snippet } from 'svelte'
  import { fade, fly } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import Sidebar from './Sidebar.svelte'
  import BottomNav from './BottomNav.svelte'
  import UpdatePrompt from './UpdatePrompt.svelte'
  import { SETTINGS_ROUTE } from '$lib/routes'
  import { handleRouteClick, route } from '$lib/router'
  import { pageTitle } from '$lib/page-title'
  import { motionDuration } from '$lib/motion'
  import type { SetupStatus } from '$lib/types'
  import { writable } from 'svelte/store'

  let { setup = null, children }: { setup?: SetupStatus | null; children: Snippet } = $props()

  const online = writable(true)
  onMount(() => {
    online.set(navigator.onLine)
    const update = () => online.set(navigator.onLine)
    window.addEventListener('online', update)
    window.addEventListener('offline', update)
    return () => {
      window.removeEventListener('online', update)
      window.removeEventListener('offline', update)
    }
  })
</script>

<div class="min-h-dvh bg-ground text-ink">
  <a class="skip-link" href="#main">Skip to content</a>

  <div class="md:grid md:min-h-dvh md:grid-cols-[220px_minmax(0,1fr)]">
    <Sidebar {setup} />

    <div class="flex min-h-dvh flex-col pb-[calc(64px+env(safe-area-inset-bottom))] md:pb-0">
      <header class="flex items-start justify-between gap-4 px-4 pt-[calc(env(safe-area-inset-top)+1.25rem)] md:px-8 md:pt-8">
        <div class="min-w-0">
          {#key $pageTitle ?? $route.title}
            <h1 class="title-in text-[22px] font-semibold leading-tight tracking-[-0.025em] md:text-[24px]">
              {$pageTitle ?? $route.title}
            </h1>
          {/key}
          {#key $route.path}
            <p class="title-in mt-1.5 max-w-prose text-[12px] text-muted md:text-[13px]">{$route.subtitle}</p>
          {/key}
        </div>

        <a
          href={SETTINGS_ROUTE.path}
          data-route
          onclick={handleRouteClick}
          class="gear-link grid size-11 shrink-0 place-items-center rounded-full text-muted hover:bg-surface hover:text-ink md:size-9"
          aria-label="Settings"
          aria-current={$route.path === SETTINGS_ROUTE.path ? 'page' : undefined}
        >
          <Icon name="settings" class="size-[20px]" />
        </a>
      </header>

      {#if !$online}
        <div
          class="mx-4 mt-4 flex items-start gap-2 rounded-2xl bg-surface px-4 py-3 text-[13px] text-muted md:mx-8"
          role="status"
          in:fly={{ y: -8, duration: motionDuration(220) }}
          out:fade={{ duration: motionDuration(120) }}
        >
          <Icon name="offline" class="mt-0.5 size-4 shrink-0" />
          <p>
            You’re offline. The shell still opens, and any data already on screen is what was last
            fetched. Metrics and artwork need the server.
          </p>
        </div>
      {/if}

      <main id="main" tabindex="-1" class="mx-auto w-full max-w-[1200px] flex-1 px-4 pt-6 md:px-8">
        {@render children()}
      </main>

      <footer class="mx-auto w-full max-w-[1200px] px-4 pb-6 pt-8 text-[11px] text-faint md:px-8">
        <p>
          Private server analytics. The Jellyfin API key stays on the server; there is no app login.
        </p>
      </footer>
    </div>
  </div>

  <BottomNav />
  <UpdatePrompt />
</div>
