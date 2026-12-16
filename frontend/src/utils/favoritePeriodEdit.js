import { compareInstants, predecessorOf, successorOf } from './favoriteHistory'

const same = (a, b) => a === b || (!a && !b) || (a && b && compareInstants(a, b) === 0)
const nonempty = row => !row.validFrom || !row.validUntil || compareInstants(row.validFrom, row.validUntil) < 0

// Calculate against the loaded arrangement; validate only the final arrangement, never an intermediate move.
export function planPeriodEdit(version, versions, { validFrom = null, validUntil = null, fromOpen = !validFrom, untilOpen = !validUntil, movePrevious = true, moveNext = true }) {
  const previous = predecessorOf(version, versions)
  const next = successorOf(version, versions)
  if ((!fromOpen && !validFrom) || (!untilOpen && !validUntil)) {
    return { previous, next, errors: {}, rows: [], operations: [] }
  }
  const selected = { ...version, validFrom, validUntil }
  const rows = [selected]
  const errors = {}
  if (!nonempty(selected)) errors.validUntil = { key: 'order' }
  for (const [field, neighbor, shared, otherField, move, grows] of [
    ['validFrom', previous, version.validFrom, 'validUntil', movePrevious, validFrom && version.validFrom && compareInstants(validFrom, version.validFrom) < 0],
    ['validUntil', next, version.validUntil, 'validFrom', moveNext, validUntil && version.validUntil && compareInstants(validUntil, version.validUntil) > 0]
  ]) {
    const bound = selected[field]
    if (!neighbor || same(bound, shared)) continue
    if (!bound) errors[field] = { key: 'sharedClear', neighbor }
    else if (grows || move) {
      const changed = { ...neighbor, [otherField]: bound }
      if (!nonempty(changed)) errors[field] = { key: 'emptyNeighbor', neighbor }
      rows.push(changed)
    }
  }
  const changed = rows.filter(row => {
    const old = versions.find(item => item.id === row.id)
    return !same(old.validFrom, row.validFrom) || !same(old.validUntil, row.validUntil)
  })
  return { errors, previous, next, rows: changed.map(after => ({ before: versions.find(row => row.id === after.id), after })),
    operations: changed.map(row => ({ type: 'PERIOD', favoriteId: row.id, validFrom: row.validFrom ?? null, validUntil: row.validUntil ?? null })) }
}

export function periodPreview(operations, versions) {
  return operations.map(operation => {
    const before = versions.find(row => row.id === operation.favoriteId)
    return { before, after: before ? { ...before, validFrom: operation.validFrom, validUntil: operation.validUntil } : null }
  })
}
