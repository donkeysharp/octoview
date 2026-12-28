import { render } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { createQueryClient, type Job, type Pull, type Repo, type Run, type RepoFile, type Directory } from '../src/api'
import { Providers, routes } from '../src/app'

type Failure = { status: number; error: { code: string; message: string; [key: string]: unknown } }
export const fail = (status: number, code: string, extra = {}): Failure => ({ status, error: { code, message: `message for ${code}`, ...extra } })

/** Responses by path and query below /_api/. A function is called on each request. */
export type Responses = Record<string, unknown>

export const repo = (extra: Partial<Repo> = {}): Repo => ({
  id: 1,
  name: 'api',
  description: 'The api service',
  visibility: 'private',
  defaultBranch: 'main',
  language: 'Go',
  archived: false,
  pushedAt: '2026-12-20T10:00:00Z',
  htmlUrl: 'https://github.com/acme/api',
  ...extra,
})

const common: Responses = { meta: { org: 'acme', lastSync: '2026-12-27T10:00:00Z' }, 'repos/api': repo() }

export function open(path: string, responses: Responses = {}) {
  const all: Responses = { ...common, ...responses }
  const requests: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      const key = decodeURIComponent(url.replace('/_api/', ''))
      requests.push(key)
      let body = all[key]
      if (typeof body === 'function') body = body()
      if (body === undefined) body = fail(404, 'not_found')
      const failure = body as Partial<Failure>
      return failure.error
        ? new Response(JSON.stringify({ error: failure.error }), { status: failure.status })
        : new Response(JSON.stringify(body))
    }),
  )
  const router = createMemoryRouter(routes, { initialEntries: [path] })
  const view = render(
    <Providers client={createQueryClient()}>
      <RouterProvider router={router} />
    </Providers>,
  )
  const at = () => router.state.location.pathname + router.state.location.search + router.state.location.hash
  return { ...view, router, requests, at, responses: all }
}

const at = { ref: 'main', refType: 'branch' as const, commitSha: 'c'.repeat(40) }

export const directory = (extra: Partial<Directory> = {}): Directory => ({
  ...at,
  path: '',
  commit: { sha: 'c'.repeat(40), message: 'Latest change\n\nBody', author: { login: 'Ada', avatarUrl: '' }, date: '2026-12-01T00:00:00Z' },
  entries: [
    { name: 'docs', type: 'dir', sha: '1', size: 0 },
    { name: 'lib', type: 'submodule', sha: 'abcdef123', size: 0 },
    { name: 'main.go', type: 'file', sha: '2', size: 10 },
  ],
  ...extra,
})

export const file = (extra: Partial<RepoFile> = {}): RepoFile => ({
  ...at,
  path: 'main.go',
  sha: 'f'.repeat(40),
  size: 2048,
  kind: 'text',
  text: 'package main\n\nfunc main() {}\n',
  ...extra,
})

const ada = { login: 'ada', avatarUrl: '' }

export const pull = (extra: Partial<Pull> = {}): Pull => ({
  number: 5,
  title: 'Add login',
  state: 'open',
  draft: false,
  author: ada,
  labels: [],
  createdAt: '2026-12-01T00:00:00Z',
  body: 'Adds a **login** page',
  baseRef: 'main',
  headRef: 'feature/login',
  headSha: 'a'.repeat(40),
  commits: 2,
  changedFiles: 3,
  additions: 4,
  deletions: 1,
  htmlUrl: 'https://github.com/acme/api/pull/5',
  timeline: [],
  ...extra,
})

export const run = (extra: Partial<Run> = {}): Run => ({
  id: 100,
  title: 'Fix the build',
  workflow: 'CI',
  number: 7,
  attempt: 1,
  status: 'completed',
  conclusion: 'success',
  branch: 'main',
  sha: 'b'.repeat(40),
  event: 'push',
  actor: ada,
  startedAt: '2026-12-01T00:00:00Z',
  updatedAt: '2026-12-01T00:01:35Z',
  htmlUrl: 'https://github.com/acme/api/actions/runs/100',
  ...extra,
})

export const job = (extra: Partial<Job> = {}): Job => ({
  id: 1,
  runId: 100,
  name: 'build',
  status: 'completed',
  conclusion: 'success',
  startedAt: '2026-12-01T00:00:00Z',
  completedAt: '2026-12-01T00:01:00Z',
  steps: [{ number: 1, name: 'Checkout', status: 'completed', conclusion: 'success', startedAt: null, completedAt: null }],
  htmlUrl: 'https://github.com/acme/api/actions/runs/100/job/1',
  ...extra,
})
