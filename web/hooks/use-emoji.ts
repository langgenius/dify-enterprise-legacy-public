import { queryOptions, useQuery } from '@tanstack/react-query'
import { loadEmojiShortcodes } from '@/lib/emoji'

const emojiQueryOptions = queryOptions({
  queryKey: ['emoji-shortcodes', 'iamcal'],
  staleTime: Infinity,
  gcTime: Infinity,
  queryFn: loadEmojiShortcodes,
})

export function useEmoji(value?: string): string | undefined {
  const id = value?.replace(/^:|:$/g, '') ?? ''
  const isShortcode = /^[\w+-]+$/.test(id)
  const { data } = useQuery({
    ...emojiQueryOptions,
    enabled: isShortcode,
  })
  if (!isShortcode) return value
  return data?.get(id)
}
