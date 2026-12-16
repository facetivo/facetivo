/// <reference types="vite/client" />
/// <reference types="node" />
import '@testing-library/jest-dom/vitest'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import postcss from 'postcss'
import { createRef, StrictMode, useRef, useState } from 'react'
import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { Button, Combobox, Drawer, Field, Input, Menu, Modal, Select, Tabs } from './ui'

vi.mock('../i18n', () => ({
  useI18n: () => ({ t: (key: string, variables?: { label: string }) => {
    if (key === 'common.close') return 'Close'
    if (key === 'common.helpFor') return `More information about ${variables?.label}`
    return key
  } }),
}))

const items = [
  { label: 'First', onSelect: vi.fn() },
  { label: 'Unavailable', disabled: true, onSelect: vi.fn() },
  { label: 'Last', onSelect: vi.fn() },
]

it('discloses optional help without hiding form feedback or taking focus from the form', async () => {
  const user = userEvent.setup()
  const onClose = vi.fn()
  render(<Modal open title="Connection" help="Connection details." onClose={onClose}>
    <Field label="Endpoint" help="Use the base URL." error="Enter a valid URL.">
      <Input />
    </Field>
  </Modal>)
  const trigger = screen.getByRole('button', { name: 'More information about Endpoint' })
  const close = screen.getByRole('button', { name: 'Close' })
  const input = screen.getByRole('textbox', { name: 'Endpoint' })
  expect(close).toHaveFocus()
  expect(screen.queryByText('Connection details.')).toBeNull()
  expect(screen.getByText('Use the base URL.')).not.toBeVisible()
  expect(screen.getByText('Enter a valid URL.')).toBeVisible()
  expect(input).toHaveAccessibleDescription('Enter a valid URL. Use the base URL.')

  trigger.focus()
  await user.keyboard('{Enter}')
  expect(trigger).toHaveAttribute('aria-expanded', 'true')
  expect(screen.getByText('Use the base URL.', { selector: '.info-tip-panel' })).toBeVisible()
  await user.keyboard('{Escape}')
  expect(onClose).not.toHaveBeenCalled()
  expect(trigger).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')

  await user.click(trigger)
  await user.tab()
  expect(input).toHaveFocus()
  expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await user.click(trigger)
  await user.click(close)
  expect(onClose).toHaveBeenCalledOnce()
})

it('names an icon-only action without drawing a caption in a toolbar or menu trigger', async () => {
  const user = userEvent.setup()
  render(<Menu label="Export" items={items}
    trigger={<Button iconLabel="Export" icon={<svg aria-hidden="true" />} />} />)
  const trigger = screen.getByRole('button', { name: 'Export' })
  expect(trigger).toHaveAttribute('title', 'Export')
  expect(trigger).toHaveClass('btn-icon')
  expect(trigger).toHaveTextContent('')
  await user.tab()
  expect(trigger).toHaveFocus()
  await user.keyboard('{Enter}')
  expect(screen.getByRole('menuitem', { name: 'First' })).toHaveFocus()
})

it('keeps one tab stop and switches tabs with arrow and boundary keys', async () => {
  const user = userEvent.setup()
  function Example() {
    const [value, setValue] = useState('one')
    return <><Tabs label="Sections" value={value} onChange={setValue} items={[
      { value: 'one', label: 'First' }, { value: 'two', label: 'Second' }, { value: 'three', label: 'Last' },
    ]} /><button type="button">Continue</button></>
  }
  render(<Example />)
  await user.tab()
  expect(screen.getByRole('tab', { name: 'First', selected: true })).toHaveFocus()
  await user.keyboard('{ArrowLeft}')
  expect(screen.getByRole('tab', { name: 'Last', selected: true })).toHaveFocus()
  await user.keyboard('{Home}{ArrowRight}')
  expect(screen.getByRole('tab', { name: 'Second', selected: true })).toHaveFocus()
  await user.keyboard('{End}')
  expect(screen.getByRole('tab', { name: 'Last', selected: true })).toHaveFocus()
  await user.tab()
  expect(screen.getByRole('button', { name: 'Continue' })).toHaveFocus()
})

describe('shared menus', () => {
  it('reuses existing buttons, merges styles, events and refs, and skips disabled items', async () => {
    const user = userEvent.setup()
    const onClick = vi.fn()
    const ref = createRef<HTMLButtonElement>()
    const { container } = render(<Menu label="Actions" items={items} triggerClassName="toolbar-action"
      trigger={<button ref={ref} className="original-action" onClick={onClick}>Open actions</button>} />)
    const trigger = screen.getByRole('button', { name: 'Actions' })
    expect(container.querySelector('button button')).toBeNull()
    expect(trigger).toHaveClass('menu-trigger', 'original-action', 'toolbar-action')
    expect(ref.current).toBe(trigger)
    await user.click(trigger)
    expect(onClick).toHaveBeenCalledOnce()
    expect(screen.getByRole('menuitem', { name: 'First' })).toHaveFocus()
    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Last' })).toHaveFocus()
    await user.keyboard('{ArrowDown}{End}')
    expect(screen.getByRole('menuitem', { name: 'Last' })).toHaveFocus()
    await user.keyboard('{Home}')
    expect(screen.getByRole('menuitem', { name: 'First' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).toBeNull()
    expect(trigger).toHaveFocus()
  })

  it('supports shared Button triggers and ArrowUp entry from the last item', async () => {
    const user = userEvent.setup()
    const { container } = render(<Menu label="Actions" items={items} trigger={<Button>Actions</Button>} />)
    const trigger = screen.getByRole('button', { name: 'Actions' })
    trigger.focus()
    await user.keyboard('{ArrowUp}')
    expect(container.querySelectorAll('button')).toHaveLength(1)
    expect(screen.getByRole('menuitem', { name: 'Last' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(trigger).toHaveFocus()
  })

  it('preserves trigger disabled state and preventDefault guards', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<Menu label="Actions" items={items} trigger={<button disabled>Actions</button>} />)
    await user.click(screen.getByRole('button', { name: 'Actions' }))
    expect(screen.queryByRole('menu')).toBeNull()
    rerender(<Menu label="Actions" items={items} trigger={<button onClick={(event) => event.preventDefault()}>Actions</button>} />)
    await user.click(screen.getByRole('button', { name: 'Actions' }))
    expect(screen.queryByRole('menu')).toBeNull()
  })
})

function OverlayExample({ side = false, autoFocus = false }: { side?: boolean; autoFocus?: boolean }) {
  const [open, setOpen] = useState(false)
  const initialFocusRef = useRef<HTMLInputElement>(null)
  const Overlay = side ? Drawer : Modal
  return <>
    <Button onClick={() => setOpen(true)}>Launch</Button>
    <Overlay open={open} onClose={() => setOpen(false)} title="Edit item" description="Change the item"
      initialFocusRef={autoFocus ? undefined : initialFocusRef} footer={<Button>Save</Button>}>
      <Field label="Name"><Input ref={initialFocusRef} autoFocus={autoFocus} /></Field>
      <Button disabled>Disabled action</Button>
    </Overlay>
  </>
}

describe('shared overlays', () => {
  it.each([false, true])('unifies Modal/Drawer initial focus, focus cycling and focus restoration: side=%s', async (side) => {
    const user = userEvent.setup()
    const { container } = render(<OverlayExample side={side} />)
    const trigger = screen.getByRole('button', { name: 'Launch' })
    await user.click(trigger)
    const dialog = screen.getByRole('dialog', { name: 'Edit item' })
    expect(dialog).toHaveAccessibleDescription('Change the item')
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus()
    expect(container).toHaveAttribute('inert')
    expect(document.body.style.overflow).toBe('hidden')
    screen.getByRole('button', { name: 'Save' }).focus()
    await user.tab()
    expect(within(dialog).getByRole('button', { name: 'Close' })).toHaveFocus()
    await user.tab({ shift: true })
    expect(screen.getByRole('button', { name: 'Save' })).toHaveFocus()
    trigger.focus()
    expect(dialog.contains(document.activeElement)).toBe(true)
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(trigger).toHaveFocus()
    expect(container).not.toHaveAttribute('inert')
    expect(document.body.style.overflow).toBe('')
  })

  it('preserves autoFocus and restores the actual external trigger on close', async () => {
    const user = userEvent.setup()
    render(<StrictMode><OverlayExample autoFocus /></StrictMode>)
    const trigger = screen.getByRole('button', { name: 'Launch' })
    await user.click(trigger)
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(trigger).toHaveFocus()
  })

  it('wraps focus at the visible edge of a dialog with a collapsed disclosure', async () => {
    const user = userEvent.setup()
    render(<Modal open title="Preferences" onClose={() => {}} footer={<Button disabled>Save</Button>}>
      <details><summary>Change password</summary><Input aria-label="New password" /></details>
    </Modal>)
    const close = screen.getByRole('button', { name: 'Close' })
    const summary = screen.getByText('Change password')
    close.focus()
    await user.tab({ shift: true })
    expect(summary).toHaveFocus()
    await user.tab()
    expect(close).toHaveFocus()
  })

  it('nested Modals close only the top layer and preserve outer scroll locks and focus', async () => {
    const user = userEvent.setup()
    function Nested() {
      const [outer, setOuter] = useState(false)
      const [inner, setInner] = useState(false)
      return <><Button onClick={() => setOuter(true)}>Launch</Button>
        <Modal open={outer} onClose={() => setOuter(false)} title="Outer">
          <Button onClick={() => setInner(true)}>Launch inner</Button>
          <Modal open={inner} onClose={() => setInner(false)} title="Inner"><Input aria-label="Inner name" /></Modal>
        </Modal></>
    }
    document.body.style.overflow = 'scroll'
    render(<Nested />)
    const trigger = screen.getByRole('button', { name: 'Launch' })
    await user.click(trigger)
    const outer = screen.getByRole('dialog', { name: 'Outer' })
    const innerTrigger = screen.getByRole('button', { name: 'Launch inner' })
    await user.click(innerTrigger)
    expect(outer.closest('.overlay')).toHaveAttribute('inert')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog', { name: 'Inner' })).toBeNull()
    expect(outer.closest('.overlay')).not.toHaveAttribute('inert')
    expect(innerTrigger).toHaveFocus()
    expect(document.body.style.overflow).toBe('hidden')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(trigger).toHaveFocus()
    expect(document.body.style.overflow).toBe('scroll')
    document.body.style.overflow = ''
  })

  it('portal menus in Modals are not inert and Escape closes the menu before the Modal', async () => {
    const user = userEvent.setup()
    function Example() {
      const [open, setOpen] = useState(true)
      return <Modal open={open} onClose={() => setOpen(false)} title="Outer"><Menu label="Actions" items={items} /></Modal>
    }
    render(<Example />)
    const trigger = screen.getByRole('button', { name: 'Actions' })
    await user.click(trigger)
    expect(screen.getByRole('menu').closest('[inert]')).toBeNull()
    expect(screen.getByRole('menuitem', { name: 'First' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).toBeNull()
    expect(screen.getByRole('dialog', { name: 'Outer' })).toBeInTheDocument()
    expect(trigger).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('busy, closeDisabled and close guards apply to buttons, the backdrop and Escape', () => {
    const close = vi.fn()
    const guard = vi.fn(() => false)
    const { rerender } = render(<Modal open busy title="Busy" onClose={close}><Input /></Modal>)
    const assertBlocked = () => {
      fireEvent.keyDown(document, { key: 'Escape' })
      fireEvent.mouseDown(screen.getByRole('dialog').closest('.overlay')!)
      fireEvent.click(screen.getByRole('button', { name: 'Close' }))
      expect(close).not.toHaveBeenCalled()
    }
    expect(screen.getByRole('dialog')).toHaveAttribute('aria-busy', 'true')
    assertBlocked()
    rerender(<Modal open closeDisabled title="Busy" onClose={close}><Input /></Modal>)
    assertBlocked()
    rerender(<Modal open title="Busy" onClose={close} onBeforeClose={guard}><Input /></Modal>)
    assertBlocked()
    expect(guard).toHaveBeenCalledTimes(3)
  })

  it('Escape does not also trigger registered close listeners on the underlying Shell', async () => {
    const user = userEvent.setup()
    const shellClose = vi.fn()
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) shellClose()
    }
    document.addEventListener('keydown', onKeyDown)
    try {
      render(<OverlayExample />)
      await user.click(screen.getByRole('button', { name: 'Launch' }))
      await user.keyboard('{Escape}')
      expect(screen.queryByRole('dialog')).toBeNull()
      expect(shellClose).not.toHaveBeenCalled()
    } finally {
      document.removeEventListener('keydown', onKeyDown)
    }
  })

  it('outer unmounts do not leak nested overlay scroll locks or inert state', async () => {
    const user = userEvent.setup()
    const background = document.createElement('div')
    background.setAttribute('inert', '')
    document.body.append(background)
    const { unmount } = render(<Modal open title="Outer" onClose={() => {}}>
      <Modal open title="Inner" onClose={() => {}}><Input /></Modal>
    </Modal>)
    await user.keyboard('{Tab}')
    expect(document.body.style.overflow).toBe('hidden')
    unmount()
    expect(document.body.style.overflow).toBe('')
    expect(background).toHaveAttribute('inert')
    background.remove()
  })

  it('returns focus to the original launcher when a confirmation closes its drawer', async () => {
    const user = userEvent.setup()
    function Example() {
      const [open, setOpen] = useState(false)
      const [confirm, setConfirm] = useState(false)
      return <><Button onClick={() => setOpen(true)}>Open details</Button>
        <Drawer open={open} onClose={() => setConfirm(true)} title="Details" />
        <Modal open={confirm} onClose={() => setConfirm(false)} title="Discard edits?">
          <Button onClick={() => { setOpen(false); setConfirm(false) }}>Discard</Button>
        </Modal>
      </>
    }
    render(<Example />)
    const launcher = screen.getByRole('button', { name: 'Open details' })
    await user.click(launcher)
    await user.click(within(screen.getByRole('dialog', { name: 'Details' })).getByRole('button', { name: 'Close' }))
    await user.click(screen.getByRole('button', { name: 'Discard' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(launcher).toHaveFocus()
  })
})

describe('shared Field and associated controls', () => {
  it('automatically associates labels, hints and errors while merging existing descriptions', () => {
    const { rerender } = render(<><p id="extra">Additional details</p><Field label="Name" hint="Use your name">
      <Input aria-describedby="extra" />
    </Field></>)
    const input = screen.getByRole('textbox', { name: 'Name' })
    expect(input).toHaveAccessibleDescription('Additional details Use your name')
    expect(screen.getByText('Name')).toHaveAttribute('for', input.id)
    rerender(<><p id="extra">Additional details</p><Field label="Name" error="Name is required">
      <Input aria-describedby="extra" />
    </Field></>)
    expect(input).toHaveAttribute('aria-invalid', 'true')
    expect(input).toHaveClass('input-invalid')
    expect(input).toHaveAccessibleDescription('Additional details Name is required')
  })

  it('Select and grouped controls get unique IDs while native controls retain explicit htmlFor', () => {
    render(<><Field label="Range" hint="Choose range">
      <Input /><Input />
    </Field><Field label="Kind" error="Choose kind"><Select><option>Table</option></Select></Field>
      <Field label="Notes" htmlFor="notes"><textarea id="notes" /></Field></>)
    const inputs = screen.getAllByRole('textbox', { name: 'Range' })
    expect(inputs[0].id).not.toBe(inputs[1].id)
    for (const input of inputs) expect(input).toHaveAccessibleDescription('Choose range')
    const select = screen.getByRole('combobox', { name: 'Kind' })
    expect(select).toHaveAttribute('aria-invalid', 'true')
    expect(select).toHaveAccessibleDescription('Choose kind')
    expect(screen.getByRole('textbox', { name: 'Notes' })).toHaveAttribute('id', 'notes')
  })

  it('Combobox associates errors, skips disabled items with the keyboard and maintains a valid active descendant', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Field label="Dataset" error="Choose a dataset"><Combobox value="" onChange={onChange}
      options={[{ value: 'disabled', label: 'Disabled', disabled: true }, { value: 'a', label: 'Alpha' }, { value: 'b', label: 'Beta' }]} /></Field>)
    const trigger = screen.getByRole('combobox', { name: 'Dataset' })
    expect(trigger).toHaveAttribute('aria-invalid', 'true')
    expect(trigger).toHaveAccessibleDescription('Choose a dataset')
    await user.click(trigger)
    const search = screen.getByRole('combobox', { name: 'common.filterOptions' })
    expect(document.getElementById(search.getAttribute('aria-activedescendant')!)).toHaveTextContent('Alpha')
    await user.keyboard('{ArrowDown}{Enter}')
    expect(onChange).toHaveBeenCalledWith('b')
    expect(trigger).toHaveFocus()
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('keeps keyboard navigation inside a scrolling Combobox list without moving focus', async () => {
    const user = userEvent.setup()
    render(<Combobox value="a" onChange={() => {}} aria-label="Domain"
      options={[{ value: 'a', label: 'Alpha' }, { value: 'b', label: 'Beta' }]} />)
    await user.click(screen.getByRole('combobox', { name: 'Domain' }))
    const search = screen.getByRole('combobox', { name: 'common.filterOptions' })
    const list = screen.getByRole('listbox')
    Object.defineProperties(list, { clientHeight: { value: 32 }, scrollHeight: { value: 64 } })
    vi.spyOn(list, 'getBoundingClientRect').mockReturnValue(new DOMRect(20, 100, 200, 32))
    vi.spyOn(screen.getByRole('option', { name: 'Beta' }), 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(20, 132, 200, 32))
    vi.spyOn(screen.getByRole('option', { name: 'Alpha' }), 'getBoundingClientRect')
      .mockReturnValue(new DOMRect(20, 68, 200, 32))
    await user.keyboard('{End}')
    expect(list.scrollTop).toBe(32)
    await user.keyboard('{Home}')
    expect(list.scrollTop).toBe(0)
    expect(search).toHaveFocus()
  })

  it('Combobox Tab preserves normal keyboard navigation', async () => {
    const user = userEvent.setup()
    render(<><Combobox value="" onChange={() => {}} options={[{ value: 'a', label: 'Alpha' }]} aria-label="Dataset" />
      <Button>Next</Button></>)
    await user.click(screen.getByRole('combobox', { name: 'Dataset' }))
    await user.tab()
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(screen.getByRole('button', { name: 'Next' })).toHaveFocus()
  })

  it('keeps Combobox options open for a queued scroll event and closes them when the field moves', async () => {
    const user = userEvent.setup()
    render(<section data-testid="scrolling-form"><Combobox value="" onChange={() => {}}
      options={[{ value: 'one', label: 'Recipient' }]} aria-label="Recipients" /></section>)
    const trigger = screen.getByRole('combobox', { name: 'Recipients' })
    const bounds = vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(new DOMRect(20, 100, 180, 32))
    await user.click(trigger)
    const scroller = screen.getByTestId('scrolling-form')
    fireEvent.scroll(scroller)
    expect(screen.getByRole('option', { name: 'Recipient' })).toBeVisible()
    bounds.mockReturnValue(new DOMRect(20, 80, 180, 32))
    fireEvent.scroll(scroller)
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it.each([
    { below: 240, edge: 'top' },
    { below: 136, edge: 'bottom' },
  ] as const)('keeps the dataset list clear of the field when anchored by its $edge', async ({ below, edge }) => {
    const user = userEvent.setup()
    render(<Modal open title="Data panel" onClose={() => {}}>
      <Combobox value="" onChange={() => {}} options={[{ value: 'orders', label: 'Orders' }]} aria-label="Dataset" />
    </Modal>)
    const trigger = screen.getByRole('combobox', { name: 'Dataset' })
    const field = new DOMRect(20, window.innerHeight - below - 32, 336, 32)
    vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue(field)
    await user.click(trigger)
    const panel = screen.getByRole('listbox').parentElement!
    const space = edge === 'top' ? below : field.top
    const offset = parseFloat(panel.style[edge])
    expect(edge === 'top' ? offset - field.bottom : field.top - (window.innerHeight - offset)).toBe(4)
    expect(panel.style.maxHeight).toBe(`min(18rem, ${space - 12}px)`)
    fireEvent.resize(window)
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(trigger).toHaveFocus()
    expect(screen.getByRole('dialog')).toBeVisible()
  })
})

describe('responsive style regressions', () => {
  const directory = dirname(fileURLToPath(import.meta.url))
  const shared = postcss.parse(readFileSync(resolve(directory, '../styles.css'), 'utf8'))
  const workbench = postcss.parse(readFileSync(resolve(directory, '../../../../apps/workbench/src/app.css'), 'utf8'))
  const dashboard = postcss.parse(readFileSync(resolve(directory, '../../../../apps/workbench/src/pages/dashboards/board/dashboard-content.css'), 'utf8'))

  it('narrow dashboard canvases use content-sized rows and Explore hides unselected panels', () => {
    const mobileGrid: string[] = []
    const mobileExplore: string[] = []
    const hidden: string[] = []
    dashboard.walkRules((rule) => {
      if (rule.selector === '.wb-dashboard-flow:not([data-arranging]) .wb-dashboard-grid' && rule.parent instanceof postcss.AtRule &&
        rule.parent.name === 'container' && rule.parent.params.startsWith('dashboard-canvas')) {
        rule.walkDecls('grid-auto-rows', (decl) => { mobileGrid.push(decl.value) })
      }
    })
    workbench.walkRules((rule) => {
      if (rule.selector === '.wb-explore-body' && rule.parent instanceof postcss.AtRule && rule.parent.params === '(max-width: 767px)') {
        rule.walkDecls('display', (decl) => { mobileExplore.push(decl.value) })
      }
      if (rule.selector === '.wb-explore-body > [hidden]') rule.walkDecls('display', (decl) => { hidden.push(decl.value) })
    })
    expect(mobileGrid).toEqual(['auto'])
    expect(mobileExplore).toEqual(['flex'])
    expect(hidden).toEqual(['none'])
  })

  it('shared focus-visible rules do not alter position/z-index and reduced motion covers body portals', () => {
    const positioning: string[] = []
    const reducedSelectors: string[] = []
    shared.walkRules((rule) => {
      if (rule.selector.includes(':focus-visible')) {
        rule.walkDecls((decl) => { if (decl.prop === 'position' || decl.prop === 'z-index') positioning.push(decl.prop) })
      }
      if (rule.parent instanceof postcss.AtRule && rule.parent.params === '(prefers-reduced-motion: reduce)') {
        reducedSelectors.push(rule.selector)
      }
    })
    expect(positioning).toEqual([])
    expect(reducedSelectors).toContain('*,\n  *::before,\n  *::after')
    expect(workbench.toString()).not.toContain('.wb-sql-editor .suggest-widget')
  })
})
