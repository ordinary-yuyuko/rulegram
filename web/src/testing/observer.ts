import { vi } from 'vitest'

type Callback = (entries: { isIntersecting: boolean; target: Element }[]) => void

export function installObserver() {
  const observers = new Set<{ cb: Callback; els: Set<Element> }>()
  class FakeObserver {
    private rec: { cb: Callback; els: Set<Element> }
    constructor(cb: Callback) {
      this.rec = { cb, els: new Set() }
      observers.add(this.rec)
    }
    observe(el: Element) {
      this.rec.els.add(el)
    }
    unobserve(el: Element) {
      this.rec.els.delete(el)
    }
    disconnect() {
      observers.delete(this.rec)
    }
  }
  vi.stubGlobal('IntersectionObserver', FakeObserver)
  return {
    count: () => observers.size,
    intersect(isIntersecting = true, el?: Element) {
      for (const o of [...observers]) {
        for (const target of o.els) {
          if (!el || el === target) o.cb([{ isIntersecting, target }])
        }
      }
    },
  }
}
