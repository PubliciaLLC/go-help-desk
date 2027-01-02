import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { paintPng } from './exportImage'

// A downloaded chart: 2x unless a side would pass 16384 px, and a data: URL of
// at most 2 MiB, painted again at 1x before it is given up on.

const MAX_URL = 2 * 1024 * 1024
const png = (length: number) => 'data:image/png;base64,'.padEnd(length, 'A')
let painted: [number, number][]

// lengthAt answers how long the URL of a canvas of this width is.
function canvas(lengthAt: (width: number) => number) {
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ scale: vi.fn(), fillRect: vi.fn() } as never)
  vi.spyOn(HTMLCanvasElement.prototype, 'toDataURL').mockImplementation(function (this: HTMLCanvasElement) {
    painted.push([this.width, this.height])
    return png(lengthAt(this.width))
  })
}

beforeEach(() => {
  painted = []
  Object.defineProperty(document, 'fonts', { configurable: true, value: { ready: Promise.resolve() } })
})
afterEach(() => vi.restoreAllMocks())

const paint = (w: number, h: number) => paintPng([], w, h, '#fff')

describe('paintPng size limits', () => {
  it.each([
    ['both sides fit at 2x', 8192, 8192, [16384, 16384]],
    ['too wide for 2x', 8193, 100, [8193, 100]],
    ['too tall for 2x', 100, 8193, [100, 8193]],
  ])('%s', async (_name, w, h, size) => {
    canvas(() => 100)
    await paint(w, h)
    expect(painted).toEqual([size])
  })

  it('keeps 2x at exactly 2 MiB', async () => {
    canvas(() => MAX_URL)
    await paint(10, 10)
    expect(painted).toEqual([[20, 20]])
  })

  it('paints again at 1x when over, and gives that', async () => {
    canvas((width) => (width === 20 ? MAX_URL + 1 : MAX_URL))
    expect(await paint(10, 10)).toHaveLength(MAX_URL)
    expect(painted).toEqual([[20, 20], [10, 10]])
  })

  it('refuses one still over at 1x', async () => {
    canvas(() => MAX_URL + 1)
    await expect(paint(10, 10)).rejects.toThrow('the image is too large to download')
  })
})
