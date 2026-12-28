import { FileDirectoryFillIcon, FileIcon, FileSubmoduleIcon, FileSymlinkFileIcon } from '@primer/octicons-react'
import { Link, Navigate, useNavigate, useParams } from 'react-router'
import { useApi, type Directory, type Entry, type RepoFile } from '../api'
import { Box, Time, useTitle } from '../components/bits'
import { useRepo } from '../components/layout'
import { Markdown } from '../components/markdown'
import { RefPicker } from '../components/ref-picker'
import { ErrorMessage, Loaded, Message } from '../components/states'
import { encodePath, firstLine, joinPath } from '../format'
import type { ApiError } from '../api'

export function Breadcrumb({ gitRef, path }: { gitRef: string; path: string }) {
  const { base, repo } = useRepo()
  const parts = path.split('/').filter(Boolean)
  return (
    <nav aria-label="Path" className="breadcrumb">
      <Link to={`${base}/tree/${encodePath(gitRef)}`}>{repo.name}</Link>
      {parts.map((part, index) => (
        <span key={index}>
          <span className="muted">/</span>
          {index === parts.length - 1 ? (
            <b aria-current="page">{part}</b>
          ) : (
            <Link to={`${base}/tree/${encodePath(joinPath(gitRef, ...parts.slice(0, index + 1)))}`}>{part}</Link>
          )}
        </span>
      ))}
    </nav>
  )
}

/** The branch or tag selector and the path, above files and directories. */
export function PathBar({ kind, gitRef, path, label }: { kind: 'tree' | 'blob'; gitRef: string; path: string; label?: string }) {
  const { base, repo } = useRepo()
  const navigate = useNavigate()
  return (
    <div className="path-bar">
      <RefPicker
        repo={repo.name}
        label={label ?? gitRef}
        selected={gitRef}
        onPick={(ref) => navigate(`${base}/${kind}/${encodePath(joinPath(ref, path))}`)}
      />
      <Breadcrumb gitRef={gitRef} path={path} />
    </div>
  )
}

/** Explains why a path could not be opened. */
export function PathError({ error, refPath, onRetry }: { error: ApiError; refPath: string; onRetry: () => void }) {
  const { base, repo } = useRepo()
  if (error.code === 'is_file') return <Navigate replace to={`${base}/blob/${encodePath(refPath)}`} />
  if (error.code === 'is_directory') return <Navigate replace to={`${base}/tree/${encodePath(refPath)}`} />
  if (error.code === 'empty_repository') {
    return (
      <Message title="This repository is empty">
        <p>It has no commits yet.</p>
      </Message>
    )
  }
  if (error.code === 'not_found') {
    const ref = error.ref
    return (
      <>
        <PathBar kind="tree" gitRef={ref ?? repo.defaultBranch} path="" label={ref ?? 'Select a branch'} />
        <ErrorMessage error={error}>
          <p>
            <Link to={ref ? `${base}/tree/${encodePath(ref)}` : base}>Go to the files at {ref ?? 'the default branch'}</Link>
          </p>
        </ErrorMessage>
      </>
    )
  }
  return <ErrorMessage error={error} onRetry={onRetry} />
}

const icons = { dir: FileDirectoryFillIcon, file: FileIcon, symlink: FileSymlinkFileIcon, submodule: FileSubmoduleIcon }
const kinds = { dir: 'Directory', file: 'File', symlink: 'Symbolic link', submodule: 'Submodule' }

function EntryRow({ entry, refPath }: { entry: Entry; refPath: string }) {
  const { base } = useRepo()
  const Icon = icons[entry.type]
  const target = encodePath(joinPath(refPath, entry.name))
  return (
    <li>
      <Icon aria-label={kinds[entry.type]} className={entry.type === 'dir' ? 'icon-dir' : 'muted'} />
      {entry.type === 'submodule' ? (
        <span>
          {entry.name} <span className="muted">@ {entry.sha.slice(0, 7)}</span>
        </span>
      ) : (
        <Link to={`${base}/${entry.type === 'dir' ? 'tree' : 'blob'}/${target}`}>{entry.name}</Link>
      )}
    </li>
  )
}

function Readme({ directory, name }: { directory: Directory; name: string }) {
  const { base, repo } = useRepo()
  const file = useApi<RepoFile>(`repos/${repo.name}/blob`, { refpath: joinPath(directory.commitSha, directory.path, name) }, { staleTime: Infinity })
  return (
    <Box header={<b>{name}</b>}>
      <Loaded query={file}>
        {(data) =>
          data.kind === 'text' ? (
            <Markdown text={data.text} at={{ base, repo: repo.name, ref: directory.ref, dir: directory.path }} />
          ) : (
            <p className="empty">This file is too large to show.</p>
          )
        }
      </Loaded>
    </Box>
  )
}

export function DirectoryPage() {
  const { '*': refPath = '' } = useParams()
  const { org, repo } = useRepo()
  const query = useApi<Directory>(`repos/${repo.name}/tree`, { refpath: refPath })
  useTitle(query.data?.path, `${org}/${repo.name}`)
  if (query.error && !query.data) {
    return (
      <div className="page">
        <PathError error={query.error} refPath={refPath} onRetry={() => void query.refetch()} />
      </div>
    )
  }
  return (
    <div className="page">
      <Loaded query={query}>
        {(directory) => {
          const { ref, refType, path, commit, entries } = directory
          const readme = entries.find((entry) => entry.type === 'file' && entry.name.toLowerCase() === 'readme.md')
          return (
            <>
              <PathBar kind="tree" gitRef={ref} path={path} label={refType === 'commit' ? ref.slice(0, 7) : ref} />
              <Box
                header={
                  <>
                    <b>{commit.author.login}</b>
                    <span className="commit-message" title={commit.message}>
                      {firstLine(commit.message)}
                    </span>
                    <span className="muted small">
                      <code>{commit.sha.slice(0, 7)}</code> <Time date={commit.date} />
                    </span>
                  </>
                }
              >
                <ul className="entries" aria-label="Files">
                  {entries.map((entry) => (
                    <EntryRow key={entry.name} entry={entry} refPath={joinPath(ref, path)} />
                  ))}
                </ul>
              </Box>
              {readme && <Readme directory={directory} name={readme.name} />}
            </>
          )
        }}
      </Loaded>
    </div>
  )
}
