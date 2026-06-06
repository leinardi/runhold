import type { components } from './types.gen'
import { createListResource } from './listResource'

export const { keys: configKeys, list: listConfigs } =
  createListResource<components['schemas']['SwarmConfig']>('configs', '/api/configs')

export const { keys: networkKeys, list: listNetworks } =
  createListResource<components['schemas']['Network']>('networks', '/api/networks')

export const { keys: secretKeys, list: listSecrets } =
  createListResource<components['schemas']['SwarmSecret']>('secrets', '/api/secrets')
