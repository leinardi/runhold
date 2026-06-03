import { useAuthToken } from './auth'

export class ApiError extends Error {
  constructor(
    public readonly status: number,
    public readonly code: string,
    message: string,
    public readonly operationId?: string,
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

export function errorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.message) {
    return err.message
  }
  return fallback
}

export async function apiFetch<T>(path: string, options: RequestInit = {}): Promise<T> {
  if (import.meta.env.VITE_DEMO) {
    const { demoFetch } = await import('@/demo')
    return demoFetch<T>(path, options)
  }

  const { getToken } = useAuthToken()
  const token = getToken()

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    ...(options.headers as Record<string, string>),
  }

  if (token) {
    headers['Authorization'] = `Bearer ${token}`
  }

  const response = await fetch(path, { ...options, headers })

  if (!response.ok) {
    let code = String(response.status)
    let message = response.statusText
    let operationId: string | undefined

    try {
      const body = (await response.json()) as { code?: string; message?: string; operationId?: string }
      code = body.code ?? code
      message = body.message ?? message
      operationId = body.operationId
    } catch {
      // use defaults
    }

    throw new ApiError(response.status, code, message, operationId)
  }

  if (response.status === 204) {
    return undefined as T
  }

  return response.json() as Promise<T>
}
