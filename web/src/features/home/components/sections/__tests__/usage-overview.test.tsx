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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { NotificationPopover } from '@/components/notification-popover'
import { useNotifications } from '@/hooks/use-notifications'
import { api } from '@/lib/api'
import { STATUS_QUERY_KEY } from '@/lib/status-query'
import { useNotificationStore } from '@/stores/notification-store'

import type { PublicUsageTrend } from '../../../types'
import { UsageOverview } from '../usage-overview'

const notice = 'Service notice with a **maintenance window**.'
const announcements = [
  { id: 1, title: 'Release notes', content: 'Full release notes' },
  { id: 2, title: 'Maintenance', content: 'Full maintenance timeline entry' },
]

function UsageOverviewWithBell() {
  const notifications = useNotifications()
  return (
    <>
      <NotificationPopover
        open={notifications.popoverOpen}
        onOpenChange={notifications.setPopoverOpen}
        unreadCount={notifications.unreadCount}
        activeTab={notifications.activeTab}
        onTabChange={notifications.setActiveTab}
        notice={notifications.notice}
        announcements={notifications.announcements}
        selectedAnnouncementKey={notifications.selectedAnnouncementKey}
        loading={notifications.loading}
      />
      <UsageOverview notifications={notifications} />
    </>
  )
}

let client: QueryClient | undefined

afterEach(() => {
  client?.clear()
  useNotificationStore.setState(useNotificationStore.getInitialState())
  localStorage.removeItem('notification-storage')
  vi.restoreAllMocks()
})

function renderOverview({
  enabled = true,
  trend,
}: {
  enabled?: boolean
  trend: () => Promise<PublicUsageTrend>
}) {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  client.setQueryData(STATUS_QUERY_KEY, {
    public_usage_overview_enabled: enabled,
    announcements_enabled: true,
    announcements,
  })
  const get = vi.spyOn(api, 'get').mockImplementation(async (url) => {
    if (url === '/api/notice') return { data: { success: true, data: notice } }
    if (url === '/api/public/usage-trend') {
      return { data: { success: true, data: await trend() } }
    }
    throw new Error(`Unexpected request: ${url}`)
  })
  render(
    <QueryClientProvider client={client}>
      <UsageOverviewWithBell />
    </QueryClientProvider>
  )
  return get
}

const emptyTrend = async (): Promise<PublicUsageTrend> => ({
  enabled: true,
  points: [{ date: '2024-03-01', cumulative_tokens: 0, success_rate: null }],
})

it('keeps the bell but does not request trends when the overview is off', async () => {
  const get = renderOverview({ enabled: false, trend: emptyTrend })
  await waitFor(() =>
    expect(get).toHaveBeenCalledWith('/api/notice', expect.anything())
  )
  expect(get).not.toHaveBeenCalledWith('/api/public/usage-trend')
  expect(
    screen.queryByRole('region', { name: 'Usage trends and announcements' })
  ).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Notifications' })).toBeVisible()
})

it('shows loading and then the empty state without hiding the notice', async () => {
  const pending: { resolve?: (value: PublicUsageTrend) => void } = {}
  const promise = new Promise<PublicUsageTrend>((resolve) => {
    pending.resolve = resolve
  })
  renderOverview({ trend: () => promise })
  expect(screen.getAllByText('Loading...').length).toBeGreaterThan(0)
  pending.resolve?.(await emptyTrend())
  expect(await screen.findByText('No data')).toBeVisible()
  expect(
    await within(screen.getByRole('region', { name: 'Notice' })).findByRole(
      'button',
      { name: /maintenance window/i }
    )
  ).toBeVisible()
})

it('shows a chart error without hiding timeline items', async () => {
  renderOverview({
    trend: async () => {
      throw new Error('Request failed')
    },
  })
  expect(await screen.findByRole('status')).toHaveTextContent(
    'Usage trends are temporarily unavailable.'
  )
  expect(
    within(screen.getByRole('region', { name: 'Timeline' })).getByRole(
      'button',
      { name: 'Maintenance' }
    )
  ).toBeVisible()
})

it('shows cumulative token totals and distinguishes no requests from a zero success rate', async () => {
  const user = userEvent.setup()
  renderOverview({
    trend: async () => ({
      enabled: true,
      points: [
        { date: '2024-03-01', cumulative_tokens: 1_000_000, success_rate: 0 },
        { date: '2024-03-02', cumulative_tokens: 1_010_000, success_rate: 100 },
        {
          date: '2024-03-03',
          cumulative_tokens: 1_010_000,
          success_rate: null,
        },
      ],
    }),
  })
  const tableToggle = await screen.findByRole(
    'button',
    { name: 'View data table' },
    { timeout: 15_000 }
  )
  expect(
    screen.getAllByRole('group', { name: 'Daily usage chart' })
  ).toHaveLength(1)
  expect(screen.getByText('Cumulative tokens')).toBeVisible()
  expect(screen.getByText('Final success rate')).toBeVisible()
  await user.click(tableToggle)
  const table = await screen.findByRole('table', { name: 'Daily usage trends' })
  expect(
    within(table).getByRole('columnheader', { name: 'Cumulative tokens' })
  ).toBeVisible()
  const firstDay = within(table).getByRole('row', { name: /Mar 1 / })
  expect(
    within(firstDay).getByRole('cell', { name: '1,000,000' })
  ).toBeVisible()
  expect(within(firstDay).getByRole('cell', { name: '0%' })).toBeVisible()
  const secondDay = within(table).getByRole('row', { name: /Mar 2 / })
  expect(
    within(secondDay).getByRole('cell', { name: '1,010,000' })
  ).toBeVisible()
  expect(within(secondDay).getByRole('cell', { name: '100%' })).toBeVisible()
  const dayWithoutRequests = within(table).getByRole('row', { name: /Mar 3 / })
  expect(
    within(dayWithoutRequests).getByRole('cell', { name: '1,010,000' })
  ).toBeVisible()
  expect(
    within(dayWithoutRequests).getByRole('cell', { name: 'No data' })
  ).toBeVisible()
})

it('opens the full notice from the notice pane in the shared bell', async () => {
  const user = userEvent.setup()
  renderOverview({ trend: emptyTrend })
  const pane = screen.getByRole('region', { name: 'Notice' })
  const preview = await within(pane).findByRole('button', {
    name: /maintenance window/i,
  })
  expect(preview.closest('[data-slot="scroll-area"]')).toHaveClass('h-48')
  await user.click(preview)
  const popover = await screen.findByRole('dialog', {
    name: 'System Announcements',
  })
  expect(screen.getByRole('button', { name: 'Notifications' })).toHaveAttribute(
    'aria-expanded',
    'true'
  )
  expect(within(popover).getByRole('tab', { name: 'Notice' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  expect(
    await within(popover).findByText('maintenance window', {
      selector: 'strong',
    })
  ).toBeVisible()
})

it('opens and focuses the selected timeline entry from the keyboard', async () => {
  const user = userEvent.setup()
  const scroll = vi.spyOn(HTMLElement.prototype, 'scrollIntoView')
  renderOverview({ trend: emptyTrend })
  const item = within(
    screen.getByRole('region', { name: 'Timeline' })
  ).getByRole('button', { name: 'Maintenance' })
  expect(item.closest('[data-slot="scroll-area"]')).toHaveClass('h-48')
  item.focus()
  await user.keyboard('{Enter}')
  const popover = await screen.findByRole('dialog', {
    name: 'System Announcements',
  })
  expect(
    within(popover).getByRole('tab', { name: 'Timeline' })
  ).toHaveAttribute('aria-selected', 'true')
  const entry = await within(popover).findByText(
    'Full maintenance timeline entry'
  )
  await waitFor(() => expect(document.activeElement).toContainElement(entry))
  expect(scroll.mock.contexts).toContain(document.activeElement)
})
