import { ChevronDownIcon, ChevronRightIcon } from '@primer/octicons-react'
import { useEffect, useRef, useState } from 'react'
import type { PullFile } from '../api'

type Row = { kind: 'hunk' | 'add' | 'del' | 'same' | 'note'; old?: number; new?: number; text: string }

export function parsePatch(patch: string): Row[] {
  let before = 0
  let after = 0
  return patch.split('\n').map((line): Row => {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line)
    if (hunk) {
      before = Number(hunk[1])
      after = Number(hunk[2])
      return { kind: 'hunk', text: line }
    }
    const text = line.slice(1)
    if (line[0] === '+') return { kind: 'add', new: after++, text }
    if (line[0] === '-') return { kind: 'del', old: before++, text }
    if (line[0] === '\\') return { kind: 'note', text: line.slice(2) }
    return { kind: 'same', old: before++, new: after++, text }
  })
}

const signs = { add: '+', del: '-', same: ' ', hunk: '', note: '' }

export function Diff({ patch, tail }: { patch: string; tail?: number }) {
  const rows = parsePatch(patch)
  const shown = tail ? rows.slice(-tail) : rows
  return (
    <div className="lines-scroll" tabIndex={0} role="group" aria-label="Changes">
      <table className="diff">
        <tbody>
          {shown.map((row, index) => (
            <tr key={index} data-kind={row.kind}>
              <td className="line-number">{row.old}</td>
              <td className="line-number">{row.new}</td>
              <td className="diff-text">
                {signs[row.kind]}
                {row.text}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** Tells when an element first comes near the screen. */
function useNear(immediately: boolean) {
  const ref = useRef<HTMLDivElement>(null)
  const [near, setNear] = useState(immediately || typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    if (near || !ref.current) return
    const observer = new IntersectionObserver(([entry]) => entry.isIntersecting && setNear(true), { rootMargin: '1500px' })
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [near])
  return { ref, near }
}

const statusNames: Record<string, string> = { added: 'Added', removed: 'Removed', modified: 'Modified', renamed: 'Renamed', copied: 'Copied', changed: 'Changed' }

export function FileDiff({ file, githubUrl, eager }: { file: PullFile; githubUrl: string; eager: boolean }) {
  const [open, setOpen] = useState(true)
  const { ref, near } = useNear(eager)
  return (
    <section className="box file-diff" ref={ref} aria-label={file.path}>
      <div className="box-header sticky">
        <button type="button" className="icon-button" aria-expanded={open} aria-label={`Show changes in ${file.path}`} onClick={() => setOpen(!open)}>
          {open ? <ChevronDownIcon /> : <ChevronRightIcon />}
        </button>
        <span className="file-path">
          {file.oldPath && `${file.oldPath} -> `}
          {file.path}
        </span>
        <span className="muted">{statusNames[file.status] ?? file.status}</span>
        <Counts additions={file.additions} deletions={file.deletions} />
      </div>
      {open &&
        (file.patch ? (
          near ? (
            <Diff patch={file.patch} />
          ) : (
            <div style={{ height: file.patch.split('\n').length * 20 }} />
          )
        ) : (
          <p className="empty">
            {file.status === 'renamed' && file.additions + file.deletions === 0 ? (
              'Renamed without changes.'
            ) : (
              <>
                No diff available: the file is binary or its diff is too large.{' '}
                <a href={githubUrl} target="_blank" rel="noreferrer">
                  View on GitHub
                </a>
              </>
            )}
          </p>
        ))}
    </section>
  )
}

export function Counts({ additions, deletions }: { additions: number; deletions: number }) {
  return (
    <span className="counts" aria-label={`${additions} added, ${deletions} removed`}>
      <span data-kind="add">+{additions}</span> <span data-kind="del">-{deletions}</span>
    </span>
  )
}
