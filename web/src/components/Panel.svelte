<script lang="ts">
  import type { Snippet } from 'svelte'

  let {
    title,
    description,
    actions,
    children,
  }: {
    title?: string
    description?: string
    actions?: Snippet
    children: Snippet
  } = $props()
</script>

<section class="panel">
  {#if title}
    <div class="mb-4 flex items-start justify-between gap-3">
      <div class="min-w-0">
        <h2 class="text-[16px] font-semibold text-ink">{title}</h2>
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
