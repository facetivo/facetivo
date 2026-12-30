import type { ReactNode } from 'react'
import { WorkbenchBrand } from './WorkbenchBrand'

/** Consent reviews need the full width of the window for workspace permissions. */
export function AccountPage({ title, children, cardClassName }: {
  title: string
  children: ReactNode
  cardClassName: string
}) {
  return <main className="login-shell">
    <section className={`login-card ${cardClassName}`}>
      <div className="wb-account-brand"><WorkbenchBrand full /></div>
      <h1 className="login-title">{title}</h1>
      {children}
    </section>
  </main>
}
