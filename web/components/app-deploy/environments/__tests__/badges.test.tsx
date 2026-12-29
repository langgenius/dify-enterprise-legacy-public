import { fireEvent, render, screen } from '@testing-library/react'
import { ModeLabel } from '../badges'

jest.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
  }),
}))

describe('ModeLabel', () => {
  it('explains shared environments on focus', async () => {
    render(<ModeLabel mode="ENVIRONMENT_MODE_SHARED" />)

    fireEvent.focus(screen.getByText('mode.ENVIRONMENT_MODE_SHARED'))

    const tooltip = await screen.findByRole('tooltip')
    expect(tooltip).toHaveTextContent('modeDescription.ENVIRONMENT_MODE_SHARED')
    expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveClass('text-wrap')
  })

  it('renders unspecified mode without an explanation', () => {
    render(<ModeLabel mode="ENVIRONMENT_MODE_UNSPECIFIED" />)

    expect(screen.getByText('mode.ENVIRONMENT_MODE_UNSPECIFIED')).not.toHaveAttribute('tabindex')
    expect(screen.queryByText('modeDescription.ENVIRONMENT_MODE_UNSPECIFIED')).not.toBeInTheDocument()
  })
})
