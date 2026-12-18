import { useEffect } from 'react'

// The id the address's fragment names, once the page says its rows are there
// (ready), and '' until then or when there is none. A row whose id it is marks
// itself; the row is scrolled into view.
//
// The browser looks for a fragment's element once, when it navigates, and the
// rows of a list arrive after a fetch, so it finds nothing. Nor does :target
// help: a client-side navigation does not update it. This is the page doing
// what the browser would have done had the rows been there.
export function useLinkedRow(ready: boolean): string {
  let linked = ''
  if (ready) {
    try {
      linked = decodeURIComponent(window.location.hash.replace(/^#/, ''))
    } catch {
      // a fragment that is not valid percent-encoding names nothing
    }
  }
  useEffect(() => {
    if (linked) document.getElementById(linked)?.scrollIntoView?.({ block: 'center' })
  }, [linked])
  return linked
}
