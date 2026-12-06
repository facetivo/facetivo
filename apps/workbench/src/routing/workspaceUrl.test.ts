import { describe, expect, it } from 'vitest'
import { shortenWorkspaceURL, workspaceRouteID, workspaceURLWithUUIDs } from './workspaceUrl'

const groupID = '01234567-89ab-cdef-0123-456789abcdef'
const groupRef = 'ASNFZ4mrze8BI0VniavN7w'
const resourceID = 'ffffffff-ffff-ffff-ffff-ffffffffffff'
const resourceRef = 'w____________________C'

describe('Workbench UUID links', () => {
  it('encodes the 16 UUID bytes without padding and recovers exactly the same UUID', () => {
    const legacy = `/s/${groupID}/datasets/${resourceID.toUpperCase()}`
    const short = `/s/${groupRef}/datasets/${resourceRef}`
    expect(shortenWorkspaceURL(legacy)).toBe(short)
    expect(shortenWorkspaceURL(short)).toBe(short)
    expect(workspaceURLWithUUIDs(short)).toBe(`/s/${groupID}/datasets/${resourceID}`)
    expect(workspaceRouteID('AAAAAAAAAAAAAAAAAAAAAA')).toBe('00000000-0000-0000-0000-000000000000')
  })

  it('preserves the original query and fragment and supports percent-encoded legacy UUIDs', () => {
    const suffix = `?run=${groupID}&q=a%2Fb+%26#${resourceID}`
    expect(shortenWorkspaceURL(`/s/me/doc/%30${groupID.slice(1)}${suffix}`)).toBe(`/s/me/doc/${groupRef}${suffix}`)
  })

  it('keeps existing alphanumeric starts and encodes punctuation starts in a disjoint form', () => {
    const dashID = 'f92a442b-00ba-4887-a5d8-c07d2459e4ab'
    const legacyDash = '-SpEKwC6SIel2MB9JFnkqw'
    const dashRef = 'wSpEKwC6SIel2MB9JFnkqB'
    expect(shortenWorkspaceURL(`/s/${dashID}`)).toBe(`/s/${dashRef}`)
    expect(workspaceRouteID(dashRef)).toBe(dashID)
    expect(workspaceRouteID(legacyDash)).toBe(legacyDash)
    expect(workspaceRouteID('_____________________w')).toBe('_____________________w')
    expect(workspaceRouteID('ZSNFZ4mrze8BI0VniavN7B')).toBe('ZSNFZ4mrze8BI0VniavN7B')
  })

  it.each(['c', 'doc', 'datasets', 'dashboard', 'handbook', 'agents', 'a', 'connectors', 'external-tools'])('shortens the UUID in %s links', (section) => {
    expect(shortenWorkspaceURL(`/s/me/${section}/${groupID}`)).toBe(`/s/me/${section}/${groupRef}`)
    expect(workspaceURLWithUUIDs(`/s/me/${section}/${groupRef}`)).toBe(`/s/me/${section}/${groupID}`)
  })

  it.each(['agents', 'conversations', 'connections', 'runs'])('keeps the integration tab when resolving a %s deep link', (tab) => {
    const address = `/s/me/integrations/${tab}/${groupID}?q=a%2Fb#details`
    const short = `/s/me/integrations/${tab}/${groupRef}?q=a%2Fb#details`
    expect(shortenWorkspaceURL(address)).toBe(short)
    expect(workspaceURLWithUUIDs(short)).toBe(address)
  })

  it('leaves share tokens, preset keys and panel IDs opaque, even when shaped like UUIDs or short refs', () => {
    expect(shortenWorkspaceURL(`/shared/${groupID}`)).toBe(`/shared/${groupID}`)
    expect(shortenWorkspaceURL(`/s/me/presets/${groupID}`)).toBe(`/s/me/presets/${groupID}`)
    expect(workspaceURLWithUUIDs(`/s/me/presets/${groupRef}`)).toBe(`/s/me/presets/${groupRef}`)
    expect(workspaceURLWithUUIDs(`/s/me/dashboard/${groupRef}/explore/${resourceRef}`))
      .toBe(`/s/me/dashboard/${groupID}/explore/${resourceRef}`)
    expect(shortenWorkspaceURL('/s/me/agents/new')).toBe('/s/me/agents/new')
    expect(shortenWorkspaceURL('/s/me/datasets/sql')).toBe('/s/me/datasets/sql')
  })

  it('does not accept alternate encodings with nonzero padding bits or extra bytes', () => {
    const alias = groupRef.slice(0, -1) + 'x'
    expect(workspaceRouteID(alias)).toBe(alias)
    expect(workspaceRouteID(groupRef + '=')).toBe(groupRef + '=')
    expect(workspaceRouteID(groupRef + '\n')).toBe(groupRef + '\n')
    expect(workspaceRouteID(groupRef.toLowerCase())).not.toBe(groupID)
  })
})
