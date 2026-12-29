export const historyDigest = 'sha256:7bf33eee97e427a926eaa7fa6d8df06821be72d337d04a8866724337d04b8a49'

export async function verifyReport(body: string) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(body))
  return (
    'sha256:' + Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('') ===
    historyDigest
  )
}
