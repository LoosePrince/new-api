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
import { useMutation, useQuery, type QueryClient } from '@tanstack/react-query'
import { t } from 'i18next'

import { api } from '@/lib/api'
import { createServerError } from '@/lib/server-error-message'

// Only configured fields are sent; an unset field inherits the global model
// configuration.
export type ChannelModelOverride = {
  model_price?: number
  model_ratio?: number
  completion_ratio?: number
  cache_ratio?: number
  create_cache_ratio?: number
  image_ratio?: number
  audio_ratio?: number
  audio_completion_ratio?: number
  context_length?: number
  description?: string
  icon?: string
  tags?: string
  endpoints?: string[]
}

export type ChannelModelOption = {
  channel_id: number
  channel_name?: string
  model: string
  config: ChannelModelOverride
  version: string
}

export type ChannelModelOptionPage = {
  model: string
  entries: ChannelModelOption[]
  page: number
  page_size: number
  total: number
  available: boolean
}

export type ChannelModelOptionChange = {
  channel_id: number
  config: ChannelModelOverride
}

export async function getChannelModelOptions(
  modelName: string
): Promise<ChannelModelOptionPage> {
  const res = await api.get('/api/option/channel_model_options', {
    params: { model: modelName },
  })
  if (!res.data.success) {
    throw createServerError(
      res.data,
      t('Failed to load channel model settings')
    )
  }
  return res.data.data
}

export function useChannelModelOptions(modelName: string, enabled = true) {
  return useQuery({
    queryKey: ['channel-model-options', modelName],
    queryFn: () => getChannelModelOptions(modelName),
    enabled: enabled && modelName.trim().length > 0,
    retry: false,
    refetchOnWindowFocus: false,
  })
}

export async function saveChannelModelOptions(request: {
  model: string
  expected_version: string
  changes: ChannelModelOptionChange[]
}) {
  const res = await api.patch('/api/option/channel_model_options', request)
  if (!res.data.success) {
    throw createServerError(
      res.data,
      t('Failed to save channel model settings')
    )
  }
}

export function useSaveChannelModelOptions(client: QueryClient) {
  return useMutation({
    mutationFn: saveChannelModelOptions,
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ['channel-model-options'] }),
        client.invalidateQueries({ queryKey: ['pricing'] }),
        client.invalidateQueries({ queryKey: ['models'] }),
      ])
    },
  })
}
