import type {ReactNode} from 'react'
import {Popover as RadixPopover} from 'radix-ui'
import {cn} from '../lib/cn'

export interface PopoverProps {
  open?: boolean
  onOpenChange?: (open: boolean) => void
  trigger: ReactNode
  children: ReactNode
  align?: 'start' | 'center' | 'end'
  side?: 'top' | 'right' | 'bottom' | 'left'
  sideOffset?: number
  className?: string
  modal?: boolean
}

/** 薄封装 radix-ui Popover：强制经 document.body Portal 渲染（语义 --z-floating），避开 Grid 面板裁切。 */
export function Popover({
  open,
  onOpenChange,
  trigger,
  children,
  align = 'start',
  side = 'bottom',
  sideOffset = 6,
  className,
  modal = false,
}: PopoverProps) {
  return (
    <RadixPopover.Root open={open} onOpenChange={onOpenChange} modal={modal}>
      <RadixPopover.Trigger asChild>{trigger}</RadixPopover.Trigger>
      <RadixPopover.Portal>
        <RadixPopover.Content
          align={align}
          side={side}
          sideOffset={sideOffset}
          collisionPadding={10}
          className={cn(
            'z-(--z-floating) rounded-panel border border-line bg-float p-3 text-fg shadow-float outline-none anim-menu',
            className,
          )}
        >
          {children}
        </RadixPopover.Content>
      </RadixPopover.Portal>
    </RadixPopover.Root>
  )
}
