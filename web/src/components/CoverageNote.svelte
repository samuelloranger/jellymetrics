<script lang="ts">
  import { coverageLines, coverageRange } from '$lib/format'
  import type { Coverage } from '$lib/types'

  let { coverage, extra = [] }: { coverage?: Coverage; extra?: string[] } = $props()

  const lines = $derived([...coverageLines(coverage), ...extra])
  const range = $derived(coverageRange(coverage))
</script>

{#if lines.length > 0 || range}
  <div class="mt-3 space-y-1 text-[11px] leading-relaxed text-faint">
    {#if range}
      <p>Covered period: {range}.</p>
    {/if}
    {#each lines as line, index (index)}
      <p>{line}</p>
    {/each}
  </div>
{/if}
