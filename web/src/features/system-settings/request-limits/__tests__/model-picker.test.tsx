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
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'

import { SettingsPageProvider } from '../../components/settings-page-context'
import { ContextLimitSection } from '../context-limit-section'

vi.mock('@/features/models/api', () => ({
  getModels: vi.fn(async () => ({
    success: true,
    data: {
      items: [
        { model_name: 'gpt-4o' },
        { model_name: 'claude-sonnet-4' },
      ],
      total: 2,
      page: 1,
      page_size: 100,
    },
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

function renderSection() {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <SettingsPageProvider actionsContainer={actionsContainer}>
          <ContextLimitSection
            defaultValues={{
              enabled: true,
              defaultContextLength: 128000,
              modelLimits: '{}',
            }}
          />
        </SettingsPageProvider>
      </QueryClientProvider>
    </I18nextProvider>
  )
}

it('opens the model list on focus without typing and lists served models', async () => {
  const user = userEvent.setup()
  renderSection()
  await user.click(screen.getByRole('button', { name: 'Add model limit' }))
  const dialog = await screen.findByRole('dialog')
  const input = within(dialog).getByRole('combobox', {
    name: 'Select a model',
  })

  await user.click(input)

  expect(await screen.findByRole('option', { name: /gpt-4o/ })).toBeVisible()
  expect(screen.getByRole('option', { name: /claude-sonnet-4/ })).toBeVisible()

  await user.click(screen.getByRole('option', { name: /claude-sonnet-4/ }))
  // The picker keeps the chosen model as a chip rather than as input text.
  await waitFor(() =>
    expect(within(dialog).getByText('claude-sonnet-4')).toBeVisible()
  )
  expect(input).toHaveValue('')
})