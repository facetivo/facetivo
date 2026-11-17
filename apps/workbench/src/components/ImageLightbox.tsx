import { useEffect } from 'react'
import { createPortal } from 'react-dom'
import { api } from '@console/lib/api'

/** One picture, whole, over a dimmed conversation. A click anywhere, or Escape, puts it away. */
export default function ImageLightbox({ id, src, onClose }: { id: string; src?: string; onClose: () => void }) {
  useEffect(() => {
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') onClose() }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [onClose])

  return createPortal(
    <div className="wb-lightbox" role="dialog" aria-modal="true" onClick={onClose}>
      <img src={src ?? api.storedObjectUrl(id)} alt="" onClick={(event) => event.stopPropagation()} />
    </div>,
    document.body,
  )
}
