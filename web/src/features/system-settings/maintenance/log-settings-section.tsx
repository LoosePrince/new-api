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
import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useId, useMemo } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Separator } from '@/components/ui/separator'
import { Switch } from '@/components/ui/switch'

import {
  SettingsForm,
  SettingsFormGrid,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'
import { HistoryLogCleanup } from './history-log-cleanup'
import { ServerLogFiles } from './server-log-files'

const logSettingsSchema = z.object({
  LogConsumeEnabled: z.boolean(),
  log_setting: z.object({
    user_export_enabled: z.boolean(),
    force_record_ip: z.boolean(),
    max_range_days: z.number().int().min(1),
    request_capture_enabled: z.boolean(),
    request_capture_original: z.boolean(),
    request_capture_upstream: z.boolean(),
    request_capture_response: z.boolean(),
    request_cache_enabled: z.boolean(),
    request_capture_max_body_kb: z.number().int().min(1),
    request_capture_retention_days: z.number().int().min(1),
    request_capture_auto_cleanup_enabled: z.boolean(),
    request_capture_full_retention_days: z.number().int().min(1),
    request_capture_full_cleanup_enabled: z.boolean(),
  }),
  system_task_setting: z.object({
    retention_days: z.number().int().min(1),
  }),
})

type LogSettingsFormValues = z.infer<typeof logSettingsSchema>

type LogSettingsSectionProps = {
  defaultValues: {
    LogConsumeEnabled: boolean
    'log_setting.user_export_enabled': boolean
    'log_setting.force_record_ip': boolean
    'log_setting.max_range_days': number
    'log_setting.request_capture_enabled': boolean
    'log_setting.request_capture_original': boolean
    'log_setting.request_capture_upstream': boolean
    'log_setting.request_capture_response': boolean
    'log_setting.request_cache_enabled': boolean
    'log_setting.request_capture_max_body_kb': number
    'log_setting.request_capture_retention_days': number
    'log_setting.request_capture_auto_cleanup_enabled': boolean
    'log_setting.request_capture_full_retention_days': number
    'log_setting.request_capture_full_cleanup_enabled': boolean
    'system_task_setting.retention_days': number
  }
}

export function LogSettingsSection(props: LogSettingsSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const recordingTitleId = useId()
  const retentionTitleId = useId()
  const searchTitleId = useId()
  const taskHistoryTitleId = useId()
  const formDefaults = useMemo<LogSettingsFormValues>(
    () => ({
      LogConsumeEnabled: props.defaultValues.LogConsumeEnabled,
      log_setting: {
        user_export_enabled:
          props.defaultValues['log_setting.user_export_enabled'],
        force_record_ip: props.defaultValues['log_setting.force_record_ip'],
        max_range_days: props.defaultValues['log_setting.max_range_days'],
        request_capture_enabled:
          props.defaultValues['log_setting.request_capture_enabled'],
        request_capture_original:
          props.defaultValues['log_setting.request_capture_original'],
        request_capture_upstream:
          props.defaultValues['log_setting.request_capture_upstream'],
        request_capture_response:
          props.defaultValues['log_setting.request_capture_response'],
        request_cache_enabled:
          props.defaultValues['log_setting.request_cache_enabled'],
        request_capture_max_body_kb:
          props.defaultValues['log_setting.request_capture_max_body_kb'],
        request_capture_retention_days:
          props.defaultValues['log_setting.request_capture_retention_days'],
        request_capture_auto_cleanup_enabled:
          props.defaultValues[
            'log_setting.request_capture_auto_cleanup_enabled'
          ],
        request_capture_full_retention_days:
          props.defaultValues[
            'log_setting.request_capture_full_retention_days'
          ],
        request_capture_full_cleanup_enabled:
          props.defaultValues[
            'log_setting.request_capture_full_cleanup_enabled'
          ],
      },
      system_task_setting: {
        retention_days:
          props.defaultValues['system_task_setting.retention_days'],
      },
    }),
    [props.defaultValues]
  )
  const form = useForm<LogSettingsFormValues>({
    resolver: zodResolver(logSettingsSchema),
    defaultValues: formDefaults,
  })

  useEffect(() => {
    form.reset(formDefaults)
  }, [formDefaults, form])

  const onSubmit = async (values: LogSettingsFormValues) => {
    const cleanupSwitches = [
      [
        'log_setting.request_capture_auto_cleanup_enabled',
        values.log_setting.request_capture_auto_cleanup_enabled,
      ],
      [
        'log_setting.request_capture_full_cleanup_enabled',
        values.log_setting.request_capture_full_cleanup_enabled,
      ],
    ] as const
    // Turn cleanup off before changing its cutoff, and turn it on only after saving days.
    const changes = [
      ...cleanupSwitches.filter(([, enabled]) => !enabled),
      ['LogConsumeEnabled', values.LogConsumeEnabled],
      [
        'log_setting.user_export_enabled',
        values.log_setting.user_export_enabled,
      ],
      ['log_setting.force_record_ip', values.log_setting.force_record_ip],
      ['log_setting.max_range_days', values.log_setting.max_range_days],
      [
        'log_setting.request_capture_enabled',
        values.log_setting.request_capture_enabled,
      ],
      [
        'log_setting.request_capture_original',
        values.log_setting.request_capture_original,
      ],
      [
        'log_setting.request_capture_upstream',
        values.log_setting.request_capture_upstream,
      ],
      [
        'log_setting.request_capture_response',
        values.log_setting.request_capture_response,
      ],
      [
        'log_setting.request_cache_enabled',
        values.log_setting.request_cache_enabled,
      ],
      [
        'log_setting.request_capture_max_body_kb',
        values.log_setting.request_capture_max_body_kb,
      ],
      [
        'log_setting.request_capture_retention_days',
        values.log_setting.request_capture_retention_days,
      ],
      [
        'log_setting.request_capture_full_retention_days',
        values.log_setting.request_capture_full_retention_days,
      ],
      [
        'system_task_setting.retention_days',
        values.system_task_setting.retention_days,
      ],
      ...cleanupSwitches.filter(([, enabled]) => enabled),
    ] as const
    try {
      for (const [key, value] of changes) {
        if (value === props.defaultValues[key]) continue
        await updateOption.mutateAsync({ key, value })
      }
    } catch {
      // The mutation reports the failure. Leave later settings unsaved.
    }
  }

  return (
    <SettingsSection title={t('Log Maintenance')} className='gap-6'>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={form.formState.isSubmitting}
            saveLabel='Save log settings'
          />
          <div
            role='group'
            aria-labelledby={recordingTitleId}
            className='flex min-w-0 flex-col gap-4'
          >
            <h4 id={recordingTitleId} className='font-medium'>
              {t('Log recording')}
            </h4>
            <FormField
              control={form.control}
              name='LogConsumeEnabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Record quota usage')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Track per-request consumption to power usage analytics. Keeping this on increases database writes.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                  <FormMessage />
                </SettingsSwitchItem>
              )}
            />
            <FormField
              control={form.control}
              name='log_setting.force_record_ip'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Record client IP for all logs')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Always save the client IP in request and error logs. While enabled, users cannot turn off IP recording in their privacy settings.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                  <FormMessage />
                </SettingsSwitchItem>
              )}
            />
            <FormField
              control={form.control}
              name='log_setting.request_capture_enabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>{t('Record request details')}</FormLabel>
                    <FormDescription>
                      {t(
                        'Store bounded request and upstream response bodies for administrators.'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                  <FormMessage />
                </SettingsSwitchItem>
              )}
            />
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='log_setting.request_cache_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Reuse cached responses')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Return a previous complete response when request content matches, excluding the model. The cache is shared across all users, requires request details, and does not charge cache hits.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                    <FormMessage />
                  </SettingsSwitchItem>
                )}
              />
              {(
                [
                  ['request_capture_original', 'Record original request body'],
                  ['request_capture_upstream', 'Record upstream request body'],
                  ['request_capture_response', 'Record upstream response body'],
                ] as const
              ).map(([name, label]) => (
                <FormField
                  key={name}
                  control={form.control}
                  name={`log_setting.${name}`}
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <FormLabel>{t(label)}</FormLabel>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                      <FormMessage />
                    </SettingsSwitchItem>
                  )}
                />
              ))}
              <FormField
                control={form.control}
                name='log_setting.request_capture_max_body_kb'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>
                      {t('Maximum captured body size (KB)')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div
            role='group'
            aria-labelledby={retentionTitleId}
            className='flex min-w-0 flex-col gap-4'
          >
            <h4 id={retentionTitleId} className='font-medium'>
              {t('Request retention')}
            </h4>
            {(
              [
                {
                  switchName:
                    'log_setting.request_capture_auto_cleanup_enabled',
                  switchLabel: t('Automatically clean request bodies'),
                  daysName: 'log_setting.request_capture_retention_days',
                  daysLabel: t('Request body retention (days)'),
                  description: t(
                    'Delete stored request and response bodies after the retention period. Capture metadata and usage logs are kept. Expired captures can no longer serve cached responses.'
                  ),
                },
                {
                  switchName:
                    'log_setting.request_capture_full_cleanup_enabled',
                  switchLabel: t('Automatically clean full request history'),
                  daysName: 'log_setting.request_capture_full_retention_days',
                  daysLabel: t('Full request history retention (days)'),
                  description: t(
                    'Delete captured records, their bodies, and usage and error logs older than the retention period. This removes channel and request success history and usage-log lookups for that period. Other log types are kept.'
                  ),
                },
              ] as const
            ).map((cleanup) => (
              <SettingsFormGrid key={cleanup.switchName}>
                <FormField
                  control={form.control}
                  name={cleanup.switchName}
                  render={({ field }) => (
                    <SettingsSwitchItem>
                      <SettingsSwitchContent>
                        <FormLabel>{cleanup.switchLabel}</FormLabel>
                        <FormDescription>{cleanup.description}</FormDescription>
                      </SettingsSwitchContent>
                      <FormControl>
                        <Switch
                          checked={field.value}
                          onCheckedChange={field.onChange}
                        />
                      </FormControl>
                      <FormMessage />
                    </SettingsSwitchItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name={cleanup.daysName}
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{cleanup.daysLabel}</FormLabel>
                      <FormControl>
                        <Input
                          type='number'
                          min={1}
                          step={1}
                          {...safeNumberFieldProps(field)}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </SettingsFormGrid>
            ))}
          </div>

          <Separator />

          <div
            role='group'
            aria-labelledby={searchTitleId}
            className='flex min-w-0 flex-col gap-4'
          >
            <h4 id={searchTitleId} className='font-medium'>
              {t('Log search and export')}
            </h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='log_setting.user_export_enabled'
                render={({ field }) => (
                  <SettingsSwitchItem>
                    <SettingsSwitchContent>
                      <FormLabel>{t('Allow users to export logs')}</FormLabel>
                      <FormDescription>
                        {t(
                          'Users can download their own logs from the usage log page. Administrators can always export.'
                        )}
                      </FormDescription>
                    </SettingsSwitchContent>
                    <FormControl>
                      <Switch
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                    <FormMessage />
                  </SettingsSwitchItem>
                )}
              />
              <FormField
                control={form.control}
                name='log_setting.max_range_days'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Longest log time range (days)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        step={1}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'The longest time range a user can view at once in the logs and on the dashboard, and the longest range any export can cover.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>

          <Separator />

          <div
            role='group'
            aria-labelledby={taskHistoryTitleId}
            className='flex min-w-0 flex-col gap-4'
          >
            <h4 id={taskHistoryTitleId} className='font-medium'>
              {t('System task records')}
            </h4>
            <SettingsFormGrid>
              <FormField
                control={form.control}
                name='system_task_setting.retention_days'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Keep finished tasks for (days)')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        step={1}
                        placeholder='30'
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t(
                        'Finished system tasks older than this are deleted automatically every day.'
                      )}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </SettingsFormGrid>
          </div>
        </SettingsForm>
      </Form>

      <Separator />

      <HistoryLogCleanup />

      <Separator />

      <ServerLogFiles />
    </SettingsSection>
  )
}
