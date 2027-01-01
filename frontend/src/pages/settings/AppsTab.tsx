import { Layers, Plus, Split, X } from 'lucide-react'
import { t } from '../../lib/i18n'
import type { Settings } from '../../types'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { SettingRow, type UpdateSetting } from './SettingRow'

interface AppsTabProps {
  settings: Settings
  update: UpdateSetting
  query: string
  popularApps: { name: string; exe: string }[]
  toggleApp: (exe: string) => void
  newAppInput: string
  setNewAppInput: (value: string) => void
  addCustomApp: () => void
}

export default function AppsTab({
  settings,
  update,
  query,
  popularApps,
  toggleApp,
  newAppInput,
  setNewAppInput,
  addCustomApp,
}: AppsTabProps) {
  return (
    <div className="space-y-4">
      <div className="section">
        <div className="section-title">
          <Split size={13} style={{ display: 'inline', marginInlineEnd: 6, color: 'hsl(var(--info))' }} />
          {t('sec_split_tunneling')}
        </div>
        <Card >
          <div style={{ padding: 0 }}>
            <SettingRow
              id="app-routing-mode"
              icon={<Layers size={16} />}
              label={t('app_routing_label')}
              description={t('app_routing_desc')}
              query={query}
              control={
                <select
                  id="app-routing-select"
                  className="form-control"
                  style={{ width: '250px', fontSize: '12px' }}
                  value={settings.app_routing_mode || 'all'}
                  onChange={e => update('app_routing_mode', e.target.value)}
                >
                  <option value="all">{t('app_mode_all')}</option>
                  <option value="proxy_selected">{t('app_mode_proxy_selected')}</option>
                  <option value="bypass_selected">{t('app_mode_bypass_selected')}</option>
                </select>
              }
            />

            {settings.app_routing_mode !== 'all' && (
              <div style={{ padding: '16px 20px', borderBottom: '1px solid var(--color-border)' }}>
                <div className="text-xs font-semibold text-foreground mb-2">{t('popular_apps_title')}</div>
                <div className="flex flex-wrap gap-2 mb-3">
                  {popularApps.map(app => {
                    const isSelected = (settings.selected_apps || []).includes(app.exe)
                    return (
                      <button
                        key={app.exe}
                        type="button"
                        onClick={() => toggleApp(app.exe)}
                        className={`text-xs px-3 py-1.5 rounded-lg border font-medium transition ${isSelected
                          ? 'bg-info/20 border-primary text-primary'
                          : 'bg-card/80 border-border text-muted-foreground hover:text-foreground'
                          }`}
                      >
                        {isSelected ? '✓ ' : '+ '} {app.name}
                      </button>
                    )
                  })}
                </div>

                <div className="flex gap-2">
                  <input
                    type="text"
                    placeholder={t('custom_app_placeholder')}
                    className="form-control font-mono"
                    style={{ fontSize: '12px', flex: 1 }}
                    value={newAppInput}
                    onChange={e => setNewAppInput(e.target.value)}
                    onKeyDown={e => e.key === 'Enter' && addCustomApp()}
                  />
                  <Button variant="secondary" size="sm" type="button" onClick={addCustomApp}>
                    <Plus size={14} /> {t('add_app_btn')}
                  </Button>
                </div>

                {(settings.selected_apps || []).length > 0 && (
                  <div className="flex flex-wrap gap-1.5 mt-3">
                    {settings.selected_apps?.map(exe => (
                      <span
                        key={exe}
                        className="inline-flex items-center gap-1.5 bg-card text-foreground px-2.5 py-1 rounded-md text-xs font-mono border border-border"
                      >
                        {exe}
                        <X
                          size={12}
                          className="cursor-pointer hover:text-destructive"
                          onClick={() => toggleApp(exe)}
                        />
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        </Card>
      </div>
    </div>
  )
}
