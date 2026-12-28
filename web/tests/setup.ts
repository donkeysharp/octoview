import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'

class NoopObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
// Not in jsdom.
vi.stubGlobal('ResizeObserver', NoopObserver)
window.scrollTo = vi.fn() as typeof window.scrollTo
Element.prototype.scrollIntoView = vi.fn()
window.matchMedia ??= ((query: string) => ({
  matches: false,
  media: query,
  addEventListener() {},
  removeEventListener() {},
  addListener() {},
  removeListener() {},
})) as unknown as typeof window.matchMedia

afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.useRealTimers()
})
