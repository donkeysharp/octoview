import { Link, useParams } from 'react-router'
import { POLL_MS, useApi, type Job, type Log } from '../api'
import { Box, useNow, useTitle } from '../components/bits'
import { useRepo } from '../components/layout'
import { LogView } from '../components/log'
import { Loaded, Message } from '../components/states'
import { isDone, Status } from '../components/status'
import { formatDuration } from '../format'
import { Steps } from './run'

function JobLog({ job }: { job: Job }) {
  const { repo } = useRepo()
  const query = useApi<Log>(`repos/${repo.name}/jobs/${job.id}/logs`, {}, { enabled: isDone(job), staleTime: Infinity })
  if (!isDone(job)) return <p className="notice">The log appears here when the job completes.</p>
  if (query.error?.code === 'log_expired') {
    return (
      <Message title="Log not available">
        <p>{query.error.message}</p>
      </Message>
    )
  }
  return <Loaded query={query}>{(log) => <LogView log={log} />}</Loaded>
}

export function JobPage() {
  const { run = '', job: id = '' } = useParams()
  const { org, repo, base } = useRepo()
  const query = useApi<Job>(`repos/${repo.name}/jobs/${id}`, {}, {
    refetchInterval: ({ state }) => (state.data && !isDone(state.data) ? POLL_MS : false),
  })
  const now = useNow(query.data !== undefined && !isDone(query.data))
  useTitle(query.data?.name, `${org}/${repo.name}`)
  return (
    <div className="page">
      <p>
        <Link to={`${base}/actions/runs/${run}`}>Back to the run</Link>
      </p>
      <Loaded query={query}>
        {(job) => (
          <>
            <h2 className="pull-title">{job.name}</h2>
            <p className="pull-meta">
              <Status status={job.status} conclusion={job.conclusion} />
              <span className="muted">{formatDuration(job.startedAt, job.completedAt, now)}</span>
              <a href={job.htmlUrl} target="_blank" rel="noreferrer">
                View this job on GitHub
              </a>
            </p>
            <Box header={<b>Steps</b>}>
              <Steps job={job} />
            </Box>
            <Box header={<b>Log</b>} className="log">
              <JobLog job={job} />
            </Box>
          </>
        )}
      </Loaded>
    </div>
  )
}
