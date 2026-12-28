import { BaseStyles } from '@primer/react'
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import type { RouteObject } from 'react-router'
import { AppLayout, RepoLayout } from './components/layout'
import { NotFound } from './components/states'
import { DirectoryPage } from './pages/directory'
import { FilePage } from './pages/file'
import { HomePage } from './pages/home'
import { JobPage } from './pages/job'
import { PullPage } from './pages/pull'
import { PullsPage } from './pages/pulls'
import { RunPage } from './pages/run'
import { RunsPage } from './pages/runs'
import { Themed } from './theme'

// Paths match GitHub's, so a GitHub URL works with only the host replaced.
export const routes: RouteObject[] = [
  {
    element: <AppLayout />,
    children: [
      { path: '/', element: <HomePage /> },
      {
        path: '/:org/:repo',
        element: <RepoLayout />,
        children: [
          { index: true, element: <DirectoryPage /> },
          { path: 'tree/*', element: <DirectoryPage /> },
          { path: 'blob/*', element: <FilePage /> },
          { path: 'pulls', element: <PullsPage /> },
          { path: 'pull/:number/:tab?', element: <PullPage /> },
          { path: 'actions', element: <RunsPage /> },
          { path: 'actions/runs/:run', element: <RunPage /> },
          { path: 'actions/runs/:run/job/:job', element: <JobPage /> },
          { path: '*', element: <NotFound /> },
        ],
      },
      { path: '*', element: <NotFound /> },
    ],
  },
]

export function Providers({ client, children }: { client: QueryClient; children: ReactNode }) {
  return (
    <QueryClientProvider client={client}>
      <Themed>
        <BaseStyles>{children}</BaseStyles>
      </Themed>
    </QueryClientProvider>
  )
}
