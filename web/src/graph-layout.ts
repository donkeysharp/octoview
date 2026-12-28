import type { GraphNode } from './api'

export const CARD_WIDTH = 220
export const COLUMN_GAP = 48
const CARD_GAP = 16
const LANE_HEIGHT = 12
/** Where lines meet a card, measured from its top. */
export const ANCHOR = 26

export type Card = { id: string; nodes: GraphNode[]; column: number; x: number; y: number; height: number }
export type Edge = { from: string; to: string; path: string }
export type Layout = { cards: Card[]; edges: Edge[]; width: number; height: number }

/** Jobs with the same neighbors share a card, as on GitHub. Groups of jobs have their own. */
function group(nodes: GraphNode[]) {
  const cards = new Map<string, GraphNode[]>()
  for (const node of nodes) {
    const dependents = nodes.filter((n) => n.needs.includes(node.id)).map((n) => n.id)
    const key = node.kind === 'job' ? JSON.stringify([node.needs.toSorted(), dependents]) : node.id
    cards.set(key, [...(cards.get(key) ?? []), node])
  }
  return [...cards.values()]
}

/**
 * Places cards in columns, each one after everything it needs. A line that
 * passes a column gets a lane there, so it does not run behind a card.
 * The nodes must not have cycles; the server checks this.
 */
export function layOut(nodes: GraphNode[], heightOf: (nodes: GraphNode[]) => number): Layout {
  const cards: Card[] = group(nodes).map((members) => ({
    id: members[0].id, nodes: members, column: 0, x: 0, y: 0, height: heightOf(members),
  }))
  const cardOf = new Map(cards.flatMap((card) => card.nodes.map((node) => [node.id, card])))
  const parents = new Map(cards.map((card) => [card, [...new Set(card.nodes[0].needs.map((id) => cardOf.get(id)!))]]))

  const ancestors = new Map<Card, Set<Card>>()
  const visit = (card: Card): Set<Card> => {
    const known = ancestors.get(card)
    if (known) return known
    const all = new Set<Card>()
    for (const parent of parents.get(card)!) {
      all.add(parent)
      for (const above of visit(parent)) all.add(above)
      card.column = Math.max(card.column, parent.column + 1)
    }
    ancestors.set(card, all)
    return all
  }
  cards.forEach(visit)

  type Slot = { card?: Card; height: number; y: number; from: Slot[] }
  const columns: Slot[][] = Array.from({ length: Math.max(0, ...cards.map((c) => c.column + 1)) }, () => [])
  const slots = new Map<Card, Slot>()
  const routes: { from: Card; to: Card; lanes: Slot[] }[] = []
  for (const card of cards.toSorted((a, b) => a.column - b.column)) {
    const slot: Slot = { card, height: card.height, y: 0, from: [] }
    const direct = parents.get(card)!
    for (const parent of direct) {
      // Skip a line that is already implied by a longer way.
      if (direct.some((other) => ancestors.get(other)!.has(parent))) continue
      const lanes: Slot[] = []
      let last = slots.get(parent)!
      for (let column = parent.column + 1; column < card.column; column++) {
        const lane: Slot = { height: LANE_HEIGHT, y: 0, from: [last] }
        columns[column].push(lane)
        lanes.push(lane)
        last = lane
      }
      slot.from.push(last)
      routes.push({ from: parent, to: card, lanes })
    }
    slots.set(card, slot)
    columns[card.column].push(slot)
  }

  const anchor = (slot: Slot) => slot.y + (slot.card ? ANCHOR : LANE_HEIGHT / 2)
  let height = 0
  for (const column of columns) {
    // Close to what they come from, to keep lines short and avoid crossings.
    const wish = (slot: Slot) => slot.from.reduce((sum, s) => sum + anchor(s), 0) / (slot.from.length || 1)
    let y = 0
    for (const slot of column.toSorted((a, b) => wish(a) - wish(b))) {
      slot.y = y
      y += slot.height + CARD_GAP
    }
    height = Math.max(height, y - CARD_GAP)
  }
  const step = CARD_WIDTH + COLUMN_GAP
  for (const [card, slot] of slots) {
    card.x = card.column * step
    card.y = slot.y
  }

  const edges = routes.map(({ from, to, lanes }) => {
    let x = from.x + CARD_WIDTH
    let y = from.y + ANCHOR
    let path = `M ${x} ${y}`
    for (const slot of [...lanes, slots.get(to)!]) {
      const next = anchor(slot)
      const middle = x + COLUMN_GAP / 2
      path += ` C ${middle} ${y} ${middle} ${next} ${x + COLUMN_GAP} ${next}`
      if (!slot.card) path += ` h ${CARD_WIDTH}`
      x += step
      y = next
    }
    return { from: from.id, to: to.id, path }
  })
  return { cards, edges, width: Math.max(0, columns.length * step - COLUMN_GAP), height }
}
