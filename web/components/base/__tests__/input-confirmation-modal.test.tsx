import { fireEvent, render, screen } from '@testing-library/react'
import InputConfirmationModal from '../input-confirmation-modal'

const props = {
  title: 'Delete resource',
  description: 'This action cannot be undone.',
  inputLabel: 'Type DELETE to confirm',
  confirmationValue: 'DELETE',
  cancelLabel: 'Cancel',
  confirmLabel: 'Delete',
  isOpen: true,
}

describe('InputConfirmationModal', () => {
  it('only confirms when the input matches', () => {
    const onClose = jest.fn()
    const onConfirm = jest.fn()

    render(<InputConfirmationModal {...props} onClose={onClose} onConfirm={onConfirm} />)

    expect(screen.getByText('Delete resource')).toBeInTheDocument()
    expect(screen.getByText('This action cannot be undone.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()

    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'delete' } })
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled()

    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'DELETE' } })
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

    expect(onConfirm).toHaveBeenCalledTimes(1)
  })

  it('clears the input when closed', () => {
    const onClose = jest.fn()

    render(<InputConfirmationModal {...props} onClose={onClose} onConfirm={jest.fn()} />)

    const input = screen.getByRole('textbox')
    fireEvent.change(input, { target: { value: 'DELETE' } })
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))

    expect(input).toHaveValue('')
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('prevents confirmation while loading', () => {
    const onConfirm = jest.fn()

    render(<InputConfirmationModal {...props} onClose={jest.fn()} onConfirm={onConfirm} loading />)

    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'DELETE' } })
    const confirmButton = screen.getByRole('button', { name: 'Delete' })
    fireEvent.click(confirmButton)

    expect(confirmButton).toBeDisabled()
    expect(onConfirm).not.toHaveBeenCalled()
  })
})
