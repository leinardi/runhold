import { apiFetch } from './client'

interface ListResponse<T> {
  items: T[]
  total: number
}

export function createListResource<T>(name: string, path: string) {
  const keys = {
    all: [name] as const,
    list: () => [name, 'list'] as const,
  }
  function list(): Promise<ListResponse<T>> {
    return apiFetch<ListResponse<T>>(path)
  }
  return { keys, list }
}
