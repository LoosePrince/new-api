/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { Boxes, Loader2, Search } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { getChannelModelUsage } from '@/features/dashboard/api'
import { getDefaultDays } from '@/features/dashboard/lib'
import type {
  ChannelModelUsage as ChannelModelUsageRow,
  ChannelModelUsageMetric,
  DashboardFilters,
} from '@/features/dashboard/types'
import { toIntlLocale } from '@/i18n/languages'
import { formatNumber, formatQuota } from '@/lib/format'
import { computeTimeRange } from '@/lib/time'
import { requireServerSuccess } from '@/lib/server-error-message'

const METRIC_OPTIONS: { value: ChannelModelUsageMetric; label: string }[] = [
  { value: 'requests', label: 'Requests' },
  { value: 'tokens', label: 'Tokens' },
  { value: 'quota', label: 'Quota' },
]

interface ChannelModelUsageProps {
  filters?: DashboardFilters
}

export function ChannelModelUsage(props: ChannelModelUsageProps) {
  const { i18n, t } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const [metric, setMetric] = useState<ChannelModelUsageMetric>('requests')
  const [searchText, setSearchText] = useState('')
  const timeRange = useMemo(
    () =>
      computeTimeRange(
        getDefaultDays(props.filters?.time_granularity),
        props.filters?.start_timestamp,
        props.filters?.end_timestamp
      ),
    [props.filters]
  )
  const usageQuery = useQuery({
    queryKey: ['dashboard', 'channel-model-usage', timeRange],
    queryFn: async () =>
      requireServerSuccess(await getChannelModelUsage(timeRange)).data ?? [],
    staleTime: 60_000,
  })

  const rows = useMemo(() => {
    const data = usageQuery.data ?? []
    const keyword = searchText.trim().toLowerCase()
    return data
      .filter((row) => {
        if (!keyword) return true
        const channel = (row.channel_name ?? '').toLowerCase()
        return (
          row.model_name.toLowerCase().includes(keyword) ||
          channel.includes(keyword) ||
          String(row.channel_id).includes(keyword)
        )
      })
      .sort(
        (left, right) =>
          right[metric] - left[metric] ||
          left.model_name.localeCompare(right.model_name) ||
          left.channel_id - right.channel_id
      )
  }, [usageQuery.data, searchText, metric])

  let emptyContent = t('No channel usage recorded in this period')
  if (usageQuery.isLoading) emptyContent = t('Loading...')

  return (
    <div className='overflow-hidden rounded-lg border'>
      <div className='flex flex-col gap-2 border-b px-3 py-2 sm:flex-row sm:items-center sm:justify-between sm:px-5 sm:py-3'>
        <div className='flex min-w-0 items-center gap-2'>
          <IconBadge tone='chart-4' size='sm'>
            <Boxes />
          </IconBadge>
          <div className='text-sm font-semibold'>{t('Channel model usage')}</div>
          {usageQuery.isFetching && (
            <Loader2 className='text-muted-foreground size-3.5 animate-spin' />
          )}
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <Tabs
            value={metric}
            onValueChange={(value) => setMetric(value as ChannelModelUsageMetric)}
          >
            <TabsList>
              {METRIC_OPTIONS.map((option) => (
                <TabsTrigger key={option.value} value={option.value}>
                  {t(option.label)}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <div className='relative'>
            <Search
              className='text-muted-foreground absolute top-2.5 left-2.5 size-4'
              aria-hidden='true'
            />
            <Input
              className='h-9 w-52 pl-8'
              placeholder={t('Search models...')}
              aria-label={t('Search channel model usage')}
              value={searchText}
              onChange={(event) => setSearchText(event.target.value)}
            />
          </div>
        </div>
      </div>
      <div className='max-h-96 overflow-y-auto'>
        <StaticDataTable
          data={rows}
          getRowKey={(row) => `${row.model_name}:${row.channel_id}`}
          emptyContent={emptyContent}
          columns={[
            {
              id: 'model',
              header: t('Model'),
              cellClassName: 'font-mono text-xs',
              cell: (row) => row.model_name,
            },
            {
              id: 'channel',
              header: t('Channel'),
              cell: (row) => channelLabel(row),
            },
            {
              id: 'requests',
              header: t('Requests'),
              className: 'text-right',
              cellClassName: 'text-right font-mono tabular-nums',
              cell: (row) => formatNumber(row.requests, locale),
            },
            {
              id: 'tokens',
              header: t('Tokens'),
              className: 'text-right',
              cellClassName: 'text-right font-mono tabular-nums',
              cell: (row) => formatNumber(row.tokens, locale),
            },
            {
              id: 'quota',
              header: t('Quota'),
              className: 'text-right',
              cellClassName: 'text-right font-mono tabular-nums',
              cell: (row) => formatQuota(row.quota),
            },
          ]}
        />
      </div>
    </div>
  )
}

function channelLabel(row: ChannelModelUsageRow) {
  if (row.channel_name) return `${row.channel_name} (#${row.channel_id})`
  return `#${row.channel_id}`
}
