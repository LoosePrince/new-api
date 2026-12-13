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
import { useQueryClient } from '@tanstack/react-query'
import { Save } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { handleServerError } from '@/lib/handle-server-error'
import { cn } from '@/lib/utils'

import {
  useChannelModelOptions,
  useSaveChannelModelOptions,
  type ChannelModelOption,
  type ChannelModelOptionChange,
  type ChannelModelOverride,
} from './channel-model-api'

const PRICE_FIELDS = [
  { key: 'model_price', label: 'Per-request price' },
  { key: 'model_ratio', label: 'Model ratio' },
  { key: 'completion_ratio', label: 'Completion ratio' },
  { key: 'cache_ratio', label: 'Cache read ratio' },
  { key: 'create_cache_ratio', label: 'Cache write ratio' },
  { key: 'image_ratio', label: 'Image input ratio' },
  { key: 'audio_ratio', label: 'Audio input ratio' },
  { key: 'audio_completion_ratio', label: 'Audio output ratio' },
] as const

type PriceFieldKey = (typeof PRICE_FIELDS)[number]['key']

type OverrideDraft = Record<PriceFieldKey | 'context_length', string> & {
  description: string
  icon: string
  tags: string
  endpoints: string
}

const emptyDraft: OverrideDraft = {
  model_price: '',
  model_ratio: '',
  completion_ratio: '',
  cache_ratio: '',
  create_cache_ratio: '',
  image_ratio: '',
  audio_ratio: '',
  audio_completion_ratio: '',
  context_length: '',
  description: '',
  icon: '',
  tags: '',
  endpoints: '',
}

function draftFromConfig(config: ChannelModelOverride): OverrideDraft {
  const draft = { ...emptyDraft }
  for (const field of PRICE_FIELDS) {
    const value = config[field.key]
    if (value !== undefined) draft[field.key] = String(value)
  }
  if (config.context_length !== undefined) {
    draft.context_length = String(config.context_length)
  }
  draft.description = config.description ?? ''
  draft.icon = config.icon ?? ''
  draft.tags = config.tags ?? ''
  draft.endpoints = (config.endpoints ?? []).join(', ')
  return draft
}

type DraftResult = { config: ChannelModelOverride } | { error: string }

function configFromDraft(
  draft: OverrideDraft,
  t: (key: string) => string
): DraftResult {
  const config: ChannelModelOverride = {}
  for (const field of PRICE_FIELDS) {
    const raw = draft[field.key].trim()
    if (!raw) continue
    const value = Number(raw)
    if (!Number.isFinite(value) || value < 0) {
      return { error: `${t(field.label)} ${t('must be a non-negative number')}` }
    }
    config[field.key] = value
  }
  const contextLength = draft.context_length.trim()
  if (contextLength) {
    const value = Number(contextLength)
    if (!Number.isInteger(value) || value <= 0) {
      return {
        error: `${t('Context length')} ${t('must be a positive whole number')}`,
      }
    }
    config.context_length = value
  }
  if (draft.description.trim()) config.description = draft.description.trim()
  if (draft.icon.trim()) config.icon = draft.icon.trim()
  if (draft.tags.trim()) config.tags = draft.tags.trim()
  const endpoints = draft.endpoints
    .split(',')
    .map((entry) => entry.trim())
    .filter(Boolean)
  if (endpoints.length > 0) config.endpoints = endpoints
  return { config }
}

function configMatchesDraft(draft: OverrideDraft, config: ChannelModelOverride) {
  const result = configFromDraft(draft, (key) => key)
  return 'config' in result && JSON.stringify(result.config) === JSON.stringify(config)
}

function overrideSummary(config: ChannelModelOverride, t: (key: string) => string) {
  const parts: string[] = []
  if (config.model_price !== undefined) {
    parts.push(`${t('Per-request price')} ${config.model_price}`)
  }
  if (config.model_ratio !== undefined) {
    parts.push(`${t('Model ratio')} ${config.model_ratio}`)
  }
  if (
    [
      config.completion_ratio,
      config.cache_ratio,
      config.create_cache_ratio,
      config.image_ratio,
      config.audio_ratio,
      config.audio_completion_ratio,
    ].some((value) => value !== undefined)
  ) {
    parts.push(t('Output,cache,audio ratios'))
  }
  if (config.context_length !== undefined) {
    parts.push(`${t('Context length')} ${config.context_length}`)
  }
  const metadata = [config.description, config.icon, config.tags].filter(Boolean)
  if (metadata.length > 0 || config.endpoints?.length) {
    parts.push(t('Metadata'))
  }
  return parts
}

type ChannelModelOverridePanelProps = {
  modelName: string
}

export function ChannelModelOverridePanel(props: ChannelModelOverridePanelProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // Channel overrides load on demand: most price edits only touch the global
  // model price, and the list needs a full channel scan.
  const [expanded, setExpanded] = useState(false)
  const options = useChannelModelOptions(props.modelName, expanded)
  const save = useSaveChannelModelOptions(queryClient)
  const [editing, setEditing] = useState<ChannelModelOption | null>(null)
  const [clearing, setClearing] = useState<ChannelModelOption | null>(null)
  const [error, setError] = useState('')

  // A model served by no channel returns an empty page; tolerate an empty
  // payload so a stale or unexpected response still renders a table.
  const entries = Array.isArray(options.data?.entries) ? options.data.entries : []
  let emptyContent = t('No channel model overrides configured')
  if (options.isLoading) emptyContent = t('Loading...')
  if (options.data?.available === false) {
    emptyContent = t('No channel serves this model')
  }

  const submit = async (changes: ChannelModelOptionChange[]) => {
    // Unlisted channels (page two and later) are written with the same set
    // version, so the version comes from the model snapshot when available.
    await save.mutateAsync({
      model: props.modelName,
      expected_version: entries[0]?.version ?? '',
      changes,
    })
    await options.refetch()
    toast.success(t('Channel model settings saved'))
  }

  const handleSave = async (option: ChannelModelOption, draft: OverrideDraft) => {
    const result = configFromDraft(draft, t)
    if ('error' in result) {
      setError(result.error)
      return
    }
    setError('')
    try {
      await submit([{ channel_id: option.channel_id, config: result.config }])
      setEditing(null)
    } catch (caught) {
      handleServerError(caught)
    }
  }

  const handleClear = async (option: ChannelModelOption) => {
    try {
      await submit([{ channel_id: option.channel_id, config: {} }])
      setClearing(null)
    } catch (caught) {
      handleServerError(caught)
    }
  }

  return (
    <section aria-label={t('Channel model overrides')} className='space-y-2'>
      <div className='flex items-start justify-between gap-3'>
        <div className='min-w-0'>
          <h3 className='text-sm font-medium'>{t('Channel model overrides')}</h3>
          <p className='text-muted-foreground text-xs'>
            {t(
              'A channel override wins over the global model price, context length and metadata. Channels with identical overrides are listed under the same public model name.'
            )}
          </p>
        </div>
        <Button
          variant='outline'
          size='sm'
          aria-expanded={expanded}
          onClick={() => setExpanded((previous) => !previous)}
        >
          {expanded ? t('Hide') : t('Show channel overrides')}
        </Button>
      </div>

      {expanded && options.isError && (
        <p role='alert' className='text-destructive text-sm'>
          {options.error.message}
        </p>
      )}
      {expanded && !options.isError && (
        <StaticDataTable
          data={entries}
          getRowKey={(option) => option.channel_id}
          emptyContent={emptyContent}
          columns={[
            {
              id: 'channel',
              header: t('Channel'),
              cell: (option) => (
                <span className='truncate'>
                  {option.channel_name
                    ? `${option.channel_name} (#${option.channel_id})`
                    : `#${option.channel_id}`}
                </span>
              ),
            },
            {
              id: 'override',
              header: t('Override'),
              cell: (option) => {
                const summary = overrideSummary(option.config, t)
                if (summary.length === 0) {
                  return (
                    <span className='text-muted-foreground'>
                      {t('Inherits the global configuration')}
                    </span>
                  )
                }
                return <span className='font-mono text-xs'>{summary.join(' · ')}</span>
              },
            },
            {
              id: 'actions',
              header: t('Actions'),
              className: 'text-right',
              cellClassName: 'text-right',
              cell: (option) => (
                <div className='flex justify-end gap-1'>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    onClick={() => {
                      setError('')
                      setEditing(option)
                    }}
                  >
                    {t('Edit')}
                  </Button>
                  <Button
                    type='button'
                    variant='ghost'
                    size='sm'
                    className='text-destructive hover:text-destructive'
                    disabled={overrideSummary(option.config, t).length === 0}
                    onClick={() => setClearing(option)}
                  >
                    {t('Reset')}
                  </Button>
                </div>
              ),
            },
          ]}
        />
      )}

      <OverrideDialog
        option={editing}
        onOpenChange={(open) => {
          if (!open) setEditing(null)
        }}
        error={error}
        isSaving={save.isPending}
        onSave={handleSave}
      />
      <ConfirmDialog
        open={clearing !== null}
        onOpenChange={(open) => {
          if (!open) setClearing(null)
        }}
        title={t('Reset channel model override')}
        desc={t(
          'This channel returns to the global model price, context length and metadata.'
        )}
        confirmText={t('Reset')}
        destructive
        isLoading={save.isPending}
        handleConfirm={() => {
          if (clearing) void handleClear(clearing)
        }}
      />
    </section>
  )
}

type OverrideDialogProps = {
  option: ChannelModelOption | null
  onOpenChange: (open: boolean) => void
  error: string
  isSaving: boolean
  onSave: (option: ChannelModelOption, draft: OverrideDraft) => Promise<void>
}

function OverrideDialog(props: OverrideDialogProps) {
  const { t } = useTranslation()
  const { option } = props
  const formId = `channel-model-override-${option?.channel_id ?? 'none'}`
  return (
    <Dialog
      open={option !== null}
      onOpenChange={props.onOpenChange}
      title={`${t('Edit channel model override')} · ${
        option?.channel_name ?? `#${option?.channel_id ?? ''}`
      }`}
      description={t(
        'Leave a field empty to inherit the global model configuration.'
      )}
      contentClassName='sm:max-w-2xl'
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
          <Button type='submit' form={formId} disabled={props.isSaving}>
            <Save className='mr-2 size-4' aria-hidden='true' />
            {props.isSaving ? t('Saving...') : t('Save')}
          </Button>
        </>
      }
    >
      {option && (
        <OverrideForm
          key={`${option.channel_id}-${option.version}`}
          formId={formId}
          option={option}
          error={props.error}
          onSubmit={(draft) => void props.onSave(option, draft)}
        />
      )}
    </Dialog>
  )
}

type OverrideFormProps = {
  formId: string
  option: ChannelModelOption
  error: string
  onSubmit: (draft: OverrideDraft) => void
}

function OverrideForm(props: OverrideFormProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<OverrideDraft>(() =>
    draftFromConfig(props.option.config)
  )
  const identical = configMatchesDraft(draft, props.option.config)
  const update = (key: keyof OverrideDraft, value: string) =>
    setDraft((previous) => ({ ...previous, [key]: value }))

  return (
    <form
      id={props.formId}
      className='space-y-4'
      onSubmit={(event) => {
        event.preventDefault()
        props.onSubmit(draft)
      }}
    >
      <div className='grid gap-3 sm:grid-cols-2'>
        {PRICE_FIELDS.map((field) => (
          <div key={field.key} className='grid gap-1.5'>
            <Label htmlFor={`${props.formId}-${field.key}`}>
              {t(field.label)}
            </Label>
            <Input
              id={`${props.formId}-${field.key}`}
              inputMode='decimal'
              placeholder={t('Inherit')}
              value={draft[field.key]}
              onChange={(event) => update(field.key, event.target.value)}
            />
          </div>
        ))}
        <div className='grid gap-1.5'>
          <Label htmlFor={`${props.formId}-context_length`}>
            {t('Context length (tokens)')}
          </Label>
          <Input
            id={`${props.formId}-context_length`}
            inputMode='numeric'
            placeholder={t('Inherit')}
            value={draft.context_length}
            onChange={(event) => update('context_length', event.target.value)}
          />
        </div>
      </div>
      <div className='grid gap-3 sm:grid-cols-3'>
        <div className='grid gap-1.5'>
          <Label htmlFor={`${props.formId}-icon`}>{t('Icon')}</Label>
          <Input
            id={`${props.formId}-icon`}
            placeholder={t('Inherit')}
            value={draft.icon}
            onChange={(event) => update('icon', event.target.value)}
          />
        </div>
        <div className='grid gap-1.5 sm:col-span-2'>
          <Label htmlFor={`${props.formId}-tags`}>{t('Tags')}</Label>
          <Input
            id={`${props.formId}-tags`}
            placeholder={t('Inherit')}
            value={draft.tags}
            onChange={(event) => update('tags', event.target.value)}
          />
        </div>
      </div>
      <div className='grid gap-1.5'>
        <Label htmlFor={`${props.formId}-endpoints`}>{t('Endpoints')}</Label>
        <Input
          id={`${props.formId}-endpoints`}
          placeholder={t('Inherit')}
          value={draft.endpoints}
          onChange={(event) => update('endpoints', event.target.value)}
        />
        <p className='text-muted-foreground text-xs'>
          {t('Comma-separated endpoint names.')}
        </p>
      </div>
      <div className='grid gap-1.5'>
        <Label htmlFor={`${props.formId}-description`}>
          {t('Description')}
        </Label>
        <Textarea
          id={`${props.formId}-description`}
          className={cn('min-h-20')}
          placeholder={t('Inherit')}
          value={draft.description}
          onChange={(event) => update('description', event.target.value)}
        />
      </div>
      {identical && (
        <p className='text-muted-foreground text-xs'>
          {t('Nothing changed on this channel yet.')}
        </p>
      )}
      {props.error && (
        <p role='alert' className='text-destructive text-sm'>
          {props.error}
        </p>
      )}
    </form>
  )
}
