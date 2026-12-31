<script lang="ts">
  import { onMount } from 'svelte'
  import Mark from '$components/Mark.svelte'
  import Icon from '$components/Icon.svelte'
  import PageState from '$components/PageState.svelte'
  import { isApiError } from '$lib/api'
  import { describeError } from '$lib/errors'
  import { navigate, handleRouteClick } from '$lib/router'
  import {
    detectedTimezone,
    runSetup,
    SetupValidationError,
    type FieldErrors,
    type SetupOutcome,
  } from '$lib/setup'
  import { rememberSetup, refreshSetupStatus, setupStatus } from '$lib/setup-store'
  import type { SetupRequest } from '$lib/types'

  type Phase = 'loading' | 'required' | 'complete' | 'unreachable'

  let phase = $state<Phase>('loading')
  let failure = $state<unknown>(null)
  let submitting = $state(false)
  let form = $state<SetupRequest>({
    bootstrap_code: '',
    jellyfin_url: '',
    api_key: '',
    timezone: detectedTimezone(),
  })
  let errors = $state<FieldErrors>({})
  let formError = $state('')

  async function checkStatus(): Promise<void> {
    phase = 'loading'
    failure = null
    const result = await refreshSetupStatus()
    if (result.kind === 'required') phase = 'required'
    else if (result.kind === 'complete') phase = 'complete'
    else {
      failure = result.error
      phase = 'unreachable'
    }
  }

  onMount(() => {
    void checkStatus()
  })

  function fieldId(field: keyof SetupRequest): string {
    return `setup-${field.replace(/_/g, '-')}`
  }

  function fieldError(field: keyof SetupRequest): string | undefined {
    return errors[field]
  }

  function clearError(field: keyof SetupRequest): void {
    if (errors[field]) {
      const next = { ...errors }
      delete next[field]
      errors = next
    }
    formError = ''
  }

  async function submit(event: SubmitEvent): Promise<void> {
    event.preventDefault()
    if (submitting) return
    submitting = true
    errors = {}
    formError = ''

    try {
      const outcome: SetupOutcome = await runSetup(form)
      rememberSetup({
        setup_required: false,
        setup_complete: true,
        server_version: outcome.kind === 'complete' ? outcome.response.server_version : undefined,
      })
      navigate(outcome.next, { replace: true })
    } catch (error) {
      if (error instanceof SetupValidationError) {
        errors = error.fields
        formError = 'Check the highlighted fields.'
      } else if (isApiError(error)) {
        if (error.fields) {
          errors = { ...error.fields } as FieldErrors
        }
        formError = error.message
      } else {
        formError = describeError(error).body
      }
    } finally {
      submitting = false
    }
  }

  const errorCopy = $derived(describeError(failure))
</script>

<svelte:head>
  <title>Set up · JellyMetrics</title>
  <meta name="robots" content="noindex" />
</svelte:head>

<div class="mx-auto flex min-h-dvh w-full max-w-xl flex-col px-4 py-8 md:py-16">
  <div class="mb-8 flex items-center gap-3">
    <Mark class="size-8 text-accent" />
    <span class="text-[16px] font-semibold tracking-tight">JellyMetrics</span>
  </div>

  <h1 class="text-[24px] font-semibold leading-tight tracking-tight">Set up JellyMetrics</h1>
  <p class="mt-2 max-w-prose text-[13px] leading-relaxed text-muted">
    One-time setup for one Jellyfin server. This is the only screen that asks for credentials;
    afterwards the app opens with no login.
  </p>

  <div class="mt-6">
    {#if phase === 'loading'}
      <PageState kind="loading" title="Checking setup status" body="Asking the local JellyMetrics server whether it still needs first-run setup." />
    {:else if phase === 'unreachable'}
      <PageState
        kind="error"
        title={errorCopy.title}
        body="Setup status could not be read. Start the JellyMetrics server on this machine or network, then retry."
        onretry={() => void checkStatus()}
      />
    {:else if phase === 'complete'}
      <div class="panel reveal">
        <h2 class="text-[16px] font-semibold text-ink">This server is already set up</h2>
        <p class="mt-2 text-[13px] leading-relaxed text-muted">
          Setup cannot be run twice from the browser. The server also rejects a bootstrap code once
          setup is complete. The Jellyfin API key stays on the server.
        </p>
        <a
          href="/overview"
          data-route
          onclick={handleRouteClick}
          class="mt-5 inline-flex min-h-11 items-center gap-1 rounded-full bg-base-content px-5 text-[13px] font-semibold text-base-100"
        >
          Open overview
          <Icon name="chevron" class="size-4" />
        </a>
        {#if $setupStatus?.server_version}
          <p class="mt-3 text-[11px] text-faint">Connected Jellyfin version: {$setupStatus.server_version}</p>
        {/if}
      </div>
    {:else if phase === 'required'}
      <form class="panel reveal space-y-5" onsubmit={submit} novalidate>
        {#if formError}
          <div class="rounded-xl bg-raised px-3 py-2 text-[12px] text-ink" role="alert">
            {formError}
          </div>
        {/if}

        <div>
          <label class="field-label" for={fieldId('bootstrap_code')}>One-time bootstrap code</label>
          <input
            id={fieldId('bootstrap_code')}
            class="field-input tabular"
            type="text"
            autocomplete="one-time-code"
            autocapitalize="characters"
            spellcheck="false"
            bind:value={form.bootstrap_code}
            aria-invalid={fieldError('bootstrap_code') ? 'true' : undefined}
            required
            aria-required="true"
            aria-describedby={fieldError('bootstrap_code') ? `${fieldId('bootstrap_code')}-error` : 'bootstrap-hint'}
            oninput={() => clearError('bootstrap_code')}
          />
          {#if fieldError('bootstrap_code')}
            <p class="field-error" id={`${fieldId('bootstrap_code')}-error`}>{fieldError('bootstrap_code')}</p>
          {:else}
            <p class="mt-1 text-[11px] text-faint" id="bootstrap-hint">
              Printed by the server once: <code class="text-muted">jellymetrics setup-code</code>.
            </p>
          {/if}
        </div>

        <div>
          <label class="field-label" for={fieldId('jellyfin_url')}>Jellyfin server URL</label>
          <input
            id={fieldId('jellyfin_url')}
            class="field-input"
            type="url"
            inputmode="url"
            autocomplete="off"
            spellcheck="false"
            placeholder="http://jellyfin.lan:8096"
            bind:value={form.jellyfin_url}
            aria-invalid={fieldError('jellyfin_url') ? 'true' : undefined}
            required
            aria-required="true"
            aria-describedby={fieldError('jellyfin_url') ? `${fieldId('jellyfin_url')}-error` : undefined}
            oninput={() => clearError('jellyfin_url')}
          />
          {#if fieldError('jellyfin_url')}
            <p class="field-error" id={`${fieldId('jellyfin_url')}-error`}>{fieldError('jellyfin_url')}</p>
          {/if}
        </div>

        <div>
          <label class="field-label" for={fieldId('api_key')}>Jellyfin API key</label>
          <input
            id={fieldId('api_key')}
            class="field-input tabular"
            type="password"
            autocomplete="off"
            spellcheck="false"
            bind:value={form.api_key}
            aria-invalid={fieldError('api_key') ? 'true' : undefined}
            required
            aria-required="true"
            aria-describedby={fieldError('api_key') ? `${fieldId('api_key')}-error` : 'api-key-hint'}
            oninput={() => clearError('api_key')}
          />
          {#if fieldError('api_key')}
            <p class="field-error" id={`${fieldId('api_key')}-error`}>{fieldError('api_key')}</p>
          {:else}
            <p class="mt-1 text-[11px] text-faint" id="api-key-hint">
              An admin key from Jellyfin Dashboard → API Keys. Sent once to your server and stored
              there; this browser does not keep it.
            </p>
          {/if}
        </div>

        <div>
          <label class="field-label" for={fieldId('timezone')}>Time zone</label>
          <input
            id={fieldId('timezone')}
            class="field-input"
            type="text"
            autocomplete="off"
            spellcheck="false"
            bind:value={form.timezone}
            aria-invalid={fieldError('timezone') ? 'true' : undefined}
            required
            aria-required="true"
            aria-describedby={fieldError('timezone') ? `${fieldId('timezone')}-error` : 'timezone-hint'}
            oninput={() => clearError('timezone')}
          />
          {#if fieldError('timezone')}
            <p class="field-error" id={`${fieldId('timezone')}-error`}>{fieldError('timezone')}</p>
          {:else}
            <p class="mt-1 text-[11px] text-faint" id="timezone-hint">
              IANA name, detected from this device. Peak hours use this zone.
            </p>
          {/if}
        </div>

        <div class="pt-1">
          <button
            type="submit"
            class="press inline-flex min-h-11 w-full items-center justify-center rounded-full bg-base-content px-5 text-[14px] font-semibold text-base-100 disabled:opacity-60 sm:w-auto"
            disabled={submitting}
          >
            {submitting ? 'Setting up…' : 'Finish setup'}
          </button>
          <p class="mt-2 text-[11px] text-faint">
            Setup starts the historical import and live tracking immediately.
          </p>
        </div>
      </form>
    {/if}
  </div>

  <p class="mt-auto pt-10 text-[11px] leading-relaxed text-faint">
    <Icon name="lock" class="mr-1 inline size-3.5 align-[-2px]" />
    LAN or VPN only. No app login after setup. Never enter your Jellyfin password.
  </p>
</div>
