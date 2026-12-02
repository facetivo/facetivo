import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import ImageLightbox from './ImageLightbox'

it('image preview closes from the background or Escape, not from the image, and cleans up its listener', () => {
  const onClose = vi.fn()
  const view = render(<ImageLightbox id="picture" src="/picture.png" onClose={onClose} />)
  const dialog = screen.getByRole('dialog')
  fireEvent.click(screen.getByAltText(''))
  expect(onClose).not.toHaveBeenCalled()
  fireEvent.click(dialog)
  expect(onClose).toHaveBeenCalledOnce()
  onClose.mockClear()
  fireEvent.keyDown(dialog, { key: 'Escape' })
  expect(onClose).toHaveBeenCalledOnce()
  onClose.mockClear()
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(onClose).toHaveBeenCalledOnce()
  onClose.mockClear()
  view.unmount()
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(onClose).not.toHaveBeenCalled()
})
