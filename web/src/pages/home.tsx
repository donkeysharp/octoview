import { SearchIcon } from '@primer/octicons-react'
import { Button, Label, TextInput } from '@primer/react'
import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router'
import { apiUrl, ApiError, get, useApi, useMeta, type Repo } from '../api'
import { Box, Time, useTitle } from '../components/bits'
import { Loaded } from '../components/states'

function UrlForm() {
  const navigate = useNavigate()
  const [url, setUrl] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<ApiError | null>(null)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const { path } = await get<{ path: string }>(apiUrl('resolve', { url }))
      if (path === '/') setUrl('')
      await navigate(path)
    } catch (e) {
      setError(e as ApiError)
    } finally {
      setBusy(false)
    }
  }
  return (
    <form className="url-form" onSubmit={submit}>
      <label htmlFor="github-url">Open a GitHub URL</label>
      <div className="row">
        <TextInput
          id="github-url"
          block
          value={url}
          onChange={(event) => setUrl(event.target.value)}
          placeholder="https://github.com/..."
          autoComplete="off"
          aria-invalid={error !== null}
          aria-describedby={error ? 'github-url-error' : undefined}
        />
        <Button type="submit" variant="primary" disabled={busy}>
          Open
        </Button>
      </div>
      {error && (
        <p id="github-url-error" role="alert" className="form-error">
          {error.message}{' '}
          {error.repoPath && (
            <>
              <Link to={error.repoPath}>Open the repository</Link>{' '}
            </>
          )}
          {error.githubUrl && (
            <a href={error.githubUrl} target="_blank" rel="noreferrer">
              Open on GitHub
            </a>
          )}
        </p>
      )}
    </form>
  )
}

function RepoList({ repos, org }: { repos: Repo[]; org: string }) {
  const [params, setParams] = useSearchParams()
  const filter = params.get('q') ?? ''
  const setFilter = (q: string) => setParams(q ? { q } : {}, { replace: true, preventScrollReset: true })
  const wanted = filter.trim().toLowerCase()
  const shown = repos.filter((repo) => `${repo.name}\n${repo.description}`.toLowerCase().includes(wanted))
  if (repos.length === 0) {
    return (
      <p className="empty">
        The token cannot see any repositories in {org}. It may be waiting for approval by an organization owner, or have access to public
        repositories only. Once that is fixed, run "octoview sync".
      </p>
    )
  }
  return (
    <>
      <TextInput
        block
        leadingVisual={SearchIcon}
        aria-label="Find a repository"
        placeholder="Find a repository"
        value={filter}
        onChange={(event) => setFilter(event.target.value)}
      />
      {wanted && <p role="status">{shown.length === 1 ? '1 match' : `${shown.length} matches`}</p>}
      {shown.length === 0 ? (
        <Box>
          <p className="empty">
            No repository matches "{filter}". <Button onClick={() => setFilter('')}>Clear filter</Button>
          </p>
        </Box>
      ) : (
        <Box>
          <ul className="list" aria-label="Repositories">
            {shown.map((repo) => (
              <li key={repo.id}>
                <div className="list-title">
                  <Link to={`/${org}/${repo.name}`}>{repo.name}</Link>
                  <Label>{repo.visibility}</Label>
                  {repo.archived && <Label variant="attention">archived</Label>}
                </div>
                {repo.description && <p>{repo.description}</p>}
                <p className="muted small">
                  {repo.language && <span>{repo.language}</span>}
                  {repo.pushedAt ? (
                    <span>
                      Pushed <Time date={repo.pushedAt} />
                    </span>
                  ) : (
                    <span>Never pushed</span>
                  )}
                </p>
              </li>
            ))}
          </ul>
        </Box>
      )}
    </>
  )
}

export function HomePage() {
  const meta = useMeta()
  const repos = useApi<Repo[]>('repos')
  useTitle(meta.data?.org)
  return (
    <div className="page">
      <UrlForm />
      <Loaded query={meta}>
        {({ org, lastSync }) => (
          <Loaded query={repos}>
            {(list) => (
              <>
                <div className="page-title">
                  <h1>{list.length === 1 ? '1 repository' : `${list.length.toLocaleString('en')} repositories`}</h1>
                  <span className="muted small">
                    Synced <Time date={lastSync} />
                  </span>
                </div>
                <RepoList repos={list} org={org} />
              </>
            )}
          </Loaded>
        )}
      </Loaded>
    </div>
  )
}
