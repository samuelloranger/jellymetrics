import { writable } from 'svelte/store'
import { readSetupStatus, type SetupStatusResult } from './setup'
import type { SetupStatus } from './types'

export const setupStatus = writable<SetupStatus | null>(null)
export const setupUnreachable = writable(false)

/** Reads setup status once and remembers it for the shell and setup page. */
export async function refreshSetupStatus(): Promise<SetupStatusResult> {
  const result = await readSetupStatus()
  if (result.kind === 'unreachable') {
    setupUnreachable.set(true)
  } else {
    setupUnreachable.set(false)
    setupStatus.set(result.status)
  }
  return result
}

export function rememberSetup(status: SetupStatus): void {
  setupUnreachable.set(false)
  setupStatus.set(status)
}
