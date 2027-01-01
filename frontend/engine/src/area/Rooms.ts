import * as THREE from 'three/webgpu'
import { blockers, box, flush, lights, material, palette } from './Parts.ts'

// What stands in the rooms of a shop, a tavern, a ship or a study, beside a
// farmhouse's: cells of 2 m, the wall at the model's north (-z) for the pieces
// that stand against one.

type Rand = () => number
const pick = <T>(rand: Rand, of: readonly T[]): T => of[Math.floor(rand() * of.length)]

function candle(g: THREE.Group, x: number, y: number, z: number, h = 0.22, lit = true): void {
  g.add(box(0.07, h, 0.07, palette.milk, x, y, z))
  if (lit) g.add(box(0.05, 0.08, 0.05, palette.fire, x, y + h, z, 2.6))
}

function drum(r: number, h: number, color: number, x: number, y: number, z: number, sides = 8): THREE.Mesh {
  const m = new THREE.Mesh(new THREE.CylinderGeometry(r, r, h, sides), material(color))
  m.position.set(x, y + h / 2, z)
  m.castShadow = true
  return m
}

// The model of a room's piece, or false when it is none
export function roomModel(g: THREE.Group, model: string, W: number, D: number, rand: Rand): boolean {
  const back = -D / 2
  switch (model) {
    case 'counter': {
      // a shop's counter, with scales and what is sold
      g.add(box(W - 0.3, 0.95, 0.7, palette.plankDark, 0, 0, 0), box(W - 0.1, 0.08, 0.9, palette.wood, 0, 0.95, 0))
      g.add(box(0.06, 0.4, 0.06, palette.iron, -W / 2 + 0.7, 1.03, 0), box(0.6, 0.04, 0.06, palette.iron, -W / 2 + 0.7, 1.4, 0), box(0.22, 0.03, 0.22, palette.barley, -W / 2 + 0.45, 1.22, 0), box(0.22, 0.03, 0.22, palette.barley, -W / 2 + 0.95, 1.26, 0))
      for (let i = 0; i < 4; i++) g.add(box(0.2, 0.12 + rand() * 0.16, 0.2, pick(rand, [palette.crock, palette.awning, palette.awningBlue, palette.barley, palette.milk]), 0.1 + i * 0.36, 1.03, -0.1 + (i % 2) * 0.25))
      blockers(g, [[-W / 2 + 0.1, -0.45, W / 2 - 0.1, 0.45]])
      break
    }
    case 'candles': {
      // shelves of candles, some of them lit, and bells hung under
      g.add(box(W - 0.3, 2.1, 0.12, palette.plankDark, 0, 0, back + 0.1))
      for (const y of [0.7, 1.25, 1.8]) {
        g.add(box(W - 0.3, 0.05, 0.4, palette.wood, 0, y, back + 0.28))
        for (let i = 0; i < 5; i++) {
          const x = -W / 2 + 0.35 + i * ((W - 0.7) / 4)
          g.add(box(0.09, 0.18 + rand() * 0.2, 0.09, pick(rand, [palette.milk, palette.milk, palette.awning, palette.barley, palette.leafDark]), x, y + 0.05, back + 0.3))
          if ((i + Math.round(y * 4)) % 3 === 0) g.add(box(0.05, 0.08, 0.05, palette.fire, x, y + 0.42, back + 0.3, 2.6))
        }
      }
      for (const x of [-0.5, 0, 0.5]) g.add(flush(box(0.02, 0.2, 0.02, palette.beam, x, 0.45, back + 0.3)), box(0.14, 0.16, 0.14, palette.barley, x, 0.3, back + 0.3))
      blockers(g, [[-W / 2 + 0.15, back, W / 2 - 0.15, back + 0.5]])
      lights(g, [[0, 1.6, back + 0.7]])
      break
    }
    case 'cards': {
      // a small table under a cloth, cards laid out on it by a candle
      g.add(drum(0.62, 0.72, palette.cloth, 0, 0, 0, 9), drum(0.68, 0.04, palette.awningBlue, 0, 0.72, 0, 9))
      for (let i = 0; i < 5; i++) {
        const c = box(0.16, 0.012, 0.25, i === 2 ? palette.barley : palette.milk, -0.36 + i * 0.18, 0.765, 0.12 - Math.abs(i - 2) * 0.05)
        c.rotation.y = (i - 2) * 0.12
        g.add(c)
      }
      g.add(box(0.2, 0.05, 0.3, palette.awning, 0.3, 0.765, -0.28), drum(0.1, 0.04, palette.iron, -0.3, 0.76, -0.3, 6))
      candle(g, -0.3, 0.8, -0.3, 0.2)
      for (const x of [-1, 1]) g.add(box(0.36, 0.42, 0.36, palette.plankDark, x * 0.05, 0, x * 0.88))
      blockers(g, [[-0.65, -0.65, 0.65, 0.65]])
      lights(g, [[-0.3, 1.1, -0.3]])
      break
    }
    case 'chest':
      g.add(box(1.1, 0.55, 0.65, palette.timber, 0, 0, 0), box(1.14, 0.22, 0.69, palette.plankDark, 0, 0.55, 0), box(0.14, 0.2, 0.05, palette.iron, 0, 0.42, 0.34))
      for (const x of [-0.42, 0.42]) g.add(flush(box(0.08, 0.79, 0.71, palette.iron, x, 0, 0)))
      blockers(g, [[-0.6, -0.4, 0.6, 0.4]])
      break
    case 'bunk':
      // a narrow bunk against a wall, as in a ship's cabin
      g.add(box(W - 0.7, 0.5, D - 0.3, palette.plankDark, -0.2, 0, 0), box(W - 0.8, 0.14, D - 0.5, palette.wool, -0.2, 0.5, 0), box(W - 0.9, 0.12, 0.45, palette.milk, -0.2, 0.62, back + 0.5), box(0.08, 0.3, D - 0.3, palette.beam, W / 2 - 0.5, 0.5, 0))
      blockers(g, [[-W / 2 + 0.1, back + 0.1, W / 2 - 0.4, -back - 0.1]])
      break
    case 'charts': {
      // a table of charts held flat by stones, under a lamp
      g.add(box(W - 0.5, 0.1, D - 0.5, palette.wood, 0, 0.78, 0))
      for (const x of [-W / 2 + 0.45, W / 2 - 0.45]) for (const z of [-D / 2 + 0.4, D / 2 - 0.4]) g.add(box(0.12, 0.78, 0.12, palette.plankDark, x, 0, z))
      const chart = box(W - 1.1, 0.015, D - 0.8, palette.sail, -0.1, 0.885, 0)
      g.add(chart, flush(box(W - 1.9, 0.02, 0.05, palette.awningBlue, -0.2, 0.89, 0.1)), flush(box(0.05, 0.02, D - 1.2, palette.awning, 0.5, 0.89, 0)))
      for (const [x, z] of [[-1, -0.45], [0.8, -0.45], [-1, 0.45], [0.8, 0.45]] as const) g.add(box(0.13, 0.08, 0.13, palette.stoneDark, x * ((W - 1.3) / 2.2), 0.9, z * ((D - 0.9) / 1.1)))
      g.add(box(0.2, 0.3, 0.2, palette.window, W / 2 - 0.55, 0.88, -D / 2 + 0.5, 2), box(0.26, 0.06, 0.26, palette.iron, W / 2 - 0.55, 1.18, -D / 2 + 0.5))
      blockers(g, [[-W / 2 + 0.25, -D / 2 + 0.25, W / 2 - 0.25, D / 2 - 0.25]])
      lights(g, [[W / 2 - 0.55, 1.4, -D / 2 + 0.5]])
      break
    }
    case 'crates': {
      const a = box(0.95, 0.95, 0.95, palette.plank, -0.3, 0, -0.3)
      const b = box(0.8, 0.8, 0.8, palette.plankDark, 0.5, 0, 0.4)
      b.rotation.y = 0.3
      const c = box(0.6, 0.6, 0.6, palette.plank, -0.25, 0.95, -0.3)
      c.rotation.y = 0.5
      g.add(a, b, c, box(0.7, 0.45, 0.5, palette.wool, -0.45, 0, 0.55))
      blockers(g, [[-0.85, -0.85, 0.95, 0.85]])
      break
    }
    case 'desk': {
      // a desk with a ledger open on it, a candle and a chair
      g.add(box(W - 0.6, 0.1, 0.9, palette.timber, 0, 0.76, -0.2), box(0.5, 0.76, 0.8, palette.plankDark, -W / 2 + 0.6, 0, -0.2), box(0.5, 0.76, 0.8, palette.plankDark, W / 2 - 0.6, 0, -0.2))
      g.add(box(0.7, 0.05, 0.5, palette.timber, -0.2, 0.86, -0.15), box(0.32, 0.02, 0.44, palette.sail, -0.37, 0.9, -0.15), box(0.32, 0.02, 0.44, palette.sail, -0.03, 0.9, -0.15), box(0.1, 0.12, 0.1, palette.iron, 0.55, 0.86, -0.35), box(0.02, 0.3, 0.02, palette.milk, 0.58, 0.9, -0.33))
      candle(g, W / 2 - 0.75, 0.86, -0.4, 0.26)
      g.add(box(0.5, 0.45, 0.5, palette.plankDark, 0, 0, 0.7), box(0.5, 0.6, 0.08, palette.plankDark, 0, 0.45, 0.92))
      blockers(g, [[-W / 2 + 0.3, -0.65, W / 2 - 0.3, 0.25]])
      lights(g, [[W / 2 - 0.75, 1.3, -0.3]])
      break
    }
    case 'books':
      g.add(box(W - 0.3, 2.3, 0.42, palette.plankDark, 0, 0, back + 0.22))
      for (const y of [0.15, 0.7, 1.25, 1.8]) {
        let x = -W / 2 + 0.3
        while (x < W / 2 - 0.4) {
          const w = 0.07 + rand() * 0.09
          g.add(flush(box(w, 0.3 + rand() * 0.14, 0.26, pick(rand, [palette.cloth, palette.awningBlue, palette.timber, palette.leafDark, palette.crock, palette.beam]), x + w / 2, y, back + 0.36)))
          x += w + 0.015
        }
      }
      blockers(g, [[-W / 2 + 0.15, back, W / 2 - 0.15, back + 0.5]])
      break
    case 'herbs': {
      // jars on a shelf, and bunches hung to dry over it
      g.add(box(W - 0.3, 0.9, 0.45, palette.plankDark, 0, 0, back + 0.25), box(W - 0.2, 0.05, 0.5, palette.wood, 0, 0.9, back + 0.27), box(W - 0.3, 0.06, 0.1, palette.beam, 0, 2.05, back + 0.3))
      for (let i = 0; i < 4; i++) {
        const x = -W / 2 + 0.4 + i * ((W - 0.8) / 3)
        g.add(box(0.2, 0.26, 0.2, pick(rand, [palette.crock, palette.glass, palette.milk]), x, 0.95, back + 0.28), box(0.16, 0.5 + rand() * 0.2, 0.16, pick(rand, [palette.leaf, palette.leafDark, palette.barley, palette.thatch]), x, 1.45, back + 0.3))
      }
      blockers(g, [[-W / 2 + 0.15, back, W / 2 - 0.15, back + 0.55]])
      break
    }
    case 'cask': {
      // a great cask on its side on a rack, with its tap
      const c = new THREE.Mesh(new THREE.CylinderGeometry(0.62, 0.62, 1.3, 10), material(palette.wood))
      c.rotation.x = Math.PI / 2
      c.position.set(0, 1, back + 0.75)
      c.castShadow = true
      g.add(c, box(1.3, 0.38, 0.14, palette.plankDark, 0, 0, back + 0.3), box(1.3, 0.38, 0.14, palette.plankDark, 0, 0, back + 1.2), box(0.08, 0.08, 0.2, palette.iron, 0, 0.7, back + 1.45), box(0.3, 0.3, 0.3, palette.plank, 0.1, 0, back + 1.6))
      for (const z of [0.25, 1.25]) g.add(flush(box(1.28, 1.28, 0.05, palette.iron, 0, 0.36, back + z)))
      blockers(g, [[-0.7, back, 0.7, back + 1.5]])
      break
    }
    case 'stair':
      // steps up along the wall, to a door over them
      for (let i = 0; i < 6; i++) g.add(box(0.3, 0.2 + i * 0.28, 0.9, palette.plank, -W / 2 + 0.25 + i * 0.3, 0, back + 0.5))
      g.add(box(0.08, 1.1, 0.08, palette.beam, -W / 2 + 0.2, 0.2, back + 0.95), box(0.08, 0.9, 0.08, palette.beam, W / 2 - 0.2, 1.6, back + 0.95))
      blockers(g, [[-W / 2 + 0.1, back, W / 2 - 0.1, back + 1]])
      break
    default:
      return false
  }
  return true
}
