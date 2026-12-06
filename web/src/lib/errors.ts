import { isApiError } from './api'

export type ErrorCopy = {
  title: string
  body: string
  /** The server has not exposed this contract yet; a placeholder state is honest. */
  notAvailable: boolean
}

export function describeError(error: unknown): ErrorCopy {
  if (isApiError(error)) {
    if (error.status === 0) {
      return {
        title: 'Can’t reach the server',
        body: 'Check that JellyMetrics is running on this network, then retry.',
        notAvailable: false,
      }
    }
    if (error.status === 401 || error.status === 403) {
      return {
        title: 'This server refused the request',
        body: error.message || 'The request was rejected. Check the server log for the reason.',
        notAvailable: false,
      }
    }
    if (error.status === 404 || error.status === 501) {
      return {
        title: 'Not available in this build yet',
        body: 'The server has not exposed this data endpoint yet. The shell is ready for it.',
        notAvailable: true,
      }
    }
    return {
      title: 'The server returned an error',
      body: error.message || 'Try again in a moment.',
      notAvailable: false,
    }
  }

  return {
    title: 'Something went wrong',
    body: error instanceof Error ? error.message : 'Try again in a moment.',
    notAvailable: false,
  }
}
