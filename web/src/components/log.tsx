import type { ReactNode } from 'react'
import type { Log } from '../api'
import { Lines } from './code'

const names = ['black', 'red', 'green', 'yellow', 'blue', 'magenta', 'cyan', 'white']

// eslint-disable-next-line no-control-regex
const escapes = /\u001b\[([0-9;]*)m|\u001b(?:\[[0-9;?]*[A-Za-ln-z]|\][^\u0007]*\u0007|[()][A-Z0-9])/g

/** Turns terminal color codes into spans and drops other codes. */
export function renderAnsi(text: string): ReactNode[] {
  const out: ReactNode[] = []
  let color = ''
  let bold = false
  let last = 0
  const add = (part: string) => {
    if (!part) return
    const className = [color && `ansi-${color}`, bold && 'ansi-bold'].filter(Boolean).join(' ')
    out.push(
      className ? (
        <span key={out.length} className={className}>
          {part}
        </span>
      ) : (
        part
      ),
    )
  }
  for (const match of text.matchAll(escapes)) {
    add(text.slice(last, match.index))
    last = match.index + match[0].length
    if (match[1] === undefined) continue
    const codes = match[1].split(';').map(Number)
    for (let i = 0; i < codes.length; i++) {
      const code = codes[i]
      if (code === 0) {
        color = ''
        bold = false
      } else if (code === 1) bold = true
      else if (code === 22) bold = false
      else if (code === 39) color = ''
      else if (code >= 30 && code <= 37) color = names[code - 30]
      else if (code >= 90 && code <= 97) color = names[code - 90]
      else if (code === 38 || code === 48) i += codes[i + 1] === 5 ? 2 : 4 // extended colors are not shown
    }
  }
  add(text.slice(last))
  return out
}

const stamp = /^\d{4}-\d\d-\d\dT[\d:.]+Z ?/
const command = /^##\[(\w+)\]/
const tones: Record<string, string> = { error: 'red', warning: 'yellow', group: 'bold', command: 'blue', section: 'green' }

function LogLine({ text }: { text: string }) {
  const line = text.replace(stamp, '')
  const kind = command.exec(line)?.[1]
  if (!kind) return <>{line ? renderAnsi(line) : '\n'}</>
  if (kind === 'endgroup') return <>{'\n'}</>
  return <span className={tones[kind] && `ansi-${tones[kind]}`}>{renderAnsi(line.replace(command, ''))}</span>
}

export function LogView({ log }: { log: Log }) {
  return (
    <>
      {log.omitted > 0 && (
        <p className="notice">
          Only the last {log.lines.length.toLocaleString('en')} lines are shown. {log.omitted.toLocaleString('en')} earlier lines are omitted.
        </p>
      )}
      {log.lines.length === 0 ? (
        <p className="empty">This log is empty.</p>
      ) : (
        <Lines count={log.lines.length} first={log.omitted + 1} renderLine={(index) => <LogLine text={log.lines[index]} />} />
      )}
    </>
  )
}
