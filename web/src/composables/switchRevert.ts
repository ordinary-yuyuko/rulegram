export async function applySwitch(e: Event, saved: () => boolean, run: (next: boolean) => Promise<unknown>): Promise<void> {
  const input = e.target as HTMLInputElement
  try {
    await run(input.checked)
  } finally {
    // With only :checked bound, a failed save leaves the bound value unchanged, so Vue never rewrites the DOM state.
    input.checked = saved()
  }
}
