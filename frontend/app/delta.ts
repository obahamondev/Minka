// The compiler determines changed objects. This view only pairs their public
// fields for reading. Use entity and field IDs to avoid treating an inserted
// column as a rename of every column after it. Keep raw deltas available.
type Value = null | boolean | string | number | Value[] | { [key: string]: Value }
type Leaf = { name: string; before?: string; after?: string }
function index(value: Value | undefined): Map<string, string> {
  const result = new Map<string, string>()
  function walk(v: Value, path: string[]) {
    const name = path.join(' · ')
    if (Array.isArray(v)) {
      if (v.length === 0) {
        result.set(name, '[]')
        return
      }
      const ids = v.map(
        (x) => x && typeof x === 'object' && !Array.isArray(x) && typeof x.id === 'string' && x.id,
      )
      if (ids.every(Boolean) && new Set(ids).size === v.length) {
        v.forEach((x, i) => walk(x, path.concat(String(ids[i]))))
      } else if (v.every((x) => typeof x === 'string')) {
        result.set(name, v.map((x) => '• ' + x).join('\n'))
      } else v.forEach((x, i) => walk(x, path.concat(String(i + 1))))
    } else if (v && typeof v === 'object') {
      const items = Object.entries(v)
      if (!items.length) result.set(name, '{}')
      for (const [k, x] of items) walk(x, path.concat(k))
    } else {
      result.set(name, v === '' ? '""' : String(v))
    }
  }
  if (value !== undefined) walk(value, [])
  return result
}
export function changedFields(edit: { before?: Value; after?: Value }): Leaf[] {
  const left = index(edit.before)
  const right = index(edit.after)
  const rows: Leaf[] = []
  for (const name of new Set([...left.keys(), ...right.keys()])) {
    const before = left.get(name),
      after = right.get(name)
    if (before !== after) rows.push({ name, before, after })
  }
  return rows
}
