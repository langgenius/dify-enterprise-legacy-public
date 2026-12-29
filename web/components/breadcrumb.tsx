import { ChevronRightIcon } from '@radix-ui/react-icons'
import Link from 'next/link'
import React from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'

type BreadCrumbType = {
  title: string
  link: string
  translate?: boolean
}

type BreadCrumbPropsType = {
  items: BreadCrumbType[]
}

export default function BreadCrumb({ items }: BreadCrumbPropsType) {
  const { t } = useTranslation()
  const translateTitle = (title: string) => {
    const breadcrumbKey = `breadcrumb.${title}`
    const translatedTitle = t(breadcrumbKey, { ns: 'dashboard' })
    return translatedTitle === breadcrumbKey
      ? t(`menus.${title}`, { ns: 'dashboard' })
      : translatedTitle
  }

  return (
    <div className="mb-4 flex items-center space-x-1 system-sm text-muted-foreground">
      <span>{t('dashboard', { ns: 'dashboard' })}</span>
      {items?.map((item: BreadCrumbType, index: number) => (
        <React.Fragment key={item.title}>
          <ChevronRightIcon className="h-4 w-4" />
          <Link
            href={item.link}
            prefetch={false}
            className={cn(
              'font-medium',
              index === items.length - 1
                ? 'pointer-events-none text-foreground'
                : 'text-muted-foreground',
            )}
          >
            {item.translate === false
              ? item.title
              : translateTitle(item.title)}
          </Link>
        </React.Fragment>
      ))}
    </div>
  )
}
