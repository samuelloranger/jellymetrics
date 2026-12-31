<script lang="ts">
  import { onMount } from 'svelte'
  import { api, isApiError } from '$lib/api'
  import { describeError } from '$lib/errors'
  import {
    formatClock,
    formatCount,
    formatDayRelative,
    formatWatchTime,
    hourLabel,
    rangeLabel,
  } from '$lib/format'
  import { pageTitle } from '$lib/page-title'
  import { presetSelection, sameSelection, selectionLabel } from '$lib/range'
  import type { RangeSelection, UserDetailResponse } from '$lib/types'
  import ActivityList from '$components/ActivityList.svelte'
  import BarList from '$components/BarList.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'
  import DeviceList from '$components/DeviceList.svelte'
  import MetricStrip from '$components/MetricStrip.svelte'
  import MethodList from '$components/MethodList.svelte'
  import PageState from '$components/PageState.svelte'
  import Panel from '$components/Panel.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'
  import { handleRouteClick } from '$lib/router'

  let { userId }: { userId: string } = $props()

  let range = $state<RangeSelection>(presetSelection('7d'))
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let data = $state<UserDetailResponse | null>(null)
  let failure = $state<unknown>(null)
  // A 404 is not a transient failure: retrying a user id that does not exist
  // can never succeed, so the page offers the way back instead.
  let notFound = $state(false)
  let requestId = 0

  async function load(): Promise<void> {
    const id = ++requestId
    status = 'loading'
    notFound = false
    try {
      const next = await api.userDetail(userId, range)
      if (id !== requestId) return
      data = next
      pageTitle.set(next.user.user_name)
      status = 'ready'
    } catch (error) {
      if (id !== requestId) return
      notFound = isApiError(error) && error.status === 404
      failure = error
      status = 'error'
    }
  }

  onMount(() => {
    void load()
    return () => pageTitle.set(null)
  })

  function changeRange(next: RangeSelection): void {
    if (sameSelection(next, range)) return
    range = next
    void load()
  }

  const errorCopy = $derived(describeError(failure))
  const watchTracked = $derived(data?.coverage.watch_time_status !== 'not_tracked')
  const watchCaption = $derived.by(() => {
    const status = data?.coverage.watch_time_status
    if (status === 'not_tracked') return 'Not tracked yet — never estimated'
    const base = 'Observed from live session samples'
    return status === 'partial' ? `${base}; partial` : base
  })
  const showItems = $derived(
    (data?.series ?? []).map((show) => ({
      label: show.name,
      value: show.plays,
      detail: `${formatCount(show.plays)} ${show.plays === 1 ? 'play' : 'plays'}`,
    })),
  )
</script>

<div class="flex min-w-0 flex-wrap items-center justify-between gap-3">
  <p class="text-[12px] text-faint">{selectionLabel(range)}</p>
  <RangeSwitch value={range} onchange={changeRange} />
</div>

{#if status === 'loading' && !data}
  <div class="mt-4">
    <PageState
      kind="loading"
      title="Loading this viewer"
      body="Reading plays, watch time, devices, and recent activity."
    />
  </div>
{:else if notFound}
  <div class="mt-4">
    <PageState
      kind="empty"
      title="No such viewer"
      body="This id is not in the synced Jellyfin user list. If the person was added recently, sync users from Settings and open their name from the podium."
    >
      <a
        href="/insights"
        data-route
        onclick={handleRouteClick}
        class="inline-flex min-h-11 w-fit items-center rounded-full bg-base-content px-4 text-[13px] font-semibold text-base-100"
      >
        Back to Insights
      </a>
    </PageState>
  </div>
{:else if status === 'error'}
  <div class="mt-4">
    <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
  </div>
{:else if data}
  <div class="mt-4 space-y-[14px]" aria-busy={status === 'loading'}>
    <MetricStrip
      label={`${data.user.user_name} summary`}
      metrics={[
        {
          label: 'Plays',
          value: formatCount(data.metrics.plays),
          caption: rangeLabel(data.range),
        },
        {
          label: 'Watch time',
          value: watchTracked ? formatWatchTime(data.metrics.observed_watch_seconds) : '—',
          caption: watchCaption,
        },
        {
          label: 'Active days',
          value: formatCount(data.metrics.active_days),
          caption: 'Days with at least one play',
        },
        {
          label: 'Last watched',
          value: data.metrics.last_watched_at ? formatClock(data.metrics.last_watched_at) : '—',
          caption: data.metrics.last_watched_at
            ? `${formatDayRelative(data.metrics.last_watched_at)} · most recent play`
            : 'No play in this range',
        },
      ]}
    />

    {#if data.metrics.plays === 0}
      <PageState
        kind="empty"
        title="No plays for this user in this range"
        body="Try a wider range. Imported history appears after the import completes, and new plays appear as live sessions are sampled."
      />
    {:else}
      <div class="stagger grid grid-cols-1 gap-[14px] lg:grid-cols-2 lg:items-start">
        <Panel title="Top shows" description="Episodes grouped by their series; movies by title.">
          <BarList items={showItems} empty="No plays in this range yet." />
        </Panel>

        <Panel title="Genres" description="Every genre the played titles carry.">
          {#if data.genres.length === 0}
            <p class="text-[13px] text-muted">No play in this range carried a genre.</p>
          {:else}
            <ul class="grid gap-2">
              {#each data.genres as entry (entry.genre)}
                <li class="flex items-baseline justify-between gap-3 text-[13px]">
                  <span class="min-w-0 text-ink">{entry.genre}</span>
                  <span class="shrink-0 text-muted tabular">{formatCount(entry.plays)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </Panel>

        <Panel title="Devices" description="Where this viewer’s plays came from.">
          <DeviceList devices={data.devices} showWatchTime={watchTracked} />
        </Panel>

        <Panel title="Playback" description="How this viewer’s plays were served.">
          <MethodList methods={data.play_methods} showWatchTime={watchTracked} />
          <p class="mt-3 text-[12px] text-muted">
            {#if data.peak_hour !== null}
              Peak hour: {hourLabel(data.peak_hour)} local time.
            {:else}
              No peak hour in this range.
            {/if}
          </p>
        </Panel>
      </div>
    {/if}

    <Panel title="Recent activity" description="Latest plays for this viewer">
      <ActivityList items={data.recent_activity.slice(0, 10)} />
    </Panel>

    <Panel title="Data coverage" description="What this range can honestly say">
      <CoverageNote coverage={data.coverage} />
    </Panel>
  </div>
{/if}
