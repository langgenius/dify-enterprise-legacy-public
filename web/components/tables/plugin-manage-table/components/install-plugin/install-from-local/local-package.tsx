'use client'
import PluginAvatar from '@/components/base/plugin-avatar'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import type { FC } from 'react'
import type { PluginFromLocal } from '@/types/common'
import { useGetLanguage } from '@/context/i18n'
import { cn } from '@/lib/utils'

type LocalPackageProps = {
  packageInfo: PluginFromLocal
  className?: string
}

const LocalPackage: FC<LocalPackageProps> = ({ packageInfo, className }) => {
  const lang = useGetLanguage()
  const { icon, name, version, author, description, category, label } = packageInfo

  return (
    <Card className={cn(className, 'relative')}>
      <div className='absolute top-0 right-0 rounded-bl-md bg-gray-100 px-2 py-1 text-xs text-muted-foreground uppercase'>{category}</div>
      <CardHeader className='p-4'>
        <div className="flex items-start gap-4">
          <PluginAvatar className="h-12 w-12 shrink-0 rounded-md" plugin={{
            name,
            icon,
          }} />
          <div className="flex flex-1 flex-col gap-2">
            <div className="flex items-center gap-2">
              <CardTitle>{label[lang] ?? label.en_US}</CardTitle>
              <Badge variant="outline" className="text-xs uppercase">
                {version}
              </Badge>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <CardDescription className="text-xs">
                {author}/{name}
              </CardDescription>
            </div>
          </div>
        </div>
      </CardHeader>
      {description && (
        <CardContent className='p-4 pt-0'>
          <p className="text-sm text-muted-foreground">{description[lang] ?? description.en_US}</p>
        </CardContent>
      )}
    </Card>
  )
}

export default LocalPackage
