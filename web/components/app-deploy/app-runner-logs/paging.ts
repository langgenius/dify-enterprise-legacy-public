import type { CursorPage } from '@/components/base/standard-table'
import type {
  ListAppRunnerLogsResponse,
  PageDirection,
} from '@/server/api/appdeploy/v1'

export type AppRunnerLogPage = {
  pageToken: string
  direction: PageDirection
  pageNumber: number
}

// An empty token reads from an end of the window rather than from a row, so the
// direction alone decides which end: newest first is the first page, oldest
// first is the last one.
export const firstAppRunnerLogPage: AppRunnerLogPage = {
  pageToken: '',
  direction: 'PAGE_DIRECTION_NEWEST_FIRST',
  pageNumber: 1,
}

// Both neighbours of the current page arrive with it, which is why stepping
// needs no stack of visited cursors -- only the page number is carried, and
// only because the server has no reason to count.
export function appRunnerLogPage(
  target: CursorPage,
  current: AppRunnerLogPage,
  response: ListAppRunnerLogsResponse | undefined,
  pageCount: number,
): AppRunnerLogPage {
  switch (target) {
    // A step needs the token for the row it steps from. Without one there is no
    // neighbour to move to, and an empty token would not mean "stay" -- it reads
    // as an end of the window, so stepping would jump to the opposite end.
    case 'previous':
      if (!response?.previousPageToken)
        return current
      return {
        pageToken: response.previousPageToken,
        direction: 'PAGE_DIRECTION_OLDEST_FIRST',
        pageNumber: Math.max(1, current.pageNumber - 1),
      }
    case 'next':
      if (!response?.nextPageToken)
        return current
      return {
        pageToken: response.nextPageToken,
        direction: 'PAGE_DIRECTION_NEWEST_FIRST',
        pageNumber: current.pageNumber + 1,
      }
    case 'last':
      return {
        pageToken: '',
        direction: 'PAGE_DIRECTION_OLDEST_FIRST',
        pageNumber: Math.max(1, pageCount),
      }
    default:
      return firstAppRunnerLogPage
  }
}
