import { CommentIcon } from '@primer/octicons-react'
import { Label } from '@primer/react'
import { Link, useSearchParams } from 'react-router'
import { useApi, type PullPage, type PullState } from '../api'
import { Box, LabelTag, Time, useTitle } from '../components/bits'
import { useRepo } from '../components/layout'
import { PullStateIcon } from '../components/pull-state'
import { Loaded } from '../components/states'
import { plural } from '../format'

const states: { state: PullState; label: string }[] = [
  { state: 'open', label: 'Open' },
  { state: 'closed', label: 'Closed' },
  { state: 'merged', label: 'Merged' },
]

export function PullsPage() {
  const { org, repo, base } = useRepo()
  const [params] = useSearchParams()
  const state = states.find((s) => s.state === params.get('state'))?.state ?? 'open'
  const query = useApi<PullPage>(`repos/${repo.name}/pulls`, {
    state,
    after: params.get('after') ?? undefined,
    before: params.get('before') ?? undefined,
  })
  useTitle('Pull requests', `${org}/${repo.name}`)
  const link = (extra: Record<string, string>) => `?${new URLSearchParams({ state, ...extra })}`
  return (
    <div className="page">
      <Loaded query={query}>
        {(page) => (
          <>
            <Box
              header={
                <nav className="filters" aria-label="State">
                  {states.map((s) => (
                    <Link key={s.state} to={`?state=${s.state}`} aria-current={s.state === state ? 'page' : undefined}>
                      <PullStateIcon state={s.state} draft={false} /> {page.counts[s.state].toLocaleString('en')} {s.label}
                    </Link>
                  ))}
                </nav>
              }
            >
              {page.pulls.length === 0 ? (
                <p className="empty">There are no {state} pull requests.</p>
              ) : (
                <ul className="list" aria-label="Pull requests">
                  {page.pulls.map((pull) => (
                    <li key={pull.number}>
                      <div className="list-title">
                        <PullStateIcon state={pull.state} draft={pull.draft} />
                        <Link to={`${base}/pull/${pull.number}`}>{pull.title}</Link>
                        {pull.draft && <Label>Draft</Label>}
                        {pull.labels.map((label) => (
                          <LabelTag key={label.name} label={label} />
                        ))}
                      </div>
                      <p className="muted small">
                        <span>
                          #{pull.number} opened <Time date={pull.createdAt} /> by {pull.author.login}
                        </span>
                        {pull.comments > 0 && (
                          <span title={plural(pull.comments, 'comment')}>
                            <CommentIcon aria-label="Comments" /> {pull.comments}
                          </span>
                        )}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </Box>
            <nav className="pager" aria-label="Pages">
              {page.prevCursor && <Link to={link({ before: page.prevCursor })}>Previous</Link>}
              {page.nextCursor && <Link to={link({ after: page.nextCursor })}>Next</Link>}
            </nav>
          </>
        )}
      </Loaded>
    </div>
  )
}
