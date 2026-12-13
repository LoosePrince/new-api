/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { Gauge, ShieldCheck } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useStatus } from '@/hooks/use-status'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { getPublicLimits } from '../../api'
import type { PublicIPRateLimitRule } from '../../types'

const SCOPE_LABELS: Record<PublicIPRateLimitRule['scope'], string> = {
  relay: 'Relay endpoints',
  api: 'Console API',
  web: 'Web pages',
}

function windowLabel(
  seconds: number,
  t: (key: string, options?: Record<string, unknown>) => string
) {
  if (seconds % 3600 === 0) {
    return t('{{count}} hour(s)', { count: seconds / 3600 })
  }
  if (seconds % 60 === 0) {
    return t('{{count}} minute(s)', { count: seconds / 60 })
  }
  return t('{{count}} second(s)', { count: seconds })
}

export function PublicLimits() {
  const { i18n, t } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { status } = useStatus()
  const contextEnabled = status?.public_context_limit_enabled === true
  const ipRateLimitEnabled = status?.public_ip_rate_limit_enabled === true
  const enabled = contextEnabled || ipRateLimitEnabled
  const limitsQuery = useQuery({
    queryKey: ['public-limits'],
    queryFn: getPublicLimits,
    enabled,
    staleTime: 60_000,
    meta: { errorToast: false },
  })
  if (!enabled) return null

  const limits = limitsQuery.data
  const contextLimit =
    contextEnabled && limits?.context_limit?.enabled
      ? limits.context_limit
      : null
  const rules = ipRateLimitEnabled ? (limits?.ip_rate_limit?.rules ?? []) : []
  if (!contextLimit && rules.length === 0) return null

  const modelLimits = contextLimit
    ? Object.entries(contextLimit.model_context_lengths ?? {}).sort(
        ([left], [right]) => left.localeCompare(right)
      )
    : []

  return (
    <section
      id='public-limits'
      aria-labelledby='public-limits-title'
      className='border-border/40 border-b px-6 py-16 md:py-20'
    >
      <div className='mx-auto max-w-6xl'>
        <div className='mb-3 flex items-center gap-2 text-xs font-semibold tracking-[0.18em] uppercase'>
          <ShieldCheck className='size-4' aria-hidden='true' />
          {t('Request limits')}
        </div>
        <h2
          id='public-limits-title'
          className='text-2xl font-semibold tracking-tight md:text-3xl'
        >
          {t('What each request may use')}
        </h2>

        {contextLimit && (
          <div className='border-border/50 bg-card mt-6 rounded-xl border p-5'>
            <h3 className='flex items-center gap-2 text-sm font-semibold'>
              <Gauge className='size-4' aria-hidden='true' />
              {t('Supported context length')}
            </h3>
            <p className='text-muted-foreground mt-2 text-sm leading-6'>
              {contextLimit.default_context_length
                ? t(
                    'Global model context limit: {{limit}} tokens per request, including the requested output.',
                    {
                      limit: formatNumber(
                        contextLimit.default_context_length,
                        locale
                      ),
                    }
                  )
                : t(
                    'Models without a specific limit share the global context window.'
                  )}
            </p>
            {modelLimits.length > 0 && (
              <ul className='mt-4 grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                {modelLimits.map(([model, limit]) => (
                  <li
                    key={model}
                    className='border-border/50 flex min-w-0 items-center justify-between gap-2 rounded-md border px-3 py-2'
                  >
                    <code className='truncate font-mono text-xs'>{model}</code>
                    <span className='text-muted-foreground shrink-0 text-xs'>
                      {t('{{limit}} tokens', {
                        limit: formatNumber(limit, locale),
                      })}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}

        {rules.length > 0 && (
          <div className='border-border/50 bg-card mt-4 rounded-xl border p-5'>
            <h3 className='text-sm font-semibold'>
              {t('Per-IP request rate limits')}
            </h3>
            <p className='text-muted-foreground mt-2 text-sm leading-6'>
              {t(
                'Every rule below applies at once; a request is rejected once any of them is exceeded.'
              )}
            </p>
            <div className='mt-4 overflow-x-auto'>
              <table className='w-full text-sm'>
                <thead>
                  <tr className='border-border/50 text-muted-foreground border-b text-left text-xs'>
                    <th className='py-2 pr-4 font-medium'>{t('Rule')}</th>
                    <th className='py-2 pr-4 font-medium'>{t('Scope')}</th>
                    <th className='py-2 pr-4 font-medium'>{t('Group')}</th>
                    <th className='py-2 text-right font-medium'>
                      {t('Maximum requests')}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {rules.map((rule) => (
                    <tr key={rule.id} className='border-border/30 border-b'>
                      <td className='py-2 pr-4'>{rule.name}</td>
                      <td className='text-muted-foreground py-2 pr-4'>
                        {t(SCOPE_LABELS[rule.scope])}
                      </td>
                      <td className='text-muted-foreground py-2 pr-4'>
                        {rule.groups && rule.groups.length > 0
                          ? rule.groups.join(', ')
                          : t('All groups')}
                      </td>
                      <td className='py-2 text-right whitespace-nowrap'>
                        {t('{{count}} requests per {{window}}', {
                          count: formatNumber(rule.count, locale),
                          window: windowLabel(rule.window_seconds, t),
                        })}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}
      </div>
    </section>
  )
}
