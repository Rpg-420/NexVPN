import { useCallback, useEffect, useState } from 'react'
import {
  AlertTriangle,
  CheckCircle2,
  Globe,
  Power,
  Radio,
  RefreshCw,
  Trash2,
  Zap,
} from 'lucide-react'
import { api } from '../lib/api'
import { useCoreDownload } from '../lib/useCoreDownload'
import { t } from '../lib/i18n'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import type { ConnectionStatus, Profile } from '../types'

interface SlipstreamPageProps {
  status: ConnectionStatus
}

const STORAGE_KEY = 'nexvpn_slipstream_form'

interface SavedForm {
  domain: string
  resolver: string
  congestion: string
}

function readSavedForm(): SavedForm {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw) as Partial<SavedForm>
      return {
        domain: parsed.domain || '',
        resolver: parsed.resolver || '1.1.1.1:53',
        congestion: parsed.congestion === 'bbr' ? 'bbr' : 'dcubic',
      }
    }
  } catch {
    // Ignore corrupt storage; fall through to defaults.
  }
  return { domain: '', resolver: '1.1.1.1:53', congestion: 'dcubic' }
}

export default function SlipstreamPage({ status }: SlipstreamPageProps) {
  const initial = readSavedForm()
  const [domain, setDomain] = useState(initial.domain)
  const [resolver, setResolver] = useState(initial.resolver)
  const [congestion, setCongestion] = useState(initial.congestion)
  const [profiles, setProfiles] = useState<Profile[]>([])
  const [isConnecting, setIsConnecting] = useState(false)
  const [noticeMessage, setNoticeMessage] = useState<string | null>(null)
  const [updatingCore, setUpdatingCore] = useState(false)
  const {
    downloadProgress,
    setDownloadProgress,
    coreInstalled,
    checkCoreStatus,
  } = useCoreDownload('slipstream', 'slipstream')

  const isActive = status.state === 'connected' && status.protocol === 'slipstream'

  const loadProfiles = useCallback(async () => {
    try {
      const list = await api.getFullProfilesByCategory('slipstream')
      if (Array.isArray(list)) setProfiles(list)
    } catch (err) {
      console.error('Failed to load Slipstream profiles:', err)
    }
  }, [])

  useEffect(() => {
    void loadProfiles()
  }, [loadProfiles])

  useEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({ domain, resolver, congestion }))
    } catch {
      // Storage may be unavailable in private mode; the form still works.
    }
  }, [domain, resolver, congestion])

  const handleInstallCore = async () => {
    setUpdatingCore(true)
    setDownloadProgress({ percent: 1, speed: 0, status: 'Connecting...' })
    try {
      await api.updateCoreEngine('slipstream')
      await checkCoreStatus()
    } catch (err) {
      console.error('Failed to download Slipstream core:', err)
    } finally {
      setUpdatingCore(false)
      setDownloadProgress(null)
    }
  }

  const handleConnect = async () => {
    if (!domain.trim()) {
      setNoticeMessage(t('slipstream_domain_required'))
      return
    }
    setIsConnecting(true)
    setNoticeMessage(null)
    try {
      if (status.state === 'connected') {
        await api.disconnect()
      }
      await api.connectSlipstream(domain.trim(), resolver.trim(), congestion)
      await loadProfiles()
      setNoticeMessage(t('slipstream_connecting_notice'))
    } catch (err: unknown) {
      setNoticeMessage(err instanceof Error ? err.message : t('slipstream_connect_error'))
    } finally {
      setIsConnecting(false)
    }
  }

  const handleConnectSaved = async (profile: Profile) => {
    setIsConnecting(true)
    setNoticeMessage(null)
    try {
      if (status.state === 'connected') {
        await api.disconnect()
      }
      await api.connect(profile.id)
      setNoticeMessage(t('slipstream_connecting_notice'))
    } catch (err: unknown) {
      setNoticeMessage(err instanceof Error ? err.message : t('slipstream_connect_error'))
    } finally {
      setIsConnecting(false)
    }
  }

  const handleDeleteSaved = async (profile: Profile) => {
    try {
      await api.deleteProfile(profile.id)
      await loadProfiles()
    } catch (err) {
      console.error('Failed to delete Slipstream profile:', err)
    }
  }

  const handleDisconnect = async () => {
    try {
      await api.disconnect()
    } catch (err) {
      console.error(err)
    }
  }

  return (
    <div className="space-y-6 animate-fadeIn pb-12">
      <div className="page-header flex items-center justify-between flex-wrap gap-3">
        <div>
          <h1 className="page-title flex items-center gap-2">
            <Globe size={22} className="text-primary" />
            {t('slipstream_title')}
            <span className="rounded border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] font-medium text-muted-foreground">
              QUIC-over-DNS
            </span>
          </h1>
          <p className="page-subtitle">{t('slipstream_subtitle')}</p>
        </div>
        <div className="flex items-center gap-2 shrink-0">
          {isActive ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleDisconnect}
              className="border-destructive/30 text-destructive hover:bg-destructive/10 hover:text-destructive"
            >
              <Power className="h-4 w-4" />
              {t('disconnect')}
            </Button>
          ) : (
            <Button
              type="button"
              size="sm"
              onClick={handleConnect}
              disabled={isConnecting || !coreInstalled}
            >
              {isConnecting ? (
                <>
                  <RefreshCw className="h-4 w-4 animate-spin" />
                  {t('connecting')}
                </>
              ) : (
                <>
                  <Zap className="h-4 w-4" />
                  {t('connect')}
                </>
              )}
            </Button>
          )}
        </div>
      </div>

      {!coreInstalled && (
        <Alert variant="warning" className="flex flex-col items-start justify-between gap-4 sm:flex-row sm:items-center">
          <AlertTriangle className="text-warning" />
          <div className="w-full">
            <AlertTitle>{t('slipstream_core_missing_title')}</AlertTitle>
            <AlertDescription>{t('slipstream_core_missing_desc')}</AlertDescription>
          </div>
          <Button
            size="sm"
            onClick={handleInstallCore}
            disabled={updatingCore}
            className="shrink-0"
          >
            <RefreshCw className={cn('h-3.5 w-3.5', updatingCore && 'animate-spin')} />
            {updatingCore ? (downloadProgress?.status || t('slipstream_downloading')) : t('slipstream_download_btn')}
          </Button>
        </Alert>
      )}

      {updatingCore && downloadProgress && (
        <div className="animate-in fade-in space-y-2 rounded-lg border border-border bg-card p-4 duration-200">
          <div className="flex items-center justify-between text-xs">
            <span className="flex items-center gap-2 font-medium text-foreground">
              <RefreshCw className="h-3.5 w-3.5 animate-spin text-muted-foreground" />
              <span>
                {downloadProgress.status} ({downloadProgress.percent}%)
              </span>
            </span>
            {downloadProgress.speed > 0 && (
              <span className="font-mono text-[11px] text-muted-foreground">
                {(downloadProgress.speed / (1024 * 1024)).toFixed(2)} MB/s
              </span>
            )}
          </div>
          <Progress value={downloadProgress.percent} />
        </div>
      )}

      {noticeMessage && (
        <Alert variant="warning" className="animate-slideDown flex items-center gap-3">
          <AlertTriangle className="text-warning" />
          <span>{noticeMessage}</span>
        </Alert>
      )}

      {isActive && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4 rounded-xl border border-border bg-card p-5 shadow-xs">
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-muted">
              <CheckCircle2 className="h-5 w-5 text-muted-foreground" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{t('slipstream_status_label')}</div>
              <div className="text-sm font-semibold text-success">{t('slipstream_connected_desc')}</div>
            </div>
          </div>
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-muted">
              <Globe className="h-5 w-5 text-muted-foreground" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{t('slipstream_domain_label')}</div>
              <div className="text-sm font-semibold font-mono">{status.server || domain || '—'}</div>
            </div>
          </div>
          <div className="flex items-center gap-3">
            <div className="flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-muted">
              <Radio className="h-5 w-5 text-muted-foreground" />
            </div>
            <div>
              <div className="text-xs text-muted-foreground">{t('slipstream_resolver_label')}</div>
              <div className="text-sm font-semibold font-mono">{resolver || '—'}</div>
            </div>
          </div>
        </div>
      )}

      <Card className="p-5 space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="slipstream-domain">{t('slipstream_domain_label')}</Label>
          <Input
            id="slipstream-domain"
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            placeholder="t.example.com"
            className="font-mono"
          />
          <p className="text-xs text-muted-foreground">{t('slipstream_domain_hint')}</p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="slipstream-resolver">{t('slipstream_resolver_label')}</Label>
          <Input
            id="slipstream-resolver"
            value={resolver}
            onChange={(e) => setResolver(e.target.value)}
            placeholder="1.1.1.1:53, 8.8.8.8:53"
            className="font-mono"
          />
          <p className="text-xs text-muted-foreground">{t('slipstream_resolver_hint')}</p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="slipstream-congestion">{t('slipstream_congestion_label')}</Label>
          <select
            id="slipstream-congestion"
            className="form-control"
            style={{ width: '220px', fontSize: '13px' }}
            value={congestion}
            onChange={(e) => setCongestion(e.target.value)}
          >
            <option value="dcubic">dcubic (recursive resolvers)</option>
            <option value="bbr">bbr (authoritative / owned resolver)</option>
          </select>
        </div>
      </Card>

      {profiles.length > 0 && (
        <div className="space-y-2">
          <div className="text-sm font-semibold">{t('slipstream_saved_profiles')}</div>
          <div className="space-y-2">
            {profiles.map((profile) => {
              const activeThis = isActive && status.profile_id === profile.id
              return (
                <Card key={profile.id} className="flex items-center justify-between gap-3 p-3">
                  <div className="min-w-0">
                    <div className="text-sm font-medium truncate">{profile.name}</div>
                    <div className="text-xs text-muted-foreground font-mono truncate">
                      {profile.server}
                    </div>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <Button
                      type="button"
                      size="sm"
                      variant={activeThis ? 'outline' : 'default'}
                      onClick={() => (activeThis ? handleDisconnect() : handleConnectSaved(profile))}
                      disabled={isConnecting || !coreInstalled}
                    >
                      {activeThis ? t('disconnect') : t('connect')}
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => handleDeleteSaved(profile)}
                      aria-label={t('delete')}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </Card>
              )
            })}
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <Card className="p-4">
          <div className="text-sm font-semibold mb-1">{t('slipstream_feature_1_title')}</div>
          <p className="text-xs text-muted-foreground">{t('slipstream_feature_1_desc')}</p>
        </Card>
        <Card className="p-4">
          <div className="text-sm font-semibold mb-1">{t('slipstream_feature_2_title')}</div>
          <p className="text-xs text-muted-foreground">{t('slipstream_feature_2_desc')}</p>
        </Card>
        <Card className="p-4">
          <div className="text-sm font-semibold mb-1">{t('slipstream_feature_3_title')}</div>
          <p className="text-xs text-muted-foreground">{t('slipstream_feature_3_desc')}</p>
        </Card>
      </div>
    </div>
  )
}
