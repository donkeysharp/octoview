import { GitBranchIcon, TagIcon, TriangleDownIcon } from '@primer/octicons-react'
import { Button, SelectPanel } from '@primer/react'
import { useMemo, useState } from 'react'
import { useApi, type Refs } from '../api'

const MAX_SHOWN = 100

type Props = {
  repo: string
  /** Text on the button. */
  label: string
  selected?: string
  branchesOnly?: boolean
  onPick: (ref: string) => void
}

/** A searchable list of branches and tags. */
export function RefPicker({ repo, label, selected, branchesOnly, onPick }: Props) {
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState('')
  const refs = useApi<Refs>(`repos/${repo}/refs`, {}, { enabled: open, staleTime: 60_000 })

  const { items, more } = useMemo(() => {
    const wanted = filter.toLowerCase()
    const all = [
      ...(refs.data?.branches ?? []).map((text) => ({ id: `heads/${text}`, text, groupId: 'branches', leadingVisual: GitBranchIcon })),
      ...(branchesOnly ? [] : (refs.data?.tags ?? [])).map((text) => ({
        id: `tags/${text}`,
        text,
        groupId: 'tags',
        leadingVisual: TagIcon,
      })),
    ].filter((item) => item.text.toLowerCase().includes(wanted))
    return { items: all.slice(0, MAX_SHOWN), more: all.length - MAX_SHOWN }
  }, [refs.data, filter, branchesOnly])
  const groups = [
    { groupId: 'branches', header: { title: 'Branches', variant: 'subtle' as const } },
    { groupId: 'tags', header: { title: 'Tags', variant: 'subtle' as const } },
  ].filter((group) => items.some((item) => item.groupId === group.groupId))

  return (
    <SelectPanel
      title={branchesOnly ? 'Select a branch' : 'Select a branch or tag'}
      renderAnchor={(props) => (
        <Button {...props} leadingVisual={GitBranchIcon} trailingAction={TriangleDownIcon}>
          <span className="ref-name">{label}</span>
        </Button>
      )}
      open={open}
      onOpenChange={setOpen}
      loading={refs.isLoading}
      items={items}
      groupMetadata={groups}
      selected={items.find((item) => item.text === selected)}
      onSelectedChange={(item?: { text?: string }) => {
        if (item?.text) onPick(item.text)
        setOpen(false)
      }}
      onFilterChange={setFilter}
      placeholderText="Find a branch or tag"
      message={
        refs.error
          ? { variant: 'error', title: 'Could not load branches', body: refs.error.message }
          : !refs.isLoading && items.length === 0
            ? { variant: 'empty', title: 'Nothing found', body: 'Try another name.' }
            : undefined
      }
      notice={more > 0 ? { variant: 'info', text: `${more} more. Type to narrow the list.` } : undefined}
      overlayProps={{ width: 'medium' }}
    />
  )
}
