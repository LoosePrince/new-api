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
import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'

import { PublicStatusOverviewCard } from '../components/status-overview-card'
import type { PublicStatusSummary } from '../types'

function summary(): PublicStatusSummary {
  return {
    status: 'normal',
    latency_ms: 1200,
    availability_7d: 99.5,
    availability_30d: 99.1,
    attempts: 120,
    channel_count: 3,
    model_count: 5,
    history: [{ day: 1, status: 'normal', availability: 100 }],
    today: [{ hour: 1, status: 'normal', availability: 100 }],
  }
}

describe('public status overview card', () => {
  it('shows separate grades, counts and rates for upstream attempts and final requests', () => {
    render(
      <PublicStatusOverviewCard
        summary={{
          ...summary(),
          upstream_status: 'degraded',
          request_status: 'normal',
          request_availability_7d: 100,
          request_availability_30d: 97.5,
          request_attempts: 112,
          request_latency_ms: 2400,
          request_history: [{ day: 1, status: 'normal', availability: 100 }],
          request_today: [{ hour: 1, status: 'normal', availability: 50 }],
        }}
      />
    )

    const upstream = screen.getByRole('region', {
      name: 'Upstream service status',
    })
    const requests = screen.getByRole('region', {
      name: 'Request success status',
    })
    expect(within(upstream).getByText('Channels:')).toBeInTheDocument()
    expect(within(upstream).getByText('Models:')).toBeInTheDocument()
    expect(within(upstream).getByText('Attempts:')).toBeInTheDocument()
    expect(
      within(upstream).getByText('Partially degraded', { selector: 'p' })
    ).toBeInTheDocument()
    expect(within(upstream).getByText('99.5%')).toBeInTheDocument()
    expect(within(requests).getByText('Operating normally')).toBeInTheDocument()
    expect(within(requests).getByText('112')).toBeInTheDocument()
    expect(within(requests).getByText('100%')).toBeInTheDocument()
    expect(within(requests).getByText('97.5%')).toBeInTheDocument()
    expect(within(requests).getByText('2,400 ms')).toBeInTheDocument()
  })

  it('keeps legacy upstream status and shows no data for missing request metrics', () => {
    render(<PublicStatusOverviewCard summary={summary()} />)

    const upstream = screen.getByRole('region', {
      name: 'Upstream service status',
    })
    const requests = screen.getByRole('region', {
      name: 'Request success status',
    })
    expect(
      within(upstream).getByText('Operating normally', { selector: 'p' })
    ).toBeInTheDocument()
    expect(within(requests).getByText('No traffic')).toBeInTheDocument()
    expect(within(requests).getAllByText('—')).toHaveLength(3)
  })

  it('drops the channel count when channel details are unpublished', () => {
    render(
      <PublicStatusOverviewCard summary={summary()} channelsVisible={false} />
    )

    expect(screen.queryByText('Channels:')).not.toBeInTheDocument()
    expect(screen.getByText('Models:')).toBeInTheDocument()
  })

  it('drops the model count when the model section is unpublished', () => {
    render(
      <PublicStatusOverviewCard summary={summary()} modelsVisible={false} />
    )

    expect(screen.queryByText('Models:')).not.toBeInTheDocument()
    expect(screen.getByText('Channels:')).toBeInTheDocument()
  })

  it('renders one strip per status, each split into days and hours', () => {
    render(
      <PublicStatusOverviewCard
        summary={{
          ...summary(),
          request_history: [{ day: 2, status: 'degraded', availability: 70 }],
          request_today: [
            { hour: 2, status: 'normal', availability: 100 },
            { hour: 3, status: 'no_traffic', availability: null },
          ],
        }}
      />
    )

    const upstream = screen.getByRole('region', {
      name: 'Upstream service status',
    })
    const requests = screen.getByRole('region', {
      name: 'Request success status',
    })
    const upstreamGroups = within(upstream).getAllByRole('group')
    const requestGroups = within(requests).getAllByRole('group')
    expect(upstreamGroups).toHaveLength(1)
    expect(requestGroups).toHaveLength(1)
    const [requestDayCells, requestHourCells] = requestGroups[0].children
    expect(requestDayCells.children).toHaveLength(1)
    expect(requestHourCells.children).toHaveLength(2)
  })
})
