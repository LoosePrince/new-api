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
import { ArrowRight } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { PublicStatusOverviewCard } from '@/features/public-status/components/status-overview-card'
import { usePublicServiceStatus } from '@/features/public-status/hooks/use-public-service-status'
import { toIntlLocale } from '@/i18n/languages'

export function ServiceStatusBar() {
  const { i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const {
    enabled,
    summary,
    detailed,
    pageEnabled,
    channelsVisible,
    modelsVisible,
    isPending,
  } = usePublicServiceStatus()

  if (!isPending && !enabled) return null

  return (
    <PublicStatusOverviewCard
      summary={summary}
      locale={locale}
      isPending={isPending}
      channelsVisible={channelsVisible}
      modelsVisible={modelsVisible}
      compact={!detailed}
      action={pageEnabled && <StatusPageLink />}
      className='mt-4'
    />
  )
}

function StatusPageLink() {
  const { t } = useTranslation()

  return (
    <Link
      to='/status'
      className='text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs font-medium transition-colors'
    >
      {t('View service status')}
      <ArrowRight className='size-3.5' aria-hidden='true' />
    </Link>
  )
}
