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
import { useTranslation } from 'react-i18next'
import { CartesianGrid, Line, LineChart, XAxis, YAxis } from 'recharts'

import {
  Accordion,
  AccordionContent,
  AccordionItem,
  AccordionTrigger,
} from '@/components/ui/accordion'
import {
  type ChartConfig,
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from '@/components/ui/chart'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toIntlLocale } from '@/i18n/languages'
import { formatCompactNumber, formatNumber } from '@/lib/format'

import type { PublicUsagePoint } from '../../types'

const initialDimension = { width: 640, height: 390 }
const chartMargin = { left: 4, right: 4, top: 8, bottom: 2 }
const percentTicks = [0, 25, 50, 75, 100]

export default function UsageTrendChart(props: { points: PublicUsagePoint[] }) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const dateFormatter = new Intl.DateTimeFormat(locale, {
    month: 'short',
    day: 'numeric',
    timeZone: 'UTC',
  })
  const percentFormatter = new Intl.NumberFormat(locale, {
    style: 'percent',
    maximumFractionDigits: 2,
  })
  const formatDate = (date: string): string =>
    dateFormatter.format(new Date(date))
  const formatRate = (rate: number): string =>
    percentFormatter.format(rate / 100)
  const tokenTotals = props.points.map((point) => point.cumulative_tokens)
  const tokenMinimum = Math.min(...tokenTotals)
  const tokenMaximum = Math.max(...tokenTotals)
  const tokenDomain: [number, number] =
    tokenMinimum < tokenMaximum
      ? [tokenMinimum, tokenMaximum]
      : [Math.max(0, tokenMinimum - 1), tokenMaximum + 1]
  // Compact labels can round nearby cumulative totals to the same value.
  const formatTokenTick =
    tokenMaximum - tokenMinimum < tokenMaximum / 5
      ? formatNumber
      : formatCompactNumber
  const config = {
    cumulative_tokens: {
      label: t('Cumulative tokens'),
      theme: { light: '#257de0', dark: '#338ced' },
    },
    success_rate: {
      label: t('Final success rate'),
      theme: { light: '#c64c14', dark: '#e76624' },
    },
  } satisfies ChartConfig

  return (
    <>
      <div role='group' aria-label={t('Daily usage chart')}>
        <ul className='flex flex-wrap justify-center gap-x-6 gap-y-2 px-3 pt-4 text-sm'>
          <li className='flex items-center gap-2'>
            <span
              aria-hidden='true'
              className='h-0 w-5 border-t-2 border-[#257de0] dark:border-[#338ced]'
            />
            {config.cumulative_tokens.label}
          </li>
          <li className='flex items-center gap-2'>
            <span
              aria-hidden='true'
              className='h-0 w-5 border-t-2 border-dashed border-[#c64c14] dark:border-[#e76624]'
            />
            {config.success_rate.label}
          </li>
        </ul>
        <ChartContainer
          config={config}
          initialDimension={initialDimension}
          className='aspect-auto h-[360px] w-full forced-colors:[&_.recharts-line-curve]:[stroke:CanvasText]'
        >
          <LineChart
            accessibilityLayer
            data={props.points}
            margin={chartMargin}
            title={t('Usage trends and announcements')}
          >
            <CartesianGrid vertical={false} />
            <XAxis
              type='category'
              dataKey='date'
              interval='preserveStartEnd'
              tickLine={false}
              axisLine={false}
              tickFormatter={formatDate}
            />
            <YAxis
              yAxisId='cumulative_tokens'
              type='number'
              orientation='left'
              domain={tokenDomain}
              tickCount={4}
              allowDecimals={false}
              tickLine={false}
              axisLine={false}
              width={76}
              tickFormatter={(value: number) => formatTokenTick(value, locale)}
            />
            <YAxis
              yAxisId='success_rate'
              type='number'
              orientation='right'
              domain={[0, 100]}
              ticks={percentTicks}
              allowDecimals={false}
              tickLine={false}
              axisLine={false}
              width={56}
              tickFormatter={formatRate}
            />
            <ChartTooltip
              content={
                <ChartTooltipContent
                  labelFormatter={(value) =>
                    typeof value === 'string' ? formatDate(value) : ''
                  }
                  formatter={(value, _name, item) => {
                    const isTokens = item.dataKey === 'cumulative_tokens'
                    const label = isTokens
                      ? config.cumulative_tokens.label
                      : config.success_rate.label
                    return (
                      <div className='flex w-full justify-between gap-3'>
                        <span className='text-muted-foreground'>{label}</span>
                        <span className='font-medium tabular-nums'>
                          {isTokens
                            ? formatNumber(Number(value), locale)
                            : formatRate(Number(value))}
                        </span>
                      </div>
                    )
                  }}
                />
              }
            />
            <Line
              yAxisId='cumulative_tokens'
              dataKey='cumulative_tokens'
              type='linear'
              name={config.cumulative_tokens.label}
              stroke='var(--color-cumulative_tokens)'
              strokeWidth={2}
              dot={{
                r: 4,
                fill: 'var(--color-cumulative_tokens)',
                stroke: 'var(--card)',
                strokeWidth: 2,
              }}
              activeDot={{
                r: 5,
                fill: 'var(--color-cumulative_tokens)',
                stroke: 'var(--card)',
                strokeWidth: 2,
              }}
              isAnimationActive={false}
            />
            <Line
              yAxisId='success_rate'
              dataKey='success_rate'
              type='linear'
              name={config.success_rate.label}
              stroke='var(--color-success_rate)'
              strokeWidth={2}
              strokeDasharray='5 3'
              dot={{
                r: 4,
                fill: 'var(--color-success_rate)',
                stroke: 'var(--card)',
                strokeWidth: 2,
              }}
              activeDot={{
                r: 5,
                fill: 'var(--color-success_rate)',
                stroke: 'var(--card)',
                strokeWidth: 2,
              }}
              isAnimationActive={false}
            />
          </LineChart>
        </ChartContainer>
      </div>
      <Accordion className='border-border/50 border-t px-4'>
        <AccordionItem value='data'>
          <AccordionTrigger>{t('View data table')}</AccordionTrigger>
          <AccordionContent>
            <Table aria-label={t('Daily usage trends')}>
              <TableHeader>
                <TableRow>
                  <TableHead scope='col'>{t('Date (UTC)')}</TableHead>
                  <TableHead scope='col' className='text-right'>
                    {config.cumulative_tokens.label}
                  </TableHead>
                  <TableHead scope='col' className='text-right'>
                    {config.success_rate.label}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className='[&>tr]:h-9'>
                {props.points.map((point) => (
                  <TableRow key={point.date}>
                    <TableHead scope='row' className='h-auto'>
                      <time dateTime={point.date}>
                        {formatDate(point.date)}
                      </time>
                    </TableHead>
                    <TableCell className='text-right'>
                      {formatNumber(point.cumulative_tokens, locale)}
                    </TableCell>
                    <TableCell className='text-right'>
                      {point.success_rate === null
                        ? t('No data')
                        : formatRate(point.success_rate)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </AccordionContent>
        </AccordionItem>
      </Accordion>
    </>
  )
}
