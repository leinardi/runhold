export class ApiError extends Error {
  constructor(
    public readonly status: number,
    message: string,
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

export async function apiFetch<T>(_path: string, _options?: RequestInit): Promise<T> {
  throw new ApiError(0, 'API client not yet implemented')
}
