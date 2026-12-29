import { act, fireEvent, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import dayjs from '@/hooks/use-dayjs'
import { MemberTableClock, MemberTime } from '../member-time'

async function createI18n(lng = 'en-US') {
  const i18n = createInstance()
  await i18n.init({
    lng,
    resources: {},
  })
  return i18n
}

test('returns a dash for missing or invalid timestamps', async () => {
  const i18n = await createI18n()
  const { container, rerender } = render(
    <I18nextProvider i18n={i18n}>
      <MemberTime timestamp={undefined} />
    </I18nextProvider>,
  )
  expect(container).toHaveTextContent('-')

  rerender(
    <I18nextProvider i18n={i18n}>
      <MemberTime timestamp="not-a-timestamp" relative />
    </I18nextProvider>,
  )
  expect(container).toHaveTextContent('-')
})

test('formats dates with a full timestamp tooltip and updates relative time on each clock tick', async () => {
  jest.useFakeTimers()
  try {
    const base = new Date('2026-11-06T12:00:00Z')
    jest.setSystemTime(base)
    const createdAt = '2026-11-01T08:30:45Z'
    const lastActiveAt = '2026-11-06T11:59:50Z'
    const i18n = await createI18n('en-US')

    render(
      <I18nextProvider i18n={i18n}>
        <MemberTableClock>
          <MemberTime timestamp={createdAt} />
          <MemberTime timestamp={lastActiveAt} relative />
        </MemberTableClock>
      </I18nextProvider>,
    )

    const createdTime = screen.getByText(dayjs(createdAt).format('YYYY-MM-DD'))
    expect(createdTime.tagName).toBe('TIME')

    fireEvent.focus(createdTime)
    expect(await screen.findByRole('tooltip')).toHaveTextContent(dayjs(createdAt).format('YYYY-MM-DD HH:mm:ss'))

    expect(screen.getByText('a few seconds ago')).toBeInTheDocument()

    act(() => {
      jest.advanceTimersByTime(60_000)
    })
    expect(screen.getByText('a minute ago')).toBeInTheDocument()
  }
  finally {
    jest.useRealTimers()
  }
})
