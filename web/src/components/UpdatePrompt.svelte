<script lang="ts">
  import { onMount } from 'svelte'
  import { fade, fly } from 'svelte/transition'
  import Icon from './Icon.svelte'
  import { motionDuration } from '$lib/motion'
  import {
    applyUpdate,
    dismissOfflineReady,
    dismissUpdate,
    updateState,
  } from '$lib/register-sw'

  onMount(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const unsubscribe = updateState.subscribe((state) => {
      if (state.offlineReady && !state.needRefresh) {
        timer = setTimeout(dismissOfflineReady, 7000)
      }
    })
    return () => {
      unsubscribe()
      if (timer) clearTimeout(timer)
    }
  })
</script>

{#if $updateState.needRefresh}
  <div
    class="fixed inset-x-3 bottom-[calc(64px+env(safe-area-inset-bottom))] z-50 mx-auto max-w-md md:inset-x-auto md:right-6 md:bottom-6"
    role="status"
    aria-live="polite"
    in:fly={{ y: 18, duration: motionDuration(260) }}
    out:fade={{ duration: motionDuration(140) }}
  >
    <div class="panel flex items-start gap-3">
      <div class="min-w-0 flex-1">
        <p class="text-[14px] font-semibold text-ink">A new version is ready</p>
        <p class="mt-1 text-[12px] text-muted">
          Reload to pick up the latest build. Cached data is replaced, not merged.
        </p>
      </div>
      <div class="flex shrink-0 flex-col gap-2">
        <button
          type="button"
          class="press min-h-11 rounded-full bg-base-content px-4 text-[13px] font-semibold text-base-100"
          onclick={applyUpdate}
        >
          Reload
        </button>
        <button
          type="button"
          class="press min-h-11 rounded-full px-4 text-[13px] text-muted hover:text-ink"
          onclick={dismissUpdate}
        >
          Later
        </button>
      </div>
    </div>
  </div>
{:else if $updateState.offlineReady}
  <div
    class="fixed inset-x-3 bottom-[calc(64px+env(safe-area-inset-bottom))] z-50 mx-auto max-w-md md:inset-x-auto md:right-6 md:bottom-6"
    role="status"
    aria-live="polite"
    in:fly={{ y: 18, duration: motionDuration(260) }}
    out:fade={{ duration: motionDuration(140) }}
  >
    <div class="panel flex items-center gap-3 py-3">
      <Icon name="offline" class="size-4 shrink-0 text-muted" />
      <p class="flex-1 text-[12px] text-muted">
        The app shell is cached. Metrics still need the server.
      </p>
      <button
        type="button"
        class="grid size-11 shrink-0 place-items-center rounded-full text-muted hover:bg-raised hover:text-ink"
        aria-label="Dismiss offline notice"
        onclick={dismissOfflineReady}
      >
        <Icon name="close" class="size-4" />
      </button>
    </div>
  </div>
{/if}
