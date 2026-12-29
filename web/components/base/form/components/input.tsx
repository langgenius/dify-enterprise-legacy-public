import * as React from 'react'

import { cn } from '@/lib/utils'
import { EyeIcon, EyeOffIcon } from 'lucide-react'

const Input = React.forwardRef<HTMLInputElement, React.ComponentProps<'input'>>(
  ({ className, type, ...props }, ref) => {
    const [showPassword, setShowPassword] = React.useState(false)

    const inputType = showPassword ? 'text' : type
    return (
      <div className="relative">
        <input
          type={inputType}
          className={cn(
            'flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-base shadow-xs transition-colors file:border-0 file:bg-transparent file:system-sm file:font-medium file:text-foreground placeholder:text-muted-foreground focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-hidden disabled:cursor-not-allowed disabled:opacity-50 md:system-sm',
            className,
          )}
          ref={ref}
          {...props}
        />
        {type === 'password' && <div className="absolute top-1/2 right-3 -translate-y-1/2">
          {showPassword && <EyeIcon className='h-4 w-4 cursor-pointer text-muted-foreground/45'
            onClick={() => setShowPassword(prev => !prev)}
          />}
          {!showPassword && <EyeOffIcon className='h-4 w-4 cursor-pointer text-muted-foreground/45'
            onClick={() => setShowPassword(prev => !prev)}
          />}
        </div>}
      </div>
    )
  },
)
Input.displayName = 'Input'

export default Input
