import { ThemeProvider } from '@primer/react'
import { createContext, useContext, useLayoutEffect, useState, type ReactNode } from 'react'

export type Theme = 'system' | 'light' | 'dark'
const KEY = 'octoview.theme'

export function readTheme(): Theme {
  try {
    const saved = localStorage.getItem(KEY)
    if (saved === 'light' || saved === 'dark') return saved
  } catch {
    // Storage can be blocked.
  }
  return 'system'
}

const Context = createContext<{ theme: Theme; setTheme: (theme: Theme) => void }>({ theme: 'system', setTheme: () => {} })
export const useTheme = () => useContext(Context)

export function Themed({ children }: { children: ReactNode }) {
  const [theme, setState] = useState(readTheme)
  const mode = theme === 'system' ? 'auto' : theme
  useLayoutEffect(() => {
    // Set on the root element so the page background follows too.
    const { dataset } = document.documentElement
    dataset.colorMode = mode
    dataset.lightTheme = 'light'
    dataset.darkTheme = 'dark'
  }, [mode])
  const setTheme = (next: Theme) => {
    setState(next)
    try {
      localStorage.setItem(KEY, next)
    } catch {
      // The choice then lasts until the page is reloaded.
    }
  }
  return (
    <Context.Provider value={{ theme, setTheme }}>
      <ThemeProvider colorMode={mode}>{children}</ThemeProvider>
    </Context.Provider>
  )
}
