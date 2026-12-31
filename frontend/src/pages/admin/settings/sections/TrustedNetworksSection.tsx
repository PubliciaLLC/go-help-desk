import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getSettingsPolicy } from '@/api/settingsPolicy'
import { Section } from '@/components/admin/Section'
import { StepUpLock } from '@/pages/admin/settings/primitives'
import type { SettingsDraft } from '@/pages/admin/settings/useSettingsDraft'

const KEY = 'trusted_networks'

export function TrustedNetworksSection({ draft }: { draft: SettingsDraft }) {
  const { strArr, setStrArr } = draft
  const stored = strArr(KEY).join('\n')
  const [text, setText] = useState(stored)
  useEffect(() => { setText(stored) }, [stored])
  const policy = useQuery({
    queryKey: ['admin', 'settings', 'policy'], queryFn: getSettingsPolicy, staleTime: Infinity, retry: false,
  })
  const you = policy.data?.your_address

  return (
    <Section title="Trusted networks">
      <div className="px-5 py-4 space-y-2">
        <label htmlFor="trusted-networks" className="flex items-center gap-1.5 text-sm font-medium text-fg">
          Addresses and ranges <StepUpLock settingKey="trusted_networks" />
        </label>
        <div className="text-sm text-fg-faint">
          When very many people sign in at once, password sign-ins wait their turn, and one address gets at most a quarter of the turns. Sign-ins from these networks never wait. List only networks you control, such as your office or VPN, one per line (e.g. <span className="font-mono">192.0.2.0/24</span>). This does not change who may sign in, and wrong passwords are still limited.
        </div>
        {you && (you.looks_like_proxy ? (
          <p className="text-sm text-danger-fg">
            This server sees you at <span className="font-mono">{you.address}</span>, which looks like a reverse proxy, so it cannot tell visitors apart and this list has no effect for them. Set <span className="font-mono">TRUSTED_PROXIES</span> to your proxy&apos;s address and restart the server.
          </p>
        ) : (
          <p className="text-sm text-fg-faint">
            This server sees you at <span className="font-mono">{you.address}</span>. If that is not your own address but one that everybody shares, such as a proxy or a Docker gateway, do not list it: it would exempt everyone.
          </p>
        ))}
        <textarea
          id="trusted-networks"
          rows={3}
          className="w-full max-w-xs rounded border border-border-strong bg-background p-2 font-mono text-sm"
          placeholder={'192.0.2.0/24\n2001:db8:1::/48'}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => {
            // Write only a change, so leaving the field does not mark the page dirty.
            const next = text.split('\n').map((s) => s.trim()).filter(Boolean)
            if (JSON.stringify(next) !== JSON.stringify(strArr(KEY))) setStrArr(KEY, next)
          }}
        />
      </div>
    </Section>
  )
}
