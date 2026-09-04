/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

import { apiFetch } from './client'
import type { components } from './types.gen'

export type Image = components['schemas']['Image']
// fallow-ignore-next-line unused-type
export type ImageCheckSummary = components['schemas']['ImageCheckSummary']
export type RefreshHistoryList = components['schemas']['RefreshHistoryList']

export interface ListImagesResponse {
  items: Image[]
  total: number
}

export const imageKeys = {
  all: ['images'] as const,
  list: () => [...imageKeys.all, 'list'] as const,
  detail: (ref: string) => [...imageKeys.all, 'detail', ref] as const,
  refreshHistory: (ref: string) => [...imageKeys.all, 'refresh-history', ref] as const,
  failedRefreshHistory: () => [...imageKeys.all, 'refresh-history', 'failed'] as const,
}

export function listImages(signal?: AbortSignal): Promise<ListImagesResponse> {
  return apiFetch<ListImagesResponse>('/api/images', { signal })
}

// fallow-ignore-next-line unused-export
export function getImage(ref: string, signal?: AbortSignal): Promise<Image> {
  return apiFetch<Image>(`/api/images/${encodeURIComponent(ref)}`, { signal })
}

// fallow-ignore-next-line unused-export
export function listImageRefreshHistory(ref: string, signal?: AbortSignal): Promise<RefreshHistoryList> {
  return apiFetch<RefreshHistoryList>(`/api/images/${encodeURIComponent(ref)}/refresh-history`, { signal })
}

// The controller still serves this feed; the console reads refresh failures from /api/problems
// instead, where they arrive already resolved against the target's current state.
// fallow-ignore-next-line unused-export
export function listFailedImageRefreshHistory(signal?: AbortSignal): Promise<RefreshHistoryList> {
  return apiFetch<RefreshHistoryList>('/api/images/refresh-history/failed', { signal })
}
