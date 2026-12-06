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
import { ArrowUpRight, Bell, Megaphone } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { ScrollArea } from '@/components/ui/scroll-area'
import { getPreviewText } from '@/features/dashboard/lib/text'
import {
  getAnnouncementKey,
  type useNotifications,
} from '@/hooks/use-notifications'
import { formatDateTimeObject } from '@/lib/time'

export type HomeNotificationData = Pick<
  ReturnType<typeof useNotifications>,
  'notice' | 'announcements' | 'loading' | 'openPopover'
>

export function HomeNotifications(props: {
  notifications: HomeNotificationData
}) {
  const { t } = useTranslation()
  const { notice, announcements, loading, openPopover } = props.notifications

  return (
    <div className='mt-4 grid gap-4 md:grid-cols-2'>
      <section
        aria-labelledby='home-notice-title'
        className='border-border/50 bg-card min-w-0 rounded-xl border'
      >
        <div className='border-border/50 flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2'>
          <h3
            id='home-notice-title'
            className='flex items-center gap-2 text-sm font-semibold'
          >
            <Bell className='size-4' aria-hidden='true' />
            {t('Notice')}
          </h3>
          <Button
            size='sm'
            variant='ghost'
            className='whitespace-normal'
            onClick={() => openPopover('notice')}
          >
            {t('Open notice in notifications')}
            <ArrowUpRight aria-hidden='true' />
          </Button>
        </div>
        <ScrollArea className='h-48'>
          {notice ? (
            <Button
              variant='ghost'
              className='h-auto w-full justify-start rounded-none px-4 py-3 text-left whitespace-normal'
              onClick={() => openPopover('notice')}
            >
              <span className='min-w-0 text-sm leading-6 wrap-anywhere whitespace-pre-line'>
                {getPreviewText(notice, 800) || t('Read the full notice')}
              </span>
            </Button>
          ) : (
            <p className='text-muted-foreground px-4 py-3 text-sm'>
              {loading ? t('Loading...') : t('No announcements at this time')}
            </p>
          )}
        </ScrollArea>
      </section>

      <section
        aria-labelledby='home-timeline-title'
        className='border-border/50 bg-card min-w-0 rounded-xl border'
      >
        <div className='border-border/50 flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2'>
          <h3
            id='home-timeline-title'
            className='flex items-center gap-2 text-sm font-semibold'
          >
            <Megaphone className='size-4' aria-hidden='true' />
            {t('Timeline')}
          </h3>
          <Button
            size='sm'
            variant='ghost'
            className='whitespace-normal'
            onClick={() => openPopover('announcements')}
          >
            {t('Open timeline in notifications')}
            <ArrowUpRight aria-hidden='true' />
          </Button>
        </div>
        <ScrollArea className='h-48'>
          {announcements.length > 0 ? (
            <ul className='divide-border/50 divide-y'>
              {announcements.map((item) => {
                const key = getAnnouncementKey(item)
                const date = item.publishDate
                  ? new Date(item.publishDate)
                  : null
                return (
                  <li key={key}>
                    <Button
                      variant='ghost'
                      className='h-auto w-full flex-col items-start gap-1 rounded-none px-4 py-3 text-left whitespace-normal'
                      onClick={() => openPopover('announcements', key)}
                    >
                      <span className='min-w-0 text-sm wrap-anywhere'>
                        {getPreviewText(item.title || item.content || '') ||
                          t('Announcement Details')}
                      </span>
                      {date && !Number.isNaN(date.getTime()) && (
                        <time
                          dateTime={date.toISOString()}
                          className='text-muted-foreground text-xs'
                        >
                          {formatDateTimeObject(date)}
                        </time>
                      )}
                    </Button>
                  </li>
                )
              })}
            </ul>
          ) : (
            <p className='text-muted-foreground px-4 py-3 text-sm'>
              {loading ? t('Loading...') : t('No system announcements')}
            </p>
          )}
        </ScrollArea>
      </section>
    </div>
  )
}
