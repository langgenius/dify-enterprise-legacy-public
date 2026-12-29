import { fireEvent, render, screen } from '@testing-library/react'
import PasswordDisplayModal from '../password-display-modal'

describe('PasswordDisplayModal', () => {
  it('renders the supplied password details and closes', () => {
    const onClose = jest.fn()

    render(
      <PasswordDisplayModal
        title="New password"
        description="Copy this password now."
        doneLabel="Done"
        password="temporary-password"
        isOpen
        onClose={onClose}
      />,
    )

    expect(screen.getByText('New password')).toBeInTheDocument()
    expect(screen.getByText('Copy this password now.')).toBeInTheDocument()
    expect(screen.getByText('temporary-password')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Done' }))

    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
