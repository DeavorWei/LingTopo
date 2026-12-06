import { Dom } from '@antv/x6-common'

/**
 * Supply missing browser SVG capabilities without replacing X6 geometry/math.
 * happy-dom omits getScreenCTM on SVG graphics and makes SVGMatrix a..f getters
 * non-enumerable. X6 uses the former as a graphics capability check and clones
 * the latter with for..in, so both omissions otherwise lose native port offsets.
 */
export function installSvgGeometrySupport(): () => void {
  const screenCTM = Object.getOwnPropertyDescriptor(SVGElement.prototype, 'getScreenCTM')
  const matrixPrototype = Object.getPrototypeOf(
    document.createElementNS('http://www.w3.org/2000/svg', 'svg').createSVGMatrix())
  const matrixDescriptors = new Map<string, PropertyDescriptor>()
  for (const key of ['a', 'b', 'c', 'd', 'e', 'f']) {
    const descriptor = Object.getOwnPropertyDescriptor(matrixPrototype, key)
    if (!descriptor) throw new Error('Missing SVGMatrix component ' + key)
    matrixDescriptors.set(key, descriptor)
    Object.defineProperty(matrixPrototype, key, { ...descriptor, enumerable: true })
  }
  Object.defineProperty(SVGElement.prototype, 'getScreenCTM', {
    configurable: true,
    value: function (this: SVGElement) {
      let matrix = Dom.createSVGMatrix()
      for (let element: Element | null = this; element instanceof SVGElement; element = element.parentElement) {
        matrix = Dom.transformStringToMatrix(element.getAttribute('transform')).multiply(matrix)
      }
      return matrix
    }
  })
  return () => {
    if (screenCTM) Object.defineProperty(SVGElement.prototype, 'getScreenCTM', screenCTM)
    else delete (SVGElement.prototype as Partial<SVGGraphicsElement>).getScreenCTM
    for (const [key, descriptor] of matrixDescriptors) Object.defineProperty(matrixPrototype, key, descriptor)
  }
}
