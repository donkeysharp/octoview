import { useWindowVirtualizer } from '@tanstack/react-virtual'
import hljs from 'highlight.js/lib/common'
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react'

const ROW = 20
/** Longer content only renders the rows on screen. */
export const VIRTUAL_FROM = 2000

export type LineRange = { from: number; to: number }

export function parseLines(hash: string): LineRange | null {
  const match = /^#L(\d+)(?:-L?(\d+))?$/.exec(hash)
  if (!match) return null
  const a = Number(match[1])
  const b = Number(match[2] ?? match[1])
  return { from: Math.min(a, b), to: Math.max(a, b) }
}

type LinesProps = {
  count: number
  renderLine: (index: number) => ReactNode
  /** Number shown on the first line. */
  first?: number
  selected?: LineRange | null
  onSelect?: (line: number, extend: boolean) => void
}

/** Text with line numbers. */
export function Lines({ count, renderLine, first = 1, selected, onSelect }: LinesProps) {
  const ref = useRef<HTMLDivElement>(null)
  const [top, setTop] = useState(0)
  const virtual = count > VIRTUAL_FROM
  useLayoutEffect(() => {
    if (ref.current) setTop(ref.current.getBoundingClientRect().top + window.scrollY)
  }, [count])
  const virtualizer = useWindowVirtualizer({
    count: virtual ? count : 0,
    estimateSize: () => ROW,
    overscan: 40,
    scrollMargin: top,
  })

  const start = selected?.from
  useEffect(() => {
    if (!start || !ref.current) return
    const y = ref.current.getBoundingClientRect().top + window.scrollY + (start - first) * ROW
    // Leave a selection made by clicking where it is.
    if (y < window.scrollY || y > window.scrollY + window.innerHeight) window.scrollTo({ top: y - window.innerHeight / 3 })
  }, [start, first])

  const row = (index: number, offset?: number) => {
    const line = first + index
    const isSelected = selected && line >= selected.from && line <= selected.to
    return (
      <div
        key={index}
        className="line"
        data-selected={isSelected || undefined}
        style={offset === undefined ? undefined : { position: 'absolute', top: 0, transform: `translateY(${offset}px)` }}
      >
        {onSelect ? (
          <button
            type="button"
            className="line-number"
            aria-label={`Line ${line}`}
            aria-pressed={Boolean(isSelected)}
            onClick={(event: MouseEvent) => onSelect(line, event.shiftKey)}
          >
            {line}
          </button>
        ) : (
          <span className="line-number">{line}</span>
        )}
        <code>{renderLine(index)}</code>
      </div>
    )
  }
  return (
    <div className="lines-scroll" tabIndex={0} role="group" aria-label="File content">
      <div
        ref={ref}
        className="lines"
        style={{ ...(virtual && { height: count * ROW, position: 'relative' }), ['--digits' as string]: String(first + count).length }}
      >
        {virtual
          ? virtualizer.getVirtualItems().map((item) => row(item.index, item.start - top))
          : Array.from({ length: count }, (_, index) => row(index))}
      </div>
    </div>
  )
}

const byName: Record<string, string> = { dockerfile: 'bash', makefile: 'makefile', 'go.mod': 'go' }
const byExtension: Record<string, string> = { tf: 'ini', hcl: 'ini', mod: 'go', svg: 'xml', vue: 'xml', jsonc: 'json', env: 'bash' }

function languageOf(path: string) {
  const name = path.slice(path.lastIndexOf('/') + 1).toLowerCase()
  const extension = name.slice(name.lastIndexOf('.') + 1)
  const language = byName[name] ?? byExtension[extension] ?? extension
  return hljs.getLanguage(language) ? language : undefined
}

const escape = (text: string) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

/** Highlights text and splits it into lines, closing spans that cross them. */
export function highlightLines(text: string, path: string): string[] {
  const language = languageOf(path)
  const html = language ? hljs.highlight(text, { language, ignoreIllegals: true }).value : escape(text)
  const open: string[] = []
  const lines = html.split('\n').map((line) => {
    const prefix = open.join('')
    for (const [tag] of line.matchAll(/<span[^>]*>|<\/span>/g)) {
      if (tag === '</span>') open.pop()
      else open.push(tag)
    }
    return prefix + line + '</span>'.repeat(open.length)
  })
  if (lines.length > 1 && lines.at(-1) === '') lines.pop() // final newline
  return lines
}

type CodeProps = { text: string; path: string } & Pick<LinesProps, 'selected' | 'onSelect'>

export function Code({ text, path, selected, onSelect }: CodeProps) {
  const lines = useMemo(() => highlightLines(text.replace(/\r\n/g, '\n'), path), [text, path])
  return (
    <Lines
      count={lines.length}
      selected={selected}
      onSelect={onSelect}
      // highlight.js escapes the text, so this markup is only its own spans.
      renderLine={(index) => <span dangerouslySetInnerHTML={{ __html: lines[index] || '\n' }} />}
    />
  )
}
