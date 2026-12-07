import type { FormEventHandler, ReactNode } from 'react'
import { WorkbenchBrand } from './WorkbenchBrand'

export function AccountPage({ title, onSubmit, children, cardClassName }: {
  title: string
  onSubmit?: FormEventHandler<HTMLFormElement>
  children: ReactNode
  cardClassName?: string
}) {
  const content = <>
    <div className="wb-account-brand"><WorkbenchBrand full /></div>
    <h1 className="login-title">{title}</h1>
    {children}
  </>
  const card = cardClassName ? `login-card ${cardClassName}` : 'login-card'
  return <main className="login-shell">
    {onSubmit ? <form className={card} onSubmit={onSubmit} noValidate>{content}</form> : <section className={card}>{content}</section>}
  </main>
}
