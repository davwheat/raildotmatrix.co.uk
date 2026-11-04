import { useEffect, useState } from 'react'

export type StationPlatforms =
  | { status: 'loading' }
  /** `subdivisions` maps a platform used whole on some days and in parts on others (Birmingham New Street's 4) to its parts. */
  | { status: 'ready'; platforms: string[]; subdivisions: Record<string, string[]> }
  /** Darwin Browser describes no platform here, or couldn't answer. Either way, nothing is known about the station. */
  | { status: 'unavailable' }

/** The REST endpoint lives on the same host as the live WebSocket, which the data source names as `wss://…`. */
function platformsUrl(base: string, crs: string): URL {
  const url = new URL(base)
  url.protocol = ['https:', 'wss:'].includes(url.protocol) ? 'https:' : 'http:'
  url.pathname = `${url.pathname.replace(/\/$/, '')}/v1/platforms`
  url.search = new URLSearchParams({ crs }).toString()
  url.hash = ''
  return url
}

export async function fetchStationPlatforms(base: string, crs: string, signal?: AbortSignal): Promise<StationPlatforms> {
  const response = await fetch(platformsUrl(base, crs), { signal })
  if (!response.ok) return { status: 'unavailable' }

  const body: { platforms?: unknown; subdivisions?: unknown } = await response.json()
  if (!Array.isArray(body.platforms) || body.platforms.length === 0) return { status: 'unavailable' }

  return {
    status: 'ready',
    platforms: [...body.platforms].map(String).sort(comparePlatforms),
    subdivisions: readSubdivisions(body.subdivisions),
  }
}

function readSubdivisions(value: unknown): Record<string, string[]> {
  if (!value || typeof value !== 'object') return {}
  return Object.fromEntries(
    Object.entries(value).flatMap(([platform, parts]) => (Array.isArray(parts) && parts.length > 0 ? [[platform, parts.map(String)]] : [])),
  )
}

/**
 * The platforms a board watching `platforms` must show, as Darwin Browser's stream filter widens them: a board for 4A
 * also shows trains for the whole of 4, which stand at 4A too, and a board for 4 shows 4A and 4B. A board for 4A never
 * shows 4B.
 */
export function expandPlatforms(platforms: string[] | null, subdivisions: Record<string, string[]>): string[] | null {
  if (!platforms?.length) return platforms
  const selected = new Set(platforms.map(platform => platform.toUpperCase()))
  const out = new Set(selected)
  for (const [whole, parts] of Object.entries(subdivisions)) {
    const upperParts = parts.map(part => part.toUpperCase())
    if (selected.has(whole.toUpperCase())) upperParts.forEach(part => out.add(part))
    if (upperParts.some(part => selected.has(part))) out.add(whole.toUpperCase())
  }
  return [...out].sort(comparePlatforms)
}

export function comparePlatforms(a: string, b: string): number {
  return a.localeCompare(b, 'en-GB', { numeric: true, sensitivity: 'base' })
}

/** The platforms at a station, from Darwin Browser's SMART reference data, refetched when the station or service changes. */
export function useStationPlatforms(base: string, crs: string): StationPlatforms {
  const [state, setState] = useState<StationPlatforms>({ status: 'loading' })

  useEffect(() => {
    if (!crs) {
      setState({ status: 'unavailable' })
      return
    }

    const abort = new AbortController()
    setState({ status: 'loading' })

    fetchStationPlatforms(base, crs, abort.signal)
      .then(result => {
        if (!abort.signal.aborted) setState(result)
      })
      .catch(() => {
        if (!abort.signal.aborted) setState({ status: 'unavailable' })
      })

    return () => abort.abort()
  }, [base, crs])

  return state
}
