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
import { Link } from '@tanstack/react-router'
import { Handshake, Mail } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useStatus } from '@/hooks/use-status'

export function ChannelContribution(props: { isAuthenticated: boolean }) {
  const { t } = useTranslation()
  const { status } = useStatus()
  if (status?.public_channel_contribution_enabled !== true) return null

  const email = status.public_channel_contribution_email
  const canRegister = !props.isAuthenticated && status.register_enabled === true

  return (
    <section
      aria-labelledby='channel-contribution-title'
      className='border-border/40 border-b px-6 py-16 md:py-20'
    >
      <div className='border-border/50 bg-muted/10 mx-auto flex max-w-6xl flex-col items-start gap-5 rounded-xl border p-6 sm:flex-row sm:p-8'>
        <Handshake
          className='text-muted-foreground mt-1 size-6 shrink-0'
          aria-hidden='true'
        />
        <div className='min-w-0 flex-1'>
          <h2
            id='channel-contribution-title'
            className='text-2xl font-semibold tracking-tight'
          >
            {t('Contribute a channel')}
          </h2>
          <p className='text-muted-foreground mt-2 max-w-2xl text-sm leading-6'>
            {t(
              'You can help keep this public service available by contributing an upstream API channel. Do not share API keys in public.'
            )}
          </p>
          <p className='text-muted-foreground mt-1 max-w-2xl text-sm leading-6'>
            {email
              ? t('Contact the site operator to arrange a contribution.')
              : t(
                  'Check the system announcements for instructions on contributing after registration.'
                )}
          </p>
          {(canRegister || email) && (
            <div className='mt-4 flex flex-wrap gap-2'>
              {canRegister && (
                <Button render={<Link to='/sign-up' />}>
                  {t('Register to contribute')}
                </Button>
              )}
              {email && (
                <Button
                  variant='outline'
                  render={
                    <a
                      href={`mailto:${encodeURIComponent(email).replace('%40', '@')}`}
                    />
                  }
                  title={email}
                >
                  <Mail aria-hidden='true' />
                  {t('Contact the site operator')}
                </Button>
              )}
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
