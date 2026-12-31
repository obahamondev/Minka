// SVG and WebGL share one coordinate system, including the hit areas. The
// renderer never owns a ticket or changes a phase.
export type Frame = { x: number; y: number; w: number; h: number }
export const width = 960
export const height = 360
export const colors = ['#0ea5e9', '#38bdf8', '#14b8a6', '#10b981', '#8b5cf6', '#d946ef', '#f59e0b']

export function point(segment: number, n: number) {
  const angle = -0.36 * Math.PI + (segment * 2 * Math.PI) / n
  return { x: width / 2 + 345 * Math.sin(angle), y: 200 + 102 * Math.sin(angle * 2), z: 40 * Math.cos(angle) }
}

export function path(segment: number, n: number) {
  return Array.from({ length: 49 }, (_, i) => {
    const p = point(segment - 0.5 + i / 48, n)
    return `${i ? 'L' : 'M'}${p.x.toFixed(2)} ${p.y.toFixed(2)}`
  }).join(' ')
}

export type Ribbon = { show: (frame: Frame, active: number) => void; dispose: () => void }

// Render on pointer, resize and data changes only. Keep the SVG layer for
// keyboard users, reduced motion, low-power devices and context loss.
export async function mountRibbon(el: HTMLDivElement, n: number, lost: () => void): Promise<Ribbon | null> {
  if (n !== colors.length || !el.isConnected || !window.WebGL2RenderingContext) return null
  const T = await import('three')
  if (!el.isConnected) return null
  const renderer = new T.WebGLRenderer({ alpha: true, antialias: true, powerPreference: 'low-power' })
  const canvas = renderer.domElement
  const scene = new T.Scene()
  const camera = new T.OrthographicCamera(0, width, height, 0, 1, 1400)
  camera.position.set(0, 0, 720)
  const key = new T.DirectionalLight(0xf4fdff, 2.65)
  key.position.set(-3, 5, 5)
  const rim = new T.DirectionalLight(0xbdabff, 1.55)
  rim.position.set(1, -3, -1)
  scene.add(key, rim, new T.HemisphereLight(0xf2fcff, 0x495577, 1.5))
  const shapes = colors.map((color, i) => {
    const points = Array.from({ length: 49 }, (_, j) => {
      const p = point(i - 0.5002 + (j * 1.0004) / 48, n)
      return new T.Vector3(p.x, height - p.y, p.z)
    })
    const curve = new T.CatmullRomCurve3(points)
    const material = new T.MeshStandardMaterial({ color, emissive: color, metalness: 0.32, roughness: 0.32 })
    const tube = new T.Mesh(new T.TubeGeometry(curve, 64, 14, 18, false), material)
    scene.add(tube)
    return tube
  })
  renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.7))
  renderer.setClearColor(0, 0)
  canvas.setAttribute('aria-hidden', 'true')
  el.appendChild(canvas)
  let disposed = false
  const redraw = () => {
    if (!disposed && el.clientWidth && el.clientHeight) {
      renderer.setSize(el.clientWidth, el.clientHeight, false)
      renderer.render(scene, camera)
    }
  }
  const observer = new ResizeObserver(redraw)
  observer.observe(el)
  const dispose = () => {
    if (disposed) return
    disposed = true
    observer.disconnect()
    canvas.removeEventListener('webglcontextlost', onLoss)
    shapes.forEach((t) => {
      t.geometry.dispose()
      t.material.dispose()
    })
    renderer.dispose()
    canvas.remove()
  }
  function onLoss() {
    dispose()
    lost()
  }
  canvas.addEventListener('webglcontextlost', onLoss)
  return {
    show: (f, active) => {
      camera.left = f.x
      camera.right = f.x + f.w
      camera.top = height - f.y
      camera.bottom = height - f.y - f.h
      camera.updateProjectionMatrix()
      shapes.forEach((tube, i) => (tube.material.emissiveIntensity = i === active ? 0.42 : 0.08))
      redraw()
    },
    dispose,
  }
}
