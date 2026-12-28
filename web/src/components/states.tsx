import { AlertIcon, SearchIcon } from '@primer/octicons-react'
import { Button, Spinner } from '@primer/react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Link } from 'react-router'
import { ApiError } from '../api'

const titles: Record<string, string> = {
  token_invalid: "The server's GitHub token is invalid",
  permission_denied: 'The token cannot read this',
  not_found: 'Not found',
  unknown_repository: 'Unknown repository',
  rate_limited: 'GitHub rate limit reached',
  github_unavailable: 'GitHub is unavailable',
  server_unreachable: 'Octoview is unreachable',
  empty_repository: 'This repository is empty',
  log_expired: 'Log not available',
}

export function Message({ icon, title, children }: { icon?: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="message">
      {icon}
      <h2>{title}</h2>
      {children}
    </div>
  )
}

export function Loading({ label = 'Loading' }: { label?: string }) {
  return (
    <div className="message" role="status">
      <Spinner srText={label} />
    </div>
  )
}

export function ErrorMessage({ error, onRetry, children }: { error: ApiError; onRetry?: () => void; children?: ReactNode }) {
  return (
    <div role="alert">
      <Message icon={<AlertIcon size={24} />} title={titles[error.code] ?? 'Something went wrong'}>
        <p>{error.message}</p>
        {error.resetAt && <p>Try again after {new Date(error.resetAt).toLocaleTimeString()}.</p>}
        {children}
        {onRetry && <Button onClick={onRetry}>Try again</Button>}
      </Message>
    </div>
  )
}

export function NotFound() {
  return (
    <Message icon={<SearchIcon size={24} />} title="Page not found">
      <p>There is no Octoview page at this address.</p>
      <p>
        <Link to="/">Go to the main page</Link>
      </p>
    </Message>
  )
}

/** Shows the loading and error states of a query, or its data. */
export function Loaded<T>({ query, children }: { query: UseQueryResult<T, ApiError>; children: (data: T) => ReactNode }) {
  // After a failed refresh the last good data stays visible with a notice.
  if (query.data !== undefined) {
    return (
      <>
        {query.isError && (
          <p role="alert" className="notice">
            Could not refresh: {query.error.message}
            {query.error.resetAt && ` Try again after ${new Date(query.error.resetAt).toLocaleTimeString()}.`}
          </p>
        )}
        {children(query.data)}
      </>
    )
  }
  if (query.isError) return <ErrorMessage error={query.error} onRetry={() => void query.refetch()} />
  return <Loading />
}
