import { watch } from 'vue'

// A matching design can finish loading while a newer snapshot is still
// being reconciled. Never install a draft while its scope is uncertain.
// The caller owns the timeout and aborts on unmount.
export async function waitForProjection(fresh: () => boolean, signal: AbortSignal) {
  if (!signal.aborted && !fresh()) {
    await new Promise<void>((resolve) => {
      const stop = watch(
        fresh,
        (ready) => {
          if (ready) finish()
        },
        { flush: 'post' },
      )
      function finish() {
        stop()
        signal.removeEventListener('abort', finish)
        resolve()
      }
      signal.addEventListener('abort', finish, { once: true })
      if (signal.aborted || fresh()) finish()
    })
  }
  if (signal.aborted || !fresh()) throw Error('stale_snapshot')
}
