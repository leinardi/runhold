import { apiFetch } from './client'

interface ListResponse<T> {
  items: T[]
  total: number
}

export function createListResource<T>(name: string, path: string) {
  const keys = {
    all: [name] as const,
    list: (params?: Readonly<Record<string, unknown>>) => [name, 'list', params ?? {}] as const,
  }
  function list(signal?: AbortSignal): Promise<ListResponse<T>> {
    return apiFetch<ListResponse<T>>(path, { signal })
  }
  return { keys, list }
}
