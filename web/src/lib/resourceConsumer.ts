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

import type { Component } from 'vue'
import { Box, Boxes, Layers } from '@lucide/vue'
import type { components } from '@/api/types.gen'

type ResourceConsumer = components['schemas']['ResourceConsumer']

interface ConsumerKind {
  icon: Component
  // The type label beside the consumer's name. Takes the caller's t so every key stays literal.
  label: (t: (key: string) => string) => string
  to: (consumer: ResourceConsumer) => string
}

// Where a consumer lives and how it is labelled. A service is a workload; a standalone container is
// its own page; a Compose project is listed only while none of its containers is, so there is no one
// container to open and the project's workloads are the place to look.
const CONSUMER_KINDS: Record<ResourceConsumer['type'], ConsumerKind> = {
  service: {
    icon: Layers,
    label: (t) => t('resources.consumers.typeService'),
    to: (consumer) => `/workloads/${consumer.id}`,
  },
  container: {
    icon: Box,
    label: (t) => t('resources.consumers.typeContainer'),
    to: (consumer) => `/containers/${consumer.id}`,
  },
  'compose-project': {
    icon: Boxes,
    label: (t) => t('resources.consumers.typeComposeProject'),
    to: (consumer) => `/workloads?project=${encodeURIComponent(consumer.name)}`,
  },
}

/** How the resource panel shows one consumer: its icon, its type label and where it links. */
export function consumerKind(consumer: ResourceConsumer): ConsumerKind {
  return CONSUMER_KINDS[consumer.type]
}
