import { Avatar, AvatarFallback, AvatarImage } from '@/components/ui/avatar'
import { useGetPluginIcon } from '@/services/credentials'
import type { ListInstalledPluginItem } from '@/server/api/plugin_manager'
import type { FC } from 'react'
import { memo } from 'react'
import { cn } from '@/lib/utils'
import type { AvatarProps } from '@radix-ui/react-avatar'
import { useObjectUrl } from '@/hooks/use-object-url'

type PluginAvatarProps = {
  plugin: Pick<ListInstalledPluginItem, 'name' | 'icon'>
} & AvatarProps
const PluginAvatar: FC<PluginAvatarProps> = ({ plugin, ...props }) => {
  const { data: icon } = useGetPluginIcon(plugin.icon)
  const srcUrl = useObjectUrl(icon)
  return <Avatar className={cn('h-6 w-6', props.className)}>
    <AvatarImage src={srcUrl} alt={plugin.name} />
    <AvatarFallback className="text-xs">{plugin.name?.[0]}</AvatarFallback>
  </Avatar>
}

export default memo(PluginAvatar)
