import { ChevronDownIcon, ChevronRightIcon } from '@primer/octicons-react'
import { useState } from 'react'
import { Link, useParams } from 'react-router'
import { POLL_MS, useApi, type Job, type RunDetail } from '../api'
import { Box, useNow, useTitle } from '../components/bits'
import { PipelineGraph } from '../components/graph'
import { useRepo } from '../components/layout'
import { Loaded } from '../components/states'
import { isDone, isFailed, Status } from '../components/status'
import { formatDuration, plural } from '../format'
import { RunFacts } from './runs'

export function Steps({ job }: { job: Job }) {
  const now = useNow(!isDone(job))
  if (job.steps.length === 0) return <p className="empty">This job has no steps.</p>
  return (
    <ol className="steps" aria-label={`Steps of ${job.name}`}>
      {job.steps.map((step) => (
        <li key={step.number} data-failed={isFailed(step) || undefined}>
          <Status status={step.status} conclusion={step.conclusion} />
          <span className="grow">{step.name}</span>
          <span className="muted small">{formatDuration(step.startedAt, step.completedAt, now)}</span>
        </li>
      ))}
    </ol>
  )
}

function JobRow({ job, expanded }: { job: Job; expanded: boolean }) {
  const { base } = useRepo()
  const [chosen, setChosen] = useState<boolean | null>(null)
  const open = chosen ?? expanded // follow the failed job until the user decides
  const now = useNow(!isDone(job))
  return (
    <li className="job">
      <div className="job-header">
        <button
          type="button"
          className="icon-button"
          aria-expanded={open}
          aria-label={`Show steps of ${job.name}`}
          onClick={() => setChosen(!open)}
        >
          {open ? <ChevronDownIcon /> : <ChevronRightIcon />}
        </button>
        <Status status={job.status} conclusion={job.conclusion} />
        <Link className="grow" to={`${base}/actions/runs/${job.runId}/job/${job.id}`}>
          {job.name}
        </Link>
        <span className="muted small">{formatDuration(job.startedAt, job.completedAt, now)}</span>
      </div>
      {open && <Steps job={job} />}
    </li>
  )
}

export function RunPage() {
  const { run: id = '' } = useParams()
  const { org, repo, base } = useRepo()
  const query = useApi<RunDetail>(`repos/${repo.name}/runs/${id}`, {}, {
    refetchInterval: ({ state }) => (state.data && !isDone(state.data) ? POLL_MS : false),
  })
  useTitle(query.data?.title, `${org}/${repo.name}`)
  return (
    <div className="page">
      <p>
        <Link to={`${base}/actions`}>All pipeline runs</Link>
      </p>
      <Loaded query={query}>
        {(run) => {
          const firstFailed = run.jobs.find(isFailed)
          return (
            <>
              <h2 className="pull-title">{run.title}</h2>
              <p className="pull-meta">
                <Status status={run.status} conclusion={run.conclusion} />
                <RunFacts run={run} />
                {run.attempt > 1 && <span>Attempt {run.attempt}</span>}
              </p>
              {run.graph ? (
                <PipelineGraph run={run} graph={run.graph} />
              ) : (
                <p className="muted small">There is no graph for this run, because its jobs could not be matched to a workflow file.</p>
              )}
              <Box header={<b>{plural(run.jobs.length, 'job')}</b>}>
                {run.jobs.length === 0 ? (
                  <p className="empty">This run has no jobs.</p>
                ) : (
                  <ul className="jobs" aria-label="Jobs">
                    {run.jobs.map((job) => (
                      <JobRow key={job.id} job={job} expanded={job === firstFailed} />
                    ))}
                  </ul>
                )}
              </Box>
            </>
          )
        }}
      </Loaded>
    </div>
  )
}
