import { describe, expect, it } from 'vitest'
import { mergeLogEntries } from './logMerge'
import type { LogEntry } from '../types'

const entry = (message: string, timestamp = '2026-01-01T00:00:00Z'): LogEntry => ({
  timestamp,
  level: 'info',
  message,
  source: 'test',
})

describe('mergeLogEntries', () => {
  it('does not drop live entries missing from the polled snapshot', () => {
    const live = [entry('a'), entry('b')]
    const snapshot = [entry('a')]
    const merged = mergeLogEntries(live, snapshot)
    expect(merged.map(e => e.message)).toEqual(['a', 'b'])
  })

  it('de-duplicates entries present in both sources', () => {
    const shared = entry('same')
    const merged = mergeLogEntries([shared], [shared])
    expect(merged).toHaveLength(1)
  })

  it('keeps server order and caps very long lists', () => {
    const snapshot = Array.from({ length: 1500 }, (_, i) => entry(`s${i}`))
    const live = Array.from({ length: 100 }, (_, i) => entry(`l${i}`))
    const merged = mergeLogEntries(live, snapshot)
    expect(merged.length).toBeLessThanOrEqual(1200)
    expect(merged[merged.length - 1].message).toBe('l99')
  })
})
