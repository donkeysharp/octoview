import { useState } from 'react'
import { Link } from 'react-router'
import type { Graph, GraphNode, Job, RunDetail } from '../api'
import { formatDuration, plural } from '../format'
import { ANCHOR, CARD_WIDTH, layOut } from '../graph-layout'
import { Box, useNow } from './bits'
import { useRepo } from './layout'
import { isDone, isFailed, Status, statusLabel } from './status'

// These match the sizes in styles.css.
const ROW = 36
const PADDING = 8
/** Larger groups start closed. */
const SHOWN = 5

/** One status for many jobs: the one that matters most. */
function overall(jobs: Job[]) {
  return (
    jobs.find(isFailed) ??
    jobs.find((job) => job.status === 'in_progress') ??
    jobs.find((job) => !isDone(job)) ??
    jobs.find((job) => job.conclusion === 'cancelled') ??
    jobs.find((job) => job.conclusion !== 'skipped') ??
    jobs[0]
  )
}

function summary(jobs: Job[]) {
  const counts = new Map<string, number>()
  for (const job of jobs) counts.set(statusLabel(job), (counts.get(statusLabel(job)) ?? 0) + 1)
  if (counts.size === 1) return `${plural(jobs.length, 'job')}: ${[...counts.keys()][0].toLowerCase()}`
  return [...counts].map(([label, count]) => `${count} ${label.toLowerCase()}`).join(', ')
}

function JobRow({ job, name }: { job: Job; name: string }) {
  const { base } = useRepo()
  const now = useNow(!isDone(job))
  return (
    <Link className="graph-row" to={`${base}/actions/runs/${job.runId}/job/${job.id}`} title={`${job.name}: ${statusLabel(job)}`}>
      <Status status={job.status} conclusion={job.conclusion} iconOnly />
      <span className="graph-name">{name}</span>
      {job.conclusion !== 'skipped' && <span className="muted small">{formatDuration(job.startedAt, job.completedAt, now)}</span>}
    </Link>
  )
}

/** A job GitHub has not created, because it waits for others or never ran. */
function Missing({ name, done }: { name: string; done: boolean }) {
  const status = done ? 'not_run' : 'pending'
  return (
    <span className="graph-row muted" title={`${name}: ${statusLabel({ status })}`}>
      <Status status={status} iconOnly />
      <span className="graph-name">{name}</span>
    </span>
  )
}

function Group({ node, jobs, open, onToggle, done }: { node: GraphNode; jobs: Job[]; open: boolean; onToggle: () => void; done: boolean }) {
  // Jobs of a called workflow are named "caller / job".
  const nameOf = (job: Job) => (node.kind === 'workflow' ? job.name.split(' / ').slice(1).join(' / ') || job.name : job.name)
  const total = jobs.length > 0 ? overall(jobs) : null
  return (
    <>
      <div className="graph-title" title={node.name}>
        {node.kind === 'matrix' ? 'Matrix' : 'Workflow'}: {node.name}
      </div>
      {!total && <Missing name={done ? 'No jobs ran' : 'No jobs yet'} done={done} />}
      {total && !open && (
        <div className="graph-row" title={summary(jobs)}>
          <Status status={total.status} conclusion={total.conclusion} iconOnly />
          <span className="graph-name">{summary(jobs)}</span>
        </div>
      )}
      {open && jobs.map((job) => <JobRow key={job.id} job={job} name={nameOf(job)} />)}
      {jobs.length > SHOWN && (
        <button
          type="button"
          className="graph-row graph-toggle"
          aria-expanded={open}
          aria-label={`${open ? 'Hide jobs' : `Show all ${jobs.length} jobs`} of ${node.name}`}
          onClick={onToggle}
        >
          {open ? 'Hide jobs' : `Show all ${jobs.length} jobs`}
        </button>
      )}
    </>
  )
}

export function PipelineGraph({ run, graph }: { run: RunDetail; graph: Graph }) {
  const [toggled, setToggled] = useState<Set<string>>(new Set())
  const byId = new Map(run.jobs.map((job) => [job.id, job]))
  const jobsOf = (node: GraphNode) => node.jobs.flatMap((id) => byId.get(id) ?? [])
  const isOpen = (node: GraphNode) => node.jobs.length > 0 && (node.jobs.length <= SHOWN || toggled.has(node.id))
  const toggle = (id: string) => setToggled((old) => new Set(old.has(id) ? [...old].filter((x) => x !== id) : [...old, id]))
  const rowsOf = (node: GraphNode) =>
    node.kind === 'job' ? 1 : 1 + (isOpen(node) ? node.jobs.length : 1) + (node.jobs.length > SHOWN ? 1 : 0)
  const { cards, edges, width, height } = layOut(graph.nodes, (nodes) => 2 * PADDING + ROW * nodes.reduce((sum, n) => sum + rowsOf(n), 0))
  const names = new Map(graph.nodes.map((node) => [node.id, node.name]))
  const starts = new Set(edges.map((edge) => edge.from))
  const ends = new Set(edges.map((edge) => edge.to))
  return (
    <Box
      header={
        <>
          <b>{graph.file}</b>
          <span className="muted small">on: {run.event}</span>
        </>
      }
    >
      <div className="graph-scroll">
        <div className="graph" style={{ width, height }}>
          <svg width={width} height={height} aria-hidden="true">
            {edges.map((edge) => (
              <path key={`${edge.from} ${edge.to}`} d={edge.path} />
            ))}
          </svg>
          <ul aria-label="Pipeline graph">
            {cards.map((card) => (
              <li key={card.id} className="graph-card" style={{ left: card.x, top: card.y, width: CARD_WIDTH, height: card.height }}>
                {ends.has(card.id) && <i className="graph-dot" style={{ left: 0, top: ANCHOR }} />}
                {starts.has(card.id) && <i className="graph-dot" style={{ left: '100%', top: ANCHOR }} />}
                {card.nodes.map((node) => {
                  const jobs = jobsOf(node)
                  if (node.kind !== 'job') {
                    return <Group key={node.id} node={node} jobs={jobs} open={isOpen(node)} onToggle={() => toggle(node.id)} done={isDone(run)} />
                  }
                  return jobs[0] ? <JobRow key={node.id} job={jobs[0]} name={node.name} /> : <Missing key={node.id} name={node.name} done={isDone(run)} />
                })}
                {card.nodes[0].needs.length > 0 && (
                  <span className="sr-only">Needs {card.nodes[0].needs.map((id) => names.get(id)).join(', ')}</span>
                )}
              </li>
            ))}
          </ul>
        </div>
      </div>
    </Box>
  )
}
