export class AuthorizationPopupBlocked extends Error {}

export function requestExternalAuthorization(start: () => Promise<{ url: string }>): Promise<boolean> {
  const popup = window.open('', '_blank', 'popup,width=540,height=700')
  if (!popup) return Promise.reject(new AuthorizationPopupBlocked())
  // Sever the opener before navigation so an external page cannot replace the conversation.
  popup.opener = null
  return start().then(({ url }) => {
    if (popup.closed) return false
    const destination = new URL(url)
    if (!['http:', 'https:'].includes(destination.protocol) || destination.username || destination.password) {
      throw new Error('Invalid authorization destination')
    }
    popup.location.replace(destination.href)
    return new Promise<boolean>((resolve) => {
      const watch = window.setInterval(() => {
        if (!popup.closed) return
        window.clearInterval(watch)
        resolve(true)
      }, 250)
    })
  }).catch((error: unknown) => {
    popup.close()
    throw error
  })
}
