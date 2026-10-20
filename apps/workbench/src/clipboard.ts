// Copies text and says whether it worked. Nothing is claimed that did not happen: the button
// changing to "copied" is the only feedback there is, so it has to be true.
//
// `navigator.clipboard` refuses a document that is not focused, and the old selection trick
// (`document.execCommand('copy')`) exists for that case — but it is deprecated, and the case is
// not one a person can reach: a click on the button focuses the page first. Automation that
// sees it fail is automation that clicked without focus, which is not a reader.
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}
