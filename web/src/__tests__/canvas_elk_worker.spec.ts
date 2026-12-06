// @vitest-environment node
import { describe, expect, it } from 'vitest'
import { build } from 'vite'
import { Worker as NodeWorker } from 'node:worker_threads'
import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'
import { buildElkGraph, extractElkLayoutResult, type ElkLayoutInput, type ElkLayoutWorkerResponse } from '@/utils/canvas_elk_layout'

interface EmittedFile { type: 'asset' | 'chunk'; fileName: string; code?: string; source?: string | Uint8Array }

describe('offline Vite ELK worker distribution', () => {
  it('emits a separate local engine asset and executes the built worker with networking disabled', async () => {
    const root = fileURLToPath(new URL('../..', import.meta.url))
    const built = await build({ configFile: false, root, publicDir: false, logLevel: 'silent',
      build: { write: false, emptyOutDir: false, minify: true,
        rollupOptions: { input: resolve(root, 'src/utils/canvas_elk_layout.ts'), treeshake: false, preserveEntrySignatures: 'strict' } } })
    const outputs = (Array.isArray(built) ? built : [built]) as unknown as { output: EmittedFile[] }[]
    const files = outputs.flatMap((output) => output.output)
    const asset = files.find((file) => /elk_layout.worker-[^/]+\.js$/.test(file.fileName))
    expect(asset).toBeDefined()
    const workerCode = typeof asset!.source === 'string' ? asset!.source : new TextDecoder().decode(asset!.source as Uint8Array)
    expect(workerCode.length).toBeGreaterThan(500_000)
    const entryCode = files.filter((file) => file.type === 'chunk').map((file) => file.code || '').join('\n')
    expect(entryCode.length).toBeLessThan(40_000)
    expect(entryCode).toContain(asset!.fileName)
    expect(entryCode).not.toContain('org.eclipse.elk.layered')
    expect(workerCode).not.toMatch(/importScripts\s*\(\s*['"]https?:/)
    expect(entryCode).not.toMatch(/new\s+Worker\s*\(\s*['"]https?:/)
    // Execute the exact browser artifact on a native thread with only its message surface bridged.
    const adapter = "const { parentPort } = require('node:worker_threads');\n"
      + "globalThis.self = globalThis; self.postMessage = data => parentPort.postMessage(data);\n"
      + "parentPort.on('message', data => self.onmessage({ data }));\n"
      + "globalThis.fetch = () => { throw new Error('Network access forbidden'); };\n"
      + "globalThis.importScripts = () => { throw new Error('External script loading forbidden'); };\n"
    const worker = new NodeWorker(adapter + workerCode, { eval: true })
    const input: ElkLayoutInput = {
      nodes: [{ id: 'a', roomKey: 'room-a', regionKey: 'region-a', width: 68, height: 50 },
        { id: 'b', roomKey: 'room-b', regionKey: 'region-b', width: 68, height: 50 }],
      edges: [{ id: 'physical-link', source: 'a', target: 'b' }]
    }
    let timeout: ReturnType<typeof setTimeout> | undefined
    try {
      const response = await new Promise<ElkLayoutWorkerResponse>((resolveResponse, reject) => {
        worker.once('message', resolveResponse)
        worker.once('error', reject)
        timeout = setTimeout(() => reject(new Error('Built ELK worker did not respond')), 20_000)
        worker.postMessage({ type: 'layout', requestId: 42, contextKey: 'offline-project:view:4', graph: buildElkGraph(input) })
      })
      expect(response).toMatchObject({ type: 'result', requestId: 42, contextKey: 'offline-project:view:4' })
      if (response.type !== 'result') throw new Error(response.error)
      const result = extractElkLayoutResult(response.graph, input, response.contextKey)
      expect(result.positions).toHaveLength(2)
      expect(result.frames).toHaveLength(4)
      const edge = result.edges[0]!
      const path = [edge.sourcePoint, ...edge.vertices, edge.targetPoint]
      for (let i = 1; i < path.length; i++) expect(path[i]!.x === path[i - 1]!.x || path[i]!.y === path[i - 1]!.y).toBe(true)
    } finally {
      if (timeout !== undefined) clearTimeout(timeout)
      await worker.terminate()
    }
  }, 30_000)
})
