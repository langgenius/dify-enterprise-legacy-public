import { useDebounceFn } from 'ahooks'
import { useEffect, useRef } from 'react'

type UseInfiniteScrollAnchorOptions = {
  hasMore: boolean
  isLoading: boolean
  onLoadMore: () => void
  enabled?: boolean
  wait?: number
}

/**
 * Loads the next page when a zero-height anchor at the end of a scroll
 * container comes into view. Attach `rootRef` to the scrolling element and
 * `anchorRef` to an empty node rendered after the last item.
 */
export function useInfiniteScrollAnchor({
  hasMore,
  isLoading,
  onLoadMore,
  enabled = true,
  wait = 200,
}: UseInfiniteScrollAnchorOptions) {
  const rootRef = useRef<HTMLDivElement>(null)
  const anchorRef = useRef<HTMLDivElement>(null)
  const { run: loadMore } = useDebounceFn(onLoadMore, { wait })

  useEffect(() => {
    const root = rootRef.current
    const anchor = anchorRef.current
    if (!enabled || !hasMore || isLoading || !root || !anchor)
      return

    const observer = new IntersectionObserver(([entry]) => {
      if (entry.isIntersecting)
        loadMore()
    }, {
      root,
      rootMargin: '4px',
    })
    observer.observe(anchor)
    return () => observer.disconnect()
  }, [enabled, hasMore, isLoading, loadMore])

  return {
    rootRef,
    anchorRef,
  }
}
