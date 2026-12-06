import { ApiError, api, isApiError } from './api'
import type { SetupRequest, SetupResponse, SetupStatus } from './types'

export type SetupField = keyof SetupRequest
export type FieldErrors = Partial<Record<SetupField, string>>

/** Client-side shape checks. The server remains the authority. */
export function validateSetupForm(values: SetupRequest): FieldErrors {
  const errors: FieldErrors = {}

  if (values.bootstrap_code.trim() === '') {
    errors.bootstrap_code = 'Enter the one-time bootstrap code from the server.'
  }

  const url = values.jellyfin_url.trim()
  if (url === '') {
    errors.jellyfin_url = 'Enter the Jellyfin server URL.'
  } else {
    try {
      const parsed = new URL(url)
      if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
        errors.jellyfin_url = 'Use an http:// or https:// URL.'
      }
    } catch {
      errors.jellyfin_url = 'That is not a valid URL.'
    }
  }

  if (values.api_key.trim() === '') {
    errors.api_key = 'Enter an admin Jellyfin API key.'
  }

  const timezone = values.timezone.trim()
  if (timezone === '') {
    errors.timezone = 'Enter an IANA time zone, for example America/Toronto.'
  } else if (!isValidTimezone(timezone)) {
    errors.timezone = 'Unknown time zone. Use an IANA name such as America/Toronto.'
  }

  return errors
}

export function isValidTimezone(timezone: string): boolean {
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: timezone }).format(0)
    return true
  } catch {
    return false
  }
}

export function detectedTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}

export class SetupValidationError extends Error {
  readonly fields: FieldErrors

  constructor(fields: FieldErrors) {
    super('Fix the highlighted fields and try again.')
    this.name = 'SetupValidationError'
    this.fields = fields
  }
}

export type SetupOutcome =
  | { kind: 'complete'; response: SetupResponse; next: '/overview' }
  | { kind: 'already_complete'; next: '/overview' }

type SetupDeps = {
  status: () => Promise<SetupStatus>
  submit: (input: SetupRequest) => Promise<SetupResponse>
}

const defaultDeps: SetupDeps = {
  status: api.setupStatus,
  submit: api.submitSetup,
}

/**
 * Runs the only unauthenticated flow: read status, post the bootstrap form,
 * confirm the response, then hand back the destination route. A server that is
 * already configured never receives the API key again.
 */
export async function runSetup(
  values: SetupRequest,
  deps: SetupDeps = defaultDeps,
): Promise<SetupOutcome> {
  const errors = validateSetupForm(values)
  if (Object.keys(errors).length > 0) throw new SetupValidationError(errors)

  const status = await deps.status()
  if (!status.setup_required || status.setup_complete) {
    return { kind: 'already_complete', next: '/overview' }
  }

  const payload: SetupRequest = {
    bootstrap_code: values.bootstrap_code.trim(),
    jellyfin_url: values.jellyfin_url.trim().replace(/\/+$/, ''),
    api_key: values.api_key.trim(),
    timezone: values.timezone.trim(),
  }

  try {
    const response = await deps.submit(payload)
    if (!response.ok) {
      throw new ApiError(200, 'setup_rejected', 'The server did not confirm setup. Try again.')
    }
    return { kind: 'complete', response, next: '/overview' }
  } catch (error) {
    if (isApiError(error) && (error.status === 409 || error.code === 'setup_complete')) {
      return { kind: 'already_complete', next: '/overview' }
    }
    throw error
  }
}

export type SetupStatusResult =
  | { kind: 'required'; status: SetupStatus }
  | { kind: 'complete'; status: SetupStatus }
  | { kind: 'unreachable'; error: unknown }

export async function readSetupStatus(
  status: () => Promise<SetupStatus> = api.setupStatus,
): Promise<SetupStatusResult> {
  try {
    const value = await status()
    if (value.setup_complete || !value.setup_required) return { kind: 'complete', status: value }
    return { kind: 'required', status: value }
  } catch (error) {
    return { kind: 'unreachable', error }
  }
}
