<script lang="ts">
  type BarItem = { label: string; value: number; detail?: string }

  let {
    items,
    empty = 'No plays in this range yet.',
  }: { items: BarItem[]; empty?: string } = $props()

  const top = $derived(Math.max(1, ...items.map((item) => item.value)))
</script>

{#if items.length === 0}
  <p class="text-[13px] text-muted">{empty}</p>
{:else}
  <ul class="grid gap-3">
    {#each items as item, index (item.label)}
      <li>
        <div class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
          <span class="min-w-0 text-[14px] font-medium text-ink">{item.label}</span>
          <span class="shrink-0 text-[12px] text-muted tabular">{item.detail ?? item.value}</span>
        </div>
        <div class="mt-1.5 h-[5px] overflow-hidden rounded-full bg-raised" aria-hidden="true">
          <div
            class="bar-fill h-full rounded-full bg-accent"
            style={`width: ${Math.max(4, Math.round((item.value / top) * 100))}%; --i: ${index}`}
          ></div>
        </div>
      </li>
    {/each}
  </ul>
{/if}
