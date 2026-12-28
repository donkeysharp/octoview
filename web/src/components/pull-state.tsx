import { GitMergeIcon, GitPullRequestClosedIcon, GitPullRequestDraftIcon, GitPullRequestIcon } from '@primer/octicons-react'
import type { PullState } from '../api'

const looks = {
  open: { icon: GitPullRequestIcon, label: 'Open' },
  closed: { icon: GitPullRequestClosedIcon, label: 'Closed' },
  merged: { icon: GitMergeIcon, label: 'Merged' },
  draft: { icon: GitPullRequestDraftIcon, label: 'Draft' },
}

function look(state: PullState, draft: boolean) {
  const name = state === 'open' && draft ? 'draft' : state
  return { name, ...looks[name] }
}

export function PullStateIcon({ state, draft }: { state: PullState; draft: boolean }) {
  const { name, icon: Icon, label } = look(state, draft)
  return <Icon aria-label={label} className={`pull-${name}`} />
}

export function PullStateBadge({ state, draft }: { state: PullState; draft: boolean }) {
  const { name, icon: Icon, label } = look(state, draft)
  return (
    <span className={`pull-badge pull-badge-${name}`}>
      <Icon /> {label}
    </span>
  )
}
