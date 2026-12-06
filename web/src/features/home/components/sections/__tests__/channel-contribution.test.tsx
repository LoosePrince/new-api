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
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'

import { STATUS_QUERY_KEY, type StatusData } from '@/lib/status-query'

import { ChannelContribution } from '../channel-contribution'

let client: QueryClient | undefined

afterEach(() => client?.clear())

async function renderContribution(status: StatusData, isAuthenticated = false) {
  client = new QueryClient()
  client.setQueryData(STATUS_QUERY_KEY, status)
  const router = createRouter({
    routeTree: createRootRoute({
      component: () => (
        <ChannelContribution isAuthenticated={isAuthenticated} />
      ),
    }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

it('does not show contribution while its switch is off even if the usage overview is on', async () => {
  await renderContribution({
    public_usage_overview_enabled: true,
    public_channel_contribution_enabled: false,
    public_channel_contribution_email: 'operator@example.org',
    register_enabled: true,
  })
  expect(
    screen.queryByRole('region', { name: 'Contribute a channel' })
  ).not.toBeInTheDocument()
})

it('provides a registration link when open, without an unconfigured email action', async () => {
  await renderContribution({
    public_usage_overview_enabled: false,
    public_channel_contribution_enabled: true,
    register_enabled: true,
  })
  const registerButton = await screen.findByRole('button', {
    name: 'Register to contribute',
  })
  expect(registerButton.closest('a')).toHaveAttribute('href', '/sign-up')
  expect(
    screen.queryByRole('button', { name: 'Contact the site operator' })
  ).not.toBeInTheDocument()
})

it.each([
  { registerEnabled: true, isAuthenticated: true },
  { registerEnabled: false, isAuthenticated: false },
])(
  'provides only the configured mail action if signup does not apply (%o)',
  async ({ registerEnabled, isAuthenticated }) => {
    await renderContribution(
      {
        public_channel_contribution_enabled: true,
        public_channel_contribution_email: 'operator+contribute@example.org',
        register_enabled: registerEnabled,
      },
      isAuthenticated
    )
    const contactButton = await screen.findByRole('button', {
      name: 'Contact the site operator',
    })
    expect(contactButton.closest('a')).toHaveAttribute(
      'href',
      'mailto:operator%2Bcontribute@example.org'
    )
    expect(
      screen.queryByRole('button', { name: 'Register to contribute' })
    ).not.toBeInTheDocument()
  }
)
