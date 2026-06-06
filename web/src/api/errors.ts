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
