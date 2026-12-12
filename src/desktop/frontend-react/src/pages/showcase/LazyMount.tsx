import {useEffect, useRef, useState, type ReactNode} from 'react'

/** 首屏以下较重图表样板按需挂载，避免单页同时初始化过多图表实例。 */
export function LazyMount({
  minHeight = 220,
  placeholder = '滚动至附近后加载示例…',
  children,
}: {
  minHeight?: number
  placeholder?: string
  children: ReactNode
}) {
  const hostRef = useRef<HTMLDivElement>(null)
  const [mounted, setMounted] = useState(() => typeof IntersectionObserver === 'undefined')

  useEffect(() => {
    if (mounted) return
    const el = hostRef.current
    if (!el || typeof IntersectionObserver === 'undefined') {
      setMounted(true)
      return
    }
    let cancelled = false
    const mountNow = () => {
      if (!cancelled) setMounted(true)
    }
    const observer = new IntersectionObserver(
      entries => {
        if (entries.some(e => e.isIntersecting)) {
          mountNow()
          observer.disconnect()
        }
      },
      {rootMargin: '320px 0px'},
    )
    observer.observe(el)
    const hasIdle = typeof window.requestIdleCallback === 'function'
    const idleId = hasIdle
      ? window.requestIdleCallback(mountNow, {timeout: 450})
      : window.setTimeout(mountNow, 300)
    return () => {
      cancelled = true
      observer.disconnect()
      if (hasIdle && typeof window.cancelIdleCallback === 'function') window.cancelIdleCallback(idleId)
      else window.clearTimeout(idleId)
    }
  }, [mounted])

  if (mounted) return <>{children}</>
  return (
    <div
      ref={hostRef}
      style={{minHeight}}
      className="flex items-center justify-center rounded-ctl bg-tile text-[12px] text-faint"
    >
      {placeholder}
    </div>
  )
}
