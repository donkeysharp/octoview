import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { parsePatch } from '../src/components/diff'
import type { PullFile, PullState, TimelineItem } from '../src/api'
import { open, pull, run } from './helpers'

const ada = { login: 'ada', avatarUrl: '' }
const when = '2026-12-01T00:00:00Z'

describe('pull request list', () => {
  const page = (state: PullState, extra = {}) => ({
    pulls: [{ number: 5, title: `A ${state} one`, state, draft: false, author: ada, labels: [{ name: 'bug', color: 'ff0000' }], comments: 3, createdAt: when }],
    counts: { open: 2, closed: 1, merged: 37 },
    nextCursor: '',
    prevCursor: '',
    ...extra,
  })

  it('filters by state and keeps it in the address', async () => {
    const { at } = open('/acme/api/pulls', {
      'repos/api/pulls?state=open': page('open'),
      'repos/api/pulls?state=closed': page('closed'),
      'repos/api/pulls?state=merged': page('merged'),
    })
    expect(await screen.findByRole('link', { name: 'A open one' })).toHaveAttribute('href', '/acme/api/pull/5')
    expect(screen.getByText('bug')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /2 Open/ })).toHaveAttribute('aria-current', 'page')
    for (const state of ['Closed', 'Merged']) {
      await userEvent.click(screen.getByRole('link', { name: new RegExp(`\\d+ ${state}`) }))
      expect(await screen.findByText(`A ${state.toLowerCase()} one`)).toBeInTheDocument()
      expect(at()).toBe(`/acme/api/pulls?state=${state.toLowerCase()}`)
    }
  })

  it('marks drafts, pages, and shows the empty state', async () => {
    const draft = page('open', { nextCursor: 'n1' })
    draft.pulls[0].draft = true
    open('/acme/api/pulls', {
      'repos/api/pulls?state=open': draft,
      'repos/api/pulls?state=open&after=n1': page('open', { pulls: [], prevCursor: 'p1' }),
    })
    expect(await screen.findByText('Draft')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Previous' })).toBeNull()
    await userEvent.click(screen.getByRole('link', { name: 'Next' }))
    expect(await screen.findByText('There are no open pull requests.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute('href', '/acme/api/pulls?state=open&before=p1')
  })
})

describe('conversation', () => {
  const item = (extra: Partial<TimelineItem>): TimelineItem => ({
    id: 1, type: 'comment', outcome: '', author: { login: 'grace', avatarUrl: '' }, body: '', createdAt: when, threads: [], ...extra,
  })

  it('shows comments, review outcomes, and code comments with replies', async () => {
    open('/acme/api/pull/5', {
      'repos/api/pulls/5': pull({
        timeline: [
          item({ id: 1, body: 'Looks *good*' }),
          item({
            id: 2, type: 'review', outcome: 'changes_requested', body: 'Fix it',
            threads: [{
              path: 'src/a.go', line: 3, diffHunk: '@@ -1 +1,2 @@\n a\n+bad line',
              comments: [
                { id: 21, author: { login: 'grace', avatarUrl: '' }, body: 'Rename this', createdAt: when },
                { id: 22, author: ada, body: 'Done now', createdAt: when },
              ],
            }],
          }),
          item({ id: 3, type: 'review', outcome: 'approved' }),
        ],
      }),
    })
    const items = within(await screen.findByRole('list', { name: 'Conversation' }))
    expect(items.getByText('login').tagName).toBe('STRONG')
    expect(items.getByText('good').tagName).toBe('EM')
    expect(items.getByText(/requested changes/).closest('.box-header')).toHaveTextContent('grace')
    expect(items.getByText(/approved these changes/).closest('.box-header')).toHaveTextContent('grace')
    expect(items.getByText('src/a.go:3')).toBeInTheDocument()
    expect(items.getByText('+bad line')).toBeInTheDocument()
    expect(items.getByText('Rename this')).toBeInTheDocument()
    expect(items.getByText('Done now')).toBeInTheDocument()
  })

  it('lists commits and says when some are missing', async () => {
    const commit = (sha: string, message: string) => ({ sha, message, author: ada, date: when })
    open('/acme/api/pull/5/commits', {
      'repos/api/pulls/5': pull(),
      'repos/api/pulls/5/commits': { commits: [commit('1111111aaa', 'First\n\nbody'), commit('2222222bbb', 'Second')], total: 300 },
    })
    const list = within(await screen.findByRole('list', { name: 'Commits' }))
    expect(list.getAllByRole('listitem').map((li) => li.textContent)).toEqual([
      expect.stringMatching(/^First1111111ada/),
      expect.stringMatching(/^Second2222222ada/),
    ])
    expect(screen.getByText(/2 of 300 commits/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'See all on GitHub' })).toHaveAttribute('href', 'https://github.com/acme/api/pull/5/commits')
  })
})

describe('checks', () => {
  it('links runs inside Octoview and statuses outside', async () => {
    open('/acme/api/pull/5/checks', {
      'repos/api/pulls/5': pull(),
      'repos/api/pulls/5/checks': {
        runs: [run({ conclusion: 'failure' })],
        statuses: [
          { name: 'ci/external', state: 'success', description: 'ok', url: 'https://ci.example.com/1' },
          { name: 'ci/bad', state: 'pending', description: '', url: 'javascript:alert(1)' },
        ],
      },
    })
    expect(await screen.findByRole('link', { name: 'CI' })).toHaveAttribute('href', '/acme/api/actions/runs/100')
    expect(screen.getByText('Failed')).toBeInTheDocument()
    const external = screen.getByRole('link', { name: /ci\/external/ })
    expect(external).toHaveAttribute('href', 'https://ci.example.com/1')
    expect(external).toHaveAttribute('target', '_blank')
    expect(screen.getByText('ci/bad').tagName).toBe('SPAN')
  })

  it('says when there are none', async () => {
    open('/acme/api/pull/5/checks', { 'repos/api/pulls/5': pull(), 'repos/api/pulls/5/checks': { runs: [], statuses: [] } })
    expect(await screen.findByText('There are no checks for the latest commit.')).toBeInTheDocument()
  })
})

describe('changed files', () => {
  const file = (extra: Partial<PullFile>): PullFile => ({ path: 'a.go', oldPath: '', status: 'modified', additions: 0, deletions: 0, patch: '', ...extra })

  it('shows every kind of change', async () => {
    open('/acme/api/pull/5/files', {
      'repos/api/pulls/5': pull(),
      'repos/api/pulls/5/files': {
        total: 3500, additions: 10, deletions: 4,
        files: [
          file({ path: 'new.go', status: 'added', additions: 1, patch: '@@ -0,0 +1 @@\n+created' }),
          file({ path: 'gone.go', status: 'removed', deletions: 1, patch: '@@ -1 +0,0 @@\n-deleted' }),
          file({ path: 'to.md', oldPath: 'from.md', status: 'renamed' }),
          file({ path: 'logo.png' }),
        ],
      },
    })
    const added = within(await screen.findByRole('region', { name: 'new.go' }))
    expect(added.getByText('Added')).toBeInTheDocument()
    expect(added.getByText('+created')).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'gone.go' })).getByText('-deleted')).toBeInTheDocument()
    const renamed = within(screen.getByRole('region', { name: 'to.md' }))
    expect(renamed.getByText('from.md -> to.md')).toBeInTheDocument()
    expect(renamed.getByText('Renamed without changes.')).toBeInTheDocument()
    const binary = within(screen.getByRole('region', { name: 'logo.png' }))
    expect(binary.getByText(/No diff available/)).toBeInTheDocument()
    expect(binary.getByRole('link')).toHaveAttribute('href', 'https://github.com/acme/api/pull/5/files')
    expect(screen.getByText(/Only the first 4 files/)).toBeInTheDocument()
    expect(screen.getByLabelText('10 added, 4 removed')).toBeInTheDocument()

    await userEvent.click(added.getByRole('button', { expanded: true }))
    await waitFor(() => expect(added.queryByText('+created')).toBeNull())
    expect(added.getByText('new.go')).toBeInTheDocument()
  })

  it('numbers lines on both sides', () => {
    expect(parsePatch('@@ -10,3 +20,3 @@ func\n a\n-b\n+c\n d\n\\ No newline at end of file').slice(1)).toEqual([
      { kind: 'same', old: 10, new: 20, text: 'a' },
      { kind: 'del', old: 11, text: 'b' },
      { kind: 'add', new: 21, text: 'c' },
      { kind: 'same', old: 12, new: 22, text: 'd' },
      { kind: 'note', text: 'No newline at end of file' },
    ])
  })
})
