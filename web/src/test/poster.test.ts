import { cleanup, fireEvent, render } from '@testing-library/svelte'
import { afterEach, describe, expect, it } from 'vitest'
import Poster from '$components/Poster.svelte'

afterEach(() => {
  cleanup()
})

describe('poster', () => {
  it('fades the image in on load and falls back to the initial on error', async () => {
    const { container } = render(Poster, { src: '/poster.jpg', name: 'Some Show' })
    const image = container.querySelector('img')
    expect(image).toBeTruthy()
    expect(image?.className).toContain('opacity-0')

    await fireEvent.load(image!)
    expect(image?.className).not.toContain('opacity-0')

    await fireEvent.error(image!)
    expect(container.querySelector('img')).toBeNull()
    expect(container.textContent).toContain('S')
  })

  it('resets the hidden state when the source changes', async () => {
    const { container, rerender } = render(Poster, { src: '/a.jpg', name: 'Some Show' })
    await fireEvent.error(container.querySelector('img')!)
    expect(container.querySelector('img')).toBeNull()

    await rerender({ src: '/b.jpg' })
    const next = container.querySelector('img')
    expect(next?.getAttribute('src')).toBe('/b.jpg')
    expect(next?.className).toContain('opacity-0')
  })
})
