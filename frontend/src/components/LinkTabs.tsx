import { useEffect, useRef } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { cn } from '@/lib/utils'
import { pathMatches } from '@/lib/adminNav'

declare module '@tanstack/react-router' {
  interface HistoryState {
    // Set by a tab link: the next page's tab bar takes the keyboard focus.
    focusTab?: boolean
  }
}

export interface LinkTab {
  label: string
  to: string
}

/**
 * A row of links, each a page with its own address: the tab bar of an Email
 * settings page (#674) and of every page of a hub (#594). The tabs are links,
 * not role="tab" buttons: Back works between them and a notice can link
 * straight to one. Tab and Enter move through them, as through any nav.
 *
 * exact: a tab is current when the pathname is its address (aria-current
 * "page"). prefix: a page below the address counts too, so a user's page keeps
 * Users current; there it is aria-current "true", the current set rather than
 * the page itself.
 *
 * Every page renders its own Layout, so following a tab remounts the bar and
 * the browser's focus falls back to <body>. A tab link carries history state
 * `focusTab`, and the bar that mounts with it puts the focus back on its
 * current tab. Any other way into a page leaves the focus alone; Back and
 * Forward restore the entry's state, so they do the same as the click did.
 */
export function LinkTabs({ label, tabs, match = 'exact' }: {
  label: string
  tabs: LinkTab[]
  match?: 'exact' | 'prefix'
}) {
  const { location } = useRouterState()
  const pathname = location.pathname
  const current = useRef<HTMLAnchorElement>(null)
  const focusTab = location.state?.focusTab === true

  // On arrival only: the bar remounts with each page, and a later render of the
  // same page must not pull the focus back.
  useEffect(() => {
    const el = current.current
    if (!el) return
    el.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
    if (focusTab) el.focus({ preventScroll: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return (
    <div className="border-b">
      <nav aria-label={label} className="-mb-px flex gap-6 overflow-x-auto">
        {tabs.map((tab) => {
          const here = pathname === tab.to
          const within = match === 'prefix' && !here && pathMatches(pathname, tab.to)
          const isCurrent = here || within
          return (
            <Link
              key={tab.to}
              ref={isCurrent ? current : undefined}
              to={tab.to}
              state={{ focusTab: true }}
              // The router's own active rule is a prefix match, which would mark
              // Notifications current on Templates; and ?t= is not part of the tab.
              activeOptions={{ exact: true, includeSearch: false }}
              aria-current={here ? 'page' : within ? 'true' : undefined}
              className={cn(
                // 44px each way for a finger (a short label such as Tags is
                // narrower than that), the text kept at the bottom so the
                // border stays on the bar's edge.
                'flex items-end justify-center border-b-2 pb-3 text-sm font-medium whitespace-nowrap transition-colors pointer-coarse:min-h-11 pointer-coarse:min-w-11',
                isCurrent
                  ? 'border-ring text-selected-fg'
                  : 'border-transparent text-fg-faint hover:border-border-strong hover:text-fg-soft'
              )}
            >
              {tab.label}
            </Link>
          )
        })}
      </nav>
    </div>
  )
}
