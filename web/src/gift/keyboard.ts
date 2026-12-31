import type { KeyboardCoordinateGetter } from '@dnd-kit/core'

// Стрелки переносят бутылку сразу в соседнюю ячейку, а не на несколько пикселей.
export const toNextSlot: KeyboardCoordinateGetter = (event, { currentCoordinates, context }) => {
  const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.code]
  if (!step) return
  event.preventDefault()
  const slots = context.droppableContainers.getEnabled()
    .map((c) => ({ id: Number(c.id), rect: context.droppableRects.get(c.id) }))
    .sort((a, b) => a.id - b.id)
  const current = slots.findIndex((s) => s.rect && near(s.rect.left, currentCoordinates.x) && near(s.rect.top, currentCoordinates.y))
  const next = slots[current < 0 ? 0 : (current + step + slots.length) % slots.length]
  return next?.rect ? { x: next.rect.left, y: next.rect.top } : undefined
}

const near = (a: number, b: number) => Math.abs(a - b) < 2
