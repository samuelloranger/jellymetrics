<script lang="ts">
  import { formatCount, formatWatchTime, initialOf } from '$lib/format'
  import type { Coverage, PodiumEntry } from '$lib/types'

  let {
    entries,
    coverage,
    limit = 10,
  }: { entries: PodiumEntry[]; coverage?: Coverage; limit?: number } = $props()

  const ranked = $derived([...entries].sort((a, b) => b.plays - a.plays).slice(0, limit))
  const top = $derived(Math.max(1, ...ranked.map((entry) => entry.plays)))

  function timeLabel(entry: PodiumEntry): string {
    if (coverage?.watch_time_status === 'not_tracked') return 'watch time not tracked'
    if (entry.observed_watch_seconds === null) return 'watch time not observed'
    const label = `${formatWatchTime(entry.observed_watch_seconds)} observed`
    return coverage?.watch_time_status === 'partial' ? `${label} (partial)` : label
  }
</script>

{#if ranked.length === 0}
  <p class="text-[13px] text-muted">No plays in this range yet.</p>
{:else}
  <ol class="grid gap-3.5">
    {#each ranked as entry, index (entry.user_id)}
      <li class="grid grid-cols-[24px_34px_minmax(0,1fr)_auto] items-center gap-3">
        <span class="text-right text-[12px] text-faint tabular">{index + 1}</span>
        <span
          class="grid size-[34px] place-items-center rounded-full bg-raised text-[12px] font-semibold text-ink"
          aria-hidden="true"
        >
          {initialOf(entry.user_name)}
        </span>
        <div class="min-w-0">
          <div class="flex flex-wrap items-baseline gap-x-2">
            <span class="truncate text-[14px] font-medium text-ink">{entry.user_name}</span>
            <span class="text-[12px] text-muted">· {timeLabel(entry)}</span>
          </div>
          <div class="mt-1.5 h-[5px] overflow-hidden rounded-full bg-raised" aria-hidden="true">
            <div
              class="h-full rounded-full bg-accent"
              style={`width: ${Math.max(4, Math.round((entry.plays / top) * 100))}%`}
            ></div>
          </div>
        </div>
        <span class="text-[12px] text-muted tabular">
          {formatCount(entry.plays)}<span class="sr-only"> plays</span>
        </span>
      </li>
    {/each}
  </ol>
{/if}
