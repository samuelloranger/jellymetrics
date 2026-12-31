<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { formatCount, formatDateTime } from '$lib/format'
  import type { HistoryStatus, SettingsResponse, SyncStatus } from '$lib/types'
  import Panel from '$components/Panel.svelte'
  import PageState from '$components/PageState.svelte'
  import Icon from '$components/Icon.svelte'

  let status = $state<'loading' | 'ready' | 'error'>('loading')
  let settings = $state<SettingsResponse | null>(null)
  let history = $state<HistoryStatus | null>(null)
  let syncStatus = $state<SyncStatus | null>(null)
  let failure = $state<unknown>(null)
  let syncing = $state(false)
  let syncMessage = $state('')

  async function load(): Promise<void> {
    status = 'loading'
    try {
      const [nextSettings, nextHistory] = await Promise.all([api.settings(), api.historyStatus().catch(() => null)])
      settings = nextSettings
      history = nextHistory
      status = 'ready'
      void api
        .syncStatus()
        .then((next) => {
          syncStatus = next
        })
        .catch(() => {
          syncStatus = null
        })
    } catch (error) {
      failure = error
      status = 'error'
    }
  }

  async function runSync(): Promise<void> {
    if (syncing) return
    syncing = true
    syncMessage = ''
    try {
      const result = await api.sync()
      syncMessage =
        result.status === 'running'
          ? 'Sync started. Counts update as the job finishes.'
          : result.status === 'complete'
            ? 'Sync finished.'
            : 'Sync failed. Check the server log.'
      const [nextHistory, nextSync] = await Promise.all([
        api.historyStatus().catch(() => history),
        api.syncStatus().catch(() => null),
      ])
      history = nextHistory
      syncStatus = nextSync
    } catch (error) {
      syncMessage = describeError(error).body
    } finally {
      syncing = false
    }
  }

  onMount(() => {
    void load()
  })

  const errorCopy = $derived(describeError(failure))

  const historyLabels: Record<HistoryStatus['status'], string> = {
    not_started: 'Not started',
    running: 'Running',
    complete: 'Complete',
    failed: 'Failed',
  }
</script>

{#if status === 'loading'}
  <PageState kind="loading" title="Loading settings" body="Reading the server connection and import status." />
{:else if status === 'error'}
  <PageState kind="error" title={errorCopy.title} body={errorCopy.body} onretry={() => void load()} />
{:else if settings}
  <div class="stagger space-y-[14px]">
    <Panel title="Connection" description="The Jellyfin API key is stored on the server and is never returned to this browser.">
      <dl class="divide-y divide-rule text-[13px]">
        <div class="flex flex-wrap items-baseline justify-between gap-2 py-3 first:pt-0">
          <dt class="text-muted">Jellyfin URL</dt>
          <dd class="max-w-full break-all text-right text-ink">{settings.jellyfin_url}</dd>
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
          <dt class="text-muted">Server version</dt>
          <dd class="tabular text-ink">{settings.server_version || '—'}</dd>
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
          <dt class="text-muted">Connection</dt>
          <dd class="text-ink">
            {settings.connection_ok ? 'Connected' : 'Connection failed'}
            {#if settings.last_connection_test_at}
              <span class="block text-[11px] text-faint">Last tested {formatDateTime(settings.last_connection_test_at)}</span>
            {/if}
          </dd>
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
          <dt class="text-muted">Setup</dt>
          <dd class="text-ink">{settings.setup_complete ? 'Complete' : 'Not complete'}</dd>
        </div>
        <div class="flex flex-wrap items-baseline justify-between gap-2 py-3 last:pb-0">
          <dt class="text-muted">Peak-hours timezone</dt>
          <dd class="text-ink">{settings.timezone}</dd>
        </div>
      </dl>
      <p class="mt-3 text-[11px] text-faint">
        There is no app login after setup. Access is limited by your LAN, VPN, or reverse proxy.
      </p>
    </Panel>

    <Panel title="History import" description="Imported activity-log plays carry counts only; durations are never inferred.">
      {#if history}
        <dl class="divide-y divide-rule text-[13px]">
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3 first:pt-0">
            <dt class="text-muted">Status</dt>
            <dd class="text-ink">{historyLabels[history.status]}</dd>
          </div>
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
            <dt class="text-muted">Imported log entries</dt>
            <dd class="tabular text-ink">{formatCount(history.imported_count)}</dd>
          </div>
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
            <dt class="text-muted">Oldest entry</dt>
            <dd class="text-ink">{formatDateTime(history.oldest_entry_at)}</dd>
          </div>
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
            <dt class="text-muted">Newest entry</dt>
            <dd class="text-ink">{formatDateTime(history.newest_entry_at)}</dd>
          </div>
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3">
            <dt class="text-muted">Last polled</dt>
            <dd class="text-ink">{formatDateTime(history.last_polled_at)}</dd>
          </div>
          <div class="flex flex-wrap items-baseline justify-between gap-2 py-3 last:pb-0">
            <dt class="text-muted">Live tracking since</dt>
            <dd class="text-ink">{formatDateTime(history.tracking_started_at)}</dd>
          </div>
        </dl>

        {#if history.last_error}
          <p class="mt-3 rounded-xl bg-raised px-3 py-2 text-[12px] text-ink" role="alert">
            Last error: {history.last_error}
          </p>
        {/if}

        {#if history.gaps.length > 0}
          <div class="mt-3">
            <p class="text-[12px] font-semibold text-ink">Known gaps</p>
            <ul class="mt-1 space-y-1 text-[11px] text-faint">
              {#each history.gaps as gap, index (index)}
                <li>{formatDateTime(gap.from)} – {formatDateTime(gap.to)}: {gap.reason}</li>
              {/each}
            </ul>
          </div>
        {/if}
      {:else}
        <p class="text-[13px] text-muted">History status is not available from this server yet.</p>
      {/if}
    </Panel>

    <Panel title="Sync" description="Recount the catalog and recompute the quality shortlist. Jobs run inside the server process.">
      <div class="flex flex-wrap items-center gap-3">
        <button
          type="button"
          class="press inline-flex min-h-11 items-center gap-2 rounded-full bg-base-content px-5 text-[13px] font-semibold text-base-100 disabled:opacity-60"
          disabled={syncing}
          onclick={() => void runSync()}
        >
          <Icon name="refresh" class={`size-4 ${syncing ? 'animate-spin' : ''}`} />
          {syncing ? 'Starting…' : 'Run sync now'}
        </button>
        {#if syncMessage}
          <p class="text-[12px] text-muted" role="status">{syncMessage}</p>
        {/if}
      </div>

      {#if syncStatus?.last}
        <p class="mt-3 text-[11px] text-faint">
          Last sync: {syncStatus.last.status} · started {formatDateTime(syncStatus.last.started_at)}
          {#if syncStatus.last.finished_at}· finished {formatDateTime(syncStatus.last.finished_at)}{/if}
        </p>
        {#if syncStatus.last.error}
          <p class="mt-1 text-[11px] text-muted" role="alert">{syncStatus.last.error}</p>
        {/if}
      {/if}
    </Panel>
  </div>
{/if}
