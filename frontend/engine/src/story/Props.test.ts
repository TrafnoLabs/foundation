import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as THREE from 'three/webgpu'
import { buildParts, type Part } from './Props.ts'

// A model that gives only the lengths of a shape used to get a ball of three
// flat sides, and a cone that could not be seen at all (forge 394f-2)
test('a shape is round when only its lengths are given', () => {
  const sizes: [Part['shape'], number[], number[]][] = [
    ['ball', [0.5], [1, 1, 1]],
    ['cylinder', [0.5, 0.5, 2], [1, 2, 1]],
    ['cone', [0.5, 2], [1, 2, 1]],
    ['ring', [0.2, 0.5], [1, 0, 1]],
    ['disc', [0.5], [1, 0, 1]],
    ['torus', [0.5, 0.1], [1.2, 0.2, 1.2]],
  ]
  for (const [shape, size, want] of sizes) {
    const got = new THREE.Box3().setFromObject(buildParts([{ shape, size }])).getSize(new THREE.Vector3())
    got.toArray().forEach((n, i) => assert.ok(Math.abs(n - want[i]) < 0.03, `${shape} is ${got.toArray()}`))
  }
  const few = buildParts([{ shape: 'cone', size: [0.5, 2, 4] }]).children[0] as THREE.Mesh
  assert.equal((few.geometry as THREE.ConeGeometry).parameters.radialSegments, 4)
})
