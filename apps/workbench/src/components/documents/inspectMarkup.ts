import { fromHtml } from 'hast-util-from-html'
import type { Nodes } from 'hast'

// What a page written as markup would need the browser to *do*: run a script, apply a stylesheet,
// or fire a handler. The scrubbed renderer draws none of them, so this is also the list of things
// a reader is not seeing — which is why the pane asks before it runs the page as written.
interface MarkupNeeds {
  script: boolean
  style: boolean
  handler: boolean
}

export function inspectMarkup(text: string): MarkupNeeds {
  const needs: MarkupNeeds = { script: false, style: false, handler: false }

  const visit = (node: Nodes): void => {
    if (node.type === 'element') {
      if (node.tagName === 'script') needs.script = true
      if (node.tagName === 'style') needs.style = true
      const properties = node.properties ?? {}
      if ('style' in properties) needs.style = true
      // `onclick` arrives as `onClick`; every handler is one of these two spellings.
      for (const name of Object.keys(properties)) {
        if (/^on[a-z]/i.test(name)) needs.handler = true
      }
    }
    if (node.type === 'element' || node.type === 'root') node.children.forEach(visit)
  }

  visit(fromHtml(text, { fragment: true }))
  return needs
}

export const needsFrame = (needs: MarkupNeeds): boolean =>
  needs.script || needs.style || needs.handler
