<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import type { ActivityEntry, Coverage, RangeSelection } from '$lib/types'
  import { presetSelection, sameSelection, selectionBounds } from '$lib/range'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import ActivityList from '$components/ActivityList.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'

  // The activity route takes absolute bounds, so the selection becomes a
  // from/to pair (see selectionBounds in lib/range.ts).
  let range = $state<RangeSelection>(presetSelection('30d'))
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let items = $state<ActivityEntry[]>([])
  let coverage = $state<Coverage | undefined>(undefined)
  let cursor = $state<string | null>(null)
  let failure = $state<unknown>(null)
  let loadingMore = $state(false)
  let requestId = 0

  function bounds(selection: RangeSelection): { from: string; to: string } {
    return selectionBounds(selection)
  }

  async function load(): Promise<void> {
    const id = ++requestId
    status = 'loading'
    items = []
    cursor = null
    failure = null
    try {
      const page = await api.activity(bounds(range))
      if (id !== requestId) return
      items = page.items
      coverage = page.coverage
      cursor = page.next_cursor
      status = 'ready'
    } catch (error) {
      if (id !== requestId) return
      failure = error
      status = 'error'
    }
  }

  async function loadMore(): Promise<void> {
    if (!cursor || loadingMore) return
    const id = requestId
    loadingMore = true
    try {
      const page = await api.activity({ ...bounds(range), cursor })
      if (id !== requestId) return
      items = [...items, ...page.items]
      coverage = page.coverage
      cursor = page.next_cursor
    } catch (error) {
      if (id !== requestId) return
      failure = error
    } finally {
      loadingMore = false
    }
  }

  function changeRange(next: RangeSelection): void {
    if (sameSelection(next, range)) return
    range = next
    void load()
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))
</script>

<div class="flex min-w-0 flex-col gap-3 md:mt-1 md:flex-row md:items-center md:justify-between">
  <RangeSwitch value={range} onchange={changeRange} />
  <p class="text-[12px] text-faint">Newest first · in-progress watches show their start time</p>
</div>

{#if status === 'loading'}
  <div class="mt-4">
    <PageState kind="loading" title="Loading activity" body="Reading the latest watches." />
  </div>
{:else if status === 'error'}
  <div class="mt-4">
    <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
  </div>
{:else}
  <div class="mt-4 space-y-[14px]">
    <Panel
      title="Watches"
      description="One row per watch: still playing, finished, or partial when watch time was observed. Older plays show no duration."
    >
      <ActivityList {items} />
      <CoverageNote {coverage} />

      {#if cursor}
        <div class="mt-4">
          <button
            type="button"
            class="press min-h-11 rounded-full border border-rule px-5 text-[13px] font-semibold text-ink hover:bg-raised disabled:opacity-50"
            disabled={loadingMore}
            onclick={() => void loadMore()}
          >
            {loadingMore ? 'Loading…' : 'Load older watches'}
          </button>
        </div>
      {/if}

      {#if failure && status === 'ready'}
        <p class="mt-3 text-[12px] text-muted" role="alert">
          Could not load older events: {errorCopy.body}
        </p>
      {/if}
    </Panel>
  </div>
{/if}
