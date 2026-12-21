import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Globe, Image, ShieldCheck, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input, Textarea } from '@/components/ui/input'
import { Section } from '@/components/ui/page'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { api } from '@/lib/api'

interface GuestAccountStatus {
  account_id: string
  state: string
  proxy?: string
  proxy_source?: string
  context_window?: number
  models?: string[]
  pending?: number
  cooldown_until?: string
  cooldown_reason?: string
}

interface AccountsWithGuestsResponse {
  accounts: unknown[]
  guests?: GuestAccountStatus[]
}

interface ServiceConfigProxy {
  proxy: string
}

export interface ExtensionsConfig {
  guest_pool_size: number
  guest_routing_mode: 'fallback' | 'offload-cheap' | 'strict-signed-in'
  model_guest_routing?: Record<string, 'fallback' | 'offload-cheap' | 'strict-signed-in'>
  allow_model_downgrade: boolean
  strict_model: boolean
  alert_webhook_url: string
  alert_cooldown: string
  cookie_refresh_webhook_url?: string
  log_retention_days?: number
  default_image_response_format: 'b64_json' | 'url'
  media_host_enabled: boolean
  media_host_order: string
  imgbb_key_set: boolean
  freeimage_key_set: boolean
  active_guest_count: number
}

const extensionsKey = ['extensions'] as const

const routingDescriptions: Record<ExtensionsConfig['guest_routing_mode'], string> = {
  fallback: 'Use signed-in accounts first; fall back to guest sessions when signed-in accounts are unavailable.',
  'offload-cheap': 'Send compatible requests to idle guest sessions first to save paid/signed-in account quota.',
  'strict-signed-in': 'Never use guest sessions. Return an error if no signed-in account can handle the request.',
}

function useExtensions() {
  return useQuery({
    queryKey: extensionsKey,
    queryFn: () => api<ExtensionsConfig>('/api/extensions'),
  })
}

/**
 * GuestPoolCard lets users create, remove, and configure anonymous guest sessions
 * directly from the Import Account page with zero cookies required.
 */
interface BrowserLoginStatus {
  available: boolean
  active: boolean
  status: 'idle' | 'starting' | 'waiting' | 'done' | 'error'
  account_id?: string
  error?: string
  novnc_url: string
}

function BrowserLoginModal({
  accountId,
  defaultProxy,
  onClose,
}: {
  accountId: string
  defaultProxy?: string
  onClose: () => void
}) {
  const client = useQueryClient()
  const [proxy, setProxy] = useState(defaultProxy ?? '')
  const [started, setStarted] = useState(false)

  const statusQuery = useQuery({
    queryKey: ['browser-login-status'],
    queryFn: () => api<BrowserLoginStatus>('/api/browser-login/status'),
    refetchInterval: started ? 2000 : false,
  })

  const start = useMutation({
    mutationFn: () =>
      api<{ ok: boolean; status: string; novnc_url: string }>('/api/browser-login/start', {
        method: 'POST',
        json: { account_id: accountId, proxy: proxy.trim() },
      }),
    onSuccess: () => {
      setStarted(true)
      void statusQuery.refetch()
    },
    onError: (err: Error) => {
      toast({ tone: 'error', title: 'Could not start browser login', detail: err.message })
    },
  })

  const cancel = useMutation({
    mutationFn: () => api('/api/browser-login/cancel', { method: 'POST' }),
    onSettled: () => {
      setStarted(false)
      onClose()
    },
  })

  useEffect(() => {
    if (!started) return
    const s = statusQuery.data
    if (!s) return
    if (s.status === 'done') {
      void client.invalidateQueries({ queryKey: ['accounts'] })
      void client.invalidateQueries({ queryKey: ['accounts-with-guests'] })
      toast({
        tone: 'success',
        title: `Signed in again: ${s.account_id || accountId}`,
        detail: 'Cookies updated in place and temporary browser closed.',
      })
      onClose()
    } else if (s.status === 'error') {
      toast({ tone: 'error', title: 'Browser login stopped', detail: s.error || 'Unknown error' })
      onClose()
    }
  }, [started, statusQuery.data, client, accountId, onClose])

  if (!started) {
    return (
      <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
        <div className="w-full max-w-md rounded-lg border border-border bg-surface p-5 shadow-xl">
          <div className="mb-3 flex items-center justify-between">
            <h3 className="text-base font-semibold">Sign in again: {accountId}</h3>
            <button
              type="button"
              onClick={onClose}
              className="text-sm text-foreground-muted hover:text-foreground"
            >
              ✕
            </button>
          </div>
          <div className="mb-4 flex flex-col gap-1.5">
            <label className="text-xs font-medium text-foreground-muted">
              Account proxy (optional — leave blank to keep/use pool)
            </label>
            <Input
              value={proxy}
              onChange={(e) => setProxy(e.target.value)}
              placeholder="http://host:port or socks5://host:port (optional)"
              className="font-mono text-xs"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button variant="primary" loading={start.isPending} onClick={() => start.mutate()}>
              Start sign-in
            </Button>
          </div>
        </div>
      </div>
    )
  }

  return (
    <div className="fixed inset-0 z-50 flex flex-col bg-black">
      <div className="flex items-center justify-between border-b border-border bg-surface px-4 py-2.5">
        <div className="flex items-center gap-2 text-sm">
          <span className="size-2 animate-pulse rounded-full bg-success" />
          <span className="font-medium">Waiting for Google sign-in ({accountId})…</span>
        </div>
        <Button size="sm" variant="secondary" loading={cancel.isPending} onClick={() => cancel.mutate()}>
          Cancel
        </Button>
      </div>
      <iframe
        title="Google Re-login Browser"
        src={statusQuery.data?.novnc_url || '/api/browser-login/vnc/vnc.html?autoconnect=true&resize=scale&path=api/browser-login/vnc/websockify'}
        className="h-full w-full flex-1 border-0 bg-black"
      />
    </div>
  )
}

function BrowserLoginCard() {
  const client = useQueryClient()
  const [proxy, setProxy] = useState('')
  const [modalOpen, setModalOpen] = useState(false)
  const [setupOpen, setSetupOpen] = useState(false)

  const statusQuery = useQuery({
    queryKey: ['browser-login-status'],
    queryFn: () => api<BrowserLoginStatus>('/api/browser-login/status'),
    refetchInterval: modalOpen ? 2000 : false,
  })

  const start = useMutation({
    mutationFn: () =>
      api<{ ok: boolean; status: string; novnc_url: string }>('/api/browser-login/start', {
        method: 'POST',
        json: { proxy: proxy.trim() },
      }),
    onSuccess: () => {
      setSetupOpen(false)
      setModalOpen(true)
      void statusQuery.refetch()
    },
    onError: (err: Error) => {
      toast({ tone: 'error', title: 'Could not start browser login', detail: err.message })
    },
  })

  const cancel = useMutation({
    mutationFn: () => api('/api/browser-login/cancel', { method: 'POST' }),
    onSettled: () => {
      setModalOpen(false)
      void statusQuery.refetch()
    },
  })

  useEffect(() => {
    if (!modalOpen) return
    const s = statusQuery.data
    if (!s) return
    if (s.status === 'done') {
      setModalOpen(false)
      void client.invalidateQueries({ queryKey: ['accounts'] })
      void client.invalidateQueries({ queryKey: ['accounts-with-guests'] })
      toast({
        tone: 'success',
        title: `Signed in & saved account${s.account_id ? `: ${s.account_id}` : ''}`,
        detail: 'Temporary browser closed automatically to save RAM & CPU. Cookies will auto-rotate every 10 minutes.',
      })
    } else if (s.status === 'error') {
      setModalOpen(false)
      toast({ tone: 'error', title: 'Browser login stopped', detail: s.error || 'Unknown error' })
    }
  }, [modalOpen, statusQuery.data, client])

  return (
    <>
      <Section
        title="Sign in with browser (built-in noVNC)"
        description="Opens a temporary light browser right inside this page so you can sign in to Google Gemini easily. Cookies are saved & auto-rotated, and the browser shuts down immediately after login (0% idle CPU)."
      >
        <div className="flex flex-wrap items-center gap-2">
          <Button
            variant="primary"
            onClick={() => setSetupOpen(true)}
            disabled={statusQuery.data?.available === false}
          >
            Sign in with browser
          </Button>
          {statusQuery.data?.available === false && (
            <span className="text-xs text-foreground-muted">
              Available inside the updated Docker container (Xvfb + noVNC + Chromium).
            </span>
          )}
        </div>
      </Section>

      {setupOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4">
          <div className="w-full max-w-md rounded-lg border border-border bg-surface p-5 shadow-xl">
            <div className="mb-3 flex items-center justify-between">
              <h3 className="text-base font-semibold">Sign in with browser</h3>
              <button
                type="button"
                onClick={() => setSetupOpen(false)}
                className="text-sm text-foreground-muted hover:text-foreground"
              >
                ✕
              </button>
            </div>
            <div className="mb-4 flex flex-col gap-1.5">
              <label className="text-xs font-medium text-foreground-muted">
                Account proxy (optional — leave blank to use global proxy pool)
              </label>
              <Input
                value={proxy}
                onChange={(e) => setProxy(e.target.value)}
                placeholder="http://host:port or socks5://host:port (optional)"
                className="font-mono text-xs"
              />
            </div>
            <div className="flex justify-end gap-2">
              <Button variant="secondary" onClick={() => setSetupOpen(false)}>
                Cancel
              </Button>
              <Button variant="primary" loading={start.isPending} onClick={() => start.mutate()}>
                Start sign-in
              </Button>
            </div>
          </div>
        </div>
      )}

      {modalOpen && (
        <div className="fixed inset-0 z-50 flex flex-col bg-black">
          <div className="flex items-center justify-between border-b border-border bg-surface px-4 py-2.5">
            <div className="flex items-center gap-2 text-sm">
              <span className="size-2 animate-pulse rounded-full bg-success" />
              <span className="font-medium">Waiting for Google sign-in…</span>
              <span className="hidden text-xs text-foreground-muted sm:inline">
                Window closes automatically once Gemini loads.
              </span>
            </div>
            <Button size="sm" variant="secondary" loading={cancel.isPending} onClick={() => cancel.mutate()}>
              Cancel
            </Button>
          </div>
          <iframe
            title="Google Sign-in Browser"
            src={statusQuery.data?.novnc_url || '/api/browser-login/vnc/vnc.html?autoconnect=true&resize=scale&path=api/browser-login/vnc/websockify'}
            className="h-full w-full flex-1 border-0 bg-black"
          />
        </div>
      )}
    </>
  )
}

export function GuestPoolCard() {
  const client = useQueryClient()
  const query = useExtensions()
  const [size, setSize] = useState(1)
  const [mode, setMode] = useState<ExtensionsConfig['guest_routing_mode']>('fallback')

  useEffect(() => {
    if (query.data) {
      setSize(query.data.guest_pool_size)
      setMode(query.data.guest_routing_mode)
    }
  }, [query.data])

  const save = useMutation({
    mutationFn: (payload: Partial<ExtensionsConfig>) =>
      api<ExtensionsConfig>('/api/extensions', { method: 'PUT', json: payload }),
    onSuccess: (next) => {
      client.setQueryData(extensionsKey, next)
      void client.invalidateQueries({ queryKey: ['status'] })
      toast({ tone: 'success', title: `Guest pool updated (${next.guest_pool_size} sessions, ${next.guest_routing_mode})` })
    },
    onError: (err: Error) => {
      toast({ tone: 'error', title: 'Failed to update guest pool', detail: err.message })
    },
  })

  const data = query.data
  const origin = typeof window !== 'undefined' ? window.location.origin : 'https://your-domain.com'
  const macCmd1 = `/Applications/Google\\ Chrome.app/Contents/MacOS/Google\\ Chrome --remote-debugging-port=9222`
  const macCmd2 = `./gemini-web2api setup --cdp 127.0.0.1:9222 --remote ${origin}`

  const copyText = (text: string, label: string) => {
    void navigator.clipboard.writeText(text).then(() => {
      toast({ tone: 'success', title: `Copied ${label}` })
    })
  }

  return (
    <div className="flex flex-col gap-3">
      <BrowserLoginCard />
      <Section
        title="Easy sign-in guide (no technical setup required)"
        description="Pick the easiest way to add your Google Gemini account to this VPS — keeping the server ultra-light (~30 MB RAM, no heavy background browser)."
      >
        <div className="grid gap-3 md:grid-cols-2">
          <div className="rounded-md border border-border bg-surface p-3 text-xs">
            <div className="mb-1.5 font-semibold text-foreground">
              Method 1: Paste cookies (Recommended · 30 seconds)
            </div>
            <ol className="list-inside list-decimal space-y-1 text-foreground-muted">
              <li>Install the free <strong>Cookie-Editor</strong> Chrome extension.</li>
              <li>Open an <strong>Incognito</strong> window and sign in to <strong>gemini.google.com</strong>.</li>
              <li>Click Cookie-Editor → <strong>Export</strong> → <strong>Export as JSON</strong>.</li>
              <li>Paste it in the <strong>Import from cookie</strong> box below and click <strong>Import selected</strong>.</li>
              <li><strong>Close the Incognito window</strong> (do NOT click Sign out) so cookies last much longer.</li>
            </ol>
          </div>
          <div className="rounded-md border border-border bg-surface p-3 text-xs">
            <div className="mb-1.5 font-semibold text-foreground">
              Method 2: Sign in from MacBook Chrome (1-click copy)
            </div>
            <p className="mb-2 text-foreground-muted">
              Direct Chrome decryption is Windows-only, so on macOS just copy these 2 commands into Terminal:
            </p>
            <div className="mb-1.5 flex items-center gap-1.5">
              <code className="min-w-0 flex-1 overflow-x-auto rounded border border-border px-2 py-1 font-mono text-[11px] whitespace-nowrap">
                {macCmd1}
              </code>
              <Button size="sm" variant="secondary" onClick={() => copyText(macCmd1, 'Step 1 command')}>
                Copy
              </Button>
            </div>
            <div className="flex items-center gap-1.5">
              <code className="min-w-0 flex-1 overflow-x-auto rounded border border-border px-2 py-1 font-mono text-[11px] whitespace-nowrap">
                {macCmd2}
              </code>
              <Button size="sm" variant="secondary" onClick={() => copyText(macCmd2, 'Step 2 command')}>
                Copy
              </Button>
            </div>
          </div>
        </div>
      </Section>

      <Section
        title="Guest accounts (no login required)"
      description="Create automatic anonymous Gemini Web sessions for extra free capacity without cookies. Smaller credit limit and fewer models than signed-in accounts."
    >
      <div className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-sm">
            <Users className="size-4 text-foreground-muted" />
            <span>Active guest sessions:</span>
            <Badge tone={data && data.active_guest_count > 0 ? 'success' : 'neutral'}>
              {data ? data.active_guest_count : '…'} running
            </Badge>
          </div>
          <div className="flex items-center gap-2">
            <Button
              variant="secondary"
              disabled={size <= 0 || save.isPending}
              onClick={() => {
                const next = Math.max(0, size - 1)
                setSize(next)
                save.mutate({ guest_pool_size: next })
              }}
            >
              - Remove guest
            </Button>
            <span className="min-w-8 text-center font-mono text-sm">{size}</span>
            <Button
              variant="primary"
              disabled={size >= 10 || save.isPending}
              onClick={() => {
                const next = Math.min(10, size + 1)
                setSize(next)
                save.mutate({ guest_pool_size: next })
              }}
            >
              + Add guest
            </Button>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <span className="text-xs font-medium text-foreground-muted">Routing strategy</span>
          <div className="grid gap-2 sm:grid-cols-3">
            {(['fallback', 'offload-cheap', 'strict-signed-in'] as const).map((option) => (
              <button
                key={option}
                type="button"
                onClick={() => {
                  setMode(option)
                  save.mutate({ guest_routing_mode: option })
                }}
                className={`rounded-md border p-3 text-left text-xs transition ${
                  mode === option
                    ? 'border-primary bg-primary/10 text-foreground'
                    : 'border-border bg-surface text-foreground-muted hover:bg-hover'
                }`}
              >
                <div className="mb-1 font-mono font-medium text-foreground">{option}</div>
                <div>{routingDescriptions[option]}</div>
              </button>
            ))}
          </div>
        </div>
      </div>
      </Section>
    </div>
  )
}

/**
 * ExtensionsSettingsCard exposes model quality protection, external media hosting
 * (tmpfiles.org -> ImgBB -> FreeImage), and n8n webhook alerts on the Settings page.
 */
export function ExtensionsSettingsCard() {
  const client = useQueryClient()
  const query = useExtensions()
  const [form, setForm] = useState({
    guest_pool_size: 1,
    guest_routing_mode: 'fallback' as ExtensionsConfig['guest_routing_mode'],
    allow_model_downgrade: false,
    strict_model: true,
    alert_webhook_url: '',
    alert_cooldown: '30m',
    cookie_refresh_webhook_url: '',
    log_retention_days: 30,
    default_image_response_format: 'b64_json' as 'b64_json' | 'url',
    media_host_enabled: true,
    media_host_order: 'tmpfiles,imgbb,freeimage',
    imgbb_api_key: '',
    freeimage_api_key: '',
  })

  useEffect(() => {
    if (query.data) {
      setForm((prev) => ({
        ...prev,
        guest_pool_size: query.data.guest_pool_size,
        guest_routing_mode: query.data.guest_routing_mode,
        allow_model_downgrade: query.data.allow_model_downgrade,
        strict_model: query.data.strict_model,
        alert_webhook_url: query.data.alert_webhook_url,
        alert_cooldown: query.data.alert_cooldown,
        cookie_refresh_webhook_url: query.data.cookie_refresh_webhook_url ?? '',
        log_retention_days: query.data.log_retention_days ?? 30,
        default_image_response_format: query.data.default_image_response_format,
        media_host_enabled: query.data.media_host_enabled,
        media_host_order: query.data.media_host_order,
      }))
    }
  }, [query.data])

  const save = useMutation({
    mutationFn: () => {
      const payload: Record<string, unknown> = {
        guest_pool_size: form.guest_pool_size,
        guest_routing_mode: form.guest_routing_mode,
        allow_model_downgrade: form.allow_model_downgrade,
        strict_model: form.strict_model,
        alert_webhook_url: form.alert_webhook_url,
        alert_cooldown: form.alert_cooldown,
        cookie_refresh_webhook_url: form.cookie_refresh_webhook_url,
        log_retention_days: form.log_retention_days,
        default_image_response_format: form.default_image_response_format,
        media_host_enabled: form.media_host_enabled,
        media_host_order: form.media_host_order,
      }
      if (form.imgbb_api_key.trim() !== '') payload.imgbb_api_key = form.imgbb_api_key.trim()
      if (form.freeimage_api_key.trim() !== '') payload.freeimage_api_key = form.freeimage_api_key.trim()
      return api<ExtensionsConfig>('/api/extensions', { method: 'PUT', json: payload })
    },
    onSuccess: (next) => {
      client.setQueryData(extensionsKey, next)
      setForm((prev) => ({ ...prev, imgbb_api_key: '', freeimage_api_key: '' }))
      toast({ tone: 'success', title: 'Smart features & alerts saved to .env' })
    },
    onError: (err: Error) => {
      toast({ tone: 'error', title: 'Save failed', detail: err.message })
    },
  })

  const testWebhook = useMutation({
    mutationFn: () => api<{ ok: boolean; message: string }>('/api/extensions/webhook/test', { method: 'POST' }),
    onSuccess: (res) => toast({ tone: 'success', title: res.message }),
    onError: (err: Error) => toast({ tone: 'error', title: 'Webhook test failed', detail: err.message }),
  })

  const clearLogs = useMutation({
    mutationFn: (days: number) =>
      api<{ ok: boolean; deleted_rows: number }>('/api/storage/clear-logs', {
        method: 'POST',
        json: { days },
      }),
    onSuccess: (res, days) => {
      void client.invalidateQueries({ queryKey: ['model-account-stats'] })
      toast({
        tone: 'success',
        title:
          days === 0
            ? `Cleared all logs (${res.deleted_rows} rows removed)`
            : `Pruned logs older than ${days} days (${res.deleted_rows} rows removed)`,
      })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Failed to clear logs', detail: err.message }),
  })

  if (!query.data) return null

  return (
    <div className="mt-4 flex flex-col gap-3">
      <Section
        title="Model quality protection"
        description="Prevent silent downgrades to weaker models so every task gets the exact quality you requested."
      >
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-center gap-2">
              <ShieldCheck className="size-4 text-foreground-muted" />
              <div>
                <div className="text-sm font-medium">Allow model downgrade</div>
                <div className="text-xs text-foreground-muted">
                  Keep OFF (recommended) to reject responses if Gemini silently switches to a different/lower model.
                </div>
              </div>
            </div>
            <Switch
              checked={form.allow_model_downgrade}
              onCheckedChange={(checked) => setForm((f) => ({ ...f, allow_model_downgrade: checked }))}
            />
          </div>
          <div className="flex items-center justify-between gap-4 border-t border-border pt-3">
            <div>
              <div className="text-sm font-medium">Guest pool routing</div>
              <div className="text-xs text-foreground-muted">
                {routingDescriptions[form.guest_routing_mode]}
              </div>
            </div>
            <select
              value={form.guest_routing_mode}
              onChange={(e) =>
                setForm((f) => ({
                  ...f,
                  guest_routing_mode: e.target.value as ExtensionsConfig['guest_routing_mode'],
                }))
              }
              className="rounded-md border border-border bg-surface px-3 py-1.5 text-sm"
            >
              <option value="fallback">fallback</option>
              <option value="offload-cheap">offload-cheap</option>
              <option value="strict-signed-in">strict-signed-in</option>
            </select>
          </div>
        </div>
      </Section>

      <Section
        title="External media hosting (images & videos)"
        description="Upload generated media to tmpfiles.org first, then fallback to ImgBB and FreeImage when URL output is selected."
      >
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-center gap-2">
              <Image className="size-4 text-foreground-muted" />
              <div>
                <div className="text-sm font-medium">Enable external media hosting</div>
                <div className="text-xs text-foreground-muted">
                  Applies to images with response_format="url" and videos with ?host=true.
                </div>
              </div>
            </div>
            <Switch
              checked={form.media_host_enabled}
              onCheckedChange={(checked) => setForm((f) => ({ ...f, media_host_enabled: checked }))}
            />
          </div>

          <div className="grid gap-3 border-t border-border pt-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs font-medium text-foreground-muted">
                Default image output format
              </label>
              <select
                value={form.default_image_response_format}
                onChange={(e) =>
                  setForm((f) => ({
                    ...f,
                    default_image_response_format: e.target.value as 'b64_json' | 'url',
                  }))
                }
                className="w-full rounded-md border border-border bg-surface px-3 py-1.5 text-sm"
              >
                <option value="b64_json">base64 (b64_json)</option>
                <option value="url">Public URL (tmpfiles → ImgBB → FreeImage)</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-foreground-muted">Fallback host order</label>
              <Input
                value={form.media_host_order}
                onChange={(e) => setForm((f) => ({ ...f, media_host_order: e.target.value }))}
                placeholder="tmpfiles,imgbb,freeimage"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-foreground-muted">
                ImgBB API Key {query.data.imgbb_key_set && <span className="text-success">(saved)</span>}
              </label>
              <Input
                type="password"
                value={form.imgbb_api_key}
                onChange={(e) => setForm((f) => ({ ...f, imgbb_api_key: e.target.value }))}
                placeholder={query.data.imgbb_key_set ? 'Leave blank to keep existing key' : 'Optional fallback'}
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-foreground-muted">
                FreeImage API Key {query.data.freeimage_key_set && <span className="text-success">(saved)</span>}
              </label>
              <Input
                type="password"
                value={form.freeimage_api_key}
                onChange={(e) => setForm((f) => ({ ...f, freeimage_api_key: e.target.value }))}
                placeholder={query.data.freeimage_key_set ? 'Leave blank to keep existing key' : 'Optional fallback'}
              />
            </div>
          </div>
        </div>
      </Section>

      <Section
        title="n8n Alert Webhook"
        description="Send cookie expiry, CAPTCHA, and silent model-downgrade alerts to n8n (connect Telegram, Discord, or Email there)."
      >
        <div className="grid gap-3 sm:grid-cols-[1fr_140px]">
          <div>
            <label className="mb-1 flex items-center gap-1.5 text-xs font-medium text-foreground-muted">
              <Bell className="size-3.5" /> Webhook URL
            </label>
            <Input
              value={form.alert_webhook_url}
              onChange={(e) => setForm((f) => ({ ...f, alert_webhook_url: e.target.value }))}
              placeholder="https://n8n.yourdomain.com/webhook/gemini-alerts"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-foreground-muted">Alert cooldown</label>
            <Input
              value={form.alert_cooldown}
              onChange={(e) => setForm((f) => ({ ...f, alert_cooldown: e.target.value }))}
              placeholder="30m"
            />
          </div>
        </div>
        <div className="mt-3">
          <label className="mb-1 block text-xs font-medium text-foreground-muted">
            Auto-refresh webhook URL (optional, no n8n required — triggered automatically on signed_out)
          </label>
          <Input
            value={form.cookie_refresh_webhook_url}
            onChange={(e) => setForm((f) => ({ ...f, cookie_refresh_webhook_url: e.target.value }))}
            placeholder="http://camoufox-refresher:8088"
          />
        </div>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button variant="primary" loading={save.isPending} onClick={() => save.mutate()}>
            Save smart features
          </Button>
          <Button
            variant="secondary"
            loading={testWebhook.isPending}
            disabled={!query.data.alert_webhook_url}
            onClick={() => testWebhook.mutate()}
          >
            Test webhook
          </Button>
        </div>
      </Section>

      <Section
        title="Log & storage retention"
        description="Control how many days of request logs and usage history are kept in SQLite, and clear old logs anytime to save VPS disk space."
      >
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <label className="mb-1 block text-xs font-medium text-foreground-muted">
              Keep logs for
            </label>
            <select
              value={form.log_retention_days}
              onChange={(e) => setForm((f) => ({ ...f, log_retention_days: Number(e.target.value) }))}
              className="rounded-md border border-border bg-surface px-3 py-1.5 text-sm"
            >
              <option value={3}>Last 3 days</option>
              <option value={7}>Last 7 days</option>
              <option value={14}>Last 14 days</option>
              <option value={30}>Last 30 days</option>
              <option value={90}>Last 90 days</option>
            </select>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="secondary"
              loading={clearLogs.isPending}
              onClick={() => clearLogs.mutate(form.log_retention_days)}
            >
              Prune older than {form.log_retention_days}d
            </Button>
            <Button
              size="sm"
              variant="secondary"
              loading={clearLogs.isPending}
              onClick={() => clearLogs.mutate(0)}
            >
              Clear all logs
            </Button>
          </div>
        </div>
      </Section>
    </div>
  )
}

interface UsageWindowInfo {
  used_ratio: number
  reset_at?: string
  remaining?: number
}

interface AccountUsageEntry {
  account_id: string
  state: string
  error?: string
  usage?: {
    tier?: string
    current?: UsageWindowInfo
    weekly?: UsageWindowInfo
    remaining_credits?: number
    fetched_at?: string
  }
}

interface PoolUsageResponse {
  accounts: AccountUsageEntry[]
}

/**
 * GuestAndProxyOverview displays the active guest pool sessions and a global proxy pool
 * editor directly on the All Accounts page so users can see total capacity at a glance
 * and assign proxies without hunting through nested settings tabs.
 */
export function GuestAndProxyOverview({ signedInCount }: { signedInCount: number }) {
  const client = useQueryClient()
  const extQuery = useExtensions()
  const accountsQuery = useQuery({
    queryKey: ['accounts-with-guests'],
    queryFn: () => api<AccountsWithGuestsResponse>('/api/accounts'),
    refetchInterval: 5000,
  })
  const usageQuery = useQuery({
    queryKey: ['accounts-usage-panel'],
    queryFn: () => api<PoolUsageResponse>('/api/accounts/usage'),
    refetchInterval: 30000,
  })
  const refreshUsage = useMutation({
    mutationFn: () => api<PoolUsageResponse>('/api/accounts/usage?refresh=true'),
    onSuccess: (data) => {
      client.setQueryData(['accounts-usage-panel'], data)
      void client.invalidateQueries({ queryKey: ['accounts'] })
      toast({ tone: 'success', title: 'Refreshed official Gemini quotas for all accounts' })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Quota refresh failed', detail: err.message }),
  })
  const configQuery = useQuery({
    queryKey: ['config'],
    queryFn: () => api<ServiceConfigProxy>('/api/config'),
  })

  const [proxyText, setProxyText] = useState('')
  const [proxyDirty, setProxyDirty] = useState(false)
  const [reloginAccount, setReloginAccount] = useState<string | null>(null)

  useEffect(() => {
    if (configQuery.data && !proxyDirty) {
      setProxyText(
        configQuery.data.proxy
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
          .join('\n'),
      )
    }
  }, [configQuery.data, proxyDirty])

  const updateExt = useMutation({
    mutationFn: (payload: Partial<ExtensionsConfig>) =>
      api<ExtensionsConfig>('/api/extensions', { method: 'PUT', json: payload }),
    onSuccess: (next) => {
      client.setQueryData(extensionsKey, next)
      void client.invalidateQueries({ queryKey: ['accounts-with-guests'] })
      toast({ tone: 'success', title: `Guest pool set to ${next.guest_pool_size} (${next.guest_routing_mode})` })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Update failed', detail: err.message }),
  })

  const saveProxyPool = useMutation({
    mutationFn: () => {
      const joined = proxyText
        .split(/\r?\n|,/)
        .map((s) => s.trim())
        .filter(Boolean)
        .join(',')
      return api<ServiceConfigProxy>('/api/config', { method: 'PUT', json: { proxy: joined } })
    },
    onSuccess: () => {
      setProxyDirty(false)
      void client.invalidateQueries({ queryKey: ['config'] })
      void client.invalidateQueries({ queryKey: ['accounts-with-guests'] })
      void client.invalidateQueries({ queryKey: ['proxies'] })
      toast({ tone: 'success', title: 'Global proxy pool saved & rebalancing accounts' })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Failed to save proxy pool', detail: err.message }),
  })

  const guests = accountsQuery.data?.guests ?? []
  const readyGuests = guests.filter((g) => g.state === 'ready').length
  const ext = extQuery.data
  const size = ext?.guest_pool_size ?? guests.length

  return (
    <div className="mb-4 flex flex-col gap-3">
      {/* Pool summary bar */}
      <div className="flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface px-4 py-3 text-sm">
        <span className="font-medium">Account pool summary:</span>
        <Badge tone="neutral">{signedInCount} signed-in</Badge>
        <Badge tone={readyGuests > 0 ? 'success' : 'warning'}>
          {readyGuests}/{guests.length} guest ready
        </Badge>
        {ext && (
          <>
            <Badge tone="neutral">Routing: {ext.guest_routing_mode}</Badge>
            <Badge tone={ext.allow_model_downgrade ? 'warning' : 'success'}>
              {ext.allow_model_downgrade ? 'Downgrade allowed' : 'Downgrade blocked'}
            </Badge>
          </>
        )}
        <Link
          to="/settings/service"
          className="ml-auto text-xs font-medium text-primary hover:underline"
        >
          Open all settings →
        </Link>
      </div>

      {/* Guest sessions table */}
      <Section
        title="Guest sessions (anonymous pool)"
        description="Automatically created signed-out sessions with no cookies required. Each guest session is distributed across your proxy pool."
      >
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs text-foreground-muted">
            <Users className="size-4" />
            <span>
              Target pool size: <strong className="text-foreground">{size}</strong>
            </span>
          </div>
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant="secondary"
              disabled={size <= 0 || updateExt.isPending}
              onClick={() => updateExt.mutate({ guest_pool_size: Math.max(0, size - 1) })}
            >
              - Remove guest
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={size >= 10 || updateExt.isPending}
              onClick={() => updateExt.mutate({ guest_pool_size: Math.min(10, size + 1) })}
            >
              + Add guest
            </Button>
          </div>
        </div>
        {guests.length === 0 ? (
          <p className="text-xs text-foreground-muted">No guest sessions active. Click &ldquo;+ Add guest&rdquo; to enable anonymous capacity.</p>
        ) : (
          <div className="overflow-x-auto rounded-md border border-border">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border bg-surface/60 text-foreground-muted">
                <tr>
                  <th className="px-3 py-2 font-medium">ID</th>
                  <th className="px-3 py-2 font-medium">State</th>
                  <th className="px-3 py-2 font-medium">Models</th>
                  <th className="px-3 py-2 font-medium">Context</th>
                  <th className="px-3 py-2 font-medium">Pending</th>
                  <th className="px-3 py-2 font-medium">Proxy</th>
                </tr>
              </thead>
              <tbody>
                {guests.map((g) => (
                  <tr key={g.account_id} className="border-b border-border last:border-b-0">
                    <td className="px-3 py-2 font-mono font-medium">{g.account_id}</td>
                    <td className="px-3 py-2">
                      <Badge tone={g.state === 'ready' ? 'success' : g.state === 'cooldown' ? 'warning' : 'danger'}>
                        {g.state}
                      </Badge>
                    </td>
                    <td className="px-3 py-2 font-mono text-foreground-muted">
                      {(g.models ?? []).join(', ') || '—'}
                    </td>
                    <td className="px-3 py-2 tabular-nums">
                      {g.context_window ? g.context_window.toLocaleString() : '—'}
                    </td>
                    <td className="px-3 py-2 tabular-nums">{g.pending ?? 0}</td>
                    <td className="px-3 py-2 font-mono text-foreground-muted">
                      {g.proxy || g.proxy_source || 'direct'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Section>

      {/* Account usage limits & reset times */}
      {signedInCount > 0 && (
        <Section
          title="Account usage limits & reset times"
          description="Live 5-hour and weekly quota usage from Gemini Web (jSf9Qc) with exact reset times to help plan rotation and cooldowns."
        >
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs text-foreground-muted">
              Click refresh to fetch the latest official quota directly from Google.
            </span>
            <Button
              size="sm"
              variant="secondary"
              loading={refreshUsage.isPending}
              onClick={() => refreshUsage.mutate()}
            >
              Refresh all quotas
            </Button>
          </div>
          {(usageQuery.data?.accounts ?? []).length === 0 ? (
            <p className="text-xs text-foreground-muted">No quota data yet. Click &ldquo;Refresh all quotas&rdquo; above.</p>
          ) : (
            <div className="overflow-x-auto rounded-md border border-border">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-border bg-surface/60 text-foreground-muted">
                  <tr>
                    <th className="px-3 py-2 font-medium">Account</th>
                    <th className="px-3 py-2 font-medium">Tier</th>
                    <th className="px-3 py-2 font-medium">5-hour limit</th>
                    <th className="px-3 py-2 font-medium">Weekly limit</th>
                    <th className="px-3 py-2 text-right font-medium">Credits</th>
                    <th className="px-3 py-2 text-right font-medium">Action</th>
                  </tr>
                </thead>
                <tbody>
                  {(usageQuery.data?.accounts ?? []).map((entry) => {
                    const fmtWin = (w?: UsageWindowInfo) => {
                      if (!w) return <span className="text-foreground-muted">—</span>
                      const pct = Math.round(w.used_ratio * 100)
                      const reset = w.reset_at ? new Date(w.reset_at).toLocaleString() : ''
                      const tone = pct >= 90 ? 'danger' : pct >= 70 ? 'warning' : 'success'
                      return (
                        <div className="flex flex-col gap-0.5">
                          <div className="flex items-center gap-1.5">
                            <Badge tone={tone}>{pct}% used</Badge>
                            {w.remaining !== undefined && (
                              <span className="text-foreground-muted">({w.remaining} left)</span>
                            )}
                          </div>
                          {reset && (
                            <span className="text-[11px] text-foreground-muted">Resets: {reset}</span>
                          )}
                        </div>
                      )
                    }
                    return (
                      <tr key={entry.account_id} className="border-b border-border last:border-b-0">
                        <td className="px-3 py-2 font-mono font-medium">{entry.account_id}</td>
                        <td className="px-3 py-2">{entry.usage?.tier || '—'}</td>
                        <td className="px-3 py-2">
                          {entry.error ? (
                            <span className="text-danger">{entry.error}</span>
                          ) : (
                            fmtWin(entry.usage?.current)
                          )}
                        </td>
                        <td className="px-3 py-2">{fmtWin(entry.usage?.weekly)}</td>
                        <td className="px-3 py-2 text-right font-mono tabular-nums">
                          {entry.usage?.remaining_credits !== undefined
                            ? entry.usage.remaining_credits
                            : '—'}
                        </td>
                        <td className="px-3 py-2 text-right">
                          <Button
                            size="sm"
                            variant={entry.state === 'auth_required' ? 'primary' : 'secondary'}
                            onClick={() => setReloginAccount(entry.account_id)}
                          >
                            Sign in again
                          </Button>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Section>
      )}
      {reloginAccount && (
        <BrowserLoginModal
          accountId={reloginAccount}
          onClose={() => setReloginAccount(null)}
        />
      )}

      {/* Global proxy pool quick editor */}
      <Section
        title="Global proxy pool"
        description="Paste one proxy per line (e.g. from VPN_Proxy_Manager ports 21080–21120). All signed-in accounts without a fixed proxy and all guest sessions share this pool automatically."
      >
        <div className="flex flex-col gap-2">
          <div className="flex items-center gap-1.5 text-xs text-foreground-muted">
            <Globe className="size-3.5" />
            <span>Supports http://, https://, socks4://, and socks5:// (optional user:pass@)</span>
          </div>
          <Textarea
            rows={3}
            value={proxyText}
            onChange={(e) => {
              setProxyText(e.target.value)
              setProxyDirty(true)
            }}
            placeholder={'http://vpn-proxy-manager:21080\nhttp://vpn-proxy-manager:21081'}
            className="font-mono text-xs"
          />
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant="primary"
              loading={saveProxyPool.isPending}
              disabled={!proxyDirty}
              onClick={() => saveProxyPool.mutate()}
            >
              Save proxy pool
            </Button>
            <span className="text-xs text-foreground-muted">
              To assign a proxy to a single signed-in account, select it in the table below and click <strong>Set proxy</strong>.
            </span>
          </div>
        </div>
      </Section>
    </div>
  )
}

/**
 * PerModelGuestRoutingCard lets users assign fallback, offload-cheap, or strict-signed-in
 * independently per model ID (e.g. gemini-4-hydrogen -> fallback, gemini-4-carbon -> strict-signed-in).
 */
export function PerModelGuestRoutingCard({ modelIds }: { modelIds: string[] }) {
  const client = useQueryClient()
  const extQuery = useExtensions()
  const [customModel, setCustomModel] = useState('')
  const [customMode, setCustomMode] = useState<'fallback' | 'offload-cheap' | 'strict-signed-in'>('strict-signed-in')

  const save = useMutation({
    mutationFn: (nextMap: Record<string, string>) =>
      api<ExtensionsConfig>('/api/extensions', {
        method: 'PUT',
        json: { model_guest_routing: nextMap },
      }),
    onSuccess: (next) => {
      client.setQueryData(extensionsKey, next)
      toast({ tone: 'success', title: 'Per-model guest routing saved to .env' })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Save failed', detail: err.message }),
  })

  const ext = extQuery.data
  if (!ext) return null
  const overrides = ext.model_guest_routing ?? {}
  const allIds = Array.from(new Set([...modelIds, ...Object.keys(overrides)])).sort()

  const setModelRule = (id: string, value: string) => {
    const nextMap: Record<string, string> = { ...overrides }
    if (value === 'default' || value === '') {
      delete nextMap[id]
    } else {
      nextMap[id] = value
    }
    save.mutate(nextMap)
  }

  return (
    <div className="mt-4">
      <Section
        title="Per-model guest routing rules"
        description={`Override the global routing mode (${ext.guest_routing_mode}) for specific models. Use "strict-signed-in" on critical models to always return the real error instead of falling back to guest.`}
      >
        <div className="flex flex-col gap-3">
          {allIds.length > 0 && (
            <div className="overflow-x-auto rounded-md border border-border">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-border bg-surface/60 text-foreground-muted">
                  <tr>
                  <th className="px-3 py-2 font-medium">Model ID</th>
                  <th className="px-3 py-2 font-medium">Routing mode</th>
                  <th className="px-3 py-2 font-medium">Effective behavior</th>
                  <th className="px-3 py-2 text-right font-medium">Action</th>
                </tr>
              </thead>
              <tbody>
                {allIds.map((id) => {
                  const rule = overrides[id] ?? 'default'
                  const isCustom = rule !== 'default'
                  const effective = rule === 'default' ? ext.guest_routing_mode : rule
                  return (
                    <tr key={id} className="border-b border-border last:border-b-0">
                      <td className="px-3 py-2 font-mono font-medium">{id}</td>
                      <td className="px-3 py-2">
                        <select
                          value={rule}
                          disabled={save.isPending}
                          onChange={(e) => setModelRule(id, e.target.value)}
                          className="rounded-md border border-border bg-surface px-2 py-1 text-xs"
                        >
                          <option value="default">Inherit global ({ext.guest_routing_mode})</option>
                          <option value="fallback">fallback (signed-in → guest)</option>
                          <option value="offload-cheap">offload-cheap (guest → signed-in)</option>
                          <option value="strict-signed-in">strict-signed-in (never guest)</option>
                        </select>
                      </td>
                      <td className="px-3 py-2 text-foreground-muted">
                        <Badge
                          tone={
                            effective === 'strict-signed-in'
                              ? 'warning'
                              : effective === 'offload-cheap'
                                ? 'info'
                                : 'neutral'
                          }
                        >
                          {effective}
                        </Badge>
                      </td>
                      <td className="px-3 py-2 text-right">
                        {isCustom ? (
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={save.isPending}
                            onClick={() => setModelRule(id, 'default')}
                          >
                            Remove
                          </Button>
                        ) : (
                          <span className="text-foreground-muted">—</span>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}

        <div className="flex items-center gap-2 pt-1">
          <Input
            value={customModel}
            onChange={(e) => setCustomModel(e.target.value)}
            placeholder="Add model ID rule, e.g. gemini-4-carbon"
            className="min-w-0 flex-1 font-mono text-xs"
          />
          <select
            value={customMode}
            onChange={(e) =>
              setCustomMode(e.target.value as 'fallback' | 'offload-cheap' | 'strict-signed-in')
            }
            className="shrink-0 rounded-md border border-border bg-surface px-2.5 py-1.5 text-xs"
          >
            <option value="fallback">fallback</option>
            <option value="offload-cheap">offload-cheap</option>
            <option value="strict-signed-in">strict-signed-in</option>
          </select>
          <Button
            size="sm"
            variant="primary"
            className="shrink-0"
            disabled={!customModel.trim() || save.isPending}
            onClick={() => {
              const id = customModel.trim().toLowerCase()
              setModelRule(id, customMode)
              setCustomModel('')
            }}
          >
            + Add rule
          </Button>
        </div>
        </div>
      </Section>
    </div>
  )
}

interface ModelAccountStat {
  model: string
  account: string
  succeeded: number
  failed: number
  total: number
  last_at_ms: number
}

/**
 * ModelAccountCounterCard shows per-model & per-account (including guest sessions)
 * succeeded/failed request counts over 24h / 7d / 30d / all time with non-destructive reset.
 */
export function ModelAccountCounterCard() {
  const client = useQueryClient()
  const [range, setRange] = useState<'24h' | '7d' | '30d' | 'all'>('24h')

  const statsQuery = useQuery({
    queryKey: ['model-account-stats', range],
    queryFn: () =>
      api<{ range: string; stats: ModelAccountStat[] }>(`/api/stats/model-accounts?range=${range}`),
    refetchInterval: 5000,
  })

  const reset = useMutation({
    mutationFn: (payload: { model?: string; account?: string }) =>
      api<{ ok: boolean }>('/api/stats/model-accounts/reset', { method: 'POST', json: payload }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['model-account-stats'] })
      toast({ tone: 'success', title: 'Request counter reset (history logs preserved)' })
    },
    onError: (err: Error) => toast({ tone: 'error', title: 'Reset failed', detail: err.message }),
  })

  const stats = statsQuery.data?.stats ?? []

  return (
    <div className="mt-4">
      <Section
        title="Model & account request counters"
        description="Track successful and failed requests per model and per account (including guest sessions) over 24 hours, 7 days, 30 days, or all time. Resetting clears counters only — your request logs stay intact."
      >
        <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                ['24h', '1 day'],
                ['7d', '7 days'],
                ['30d', '30 days'],
                ['all', 'All time'],
              ] as const
            ).map(([key, label]) => (
              <Button
                key={key}
                size="sm"
                variant={range === key ? 'primary' : 'secondary'}
                onClick={() => setRange(key)}
              >
                {label}
              </Button>
            ))}
          </div>
          <Button
            size="sm"
            variant="secondary"
            disabled={stats.length === 0 || reset.isPending}
            onClick={() => reset.mutate({})}
          >
            Reset all counters
          </Button>
        </div>

        {stats.length === 0 ? (
          <p className="text-xs text-foreground-muted">
            No requests recorded in this window yet. Send a test request in the API playground to see live counts here.
          </p>
        ) : (
          <div className="overflow-x-auto rounded-md border border-border">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border bg-surface/60 text-foreground-muted">
                <tr>
                  <th className="px-3 py-2 font-medium">Model</th>
                  <th className="px-3 py-2 font-medium">Account</th>
                  <th className="px-3 py-2 text-right font-medium">Succeeded</th>
                  <th className="px-3 py-2 text-right font-medium">Failed</th>
                  <th className="px-3 py-2 text-right font-medium">Success rate</th>
                  <th className="px-3 py-2 font-medium">Last request</th>
                  <th className="px-3 py-2 text-right font-medium">Action</th>
                </tr>
              </thead>
              <tbody>
                {stats.map((row) => {
                  const isGuest = row.account === 'guest' || row.account.startsWith('guest-')
                  const rate = row.total > 0 ? Math.round((row.succeeded / row.total) * 100) : 0
                  return (
                    <tr
                      key={`${row.model}-${row.account}`}
                      className="border-b border-border last:border-b-0"
                    >
                      <td className="px-3 py-2 font-mono font-medium">{row.model}</td>
                      <td className="px-3 py-2">
                        <span className="inline-flex items-center gap-1.5 font-mono">
                          {row.account}
                          {isGuest && <Badge tone="neutral">guest</Badge>}
                        </span>
                      </td>
                      <td className="px-3 py-2 text-right font-mono tabular-nums text-success">
                        {row.succeeded}
                      </td>
                      <td className="px-3 py-2 text-right font-mono tabular-nums text-danger">
                        {row.failed}
                      </td>
                      <td className="px-3 py-2 text-right font-mono tabular-nums">{rate}%</td>
                      <td className="px-3 py-2 text-foreground-muted">
                        {row.last_at_ms ? new Date(row.last_at_ms).toLocaleString() : '—'}
                      </td>
                      <td className="px-3 py-2 text-right">
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={reset.isPending}
                          onClick={() => reset.mutate({ model: row.model, account: row.account })}
                        >
                          Reset
                        </Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Section>
    </div>
  )
}
