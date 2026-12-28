import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderAnsi } from '../src/components/log'
import { Status } from '../src/components/status'
import { layOut } from '../src/graph-layout'
import { fail, job, open, run } from './helpers'

const workflows = [{ id: 7, name: 'CI', file: 'ci.yml' }, { id: 8, name: 'Nightly', file: 'nightly.yml' }]
const step = (number: number, name: string, status: string, conclusion: string) => ({ number, name, status, conclusion, startedAt: null, completedAt: null })

describe('status', () => {
  it.each([
    ['queued', '', 'Queued'], ['waiting', '', 'Waiting'], ['in_progress', '', 'Running'], ['completed', 'success', 'Succeeded'],
    ['completed', 'failure', 'Failed'], ['completed', 'cancelled', 'Cancelled'], ['completed', 'skipped', 'Skipped'],
    ['completed', 'timed_out', 'Timed out'], ['brand_new', '', 'brand_new'],
  ])('%s %s is "%s" with an icon', (status, conclusion, label) => {
    const { container } = render(<Status status={status} conclusion={conclusion} />)
    expect(container).toHaveTextContent(label)
    expect(container.querySelector('svg')).toBeInTheDocument()
  })
})

describe('run list', () => {
  it('shows run facts and applies filters from the address', async () => {
    const { at } = open('/acme/api/actions?workflow=ci.yml&branch=main', {
      'repos/api/workflows': workflows,
      'repos/api/runs?workflow=ci.yml&branch=main&page=1': { runs: [run()], nextPage: 2 },
      'repos/api/runs?workflow=ci.yml&branch=main&status=failure&page=1': { runs: [], nextPage: 0 },
      'repos/api/runs?page=1': { runs: [run()], nextPage: 0 },
    })
    const row = (await screen.findByRole('link', { name: 'Fix the build' })).closest('li')!
    for (const text of ['Succeeded', 'CI #7', 'main', 'bbbbbbb', 'push by ada', '1m 35s']) expect(row).toHaveTextContent(text)
    expect(await screen.findByRole('option', { name: 'Nightly' })).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Workflow' })).toHaveValue('ci.yml')
    expect(screen.getByRole('link', { name: 'Next' })).toHaveAttribute('href', '/acme/api/actions?workflow=ci.yml&branch=main&page=2')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Status' }), 'Failed')
    expect(await screen.findByText('No pipeline runs match these filters.')).toBeInTheDocument()
    expect(at()).toBe('/acme/api/actions?workflow=ci.yml&branch=main&status=failure')
    await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
    expect(at()).toBe('/acme/api/actions')
  })

  it('filters by branch', async () => {
    const { at } = open('/acme/api/actions', {
      'repos/api/workflows': [],
      'repos/api/refs': { branches: ['main', 'dev'], tags: ['v1'] },
      'repos/api/runs?page=1': { runs: [], nextPage: 0 },
      'repos/api/runs?branch=dev&page=1': { runs: [], nextPage: 0 },
    })
    expect(await screen.findByText('There are no pipeline runs.')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'All branches' }))
    await userEvent.click(await screen.findByRole('option', { name: 'dev' }))
    expect(screen.queryByRole('option', { name: 'v1' })).toBeNull()
    expect(at()).toBe('/acme/api/actions?branch=dev')
  })
})

describe('run page', () => {
  const failed = job({ id: 2, name: 'test', conclusion: 'failure', steps: [step(1, 'Checkout', 'completed', 'success'), step(2, 'Run tests', 'completed', 'failure')] })

  it('expands the first failed job and marks its failed step', async () => {
    open('/acme/api/actions/runs/100', {
      'repos/api/runs/100': { ...run({ conclusion: 'failure' }), jobs: [job(), failed, job({ id: 3, name: 'lint', conclusion: 'failure' })] },
    })
    const steps = within(await screen.findByRole('list', { name: 'Steps of test' }))
    expect(steps.getByText('Run tests').closest('li')).toHaveAttribute('data-failed')
    expect(steps.getByText('Checkout').closest('li')).not.toHaveAttribute('data-failed')
    expect(screen.queryByRole('list', { name: 'Steps of build' })).toBeNull()
    expect(screen.queryByRole('list', { name: 'Steps of lint' })).toBeNull()
    expect(screen.getByRole('link', { name: 'test' })).toHaveAttribute('href', '/acme/api/actions/runs/100/job/2')
    await userEvent.click(screen.getByRole('button', { name: 'Show steps of build' }))
    expect(screen.getByRole('list', { name: 'Steps of build' })).toBeInTheDocument()
  })

  it('keeps jobs closed when all succeeded', async () => {
    open('/acme/api/actions/runs/100', { 'repos/api/runs/100': { ...run(), jobs: [job(), job({ id: 2, name: 'test' })] } })
    expect(await screen.findByText('2 jobs')).toBeInTheDocument()
    expect(screen.queryByRole('list', { name: /Steps of/ })).toBeNull()
  })
})

describe('pipeline graph', () => {
  const node = (id: string, needs: string[] = [], jobs: number[] = [], kind = 'job') => ({ id, name: id, kind, needs, jobs })
  const show = (nodes: object[], jobs: object[], extra = {}) =>
    open('/acme/api/actions/runs/100', { 'repos/api/runs/100': { ...run(extra), jobs, graph: { file: 'ci.yml', nodes } } })

  it('links jobs, says what they need, and marks jobs that did not start', async () => {
    show([node('build', [], [1]), node('test', ['build'], [2]), node('deploy', ['test'])], [job(), job({ id: 2, name: 'test', status: 'in_progress', conclusion: '' })], {
      status: 'in_progress',
      conclusion: '',
    })
    const graph = within(await screen.findByRole('list', { name: 'Pipeline graph' }))
    expect(graph.getByRole('link', { name: /build/ })).toHaveAttribute('href', '/acme/api/actions/runs/100/job/1')
    expect(graph.getByRole('link', { name: /test/ })).toHaveTextContent('Running')
    const deploy = graph.getAllByRole('listitem')[2]
    expect(deploy).toHaveTextContent('Pendingdeploy')
    expect(deploy).toHaveTextContent('Needs test')
    expect(within(deploy).queryByRole('link')).toBeNull()
    expect(document.querySelectorAll('.graph > svg path')).toHaveLength(2)
  })

  it('closes large groups and shows the worst result', async () => {
    const jobs = Array.from({ length: 8 }, (_, i) => job({ id: i + 1, name: `test (${i})`, conclusion: i === 5 ? 'failure' : 'success' }))
    show([node('test', [], jobs.map((j) => j.id), 'matrix'), node('report', ['test'])], jobs, { conclusion: 'failure' })
    const graph = within(await screen.findByRole('list', { name: 'Pipeline graph' }))
    expect(graph.getByText('Matrix: test')).toBeInTheDocument()
    expect(graph.getByText('7 succeeded, 1 failed').closest('.graph-row')!.querySelector('[data-status="failure"]')).toBeInTheDocument()
    expect(graph.getAllByRole('listitem')[1]).toHaveTextContent('Not run')
    expect(graph.queryByRole('link')).toBeNull()
    await userEvent.click(graph.getByRole('button', { name: 'Show all 8 jobs of test' }))
    expect(graph.getAllByRole('link')).toHaveLength(8)
  })

  it('names the jobs of a called workflow without the caller', async () => {
    show([node('deploy', [], [1, 2], 'workflow')], [job({ name: 'deploy / a' }), job({ id: 2, name: 'deploy / b / c' })])
    const graph = within(await screen.findByRole('list', { name: 'Pipeline graph' }))
    expect(graph.getByText('a')).toBeInTheDocument()
    expect(graph.getByText('b / c')).toBeInTheDocument()
  })

  it('says when there is no graph', async () => {
    open('/acme/api/actions/runs/100', { 'repos/api/runs/100': { ...run(), jobs: [job()], graph: null } })
    expect(await screen.findByText(/There is no graph for this run/)).toBeInTheDocument()
  })
})

describe('graph layout', () => {
  const node = (id: string, ...needs: string[]) => ({ id, name: id, kind: 'job' as const, needs, jobs: [] })
  const lay = (...nodes: ReturnType<typeof node>[]) => layOut(nodes, (members) => members.length * 50)

  it('groups jobs with the same neighbors and orders columns by need', () => {
    const { cards, edges } = lay(node('deploy', 'unit', 'lint'), node('unit', 'build'), node('lint', 'build'), node('build'))
    expect(cards.map((c) => [c.nodes.map((n) => n.id).join('+'), c.column])).toEqual([['deploy', 2], ['unit+lint', 1], ['build', 0]])
    expect(edges.map((e) => `${e.from}>${e.to}`)).toEqual(['build>unit', 'unit>deploy'])
  })

  it('leaves out lines implied by others', () => {
    const { edges } = lay(node('a'), node('b', 'a'), node('c', 'a', 'b'))
    expect(edges.map((e) => `${e.from}>${e.to}`)).toEqual(['a>b', 'b>c'])
  })

  it('takes long lines around the cards between', () => {
    const { cards, edges } = lay(node('a'), node('x'), node('b', 'a'), node('c', 'b', 'x'))
    const path = edges.find((e) => e.from === 'x')!.path
    const y = Number(/ (\S+) h /.exec(path)![1])
    const between = cards.find((c) => c.id === 'b')!
    expect(y < between.y || y > between.y + between.height).toBe(true)
  })

  it('does not overlap cards', () => {
    const { cards, height } = lay(node('a'), node('b'), node('c', 'a'), node('d', 'b'), node('e', 'a', 'b'))
    for (const p of cards) {
      expect(p.y + p.height).toBeLessThanOrEqual(height)
      for (const q of cards) if (p !== q && p.column === q.column) expect(p.y + p.height <= q.y || q.y + q.height <= p.y).toBe(true)
    }
  })
})

describe('job page', () => {
  const at = '/acme/api/actions/runs/100/job/1'

  it('shows the log with numbers after omitted lines and without timestamps', async () => {
    const { container } = open(at, {
      'repos/api/jobs/1': job(),
      'repos/api/jobs/1/logs': { lines: ['2026-12-02T14:00:01.1234567Z \u001b[31mred\u001b[0m plain', '2026-12-02T14:00:01.1234567Z ##[error]Boom'], omitted: 2000 },
    })
    expect(await screen.findByText('red')).toHaveClass('ansi-red')
    expect(screen.getByText('Boom').closest('.ansi-red')).toBeInTheDocument()
    expect(screen.getByText(/2,000 earlier lines are omitted/)).toBeInTheDocument()
    expect([...container.querySelectorAll('.line-number')].map((n) => n.textContent)).toEqual(['2001', '2002'])
    expect(container.querySelector('.lines')).not.toHaveTextContent('2026-12-02')
    expect(screen.getByRole('link', { name: 'View this job on GitHub' })).toHaveAttribute('href', job().htmlUrl)
  })

  it('shows steps instead of a log while running', async () => {
    const { requests } = open(at, { 'repos/api/jobs/1': job({ status: 'in_progress', conclusion: '', completedAt: null }) })
    expect(await screen.findByText('The log appears here when the job completes.')).toBeInTheDocument()
    expect(screen.getByText('Checkout')).toBeInTheDocument()
    expect(requests).not.toContain('repos/api/jobs/1/logs')
  })

  it('says when the log expired', async () => {
    open(at, { 'repos/api/jobs/1': job(), 'repos/api/jobs/1/logs': fail(410, 'log_expired') })
    expect(await screen.findByText('Log not available')).toBeInTheDocument()
  })

  it('drops escape codes that are not colors', () => {
    const { container } = render(<>{renderAnsi('\u001b[2K\u001b[1;38;5;12mbold\u001b[22m \u001b[92mok\u001b[39m!')}</>)
    expect(container.innerHTML).toBe('<span class="ansi-bold">bold</span> <span class="ansi-green">ok</span>!')
  })
})

describe('live refresh', () => {
  const setVisible = (state: 'visible' | 'hidden') => {
    Object.defineProperty(document, 'visibilityState', { value: state, configurable: true })
    document.dispatchEvent(new Event('visibilitychange', { bubbles: true }))
  }
  const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
  afterEach(() => setVisible('visible'))

  it.each([
    ['/acme/api/actions/runs/100', 'repos/api/runs/100', (r: object) => ({ ...r, jobs: [] })],
    ['/acme/api/actions', 'repos/api/runs?page=1', (r: object) => ({ runs: [r], nextPage: 0 })],
  ])('%s updates until complete and pauses while hidden', async (path, key, wrap) => {
    vi.useFakeTimers()
    const { requests, responses } = open(path, { 'repos/api/workflows': [], [key]: wrap(run({ status: 'in_progress', conclusion: '' })) })
    const count = () => requests.filter((r) => r === key).length
    await advance(100)
    expect(document.querySelector('[data-status="in_progress"]')).toBeInTheDocument()
    expect(count()).toBe(1)
    await advance(15_000)
    expect(count()).toBe(2)

    act(() => setVisible('hidden'))
    await advance(60_000)
    expect(count()).toBe(2)
    act(() => setVisible('visible'))
    await advance(100)
    expect(count()).toBe(3)

    responses[key] = wrap(run())
    await advance(15_000)
    expect(count()).toBe(4)
    expect(document.querySelector('[data-status="success"]')).toBeInTheDocument()
    await advance(60_000)
    expect(count()).toBe(4)
  })
})
