import { useMemo, type ReactNode } from 'react'
import type { Nodes } from 'hast'
import { fromHtml } from 'hast-util-from-html'
import { defaultSchema, sanitize, type Schema } from 'hast-util-sanitize'
import { toJsxRuntime } from 'hast-util-to-jsx-runtime'
import { Fragment, jsx, jsxs } from 'react/jsx-runtime'

// A page written as HTML, read as a document rather than as source.
//
// The body is text somebody pasted — an exported report, a snippet from another wiki, a page they
// wrote elsewhere — and this application is same-origin with everything else in it. So the rule is
// the one the chat renderer already follows, only wider: parse, allow what a document is made of,
// and turn what is left into React elements.
//
// There is no `dangerouslySetInnerHTML` anywhere on this path. That is the point of going through a
// tree: the body never becomes markup for the browser to execute, only nodes for React to draw, so
// a sanitizer bug degrades to something ugly rather than to something running.
//
// The list below is GitHub's schema widened for documents, not for chat. A reply is a sentence and
// gets `span`, `br`, `mark`; a page is a document and also gets `figure`, `caption`, `abbr`,
// `address`. Both start from the same `defaultSchema`, so neither can quietly grow a `style` or a
// `class` the application itself uses.
const schema: Schema = {
  ...defaultSchema,
  // `input` is GitHub's task-list checkbox, kept in their list with a `required` that forces
  // `disabled`. A page body has no task list, so it leaves `tagNames` — which is also the only
  // way to get it out: `strip` governs elements that are *not* allowed, so a `strip` entry for an
  // allowed `input` would do nothing.
  tagNames: [
    ...(defaultSchema.tagNames ?? []).filter((name) => name !== 'input'),
    'abbr',
    'address',
    'article',
    'aside',
    'caption',
    'figcaption',
    'figure',
    'footer',
    'header',
    'main',
    'mark',
    'nav',
    'time',
    'wbr',
  ],
  // An element that is not allowed is unwrapped — its children are kept — which is right for a
  // `<form>` around a paragraph and wrong for `<style>`: its text is not the document, and
  // unwrapping it prints the CSS at the top of the page. `<noscript>` is the same text dressed as
  // an alternative.
  strip: [...(defaultSchema.strip ?? []), 'style', 'noscript', 'input'],
}

// `id` attributes are prefixed (so a page cannot claim an id this application already uses, which
// is how DOM clobbering starts), which means `href="#setup"` no longer points at `id="setup"`. The
// prefix is read back off the schema rather than written out again, so the two cannot drift.
const anchorPrefix = schema.clobberPrefix ?? ''

function linkFragments(node: Nodes): void {
  if (node.type === 'element' && node.tagName === 'a') {
    const href = node.properties?.href
    if (typeof href === 'string' && href.startsWith('#')) {
      node.properties.href = `#${anchorPrefix}${href.slice(1)}`
    }
  }
  if (node.type === 'root' || node.type === 'element') {
    for (const child of node.children) linkFragments(child)
  }
}

// Links leave the page and images are fetched from wherever they point, so neither tells the far
// side which page this is. `loading="lazy"` is here for the same reason a long document scrolls:
// the images below the fold are not needed to read what is above it.
const components = {
  a: ({ href, children }: { href?: string; children?: ReactNode }) => (
    <a href={href} target="_blank" rel="noreferrer noopener">
      {children}
    </a>
  ),
  img: ({ src, alt }: { src?: string; alt?: string }) => (
    <img src={src} alt={alt ?? ''} loading="lazy" referrerPolicy="no-referrer" />
  ),
  // A table is the one block that can be wider than the column, so it gets the scroll box the chat
  // renderer gives one. Two renderers, one behaviour — the document is read in the same place as
  // the answer it may have come from.
  table: ({ children }: { children?: ReactNode }) => (
    <div className="wb-table-wrap">
      <table>{children}</table>
    </div>
  ),
}

function HtmlDocument({ text }: { text: string }) {
  const drawn = useMemo(() => {
    const tree = sanitize(fromHtml(text, { fragment: true }), schema)
    linkFragments(tree)
    return toJsxRuntime(tree, {
      Fragment,
      jsx,
      jsxs,
      components,
      // React spells these `colSpan`, `tabIndex`, `cellPadding`; the tree spells them the way HTML
      // does. One conversion here beats an attribute allowlist written twice.
      elementAttributeNameCase: 'react',
    })
  }, [text])

  return <div className="wb-markdown wb-html-doc">{drawn}</div>
}

export default HtmlDocument
