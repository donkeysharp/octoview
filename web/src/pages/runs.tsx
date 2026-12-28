import { Button, Select } from '@primer/react'
import { Link, useSearchParams } from 'react-router'
import { POLL_MS, useApi, type Run, type RunPage, type Workflow } from '../api'
import { Box, Time, useNow, useTitle } from '../components/bits'
import { useRepo } from '../components/layout'
import { RefPicker } from '../components/ref-picker'
import { Loaded } from '../components/states'
import { isDone, Status, statusFilters } from '../components/status'
import { formatDuration } from '../format'

export function RunFacts({ run }: { run: Run }) {
  const now = useNow(!isDone(run))
  return (
    <>
      <span>
        {run.workflow} #{run.number}
      </span>
      {run.branch && <code className="branch">{run.branch}</code>}
      <code>{run.sha.slice(0, 7)}</code>
      <span>
        {run.event} by {run.actor.login}
      </span>
      <Time date={run.startedAt} />
      <span>{formatDuration(run.startedAt, isDone(run) ? run.updatedAt : null, now)}</span>
    </>
  )
}

export function RunsPage() {
  const { org, repo, base } = useRepo()
  const [params, setParams] = useSearchParams()
  const value = (name: string) => params.get(name) ?? ''
  const filters = { workflow: value('workflow'), branch: value('branch'), status: value('status') }
  const page = Math.max(1, Number(value('page')) || 1)
  const workflows = useApi<Workflow[]>(`repos/${repo.name}/workflows`, {}, { staleTime: 60_000 })
  const query = useApi<RunPage>(`repos/${repo.name}/runs`, { ...filters, page }, {
    refetchInterval: ({ state }) => (state.data?.runs.some((run) => !isDone(run)) ? POLL_MS : false),
  })
  useTitle('Pipelines', `${org}/${repo.name}`)

  const link = (changes: Record<string, string>) => {
    const next = new URLSearchParams()
    for (const [key, text] of Object.entries({ ...filters, ...changes })) if (text) next.set(key, text)
    return next
  }
  const filtered = Object.values(filters).some(Boolean)
  const known = workflows.data ?? []
  return (
    <div className="page">
      <div className="path-bar">
        <Select aria-label="Workflow" value={filters.workflow} onChange={(e) => setParams(link({ workflow: e.target.value }))}>
          <Select.Option value="">All workflows</Select.Option>
          {/* A workflow in the address may be missing from the list. */}
          {filters.workflow && !known.some((w) => w.file === filters.workflow) && (
            <Select.Option value={filters.workflow}>{filters.workflow}</Select.Option>
          )}
          {known.map((workflow) => (
            <Select.Option key={workflow.id} value={workflow.file}>
              {workflow.name}
            </Select.Option>
          ))}
        </Select>
        <Select aria-label="Status" value={filters.status} onChange={(e) => setParams(link({ status: e.target.value }))}>
          <Select.Option value="">Any status</Select.Option>
          {statusFilters.map((status) => (
            <Select.Option key={status.value} value={status.value}>
              {status.label}
            </Select.Option>
          ))}
        </Select>
        <RefPicker
          repo={repo.name}
          branchesOnly
          label={filters.branch || 'All branches'}
          selected={filters.branch}
          onPick={(branch) => setParams(link({ branch }))}
        />
        {filtered && <Button onClick={() => setParams({})}>Clear filters</Button>}
      </div>
      <Loaded query={query}>
        {({ runs, nextPage }) => (
          <>
            <Box>
              {runs.length === 0 ? (
                <p className="empty">{filtered ? 'No pipeline runs match these filters.' : 'There are no pipeline runs.'}</p>
              ) : (
                <ul className="list" aria-label="Pipeline runs">
                  {runs.map((run) => (
                    <li key={run.id} className="run">
                      <Status status={run.status} conclusion={run.conclusion} />
                      <div>
                        <Link to={`${base}/actions/runs/${run.id}`}>{run.title}</Link>
                        <p className="muted small">
                          <RunFacts run={run} />
                        </p>
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </Box>
            <nav className="pager" aria-label="Pages">
              {page > 1 && <Link to={`?${link({ page: page > 2 ? String(page - 1) : '' })}`}>Previous</Link>}
              {nextPage > 0 && <Link to={`?${link({ page: String(nextPage) })}`}>Next</Link>}
            </nav>
          </>
        )}
      </Loaded>
    </div>
  )
}
