import { addProtocol } from 'maplibre-gl'

// Coverage tiles are drawn in the browser: a raster source's tile URLs name the layer that draws them,
// gp-coverage://<token>/<generation>/<z>/<x>/<y>, and the protocol hands MapLibre the drawn ImageBitmap.
const PROTOCOL = 'gp-coverage'
const drawers = new Map()
let registered = false

const loadTile = async ({ url }) => {
  const [token, generation, z, x, y] = url.slice(`${PROTOCOL}://`.length).split('/').map(decodeURIComponent)
  const draw = drawers.get(token)
  if (!draw) {
    throw new Error(`Coverage layer ${token} is gone`)
  }
  return { data: await draw({ generation: Number(generation), z: Number(z), x: Number(x), y: Number(y) }) }
}

/** Routes the tiles of `token` to `draw`; returns a function that stops routing them. */
export const registerCoverageTileDrawer = (token, draw) => {
  if (!registered) {
    addProtocol(PROTOCOL, loadTile)
    registered = true
  }
  drawers.set(token, draw)
  return () => drawers.delete(token)
}

export const coverageTileUrl = (token, generation) =>
  `${PROTOCOL}://${encodeURIComponent(token)}/${generation}/{z}/{x}/{y}`
