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
import { useMutation } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DateTimePicker } from '@/components/datetime-picker'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { Separator } from '@/components/ui/separator'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { createServerError } from '@/lib/server-error-message'

import {
  getCurrentLogCleanupTask,
  getSystemTask,
  startLogCleanupTask,
} from '../api'
import type { LogCleanupTask } from '../types'

const HOURS_IN_DAY = 24

const getDateHoursAgo = (hours: number) => {
  const date = new Date()
  date.setHours(date.getHours() - hours)
  return date
}

const getDateDaysAgo = (days: number) => getDateHoursAgo(days * HOURS_IN_DAY)

const quickSelectOptions = [
  {
    label: '24 hours ago',
    getValue: () => getDateHoursAgo(24),
  },
  {
    label: '7 days ago',
    getValue: () => getDateDaysAgo(7),
  },
  {
    label: '30 days ago',
    getValue: () => getDateDaysAgo(30),
  },
]

function isActiveLogCleanupTask(task: LogCleanupTask | null) {
  return task?.status === 'pending' || task?.status === 'running'
}

export function HistoryLogCleanup() {
  const { t } = useTranslation()
  const titleId = useId()
  const recordsTitleId = useId()
  const progressTitleId = useId()
  const [purgeDate, setPurgeDate] = useState<Date | undefined>(() =>
    getDateDaysAgo(30)
  )
  const [logCleanupTask, setLogCleanupTask] = useState<LogCleanupTask | null>(
    null
  )
  const [confirmation, setConfirmation] = useState<
    Parameters<typeof startLogCleanupTask>[0] | null
  >(null)
  const startCleanup = useMutation({
    mutationFn: async (params: Parameters<typeof startLogCleanupTask>[0]) => {
      const res = await startLogCleanupTask(params)
      if (!res.success || !res.data) {
        throw createServerError(res, t('Failed to clean logs'))
      }
      return res.data
    },
    onSuccess: (task) => {
      setLogCleanupTask(task)
      setConfirmation(null)
      toast.success(t('Log cleanup task started.'))
    },
    onError: (error) => handleServerError(error, t('Failed to clean logs')),
  })

  useEffect(() => {
    let cancelled = false

    async function fetchCurrentLogCleanupTask() {
      try {
        const res = await getCurrentLogCleanupTask()
        if (!cancelled && res.success && res.data) {
          const currentTask = res.data
          setLogCleanupTask((task) => task ?? currentTask)
        }
      } catch {
        /* ignore */
      }
    }

    fetchCurrentLogCleanupTask()

    return () => {
      cancelled = true
    }
  }, [])

  const logCleanupActive = isActiveLogCleanupTask(logCleanupTask)
  const cleanupBusy = startCleanup.isPending || logCleanupActive
  const confirmingRequestHistory =
    confirmation !== null && 'all_request_history' in confirmation
  const formattedPurgeDate =
    confirmation && 'target_timestamp' in confirmation
      ? formatTimestampToDate(confirmation.target_timestamp)
      : null
  const logCleanupState = logCleanupTask?.state
  const logCleanupProgress = Math.min(
    100,
    Math.max(0, logCleanupState?.progress ?? 0)
  )
  const logCleanupProcessed = logCleanupState?.processed ?? 0
  const logCleanupTotal = logCleanupState?.total ?? 0
  const logCleanupTaskId = logCleanupTask?.task_id

  useEffect(() => {
    if (!logCleanupTaskId || !logCleanupActive) return

    let cancelled = false
    const interval = window.setInterval(async () => {
      try {
        const res = await getSystemTask(logCleanupTaskId)
        if (cancelled || !res.success || !res.data) return

        setLogCleanupTask(res.data)
        if (!isActiveLogCleanupTask(res.data)) {
          if (res.data.status === 'succeeded') {
            if (res.data.payload?.request_history) {
              toast.success(t('Request history cleanup completed.'))
            } else {
              const count =
                res.data.result?.deleted_count ?? res.data.state?.processed ?? 0
              toast.success(
                count > 0
                  ? t('{{count}} log entries removed.', { count })
                  : t('No log entries matched the selected time.')
              )
            }
          } else if (res.data.status === 'failed') {
            handleServerError(res.data, t('Failed to clean logs'))
          }
        }
      } catch {
        /* keep polling */
      }
    }, 1000)

    return () => {
      cancelled = true
      window.clearInterval(interval)
    }
  }, [logCleanupActive, logCleanupTaskId, t])

  const handleRequestCleanLogs = () => {
    const targetTimestamp = purgeDate && Math.floor(purgeDate.getTime() / 1000)
    if (!targetTimestamp) {
      toast.error(t('Select a timestamp before clearing logs.'))
      return
    }
    setConfirmation({ target_timestamp: targetTimestamp })
  }

  const confirmationWarning = confirmingRequestHistory
    ? t(
        'This permanently deletes captured request records, their bodies, and usage and error logs up to the time cleanup is started. It removes channel and request success history and usage-log lookups for that period. Other log types are kept.'
      )
    : t(
        'This will permanently remove all log entries created before {{date}}.',
        { date: formattedPurgeDate }
      )
  const confirmLabel = confirmingRequestHistory
    ? t('Delete records')
    : t('Delete logs')

  return (
    <>
      <div
        role='group'
        aria-labelledby={titleId}
        className='flex min-w-0 flex-col gap-4'
      >
        <div>
          <h4 id={titleId} className='font-medium'>
            {t('Clean history logs')}
          </h4>
          <p className='text-muted-foreground mt-1 text-xs'>
            {t('Remove all log entries created before the selected timestamp.')}
          </p>
        </div>
        <DateTimePicker value={purgeDate} onChange={setPurgeDate} />
        <div className='flex flex-wrap gap-3'>
          {quickSelectOptions.map((option) => (
            <Button
              key={option.label}
              type='button'
              variant='outline'
              onClick={() => setPurgeDate(option.getValue())}
            >
              {t(option.label)}
            </Button>
          ))}
          <Button
            type='button'
            variant='destructive'
            onClick={handleRequestCleanLogs}
            disabled={cleanupBusy}
          >
            {cleanupBusy ? t('Cleaning...') : t('Clean logs')}
          </Button>
        </div>
      </div>

      <Separator />

      <div
        role='group'
        aria-labelledby={recordsTitleId}
        className='flex min-w-0 flex-col gap-4'
      >
        <h4 id={recordsTitleId} className='font-medium'>
          {t('Request record management')}
        </h4>
        <Button
          type='button'
          variant='destructive'
          className='w-fit'
          onClick={() => setConfirmation({ all_request_history: true })}
          disabled={cleanupBusy}
        >
          <Trash2 aria-hidden='true' />
          {t('Clear all request records')}
        </Button>
      </div>
      {logCleanupTask && (
        <div className='rounded-md border p-3'>
          <div className='mb-2 flex items-center justify-between gap-3 text-sm'>
            <span id={progressTitleId} className='font-medium'>
              {t('Log cleanup progress')}
            </span>
            <span className='text-muted-foreground tabular-nums'>
              {logCleanupProgress}%
            </span>
          </div>
          <Progress
            value={logCleanupProgress}
            aria-labelledby={progressTitleId}
          />
          <div className='text-muted-foreground mt-2 text-xs'>
            {t('{{processed}} of {{total}} log entries processed.', {
              processed: logCleanupProcessed,
              total: logCleanupTotal,
            })}
            {logCleanupTask.payload?.request_history && (
              <p className='mt-1'>
                {t(
                  'Usage and error log entries are counted after captured records and bodies are deleted.'
                )}
              </p>
            )}
          </div>
          {logCleanupTask.status === 'failed' && logCleanupTask.error && (
            <div className='text-destructive mt-2 text-xs'>
              {logCleanupTask.error}
            </div>
          )}
        </div>
      )}

      <ConfirmDialog
        open={confirmation !== null}
        onOpenChange={(open) => {
          if (!open && !startCleanup.isPending) setConfirmation(null)
        }}
        title={
          confirmingRequestHistory
            ? t('Clear all request records')
            : t('Confirm log cleanup')
        }
        desc={`${confirmationWarning} ${t('This action cannot be undone.')}`}
        confirmText={startCleanup.isPending ? t('Cleaning...') : confirmLabel}
        destructive
        disabled={logCleanupActive}
        isLoading={startCleanup.isPending}
        handleConfirm={() => {
          if (confirmation && !cleanupBusy) startCleanup.mutate(confirmation)
        }}
      />
    </>
  )
}
