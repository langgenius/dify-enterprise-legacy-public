import { redirect } from 'next/navigation'
import { getResourceGroupEnabled } from '@/config'

export default function UsageControlLayout({ children }: { children: React.ReactNode }) {
  if (!getResourceGroupEnabled())
    redirect('/dashboard')

  return <>{children}</>
}
