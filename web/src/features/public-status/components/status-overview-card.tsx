import { CircleCheck, ShieldCheck, Timer, type LucideIcon } from 'lucide-react'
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
import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { IconBadge } from '@/components/ui/icon-badge'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  formatPublicAvailability,
  formatPublicLatency,
  PUBLIC_STATUS_META,
  summaryTone,
} from '../lib/status'
import type { PublicStatusSummary } from '../types'
import { StatusStrip, StatusStripLegend } from './status-strip'

interface PublicStatusOverviewCardProps {
  summary?: PublicStatusSummary
  locale?: Intl.LocalesArgument
  isPending?: boolean
  channelsVisible?: boolean
  modelsVisible?: boolean
  compact?: boolean
  action?: ReactNode
  className?: string
}

/** Shared by the public status page and both home page layouts. */
export function PublicStatusOverviewCard(props: PublicStatusOverviewCardProps) {
  const { t } = useTranslation()
  const upstreamHeading = useId()
  const requestHeading = useId()
  const summary = props.summary
  const upstreamStatus =
    summary?.upstream_status ?? summary?.status ?? 'no_traffic'
  const requestStatus = summary?.request_status ?? 'no_traffic'
  const upstreamFigures = [
    {
      icon: CircleCheck,
      label: t('7-day upstream availability'),
      value: formatPublicAvailability(summary?.availability_7d, props.locale),
    },
    {
      icon: ShieldCheck,
      label: t('30-day upstream availability'),
      value: formatPublicAvailability(summary?.availability_30d, props.locale),
    },
    {
      icon: Timer,
      label: t('Average latency'),
      value: formatPublicLatency(summary?.latency_ms, props.locale),
    },
  ]
  const requestFigures = [
    {
      icon: CircleCheck,
      label: t('7-day request success'),
      value: formatPublicAvailability(
        summary?.request_availability_7d,
        props.locale
      ),
    },
    {
      icon: ShieldCheck,
      label: t('30-day request success'),
      value: formatPublicAvailability(
        summary?.request_availability_30d,
        props.locale
      ),
    },
    {
      icon: Timer,
      label: t('Average latency'),
      value: formatPublicLatency(summary?.request_latency_ms, props.locale),
    },
  ]

  return (
    <div
      className={cn(
        'space-y-4 rounded-xl border p-4',
        props.compact
          ? 'border-border/50 bg-muted/10 sm:p-5'
          : 'bg-card sm:p-6',
        props.className
      )}
    >
      {props.isPending && (
        <p role='status' className='text-muted-foreground text-sm'>
          {t('Checking service status...')}
        </p>
      )}
      <section aria-labelledby={upstreamHeading} className='space-y-3'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex items-center gap-2.5'>
            <IconBadge
              tone={summaryTone(upstreamStatus)}
              size={props.compact ? 'sm' : 'lg'}
            >
              <ShieldCheck aria-hidden='true' />
            </IconBadge>
            <div>
              <h2 id={upstreamHeading} className='text-sm font-medium'>
                {t('Upstream service status')}
              </h2>
              {!props.isPending && (
                <p className='text-muted-foreground text-xs'>
                  {t(PUBLIC_STATUS_META[upstreamStatus].labelKey)}
                </p>
              )}
            </div>
          </div>
          {!props.compact && (
            <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
              {props.channelsVisible !== false && (
                <span>
                  {t('Channels')}:{' '}
                  <span className='text-foreground font-medium tabular-nums'>
                    {formatNumber(summary?.channel_count ?? 0, props.locale)}
                  </span>
                </span>
              )}
              {props.modelsVisible !== false && (
                <span>
                  {t('Models')}:{' '}
                  <span className='text-foreground font-medium tabular-nums'>
                    {formatNumber(summary?.model_count ?? 0, props.locale)}
                  </span>
                </span>
              )}
              <span>
                {t('Attempts')}:{' '}
                <span className='text-foreground font-medium tabular-nums'>
                  {formatNumber(summary?.attempts ?? 0, props.locale)}
                </span>
              </span>
            </div>
          )}
          {props.action}
        </div>
        <StatusFigures figures={upstreamFigures} compact={props.compact} />
        <StatusStrip
          history={summary?.history ?? []}
          today={summary?.today ?? []}
          size={props.compact ? 'sm' : 'md'}
        />
        {!props.compact && <StatusStripLegend />}
      </section>
      <section
        aria-labelledby={requestHeading}
        className='space-y-3 border-t pt-4'
      >
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex items-center gap-2.5'>
            <IconBadge
              tone={summaryTone(requestStatus)}
              size={props.compact ? 'sm' : 'lg'}
            >
              <CircleCheck aria-hidden='true' />
            </IconBadge>
            <div>
              <h2 id={requestHeading} className='text-sm font-medium'>
                {t('Request success status')}
              </h2>
              {!props.isPending && (
                <p className='text-muted-foreground text-xs'>
                  {requestStatus === 'latency'
                    ? t('Reduced success rate')
                    : t(PUBLIC_STATUS_META[requestStatus].labelKey)}
                </p>
              )}
            </div>
          </div>
          {!props.compact && summary?.request_attempts != null && (
            <span className='text-muted-foreground text-xs'>
              {t('Requests')}:{' '}
              <span className='text-foreground font-medium tabular-nums'>
                {formatNumber(summary.request_attempts, props.locale)}
              </span>
            </span>
          )}
        </div>
        <StatusFigures figures={requestFigures} compact={props.compact} />
        <StatusStrip
          history={summary?.request_history ?? []}
          today={summary?.request_today ?? []}
          size={props.compact ? 'sm' : 'md'}
        />
        <p className='text-muted-foreground text-xs leading-5'>
          {t(
            'Request success counts each logged final outcome once. Missing or disabled logs can skew the success rate.'
          )}
        </p>
      </section>
    </div>
  )
}

type StatusFiguresProps = {
  figures: { icon: LucideIcon; label: string; value: string }[]
  compact?: boolean
}

function StatusFigures(props: StatusFiguresProps) {
  if (props.compact) {
    return (
      <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs'>
        {props.figures.map((item) => (
          <span key={item.label}>
            {item.label}:{' '}
            <span className='text-foreground font-medium tabular-nums'>
              {item.value}
            </span>
          </span>
        ))}
      </div>
    )
  }

  return (
    <div className='grid gap-3 sm:grid-cols-3'>
      {props.figures.map((item) => {
        const Icon = item.icon
        return (
          <div
            key={item.label}
            className='bg-muted/20 flex items-center gap-2.5 rounded-lg border px-3 py-2.5'
          >
            <Icon
              className='text-muted-foreground size-4 shrink-0'
              aria-hidden='true'
            />
            <div className='min-w-0'>
              <div className='text-muted-foreground text-xs'>{item.label}</div>
              <div className='text-base font-semibold tabular-nums'>
                {item.value}
              </div>
            </div>
          </div>
        )
      })}
    </div>
  )
}
