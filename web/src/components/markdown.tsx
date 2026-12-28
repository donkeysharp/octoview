import type { ComponentProps } from 'react'
import ReactMarkdown, { defaultUrlTransform } from 'react-markdown'
import { Link } from 'react-router'
import rehypeRaw from 'rehype-raw'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import rehypeSlug from 'rehype-slug'
import remarkGfm from 'remark-gfm'
import { apiUrl } from '../api'
import { encodePath } from '../format'

/** Where relative links start. */
export type MarkdownBase = { base: string; repo: string; ref: string; dir: string }

const PREFIX = 'user-content-'

const schema = {
  ...defaultSchema,
  // Alternative image sources are not rewritten, so use the plain image.
  tagNames: defaultSchema.tagNames?.filter((name) => name !== 'source'),
}

/** Resolves a relative link against dir; "/x" starts at the repository root. */
export function resolvePath(dir: string, path: string) {
  const out = path.startsWith('/') ? [] : dir.split('/').filter(Boolean)
  for (const part of path.split('/')) {
    if (part === '..') out.pop()
    else if (part && part !== '.') out.push(part)
  }
  return out.join('/')
}

function decode(text: string) {
  try {
    return decodeURIComponent(text)
  } catch {
    return text
  }
}

export function rewriteUrl(url: string, key: string, at: MarkdownBase) {
  const safe = defaultUrlTransform(url)
  if (!safe || /^[a-z][a-z0-9+.-]*:/i.test(safe) || safe.startsWith('//')) return safe
  if (safe.startsWith('#')) return `#${PREFIX}${safe.slice(1)}`
  const [, path, query, hash] = /^([^?#]*)(\?[^#]*)?(#.*)?$/.exec(safe)!
  const target = resolvePath(at.dir, decode(path))
  if (key === 'src') return apiUrl(`repos/${at.repo}/raw`, { refpath: `${at.ref}/${target}` })
  const anchor = hash ? (/^#L\d/.test(hash) ? hash : `#${PREFIX}${hash.slice(1)}`) : ''
  if (!target) return `${at.base}/tree/${encodePath(at.ref)}`
  return `${at.base}/blob/${encodePath(`${at.ref}/${target}`)}${query ?? ''}${anchor}`
}

function Anchor({ href = '', children, ...rest }: ComponentProps<'a'> & { node?: unknown }) {
  delete rest.node
  if (href.startsWith('/') && !href.startsWith('//')) return <Link to={href}>{children}</Link>
  return (
    <a {...rest} href={href || undefined} rel="noreferrer">
      {children}
    </a>
  )
}

export function Markdown({ text, at }: { text: string; at: MarkdownBase }) {
  return (
    <div className="markdown">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        // Sanitizing comes after raw HTML is parsed. The slugs added last are plain text.
        rehypePlugins={[rehypeRaw, [rehypeSanitize, schema], [rehypeSlug, { prefix: PREFIX }]]}
        urlTransform={(url, key) => rewriteUrl(url, key, at)}
        components={{ a: Anchor }}
      >
        {text}
      </ReactMarkdown>
    </div>
  )
}
