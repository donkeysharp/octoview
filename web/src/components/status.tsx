import {
  AlertIcon,
  CheckCircleFillIcon,
  ClockIcon,
  DotFillIcon,
  HourglassIcon,
  QuestionIcon,
  SkipIcon,
  StopIcon,
  XCircleFillIcon,
  type Icon,
} from '@primer/octicons-react'

type Look = { label: string; icon: Icon; tone: 'success' | 'danger' | 'attention' | 'muted' }

const looks: Record<string, Look> = {
  success: { label: 'Succeeded', icon: CheckCircleFillIcon, tone: 'success' },
  failure: { label: 'Failed', icon: XCircleFillIcon, tone: 'danger' },
  error: { label: 'Failed', icon: XCircleFillIcon, tone: 'danger' },
  startup_failure: { label: 'Failed to start', icon: XCircleFillIcon, tone: 'danger' },
  timed_out: { label: 'Timed out', icon: XCircleFillIcon, tone: 'danger' },
  cancelled: { label: 'Cancelled', icon: StopIcon, tone: 'muted' },
  skipped: { label: 'Skipped', icon: SkipIcon, tone: 'muted' },
  neutral: { label: 'Neutral', icon: DotFillIcon, tone: 'muted' },
  action_required: { label: 'Action required', icon: AlertIcon, tone: 'attention' },
  in_progress: { label: 'Running', icon: DotFillIcon, tone: 'attention' },
  queued: { label: 'Queued', icon: ClockIcon, tone: 'muted' },
  pending: { label: 'Pending', icon: ClockIcon, tone: 'attention' },
  requested: { label: 'Requested', icon: ClockIcon, tone: 'muted' },
  waiting: { label: 'Waiting', icon: HourglassIcon, tone: 'attention' },
}

/** Choices for the status filter, by GitHub's name. */
export const statusFilters = ['success', 'failure', 'in_progress', 'queued', 'waiting', 'cancelled', 'skipped'].map(
  (value) => ({ value, label: looks[value].label }),
)

export function Status({ status, conclusion }: { status: string; conclusion?: string }) {
  const name = (status === 'completed' && conclusion) || status
  const { label, icon: Icon, tone } = looks[name] ?? { label: name, icon: QuestionIcon, tone: 'muted' }
  return (
    <span className="status" data-tone={tone} data-status={name}>
      <Icon />
      {label}
    </span>
  )
}

export const isDone = (item: { status: string }) => item.status === 'completed'

const failures = ['failure', 'timed_out', 'startup_failure']
export const isFailed = (item: { conclusion: string }) => failures.includes(item.conclusion)
