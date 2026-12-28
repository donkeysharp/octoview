import { CopyIcon } from '@primer/octicons-react'
import { Button, SegmentedControl } from '@primer/react'
import { useState } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { apiUrl, useApi, type RepoFile } from '../api'
import { Box, useTitle } from '../components/bits'
import { Code, parseLines } from '../components/code'
import { useRepo } from '../components/layout'
import { Markdown } from '../components/markdown'
import { Loaded } from '../components/states'
import { formatSize, joinPath } from '../format'
import { PathBar, PathError } from './directory'

function CopyButton({ text }: { text: string }) {
  const [state, setState] = useState('Copy')
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setState('Copied')
    } catch {
      setState('Copy failed') // for example without https on another machine
    }
    setTimeout(() => setState('Copy'), 2000)
  }
  return (
    <Button size="small" leadingVisual={CopyIcon} onClick={copy}>
      <span aria-live="polite">{state}</span>
    </Button>
  )
}

function FileView({ file }: { file: RepoFile }) {
  const { base, repo } = useRepo()
  const { pathname, search, hash } = useLocation()
  const navigate = useNavigate()
  const selected = parseLines(hash)
  const isMarkdown = file.kind === 'text' && /\.(md|markdown)$/i.test(file.path)
  const hasPreview = isMarkdown || (file.kind === 'image' && file.text !== '')
  // GitHub also uses ?plain=1 for the source view.
  const source = file.kind === 'text' && !isMarkdown ? true : hasPreview && (selected !== null || new URLSearchParams(search).get('plain') === '1')

  const select = (line: number, extend: boolean) => {
    const from = extend && selected ? selected.from : line
    const [a, b] = from < line ? [from, line] : [line, from]
    void navigate({ pathname, search, hash: a === b ? `#L${a}` : `#L${a}-L${b}` }, { replace: true, preventScrollReset: true })
  }
  const show = (plain: boolean) => navigate({ pathname, search: plain ? '?plain=1' : '' }, { replace: true, preventScrollReset: true })

  return (
    <Box
      header={
        <>
          {hasPreview && (
            <SegmentedControl aria-label="View" size="small" onChange={(index) => void show(index === 1)}>
              <SegmentedControl.Button selected={!source}>Preview</SegmentedControl.Button>
              <SegmentedControl.Button selected={source}>Source</SegmentedControl.Button>
            </SegmentedControl>
          )}
          <span className="muted small grow">{formatSize(file.size)}</span>
          {file.text !== '' && <CopyButton text={file.text} />}
        </>
      }
    >
      {source ? (
        file.text === '' ? (
          <p className="empty">This file is empty.</p>
        ) : (
          <Code text={file.text} path={file.path} selected={selected} onSelect={select} />
        )
      ) : file.kind === 'image' ? (
        <div className="image-view">
          <img src={apiUrl(`repos/${repo.name}/raw`, { refpath: joinPath(file.commitSha, file.path) })} alt={file.path} />
        </div>
      ) : isMarkdown ? (
        <Markdown text={file.text} at={{ base, repo: repo.name, ref: file.ref, dir: file.path.split('/').slice(0, -1).join('/') }} />
      ) : (
        <p className="empty">
          {file.kind === 'binary' ? 'This is a binary file.' : 'This file is too large to show.'}{' '}
          <a href={`https://github.com${pathname}`} target="_blank" rel="noreferrer">
            Open the file on GitHub
          </a>
        </p>
      )}
    </Box>
  )
}

export function FilePage() {
  const { '*': refPath = '' } = useParams()
  const { org, repo } = useRepo()
  const query = useApi<RepoFile>(`repos/${repo.name}/blob`, { refpath: refPath })
  useTitle(query.data?.path, `${org}/${repo.name}`)
  return (
    <div className="page">
      {query.error && !query.data ? (
        <PathError error={query.error} refPath={refPath} onRetry={() => void query.refetch()} />
      ) : (
        <Loaded query={query}>
          {(file) => (
            <>
              <PathBar kind="blob" gitRef={file.ref} path={file.path} label={file.refType === 'commit' ? file.ref.slice(0, 7) : file.ref} />
              <FileView file={file} />
            </>
          )}
        </Loaded>
      )}
    </div>
  )
}
