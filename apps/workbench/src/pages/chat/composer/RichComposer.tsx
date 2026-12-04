import { useEffect, useImperativeHandle, useRef, type RefObject } from 'react'
import { inlineTags, PICTURE_TAG, tagHues, tagLabel } from '@console/lib/inlineTags'

// `[[img:<id>]]` is how a picture is written down. The editor shows a badge; the two functions below
// translate between the badge and the tag.

const badge = (id: string, hue: number, url?: string) => {
  const node = document.createElement('span')
  node.className = 'wb-rich-pic'
  node.contentEditable = 'false'
  node.dataset.img = id
  node.textContent = tagLabel(id)
  node.style.setProperty('--pic-hue', String(hue))
  if (url) node.dataset.url = url
  return node
}

export interface RichComposerHandle {
  /** Puts a picture where the cursor is. The badge is a node the caret cannot enter or break. */
  insertPicture: (id: string, url: string) => void
  focus: () => void
  /** Where the text ends, so a caller can put the cursor after what it just inserted. */
  caretAtEnd: () => void
}

/**
 * The composer, as a document rather than a string: a textarea holds characters, so a picture in one
 * could only ever be a tag, while a contenteditable holds a badge that opens on click.
 *
 * Uncontrolled on purpose — the browser owns the DOM and the caret, this side owns the meaning.
 * Rewriting the DOM on every keystroke is what makes a rich editor lose the cursor.
 */
export default function RichComposer({
  handle,
  element,
  value,
  onChange,
  onSend,
  onPasteFiles,
  onKeyDown,
  onPictureClick,
  placeholder,
  descriptionId,
}: {
  handle: RefObject<RichComposerHandle | null>
  /** The editing surface itself, for whoever needs to focus it or anchor a menu to it. */
  element?: RefObject<HTMLDivElement | null>
  /** Keydown a caller wants first — the command palette, Escape. True means it was handled. */
  onKeyDown?: (event: React.KeyboardEvent<HTMLDivElement>) => boolean
  /** A badge was clicked: the caller decides what opening a picture means. */
  onPictureClick?: (id: string) => void
  /** The draft as text. Read for the initial render and whenever it is cleared from outside. */
  value: string
  onChange: (text: string) => void
  onSend: () => void
  onPasteFiles: (files: File[]) => void
  placeholder: string
  descriptionId?: string
}) {
  const box = useRef<HTMLDivElement>(null)
  const written = useRef<string | null>(null)
  const composing = useRef(false)
  const compositionEnd = useRef(0)
  const external = useRef<string | undefined>(undefined)

  // The text as it will be stored: badges back to their references, line breaks back to `\n`.
  const serialize = (root: Node): string => {
    let out = ''
    const walk = (node: Node) => {
      if (node.nodeType === Node.TEXT_NODE) {
        out += node.textContent ?? ''
        return
      }
      if (node.nodeName === 'BR') {
        out += '\n'
        return
      }
      const element = node as HTMLElement
      if (element.dataset?.img) {
        out += `[[img:${element.dataset.img}]]`
        return
      }
      const isBlock = node.nodeName === 'DIV' || node.nodeName === 'P'
      if (isBlock && out !== '' && !out.endsWith('\n')) out += '\n'
      node.childNodes.forEach(walk)
    }
    root.childNodes.forEach(walk)
    return out
  }

  const render = (text: string) => {
    const fragment = document.createDocumentFragment()
    let cursor = 0
    const tags = inlineTags(text).filter((one) => one.tag === PICTURE_TAG)
    const hues = tagHues(tags.map((one) => one.value))
    tags.forEach((found, at) => {
      if (found.start > cursor) fragment.append(text.slice(cursor, found.start))
      fragment.append(badge(found.value, hues[at]))
      cursor = found.end
    })
    if (cursor < text.length) fragment.append(text.slice(cursor))
    return fragment
  }

  // Only when the outside changed the draft (sent, cleared, a command): the browser's own edits never
  // come back through here.
  useEffect(() => {
    if (!box.current || value === written.current) return
    if (composing.current) { external.current = value; return }
    written.current = value
    box.current.replaceChildren(render(value))
  }, [value])

  useImperativeHandle(handle, () => ({
    insertPicture: (id, url) => {
      const element = box.current
      if (!element) return
      element.focus()
      const siblings = [...element.querySelectorAll<HTMLElement>('.wb-rich-pic')].map((one) => one.dataset.img ?? '')
      const hues = tagHues([...siblings, id])
      const node = badge(id, hues[hues.length - 1], url)
      const selection = window.getSelection()
      if (selection && selection.rangeCount > 0 && element.contains(selection.anchorNode)) {
        const range = selection.getRangeAt(0)
        range.deleteContents()
        range.insertNode(node)
        range.setStartAfter(node)
        range.collapse(true)
        selection.removeAllRanges()
        selection.addRange(range)
      } else {
        element.append(node)
        const range = document.createRange()
        range.selectNodeContents(element)
        range.collapse(false)
        selection?.removeAllRanges()
        selection?.addRange(range)
      }
      written.current = serialize(element)
      onChange(written.current)
    },
    focus: () => box.current?.focus(),
    caretAtEnd: () => {
      const element = box.current
      if (!element) return
      const range = document.createRange()
      range.selectNodeContents(element)
      range.collapse(false)
      const selection = window.getSelection()
      selection?.removeAllRanges()
      selection?.addRange(range)
    },
  }), [onChange])

  return (
    <div
      ref={(node) => { box.current = node; if (element) element.current = node }}
      className="wb-rich-input"
      contentEditable
      role="textbox"
      aria-multiline="true"
      aria-label={placeholder}
      aria-describedby={descriptionId}
      data-placeholder={placeholder}
      suppressContentEditableWarning
      onCompositionStart={() => { composing.current = true }}
      onCompositionEnd={() => {
        composing.current = false
        compositionEnd.current = Date.now()
        const root = box.current!
        if (external.current !== undefined) {
          root.replaceChildren(render(external.current))
          external.current = undefined
        }
        const text = serialize(root)
        written.current = text
        onChange(text)
      }}
      onInput={() => {
        if (composing.current) return
        const text = serialize(box.current!)
        written.current = text
        onChange(text)
      }}
      onPaste={(event) => {
        const files = [...(event.clipboardData?.files ?? [])]
        event.preventDefault()
        if (files.length > 0) {
          onPasteFiles(files.filter((file) => file.type.startsWith('image/')))
          return
        }
        // Everything else goes in as text: a paste that brings a website's formatting into a
        // conversation is a paste nobody asked for.
        const text = event.clipboardData?.getData('text/plain') ?? ''
        if (text) document.execCommand('insertText', false, text)
      }}
      onClick={(event) => {
        const badge = (event.target as HTMLElement).closest<HTMLElement>('.wb-rich-pic')
        const id = badge?.dataset.img
        if (id && !id.startsWith('upload:')) onPictureClick?.(id)
      }}
      onDrop={(event) => {
        const files = [...(event.dataTransfer?.files ?? [])].filter((file) => file.type.startsWith('image/'))
        if (files.length === 0) return
        event.preventDefault()
        onPasteFiles(files)
      }}
      onDragOver={(event) => { if (event.dataTransfer?.types.includes('Files')) event.preventDefault() }}
      onKeyDown={(event) => {
        if (composing.current || event.nativeEvent.isComposing || event.keyCode === 229 ||
          (event.key === 'Enter' && Date.now() - compositionEnd.current < 50)) return
        if (onKeyDown?.(event)) return
        if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
        event.preventDefault()
        onSend()
      }}
    />
  )
}
