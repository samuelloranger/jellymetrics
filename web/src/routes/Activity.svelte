<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import type { ActivityEntry, Coverage } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import ActivityList from '$components/ActivityList.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'

  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let items = $state<ActivityEntry[]>([])
  let coverage = $state<Coverage | undefined>(undefined)
  let cursor = $state<string | null>(null)
  let failure = $state<unknown>(null)
  let loadingMore = $state(false)

  async function load(): Promise<void> {
    status = 'loading'
    try {
      const page = await api.activity()
      items = page.items
      coverage = page.coverage
      cursor = page.next_cursor
      status = 'ready'
    } catch (error) {
      failure = error
      status = 'error'
    }
  }

  async function loadMore(): Promise<void> {
    if (!cursor || loadingMore) return
    loadingMore = true
    try {
      const page = await api.activity({ cursor })
      items = [...items, ...page.items]
      coverage = page.coverage
      cursor = page.next_cursor
    } catch (error) {
      failure = error
    } finally {
      loadingMore = false
    }
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))
</script>

{#if status === 'loading'}
  <PageState kind="loading" title="Loading activity" body="Reading the latest playback events." />
{:else if status === 'error'}
  <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
{:else}
  <div class="space-y-[14px]">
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
