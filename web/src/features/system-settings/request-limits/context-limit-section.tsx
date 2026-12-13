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
import { useQuery } from '@tanstack/react-query'
import { Plus, Search } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import * as z from 'zod'

import { Dialog } from '@/components/dialog'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { MultiSelect } from '@/components/multi-select'
import { Button } from '@/components/ui/button'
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
import { Switch } from '@/components/ui/switch'
import { getModels } from '@/features/models/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'

const contextLimitSchema = z.object({
  enabled: z.boolean(),
  defaultContextLength: z.number().int().min(0).max(2147483647),
  modelLimits: z.string(),
})

type ContextLimitFormValues = z.infer<typeof contextLimitSchema>

type ContextLimitSectionProps = {
  defaultValues: {
    enabled: boolean
    defaultContextLength: number
    modelLimits: string
  }
}

type ModelLimitEntry = {
  model: string
  limit: number
}

const MODEL_LIMIT_FORM_ID = 'model-context-limit-form'

const modelLimitDialogSchema = z.object({
  model: z.string().trim().min(1),
  limit: z.number().int().min(1).max(2147483647),
})

type ModelLimitDialogValues = z.output<typeof modelLimitDialogSchema>

function parseModelLimits(raw: string): ModelLimitEntry[] {
  try {
    const parsed = JSON.parse(raw || '{}') as Record<string, unknown>
    return Object.entries(parsed)
      .filter((entry): entry is [string, number] => {
        const value = entry[1]
        return typeof value === 'number' && Number.isFinite(value)
      })
      .map(([model, limit]) => ({ model, limit }))
      .sort((left, right) => left.model.localeCompare(right.model))
  } catch {
    return []
  }
}

export function ContextLimitSection(props: ContextLimitSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  // Offer the models this deployment serves, but let the editor type any name
  // so a limit can be prepared before the model reaches a channel.
  const modelsQuery = useQuery({
    queryKey: ['context-limit-models'],
    queryFn: async () => {
      const names = new Set<string>()
      let page = 1
      while (page > 0) {
        const response = requireServerSuccess(
          await getModels({ include_channel_models: true, p: page, page_size: 100 })
        )
        const items = response.data?.items ?? []
        for (const item of items) names.add(item.model_name)
        const total = response.data?.total ?? items.length
        page = items.length > 0 && names.size < total ? page + 1 : 0
      }
      return [...names].sort()
    },
    staleTime: 5 * 60 * 1000,
  })
  const modelOptions = useMemo(
    () =>
      (modelsQuery.data ?? []).map((name) => ({ value: name, label: name })),
    [modelsQuery.data]
  )
  const [searchText, setSearchText] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editData, setEditData] = useState<ModelLimitEntry | null>(null)

  const form = useForm<ContextLimitFormValues>({
    resolver: zodResolver(contextLimitSchema),
    defaultValues: {
      enabled: props.defaultValues.enabled,
      defaultContextLength: props.defaultValues.defaultContextLength,
      modelLimits: props.defaultValues.modelLimits,
    },
  })

  const defaultEnabled = props.defaultValues.enabled
  const defaultContextLength = props.defaultValues.defaultContextLength
  const defaultModelLimits = props.defaultValues.modelLimits
  useEffect(() => {
    form.reset({
      enabled: defaultEnabled,
      defaultContextLength,
      modelLimits: defaultModelLimits,
    })
  }, [form, defaultEnabled, defaultContextLength, defaultModelLimits])

  const enabled = form.watch('enabled')
  const modelLimitsValue = form.watch('modelLimits')
  const modelLimits = useMemo(
    () => parseModelLimits(modelLimitsValue),
    [modelLimitsValue]
  )
  const filteredModelLimits = useMemo(() => {
    if (!searchText) return modelLimits
    const keyword = searchText.toLowerCase()
    return modelLimits.filter((entry) =>
      entry.model.toLowerCase().includes(keyword)
    )
  }, [modelLimits, searchText])

  const writeModelLimits = (entries: ModelLimitEntry[]) => {
    const map = Object.fromEntries(
      entries.map((entry) => [entry.model, entry.limit])
    )
    form.setValue('modelLimits', JSON.stringify(map, null, 2), {
      shouldDirty: true,
    })
  }

  const handleSaveModelLimit = (values: ModelLimitDialogValues) => {
    const next = modelLimits.filter(
      (entry) => entry.model !== editData?.model && entry.model !== values.model
    )
    next.push({ model: values.model, limit: values.limit })
    writeModelLimits(next.sort((left, right) => left.model.localeCompare(right.model)))
    setDialogOpen(false)
  }

  const handleDeleteModelLimit = (model: string) => {
    writeModelLimits(modelLimits.filter((entry) => entry.model !== model))
  }

  const onSubmit = async (values: ContextLimitFormValues) => {
    const updates: Array<{ key: string; value: string }> = []
    if (values.enabled !== props.defaultValues.enabled) {
      updates.push({
        key: 'context_limit_setting.enabled',
        value: String(values.enabled),
      })
    }
    if (values.defaultContextLength !== props.defaultValues.defaultContextLength) {
      updates.push({
        key: 'context_limit_setting.default_context_length',
        value: String(values.defaultContextLength),
      })
    }
    if (values.modelLimits !== props.defaultValues.modelLimits) {
      updates.push({
        key: 'context_limit_setting.model_context_lengths',
        value: values.modelLimits,
      })
    }
    for (const update of updates) {
      await updateOption.mutateAsync(update)
    }
  }

  return (
    <SettingsSection title={t('Context Length Limits')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)}>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save context limits'
          />
          <FormField
            control={form.control}
            name='enabled'
            render={({ field }) => (
              <SettingsSwitchItem>
                <SettingsSwitchContent>
                  <FormLabel>{t('Enable context length limits')}</FormLabel>
                  <FormDescription>
                    {t(
                      'Reject requests whose input tokens plus requested output tokens exceed the model context window.'
                    )}
                  </FormDescription>
                </SettingsSwitchContent>
                <FormControl>
                  <Switch
                    checked={field.value}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </SettingsSwitchItem>
            )}
          />
          <FormField
            control={form.control}
            name='defaultContextLength'
            render={({ field }) => (
              <FormItem className='max-w-md'>
                <FormLabel>{t('Default context length')}</FormLabel>
                <FormControl>
                  <Input
                    type='number'
                    min={0}
                    step={1}
                    disabled={!enabled}
                    {...safeNumberFieldProps(field)}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Applied to every model without a specific limit. 0 disables the default while keeping per-model limits.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='space-y-3'>
            <div className='flex items-center justify-between gap-4'>
              <div className='min-w-0'>
                <div className='text-sm font-medium'>
                  {t('Per-model context limits')}
                </div>
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'A model entry overrides the default; a channel-model override takes precedence over both.'
                  )}
                </p>
              </div>
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={!enabled}
                onClick={() => {
                  setEditData(null)
                  setDialogOpen(true)
                }}
              >
                <Plus className='mr-2 h-4 w-4' />
                {t('Add model limit')}
              </Button>
            </div>
            <div className='relative'>
              <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
              <Input
                className='pl-9'
                placeholder={t('Search models...')}
                value={searchText}
                onChange={(event) => setSearchText(event.target.value)}
              />
            </div>
            <StaticDataTable
              data={filteredModelLimits}
              getRowKey={(entry) => entry.model}
              emptyContent={t('No per-model context limits configured')}
              columns={[
                {
                  id: 'model',
                  header: t('Model'),
                  cellClassName: 'font-mono text-xs',
                  cell: (entry) => entry.model,
                },
                {
                  id: 'limit',
                  header: t('Context length'),
                  className: 'text-right',
                  cellClassName: 'text-right font-mono',
                  cell: (entry) => entry.limit.toLocaleString(),
                },
                {
                  id: 'actions',
                  header: t('Actions'),
                  className: 'text-right',
                  cellClassName: 'text-right',
                  cell: (entry) => (
                    <StaticRowActions
                      editLabel={t('Edit')}
                      deleteLabel={t('Delete')}
                      menuLabel={t('Open menu')}
                      onEdit={() => {
                        setEditData(entry)
                        setDialogOpen(true)
                      }}
                      onDelete={() => handleDeleteModelLimit(entry.model)}
                    />
                  ),
                },
              ]}
            />
          </div>
        </SettingsForm>
      </Form>

      <ModelLimitDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        editData={editData}
        modelOptions={modelOptions}
        onSave={handleSaveModelLimit}
      />
    </SettingsSection>
  )
}

type ModelLimitDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  editData: ModelLimitEntry | null
  modelOptions: { value: string; label: string }[]
  onSave: (values: ModelLimitDialogValues) => void
}

function ModelLimitDialog(props: ModelLimitDialogProps) {
  const { t } = useTranslation()
  const form = useForm<ModelLimitDialogValues>({
    resolver: zodResolver(modelLimitDialogSchema),
    defaultValues: { model: '', limit: 128000 },
  })

  useEffect(() => {
    if (props.open) {
      form.reset({
        model: props.editData?.model ?? '',
        limit: props.editData?.limit ?? 128000,
      })
    }
  }, [form, props.editData, props.open])

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={props.editData ? t('Edit model limit') : t('Add model limit')}
      description={t(
        'Requests using this model are rejected when input plus requested output exceeds the limit.'
      )}
      contentClassName='sm:max-w-[460px]'
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button type='submit' form={MODEL_LIMIT_FORM_ID}>
            {props.editData ? t('Update') : t('Add')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <form
          id={MODEL_LIMIT_FORM_ID}
          className='space-y-4'
          onSubmit={form.handleSubmit(props.onSave)}
        >
          <FormField
            control={form.control}
            name='model'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Model name')}</FormLabel>
                <FormControl>
                  {/* One model per entry: keep the last picked or typed value. */}
                  <MultiSelect
                    options={props.modelOptions}
                    selected={field.value ? [field.value] : []}
                    onChange={(values) => field.onChange(values.at(-1) ?? '')}
                    allowCreate
                    placeholder={t('Select a model')}
                    emptyText={t('No matching models')}
                  />
                </FormControl>
                <FormDescription>
                  {t('Choose a served model or type any model name.')}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='limit'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Context length (tokens)')}</FormLabel>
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
        </form>
      </Form>
    </Dialog>
  )
}
