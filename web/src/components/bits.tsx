import { useEffect, useState, type ReactNode } from 'react'
import type { Label as LabelData, User } from '../api'
import { timeAgo } from '../format'

export function Time({ date }: { date: string | null }) {
  if (!date) return null
  return (
    <time dateTime={date} title={new Date(date).toLocaleString()}>
      {timeAgo(date)}
    </time>
  )
}

export function Person({ user }: { user: User }) {
  return (
    <span className="person">
      {user.avatarUrl && <img src={user.avatarUrl} alt="" width={20} height={20} loading="lazy" />}
      <b>{user.login}</b>
    </span>
  )
}

export function LabelTag({ label }: { label: LabelData }) {
  const color = /^[0-9a-f]{6}$/i.test(label.color) ? `#${label.color}` : undefined
  return (
    <span className="label-tag">
      <i style={{ background: color }} />
      {label.name}
    </span>
  )
}

/** Sets the browser tab title while mounted. */
export function useTitle(...parts: (string | undefined)[]) {
  const title = [...parts.filter(Boolean), 'Octoview'].join(' - ')
  useEffect(() => {
    document.title = title
  }, [title])
}

/** The current time, updated every second while active. */
export function useNow(active: boolean) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!active) return
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [active])
  return now
}

export function Box({ header, children, className = '' }: { header?: ReactNode; children?: ReactNode; className?: string }) {
  return (
    <section className={`box ${className}`}>
      {header && <div className="box-header">{header}</div>}
      {children}
    </section>
  )
}
