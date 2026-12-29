import type { ListAppRunnerLogsResponse } from '@/server/api/appdeploy/v1'
import {
  appRunnerLogPage,
  firstAppRunnerLogPage,
} from '../paging'

const bothNeighbours: ListAppRunnerLogsResponse = {
  data: [],
  nextPageToken: 'newer-rows-follow',
  previousPageToken: 'older-rows-precede',
}

const noNeighbours: ListAppRunnerLogsResponse = {
  data: [],
  nextPageToken: '',
  previousPageToken: '',
}

const secondPage = {
  pageToken: 'somewhere-in-the-middle',
  direction: 'PAGE_DIRECTION_NEWEST_FIRST',
  pageNumber: 2,
} as const

describe('appRunnerLogPage', () => {
  it('walks forward on the token the page reported', () => {
    expect(appRunnerLogPage('next', secondPage, bothNeighbours, 9)).toEqual({
      pageToken: 'newer-rows-follow',
      direction: 'PAGE_DIRECTION_NEWEST_FIRST',
      pageNumber: 3,
    })
  })

  it('walks back against the key of the row the page starts on', () => {
    expect(appRunnerLogPage('previous', secondPage, bothNeighbours, 9)).toEqual({
      pageToken: 'older-rows-precede',
      direction: 'PAGE_DIRECTION_OLDEST_FIRST',
      pageNumber: 1,
    })
  })

  // An empty token reads as an end of the window rather than as "stay", so a
  // step taken without one would land on the opposite end of the result set.
  it('stays put when the step it was asked for has no token', () => {
    expect(appRunnerLogPage('next', secondPage, noNeighbours, 9)).toEqual(secondPage)
    expect(appRunnerLogPage('previous', secondPage, noNeighbours, 9)).toEqual(secondPage)
    expect(appRunnerLogPage('next', secondPage, undefined, 9)).toEqual(secondPage)
  })

  it('reads the ends of the window from the direction alone', () => {
    expect(appRunnerLogPage('first', secondPage, bothNeighbours, 9))
      .toEqual(firstAppRunnerLogPage)
    expect(appRunnerLogPage('last', secondPage, bothNeighbours, 9)).toEqual({
      pageToken: '',
      direction: 'PAGE_DIRECTION_OLDEST_FIRST',
      pageNumber: 9,
    })
  })

  it('never reports a page number below the first', () => {
    const firstPage = {
      ...secondPage,
      pageNumber: 1,
    }
    expect(appRunnerLogPage('previous', firstPage, bothNeighbours, 0).pageNumber).toBe(1)
    expect(appRunnerLogPage('last', firstPage, bothNeighbours, 0).pageNumber).toBe(1)
  })
})
