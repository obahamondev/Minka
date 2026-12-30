export const historyDigest = 'sha256:7bf33eee97e427a926eaa7fa6d8df06821be72d337d04a8866724337d04b8a49'
export const testDigest = 'sha256:36668047fc41166469242b3e1f3eddb12607378605ff2391e86f753d9d44f090'

export async function sha256(body: string) {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(body))
  return 'sha256:' + Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('')
}

// The input is always the pinned public projection. No operator file,
// secret, live request, or execution of the candidate is involved.
export async function checkBundle(report: string, source: string, tests: string) {
  if ((await sha256(report)) !== historyDigest) return null
  const { Candidate, Tokens } = JSON.parse(report)
  const altered = report.replace('"Tokens": ' + Tokens + ',', '"Tokens": ' + (Tokens + 1) + ',')
  const [code, suite, copy] = await Promise.all([sha256(source), sha256(tests), sha256(altered)])
  if (code !== Candidate || suite !== testDigest || copy === historyDigest) return null
  return { code, suite, copy }
}
