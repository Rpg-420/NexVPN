import { Globe, Palette, Sparkles, Volume2 } from 'lucide-react'
import { t, getLanguage } from '../../lib/i18n'
import { THEMES, type Theme } from '../../lib/theme'
import { sound } from '../../lib/sound'
import type { Settings } from '../../types'
import { Card } from '@/components/ui/card'
import { SettingRow, type UpdateSetting } from './SettingRow'

interface AppearanceTabProps {
  settings: Settings
  update: UpdateSetting
  query: string
  selectedTheme: Theme
  currentLang: string
  handleThemeSelect: (themeId: Theme) => void
}

export default function AppearanceTab({
  settings,
  update,
  query,
  selectedTheme,
  currentLang,
  handleThemeSelect,
}: AppearanceTabProps) {
  return (
    <div className="space-y-4">
      <div className="section">
        <div className="section-title">
          <Palette size={13} style={{ display: 'inline', marginInlineEnd: 6, color: 'var(--color-accent)' }} />
          {t('sec_appearance')}
        </div>
        <Card >
          <div style={{ padding: 0 }}>
            {/* Language Selector */}
            <SettingRow
              id="language-select-row"
              icon={<Globe size={16} />}
              label={t('language_label')}
              description={t('language_desc')}
              query={query}
              control={
                <select
                  id="language-select"
                  className="form-control"
                  style={{ width: '180px', fontSize: '13px' }}
                  value={getLanguage()}
                  onChange={e => update('language', e.target.value)}
                >
                  <option value="fa">{t('lang_fa')}</option>
                  <option value="en">{t('lang_en')}</option>
                </select>
              }
            />

            {/* Floating Mini-Widget Toggle */}
            <SettingRow
              id="show-mini-widget-row"
              icon={<Sparkles size={16} />}
              label={t('show_mini_widget_label')}
              description={t('show_mini_widget_desc')}
              query={query}
              control={
                <label className="toggle">
                  <input
                    type="checkbox"
                    checked={!!settings.show_mini_widget}
                    onChange={e => update('show_mini_widget', e.target.checked)}
                  />
                  <span className="toggle-slider" />
                </label>
              }
            />

            {/* Futuristic Audio Effects */}
            <SettingRow
              id="sound-effects-row"
              icon={<Volume2 size={16} />}
              label={t('sound_effects_label')}
              description={t('sound_effects_desc')}
              query={query}
              control={
                <label className="toggle">
                  <input
                    type="checkbox"
                    checked={settings.sound_effects_enabled !== false}
                    onChange={e => {
                      update('sound_effects_enabled', e.target.checked)
                      sound.setEnabled(e.target.checked)
                      if (e.target.checked) sound.playSuccess()
                    }}
                  />
                  <span className="toggle-slider" />
                </label>
              }
            />

            {/* 2026 Trend Themes Palette */}
            <div style={{ padding: '18px 20px', borderBottom: '1px solid var(--color-border)' }}>
              <div className="flex items-center gap-3 mb-3">
                <div style={{ color: 'var(--color-accent-light)' }}>
                  <Palette size={16} />
                </div>
                <div>
                  <div style={{ fontWeight: 600, fontSize: '13px', color: 'var(--color-text-primary)' }}>
                    {t('theme_label')}
                  </div>
                  <div className="text-xs text-muted-foreground" style={{ marginTop: '2px' }}>
                    {t('theme_desc')}
                  </div>
                </div>
              </div>

              <div className="grid grid-cols-2 md:grid-cols-4 gap-2.5 mt-3">
                {THEMES.map(th => {
                  const isSelected = selectedTheme === th.id
                  return (
                    <button
                      key={th.id}
                      type="button"
                      onClick={() => handleThemeSelect(th.id)}
                      className={`flex items-center gap-2.5 p-2.5 rounded-xl border text-start transition ${isSelected
                        ? 'border-primary bg-primary/15 shadow-sm'
                        : 'border-border bg-card/60 hover:border-border'
                        }`}
                      style={{
                        borderColor: isSelected ? 'var(--color-accent)' : undefined,
                        background: isSelected ? 'var(--color-bg-card-hover)' : undefined,
                      }}
                    >
                      <div
                        className="w-5 h-5 rounded-full border shadow-inner flex-shrink-0"
                        style={{
                          background: th.bgPreview,
                          borderColor: th.borderPreview,
                          boxShadow: `0 0 8px ${th.accentColor}40`,
                        }}
                      />
                      <div className="min-w-0">
                        <div className="text-xs font-bold truncate" style={{ color: 'var(--color-text-primary)' }}>
                          {currentLang === 'fa' ? th.nameFa : th.nameEn}
                        </div>
                        {isSelected && (
                          <div className="text-[10px] text-primary font-semibold" style={{ color: 'var(--color-accent-light)' }}>
                            ✓ Active
                          </div>
                        )}
                      </div>
                    </button>
                  )
                })}
              </div>
            </div>
          </div>
        </Card>
      </div>
    </div>
  )
}
