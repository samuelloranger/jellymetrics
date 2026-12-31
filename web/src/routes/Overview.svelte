<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import {
    deltaCaption,
    formatCount,
    formatDateTime,
    formatDay,
    formatWatchTime,
    rangeLabel,
  } from '$lib/format'
  import { presetSelection, sameSelection } from '$lib/range'
  import type { LiveSession, OverviewResponse, PeakHoursResponse, RangeSelection } from '$lib/types'
  import MetricStrip from '$components/MetricStrip.svelte'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import RangeSwitch from '$components/RangeSwitch.svelte'
  import CoverageNote from '$components/CoverageNote.svelte'
  import PodiumList from '$components/PodiumList.svelte'
  import ActivityList from '$components/ActivityList.svelte'
  import LiveList from '$components/LiveList.svelte'
  import PeakHeatmap from '$components/PeakHeatmap.svelte'
  import Icon from '$components/Icon.svelte'
  import { handleRouteClick } from '$lib/router'

  let range = $state<RangeSelection>(presetSelection('7d'))
  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let data = $state<OverviewResponse | null>(null)
  let peak = $state<PeakHoursResponse | null>(null)
  let live = $state<LiveSession[]>([])
  let failure = $state<unknown>(null)
  let requestId = 0

  async function load(): Promise<void> {
    const id = ++requestId
    status = 'loading'
    try {
      // Peak hours is a second read; a failure there degrades the block, not
      // the overview, so it is settled separately.
      const [next, hours] = await Promise.all([
        api.overview(range),
        api.peakHours(range).catch(() => null),
      ])
      if (id !== requestId) return
      data = next
      peak = hours
      status = 'ready'
    } catch (error) {
      if (id !== requestId) return
      failure = error
      status = 'error'
    }
  }

  // Live sessions are a separate read: they change every sample tick, not with
  // the range, and a failed read must never take the overview down. The panel
  // simply shows nothing rather than an error it cannot explain.
  async function loadLive(): Promise<void> {
    try {
      const next = await api.live()
      live = next.sessions
    } catch {
      live = []
    }
  }

  onMount(() => {
    void load()
    void loadLive()
    const timer = setInterval(() => {
      if (document.visibilityState === 'visible') void loadLive()
    }, 30_000)
    const onVisibility = () => {
      if (document.visibilityState === 'visible') void loadLive()
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisibility)
    }
  })

  function changeRange(next: RangeSelection): void {
    if (sameSelection(next, range)) return
    range = next
    void load()
  }

  // Previous-period deltas ride in the KPI captions. Watch time only
  // compares when the previous window has observed seconds of its own —
  // against a pre-tracking zero the delta would just restate the total.
  const playsDelta = $derived(
    data ? deltaCaption(data.metrics.plays, data.metrics.previous?.plays) : null,
  )
  const viewersDelta = $derived(
    data ? deltaCaption(data.metrics.active_viewers, data.metrics.previous?.active_viewers) : null,
  )
  const watchDelta = $derived.by(() => {
    if (!data) return null
    const previous = data.metrics.previous
    if (!previous?.observed_watch_seconds) return null
    return deltaCaption(
      data.metrics.observed_watch_seconds,
      previous.observed_watch_seconds,
      formatWatchTime,
    )
  })

  const errorCopy = $derived(describeError(failure))

  // The podium ranks by observed watch time; the note keeps partial coverage
  // visible instead of implying a complete ladder.
  function podiumNote(status: string | undefined): string {
    if (status === 'not_tracked') return 'Watch time not tracked yet · ranked by plays'
    if (status === 'partial') return 'Ranked by observed watch time · partial coverage'
    return 'Ranked by observed watch time'
  }
  const polledAt = $derived(data?.freshness.activity_polled_at)
  const stale = $derived.by(() => {
    if (!polledAt) return false
    const polled = Date.parse(polledAt)
    return Number.isFinite(polled) && Date.now() - polled > 20 * 60 * 1000
  })
  const tracked = $derived(data?.coverage.watch_time_status === 'tracked')
  const partial = $derived(data?.coverage.watch_time_status === 'partial')
  const coverageHint = $derived(
    data?.coverage.history_from
      ? `History since ${formatDay(data.coverage.history_from)}`
      : 'History coverage pending',
  )

  const watchCaption = $derived.by(() => {
    if (!data) return ''
    if (data.coverage.watch_time_status === 'not_tracked') return 'Not tracked yet — never estimated'
    const base = data.freshness.live_tracking_started_at
      ? `Observed live since ${formatDay(data.freshness.live_tracking_started_at)}`
      : 'Observed from live session samples'
    return data.coverage.watch_time_status === 'partial' ? `${base}; partial` : base
  })
</script>

<div class="flex min-w-0 flex-col gap-3 md:mt-1 md:flex-row md:items-center md:justify-between">
  <RangeSwitch value={range} onchange={changeRange} />
  <div class="flex items-center justify-between gap-3 md:justify-end">
    <p class="text-[12px] text-faint">{coverageHint}</p>
    <button
      type="button"
      class="press inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-full bg-base-content px-4 text-[13px] font-semibold text-base-100 disabled:opacity-60 md:min-h-9"
      disabled={status === 'loading'}
      onclick={() => {
        void load()
        void loadLive()
      }}
    >
      <Icon name="refresh" class={`size-4 ${status === 'loading' ? 'animate-spin' : ''}`} />
      {status === 'loading' ? 'Refreshing…' : 'Refresh'}
    </button>
  </div>
</div>

{#if status === 'loading' && !data}
  <div class="mt-4">
    <PageState
      kind="loading"
      title="Loading the overview"
      body="Reading plays, coverage, and the latest activity."
    />
  </div>
{:else if status === 'error'}
  <div class="mt-4">
    <PageState
      kind="error"
      title={errorCopy.title}
      body={errorCopy.body}
      onretry={() => void load()}
    />
  </div>
{:else if data}
  <div class="mt-4 space-y-[14px]" aria-busy={status === 'loading'}>
    {#if stale}
      <p class="rounded-2xl bg-surface px-4 py-3 text-[12px] text-muted" role="status">
        Activity was last polled {formatDateTime(polledAt)}. Numbers may be stale until the next poll.
      </p>
    {/if}

    <MetricStrip
      label={`${rangeLabel(data.range)} summary`}
      metrics={[
        {
          label: 'Watch time',
          value: tracked || partial ? formatWatchTime(data.metrics.observed_watch_seconds) : '—',
          caption: watchDelta ? `${watchCaption} · ${watchDelta}` : watchCaption,
        },
        {
          label: 'Plays',
          value: formatCount(data.metrics.plays),
          caption: playsDelta ? `${rangeLabel(data.range)} · ${playsDelta}` : rangeLabel(data.range),
        },
        {
          label: 'Active viewers',
          value: formatCount(data.metrics.active_viewers),
          caption: viewersDelta ? `${viewersDelta}` : 'Watched in this range',
        },
      ]}
    />

    <div class="grid grid-cols-1 gap-[14px] lg:grid-cols-[minmax(0,1fr)_330px] lg:items-start">
      <div class="stagger grid min-w-0 grid-cols-1 gap-[14px]">
        {#if live.length > 0}
          <Panel
            live
            title="Watching now"
            description={`${live.length === 1 ? 'One session' : `${live.length} sessions`} from Jellyfin, sampled every 20 seconds`}
          >
            <LiveList sessions={live} />
          </Panel>
        {/if}

        <Panel title="Recent activity" description="Latest plays across the server">
          {#snippet actions()}
            <a
              href="/activity"
              data-route
              onclick={handleRouteClick}
              class="inline-flex min-h-11 min-w-11 items-center justify-center text-[12px] text-muted hover:text-ink md:min-h-0 md:min-w-0"
            >
              View all
            </a>
          {/snippet}
          <ActivityList items={data.recent_activity.slice(0, 6)} />
        </Panel>

        {#if peak}
          <Panel title="Peak hours" description={`Playback starts by weekday and hour in ${peak.timezone}`}>
            {#snippet actions()}
              <a
                href="/insights"
                data-route
                onclick={handleRouteClick}
                class="inline-flex min-h-11 min-w-11 items-center justify-center text-[12px] text-muted hover:text-ink md:min-h-0 md:min-w-0"
              >
                Insights
              </a>
            {/snippet}
            <PeakHeatmap cells={peak.cells} peak={peak.peak} timezone={peak.timezone} />
          </Panel>
        {/if}

        <Panel title="Data coverage" description="What this range can honestly say">
          <CoverageNote coverage={data.coverage} />
          <p class="mt-3 text-[11px] leading-relaxed text-faint">
            Generated {formatDateTime(data.generated_at)}
            {#if data.freshness.activity_polled_at}
              · activity polled {formatDateTime(data.freshness.activity_polled_at)}
            {/if}
            {#if data.freshness.catalog_synced_at}
              · catalog synced {formatDateTime(data.freshness.catalog_synced_at)}
            {/if}
          </p>
          {#if data.freshness.history_import_status === 'running'}
            <p class="mt-1 text-[11px] text-muted">
              History import is running; counts rise as it catches up.
            </p>
          {:else if data.freshness.history_import_status === 'failed'}
            <p class="mt-1 text-[11px] text-muted">
              History import failed. See Settings for the last error.
            </p>
          {/if}
        </Panel>
      </div>

      <div class="stagger grid min-w-0 grid-cols-1 gap-[14px]">
        <Panel title="Watch podium" description={podiumNote(data.coverage.watch_time_status)}>
          {#snippet actions()}
            <a
              href="/insights"
              data-route
              onclick={handleRouteClick}
              class="inline-flex min-h-11 min-w-11 items-center justify-center text-[12px] text-muted hover:text-ink md:min-h-0 md:min-w-0"
            >
              Details
            </a>
          {/snippet}
          <PodiumList entries={data.podium} coverage={data.coverage} limit={5} />
        </Panel>

        <Panel>
          <h2 class="text-[16px] font-semibold text-ink">Quality review</h2>
          <p class="mt-2 text-[23px] font-medium leading-none tracking-tight tabular">
            {formatCount(data.quality.open_count)}
            <span class="ml-1 text-[13px] font-normal text-muted">
              {data.quality.open_count === 1 ? 'file to review' : 'files to review'}
            </span>
          </p>
          <p class="mt-1.5 text-[12px] leading-relaxed text-muted">
            Low resolution or bitrate for their format. A shortlist for a human, never a verdict.
          </p>
          <a
            href="/quality"
            data-route
            onclick={handleRouteClick}
            class="press mt-4 inline-flex min-h-11 items-center gap-1 rounded-full border border-rule px-4 text-[13px] font-semibold text-ink hover:bg-raised"
          >
            Review
            <Icon name="chevron" class="size-4" />
          </a>
        </Panel>
      </div>
    </div>
  </div>
{/if}
