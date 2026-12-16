import { describe, expect, it } from 'vitest'
import { planPeriodEdit } from './favoritePeriodEdit'

const at = hour => `2026-11-01T${String(hour).padStart(2, '0')}:00:00Z`
const rows = [
  { id: 1, name: 'A', validFrom: null, validUntil: at(10) },
  { id: 2, name: 'B', validFrom: at(10), validUntil: at(12) },
  { id: 3, name: 'C', validFrom: at(12), validUntil: null }
]
const plan = (from, until, options = {}) => planPeriodEdit(rows[1], rows, { validFrom: at(from), validUntil: at(until), ...options })
describe('final-state period edit', () => {
  it.each([[13, 14], [8, 9]])('moves both bounds disjointly to %s..%s in one set of PERIODs', (from, until) => {
    const result = plan(from, until)
    expect(result.errors).toEqual({})
    expect(result.operations).toEqual([
      { type: 'PERIOD', favoriteId: 2, validFrom: at(from), validUntil: at(until) },
      { type: 'PERIOD', favoriteId: 1, validFrom: null, validUntil: at(from) },
      { type: 'PERIOD', favoriteId: 3, validFrom: at(until), validUntil: null }
    ])
  })
  it('allows deliberate gaps on either shrinking side but always moves a neighbor when growing into it', () => {
    expect(plan(11, 12, { movePrevious: false }).operations).toHaveLength(1)
    expect(plan(10, 11, { moveNext: false }).operations).toHaveLength(1)
    expect(plan(9, 12, { movePrevious: false }).operations).toHaveLength(2)
    expect(plan(10, 13, { moveNext: false }).operations).toHaveLength(2)
  })
  it('refuses clearing either shared bound or emptying a neighbor', () => {
    expect(plan(10, 12, { validFrom: null }).errors.validFrom.key).toBe('sharedClear')
    expect(plan(10, 12, { validUntil: null }).errors.validUntil.key).toBe('sharedClear')
    const bounded = [{ ...rows[0], validFrom: at(8) }, rows[1], { ...rows[2], validUntil: at(15) }]
    expect(planPeriodEdit(rows[1], bounded, { validFrom: at(8), validUntil: at(15) }).errors)
      .toMatchObject({ validFrom: { key: 'emptyNeighbor' }, validUntil: { key: 'emptyNeighbor' } })
  })
  it('never closes pre-existing gaps and preserves untouched precise imported instants', () => {
    const isolated = { ...rows[1], validFrom: '2026-11-01T10:30:00.123456Z' }
    const result = planPeriodEdit(isolated, [rows[0], isolated, rows[2]], { validFrom: isolated.validFrom, validUntil: at(11) })
    expect(result.operations[0].validFrom).toBe(isolated.validFrom)
    expect(result.operations.some(row => row.favoriteId === 1)).toBe(false)
  })
  it('lets an isolated bound become unbounded without inventing another change', () => {
    const isolated = { ...rows[1], validUntil: at(11) }
    expect(planPeriodEdit(isolated, [isolated], { validFrom: isolated.validFrom, validUntil: null }).operations)
      .toEqual([{ type: 'PERIOD', favoriteId: 2, validFrom: at(10), validUntil: null }])
  })
  it('does not close an imported submillisecond gap or round an exact nonempty period', () => {
    const before = { ...rows[0], validUntil: '2026-11-01T10:00:00.123455Z' }
    const selected = { ...rows[1], validFrom: '2026-11-01T10:00:00.123456Z', validUntil: '2026-11-01T10:00:00.123457Z' }
    const result = planPeriodEdit(selected, [before, selected], { validFrom: selected.validFrom, validUntil: selected.validUntil })
    expect(result.previous).toBeNull()
    expect(result.errors).toEqual({})
    expect(result.operations).toEqual([])
  })

})
