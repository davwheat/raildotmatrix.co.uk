type Position = 'front' | 'middle' | 'rear'
type PartLabel = 'Front' | 'Middle' | 'Rear'

/**
 * The parts of a dividing train from the front to the rear: 0 for the train's own part, and i + 1 for the portion
 * at `positions[i]`, which are as `portionLabels` takes them. The train's own part is at the front unless a portion
 * is known to be there. Portions that nothing places are taken to be in order behind it, as the real boards assume,
 * but ahead of any that is known to be at the rear.
 */
export function portionOrder(positions: (Position | undefined)[]): number[] {
  const parts = positions.map((position, index) => ({ position, part: index + 1 }))
  const at = (end: Position) => parts.filter(({ position }) => position === end).map(({ part }) => part)
  const front = at('front')
  // The first to leave from the rear is the furthest back.
  const rear = at('rear').reverse()
  const middle = parts.filter(({ position }) => position !== 'front' && position !== 'rear').map(({ part }) => part)
  return front.length && !rear.length ? [...front, ...middle, 0] : [...front, 0, ...middle, ...rear]
}

/**
 * Names the part of a dividing train that each calling pattern is for: the train's own, and then each portion,
 * given in the order that they divide off with the end of the train that each leaves from, or undefined when the
 * feed doesn't say. Only one part can be at each end of the train as it stands here, so a portion that leaves from
 * an end after another one has is in the middle.
 */
export function portionLabels(positions: (Position | undefined)[]): { own: PartLabel; portions: PartLabel[] } {
  const order = portionOrder(positions)
  const label = (part: number): PartLabel => {
    const place = order.indexOf(part)
    if (place === 0) return 'Front'
    return place === order.length - 1 && (part === 0 || positions[part - 1] !== 'middle') ? 'Rear' : 'Middle'
  }
  return { own: label(0), portions: positions.map((_, index) => label(index + 1)) }
}
