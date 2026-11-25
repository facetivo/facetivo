// A screenshot is a 3000-pixel-wide, 4 MB file; a conversation needs neither the width nor the bytes.
// Pictures are re-encoded before they are uploaded — longest side capped, WebP, one lossy step — which
// on a screenshot of text is a tenth of the size and still legible at the size the thread draws it.
//
// The original is kept whenever shrinking would not help (already small, animation, vector), so a
// picture somebody carefully prepared is never made worse for no gain.
const MAX_SIDE = 1600
const QUALITY = 0.82

// Formats whose bytes are not a picture this can redraw: animation would lose its frames, and a
// vector would lose the property that made it one.
const UNTOUCHED = new Set(['image/gif', 'image/svg+xml'])

export async function shrinkPicture(file: File): Promise<File> {
  if (!file.type.startsWith('image/') || UNTOUCHED.has(file.type)) return file
  // `createImageBitmap` is what decodes the formats the browser can decode, and it says so by
  // throwing rather than by returning an empty picture.
  let bitmap: ImageBitmap
  try {
    bitmap = await createImageBitmap(file)
  } catch {
    return file
  }
  const scale = Math.min(1, MAX_SIDE / Math.max(bitmap.width, bitmap.height))
  const width = Math.max(1, Math.round(bitmap.width * scale))
  const height = Math.max(1, Math.round(bitmap.height * scale))
  const canvas = document.createElement('canvas')
  canvas.width = width
  canvas.height = height
  const context = canvas.getContext('2d')
  if (!context) {
    bitmap.close()
    return file
  }
  context.imageSmoothingQuality = 'high'
  context.drawImage(bitmap, 0, 0, width, height)
  bitmap.close()
  const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/webp', QUALITY))
  // A phone screenshot of a solid colour can come back larger as WebP; the file that arrived is then
  // the better one.
  if (!blob || blob.size >= file.size) return file
  const name = file.name.replace(/\.[^.]+$/, '') || 'picture'
  return new File([blob], `${name}.webp`, { type: 'image/webp', lastModified: Date.now() })
}
