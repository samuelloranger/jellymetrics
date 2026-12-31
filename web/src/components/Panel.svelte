<script lang="ts">
  import type { Snippet } from 'svelte'

  let {
    title,
    description,
    live = false,
    actions,
    children,
  }: {
    title?: string
    description?: string
    live?: boolean
    actions?: Snippet
    children: Snippet
  } = $props()
</script>

<section class="panel reveal">
  {#if title}
    <div class="mb-4 flex items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex items-center gap-2">
          {#if live}
            <span class="live-dot shrink-0" aria-hidden="true"></span>
          {/if}
          <h2 class="text-[16px] font-semibold text-ink">{title}</h2>
        </div>
        {#if description}
          <p class="mt-1 max-w-prose text-[13px] text-muted">{description}</p>
        {/if}
      </div>
      {#if actions}
        <div class="shrink-0">
          {@render actions()}
        </div>
      {/if}
    </div>
  {/if}
  {@render children()}
</section>
