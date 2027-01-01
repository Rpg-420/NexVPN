import { api } from './api'
import { en } from './i18n/en'
import { fa } from './i18n/fa'

export type Language = 'en' | 'fa'

export const translations = { en, fa }

let currentLang: Language = 'fa'
const listeners: Array<(lang: Language) => void> = []

// applyLanguageDirection mirrors the language onto the document element.
// Deliberately separate from getLanguage: that function is called by t(), and
// t() runs several times per rendered element — writing two attributes on
// documentElement on every one of those calls forces a style recalculation each
// time, which is the whole reason this was moved out of the read path.
function applyLanguageDirection(lang: Language) {
  if (typeof document === 'undefined') return
  document.documentElement.setAttribute('lang', lang)
  document.documentElement.setAttribute('dir', lang === 'fa' ? 'rtl' : 'ltr')
}

// syncLanguageFromStorage resolves the language from storage and applies it.
// Runs once on module load, and again on every setLanguage.
function syncLanguageFromStorage(): Language {
  if (typeof window === 'undefined') return currentLang
  const saved = localStorage.getItem('nexvpn_lang') as Language
  currentLang = saved === 'fa' || saved === 'en' ? saved : 'fa'
  applyLanguageDirection(currentLang)
  return currentLang
}

/**
 * Returns the active language.
 *
 * This used to re-read localStorage and rewrite two attributes on
 * documentElement on every call. Because `t()` calls it — several times per
 * rendered element, several thousand times a second on a page like Settings —
 * that was both a storage read and a forced style recalculation per string.
 * The value is now resolved once at startup and on each setLanguage, so this is
 * a plain variable read.
 */
export function getLanguage(): Language {
  return currentLang
}

// Immediate initial sync
if (typeof window !== 'undefined') {
  syncLanguageFromStorage()
}

export function setLanguage(lang: Language) {
  currentLang = lang
  localStorage.setItem('nexvpn_lang', lang)
  applyLanguageDirection(lang)
  listeners.forEach(l => l(lang))
  api.setTrayLanguage(lang).catch(() => { })
}

export function t(key: keyof typeof translations['en'] | string, params?: Record<string, string | number>): string {
  const lang = getLanguage()
  let str = (translations[lang] as any)?.[key] || (translations['en'] as any)?.[key] || key
  if (params && typeof str === 'string') {
    Object.keys(params).forEach(p => {
      str = str.replace(new RegExp(`\\{${p}\\}`, 'g'), String(params[p]))
    })
  }
  return str
}

export function onLanguageChange(cb: (lang: Language) => void) {
  listeners.push(cb)
  return () => {
    const idx = listeners.indexOf(cb)
    if (idx !== -1) listeners.splice(idx, 1)
  }
}
