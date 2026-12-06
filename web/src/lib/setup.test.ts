import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './api'
import {
  detectedTimezone,
  isValidTimezone,
  readSetupStatus,
  runSetup,
  SetupValidationError,
  validateSetupForm,
} from './setup'
import type { SetupRequest, SetupResponse, SetupStatus } from './types'

const validForm: SetupRequest = {
  bootstrap_code: 'ABCD-1234',
  jellyfin_url: 'http://jellyfin.lan:8096/',
  api_key: 'admin-key',
  timezone: 'America/Toronto',
}

const requiredStatus: SetupStatus = { setup_required: true, setup_complete: false }

function deps(status: SetupStatus = requiredStatus) {
  return {
    status: vi.fn(async () => status),
    submit: vi.fn(async (): Promise<SetupResponse> => ({
      ok: true,
      setup_required: false,
      import_started: true,
      server_version: '12.4.0',
    })),
  }
}

describe('setup form validation', () => {
  it('accepts a complete form', () => {
    expect(validateSetupForm(validForm)).toEqual({})
  })

  it('reports each missing field instead of posting', () => {
    const errors = validateSetupForm({
      bootstrap_code: ' ',
      jellyfin_url: '',
      api_key: '',
      timezone: '',
    })
    expect(Object.keys(errors).sort()).toEqual(
      ['api_key', 'bootstrap_code', 'jellyfin_url', 'timezone'].sort(),
    )
  })

  it('rejects non-http URLs and unknown time zones', () => {
    const errors = validateSetupForm({
      ...validForm,
      jellyfin_url: 'ftp://jellyfin.lan',
      timezone: 'Mars/Olympus_Mons',
    })
    expect(errors.jellyfin_url).toMatch(/http/)
    expect(errors.timezone).toMatch(/time zone/i)
  })

  it('validates IANA zones with the platform clock', () => {
    expect(isValidTimezone('America/Toronto')).toBe(true)
    expect(isValidTimezone('Europe/Paris')).toBe(true)
    expect(isValidTimezone('Not/AZone')).toBe(false)
    expect(detectedTimezone().length).toBeGreaterThan(0)
  })
})

describe('setup flow', () => {
  it('posts once after a fresh status check and routes to the overview', async () => {
    const fake = deps()

    const outcome = await runSetup(validForm, fake)

    expect(outcome).toMatchObject({ kind: 'complete', next: '/overview' })
    expect(fake.status).toHaveBeenCalledTimes(1)
    expect(fake.submit).toHaveBeenCalledTimes(1)
    expect(fake.submit).toHaveBeenCalledWith({
      bootstrap_code: 'ABCD-1234',
      jellyfin_url: 'http://jellyfin.lan:8096',
      api_key: 'admin-key',
      timezone: 'America/Toronto',
    })
  })

  it('never resends the API key when the server is already configured', async () => {
    const fake = deps({ setup_required: false, setup_complete: true })

    const outcome = await runSetup(validForm, fake)

    expect(outcome).toEqual({ kind: 'already_complete', next: '/overview' })
    expect(fake.submit).not.toHaveBeenCalled()
  })

  it('does not touch the server when validation fails', async () => {
    const fake = deps()

    await expect(
      runSetup({ ...validForm, timezone: '' }, fake),
    ).rejects.toBeInstanceOf(SetupValidationError)
    expect(fake.status).not.toHaveBeenCalled()
    expect(fake.submit).not.toHaveBeenCalled()
  })

  it('treats a server 409 as an already-completed setup', async () => {
    const fake = deps()
    fake.submit.mockRejectedValueOnce(new ApiError(409, 'setup_complete', 'Already set up'))

    await expect(runSetup(validForm, fake)).resolves.toEqual({
      kind: 'already_complete',
      next: '/overview',
    })
  })

  it('propagates real submission failures so the form can explain them', async () => {
    const fake = deps()
    fake.submit.mockRejectedValueOnce(new ApiError(502, 'jellyfin_unreachable', 'Jellyfin is down'))

    await expect(runSetup(validForm, fake)).rejects.toMatchObject({
      code: 'jellyfin_unreachable',
    })
  })
})

describe('setup status reading', () => {
  it('reports required, complete, and unreachable honestly', async () => {
    await expect(readSetupStatus(async () => requiredStatus)).resolves.toMatchObject({ kind: 'required' })
    await expect(
      readSetupStatus(async () => ({ setup_required: false, setup_complete: true })),
    ).resolves.toMatchObject({ kind: 'complete' })

    const failure = new ApiError(0, 'network_error', 'offline')
    const result = await readSetupStatus(async () => {
      throw failure
    })
    expect(result).toEqual({ kind: 'unreachable', error: failure })
  })
})
