import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { highlightLines, parseLines } from '../src/components/code'
import { resolvePath, rewriteUrl } from '../src/components/markdown'
import { directory, fail, file, open } from './helpers'

const refs = { branches: ['main', 'feature/login'], tags: ['v1.0'] }

describe('directory page', () => {
  it('lists entries in order with the latest commit and breadcrumb', async () => {
    open('/acme/api/tree/main/src/app', { 'repos/api/tree?refpath=main/src/app': directory({ path: 'src/app' }) })
    const list = await screen.findByRole('list', { name: 'Files' })
    expect(within(list).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['docs', 'lib @ abcdef1', 'main.go'])
    expect(within(list).getByRole('link', { name: 'docs' })).toHaveAttribute('href', '/acme/api/tree/main/src/app/docs')
    expect(within(list).getByRole('link', { name: 'main.go' })).toHaveAttribute('href', '/acme/api/blob/main/src/app/main.go')
    expect(within(list).queryByRole('link', { name: /lib/ })).toBeNull()
    expect(screen.getByLabelText('Submodule')).toBeInTheDocument()
    expect(screen.getByText('Latest change')).toBeInTheDocument()
    const crumbs = within(screen.getByRole('navigation', { name: 'Path' }))
    expect(crumbs.getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual(['/acme/api/tree/main', '/acme/api/tree/main/src'])
  })

  it('switches branch on the same path', async () => {
    const { at } = open('/acme/api/tree/main/src', {
      'repos/api/tree?refpath=main/src': directory({ path: 'src' }),
      'repos/api/tree?refpath=feature/login/src': directory({ ref: 'feature/login', path: 'src' }),
      'repos/api/refs': refs,
    })
    await userEvent.click(await screen.findByRole('button', { name: 'main' }))
    await userEvent.click(await screen.findByRole('option', { name: 'feature/login' }))
    await waitFor(() => expect(at()).toBe('/acme/api/tree/feature/login/src'))
    expect(await screen.findByRole('button', { name: 'feature/login' })).toBeInTheDocument()
  })

  it('links to the root when the path is missing on the ref', async () => {
    open('/acme/api/tree/feature/login/gone', { 'repos/api/tree?refpath=feature/login/gone': fail(404, 'not_found', { ref: 'feature/login' }) })
    expect(await screen.findByRole('link', { name: 'Go to the files at feature/login' })).toHaveAttribute('href', '/acme/api/tree/feature/login')
  })

  it('says when the repository is empty', async () => {
    open('/acme/api', { 'repos/api/tree': fail(409, 'empty_repository') })
    expect(await screen.findByText('This repository is empty')).toBeInTheDocument()
  })

  it('moves to the file view when the path is a file', async () => {
    const { at } = open('/acme/api/tree/main/main.go', {
      'repos/api/tree?refpath=main/main.go': fail(409, 'is_file'),
      'repos/api/blob?refpath=main/main.go': file(),
    })
    await waitFor(() => expect(at()).toBe('/acme/api/blob/main/main.go'))
  })

  it('shows the README below the list', async () => {
    open('/acme/api', {
      'repos/api/tree': directory({ entries: [{ name: 'ReadMe.md', type: 'file', sha: '1', size: 5 }] }),
      [`repos/api/blob?refpath=${'c'.repeat(40)}/ReadMe.md`]: file({ path: 'ReadMe.md', text: '# Welcome\n\n[Guide](docs/guide.md)' }),
    })
    expect(await screen.findByRole('heading', { name: 'Welcome' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Guide' })).toHaveAttribute('href', '/acme/api/blob/main/docs/guide.md')
  })
})

describe('file page', () => {
  const path = 'repos/api/blob?refpath=main/main.go'
  const selected = (container: HTMLElement) => [...container.querySelectorAll('[data-selected] .line-number')].map((n) => n.textContent)

  it('highlights code and the lines in the address', async () => {
    const { container } = open('/acme/api/blob/main/main.go#L1-L2', { [path]: file() })
    await screen.findByText('2.0 KB')
    expect(container.querySelectorAll('.line')).toHaveLength(3)
    expect(container.querySelector('.hljs-keyword')).toHaveTextContent('package')
    expect(selected(container)).toEqual(['1', '2'])
  })

  it('links to selected lines', async () => {
    const { container, at } = open('/acme/api/blob/main/main.go', { [path]: file() })
    await userEvent.click(await screen.findByRole('button', { name: 'Line 3' }))
    expect(at()).toBe('/acme/api/blob/main/main.go#L3')
    fireEvent.click(screen.getByRole('button', { name: 'Line 2' }), { shiftKey: true })
    await waitFor(() => expect(at()).toBe('/acme/api/blob/main/main.go#L2-L3'))
    expect(selected(container)).toEqual(['2', '3'])
  })

  it('copies the content', async () => {
    const user = userEvent.setup()
    open('/acme/api/blob/main/main.go', { [path]: file() })
    await user.click(await screen.findByRole('button', { name: 'Copy' }))
    expect(await screen.findByText('Copied')).toBeInTheDocument()
    expect(await navigator.clipboard.readText()).toBe(file().text)
  })

  it.each([
    ['too_large', 'This file is too large to show.'],
    ['binary', 'This is a binary file.'],
  ] as const)('links to GitHub for %s files', async (kind, text) => {
    open('/acme/api/blob/main/main.go', { [path]: file({ kind, text: '', size: 5 * 1024 * 1024 }) })
    expect(await screen.findByText(text)).toBeInTheDocument()
    expect(screen.getByText('5.0 MB')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open the file on GitHub' })).toHaveAttribute('href', 'https://github.com/acme/api/blob/main/main.go')
  })

  it('shows images', async () => {
    open('/acme/api/blob/main/logo.png', { 'repos/api/blob?refpath=main/logo.png': file({ path: 'logo.png', kind: 'image', text: '' }) })
    const image = await screen.findByRole('img', { name: 'logo.png' })
    expect(image).toHaveAttribute('src', `/_api/repos/api/raw?refpath=${'c'.repeat(40)}%2Flogo.png`)
  })

  it('switches Markdown between preview and source', async () => {
    const { container, at } = open('/acme/api/blob/main/a.md', { 'repos/api/blob?refpath=main/a.md': file({ path: 'a.md', text: '# Title' }) })
    expect(await screen.findByRole('heading', { name: 'Title' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Source' }))
    expect(at()).toBe('/acme/api/blob/main/a.md?plain=1')
    expect(container.querySelector('.line')).toHaveTextContent('# Title')
  })
})

describe('Markdown safety', () => {
  const text = [
    '<script>window.pwned = 1</script>',
    '<img src="x.png" onerror="window.pwned = 1">',
    '<a href="javascript:window.pwned=1">one</a> [two](javascript:window.pwned=1)',
    '<iframe src="https://example.com"></iframe>',
    '![pic](../img/a.png) [abs](https://example.com) [mail](mailto:a@example.com)',
    '| a |\n| --- |\n| b |',
  ].join('\n\n')

  it('removes scripts, handlers, and script links', async () => {
    const { container } = open('/acme/api/blob/main/docs/a.md', { 'repos/api/blob?refpath=main/docs/a.md': file({ path: 'docs/a.md', text }) })
    const body = (await screen.findByText('one')).closest('.markdown')!
    expect(body.innerHTML).not.toMatch(/script|onerror|iframe|pwned/i)
    expect(container.querySelector('script, iframe')).toBeNull()
    expect(screen.getByAltText('pic')).toHaveAttribute('src', '/_api/repos/api/raw?refpath=main%2Fimg%2Fa.png')
    expect(screen.getByText('abs')).toHaveAttribute('href', 'https://example.com')
    expect(screen.getByRole('table')).toBeInTheDocument()
    expect((window as unknown as Record<string, unknown>).pwned).toBeUndefined()
  })
})

describe('helpers', () => {
  const at = { base: '/acme/api', repo: 'api', ref: 'feature/x', dir: 'docs' }
  it('rewrites relative links', () => {
    expect(resolvePath('a/b', '../c/./d')).toBe('a/c/d')
    expect(resolvePath('a', '../../../x')).toBe('x')
    expect(resolvePath('a/b', '/root.md')).toBe('root.md')
    expect(rewriteUrl('b%20c.md#part', 'href', at)).toBe('/acme/api/blob/feature/x/docs/b%20c.md#user-content-part')
    expect(rewriteUrl('../main.go#L5', 'href', at)).toBe('/acme/api/blob/feature/x/main.go#L5')
    expect(rewriteUrl('..', 'href', at)).toBe('/acme/api/tree/feature/x')
    expect(rewriteUrl('#top', 'href', at)).toBe('#user-content-top')
    expect(rewriteUrl('//example.com/x', 'href', at)).toBe('//example.com/x')
    expect(rewriteUrl('javascript:alert(1)', 'href', at)).toBe('')
  })
  it('parses line anchors', () => {
    expect(parseLines('#L5')).toEqual({ from: 5, to: 5 })
    expect(parseLines('#L9-L4')).toEqual({ from: 4, to: 9 })
    expect(parseLines('#readme')).toBeNull()
  })
  it('escapes code and keeps multi-line spans balanced', () => {
    expect(highlightLines('<b>&', 'x.unknown')).toEqual(['&lt;b&gt;&amp;'])
    for (const line of highlightLines('/* a\nb */\nvar x = `<i>\n</i>`\n', 'a.js')) {
      expect(line.match(/<span/g)?.length ?? 0).toBe(line.match(/<\/span>/g)?.length ?? 0)
      expect(line).not.toContain('<i>')
    }
  })
})
