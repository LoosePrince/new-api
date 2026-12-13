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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { STATUS_QUERY_KEY, type StatusData } from '@/lib/status-query'

import type { PublicLimits as PublicLimitsData } from '../../../types'
import { PublicLimits } from '../public-limits'

vi.mock('../../../api', () => ({
  getPublicLimits: vi.fn(),
}))

const { getPublicLimits } = await import('../../../api')

let client: QueryClient | undefined

afterEach(() => client?.clear())

const limits: PublicLimitsData = {
  context_limit: {
    enabled: true,
    default_context_length: 128000,
    model_context_lengths: { 'long-model': 200000 },
  },
  ip_rate_limit: {
    rules: [
      {
        id: 1,
        name: 'Burst',
        count: 30,
        window_seconds: 60,
        groups: ['default'],
        scope: 'relay',
      },
      {
        id: 2,
        name: 'Daily',
        count: 5,
        window_seconds: 3600,
        groups: [],
        scope: 'api',
      },
    ],
  },
}

function renderLimits(status: StatusData, data: PublicLimitsData = limits) {
  vi.mocked(getPublicLimits).mockResolvedValue(data)
  client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(STATUS_QUERY_KEY, status)
  render(
    <QueryClientProvider client={client}>
      <PublicLimits />
    </QueryClientProvider>
  )
}

it('renders nothing while both public limits switches are off', async () => {
  renderLimits({ public_context_limit_enabled: false, public_ip_rate_limit_enabled: false })
  expect(
    screen.queryByRole('region', { name: 'What each request may use' })
  ).not.toBeInTheDocument()
  expect(getPublicLimits).not.toHaveBeenCalled()
})

it('shows the context limit and every published IP rule that the switches enable', async () => {
  renderLimits({
    public_context_limit_enabled: true,
    public_ip_rate_limit_enabled: true,
  })
  const region = await screen.findByRole('region', {
    name: 'What each request may use',
  })
  expect(
    await within(region).findByText(/Global model context limit/)
  ).toBeVisible()
  expect(within(region).getByText('long-model')).toBeVisible()
  expect(within(region).getByText('Burst')).toBeVisible()
  expect(within(region).getByText('Daily')).toBeVisible()
  expect(within(region).getByText(/30 requests per/)).toBeVisible()
  expect(within(region).getByText(/5 requests per/)).toBeVisible()
})

it('omits the rate-limit table when only the context switch is on', async () => {
  renderLimits({
    public_context_limit_enabled: true,
    public_ip_rate_limit_enabled: false,
  })
  const region = await screen.findByRole('region', {
    name: 'What each request may use',
  })
  expect(await within(region).findByText('long-model')).toBeVisible()
  expect(within(region).queryByText('Per-IP request rate limits')).toBeNull()
})