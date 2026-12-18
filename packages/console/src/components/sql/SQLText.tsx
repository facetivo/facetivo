import { Fragment } from 'react'

/** Let long identifiers wrap at a separator without changing the text users copy. */
export function SQLText({ children }: { children: string }) {
  return children.split(/(?<=[_.])/).map((part, index) =>
    <Fragment key={index}>{index > 0 && <wbr />}{part}</Fragment>)
}
