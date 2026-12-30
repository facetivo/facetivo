export function conversationDraftKey(scope: string, id: string | null) {
  return `facetivo.chat.draft:${scope}:${id ?? 'new'}`
}

// A list can flag unfinished work without putting its contents in the title or search index.
export function hasConversationDraft(scope: string, id: string) {
  try {
    return Boolean(sessionStorage.getItem(conversationDraftKey(scope, id))?.trim())
  } catch {
    return false
  }
}
