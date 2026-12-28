import { CodeIcon, GitPullRequestIcon, LinkExternalIcon, PlayIcon, RepoIcon } from '@primer/octicons-react'
import { Label, Select } from '@primer/react'
import { Link, Outlet, ScrollRestoration, useLocation, useOutletContext, useParams } from 'react-router'
import { useApi, useMeta, type Repo } from '../api'
import { useTheme, type Theme } from '../theme'
import { ErrorMessage, Loading, NotFound } from './states'

export function AppLayout() {
  const meta = useMeta()
  const { theme, setTheme } = useTheme()
  return (
    <>
      <a className="skip-link" href="#content">
        Skip to content
      </a>
      <header className="app-header">
        <Link to="/" className="brand">
          <RepoIcon size={24} />
          <span>{meta.data?.org ?? 'Octoview'}</span>
        </Link>
        <Select aria-label="Theme" size="small" value={theme} onChange={(e) => setTheme(e.target.value as Theme)}>
          <Select.Option value="system">System theme</Select.Option>
          <Select.Option value="light">Light theme</Select.Option>
          <Select.Option value="dark">Dark theme</Select.Option>
        </Select>
      </header>
      <main id="content" tabIndex={-1}>
        <Outlet />
      </main>
      <ScrollRestoration />
    </>
  )
}

export type RepoContext = { org: string; repo: Repo; base: string }
export const useRepo = () => useOutletContext<RepoContext>()

export function RepoLayout() {
  const params = useParams()
  const { pathname, hash } = useLocation()
  const meta = useMeta()
  const repo = useApi<Repo>(`repos/${encodeURIComponent(params.repo!)}`)
  const org = meta.data?.org
  if (org && org.toLowerCase() !== params.org!.toLowerCase()) return <NotFound />

  const base = `/${params.org}/${params.repo}`
  const rest = pathname.slice(base.length)
  const tab = /^\/pulls?(\/|$)/.test(rest) ? 'pulls' : /^\/actions(\/|$)/.test(rest) ? 'actions' : 'code'
  const current = (name: string) => (tab === name ? 'page' : undefined)
  return (
    <>
      <div className="repo-header">
        <h1>
          <Link to="/">{org ?? params.org}</Link>
          <span className="muted">/</span>
          <Link to={base}>
            <b>{repo.data?.name ?? params.repo}</b>
          </Link>
          {repo.data && <Label>{repo.data.visibility}</Label>}
          {repo.data?.archived && <Label variant="attention">archived</Label>}
        </h1>
        <a href={`https://github.com${pathname}${hash}`} target="_blank" rel="noreferrer">
          View on GitHub <LinkExternalIcon />
        </a>
      </div>
      <nav className="tabs" aria-label="Repository">
        <Link to={base} aria-current={current('code')}>
          <CodeIcon /> Code
        </Link>
        <Link to={`${base}/pulls`} aria-current={current('pulls')}>
          <GitPullRequestIcon /> Pull requests
        </Link>
        <Link to={`${base}/actions`} aria-current={current('actions')}>
          <PlayIcon /> Pipelines
        </Link>
      </nav>
      {repo.data && org ? (
        <Outlet context={{ org, repo: repo.data, base } satisfies RepoContext} />
      ) : repo.error || meta.error ? (
        <ErrorMessage
          error={(repo.error ?? meta.error)!}
          onRetry={() => {
            void repo.refetch()
            void meta.refetch()
          }}
        />
      ) : (
        <Loading />
      )}
    </>
  )
}
