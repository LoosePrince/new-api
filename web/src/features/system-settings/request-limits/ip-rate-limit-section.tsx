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
import { Plus, Search } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import * as z from 'zod'

import { Dialog } from '@/components/dialog'
import { StaticDataTable } from '@/components/data-table/static/static-data-table'
import { StaticRowActions } from '@/components/data-table/static/static-row-actions'
import { MultiSelect, type Option } from '@/components/multi-select'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'
import { safeNumberFieldProps } from '../utils/numeric-field'

const ipRateLimitSchema = z.object({
  rules: z.string(),
})

type IPRateLimitFormValues = z.infer<typeof ipRateLimitSchema>

type IPRateLimitSectionProps = {
  defaultValues: {
    rules: string
  }
  groupOptions: string[]
}

export type IPRateLimitRule = {
  id: number
  name: string
  count: number
  window_seconds: number
  groups?: string[]
  path_prefixes?: string[]
  scope: 'relay' | 'api' | 'web'
  enabled: boolean
  public: boolean
}

const RULE_FORM_ID = 'ip-rate-limit-rule-form'

// Common relay paths offered as suggestions; the control still accepts any
// prefix so new endpoints do not require a frontend change.
const PATH_PREFIX_OPTIONS: Option[] = [
  '/v1/chat/completions',
  '/v1/completions',
  '/v1/messages',
  '/v1/responses',
  '/v1/embeddings',
  '/v1/images/generations',
  '/v1/audio',
  '/v1/videos',
  '/v1/rerank',
].map((path) => ({ value: path, label: path }))

const ruleDialogSchema = z.object({
  name: z.string().trim().min(1).max(100),
  count: z.number().int().min(0).max(2147483647),
  windowSeconds: z.number().int().min(1).max(86400),
  scope: z.enum(['relay', 'api', 'web']),
  groups: z.string(),
  pathPrefixes: z.string(),
  enabled: z.boolean(),
  public: z.boolean(),
})

type RuleDialogValues = z.output<typeof ruleDialogSchema>
type RuleDialogInput = z.input<typeof ruleDialogSchema>

function parseRules(raw: string): IPRateLimitRule[] {
  try {
    const parsed = JSON.parse(raw || '[]') as unknown
    if (!Array.isArray(parsed)) return []
    return parsed.filter(
      (rule): rule is IPRateLimitRule =>
        !!rule &&
        typeof rule === 'object' &&
        typeof (rule as IPRateLimitRule).id === 'number' &&
        typeof (rule as IPRateLimitRule).name === 'string'
    )
  } catch {
    return []
  }
}

const splitList = (value: string) =>
  value
    .split(/[\n,]/)
    .map((entry) => entry.trim())
    .filter(Boolean)

function formatWindow(seconds: number) {
  if (seconds % 3600 === 0) return `${seconds / 3600}h`
  if (seconds % 60 === 0) return `${seconds / 60}m`
  return `${seconds}s`
}

export function IPRateLimitSection(props: IPRateLimitSectionProps) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const [searchText, setSearchText] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editData, setEditData] = useState<IPRateLimitRule | null>(null)

  const form = useForm<IPRateLimitFormValues>({
    resolver: zodResolver(ipRateLimitSchema),
    defaultValues: { rules: props.defaultValues.rules },
  })
  const defaultRules = props.defaultValues.rules
  useEffect(() => {
    form.reset({ rules: defaultRules })
  }, [form, defaultRules])

  const rulesValue = form.watch('rules')
  const rules = useMemo(() => parseRules(rulesValue), [rulesValue])
  const filteredRules = useMemo(() => {
    if (!searchText) return rules
    const keyword = searchText.toLowerCase()
    return rules.filter((rule) => rule.name.toLowerCase().includes(keyword))
  }, [rules, searchText])

  const writeRules = (next: IPRateLimitRule[]) => {
    form.setValue('rules', JSON.stringify(next, null, 2), {
      shouldDirty: true,
    })
  }

  const handleSaveRule = (values: RuleDialogValues) => {
    const groups = splitList(values.groups)
    const pathPrefixes = splitList(values.pathPrefixes)
    const next = rules.filter((rule) => rule.id !== editData?.id)
    next.push({
      id: editData?.id ?? Math.max(0, ...rules.map((rule) => rule.id)) + 1,
      name: values.name,
      count: values.count,
      window_seconds: values.windowSeconds,
      scope: values.scope,
      groups: groups.length > 0 ? groups : undefined,
      path_prefixes: pathPrefixes.length > 0 ? pathPrefixes : undefined,
      enabled: values.enabled,
      public: values.public,
    })
    writeRules(next)
    setDialogOpen(false)
  }

  const onSubmit = async (values: IPRateLimitFormValues) => {
    if (values.rules === props.defaultValues.rules) {
      toast.info(t('No changes to save'))
      return
    }
    await updateOption.mutateAsync({
      key: 'ip_rate_limit_setting.rules',
      value: values.rules,
    })
  }

  return (
    <SettingsSection title={t('IP Rate Limits')}>
      <Form {...form}>
        <form
          className='space-y-4'
          onSubmit={form.handleSubmit(onSubmit)}
        >
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            isSaving={updateOption.isPending}
            saveLabel='Save IP rate limits'
          />
          <p className='text-muted-foreground text-sm'>
            {t(
              'Every enabled rule applies at once, counting each client IP separately. A request is rejected when any matching rule is exceeded. Without Redis each instance counts on its own.'
            )}
          </p>
          <div className='flex items-center justify-between gap-4'>
            <div className='relative flex-1'>
              <Search className='text-muted-foreground absolute top-2.5 left-2.5 h-4 w-4' />
              <Input
                className='pl-9'
                placeholder={t('Search rules...')}
                value={searchText}
                onChange={(event) => setSearchText(event.target.value)}
              />
            </div>
            <Button
              type='button'
              onClick={() => {
                setEditData(null)
                setDialogOpen(true)
              }}
            >
              <Plus className='mr-2 h-4 w-4' />
              {t('Add rule')}
            </Button>
          </div>
          <StaticDataTable
            data={filteredRules}
            getRowKey={(rule) => rule.id}
            emptyContent={t('No IP rate limit rules configured')}
            columns={[
              {
                id: 'name',
                header: t('Rule'),
                cellClassName: 'font-medium',
                cell: (rule) => rule.name,
              },
              {
                id: 'scope',
                header: t('Scope'),
                cell: (rule) => t(scopeLabel(rule.scope)),
              },
              {
                id: 'groups',
                header: t('Group'),
                cell: (rule) =>
                  rule.groups?.length ? rule.groups.join(', ') : t('All groups'),
              },
              {
                id: 'limit',
                header: t('Maximum requests'),
                className: 'text-right',
                cellClassName: 'text-right font-mono',
                cell: (rule) =>
                  `${rule.count.toLocaleString()} / ${formatWindow(rule.window_seconds)}`,
              },
              {
                id: 'state',
                header: t('Status'),
                cell: (rule) =>
                  rule.enabled ? t('Enabled') : t('Disabled'),
              },
              {
                id: 'public',
                header: t('Public'),
                cell: (rule) => (rule.public ? t('Published') : '—'),
              },
              {
                id: 'actions',
                header: t('Actions'),
                className: 'text-right',
                cellClassName: 'text-right',
                cell: (rule) => (
                  <StaticRowActions
                    editLabel={t('Edit')}
                    deleteLabel={t('Delete')}
                    menuLabel={t('Open menu')}
                    onEdit={() => {
                      setEditData(rule)
                      setDialogOpen(true)
                    }}
                    onDelete={() =>
                      writeRules(rules.filter((item) => item.id !== rule.id))
                    }
                  />
                ),
              },
            ]}
          />
        </form>
      </Form>

      <RuleDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        editData={editData}
        groupOptions={props.groupOptions}
        onSave={handleSaveRule}
      />
    </SettingsSection>
  )
}

function scopeLabel(scope: IPRateLimitRule['scope']) {
  switch (scope) {
    case 'api':
      return 'Console API'
    case 'web':
      return 'Web pages'
    default:
      return 'Relay endpoints'
  }
}

type RuleDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  editData: IPRateLimitRule | null
  groupOptions: string[]
  onSave: (values: RuleDialogValues) => void
}

function RuleDialog(props: RuleDialogProps) {
  const { t } = useTranslation()
  const groupOptions = useMemo<Option[]>(
    () =>
      props.groupOptions.map((group) => ({ value: group, label: group })),
    [props.groupOptions]
  )
  const form = useForm<RuleDialogInput, unknown, RuleDialogValues>({
    resolver: zodResolver(ruleDialogSchema),
    defaultValues: {
      name: '',
      count: 60,
      windowSeconds: 60,
      scope: 'relay',
      groups: '',
      pathPrefixes: '',
      enabled: true,
      public: false,
    },
  })

  useEffect(() => {
    if (!props.open) return
    form.reset({
      name: props.editData?.name ?? '',
      count: props.editData?.count ?? 60,
      windowSeconds: props.editData?.window_seconds ?? 60,
      scope: props.editData?.scope ?? 'relay',
      groups: props.editData?.groups?.join(', ') ?? '',
      pathPrefixes: props.editData?.path_prefixes?.join(', ') ?? '',
      enabled: props.editData?.enabled ?? true,
      public: props.editData?.public ?? false,
    })
  }, [form, props.editData, props.open])

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={props.editData ? t('Edit IP rate limit rule') : t('Add IP rate limit rule')}
      description={t(
        'Each rule counts requests from one client IP inside its own fixed window.'
      )}
      contentClassName='sm:max-w-[540px]'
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
          <Button type='submit' form={RULE_FORM_ID}>
            {props.editData ? t('Update') : t('Add')}
          </Button>
        </>
      }
    >
      <Form {...form}>
        <form
          id={RULE_FORM_ID}
          className='space-y-4'
          onSubmit={form.handleSubmit(props.onSave)}
        >
          <FormField
            control={form.control}
            name='name'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Rule name')}</FormLabel>
                <FormControl>
                  <Input {...field} autoComplete='off' maxLength={100} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='grid gap-4 sm:grid-cols-2'>
            <FormField
              control={form.control}
              name='count'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Maximum requests')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={0}
                      step={1}
                      {...safeNumberFieldProps(field)}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='windowSeconds'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Window (seconds)')}</FormLabel>
                  <FormControl>
                    <Input
                      type='number'
                      min={1}
                      max={86400}
                      step={1}
                      {...safeNumberFieldProps(field)}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>
          <FormField
            control={form.control}
            name='scope'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Scope')}</FormLabel>
                <Select value={field.value} onValueChange={field.onChange}>
                  <FormControl>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value='relay'>{t('Relay endpoints')}</SelectItem>
                    <SelectItem value='api'>{t('Console API')}</SelectItem>
                    <SelectItem value='web'>{t('Web pages')}</SelectItem>
                  </SelectContent>
                </Select>
                <FormDescription>
                  {t(
                    'Relay endpoints covers every /v1 API key request; the console API and web pages cover the management UI.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='groups'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('User groups (optional)')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    options={groupOptions}
                    selected={splitList(field.value)}
                    onChange={(values) => field.onChange(values.join(', '))}
                    allowCreate
                    placeholder={t('Select groups')}
                    emptyText={t('No matching groups')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated. Empty applies the rule to every group.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name='pathPrefixes'
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t('Path prefixes (optional)')}</FormLabel>
                <FormControl>
                  <MultiSelect
                    options={PATH_PREFIX_OPTIONS}
                    selected={splitList(field.value)}
                    onChange={(values) => field.onChange(values.join(', '))}
                    allowCreate
                    placeholder={t('Select path prefixes')}
                    emptyText={t('No matching paths')}
                  />
                </FormControl>
                <FormDescription>
                  {t(
                    'Comma-separated paths the rule applies to. Empty matches every path in the scope.'
                  )}
                </FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
          <div className='grid gap-4 sm:grid-cols-2'>
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='flex flex-row items-center justify-between rounded-lg border p-3'>
                  <FormLabel>{t('Enabled')}</FormLabel>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='public'
              render={({ field }) => (
                <FormItem className='flex flex-row items-center justify-between rounded-lg border p-3'>
                  <FormLabel>{t('Show on home page')}</FormLabel>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </div>
        </form>
      </Form>
    </Dialog>
  )
}
