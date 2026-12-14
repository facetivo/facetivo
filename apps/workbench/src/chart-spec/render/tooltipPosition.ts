/** Prefer the free side of the pointer, then keep the whole tooltip inside the visible window. */
export function tooltipPosition(
  point: readonly number[],
  size: readonly number[],
  chart: Pick<DOMRect, 'left' | 'top'>,
  viewport: Pick<VisualViewport, 'width' | 'height' | 'offsetLeft' | 'offsetTop'> | null,
): [number, number] {
  const left = (viewport?.offsetLeft ?? 0) + 12 - chart.left
  const top = (viewport?.offsetTop ?? 0) + 12 - chart.top
  const right = left + (viewport?.width ?? window.innerWidth) - 24 - size[0]
  const bottom = top + (viewport?.height ?? window.innerHeight) - 24 - size[1]
  const [x, y] = point
  const dx = x + 14 <= right ? x + 14 : x - size[0] - 14
  const dy = y + 14 <= bottom ? y + 14 : y - size[1] - 14
  return [Math.max(left, Math.min(right, dx)), Math.max(top, Math.min(bottom, dy))]
}
