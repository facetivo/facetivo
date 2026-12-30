import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { Button, Menu } from '@console/components/ui'
import { ChevronDownIcon, ChevronRightIcon } from '@console/components/icons'
import { useI18n } from '@console/i18n'

function focusBlock(block: HTMLElement) {
  block.tabIndex = -1
  block.focus({ preventScroll: true })
}

// Keep a paragraph, not a percentage of the page. A different pane width can
// change the length of everything above it while the user is editing.
export function useReadingPosition() {
  const viewport = useRef<HTMLDivElement>(null)
  const position = useRef<{ revision: string; index: number; offset: number } | null>(null)
  const remember = (revision: string) => {
    const pane = viewport.current
    position.current = null
    if (!pane?.scrollTop) return
    const top = pane.getBoundingClientRect().top
    const blocks = pane.querySelectorAll<HTMLElement>('.wb-markdown > *')
    for (const [index, block] of blocks.entries()) {
      const bounds = block.getBoundingClientRect()
      if (bounds.bottom <= top) continue
      position.current = { revision, index, offset: bounds.top - top }
      break
    }
  }
  const restore = useCallback((revision: string) => {
    const pane = viewport.current
    const saved = position.current
    position.current = null
    if (!pane || saved?.revision !== revision) return false
    const block = pane.querySelectorAll<HTMLElement>('.wb-markdown > *')[saved.index]
    if (!block) return false
    const bounds = block.getBoundingClientRect()
    pane.scrollTop += bounds.top - pane.getBoundingClientRect().top - Math.max(saved.offset, 1 - bounds.height)
    focusBlock(block)
    return true
  }, [])
  return { viewport, remember, restore }
}

// Use the rendered headings so emphasis, fenced code and a repeated title
// follow exactly the same rules in the menu as in the document.
export function DocumentSections({ viewport, title, body }: {
  viewport: RefObject<HTMLDivElement | null>
  title: string
  body: string
}) {
  const { t } = useI18n()
  const [sections, setSections] = useState<HTMLHeadingElement[]>([])
  const [active, setActive] = useState(0)
  const jumpedTo = useRef<number | null>(null)
  useEffect(() => {
    const pane = viewport.current
    if (!pane) return
    const headings = [...pane.querySelectorAll<HTMLHeadingElement>('.wb-doc-read-title, .wb-markdown > :is(h1, h2, h3)')]
      .filter((heading) => heading.textContent.trim() && !heading.matches('[data-self-titled] .wb-markdown > h1:first-child'))
    setSections(headings)
    jumpedTo.current = null
    if (headings.length < 3) return
    const update = () => {
      // The final few sections can share a scroll position at the bottom.
      // Keep the selected one until the reader scrolls away.
      if (jumpedTo.current === pane.scrollTop) return
      jumpedTo.current = null
      if (!pane.scrollTop) { setActive(0); return }
      const top = pane.getBoundingClientRect().top + 32
      let first = 0, end = headings.length
      while (first + 1 < end) {
        const mid = Math.floor((first + end) / 2)
        if (headings[mid].getBoundingClientRect().top <= top) first = mid
        else end = mid
      }
      setActive(first)
    }
    update()
    pane.addEventListener('scroll', update)
    return () => pane.removeEventListener('scroll', update)
  }, [viewport, title, body])

  if (sections.length < 3) return null
  const label = t('docs.sections')
  const current = active ? sections[active]?.textContent : null
  return <>
    <ChevronRightIcon size={14} className="wb-section-separator" />
    <Menu label={label} align="start" panelWidth={292} panelClassName="wb-section-menu"
      trigger={<Button variant="ghost" size="sm" className="wb-section-trigger" title={current || label}
        aria-label={current ? `${label} · ${current}` : label}>
        <span>{current || label}</span><ChevronDownIcon size={14} />
      </Button>}
      items={sections.map((heading, index) => ({
        id: String(index),
        label: heading.textContent.trim(),
        checked: index === active,
        onSelect: () => {
          // Move keyboard focus after the shared menu restores its trigger.
          queueMicrotask(() => {
            const pane = viewport.current
            if (!pane?.contains(heading)) return
            pane.scrollTop = index === 0 ? 0 : pane.scrollTop + heading.getBoundingClientRect().top - pane.getBoundingClientRect().top - 20
            jumpedTo.current = pane.scrollTop
            focusBlock(heading)
            setActive(index)
          })
        },
      }))} />
  </>
}
