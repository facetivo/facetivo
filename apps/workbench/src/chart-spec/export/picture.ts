import { CARD_HIDDEN, captureElement } from './capture'

/** Start the clipboard write during the click. Safari needs the user gesture even if
 *  the browser is still rendering the PNG when ClipboardItem is constructed. */
export async function copyChartPicture(figure: HTMLElement) {
  const card = figure.closest<HTMLElement>('.wb-dashboard-card') ?? figure
  const image = renderPicture(card)
  try {
    if (navigator.clipboard?.write && typeof ClipboardItem !== 'undefined') {
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': image })])
      return
    }
  } catch {
    // The user can still choose to save the same image if clipboard access was denied.
  }
  return await image
}

async function renderPicture(card: HTMLElement) {
  const canvases = card.querySelectorAll('canvas')
  if (canvases.length) {
    canvases.forEach((canvas) => canvas.dispatchEvent(new CustomEvent('wb:capture', { bubbles: true })))
    await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
  }
  const picture = await captureElement(card, {
    hidden: CARD_HIDDEN, expand: !canvases.length, fitRect: Boolean(canvases.length),
    hideCanvases: true, paintCanvases: true, clipCanvases: true,
  })
  if (!picture) throw new Error('Could not draw the chart')
  return new Promise<Blob>((resolve, reject) => {
    picture.toBlob((blob) => blob ? resolve(blob) : reject(new Error('Could not encode the chart')), 'image/png')
  })
}
