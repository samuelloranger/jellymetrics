<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import type { ActivityEntry, Coverage, Range } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import ActivityList from '$components/ActivityList.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'

  // The activity route takes absolute bounds, so the range control becomes a
  // from/to pair. "All" keeps the server's default window.
  const DAYS: Record<Range, number> = { '7d': 7, '30d': 30, '90d': 90 }

  let range = $state<Range>('30d')
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let items = $state<ActivityEntry[]>([])
  let coverage = $state<Coverage | undefined>(undefined)
  let cursor = $state<string | null>(null)
  let failure = $state<unknown>(null)
  let loadingMore = $state(false)
  let requestId = 0

  function bounds(forRange: Range): { from: string; to: string } {
    const to = new Date()
    const from = new Date(to.getTime() - DAYS[forRange] * 24 * 60 * 60 * 1000)
    return { from: from.toISOString(), to: to.toISOString() }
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

  function changeRange(next: Range): void {
    if (next === range) return
    range = next
    void load()
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))
</script>

<div class="flex flex-col gap-3 md:mt-1 md:flex-row md:items-center md:justify-between">
  <RangeSwitch value={range} onchange={changeRange} />
  <p class="text-[12px] text-faint">Newest first · stops are listed, durations only for live rows</p>
</div>

{#if status === 'loading'}
  <div class="mt-4">
    <PageState kind="loading" title="Loading activity" body="Reading the latest playback events." />
  </div>
{:else if status === 'error'}
  <div class="mt-4">
    <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
  </div>
{:else}
  <div class="mt-4 space-y-[14px]">
    <Panel
      title="Playback events"
      description="Starts and stops from the Jellyfin activity log and live samples. Historical rows never carry duration."
    >
      <ActivityList {items} showSource />
      <CoverageNote {coverage} />

      {#if cursor}
        <div class="mt-4">
          <button
            type="button"
            class="min-h-11 rounded-full border border-rule px-5 text-[13px] font-semibold text-ink hover:bg-raised disabled:opacity-50"
            disabled={loadingMore}
            onclick={() => void loadMore()}
          >
            {loadingMore ? 'Loading…' : 'Load older events'}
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
