export async function loadEmojiShortcodes(): Promise<Map<string, string>> {
  const { default: shortcodes } = await import('./emoji-data/shortcodes.json')
  return new Map(Object.entries(shortcodes))
}
