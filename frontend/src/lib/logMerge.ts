import type { LogEntry } from '../types'

export const logEntryKey = (e: LogEntry) => `${e.timestamp}|${e.level}|${e.source}|${e.message}`

/**
 * Merges a server snapshot into the live list without dropping entries the
 * push listener delivered in the meantime. The server entries come first (they
 * are authoritative and ordered), then any live entry not present in the
 * snapshot.
 */
export function mergeLogEntries(existing: LogEntry[], snapshot: LogEntry[]): LogEntry[] {
  const seen = new Set(snapshot.map(logEntryKey))
  const tail = existing.filter(e => !seen.has(logEntryKey(e)))
  const merged = [...snapshot, ...tail]
  if (merged.length > 1500) return merged.slice(-1200)
  return merged
}
