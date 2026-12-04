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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { LogSettingsSection } from '../log-settings-section'

function Fixture() {
  const [container, setContainer] = useState<HTMLDivElement | null>(null)
  return (
    <>
      <div ref={setContainer} />
      <SettingsPageProvider actionsContainer={container}>
        <LogSettingsSection
          defaultValues={{
            LogConsumeEnabled: true,
            'log_setting.user_export_enabled': true,
            'log_setting.force_record_ip': false,
            'log_setting.max_range_days': 30,
            'log_setting.request_capture_enabled': false,
            'log_setting.request_capture_original': true,
            'log_setting.request_capture_upstream': true,
            'log_setting.request_capture_response': true,
            'log_setting.request_cache_enabled': false,
            'log_setting.request_capture_max_body_kb': 256,
            'log_setting.request_capture_retention_days': 30,
            'log_setting.request_capture_auto_cleanup_enabled': false,
            'log_setting.request_capture_full_retention_days': 30,
            'log_setting.request_capture_full_cleanup_enabled': false,
            'system_task_setting.retention_days': 30,
          }}
        />
      </SettingsPageProvider>
    </>
  )
}

async function renderSettings() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <Fixture />
    </QueryClientProvider>
  )
  return screen.findByRole('spinbutton', {
    name: 'Longest log time range (days)',
  })
}

beforeEach(() => {
  vi.spyOn(api, 'get').mockImplementation(async (url) => ({
    data: {
      success: true,
      data:
        url === '/api/performance/logs'
          ? { enabled: true, log_dir: '/var/log/new-api', file_count: 3 }
          : null,
    },
  }))
  vi.spyOn(api, 'put').mockResolvedValue({ data: { success: true } })
})

test('the page shows the log modules in order, each with its own controls', async () => {
  await renderSettings()

  expect(
    screen.getAllByRole('heading', { level: 4 }).map((h) => h.textContent)
  ).toEqual([
    'Log recording',
    'Request retention',
    'Log search and export',
    'System task records',
    'Clean history logs',
    'Request record management',
    'Server Log Management',
  ])
  const recording = screen.getByRole('group', { name: 'Log recording' })
  expect(within(recording).getAllByRole('switch')).toHaveLength(7)
  expect(
    within(recording).getByRole('switch', { name: 'Record quota usage' })
  ).toBeVisible()
  expect(
    within(recording).getByRole('switch', {
      name: 'Record client IP for all logs',
    })
  ).toBeVisible()
  const search = screen.getByRole('group', { name: 'Log search and export' })
  expect(
    within(search).getByRole('switch', { name: 'Allow users to export logs' })
  ).toBeVisible()
  expect(
    within(search).getByRole('spinbutton', {
      name: 'Longest log time range (days)',
    })
  ).toBeVisible()
  const tasks = screen.getByRole('group', { name: 'System task records' })
  expect(
    within(tasks).getByRole('spinbutton', {
      name: 'Keep finished tasks for (days)',
    })
  ).toHaveValue(30)
  const cleanup = screen.getByRole('group', { name: 'Clean history logs' })
  expect(
    within(cleanup).getByRole('button', { name: 'Clean logs' })
  ).toBeVisible()
  const server = screen.getByRole('group', { name: 'Server Log Management' })
  expect(
    await within(server).findByRole('button', { name: 'Clean Up Log Files' })
  ).toBeVisible()
})

test('confirming a history cleanup starts the task and shows its progress in that module', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        task_id: 'systask_1',
        status: 'running',
        state: { total: 40, processed: 10, progress: 25, remaining: 30 },
      },
    },
  })
  await renderSettings()
  const cleanup = screen.getByRole('group', { name: 'Clean history logs' })

  await user.click(within(cleanup).getByRole('button', { name: 'Clean logs' }))
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Delete logs',
    })
  )

  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith(
      '/api/system-task/log-cleanup',
      null,
      { params: { target_timestamp: expect.any(Number) } }
    )
  )
  expect(
    await screen.findByText('10 of 40 log entries processed.')
  ).toBeVisible()
  expect(
    within(cleanup).getByRole('button', { name: 'Cleaning...' })
  ).toBeDisabled()
})

test('clear all request records requires confirmation and starts the shared cleanup task', async () => {
  const user = userEvent.setup()
  vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        task_id: 'systask_2',
        status: 'running',
        payload: { request_history: true },
        state: { total: 20, processed: 5, progress: 25, remaining: 15 },
      },
    },
  })
  await renderSettings()
  const clear = screen.getByRole('button', {
    name: 'Clear all request records',
  })
  await user.click(clear)
  const dialog = await screen.findByRole('alertdialog', {
    name: 'Clear all request records',
  })
  expect(dialog).toHaveAccessibleDescription(
    /channel and request success history and usage-log lookups/
  )
  expect(api.post).not.toHaveBeenCalled()
  await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))
  expect(api.post).not.toHaveBeenCalled()

  await user.click(clear)
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', {
      name: 'Delete records',
    })
  )

  await waitFor(() =>
    expect(api.post).toHaveBeenCalledExactlyOnceWith(
      '/api/system-task/log-cleanup',
      null,
      { params: { all_request_history: true } }
    )
  )
  expect(
    await screen.findByRole('progressbar', { name: 'Log cleanup progress' })
  ).toHaveAttribute('aria-valuenow', '25')
  expect(screen.getByText('5 of 20 log entries processed.')).toBeVisible()
  expect(
    screen.getByText(
      'Usage and error log entries are counted after captured records and bodies are deleted.'
    )
  ).toBeVisible()
  expect(clear).toBeDisabled()
  expect(
    within(screen.getByRole('group', { name: 'Clean history logs' })).getByRole(
      'button',
      { name: 'Cleaning...' }
    )
  ).toBeDisabled()
})

test.each([
  {
    cleanup: 'Automatically clean request bodies',
    retention: 'Request body retention (days)',
    enableKey: 'log_setting.request_capture_auto_cleanup_enabled',
    daysKey: 'log_setting.request_capture_retention_days',
  },
  {
    cleanup: 'Automatically clean full request history',
    retention: 'Full request history retention (days)',
    enableKey: 'log_setting.request_capture_full_cleanup_enabled',
    daysKey: 'log_setting.request_capture_full_retention_days',
  },
])(
  'enabling $cleanup saves only its days first, then its switch',
  async ({ cleanup, retention, enableKey, daysKey }) => {
    const user = userEvent.setup()
    await renderSettings()
    const enabled = screen.getByRole('switch', { name: cleanup })
    const days = screen.getByRole('spinbutton', { name: retention })
    expect(enabled).not.toBeChecked()
    expect(days).toHaveValue(30)

    fireEvent.change(days, { target: { value: '12' } })
    await user.click(enabled)
    await user.click(screen.getByRole('button', { name: 'Save log settings' }))

    await waitFor(() => expect(api.put).toHaveBeenCalledTimes(2))
    expect(api.put).toHaveBeenNthCalledWith(1, '/api/option/', {
      key: daysKey,
      value: 12,
    })
    expect(api.put).toHaveBeenNthCalledWith(2, '/api/option/', {
      key: enableKey,
      value: true,
    })
  }
)

test('a rejected retention change leaves full history cleanup disabled', async () => {
  const user = userEvent.setup()
  vi.mocked(api.put).mockResolvedValueOnce({
    data: { success: false, message: 'Could not save retention' },
  })
  await renderSettings()
  const days = screen.getByRole('spinbutton', {
    name: 'Full request history retention (days)',
  })
  const enabled = screen.getByRole('switch', {
    name: 'Automatically clean full request history',
  })
  fireEvent.change(days, { target: { value: '12' } })
  await user.click(enabled)
  await user.click(screen.getByRole('button', { name: 'Save log settings' }))

  await waitFor(() => {
    expect(api.put).toHaveBeenCalledExactlyOnceWith('/api/option/', {
      key: 'log_setting.request_capture_full_retention_days',
      value: 12,
    })
    expect(
      screen.getByRole('button', { name: 'Save log settings' })
    ).toBeEnabled()
  })
})

test('saving sends only the log export settings that changed', async () => {
  const user = userEvent.setup()
  const days = await renderSettings()
  expect(days).toHaveValue(30)

  await user.click(
    screen.getByRole('switch', { name: 'Allow users to export logs' })
  )
  fireEvent.change(days, { target: { value: '90' } })
  await user.click(screen.getByRole('button', { name: 'Save log settings' }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(2))
  expect(api.put).toHaveBeenCalledWith('/api/option/', {
    key: 'log_setting.user_export_enabled',
    value: false,
  })
  expect(api.put).toHaveBeenCalledWith('/api/option/', {
    key: 'log_setting.max_range_days',
    value: 90,
  })
})

test('saving sends the forced IP recording setting when it changes', async () => {
  const user = userEvent.setup()
  await renderSettings()

  await user.click(
    screen.getByRole('switch', { name: 'Record client IP for all logs' })
  )
  await user.click(screen.getByRole('button', { name: 'Save log settings' }))

  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  expect(api.put).toHaveBeenCalledWith('/api/option/', {
    key: 'log_setting.force_record_ip',
    value: true,
  })
})

test('a time range under one day shows a field error and is not saved', async () => {
  const user = userEvent.setup()
  const days = await renderSettings()

  fireEvent.change(days, { target: { value: '0' } })
  await user.click(screen.getByRole('button', { name: 'Save log settings' }))

  await waitFor(() => expect(days).toHaveAttribute('aria-invalid', 'true'))
  expect(api.put).not.toHaveBeenCalled()
})

test('the task retention saves whole days and rejects less than one day', async () => {
  const user = userEvent.setup()
  await renderSettings()
  const retention = screen.getByRole('spinbutton', {
    name: 'Keep finished tasks for (days)',
  })
  const save = screen.getByRole('button', { name: 'Save log settings' })

  fireEvent.change(retention, { target: { value: '0' } })
  await user.click(save)
  await waitFor(() => expect(retention).toHaveAttribute('aria-invalid', 'true'))
  expect(api.put).not.toHaveBeenCalled()

  fireEvent.change(retention, { target: { value: '7' } })
  await user.click(save)
  await waitFor(() => expect(api.put).toHaveBeenCalledTimes(1))
  expect(api.put).toHaveBeenCalledWith('/api/option/', {
    key: 'system_task_setting.retention_days',
    value: 7,
  })
})
