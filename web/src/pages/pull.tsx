import { CheckIcon, CommentIcon, LinkExternalIcon, XIcon } from '@primer/octicons-react'
import { Link, useParams } from 'react-router'
import { useApi, type Checks, type Pull, type PullCommits, type PullFiles, type Thread, type TimelineItem } from '../api'
import { isDone, Status } from '../components/status'
import { POLL_MS } from '../api'
import { Box, LabelTag, Person, Time, useTitle } from '../components/bits'
import { Counts, Diff, FileDiff } from '../components/diff'
import { useRepo } from '../components/layout'
import { Markdown } from '../components/markdown'
import { PullStateBadge } from '../components/pull-state'
import { Loaded, NotFound } from '../components/states'
import { firstLine, plural } from '../format'

function Body({ text }: { text: string }) {
  const { base, repo } = useRepo()
  if (!text.trim()) return <p className="empty">No description.</p>
  return <Markdown text={text} at={{ base, repo: repo.name, ref: repo.defaultBranch, dir: '' }} />
}

const outcomes = {
  approved: { icon: CheckIcon, text: 'approved these changes', tone: 'success' },
  changes_requested: { icon: XIcon, text: 'requested changes', tone: 'danger' },
  commented: { icon: CommentIcon, text: 'reviewed', tone: 'muted' },
  dismissed: { icon: CommentIcon, text: 'left a review that was dismissed', tone: 'muted' },
}

function CodeThread({ thread }: { thread: Thread }) {
  return (
    <Box
      className="thread"
      header={
        <span className="file-path">
          {thread.path}
          {thread.line > 0 && `:${thread.line}`}
        </span>
      }
    >
      {thread.diffHunk && <Diff patch={thread.diffHunk} tail={6} />}
      {thread.comments.map((comment) => (
        <div key={comment.id} className="thread-comment">
          <p className="small">
            <Person user={comment.author} />{' '}
            <span className="muted">
              <Time date={comment.createdAt} />
            </span>
          </p>
          <Body text={comment.body} />
        </div>
      ))}
    </Box>
  )
}

function Item({ item }: { item: TimelineItem }) {
  const outcome = item.type === 'review' && item.outcome ? outcomes[item.outcome] : null
  const Icon = outcome?.icon
  return (
    <li>
      <Box
        header={
          <>
            {Icon && <Icon className={`tone-${outcome.tone}`} />}
            <Person user={item.author} />
            <span className="muted">
              {outcome?.text ?? 'commented'} <Time date={item.createdAt} />
            </span>
          </>
        }
      >
        {(item.body || item.type === 'comment') && <Body text={item.body} />}
        {item.threads.map((thread) => (
          <CodeThread key={thread.comments[0].id} thread={thread} />
        ))}
      </Box>
    </li>
  )
}

function Conversation({ pull }: { pull: Pull }) {
  return (
    <ul className="timeline" aria-label="Conversation">
      <li>
        <Box
          header={
            <>
              <Person user={pull.author} />
              <span className="muted">
                opened <Time date={pull.createdAt} />
              </span>
            </>
          }
        >
          <Body text={pull.body} />
        </Box>
      </li>
      {pull.timeline.map((item) => (
        <Item key={`${item.type}-${item.id}`} item={item} />
      ))}
    </ul>
  )
}

function Commits({ path, githubUrl }: { path: string; githubUrl: string }) {
  const query = useApi<PullCommits>(`${path}/commits`)
  return (
    <Loaded query={query}>
      {({ commits, total }) => (
        <>
          {total > commits.length && (
            <p className="notice">
              This list is incomplete: {commits.length} of {total} commits are shown.{' '}
              <a href={`${githubUrl}/commits`} target="_blank" rel="noreferrer">
                See all on GitHub
              </a>
            </p>
          )}
          <Box>
            <ul className="list" aria-label="Commits">
              {commits.map((commit) => (
                <li key={commit.sha}>
                  <div className="list-title">
                    <span title={commit.message}>{firstLine(commit.message)}</span>
                    <code className="muted">{commit.sha.slice(0, 7)}</code>
                  </div>
                  <p className="muted small">
                    <span>
                      {commit.author.login} committed <Time date={commit.date} />
                    </span>
                  </p>
                </li>
              ))}
            </ul>
          </Box>
        </>
      )}
    </Loaded>
  )
}

function ChecksTab({ path, githubUrl }: { path: string; githubUrl: string }) {
  const { base } = useRepo()
  const query = useApi<Checks>(`${path}/checks`, {}, {
    refetchInterval: ({ state }) => (state.data?.runs.some((run) => !isDone(run)) ? POLL_MS : false),
  })
  return (
    <Loaded query={query}>
      {({ runs, statuses }) => (
        <>
          {runs.length + statuses.length === 0 ? (
            <Box>
              <p className="empty">There are no checks for the latest commit.</p>
            </Box>
          ) : (
            <Box>
              <ul className="list" aria-label="Checks">
                {runs.map((run) => (
                  <li key={run.id} className="check">
                    <Status status={run.status} conclusion={run.conclusion} />
                    <Link to={`${base}/actions/runs/${run.id}`}>{run.workflow}</Link>
                    <span className="muted small">{run.event}</span>
                  </li>
                ))}
                {statuses.map((status) => (
                  <li key={status.name} className="check">
                    <Status status={status.state} />
                    {/^https?:/.test(status.url) ? (
                      <a href={status.url} target="_blank" rel="noreferrer">
                        {status.name} <LinkExternalIcon />
                      </a>
                    ) : (
                      <span>{status.name}</span>
                    )}
                    <span className="muted small">{status.description}</span>
                  </li>
                ))}
              </ul>
            </Box>
          )}
          <p className="muted small">
            Shows GitHub Actions and commit statuses. Checks from other apps are{' '}
            <a href={`${githubUrl}/checks`} target="_blank" rel="noreferrer">
              on GitHub
            </a>
            .
          </p>
        </>
      )}
    </Loaded>
  )
}

function Files({ path, githubUrl }: { path: string; githubUrl: string }) {
  const query = useApi<PullFiles>(`${path}/files`)
  const url = `${githubUrl}/files`
  return (
    <Loaded query={query}>
      {({ files, total, additions, deletions }) => (
        <>
          <p>
            {plural(total, 'changed file')} <Counts additions={additions} deletions={deletions} />
          </p>
          {total > files.length && (
            <p className="notice">
              Only the first {files.length.toLocaleString('en')} files are shown.{' '}
              <a href={url} target="_blank" rel="noreferrer">
                See all on GitHub
              </a>
            </p>
          )}
          {files.map((file, index) => (
            <FileDiff key={file.path} file={file} githubUrl={url} eager={index < 50} />
          ))}
        </>
      )}
    </Loaded>
  )
}

const tabs = ['', 'commits', 'checks', 'files']

export function PullPage() {
  const { number = '', tab = '' } = useParams()
  const { org, repo, base } = useRepo()
  const path = `repos/${repo.name}/pulls/${number}`
  const query = useApi<Pull>(path)
  useTitle(query.data && `${query.data.title} #${number}`, `${org}/${repo.name}`)
  if (!tabs.includes(tab)) return <NotFound />
  const link = (name: string, label: string, count?: number) => (
    <Link to={`${base}/pull/${number}${name && `/${name}`}`} aria-current={tab === name ? 'page' : undefined}>
      {label} {count !== undefined && <span className="counter">{count}</span>}
    </Link>
  )
  return (
    <div className="page">
      <Loaded query={query}>
        {(pull) => (
          <>
            <h2 className="pull-title">
              {pull.title} <span className="muted">#{pull.number}</span>
            </h2>
            <p className="pull-meta">
              <PullStateBadge state={pull.state} draft={pull.draft} />
              <span>
                <b>{pull.author.login}</b> proposed merging <code className="branch">{pull.headRef}</code> into{' '}
                <code className="branch">{pull.baseRef}</code>
              </span>
              {pull.labels.map((label) => (
                <LabelTag key={label.name} label={label} />
              ))}
            </p>
            <nav className="tabs" aria-label="Pull request">
              {link('', 'Conversation')}
              {link('commits', 'Commits', pull.commits)}
              {link('checks', 'Checks')}
              {link('files', 'Files changed', pull.changedFiles)}
            </nav>
            {tab === '' && <Conversation pull={pull} />}
            {tab === 'commits' && <Commits path={path} githubUrl={pull.htmlUrl} />}
            {tab === 'checks' && <ChecksTab path={path} githubUrl={pull.htmlUrl} />}
            {tab === 'files' && <Files path={path} githubUrl={pull.htmlUrl} />}
          </>
        )}
      </Loaded>
    </div>
  )
}
