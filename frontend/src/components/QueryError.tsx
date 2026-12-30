import type { UseQueryResult } from '@tanstack/react-query'
import { extractError } from '@/api/client'
import { Button } from '@/components/ui/button'

// The line a page shows where its data should be when the read failed, so that a
// failure never reads as "nothing here". Old rows, when there are any, stay below it.
export function QueryError({ query, what }: {
  query: Pick<UseQueryResult, 'isError' | 'error' | 'isFetching' | 'refetch'>
  what: string
}) {
  if (!query.isError) return null
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3 text-sm text-danger-fg">
      <span className="wrap-anywhere">Could not load {what}. {extractError(query.error)}</span>
      <Button type="button" size="sm" variant="outline" disabled={query.isFetching} onClick={() => query.refetch()}>Try again</Button>
    </div>
  )
}
