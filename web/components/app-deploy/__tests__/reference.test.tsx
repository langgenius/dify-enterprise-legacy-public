import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Reference } from '../reference'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => ({
      copy: 'Copy',
      copied: 'Copied',
    }[key] ?? key),
  }),
}))

afterEach(() => jest.restoreAllMocks())

describe('Reference', () => {
  it('copies the ID without activating the surrounding row', async () => {
    const user = userEvent.setup()
    const writeText = jest.spyOn(navigator.clipboard, 'writeText')
    const onRowClick = jest.fn()
    render(
      <table>
        <tbody>
          <tr onClick={onRowClick}>
            <td><Reference name="Support" id="workspace-1" unavailableLabel="Unavailable" truncate /></td>
          </tr>
        </tbody>
      </table>,
    )

    await user.hover(screen.getByText('Support'))
    await user.click(await screen.findByRole('button', { name: 'Copy' }))

    expect(writeText).toHaveBeenCalledWith('workspace-1')
    expect(onRowClick).not.toHaveBeenCalled()
  })
})
