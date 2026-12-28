import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { directory, fail, file, job, open, pull, repo, run } from './helpers'

const pulls = { pulls: [], counts: { open: 0, closed: 0, merged: 0 }, nextCursor: '', prevCursor: '' }

describe('routes', () => {
  const data = {
    'repos/api/tree': directory(),
    'repos/api/tree?refpath=main/docs': directory({ path: 'docs' }),
    'repos/api/blob?refpath=main/main.go': file(),
    'repos/api/pulls?state=open': pulls,
    'repos/api/pulls/5': pull(),
    'repos/api/pulls/5/commits': { commits: [], total: 0 },
    'repos/api/pulls/5/checks': { runs: [], statuses: [] },
    'repos/api/pulls/5/files': { files: [], total: 0, additions: 0, deletions: 0 },
    'repos/api/workflows': [],
    'repos/api/runs?page=1': { runs: [run()], nextPage: 0 },
    'repos/api/runs/100': { ...run(), jobs: [job()] },
    'repos/api/jobs/1': job(),
    'repos/api/jobs/1/logs': { lines: ['hello log'], omitted: 0 },
  }
  it.each([
    ['/acme/api', 'main.go', 'Code'],
    ['/acme/api/tree/main/docs', 'main.go', 'Code'],
    ['/acme/api/blob/main/main.go', '2.0 KB', 'Code'],
    ['/acme/api/pulls', 'There are no open pull requests.', 'Pull requests'],
    ['/acme/api/pull/5', 'opened', 'Pull requests'],
    ['/acme/api/pull/5/commits', 'Add login', 'Pull requests'],
    ['/acme/api/pull/5/checks', 'There are no checks for the latest commit.', 'Pull requests'],
    ['/acme/api/pull/5/files', '0 changed files', 'Pull requests'],
    ['/acme/api/actions', 'Fix the build', 'Pipelines'],
    ['/acme/api/actions/runs/100', '1 job', 'Pipelines'],
    ['/acme/api/actions/runs/100/job/1', 'hello log', 'Pipelines'],
  ])('%s', async (path, text, tab) => {
    open(path, data)
    expect((await screen.findAllByText(text, { exact: false })).length).toBeGreaterThan(0)
    const tabs = within(screen.getByRole('navigation', { name: 'Repository' }))
    expect(tabs.getAllByRole('link').map((link) => link.textContent?.trim())).toEqual(['Code', 'Pull requests', 'Pipelines'])
    expect(tabs.getByRole('link', { current: 'page' })).toHaveTextContent(tab)
    expect(screen.getByRole('link', { name: /^View on GitHub/ })).toHaveAttribute('href', `https://github.com${path}`)
    expect(screen.getByText('private')).toBeInTheDocument()
  })

  it.each(['/nope', '/acme/api/wiki', '/other/api', '/acme/api/pull/5/nope'])('%s is not found', async (path) => {
    open(path, data)
    expect(await screen.findByText('Page not found')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Go to the main page' })).toHaveAttribute('href', '/')
  })
})

describe('themes', () => {
  it('follows the system first, then remembers a choice', async () => {
    const view = open('/', { repos: [] })
    expect(document.documentElement.dataset.colorMode).toBe('auto')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Theme' }), 'dark')
    expect(document.documentElement.dataset.colorMode).toBe('dark')
    view.unmount()
    open('/', { repos: [] })
    expect(document.documentElement.dataset.colorMode).toBe('dark')
    expect(screen.getByRole('combobox', { name: 'Theme' })).toHaveValue('dark')
  })
})

describe('page states', () => {
  it('shows a loading indicator', () => {
    open('/acme/api')
    expect(screen.getByRole('status')).toBeInTheDocument()
  })

  it.each([
    [502, 'token_invalid', "The server's GitHub token is invalid"],
    [403, 'permission_denied', 'The token cannot read this'],
    [502, 'github_unavailable', 'GitHub is unavailable'],
    [404, 'not_found', 'Not found'],
    [500, 'internal', 'Something went wrong'],
  ])('explains %s %s, keeps the tabs, and retries', async (status, code, title) => {
    const { responses } = open('/acme/api/pulls', { 'repos/api/pulls?state=open': fail(status, code) })
    expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument()
    expect(screen.getByText(`message for ${code}`)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Pipelines' })).toBeInTheDocument()
    responses['repos/api/pulls?state=open'] = pulls
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('There are no open pull requests.')).toBeInTheDocument()
  })

  it('says when a rate limit ends', async () => {
    const resetAt = '2026-12-28T15:30:00Z'
    open('/acme/api/pulls', { 'repos/api/pulls?state=open': fail(429, 'rate_limited', { resetAt }) })
    expect(await screen.findByText('GitHub rate limit reached')).toBeInTheDocument()
    expect(screen.getByText(`Try again after ${new Date(resetAt).toLocaleTimeString()}.`)).toBeInTheDocument()
  })

  it('reports an unknown repository and an unreachable server', async () => {
    open('/acme/new', { 'repos/new': fail(404, 'unknown_repository') })
    expect(await screen.findByText('Unknown repository')).toBeInTheDocument()
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('failed')))
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Octoview is unreachable')).toBeInTheDocument()
  })
})

describe('main page', () => {
  const repos = [
    repo({ id: 2, name: 'web', description: 'The site', visibility: 'public' }),
    repo(),
    repo({ id: 3, name: 'legacy', description: 'Old API code', archived: true }),
    repo({ id: 4, name: 'empty', pushedAt: null, description: '' }),
  ]
  const names = () => within(screen.getByRole('list', { name: 'Repositories' })).getAllByRole('link').map((l) => l.textContent)

  it('counts and lists repositories in the order given', async () => {
    open('/', { repos })
    expect(await screen.findByRole('heading', { name: '4 repositories' })).toBeInTheDocument()
    expect(screen.getByText(/^Synced/)).toBeInTheDocument()
    expect(names()).toEqual(['web', 'api', 'legacy', 'empty'])
    expect(screen.getByRole('link', { name: 'api' })).toHaveAttribute('href', '/acme/api')
    expect(screen.getByText('archived')).toBeInTheDocument()
    expect(screen.getByText('Never pushed')).toBeInTheDocument()
  })

  it('filters by name and description', async () => {
    const { at } = open('/', { repos })
    const box = await screen.findByRole('textbox', { name: 'Find a repository' })
    await userEvent.type(box, 'API')
    expect(names()).toEqual(['api', 'legacy'])
    expect(screen.getByText('2 matches')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: '4 repositories' })).toBeInTheDocument()
    expect(at()).toBe('/?q=API')
    await userEvent.type(box, 'zzz')
    expect(screen.getByText(/No repository matches/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Clear filter' }))
    expect(names()).toHaveLength(4)
  })

  it('explains an empty catalog', async () => {
    open('/', { repos: [] })
    expect(await screen.findByRole('heading', { name: '0 repositories' })).toBeInTheDocument()
    expect(screen.getByText(/cannot see any repositories in acme/)).toBeInTheDocument()
  })
})

describe('GitHub URL input', () => {
  const target = 'https://github.com/acme/api/pulls'
  const responses = { repos: [], [`resolve?url=${target}`]: { path: '/acme/api/pulls' }, 'repos/api/pulls?state=open': pulls }

  it.each(['Enter', 'button'])('opens the page with %s', async (how) => {
    const { at } = open('/', responses)
    const input = screen.getByRole('textbox', { name: 'Open a GitHub URL' })
    await userEvent.type(input, how === 'Enter' ? `${target}{Enter}` : target)
    if (how === 'button') await userEvent.click(screen.getByRole('button', { name: 'Open' }))
    await waitFor(() => expect(at()).toBe('/acme/api/pulls'))
  })

  it('explains a failure, offers links, and keeps the text', async () => {
    const issue = 'https://github.com/acme/api/issues/3'
    const { at } = open('/', {
      repos: [],
      [`resolve?url=${issue}`]: fail(422, 'unsupported_page', { repoPath: '/acme/api', githubUrl: issue }),
    })
    const input = screen.getByRole('textbox', { name: 'Open a GitHub URL' })
    await userEvent.type(input, `${issue}{Enter}`)
    expect(await screen.findByText(/message for unsupported_page/)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open the repository' })).toHaveAttribute('href', '/acme/api')
    expect(screen.getByRole('link', { name: 'Open on GitHub' })).toHaveAttribute('href', issue)
    expect(input).toHaveValue(issue)
    expect(at()).toBe('/')
  })
})
