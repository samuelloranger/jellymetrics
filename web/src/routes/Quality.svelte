<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { formatCount } from '$lib/format'
  import { dropExcluded } from '$lib/quality'
  import type { QualityExclusion, QualityFinding } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'

  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let items = $state<QualityFinding[]>([])
  let exclusions = $state<QualityExclusion[]>([])
  let cursor = $state<string | null>(null)
  let failure = $state<unknown>(null)
  let actionFailure = $state<unknown>(null)
  let loadingMore = $state(false)
  let busy = $state<string | null>(null)

  async function load(quiet = false): Promise<void> {
    if (!quiet) status = 'loading'
    try {
      const page = await api.quality()
      items = page.items
      exclusions = page.exclusions
      cursor = page.next_cursor
      status = 'ready'
    } catch (error) {
      if (quiet) {
        actionFailure = error
      } else {
        failure = error
        status = 'error'
      }
    }
  }

  async function loadMore(): Promise<void> {
    if (!cursor || loadingMore) return
    loadingMore = true
    try {
      const page = await api.quality(cursor)
      items = [...items, ...page.items]
      exclusions = page.exclusions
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

  function ignoreLabel(finding: QualityFinding): string {
    return finding.item_type === 'Episode' && finding.series_name ? 'Ignore show' : 'Ignore'
  }

  // Excluding is a read-time filter: the findings stay in the database. The
  // loaded page can drop the rows it already holds, which keeps the reader's
  // place in a long list instead of jumping back to the top.
  async function ignore(finding: QualityFinding): Promise<void> {
    if (busy) return
    busy = `ignore:${finding.item_id}`
    actionFailure = null
    try {
      const exclusion = await api.excludeQuality(finding.item_id)
      exclusions = [
        exclusion,
        ...exclusions.filter((row) => !(row.kind === exclusion.kind && row.target_id === exclusion.target_id)),
      ]
      items = dropExcluded(items, exclusion)
    } catch (error) {
      actionFailure = error
    } finally {
      busy = null
    }
  }

  async function restore(exclusion: QualityExclusion): Promise<void> {
    if (busy) return
    busy = `restore:${exclusion.kind}:${exclusion.target_id}`
    actionFailure = null
    try {
      await api.restoreQualityExclusion(exclusion.kind, exclusion.target_id)
      exclusions = exclusions.filter(
        (row) => !(row.kind === exclusion.kind && row.target_id === exclusion.target_id),
      )
      // The restored findings are not on the page anymore, so re-read quietly
      // rather than guessing which rows come back.
      await load(true)
    } catch (error) {
      actionFailure = error
    } finally {
      busy = null
    }
  }

  function facts(finding: QualityFinding): string[] {
    const rows: string[] = []
    if (finding.facts.width && finding.facts.height) {
      rows.push(`${formatCount(finding.facts.width)} × ${formatCount(finding.facts.height)}`)
    }
    if (finding.facts.bitrate) {
      rows.push(`${(finding.facts.bitrate / 1_000_000).toFixed(1)} Mbps`)
    }
    if (finding.facts.codec) rows.push(finding.facts.codec)
    if (finding.facts.container) rows.push(finding.facts.container)
    return rows
  }

  const confidenceLabel: Record<QualityFinding['confidence'], string> = {
    low: 'Low confidence',
    medium: 'Medium confidence',
    high: 'High confidence',
  }
</script>

{#if status === 'loading'}
  <PageState kind="loading" title="Loading the review shortlist" body="Reading the latest quality findings." />
{:else if status === 'error'}
  <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
{:else}
  <div class="space-y-[14px]">
    <p class="rounded-2xl bg-surface px-4 py-3 text-[12px] leading-relaxed text-muted">
      Findings are explainable review candidates, not verdicts. Missing metadata is reported as unknown.
      Width decides resolution problems: letterboxed 1920×960 is not defective. Ignoring a show keeps it out of
      this list without deleting anything.
    </p>

    {#if actionFailure}
      {@const copy = describeError(actionFailure)}
      <p role="alert" class="rounded-2xl bg-surface px-4 py-3 text-[12px] text-ink">
        {copy.title}. {copy.body}
      </p>
    {/if}

    {#if exclusions.length > 0}
      <Panel
        title={`${formatCount(exclusions.length)} ${exclusions.length === 1 ? 'ignored title' : 'ignored titles'}`}
        description="Hidden from the shortlist, nothing deleted. Restoring puts the findings back."
      >
        <ul class="divide-y divide-rule">
          {#each exclusions as exclusion (exclusion.kind + ':' + exclusion.target_id)}
            <li class="flex items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
              <div class="min-w-0">
                <p class="truncate text-[14px] text-ink">{exclusion.label}</p>
                <p class="text-[11px] text-faint">{exclusion.kind === 'series' ? 'Whole show' : 'Movie'}</p>
              </div>
              <button
                type="button"
                class="min-h-11 shrink-0 rounded-full border border-rule px-4 text-[12px] font-medium text-muted hover:border-faint hover:text-ink disabled:opacity-50"
                disabled={busy !== null}
                onclick={() => void restore(exclusion)}
              >
                {busy === `restore:${exclusion.kind}:${exclusion.target_id}` ? 'Restoring…' : 'Restore'}
              </button>
            </li>
          {/each}
        </ul>
      </Panel>
    {/if}

    {#if items.length === 0}
      <PageState
        kind="empty"
        title="No quality findings"
        body={exclusions.length > 0
          ? 'Every finding left belongs to a title you ignored. Restore it in the ignored panel to review it again.'
          : 'Nothing currently matches the review rules. That is an honest shortlist, not a statement that every file is perfect.'}
      />
    {:else}
      <Panel
        title={cursor
          ? `Showing ${formatCount(items.length)} findings`
          : `${formatCount(items.length)} ${items.length === 1 ? 'finding' : 'findings'}`}
        description="Read-only. Nothing here writes to Sonarr, Radarr, or your files."
      >
        <ul class="divide-y divide-rule">
          {#each items as finding (finding.id)}
            <li class="flex items-start gap-3 py-4 first:pt-0 last:pb-0">
              <span
                class="relative grid size-12 shrink-0 place-items-center overflow-hidden rounded-xl bg-raised text-[12px] text-muted"
                aria-hidden="true"
              >
                {finding.item_name.slice(0, 1).toUpperCase()}
                {#if finding.poster_url}
                  <img
                    src={finding.poster_url}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    class="absolute inset-0 size-full object-cover"
                    onerror={(event) => {
                      const image = event.currentTarget as HTMLImageElement
                      image.style.display = 'none'
                    }}
                  />
                {/if}
              </span>

              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-baseline justify-between gap-x-3">
                  <p class="truncate text-[14px] font-medium text-ink">{finding.item_name}</p>
                  <span class="text-[11px] text-muted">{confidenceLabel[finding.confidence]}</span>
                </div>
                {#if finding.series_name}
                  <p class="truncate text-[12px] text-faint">{finding.series_name}</p>
                {/if}
                <p class="mt-1 text-[13px] text-muted">{finding.reason}</p>
                {#if facts(finding).length > 0}
                  <p class="mt-1 flex flex-wrap gap-x-2 text-[11px] text-faint">
                    {#each facts(finding) as fact, index (index)}
                      <span>{fact}{index < facts(finding).length - 1 ? ' ·' : ''}</span>
                    {/each}
                  </p>
                {:else}
                  <p class="mt-1 text-[11px] text-faint">No technical facts available for this item.</p>
                {/if}
                <div class="mt-1 flex items-center justify-between gap-3">
                  <p class="text-[11px] text-faint">
                    {finding.item_type} · score <span class="tabular">{finding.score}</span>
                  </p>
                  <button
                    type="button"
                    class="min-h-11 shrink-0 rounded-full border border-rule px-3 text-[11px] font-medium text-muted hover:border-faint hover:text-ink disabled:opacity-50"
                    disabled={busy !== null}
                    aria-label={`Ignore ${finding.series_name || finding.item_name} in the quality review`}
                    onclick={() => void ignore(finding)}
                  >
                    {busy === `ignore:${finding.item_id}` ? 'Ignoring…' : ignoreLabel(finding)}
                  </button>
                </div>
              </div>
            </li>
          {/each}
        </ul>

        {#if cursor}
          <div class="mt-4">
            <button
              type="button"
              class="min-h-11 rounded-full border border-rule px-5 text-[13px] font-semibold text-ink hover:bg-raised disabled:opacity-50"
              disabled={loadingMore}
              onclick={() => void loadMore()}
            >
              {loadingMore ? 'Loading…' : 'Load more findings'}
            </button>
          </div>
        {/if}
      </Panel>
    {/if}

  </div>
{/if}
