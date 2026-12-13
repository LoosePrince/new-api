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
// ============================================================================
// Home Page Types
// ============================================================================

/**
 * Response from home page content API
 */
export interface HomePageContentResponse {
  success: boolean
  message?: string
  data?: string
}

/**
 * Home page content result from hook
 */
export interface HomePageContentResult {
  content: string
  isLoaded: boolean
  isUrl: boolean
}

export interface PublicRuntimeStats {
  enabled: boolean
  requests: number
  tokens: number
  success_requests: number
  failed_requests: number
  success_rate: number
}

export interface PublicRuntimeStatsResponse {
  success: boolean
  message?: string
  data?: PublicRuntimeStats
}

export type PublicUsagePoint = {
  date: string
  cumulative_tokens: number
  success_rate: number | null
}

export type PublicUsageTrend = {
  enabled: boolean
  points?: PublicUsagePoint[]
}

export interface PublicChatStreamChunk {
  content?: string
  model?: string
}

/** Published context window limits, as the home page shows them. */
export type PublicContextLimit = {
  enabled: boolean
  default_context_length?: number
  model_context_lengths?: Record<string, number>
}

/** One published per-IP request cap. */
export type PublicIPRateLimitRule = {
  id: number
  name: string
  count: number
  window_seconds: number
  groups?: string[]
  scope: 'relay' | 'api' | 'web'
}

export type PublicLimits = {
  context_limit: PublicContextLimit | null
  ip_rate_limit: { rules: PublicIPRateLimitRule[] } | null
}
