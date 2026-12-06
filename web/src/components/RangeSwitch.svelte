<script lang="ts">
  import type { Range } from '$lib/types'

  let { value, onchange }: { value: Range; onchange: (range: Range) => void } = $props()

  const options: Array<{ value: Range; label: string }> = [
    { value: '7d', label: '7 days' },
    { value: '30d', label: '30 days' },
    { value: '90d', label: '90 days' },
  ]
</script>

<div
  class="inline-flex w-full items-center gap-0.5 rounded-full bg-surface p-1 md:w-auto"
  role="group"
  aria-label="Time period"
>
  {#each options as option (option.value)}
    <button
      type="button"
      class="min-h-11 flex-1 rounded-full px-3.5 text-[13px] transition-colors md:min-h-8 md:flex-none"
      class:bg-base-content={value === option.value}
      class:text-base-100={value === option.value}
      class:font-semibold={value === option.value}
      class:text-muted={value !== option.value}
      aria-pressed={value === option.value}
      onclick={() => onchange(option.value)}
    >
      {option.label}
    </button>
  {/each}
</div>
