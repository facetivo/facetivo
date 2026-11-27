import { createRef } from 'react'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import RichComposer, { type RichComposerHandle } from './RichComposer'

function setup(value = '') {
  const handle = createRef<RichComposerHandle>()
  const onChange = vi.fn()
  const onSend = vi.fn()
  const onKeyDown = vi.fn(() => false)
  const props = { handle, value, onChange, onSend, onKeyDown, onPasteFiles: vi.fn(), placeholder: 'Enter a message' }
  const view = render(<RichComposer {...props} />)
  return { ...view, props, handle, onChange, onSend, onKeyDown, box: screen.getByRole('textbox') }
}

it('restores drafts and image references on initialization without reporting external updates or clearing as input', () => {
  const view = setup('Draft\n[[img:picture]]')
  expect(view.box.textContent).toContain('Draft')
  expect(view.box.querySelector('[data-img="picture"]')).not.toBeNull()
  expect(view.onChange).not.toHaveBeenCalled()
  view.rerender(<RichComposer {...view.props} value="External content" />)
  expect(view.box.textContent).toBe('External content')
  view.rerender(<RichComposer {...view.props} value="" />)
  expect(view.box.textContent).toBe('')
  expect(view.onChange).not.toHaveBeenCalled()
})

it('input echoes do not rewrite the DOM and image insertion reports the same text format', () => {
  const view = setup()
  view.box.textContent = 'Typing'
  const textNode = view.box.firstChild
  fireEvent.input(view.box)
  view.rerender(<RichComposer {...view.props} value="Typing" />)
  expect(view.box.firstChild).toBe(textNode)
  act(() => { view.handle.current!.focus(); view.handle.current!.caretAtEnd(); view.handle.current!.insertPicture('picture', '') })
  expect(view.onChange).toHaveBeenLastCalledWith('Typing[[img:picture]]')
})

it('Chinese IME confirmation with Enter neither sends nor operates the command menu', () => {
  const view = setup()
  fireEvent.compositionStart(view.box)
  view.box.textContent = '中文'
  fireEvent.input(view.box)
  fireEvent.keyDown(view.box, { key: 'Enter', keyCode: 229 })
  expect(view.onChange).not.toHaveBeenCalled()
  expect(view.onKeyDown).not.toHaveBeenCalled()
  expect(view.onSend).not.toHaveBeenCalled()
  fireEvent.compositionEnd(view.box)
  expect(view.onChange).toHaveBeenLastCalledWith('中文')
  fireEvent.keyDown(view.box, { key: 'Enter' })
  expect(view.onSend).not.toHaveBeenCalled()
  vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 100)
  fireEvent.keyDown(view.box, { key: 'Enter' })
  expect(view.onSend).toHaveBeenCalledOnce()
})

it('external resets during IME composition wait until completion without disrupting the active input DOM', () => {
  const view = setup('Old draft')
  fireEvent.compositionStart(view.box)
  view.box.textContent = '组合中'
  view.rerender(<RichComposer {...view.props} value="New draft" />)
  expect(view.box.textContent).toBe('组合中')
  fireEvent.compositionEnd(view.box)
  expect(view.box.textContent).toBe('New draft')
  expect(view.onChange).toHaveBeenLastCalledWith('New draft')
})
