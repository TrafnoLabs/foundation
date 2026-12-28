// Where a sheet's rows or columns stand on the screen: each one's start and
// size in pixels, one hidden taking none, and the first few staying put.

export class Axis {
  readonly starts: Float64Array // one more than there are: the last is the end
  readonly count: number
  readonly frozen: number

  constructor(count: number, size: (i: number) => number, frozen = 0) {
    this.count = count
    this.frozen = Math.min(frozen, count)
    this.starts = new Float64Array(count + 1)
    for (let i = 0; i < count; i++) this.starts[i + 1] = this.starts[i] + size(i)
  }

  get total(): number {
    return this.starts[this.count]
  }

  get frozenSize(): number {
    return this.starts[this.frozen]
  }

  size(i: number): number {
    return this.starts[i + 1] - this.starts[i]
  }

  // The one at so many pixels from the start, the last when past the end
  at(px: number): number {
    let [low, high] = [0, this.count - 1]
    while (low < high) {
      const mid = (low + high) >> 1
      if (this.starts[mid + 1] <= px) low = mid + 1
      else high = mid
    }
    return low
  }

  // Where one starts on a screen scrolled so far
  place(i: number, scroll: number): number {
    return i < this.frozen ? this.starts[i] : this.starts[i] - scroll
  }

  // The one under a pixel of the screen
  under(px: number, scroll: number): number {
    return px < this.frozenSize ? this.at(px) : this.at(px + scroll)
  }

  // Those seen past the frozen ones on a screen of so many pixels
  seen(scroll: number, view: number): [number, number] {
    const first = Math.max(this.frozen, this.at(scroll + this.frozenSize))
    return [first, this.at(Math.max(scroll + this.frozenSize, scroll + view - 1))]
  }

  // The scroll that shows one whole, as near to now as can be
  reveal(i: number, scroll: number, view: number): number {
    if (i < this.frozen) return scroll
    const [from, to] = [this.starts[i], this.starts[i + 1]]
    if (from - scroll < this.frozenSize) return from - this.frozenSize
    if (to - scroll > view) return Math.min(to - view, from - this.frozenSize)
    return scroll
  }

  // The next one that is not hidden, or from itself when there is none
  step(from: number, by: 1 | -1): number {
    for (let i = from + by; i >= 0 && i < this.count; i += by) if (this.size(i) > 0) return i
    return from
  }

  // One that is not hidden, at i or as near after it, else before
  shown(i: number): number {
    i = Math.max(0, Math.min(i, this.count - 1))
    if (this.size(i) > 0) return i
    const next = this.step(i, 1)
    return next === i ? this.step(i, -1) : next
  }
}
