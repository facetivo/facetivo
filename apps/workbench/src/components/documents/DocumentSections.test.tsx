import { useLayoutEffect, useRef } from 'react'
import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { DocumentSections, useReadingPosition } from './DocumentSections'

vi.mock('@console/i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

function HeadingList({ more = false }: { more?: boolean }) {
  const viewport = useRef<HTMLDivElement>(null)
  return <>
    <DocumentSections viewport={viewport} title="Report" body={more ? 'long' : 'short'} />
    <div ref={viewport}>
      <article data-self-titled>
        <h1 className="wb-doc-read-title">Report</h1>
        <div className="wb-markdown">
          <h1>Report</h1>
          <h2>Findings</h2>
          <pre>## Sample code</pre>
          {more && <><h2>Conversion <strong>rate</strong></h2><h3>Findings</h3></>}
        </div>
      </article>
    </div>
  </>
}

it('offers only rendered headings, including repeat names, and moves keyboard focus to the chosen section', async () => {
  const user = userEvent.setup()
  const { rerender } = render(<HeadingList />)
  expect(screen.queryByRole('button')).toBeNull()
  rerender(<HeadingList more />)
  const trigger = screen.getByRole('button', { name: 'docs.sections' })
  trigger.focus()
  await user.keyboard('{Enter}')
  const menu = within(screen.getByRole('menu'))
  expect(menu.getAllByRole('menuitemradio').map((item) => item.textContent)).toEqual([
    'Report', 'Findings', 'Conversion rate', 'Findings',
  ])
  await user.keyboard('{End}{Enter}')
  expect(screen.queryByRole('menu')).toBeNull()
  expect(screen.getByRole('heading', { name: 'Findings', level: 3 })).toHaveFocus()
  await user.click(trigger)
  expect(screen.getAllByRole('menuitemradio', { name: 'Findings' })[1]).toHaveAttribute('aria-checked', 'true')
  await user.keyboard('{Escape}')
  expect(trigger).toHaveFocus()
})

function Reader({ revision, editing = false }: { revision: string; editing?: boolean }) {
  const { viewport, remember, restore } = useReadingPosition()
  useLayoutEffect(() => {
    if (!editing) restore(revision)
  }, [editing, restore, revision])
  if (editing) return null
  return <>
    <button type="button" onClick={() => remember(revision)}>Edit</button>
    <div ref={viewport} role="region">
      <div className="wb-markdown">
        <p>Opening</p>
        <p ref={(p) => {
          if (p) p.getBoundingClientRect = () => new DOMRect(0, p.closest('[role="region"]')?.scrollTop ? -12 : 280, 400, 40)
        }}>Here</p>
      </div>
    </div>
  </>
}

it.each(['first', 'updated'])('resumes at the original paragraph after reflow only for the same revision (%s)', (revision) => {
  const { rerender } = render(<Reader revision="first" />)
  screen.getByRole('region').scrollTop = 500
  fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
  rerender(<Reader revision="first" editing />)
  rerender(<Reader revision={revision} />)
  expect(screen.getByRole('region').scrollTop).toBe(revision === 'first' ? 292 : 0)
  if (revision === 'first') expect(screen.getByText('Here')).toHaveFocus()
})
