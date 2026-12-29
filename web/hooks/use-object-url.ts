import { useMemo, useSyncExternalStore } from 'react'

const subscribeToEmptyStore = () => () => {}
const getEmptySnapshot = () => undefined

const createObjectUrlStore = (blob: Blob) => {
  let url: string | undefined
  let subscribers = 0

  return {
    getSnapshot: () => url,
    subscribe: (onStoreChange: () => void) => {
      subscribers += 1
      if (subscribers === 1) {
        url = URL.createObjectURL(blob)
        onStoreChange()
      }
      return () => {
        subscribers -= 1
        if (subscribers === 0 && url) {
          URL.revokeObjectURL(url)
          url = undefined
        }
      }
    },
  }
}

export const useObjectUrl = (blob?: Blob) => {
  const store = useMemo(() => blob ? createObjectUrlStore(blob) : undefined, [blob])
  return useSyncExternalStore(
    store?.subscribe ?? subscribeToEmptyStore,
    store?.getSnapshot ?? getEmptySnapshot,
    getEmptySnapshot,
  )
}
