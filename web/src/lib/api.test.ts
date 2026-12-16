import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, api, isApiError } from './api'
import { presetSelection } from './range'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function stubFetch(response: Response | Error) {
  const mock = vi.fn(
    async (_input: RequestInfo | URL, _init?: RequestInit): Promise<Response> => {
      if (response instanceof Error) throw response
      return response
    },
  )
  vi.stubGlobal('fetch', mock)
  return mock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api setup flow', () => {
  it('reads setup status from the same-origin contract path without caching', async () => {
    const fetchMock = stubFetch(
      jsonResponse({ setup_required: true, setup_complete: false, server_version: '12.4.0' }),
    )

    const status = await api.setupStatus()

    expect(status.setup_required).toBe(true)
    expect(status.server_version).toBe('12.4.0')
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/setup/status')
    expect(init.cache).toBe('no-store')
    expect(init.credentials).toBe('same-origin')
    expect(init.method ?? 'GET').toBe('GET')
  })

  it('posts the bootstrap form as snake_case JSON and parses the response', async () => {
    const fetchMock = stubFetch(
      jsonResponse({
        ok: true,
        setup_required: false,
        import_started: true,
        server_version: '12.4.0',
      }),
    )

    const result = await api.submitSetup({
      bootstrap_code: 'ABCD-1234',
      jellyfin_url: 'http://jellyfin.lan:8096',
      api_key: 'secret-key',
      timezone: 'America/Toronto',
    })

    expect(result).toMatchObject({ ok: true, setup_required: false, import_started: true })
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/setup')
    expect(init.method).toBe('POST')
    expect(JSON.parse(String(init.body))).toEqual({
      bootstrap_code: 'ABCD-1234',
      jellyfin_url: 'http://jellyfin.lan:8096',
      api_key: 'secret-key',
      timezone: 'America/Toronto',
    })
  })

  it('turns the contract error shape into a typed ApiError with field messages', async () => {
    stubFetch(
      jsonResponse(
        {
          error: {
            code: 'validation_failed',
            message: 'Some fields need attention.',
            fields: { api_key: 'The key was rejected by Jellyfin.' },
          },
        },
        422,
      ),
    )

    const error = await api.submitSetup({
      bootstrap_code: 'x',
      jellyfin_url: 'http://jellyfin.lan:8096',
      api_key: 'bad',
      timezone: 'UTC',
    }).catch((caught: unknown) => caught)

    expect(isApiError(error)).toBe(true)
    const apiError = error as ApiError
    expect(apiError.status).toBe(422)
    expect(apiError.code).toBe('validation_failed')
    expect(apiError.fields).toEqual({ api_key: 'The key was rejected by Jellyfin.' })
  })

  it('reports an unreachable server as a network ApiError, not a crash', async () => {
    stubFetch(new TypeError('Failed to fetch'))

    const error = await api.setupStatus().catch((caught: unknown) => caught)

    expect(isApiError(error)).toBe(true)
    expect((error as ApiError).status).toBe(0)
    expect((error as ApiError).code).toBe('network_error')
  })

  it('adds only defined query parameters for range requests', async () => {
    const fetchMock = stubFetch(
      jsonResponse({
        range: '30d',
        generated_at: '2026-12-06T00:00:00Z',
        freshness: { history_import_status: 'complete' },
        coverage: { history_status: 'observed_range', watch_time_status: 'tracked' },
        metrics: { plays: 0, observed_watch_seconds: 0, active_viewers: 0 },
        podium: [],
        recent_activity: [],
        quality: { open_count: 0 },
      }),
    )

    await api.overview(presetSelection('30d'))

    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/v1/overview?range=30d')
  })

  it('sends a custom selection as from/to instants, not a range', async () => {
    const fetchMock = stubFetch(jsonResponse({ range: 'custom', titles: [], total_plays: 0, coverage: {} }))

    await api.topTitles({ kind: 'custom', from: '2026-11-01', to: '2026-11-30' })

    const url = String(fetchMock.mock.calls[0]?.[0])
    expect(url.startsWith('/api/v1/top-titles?')).toBe(true)
    expect(url).not.toContain('range=')
    const params = new URLSearchParams(url.split('?')[1])
    expect(params.get('from')).toBe(new Date(2026, 10, 1).toISOString())
    // The end date is inclusive: `to` is the following local midnight.
    expect(params.get('to')).toBe(new Date(2026, 11, 1).toISOString())
  })
})

describe('api quality exclusions', () => {
  it('posts the item id and returns the exclusion the server actually stored', async () => {
    const fetchMock = stubFetch(
      jsonResponse({ kind: 'series', target_id: 'series-1', label: 'Show A' }, 201),
    )

    const exclusion = await api.excludeQuality('ep-1')

    expect(exclusion).toEqual({ kind: 'series', target_id: 'series-1', label: 'Show A' })
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/quality/exclusions')
    expect(init.method).toBe('POST')
    expect(init.body).toBe(JSON.stringify({ item_id: 'ep-1' }))
    expect(new Headers(init.headers).get('Content-Type')).toBe('application/json')
  })

  it('deletes by kind and target id, and accepts an empty 204 body', async () => {
    const fetchMock = stubFetch(new Response(null, { status: 204 }))

    await expect(api.restoreQualityExclusion('series', 'series-1')).resolves.toBeUndefined()

    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/quality/exclusions/series/series-1')
    expect(init.method).toBe('DELETE')
  })
})
