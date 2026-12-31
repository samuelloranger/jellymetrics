<script lang="ts">
  import type { Snippet } from 'svelte'
  import Icon from './Icon.svelte'

  let {
    title,
    body,
    kind = 'empty',
    retryLabel = 'Try again',
    onretry,
    children,
  }: {
    title: string
    body?: string
    kind?: 'loading' | 'empty' | 'error' | 'offline' | 'partial'
    retryLabel?: string
    onretry?: () => void
    children?: Snippet
  } = $props()
</script>

<div
  class="panel reveal flex flex-col gap-3 text-sm text-muted"
  role={kind === 'error' || kind === 'offline' ? 'alert' : 'status'}
  aria-live={kind === 'error' ? 'assertive' : 'polite'}
>
  <div class="flex items-center gap-2">
    {#if kind === 'loading'}
      <span class="relative flex size-2 shrink-0" aria-hidden="true">
        <span class="absolute inline-flex size-full animate-ping rounded-full bg-accent opacity-60"></span>
        <span class="relative inline-flex size-2 rounded-full bg-accent"></span>
      </span>
    {:else if kind === 'offline'}
      <Icon name="offline" class="size-5 text-muted" />
    {/if}
    <h2 class="text-[15px] font-semibold text-ink">{title}</h2>
  </div>

  {#if body}
    <p class="max-w-prose leading-relaxed">{body}</p>
  {/if}

  {#if onretry}
    <div>
      <button
        type="button"
        class="press inline-flex min-h-11 items-center gap-2 rounded-full border border-rule px-4 text-[13px] font-semibold text-ink hover:bg-raised"
        onclick={onretry}
      >
        <Icon name="refresh" class="size-4" />
        {retryLabel}
      </button>
    </div>
  {/if}

  {@render children?.()}
</div>
