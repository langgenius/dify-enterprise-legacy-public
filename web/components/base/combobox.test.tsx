import { act, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import Combobox from './combobox'

it.each([false, true])('loads the next page with a portal (reopened: %s)', (reopen) => {
  const callbacks = new Map<Element, IntersectionObserverCallback>()
  const originalObserver = globalThis.IntersectionObserver
  globalThis.IntersectionObserver = class {
    targets = new Set<Element>()
    constructor(private callback: IntersectionObserverCallback) {}
    observe(target: Element) {
      this.targets.add(target)
      callbacks.set(target, this.callback)
    }

    unobserve(target: Element) {
      callbacks.delete(target)
    }

    disconnect() {
      this.targets.forEach(target => callbacks.delete(target))
    }
  } as unknown as typeof IntersectionObserver
  const originalScrollIntoView = Element.prototype.scrollIntoView
  Element.prototype.scrollIntoView = jest.fn()

  function Workspaces() {
    const [count, setCount] = useState(20)
    return <Combobox
      options={Array.from({ length: count }, (_, i) => ({
        value: `${i + 1}`,
        label: `Workspace ${i + 1}`,
      }))}
      value=""
      placeholder="Workspace"
      hasMore={count < 24}
      onLoadMore={() => setCount(24)}
      onChange={() => {}}
    />
  }

  const view = render(<Workspaces />)
  try {
    fireEvent.click(screen.getByRole('combobox'))
    expect(screen.getAllByRole('option')).toHaveLength(20)
    if (reopen) {
      fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' })
      fireEvent.click(screen.getByRole('combobox'))
    }
    const anchor = screen.getByRole('listbox').querySelector('.h-px')!
    act(() => {
      callbacks.get(anchor)?.([{
        target: anchor,
        isIntersecting: true,
      } as IntersectionObserverEntry], {} as IntersectionObserver)
    })
    expect(screen.getAllByRole('option')).toHaveLength(24)
  }
  finally {
    view.unmount()
    globalThis.IntersectionObserver = originalObserver
    Element.prototype.scrollIntoView = originalScrollIntoView
  }
})
