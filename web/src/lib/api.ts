import type {
  ActivityResponse,
  ApiErrorBody,
  CatalogResponse,
  GenreResponse,
  HistoryStatus,
  LiveResponse,
  OverviewResponse,
  PeakHoursResponse,
  PlaybackResponse,
  PodiumResponse,
  QualityExclusion,
  QualityResponse,
  RangeSelection,
  SettingsResponse,
  SetupRequest,
  SetupResponse,
  SetupStatus,
  SyncResponse,
  SyncStatus,
  TopTitlesResponse,
  UserDetailResponse,
} from './types'
import { selectionParams } from './range'

const API_ROOT = '/api/v1'

export class ApiError extends Error {
  readonly code: string
  readonly status: number
  readonly fields?: Record<string, string>

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError
}

function isErrorBody(value: unknown): value is ApiErrorBody {
  if (typeof value !== 'object' || value === null || !('error' in value)) return false
  const body = (value as { error?: unknown }).error
  return (
    typeof body === 'object' &&
    body !== null &&
    typeof (body as { code?: unknown }).code === 'string' &&
    typeof (body as { message?: unknown }).message === 'string'
  )
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  headers.set('Accept', 'application/json')
  if (init.body !== undefined) headers.set('Content-Type', 'application/json')

  let response: Response
  try {
    response = await fetch(path, {
      ...init,
      headers,
      // Private app data: never read from or write to an HTTP cache.
      cache: 'no-store',
      credentials: 'same-origin',
      redirect: 'error',
    })
  } catch (error) {
    throw new ApiError(0, 'network_error', error instanceof Error ? error.message : 'Network request failed')
  }

  if (response.status === 204) return undefined as T

  const payload: unknown = await response.json().catch(() => null)
  if (!response.ok) {
    if (isErrorBody(payload)) {
      throw new ApiError(response.status, payload.error.code, payload.error.message, payload.error.fields)
    }
    throw new ApiError(response.status, 'http_error', `Request failed with status ${response.status}`)
  }
  return payload as T
}

function query(params: Record<string, string | undefined>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') search.set(key, value)
  }
  const encoded = search.toString()
  return encoded ? `?${encoded}` : ''
}

export const api = {
  setupStatus: () => request<SetupStatus>(`${API_ROOT}/setup/status`),
  submitSetup: (input: SetupRequest) =>
    request<SetupResponse>(`${API_ROOT}/setup`, { method: 'POST', body: JSON.stringify(input) }),

  overview: (selection: RangeSelection) =>
    request<OverviewResponse>(`${API_ROOT}/overview${query(selectionParams(selection))}`),
  activity: (params: { from?: string; to?: string; cursor?: string } = {}) =>
    request<ActivityResponse>(`${API_ROOT}/activity${query(params)}`),
  podium: (selection: RangeSelection) =>
    request<PodiumResponse>(`${API_ROOT}/podium${query(selectionParams(selection))}`),
  peakHours: (selection: RangeSelection) =>
    request<PeakHoursResponse>(`${API_ROOT}/peak-hours${query(selectionParams(selection))}`),
  genres: (selection: RangeSelection) =>
    request<GenreResponse>(`${API_ROOT}/genres${query(selectionParams(selection))}`),
  playback: (selection: RangeSelection) =>
    request<PlaybackResponse>(`${API_ROOT}/playback${query(selectionParams(selection))}`),
  topTitles: (selection: RangeSelection) =>
    request<TopTitlesResponse>(`${API_ROOT}/top-titles${query(selectionParams(selection))}`),
  live: () => request<LiveResponse>(`${API_ROOT}/live`),
  userDetail: (userId: string, selection: RangeSelection) =>
    request<UserDetailResponse>(
      `${API_ROOT}/users/${encodeURIComponent(userId)}${query(selectionParams(selection))}`,
    ),
  catalog: () => request<CatalogResponse>(`${API_ROOT}/catalog`),
  quality: (cursor?: string) => request<QualityResponse>(`${API_ROOT}/quality${query({ cursor })}`),
  excludeQuality: (itemId: string) =>
    request<QualityExclusion>(`${API_ROOT}/quality/exclusions`, {
      method: 'POST',
      body: JSON.stringify({ item_id: itemId }),
    }),
  restoreQualityExclusion: (kind: QualityExclusion['kind'], targetId: string) =>
    request<void>(
      `${API_ROOT}/quality/exclusions/${encodeURIComponent(kind)}/${encodeURIComponent(targetId)}`,
      { method: 'DELETE' },
    ),
  historyStatus: () => request<HistoryStatus>(`${API_ROOT}/history/status`),
  settings: () => request<SettingsResponse>(`${API_ROOT}/settings`),
  sync: () => request<SyncResponse>(`${API_ROOT}/sync`, { method: 'POST' }),
  syncStatus: () => request<SyncStatus>(`${API_ROOT}/sync/status`),
}
