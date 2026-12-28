import { QueryClient, useQuery, type UseQueryOptions } from '@tanstack/react-query'

export type User = { login: string; avatarUrl: string }
export type Meta = { org: string; lastSync: string | null }
export type Repo = {
  id: number
  name: string
  description: string
  visibility: string
  defaultBranch: string
  language: string
  archived: boolean
  pushedAt: string | null
  htmlUrl: string
}
export type Refs = { branches: string[]; tags: string[] }
type Location = { ref: string; refType: 'branch' | 'tag' | 'commit'; path: string; commitSha: string }
export type Commit = { sha: string; message: string; author: User; date: string | null }
export type Entry = { name: string; type: 'dir' | 'file' | 'symlink' | 'submodule'; sha: string; size: number }
export type Directory = Location & { commit: Commit; entries: Entry[] }
export type RepoFile = Location & {
  sha: string
  size: number
  kind: 'text' | 'image' | 'binary' | 'too_large'
  text: string
}
export type PullState = 'open' | 'closed' | 'merged'
export type Label = { name: string; color: string }
export type PullSummary = {
  number: number
  title: string
  state: PullState
  draft: boolean
  author: User
  labels: Label[]
  comments: number
  createdAt: string
}
export type PullPage = {
  pulls: PullSummary[]
  counts: Record<PullState, number>
  nextCursor: string
  prevCursor: string
}
export type Comment = { id: number; author: User; body: string; createdAt: string | null }
export type Thread = { path: string; line: number; diffHunk: string; comments: Comment[] }
export type TimelineItem = Comment & {
  type: 'comment' | 'review'
  outcome: '' | 'approved' | 'changes_requested' | 'commented' | 'dismissed'
  threads: Thread[]
}
export type Pull = Omit<PullSummary, 'comments'> & {
  body: string
  baseRef: string
  headRef: string
  headSha: string
  commits: number
  changedFiles: number
  additions: number
  deletions: number
  htmlUrl: string
  timeline: TimelineItem[]
}
export type PullCommits = { commits: Commit[]; total: number }
export type PullFile = {
  path: string
  oldPath: string
  status: string
  additions: number
  deletions: number
  patch: string
}
export type PullFiles = { files: PullFile[]; total: number; additions: number; deletions: number }
export type CommitStatus = { name: string; state: string; description: string; url: string }
export type Checks = { runs: Run[]; statuses: CommitStatus[] }
export type Workflow = { id: number; name: string; file: string }
export type Run = {
  id: number
  title: string
  workflow: string
  number: number
  attempt: number
  status: string
  conclusion: string
  branch: string
  sha: string
  event: string
  actor: User
  startedAt: string | null
  updatedAt: string | null
  htmlUrl: string
}
export type RunPage = { runs: Run[]; nextPage: number }
export type Step = {
  number: number
  name: string
  status: string
  conclusion: string
  startedAt: string | null
  completedAt: string | null
}
export type Job = Omit<Step, 'number'> & { id: number; runId: number; steps: Step[]; htmlUrl: string }
export type GraphNode = { id: string; name: string; kind: 'job' | 'matrix' | 'workflow'; needs: string[]; jobs: number[] }
export type Graph = { file: string; nodes: GraphNode[] }
export type RunDetail = Run & { jobs: Job[]; graph: Graph | null }
export type Log = { lines: string[]; omitted: number }

export class ApiError extends Error {
  code: string
  resetAt?: string
  ref?: string
  repoPath?: string
  githubUrl?: string

  constructor(body: { code: string; message: string; resetAt?: string; ref?: string; repoPath?: string; githubUrl?: string }) {
    super(body.message)
    this.code = body.code
    this.resetAt = body.resetAt
    this.ref = body.ref
    this.repoPath = body.repoPath
    this.githubUrl = body.githubUrl
  }
}

type Params = Record<string, string | number | undefined>

export function apiUrl(path: string, params: Params = {}) {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') query.set(key, String(value))
  }
  const text = query.toString()
  return `/_api/${path}${text && `?${text}`}`
}

export async function get<T>(url: string, signal?: AbortSignal): Promise<T> {
  let response: Response
  try {
    response = await fetch(url, { signal })
  } catch (error) {
    if (signal?.aborted) throw error
    throw new ApiError({ code: 'server_unreachable', message: 'The Octoview server cannot be reached.' })
  }
  const body = await response.json().catch(() => null)
  if (response.ok && body !== null) return body as T
  throw new ApiError(body?.error ?? { code: 'internal', message: 'The Octoview server sent an unexpected response.' })
}

export const POLL_MS = 10_000

type Options<T> = Pick<UseQueryOptions<T, ApiError>, 'enabled' | 'refetchInterval' | 'placeholderData' | 'staleTime'>

export function useApi<T>(path: string, params: Params = {}, options: Options<T> = {}) {
  const url = apiUrl(path, params)
  return useQuery<T, ApiError>({ queryKey: [url], queryFn: ({ signal }) => get<T>(url, signal), ...options })
}

export const useMeta = () => useApi<Meta>('meta')

export function createQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        staleTime: 5_000,
        // The server is often on this machine, so work without a network.
        networkMode: 'always',
      },
    },
  })
}
