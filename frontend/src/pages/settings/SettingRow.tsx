import React from 'react'
import type { Settings } from '../../types'

export type UpdateSetting = <K extends keyof Settings>(key: K, value: Settings[K]) => void

/**
 * Lets every SettingRow report whether it currently matches the search query,
 * so the page can show a "no results" hint without duplicating the label text
 * in a separate registry.
 */
export const SettingMatchContext = React.createContext<((id: string, match: boolean) => void) | null>(null)

export function SettingRow({
  id,
  icon,
  label,
  description,
  control,
  query,
}: {
  id: string
  icon: React.ReactNode
  label: string
  description: string
  control: React.ReactNode
  /** When non-empty, the row is hidden unless label/description match. */
  query?: string
}) {
  const report = React.useContext(SettingMatchContext)
  const q = (query ?? '').trim().toLowerCase()
  const matches = !q || `${label} ${description}`.toLowerCase().includes(q)

  React.useEffect(() => {
    if (report) report(id, matches)
    return () => {
      if (report) report(id, false)
    }
  }, [report, id, matches])

  if (!matches) return null
  return (
    <div
      id={id}
      className="setting-row"
      style={{
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'space-between',
        padding: '18px 20px',
        borderBottom: '1px solid var(--color-border)',
        gap: '16px',
      }}
    >
      <div className="flex items-center gap-3">
        <div style={{ color: 'var(--color-accent-light)' }}>{icon}</div>
        <div>
          <div style={{ fontWeight: 600, fontSize: '13px', color: 'var(--color-text-primary)' }}>
            {label}
          </div>
          <div className="text-xs text-muted-foreground" style={{ marginTop: '2px' }}>
            {description}
          </div>
        </div>
      </div>
      <div>{control}</div>
    </div>
  )
}
