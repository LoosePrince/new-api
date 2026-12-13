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
import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ContextLimitSection } from '../context-limit-section'
import { IPRateLimitSection } from '../ip-rate-limit-section'

vi.mock('@/features/models/api', () => ({
  getModels: vi.fn(async () => ({
    success: true,
    data: { items: [{ model_name: 'gpt-4o' }], total: 1, page: 1, page_size: 100 },
  })),
}))

const i18n = createInstance()
let client: QueryClient
let actionsContainer: HTMLDivElement

beforeEach(async () => {
  await i18n.init({
    lng: 'en',
    resources: { en },
    interpolation: { escapeValue: false },
  })
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  actionsContainer = document.createElement('div')
  document.body.appendChild(actionsContainer)
})

afterEach(() => {
  cleanup()
  actionsContainer.remove()
  client.clear()
  vi.clearAllMocks()
})

function renderSection(node: React.ReactNode) {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actionsContainer}>
          {node}
        </SettingsPageProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
}

describe('request limit editors', () => {
  it('shows a newly added IP rule in the table without a reload', async () => {
    const user = userEvent.setup()
    renderSection(
      <IPRateLimitSection
        defaultValues={{
          rules: JSON.stringify([
            {
              id: 1,
              name: 'Existing rule',
              count: 10,
              window_seconds: 60,
              scope: 'relay',
              enabled: true,
              public: false,
            },
          ]),
        }}
        groupOptions={['default']}
      />
    )

    await user.click(screen.getByRole('button', { name: 'Add rule' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText('Rule name'), 'Fresh rule')
    await user.click(within(dialog).getByRole('button', { name: 'Add' }))

    expect(await screen.findByText('Fresh rule')).toBeVisible()
    expect(screen.getByText('Existing rule')).toBeVisible()
  })

  it('shows a newly added per-model context limit in the table without a reload', async () => {
    const user = userEvent.setup()
    renderSection(
      <ContextLimitSection
        defaultValues={{
          enabled: true,
          defaultContextLength: 128000,
          modelLimits: '{}',
        }}
      />
    )

    await user.click(screen.getByRole('button', { name: 'Add model limit' }))
    const dialog = await screen.findByRole('dialog')
    await user.type(
      within(dialog).getByRole('combobox', { name: 'Select a model' }),
      'gpt-4o'
    )
    await user.click(await screen.findByRole('option', { name: /gpt-4o/ }))
    await user.click(within(dialog).getByRole('button', { name: 'Add' }))

    expect(await screen.findByText('gpt-4o')).toBeVisible()
  })
})