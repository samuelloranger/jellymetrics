<script lang="ts">
  import { formatCount, formatWatchTime, initialOf } from '$lib/format'
  import { handleRouteClick } from '$lib/router'
  import type { Coverage, PodiumEntry } from '$lib/types'

  let {
    entries,
    coverage,
    limit = 10,
  }: { entries: PodiumEntry[]; coverage?: Coverage; limit?: number } = $props()

  // The ladder follows observed watch time whenever the sampler has data.
  // Without any observation, plays are the only honest rank.
  const byTime = $derived(coverage?.watch_time_status !== 'not_tracked')

  function barValue(entry: PodiumEntry): number {
    return byTime ? (entry.observed_watch_seconds ?? 0) : entry.plays
  }

  const ranked = $derived(
    [...entries]
      .sort((a, b) => {
        if (byTime) {
          const delta = barValue(b) - barValue(a)
          if (delta !== 0) return delta
        }
        if (a.plays !== b.plays) return b.plays - a.plays
        return a.user_name.localeCompare(b.user_name)
      })
      .slice(0, limit),
  )
  const top = $derived(Math.max(1, ...ranked.map(barValue)))
</script>

{#if ranked.length === 0}
  <p class="text-[13px] text-muted">No plays in this range yet.</p>
{:else}
  <ol class="grid gap-1">
    {#each ranked as entry, index (entry.user_id)}
      <li>
        <a
          href={`/users/${encodeURIComponent(entry.user_id)}`}
          data-route
          onclick={handleRouteClick}
          class="grid min-h-11 grid-cols-[24px_34px_minmax(0,1fr)_auto] items-center gap-3 rounded-xl py-1.5 transition-colors duration-150 hover:bg-raised/60"
        >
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
              <span class="text-[12px] text-muted">
                {#if byTime}
                  · {formatCount(entry.plays)}
                  {entry.plays === 1 ? 'play' : 'plays'}
                {:else}
                  · watch time not tracked
                {/if}
              </span>
            </div>
            <div class="mt-1.5 h-[5px] overflow-hidden rounded-full bg-raised" aria-hidden="true">
              <div
                class="bar-fill h-full rounded-full bg-accent"
                style={`width: ${Math.max(4, Math.round((barValue(entry) / top) * 100))}%; --i: ${index}`}
              ></div>
            </div>
          </div>
          <span class="pr-1 text-right text-[12px] text-muted tabular">
            {#if byTime}
              {formatWatchTime(entry.observed_watch_seconds)}
              <span class="sr-only">observed</span>
            {:else}
              {formatCount(entry.plays)}<span class="sr-only"> plays</span>
            {/if}
          </span>
        </a>
      </li>
    {/each}
  </ol>
{/if}
