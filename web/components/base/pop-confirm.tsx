'use client'

import * as React from 'react'
import * as PopoverPrimitive from '@radix-ui/react-popover'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { cn } from '@/lib/utils'

const PopConfirm = Popover

const PopConfirmTrigger = PopoverTrigger

const PopConfirmClose = PopoverPrimitive.Close

const PopConfirmContent = React.forwardRef<
  React.ElementRef<typeof PopoverContent>,
  React.ComponentPropsWithoutRef<typeof PopoverContent>
>(({ className, align = 'center', ...props }, ref) => (
  <PopoverContent
    ref={ref}
    align={align}
    className={cn('w-[320px] p-4', className)}
    {...props}
  />
))
PopConfirmContent.displayName = 'PopConfirmContent'

const PopConfirmHeader = ({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) => (
  <div
    className={cn('flex flex-col space-y-2 text-center sm:text-left', className)}
    {...props}
  />
)
PopConfirmHeader.displayName = 'PopConfirmHeader'

const PopConfirmFooter = ({
  className,
  ...props
}: React.HTMLAttributes<HTMLDivElement>) => (
  <div
    className={cn(
      'flex flex-col-reverse pt-4 sm:flex-row sm:justify-end sm:space-x-2',
      className,
    )}
    {...props}
  />
)
PopConfirmFooter.displayName = 'PopConfirmFooter'

const PopConfirmTitle = React.forwardRef<
  HTMLHeadingElement,
  React.HTMLAttributes<HTMLHeadingElement>
>(({ className, ...props }, ref) => (
  <h4
    ref={ref}
    className={cn('text-sm leading-none font-medium', className)}
    {...props}
  />
))
PopConfirmTitle.displayName = 'PopConfirmTitle'

const PopConfirmDescription = React.forwardRef<
  HTMLParagraphElement,
  React.HTMLAttributes<HTMLParagraphElement>
>(({ className, ...props }, ref) => (
  <p
    ref={ref}
    className={cn('text-sm text-muted-foreground', className)}
    {...props}
  />
))
PopConfirmDescription.displayName = 'PopConfirmDescription'

export {
  PopConfirm,
  PopConfirmClose,
  PopConfirmContent,
  PopConfirmDescription,
  PopConfirmFooter,
  PopConfirmHeader,
  PopConfirmTitle,
  PopConfirmTrigger,
}
