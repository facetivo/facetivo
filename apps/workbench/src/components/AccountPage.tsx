import type { FormEventHandler, ReactNode } from 'react'
import { WorkbenchBrand } from './WorkbenchBrand'

export function AccountPage({ title, onSubmit, children }: {
  title: string
  onSubmit?: FormEventHandler<HTMLFormElement>
  children: ReactNode
}) {
  const content = <>
    <div className="wb-account-brand"><WorkbenchBrand full /></div>
    <h1 className="login-title">{title}</h1>
    {children}
  </>
  return <main className="login-shell">
    {onSubmit ? <form className="login-card" onSubmit={onSubmit} noValidate>{content}</form> : <section className="login-card">{content}</section>}
  </main>
}
