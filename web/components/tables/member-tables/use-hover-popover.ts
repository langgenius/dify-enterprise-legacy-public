import type { FocusEvent, MouseEvent, PointerEvent, RefObject } from 'react'
import { useCallback, useEffect, useRef, useState } from 'react'

type FocusableElement = HTMLElement & { disabled?: boolean }

type UseHoverPopoverOptions = {
  openDelay?: number
  closeDelay?: number
  openOnFocusVisible?: boolean
  contentRef?: RefObject<HTMLElement | null>
}

function isElementFocusVisible(element: HTMLElement, pointerDown: boolean): boolean {
  if (pointerDown)
    return false
  try {
    return element.matches(':focus-visible')
  }
  catch {
    return true
  }
}

export function useHoverPopover(
  initialFocusRef?: RefObject<FocusableElement | null>,
  options?: UseHoverPopoverOptions,
) {
  const openDelay = options?.openDelay ?? 0
  const closeDelay = options?.closeDelay ?? 160
  const openOnFocusVisible = options?.openOnFocusVisible ?? false
  const contentRef = options?.contentRef

  const [open, setOpen] = useState(false)
  const [focusIntent, setFocusIntent] = useState(false)
  const isOpenRef = useRef(false)
  const pinned = useRef(false)
  const restoreFocusOnClose = useRef(false)
  const suppressNextFocusOpen = useRef(false)
  const pointerDownOnTrigger = useRef(false)
  const triggerEl = useRef<HTMLElement | null>(null)
  const openTimer = useRef<number>(undefined)
  const closeTimer = useRef<number>(undefined)

  useEffect(() => () => {
    isOpenRef.current = false
    window.clearTimeout(openTimer.current)
    window.clearTimeout(closeTimer.current)
  }, [])

  const updateOpen = useCallback((next: boolean) => {
    isOpenRef.current = next
    setOpen(next)
  }, [])

  const cancelHoverOpen = useCallback(() => {
    window.clearTimeout(openTimer.current)
  }, [])

  const cancelHoverClose = useCallback(() => {
    window.clearTimeout(closeTimer.current)
  }, [])

  const focusInitialTarget = useCallback(() => {
    const target = initialFocusRef?.current
    if (target && !target.disabled) {
      target.focus()
      return true
    }
    return false
  }, [initialFocusRef])

  const schedulePreviewOpen = useCallback(() => {
    cancelHoverClose()
    if (open)
      return
    cancelHoverOpen()
    const doOpen = () => {
      if (!pinned.current) {
        restoreFocusOnClose.current = false
        setFocusIntent(false)
      }
      updateOpen(true)
    }
    if (openDelay > 0)
      openTimer.current = window.setTimeout(doOpen, openDelay)
    else
      doOpen()
  }, [cancelHoverClose, cancelHoverOpen, open, openDelay, updateOpen])

  function openOnHover(event: PointerEvent<HTMLElement>) {
    triggerEl.current = event.currentTarget
    if (event.pointerType === 'touch')
      return
    schedulePreviewOpen()
  }

  function closeOnHover() {
    cancelHoverOpen()
    cancelHoverClose()
    if (!pinned.current)
      closeTimer.current = window.setTimeout(() => updateOpen(false), closeDelay)
  }

  function onTriggerPointerDown(event: PointerEvent<HTMLElement>) {
    triggerEl.current = event.currentTarget
    pointerDownOnTrigger.current = true
  }

  function onTriggerFocus(event: FocusEvent<HTMLElement>) {
    triggerEl.current = event.currentTarget
    const wasPointer = pointerDownOnTrigger.current
    pointerDownOnTrigger.current = false
    if (!openOnFocusVisible)
      return
    if (suppressNextFocusOpen.current) {
      suppressNextFocusOpen.current = false
      return
    }
    if (isElementFocusVisible(event.currentTarget, wasPointer))
      schedulePreviewOpen()
  }

  function onTriggerBlur() {
    pointerDownOnTrigger.current = false
    if (!openOnFocusVisible)
      return
    cancelHoverOpen()
    if (!pinned.current) {
      cancelHoverClose()
      updateOpen(false)
    }
  }

  const onOpenChange = useCallback((next: boolean) => {
    cancelHoverOpen()
    cancelHoverClose()
    if (next) {
      pinned.current = true
      restoreFocusOnClose.current = true
      setFocusIntent(true)
    }
    else {
      if (restoreFocusOnClose.current)
        suppressNextFocusOpen.current = true
      pinned.current = false
      setFocusIntent(false)
    }
    updateOpen(next)
  }, [cancelHoverOpen, cancelHoverClose, updateOpen])

  function onTriggerClick(event: MouseEvent<HTMLElement>) {
    triggerEl.current = event.currentTarget
    cancelHoverOpen()
    if (!pinned.current && (open || contentRef?.current)) {
      event.preventDefault()
      onOpenChange(true)
      if (!focusInitialTarget())
        contentRef?.current?.focus({ preventScroll: true })
    }
  }

  function onInteractOutside(event: Event) {
    const target = event.target
    if (target instanceof Node && triggerEl.current?.contains(target))
      event.preventDefault()
  }

  function onOpenAutoFocus(event: Event) {
    if (!pinned.current) {
      event.preventDefault()
      return
    }
    if (focusInitialTarget())
      event.preventDefault()
  }

  function onCloseAutoFocus(event: Event) {
    if (!restoreFocusOnClose.current)
      event.preventDefault()
    else
      suppressNextFocusOpen.current = true
    restoreFocusOnClose.current = false
  }

  const requestContentFocus = useCallback(() => {
    if (!isOpenRef.current)
      return false
    pinned.current = true
    restoreFocusOnClose.current = true
    setFocusIntent(true)
    return true
  }, [])

  const clearFocusIntent = useCallback(() => {
    setFocusIntent(false)
  }, [])

  return {
    open,
    focusIntent,
    requestContentFocus,
    clearFocusIntent,
    onOpenChange,
    triggerProps: {
      onPointerDown: onTriggerPointerDown,
      onPointerEnter: openOnHover,
      onPointerLeave: closeOnHover,
      onFocus: onTriggerFocus,
      onBlur: onTriggerBlur,
      onClick: onTriggerClick,
    },
    contentProps: {
      onPointerEnter: cancelHoverClose,
      onPointerLeave: closeOnHover,
      onInteractOutside,
      onOpenAutoFocus,
      onCloseAutoFocus,
    },
  }
}
