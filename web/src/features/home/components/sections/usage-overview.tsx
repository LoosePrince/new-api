/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'

import { LoadingState } from '@/components/loading-state'
import { useStatus } from '@/hooks/use-status'

import { getPublicUsageTrend } from '../../api'
import {
  HomeNotifications,
  type HomeNotificationData,
} from './home-notifications'

const UsageTrendChart = lazy(() => import('./usage-trend-chart'))

export function UsageOverview(props: { notifications: HomeNotificationData }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  const enabled = status?.public_usage_overview_enabled === true
  const trendQuery = useQuery({
    queryKey: ['public-usage-trend'],
    queryFn: getPublicUsageTrend,
    enabled,
    staleTime: 60_000,
    refetchInterval: 5 * 60_000,
    meta: { errorToast: false },
  })
  if (!enabled || trendQuery.data?.enabled === false) return null

  const points = trendQuery.data?.points
  let trendContent = (
    <p className='text-muted-foreground px-4 py-8 text-center text-sm'>
      {t('No data')}
    </p>
  )
  if (
    points?.some(
      (point) => point.cumulative_tokens > 0 || point.success_rate !== null
    )
  ) {
    trendContent = (
      <Suspense fallback={<LoadingState />}>
        <UsageTrendChart points={points} />
      </Suspense>
    )
  } else if (trendQuery.isPending) {
    trendContent = <LoadingState />
  } else if (trendQuery.isError) {
    trendContent = (
      <p
        className='text-muted-foreground px-4 py-8 text-center text-sm'
        role='status'
      >
        {t('Usage trends are temporarily unavailable.')}
      </p>
    )
  }

  return (
    <section
      aria-labelledby='usage-overview-title'
      className='border-border/40 border-b px-6 py-16 md:py-20'
    >
      <div className='mx-auto max-w-6xl'>
        <h2
          id='usage-overview-title'
          className='text-2xl font-semibold tracking-tight md:text-3xl'
        >
          {t('Usage trends and announcements')}
        </h2>
        <p className='text-muted-foreground mt-2 mb-6 text-sm'>
          {t(
            'Cumulative tokens and daily request success rates for the last 14 UTC dates, including today so far. Based on retained request logs.'
          )}
        </p>
        <div className='border-border/50 bg-card rounded-xl border'>
          {trendContent}
        </div>
        <HomeNotifications notifications={props.notifications} />
        <p className='text-muted-foreground mt-3 text-xs'>
          {t(
            'Open the bell in the upper-right corner to revisit system announcements.'
          )}
        </p>
      </div>
    </section>
  )
}
