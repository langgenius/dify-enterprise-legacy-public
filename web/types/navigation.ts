import type { LucideIcon } from 'lucide-react'

export type NavItem = {
  title: string
  url?: string
  disabled?: boolean
  external?: boolean
  icon?: LucideIcon
  label?: string
  description?: string
  children?: NavItem[]
}
