import { isValidElement, memo, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import rehypeHighlight from 'rehype-highlight'
import rehypeKatex from 'rehype-katex'
import rehypeRaw from 'rehype-raw'
import rehypeSanitize, { defaultSchema } from 'rehype-sanitize'
import remarkGfm from 'remark-gfm'
import remarkMarkers from 'remark-flexible-markers'
import remarkMath from 'remark-math'
import remarkSupersub from 'remark-supersub'
import { CheckIcon } from '@console/components/icons'
import { ChartBlock, parseChartSpec } from '../../chart-spec'
import { useI18n } from '@console/i18n'
import { copyText } from '../../clipboard'
import 'katex/dist/katex.min.css'

// GFM's strikethrough takes a single tilde, so `H~2~O` is parsed as a deleted `2` before any
// plugin that looks at text sees it. The parse is not wrong — it is GFM — so the correction
// happens afterwards, on the nodes: a `delete` whose source starts with one tilde was a
// subscript, and `~~…~~` stays a strikethrough.
//
// mdast's `data.hName` is how a node asks to be rendered as a different tag, which keeps this
// a rename rather than a rewrite.
type MdNode = {
  type: string
  value?: string
  children?: MdNode[]
  data?: Record<string, unknown>
  position?: { start?: { offset?: number } }
}

function remarkSingleTildeSubscript() {
  return (tree: MdNode, file: { toString(): string }) => {
    const source = String(file)
    const walk = (node: MdNode) => {
      for (const child of node.children ?? []) {
        const start = child.position?.start?.offset
        if (
          child.type === 'delete' &&
          start !== undefined &&
          source[start] === '~' &&
          source[start + 1] !== '~'
        ) {
          child.data = { ...child.data, hName: 'sub' }
        }
        walk(child)
      }
    }
    walk(tree)
  }
}

// What a model writes is not always the CommonMark subset: `<span>` and `<br>` show up, and so
// do the smaller marks that GFM does not have — `H~2~O`, `x^2^`, `==highlight==`.
//
// Raw HTML is let through and then sanitized. Doing only the first half would put whatever a
// model wrote, or whatever was pasted into a prompt, straight into the page; doing only the
// second would render the tags as text, which is what a reader sees today.
const sanitizeSchema = {
  ...defaultSchema,
  tagNames: [
    ...(defaultSchema.tagNames ?? []),
    'span',
    'br',
    'wbr',
    'sub',
    'sup',
    'mark',
    'kbd',
    'ins',
    'small',
    // KaTeX puts a block formula in a div; the HTML it generates is added after sanitizing.
    'div',
  ],
  attributes: {
    ...defaultSchema.attributes,
    // `style` is deliberately absent: a colour is not worth an injection surface.
    //
    // Class names are narrowed to the math ones rather than left open: an app class on a
    // model's `<div>` would let a reply impersonate a control, and only KaTeX needs a class
    // to find its own nodes (`math` for the span/div it replaces, `katex` after it runs).
    span: [...(defaultSchema.attributes?.span ?? []), ['className', /^(math|katex)/]],
    div: [...(defaultSchema.attributes?.div ?? []), ['className', /^math/]],
    code: [...(defaultSchema.attributes?.code ?? []), ['className', /^language-./]],
  },
}

// The children react-markdown hands a component are already elements, so the text has to
// be read back out of them — a fenced block is the one place the raw string is not passed
// through untouched.
function textOf(node: ReactNode): string {
  if (node === null || node === undefined || typeof node === 'boolean') return ''
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(textOf).join('')
  if (isValidElement(node)) return textOf((node.props as { children?: ReactNode }).children)
  return ''
}

function languageOf(node: ReactNode): string {
  if (!isValidElement(node)) return ''
  const className = (node.props as { className?: string }).className ?? ''
  return /language-([\w+#.-]+)/.exec(className)?.[1] ?? ''
}

// A fenced block is the one part of a reply somebody acts on rather than reads, so it is a
// small control of its own: what language it is, how to take it, and how to see all of it.
// Everything else a message renders is text.
//
// Its body is a scroll box, not a fold: a long listing is read by scrolling it, and the
// conversation it sits in keeps its shape either way. "Show all" is for the case where a
// person wants the whole thing on screen to copy by hand, not the default.
function CodeBlock({
  code,
  language,
  children,
}: {
  code: string
  language: string
  /** The highlighted tree, when the fence named a language rehype-highlight knows. */
  children?: ReactNode
}) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  const [open, setOpen] = useState(false)
  const [overflowing, setOverflowing] = useState(false)
  const bodyRef = useRef<HTMLPreElement>(null)

  // The trailing newline is how the fence ends, not a line of the program.
  const lines = useMemo(() => code.replace(/\n$/, '').split('\n'), [code])
  const text = lines.join('\n')

  // Whether there is anything below the visible box is a measurement, not an estimate: the
  // box is sized in rem and the text in another font. A reply still streaming re-measures
  // as it grows.
  useEffect(() => {
    const body = bodyRef.current
    if (!body) return
    const measure = () => setOverflowing(body.scrollHeight > body.clientHeight + 1)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(body)
    return () => observer.disconnect()
  }, [text])

  const copy = async () => {
    if (!(await copyText(text))) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1400)
  }

  return (
    <div className="wb-code" data-open={open ? true : undefined}>
      <div className="wb-code-head">
        <span className="wb-code-lang">{language || t('workbench.code')}</span>
        <div className="wb-code-actions">
          {overflowing || open ? (
            <button
              type="button"
              className="wb-code-btn"
              aria-expanded={open}
              onClick={() => setOpen((expanded) => !expanded)}
            >
              {open ? t('workbench.collapseCode') : t('workbench.expandCode', { count: lines.length })}
            </button>
          ) : null}
          <button type="button" className="wb-code-btn" onClick={() => void copy()}>
            {copied ? <CheckIcon size={13} /> : null}
            {copied ? t('workbench.copied') : t('workbench.copyCode')}
          </button>
        </div>
      </div>
      <pre className="wb-code-body" ref={bodyRef}>
        {language === 'diff'
          ? // A diff is read by the line, and a line has to be a block to hold its tint. Built
            // here rather than left to the highlighter: its spans plus the newlines between
            // them are two blank lines' worth of `<pre>` in a row.
            lines.map((line, index) => (
              <span
                key={index}
                className="wb-diff-line"
                data-kind={line.startsWith('+') ? 'add' : line.startsWith('-') ? 'del' : undefined}
              >
                {line}
              </span>
            ))
          : (children ?? code.replace(/\n$/, ''))}
      </pre>
    </div>
  )
}

// Assistant replies are markdown because that is what models write, including the tables
// and the code — and a reply that is still being written is markdown too, half a fence at a
// time, because re-parsing the visible prefix is cheaper than two renderers.
//
// `streaming` only adds the caret, and it is a data attribute rather than an element: the
// cursor belongs at the end of the last thing written, wherever markdown ended that.
function Markdown({ text, streaming = false, charts = true }: { text: string; streaming?: boolean; charts?: boolean }) {
  const { t } = useI18n()
  const components = useMemo<Components>(
    () => ({
      // A fenced block replaces the `<pre>` rather than wrapping it: the frame, the header
      // and the fold are the block, and a `<pre>` inside a `<pre>` is not a thing.
      pre: ({ children }) => {
        const language = languageOf(children)
        const source = textOf(children)
        if (language !== 'chart') {
          return (
            <CodeBlock code={source} language={language}>
              {children}
            </CodeBlock>
          )
        }
        // Public shares have no chart data snapshots; nested fences must show only source text.
        if (!charts) return <><p className="wb-field-hint">{t('shared.chartSnapshotUnavailable')}</p>
          <CodeBlock code={source} language={language}>{children}</CodeBlock></>
        const parsed = parseChartSpec(source)
        if (parsed.ok) return <ChartBlock spec={parsed.spec} />
        // A fence still being written is half a JSON object. It is shown as code and nothing is said
        // about it: the sentence explaining what is wrong belongs to a fence somebody has finished.
        if (streaming) {
          return (
            <CodeBlock code={source} language={language}>
              {children}
            </CodeBlock>
          )
        }
        return (
          <div className="wb-chart-broken">
            <p className="wb-chart-note wb-chart-bad">
              {t('workbench.chartInvalid')} — {parsed.problem}
            </p>
            <CodeBlock code={source} language={language}>
              {children}
            </CodeBlock>
          </div>
        )
      },
      code: ({ className, children }) => (
        <code className={className ?? 'wb-code-inline'}>{children}</code>
      ),
      // Tables are the one block that can be wider than the column, so they scroll instead
      // of pushing the conversation sideways.
      table: ({ children }) => (
        <div className="wb-table-wrap">
          <table>{children}</table>
        </div>
      ),
      a: ({ href, children }) => (
        <a href={href} target="_blank" rel="noreferrer noopener">
          {children}
        </a>
      ),
      // GFM task lists arrive as disabled checkboxes with no label of their own.
      input: ({ checked }) => <input type="checkbox" checked={checked} readOnly tabIndex={-1} />,
    }),
    [streaming, charts, t],
  )

  return (
    <div className="wb-markdown" data-streaming={streaming ? true : undefined}>
      <ReactMarkdown
        remarkPlugins={[remarkSupersub, remarkGfm, remarkMarkers, remarkMath, remarkSingleTildeSubscript]}
        // KaTeX runs last on purpose: it turns `<span class="math">` into its own tree, and
        // that tree is built from the formula rather than from the page. Sanitizing after it
        // would strip the MathML it emits.
        // Highlighting runs last for the same reason KaTeX does: it writes spans with its own
        // class names, which a sanitizer in front of it would strip back to plain text.
        rehypePlugins={[
          rehypeRaw,
          [rehypeSanitize, sanitizeSchema],
          rehypeKatex,
          [rehypeHighlight, { detect: false }],
        ]}
        components={components}
      >
        {text}
      </ReactMarkdown>
    </div>
  )
}

export default memo(Markdown)
