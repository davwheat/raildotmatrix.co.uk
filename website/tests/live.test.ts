import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import NextTrain from '../src/components/displays/WestMidsLCD/NextTrainData'
import { portionLabels, portionOrder } from '../src/components/displays/WestMidsLCD/portionLabels'
import { attests, reduceCIS, connectCIS } from '../src/live/cis'
import { streamUrl } from '../src/live/connection'
import { digestState, stateDigest } from '../src/live/digest'
import { fromBinary } from '@bufbuild/protobuf'
import { ClientMessageSchema } from '../src/live/gen/darwin/live/v2/live_pb'
import { decodeServerMessage } from '../src/live/wire'
import { expandPlatforms } from '../src/live/stationPlatforms'
import { encodeServerMessage } from './encode'
import fixture from './snapshot.json'
import serviceSnapshot from './fixtures/snapshot.json'
import serviceSnapshotFrame from './fixtures/snapshot.pb'
import serviceStoppingSnapshot from './fixtures/stopping_snapshot.json'
import serviceStoppingSnapshotFrame from './fixtures/stopping_snapshot.pb'
import serviceLinkedSnapshot from './fixtures/linked_snapshot.json'
import serviceLinkedSnapshotFrame from './fixtures/linked_snapshot.pb'
import serviceUpdate from './fixtures/override_removal.json'
import serviceUpdateFrame from './fixtures/override_removal.pb'
import nrccSnapshot from './fixtures/nrcc_snapshot.json'
import nrccSnapshotFrame from './fixtures/nrcc_snapshot.pb'
import nrccUpdate from './fixtures/nrcc_update.json'
import nrccUpdateFrame from './fixtures/nrcc_update.pb'
import nrccClear from './fixtures/nrcc_clear.json'
import nrccClearFrame from './fixtures/nrcc_clear.pb'
import type { CISState, Heartbeat, ServerMessage, Snapshot, Update } from '../src/live/types'

const snapshot = () => ({ ...structuredClone(fixture), nrcc_messages: [] }) as Snapshot
const update = (values: Partial<Update> = {}): Update => ({
  version: 2,
  type: 'update',
  epoch: fixture.epoch,
  previous_revision: 1,
  revision: 2,
  window: fixture.window,
  upserts: [],
  removals: [],
  ordering: fixture.ordering,
  override_upserts: [],
  override_removals: [],
  nrcc_messages: [],
  ...values,
})

test('snapshot and complete upserts converge without losing server ordering or circular visits', () => {
  const initial = snapshot()
  const second = { ...initial.movements[0], id: 'R1/second', location_id: 'second' }
  const first = { ...initial.movements[0], operator_name: null }
  const result = reduceCIS(reduceCIS(null, initial), update({ upserts: [first, second], ordering: [second.id, first.id] }))!
  assert.equal(result.movements.size, 2)
  assert.equal(result.movements.get(first.id)?.operator_name, null)
  assert.deepEqual(result.ordering, [second.id, first.id])
  assert.equal(reduceCIS(result, update()), null)
  assert.equal(reduceCIS(result, update({ epoch: 'rebuilt', previous_revision: 2 })), null)
  const authoritative = reduceCIS(result, { ...initial, epoch: 'rebuilt', revision: 1 })!
  assert.equal(authoritative.movements.size, 1)
  assert.equal(authoritative.epoch, 'rebuilt')
})

test('override removals and departure removals survive authoritative resync', () => {
  const initial = snapshot()
  const override = {
    id: 'warning',
    kind: 'stand_clear' as const,
    station: initial.station,
    platform: '2',
    movement_id: null,
    activates_at: fixture.window.from,
    expires_at: fixture.window.to,
    reason: 'Passing train',
    source: 'TD',
  }
  const withWarning = reduceCIS(reduceCIS(null, initial), update({ override_upserts: [override] }))!
  assert.equal(withWarning.overrides.size, 1)
  const cleared = reduceCIS(
    withWarning,
    update({
      previous_revision: 2,
      revision: 3,
      removals: initial.ordering,
      ordering: [],
      override_removals: [{ id: override.id, reason: 'cleared' }],
    }),
  )!
  assert.equal(cleared.movements.size, 0)
  assert.equal(cleared.overrides.size, 0)
  assert.deepEqual(reduceCIS(cleared, { ...initial, revision: 3, movements: [], ordering: [] }), cleared)
})

test('WebSocket URLs default cleanly to the local service and support a remote prefix', () => {
  assert.equal(streamUrl('ws://localhost:8080', 'cis', 'TST').href, 'ws://localhost:8080/v1/cis/live?crs=TST&heartbeat=30')
  assert.equal(
    streamUrl('https://example.test/darwin/', 'announcements', 'TST', 0).href,
    'wss://example.test/darwin/v1/announcements/live?crs=TST',
  )
  assert.throws(() => streamUrl('file:///tmp', 'cis', 'TST'))
})

class FakeSocket {
  static OPEN = 1
  static sockets: FakeSocket[] = []
  readyState = 1
  binaryType = 'blob'
  sent: Uint8Array[] = []
  onmessage?: (event: { data: unknown }) => void
  onclose?: () => void
  onerror?: () => void
  constructor(readonly url: URL) {
    FakeSocket.sockets.push(this)
  }
  send(value: Uint8Array) {
    this.sent.push(value)
  }
  receive(value: ServerMessage) {
    this.onmessage?.({ data: encodeServerMessage(value) })
  }
  close() {
    this.readyState = 3
    this.onclose?.()
  }
}

function withFakeSockets(context: TestContext) {
  context.mock.timers.enable({ apis: ['setTimeout', 'setInterval'] })
  const originalSocket = globalThis.WebSocket
  globalThis.WebSocket = FakeSocket as unknown as typeof WebSocket
  context.after(() => {
    globalThis.WebSocket = originalSocket
  })
  FakeSocket.sockets = []
}

const beat = (state: CISState, values: Partial<Heartbeat> = {}): Heartbeat => ({
  version: 2,
  type: 'heartbeat',
  epoch: state.epoch,
  revision: state.revision,
  digest: digestState(state),
  sent_at: fixture.window.from,
  ...values,
})

test('a revision gap requests one resync; reconnect and cleanup discard previous state', context => {
  withFakeSockets(context)
  const views: unknown[] = []
  const stop = connectCIS(
    streamUrl('ws://localhost:8080', 'cis', 'TST'),
    state => views.push(state),
    () => {},
  )
  const socket = FakeSocket.sockets[0]
  socket.receive(snapshot())
  socket.receive(update({ previous_revision: 99 }))
  socket.receive(update({ previous_revision: 99 }))
  assert.equal(socket.sent.length, 1)
  assert.equal(views.at(-1), null)
  socket.receive(snapshot())
  context.mock.timers.tick(70_000)
  assert.equal(socket.sent.length, 1, 'a healthy stream must not resync on a timer')
  socket.close()
  assert.equal(views.at(-1), null)
  context.mock.timers.tick(1000)
  assert.equal(FakeSocket.sockets.length, 2)
  FakeSocket.sockets[1].receive({ ...snapshot(), movements: [], ordering: [] })
  stop()
  context.mock.timers.tick(120_000)
  assert.equal(FakeSocket.sockets.length, 2)
  const count = views.length
  socket.receive(snapshot())
  assert.equal(views.length, count)
})

test('the state digest matches the server implementation byte for byte', () => {
  // The same vector is pinned by darwin-browser's TestStateDigestGoldenVector.
  assert.equal(stateDigest('epoch-1', 7, ['R2/b', 'R1/a'], ['R1/a', 'R2/b'], ['warn-2', 'warn-1']), '72e9ae2f95c1a7ae')
})

test('a heartbeat attests matching state and exposes a map that has drifted', () => {
  const state = reduceCIS(null, snapshot())!
  assert.ok(attests(beat(state), state))
  assert.ok(!attests(beat(state, { revision: state.revision + 1 }), state))
  assert.ok(!attests(beat(state, { epoch: 'rebuilt' }), state))
  const lost = { ...state, movements: new Map(state.movements) }
  lost.movements.delete(state.ordering[0])
  assert.ok(!attests(beat(state), lost), 'a lost movement must not pass on an unchanged revision')
})

test('heartbeats keep a quiet stream alive and resync once when the digest disagrees', context => {
  withFakeSockets(context)
  const views: unknown[] = []
  const stop = connectCIS(
    streamUrl('ws://localhost:8080', 'cis', 'TST'),
    state => views.push(state),
    () => {},
  )
  const socket = FakeSocket.sockets[0]
  socket.receive(snapshot())
  const state = reduceCIS(null, snapshot())!

  socket.receive(beat(state))
  context.mock.timers.tick(70_000)
  socket.receive(beat(state))
  context.mock.timers.tick(70_000)
  assert.equal(socket.sent.length, 0, 'an agreeing heartbeat is liveness, not a reason to resync')
  assert.equal(FakeSocket.sockets.length, 1)

  socket.receive(beat(state, { digest: 'ffffffffffffffff' }))
  socket.receive(beat(state, { digest: 'ffffffffffffffff' }))
  assert.equal(socket.sent.length, 1)
  assert.equal(fromBinary(ClientMessageSchema, socket.sent[0]).command.case, 'resync')
  assert.notEqual(views.at(-1), null, 'the board keeps its trains while the snapshot is in flight')
  stop()
})

test('silence past the heartbeat deadline replaces the connection', context => {
  withFakeSockets(context)
  const stop = connectCIS(
    streamUrl('ws://localhost:8080', 'cis', 'TST'),
    () => {},
    () => {},
  )
  const socket = FakeSocket.sockets[0]
  socket.receive(snapshot())
  context.mock.timers.tick(74_000)
  assert.equal(socket.readyState, 1)
  context.mock.timers.tick(2_000)
  assert.equal(socket.readyState, 3, 'a wedged connection delivers nothing and reports no error')
  context.mock.timers.tick(1_000)
  assert.equal(FakeSocket.sockets.length, 2)
  stop()
})

test('an unanswered resync is retried before the socket is replaced', context => {
  withFakeSockets(context)
  const stop = connectCIS(
    streamUrl('ws://localhost:8080', 'cis', 'TST'),
    () => {},
    () => {},
  )
  const socket = FakeSocket.sockets[0]
  socket.receive(snapshot())
  socket.receive(beat(reduceCIS(null, snapshot())!, { digest: 'ffffffffffffffff' }))
  assert.equal(socket.sent.length, 1)
  context.mock.timers.tick(20_000)
  assert.equal(socket.sent.length, 2, 'a slow answer must not cost a working connection')
  assert.equal(socket.readyState, 1)
  context.mock.timers.tick(20_000)
  assert.equal(socket.readyState, 3)
  stop()
})

import { displayServices, nextDisplayBoundary, platformAlterations } from '../src/live/displayServices'

test('display policy keeps TrainOrder, feed names, null data and available split portions', () => {
  const initial = snapshot()
  const first = initial.movements[0]
  first.portions = [
    {
      rid: 'R2',
      category: 'VV',
      at: first.calling_points[0],
      available: true,
      cancelled: false,
      headcode: null,
      mode: 'train',
      operator_code: null,
      operator_name: null,
      origin: null,
      destination: first.destinations[0],
      coach_count: 4,
      position: 'rear',
      calls: first.calling_points,
      main: true,
      links: [],
    },
  ]
  const later = { ...first, id: 'R3/call', departure: { ...first.departure, planned: '2026-09-13T10:20:00Z' } }
  initial.movements.push(later)
  initial.ordering = [later.id, first.id]
  const state = reduceCIS(null, initial)!
  const result = displayServices(state, null, false, false)
  assert.deepEqual(
    result.services.map(service => service.id),
    initial.ordering,
  )
  assert.equal(result.services[0].destinations[0].name, 'Destination from feed')
  assert.equal(result.services[0].passengerCallPoints[0].associations[0].service?.length, 4)
  first.portions[0].available = false
  assert.equal(displayServices(state, null, false, false).services[1].passengerCallPoints[0].associations.length, 0)
})

test('a false destination replaces the destination, drops its via and ends the calls at the first visit', () => {
  const initial = snapshot()
  const movement = initial.movements[0]
  const [junction, destination] = movement.calling_points
  // A circular route: the train calls at the false destination twice on its way to the real one.
  movement.calling_points = [junction, destination, { ...junction, id: 'again' }]
  movement.destinations.push({ tpl: 'PORTION', crs: 'PTN', name: 'Portion destination', via: null, assoc_rid: 'R2', assoc_cat: 'VV' })
  // The false destination names the station by another TIPLOC than the call does.
  movement.false_destination = { tpl: 'JUNCTN2', crs: junction.crs, name: junction.name }
  const service = displayServices(reduceCIS(null, initial)!, null, false, false).services[0]
  assert.deepEqual(service.destinations, [
    { name: 'Junction from feed', crs: 'JNC', via: null },
    { name: 'Portion destination', crs: 'PTN', via: null },
  ])
  assert.deepEqual(
    service.passengerCallPoints.map(call => call.name),
    ['Junction from feed'],
  )

  // A false destination the train never calls at has no call to end the pattern on.
  movement.false_destination = { tpl: 'ELSEWHERE', crs: 'ELS', name: 'Elsewhere' }
  const elsewhere = displayServices(reduceCIS(null, initial)!, null, false, false).services[0]
  assert.equal(elsewhere.destinations[0].name, 'Elsewhere')
  assert.equal(elsewhere.passengerCallPoints.length, 3)
})

test('a dividing portion keeps its own destination when the main train has a false one', () => {
  const initial = snapshot()
  const movement = initial.movements[0]
  movement.portions = [
    {
      rid: 'R2',
      category: 'VV',
      at: movement.calling_points[0],
      available: true,
      cancelled: false,
      headcode: null,
      mode: 'train',
      operator_code: null,
      operator_name: null,
      origin: null,
      destination: movement.destinations[0],
      coach_count: 4,
      position: 'rear',
      calls: movement.calling_points,
      main: true,
      links: [],
    },
  ]
  movement.false_destination = { tpl: 'JUNCTION', crs: 'JNC', name: 'Junction from feed' }
  const service = displayServices(reduceCIS(null, initial)!, null, false, false).services[0]
  const portion = service.passengerCallPoints[0].associations[0].service!
  assert.deepEqual(
    portion.destinations.map(destination => destination.name),
    ['Destination from feed'],
  )
  assert.equal(portion.passengerCallPoints.length, 2)
})

const linkedSnapshot = () => structuredClone(decodeServerMessage(serviceLinkedSnapshotFrame)) as Snapshot
const advertised = (message: Snapshot) => {
  const service = displayServices(reduceCIS(null, message)!, null, false, false).services[0]
  return { to: service.destinations, calls: service.passengerCallPoints.map(call => call.name) }
}

test('a train linked to a bus that links to a train is shown as one service to the last destination', () => {
  assert.deepEqual(advertised(linkedSnapshot()), {
    to: [{ name: 'Weymouth', crs: 'WEY', via: null }],
    calls: ['Eastleigh', 'Southampton Central', 'Brockenhurst', 'Bournemouth', 'Poole', 'Weymouth'],
  })
})

test('a link is followed only where the service ends, and only while each linked service runs', () => {
  const own = { to: [{ name: 'Southampton Central', crs: 'SOU', via: null }], calls: ['Eastleigh', 'Southampton Central'] }
  const toBournemouth = {
    to: [{ name: 'Bournemouth', crs: 'BMH', via: null }],
    calls: ['Eastleigh', 'Southampton Central', 'Brockenhurst', 'Bournemouth'],
  }
  const change = (edit: (bus: Snapshot['movements'][number]['portions'][number], movement: Snapshot['movements'][number]) => void) => {
    const message = linkedSnapshot()
    edit(message.movements[0].portions[0], message.movements[0])
    return advertised(message)
  }

  assert.deepEqual(
    change(bus => (bus.cancelled = true)),
    own,
    'a cancelled link',
  )
  assert.deepEqual(
    change(bus => (bus.available = false)),
    own,
    'a linked service the feed knows nothing about',
  )
  assert.deepEqual(
    change(bus => (bus.main = false)),
    own,
    'the service these passengers came from',
  )
  assert.deepEqual(
    change(bus => bus.calls.slice(1).forEach(call => (call.cancelled = true))),
    own,
    'a bus that runs nowhere',
  )
  assert.deepEqual(
    change((bus, movement) => (bus.at = movement.calling_points[0])),
    own,
    'a link at a call the train runs on past',
  )
  assert.deepEqual(
    change(bus => (bus.links[0].cancelled = true)),
    toBournemouth,
    'a cancelled onward link',
  )
  assert.deepEqual(
    change(bus => (bus.links[0].available = false)),
    toBournemouth,
    'an onward service the feed knows nothing about',
  )
  assert.deepEqual(
    change(bus => (bus.main = null)),
    advertised(linkedSnapshot()),
    'a link that Darwin gave no direction is read from where the services meet',
  )
  assert.deepEqual(
    change((bus, movement) => (movement.false_destination = movement.calling_points[0])),
    { to: [{ name: 'Eastleigh', crs: 'ESL', via: null }], calls: ['Eastleigh'] },
    'a false destination',
  )
})

test('a train cut short at the link has its cancelled calls replaced by the linked service', () => {
  const message = linkedSnapshot()
  const movement = message.movements[0]
  const bus = movement.portions[0]
  bus.links = []
  // The train was booked through to Bournemouth, and the bus runs the part it no longer does.
  movement.calling_points.push(...bus.calls.slice(1).map(call => ({ ...call, id: `own-${call.id}`, cancelled: true })))
  movement.destinations = [{ ...bus.calls[2], via: { text: 'via Somewhere', locs: [] }, assoc_rid: null, assoc_cat: null }]
  assert.deepEqual(advertised(message), {
    to: [{ name: 'Bournemouth', crs: 'BMH', via: null }],
    calls: ['Eastleigh', 'Southampton Central', 'Brockenhurst', 'Bournemouth'],
  })
  const service = displayServices(reduceCIS(null, message)!, null, false, false).services[0]
  assert.ok(service.passengerCallPoints.every(call => !call.isCancelled))
})

test('a portion that joins another service here is left to the train it becomes', () => {
  const initial = snapshot()
  const main = initial.movements[0]
  const portion = {
    rid: 'R2',
    category: 'JJ' as const,
    at: main.station,
    available: true,
    cancelled: false,
    headcode: null,
    mode: 'train' as const,
    operator_code: null,
    operator_name: null,
    origin: null,
    destination: main.destinations[0],
    coach_count: 5,
    position: null,
    calls: main.calling_points,
    main: null,
    links: [],
  }
  // The joining half terminates here; the service it joins departs with both portions' origins on it.
  const joining = {
    ...main,
    id: 'R2/call',
    arrival: { ...main.departure, planned: '2026-09-13T10:00:00Z' },
    departure: { planned: null, estimated: null, actual: null, unknown_delay: false },
    portions: [portion],
  }
  main.portions = [{ ...portion, rid: 'R2' }]
  const terminating = { ...joining, id: 'R3/call', portions: [] }
  initial.movements.push(joining, terminating)
  initial.ordering = [main.id, joining.id, terminating.id]
  const services = displayServices(reduceCIS(null, initial)!, null, false, true).services
  assert.deepEqual(
    services.map(service => service.id),
    [main.id, terminating.id],
  )
  // A terminating service with no join of its own still says so.
  assert.equal(services[1].destinations[0].name, 'Terminates here')
  joining.portions = [{ ...portion, available: false }]
  assert.equal(displayServices(reduceCIS(null, initial)!, null, false, true).services.length, 3)
})

type FeedMovement = Snapshot['movements'][number]
type FeedPortion = FeedMovement['portions'][number]
type FeedCall = FeedMovement['calling_points'][number]

const namedCall = (template: FeedCall, id: string, tpl: string, crs: string, name: string): FeedCall => ({
  ...template,
  id,
  tpl,
  crs,
  name,
  operational: false,
  cancelled: false,
})

const feedPortion = (movement: FeedMovement, values: Partial<FeedPortion>): FeedPortion => ({
  rid: 'OTHER',
  category: 'VV',
  at: movement.calling_points[0],
  available: true,
  cancelled: false,
  headcode: null,
  mode: 'train',
  operator_code: null,
  operator_name: null,
  origin: null,
  destination: null,
  coach_count: 4,
  position: null,
  calls: [],
  main: true,
  links: [],
  ...values,
})

/** What a board shows of the fixture's train: its destinations with their vias, and then its calling points. */
const shownJourney = (message: Snapshot) => {
  const service = displayServices(reduceCIS(null, message)!, null, false, false).services[0]
  return [...service.destinations.map(d => [d.name, d.via].filter(Boolean).join(' ')), '|', ...service.passengerCallPoints.map(p => p.name)]
}

test('a portion that joins another train is shown as a through service of that train', () => {
  const own = ['Destination from feed via Junction', '|', 'Junction from feed', 'Destination from feed']
  const through = ['Through terminus', '|', 'Junction from feed', 'Destination from feed', 'After the join', 'Through terminus']
  const joining = (edit: (movement: FeedMovement, main: FeedPortion) => void = () => {}) => {
    const message = snapshot()
    const movement = message.movements[0]
    const join = movement.calling_points[1]
    movement.portions = [
      feedPortion(movement, {
        rid: 'MAIN',
        category: 'JJ',
        at: join,
        main: false,
        destination: { tpl: 'THROUGH', crs: 'THR', name: 'Through terminus' },
        calls: [
          namedCall(join, 'm0', 'ELSEWHERE', 'ELS', 'Elsewhere'),
          namedCall(join, 'm1', join.tpl, 'DST', 'Destination from feed'),
          namedCall(join, 'm2', 'AFTER', 'AFT', 'After the join'),
          namedCall(join, 'm3', 'THROUGH', 'THR', 'Through terminus'),
        ],
      }),
    ]
    edit(movement, movement.portions[0])
    return shownJourney(message)
  }

  assert.deepEqual(joining(), through)
  assert.deepEqual(
    joining((_, main) => (main.main = null)),
    through,
    'a join that Darwin gave no direction',
  )
  assert.deepEqual(
    joining(movement => (movement.calling_points[1].operational = true)),
    ['Through terminus', '|', 'Junction from feed', 'After the join', 'Through terminus'],
    "a join at a call that passengers can't use",
  )
  assert.deepEqual(
    joining((_, main) => (main.main = true)),
    own,
    'the train that is joined',
  )
  assert.deepEqual(
    joining((_, main) => (main.cancelled = true)),
    own,
    'a cancelled join',
  )
  assert.deepEqual(
    joining((_, main) => (main.available = false)),
    own,
    'a train the feed knows nothing about',
  )
  assert.deepEqual(
    joining((movement, main) => (main.at = movement.calling_points[0])),
    own,
    'a join at a call the train runs on past',
  )
  assert.deepEqual(
    joining((_, main) => main.calls.slice(2).forEach(call => (call.cancelled = true))),
    own,
    'a train that runs nowhere from the join',
  )
})

const dividing = (edit: (movement: FeedMovement, portion: FeedPortion) => void = () => {}) => {
  const message = snapshot()
  const movement = message.movements[0]
  const divide = movement.calling_points[0]
  movement.destinations.push({ tpl: 'BRANCH', crs: 'BRN', name: 'Branch terminus', via: null, assoc_rid: 'PORTION', assoc_cat: 'VV' })
  movement.portions = [
    feedPortion(movement, {
      rid: 'PORTION',
      calls: [
        namedCall(divide, 'p0', divide.tpl, 'JNC', 'Junction from feed'),
        namedCall(divide, 'p1', 'HALT', 'HLT', 'Branch halt'),
        namedCall(divide, 'p2', 'BRANCH', 'BRN', 'Branch terminus'),
      ],
    }),
  ]
  edit(movement, movement.portions[0])
  return displayServices(reduceCIS(null, message)!, null, false, false).services[0]
}

test('a division at a call nobody can use is still listed', () => {
  const sleeper = (movement: FeedMovement, portion: FeedPortion) => {
    movement.calling_points[0].operational = true
    portion.calls[0].operational = true
  }
  const service = dividing(sleeper)
  assert.deepEqual(
    service.passengerCallPoints.map(point => point.name),
    ['Junction from feed', 'Destination from feed'],
  )
  const portions = service.passengerCallPoints[0].associations
  assert.equal(portions.length, 1)
  assert.deepEqual(
    portions[0].service!.passengerCallPoints.map(point => point.name),
    ['Branch halt', 'Branch terminus'],
  )
  assert.equal(portions[0].service!.length, 4)

  const undivided = dividing((movement, portion) => {
    sleeper(movement, portion)
    portion.cancelled = true
  })
  assert.deepEqual(
    undivided.passengerCallPoints.map(point => point.name),
    ['Destination from feed'],
    'a call kept only for a division that no longer happens',
  )
})

test('a call the train no longer makes is left out, unless the train is cancelled too', () => {
  const message = snapshot()
  message.movements[0].calling_points[0].cancelled = true
  const names = () => displayServices(reduceCIS(null, message)!, null, false, false).services[0].passengerCallPoints.map(point => point.name)
  assert.deepEqual(names(), ['Destination from feed'])
  message.movements[0].cancelled = true
  assert.deepEqual(names(), ['Junction from feed', 'Destination from feed'])
})

test('a portion that no longer runs is no destination, and an endpoint that names nowhere is left out', () => {
  const own = ['Destination from feed']
  const destinations = (edit?: (movement: FeedMovement, portion: FeedPortion) => void) => dividing(edit).destinations.map(d => d.name)
  assert.deepEqual(destinations(), [...own, 'Branch terminus'])
  assert.deepEqual(
    destinations((_, portion) => portion.calls.slice(1).forEach(call => (call.cancelled = true))),
    own,
    'a portion whose calls are all cancelled',
  )
  assert.deepEqual(
    destinations((_, portion) => (portion.cancelled = true)),
    own,
    'a cancelled division',
  )
  const unknown = dividing((movement, portion) => {
    // The feed describes a portion it knows nothing about by no station at all.
    Object.assign(portion, { available: false, calls: [] })
    Object.assign(movement.destinations[1], { tpl: '', crs: null, name: null })
    movement.origins.push({ tpl: '', crs: null, name: null, via: null, assoc_rid: 'JOINER', assoc_cat: 'JJ' })
  })
  assert.deepEqual(
    unknown.destinations.map(d => d.name),
    own,
  )
  assert.deepEqual(
    unknown.origins.map(o => o.name),
    ['Origin from feed'],
  )
  assert.equal(unknown.passengerCallPoints[0].associations.length, 0)
})

test('a portion is placed at the end the feed gives, as the train stands at the board', () => {
  const position = (edit: (movement: FeedMovement, portion: FeedPortion) => void) =>
    dividing(edit)
      .passengerCallPoints.flatMap(point => point.associations)
      .map(association => association.position)
  assert.deepEqual(
    position((_, portion) => (portion.position = 'front')),
    ['front'],
  )
  assert.deepEqual(
    position(movement => (movement.calling_points[0].detach_front = true)),
    ['front'],
    'only Darwin says',
  )
  assert.deepEqual(
    position(movement => (movement.calling_points[0].detach_front = false)),
    ['rear'],
    "Darwin's default",
  )
  assert.deepEqual(
    position(movement => (movement.calling_points[0].detach_front = null)),
    [undefined],
    'nothing says',
  )
  assert.deepEqual(
    position((movement, portion) => {
      portion.position = 'front'
      movement.calling_points[0].activities = 'T RM'
    }),
    ['front'],
    'a reversal at the division itself',
  )
  assert.deepEqual(
    position((movement, portion) => {
      portion.position = 'front'
      movement.calling_points.unshift({ ...namedCall(movement.calling_points[0], 'turn', 'TURN', 'TRN', 'Turning point'), activities: 'T RM' })
    }),
    ['rear'],
    'a reversal on the way to the division swaps the ends',
  )
})

test('coaches left behind are a portion that goes no further', () => {
  const message = snapshot()
  const movement = message.movements[0]
  movement.calling_points[0].formation_change = { detached: { coaches: 4, position: 'front' }, attached: null }
  const service = displayServices(reduceCIS(null, message)!, null, false, false).services[0]
  const [left] = service.passengerCallPoints[0].associations
  assert.equal(left.position, 'front')
  assert.equal(left.service!.length, 4)
  assert.deepEqual(left.service!.passengerCallPoints, [])
  assert.equal(service.destinations.length, 1)

  // Coaches that join change nothing a passenger chooses a coach by.
  movement.calling_points[0].formation_change = { detached: null, attached: { coaches: 4, position: null } }
  assert.equal(displayServices(reduceCIS(null, message)!, null, false, false).services[0].passengerCallPoints[0].associations.length, 0)
})

test('the count of coaches that run through is left out when the feed disagrees', () => {
  // Darwin gives 2 coaches beyond the first division of this 8-coach train, though units of 2 and then 3 coaches
  // are what it leaves behind.
  const lengthAtTerminus = (edit: (movement: FeedMovement) => void = () => {}) => {
    const message = snapshot()
    const movement = message.movements[0]
    const [template] = movement.calling_points
    movement.portions = []
    movement.coach_count = 8
    movement.calling_points = [
      namedCall(template, 'c0', 'FIRST', 'FST', 'First division'),
      namedCall(template, 'c1', 'SECOND', 'SND', 'Second division'),
      namedCall(template, 'c2', 'END', 'END', 'Terminus'),
    ].map(call => ({ ...call, coach_count: 2 }))
    movement.calling_points[0].formation_change = { detached: { coaches: 2, position: 'rear' }, attached: null }
    movement.calling_points[1].formation_change = { detached: { coaches: 3, position: 'rear' }, attached: null }
    edit(movement)
    return displayServices(reduceCIS(null, message)!, null, false, false).services[0].passengerCallPoints.at(-1)!.length
  }
  assert.equal(lengthAtTerminus(), null, "Darwin's count disagrees")
  assert.equal(
    lengthAtTerminus(movement => (movement.calling_points[2].coach_count = 3)),
    3,
    "Darwin's count agrees",
  )
  assert.equal(
    lengthAtTerminus(movement => (movement.calling_points[2].coach_count = null)),
    3,
    'Darwin gives no count',
  )
  assert.equal(
    lengthAtTerminus(movement => (movement.portions = [feedPortion(movement, { category: 'NP' })])),
    null,
    'the train has a next working',
  )
  assert.equal(
    lengthAtTerminus(movement => (movement.coach_count = 5)),
    null,
    'more are left behind than the train has',
  )
  const unchanged: [string, (movement: FeedMovement) => void][] = [
    ["the train's length is unknown", movement => (movement.coach_count = null)],
    ['the coaches left behind are uncounted', movement => (movement.calling_points[1].formation_change!.detached!.coaches = null)],
    ['coaches join on the way', movement => (movement.calling_points[1].formation_change!.attached = { coaches: 4, position: null })],
    ['another service joins or divides', movement => (movement.portions = [feedPortion(movement, { category: 'JJ' })])],
    [
      'nothing is left behind',
      movement => {
        for (const call of movement.calling_points) delete call.formation_change
      },
    ],
  ]
  for (const [name, edit] of unchanged) assert.equal(lengthAtTerminus(edit), 2, name)
})

test('the destinations of a dividing train run from the front to the rear', () => {
  const names = (position: string | null) =>
    dividing((_, portion) => (portion.position = position)).destinations.map(destination => destination.name)
  assert.deepEqual(names(null), ['Destination from feed', 'Branch terminus'])
  assert.deepEqual(names('rear'), ['Destination from feed', 'Branch terminus'])
  assert.deepEqual(names('front'), ['Branch terminus', 'Destination from feed'])
})

test('each part of a dividing train is named and placed from the front to the rear', () => {
  // The order gives the train's own part as 0, and each portion as its place in positions, counted from 1.
  const cases: [string, Parameters<typeof portionOrder>[0], string, string[], number[]][] = [
    ['nothing says of one portion', [undefined], 'Front', ['Rear'], [0, 1]],
    ['nothing says of two portions', [undefined, undefined], 'Front', ['Middle', 'Rear'], [0, 1, 2]],
    ['the portion is at the rear', ['rear'], 'Front', ['Rear'], [0, 1]],
    ['the portion is at the front', ['front'], 'Rear', ['Front'], [1, 0]],
    ['the portion is in the middle', ['middle'], 'Front', ['Middle'], [0, 1]],
    ['portions at both ends', ['front', 'rear'], 'Middle', ['Front', 'Rear'], [1, 0, 2]],
    ['portions at both ends, the rear one first', ['rear', 'front'], 'Middle', ['Rear', 'Front'], [2, 0, 1]],
    ['two portions leave from the rear', ['rear', 'rear'], 'Front', ['Rear', 'Middle'], [0, 2, 1]],
    ['two portions leave from the front', ['front', 'front'], 'Rear', ['Front', 'Middle'], [1, 2, 0]],
    ['three portions leave from the rear', ['rear', 'rear', 'rear'], 'Front', ['Rear', 'Middle', 'Middle'], [0, 3, 2, 1]],
    ['two portions at each end', ['front', 'rear', 'front', 'rear'], 'Middle', ['Front', 'Rear', 'Middle', 'Middle'], [1, 3, 0, 4, 2]],
    ['a portion at the rear and one that nothing places', ['rear', undefined], 'Front', ['Rear', 'Middle'], [0, 2, 1]],
    ['a portion at the front and one that nothing places', ['front', undefined], 'Rear', ['Front', 'Middle'], [1, 2, 0]],
  ]
  for (const [name, positions, own, portions, order] of cases) {
    assert.deepEqual(portionLabels(positions), { own, portions }, name)
    assert.deepEqual(portionOrder(positions), order, name)
  }
})

test('the LCD board describes a train that divides twice from the rear', () => {
  const message = snapshot()
  const movement = message.movements[0]
  const [template] = movement.calling_points
  const calls = [
    namedCall(template, 'c0', 'FIRST', 'FST', 'First division'),
    namedCall(template, 'c1', 'SECOND', 'SND', 'Second division'),
    namedCall(template, 'c2', 'END', 'END', 'Terminus'),
  ]
  calls[2].coach_count = 3
  movement.calling_points = calls
  const portion = (at: FeedCall, rid: string, name: string, coaches: number) =>
    feedPortion(movement, {
      rid,
      at,
      position: 'rear',
      coach_count: coaches,
      calls: [at, namedCall(template, rid, rid, rid.slice(0, 3), name)],
    })
  movement.portions = [portion(calls[0], 'ONE', 'First branch', 2), portion(calls[1], 'TWO', 'Second branch', 4)]
  const [nextTrain] = displayServices(reduceCIS(null, message)!, null, false, false).services
  const text = renderToStaticMarkup(createElement(NextTrain, { nextTrain })).replace(/<[^>]*>/g, '')
  const parts = [...text.matchAll(/Join the (\w+) (\d) coaches for [^.]* and ([\w ]+)/g)].map(match => match.slice(1).join(' ').trim())
  assert.deepEqual(parts, ['front 3 Terminus', 'Middle 4 Second branch', 'Rear 2 First branch'], text)
})

test("a joined train's own divisions and links are followed", () => {
  const message = snapshot()
  const movement = message.movements[0]
  const join = movement.calling_points[1]
  const after = namedCall(join, 'm2', 'AFTER', 'AFT', 'After the join')
  const terminus = namedCall(join, 'm3', 'THROUGH', 'THR', 'Through terminus')
  movement.portions = [
    feedPortion(movement, {
      rid: 'MAIN',
      category: 'JJ',
      at: join,
      main: false,
      destination: { tpl: 'THROUGH', crs: 'THR', name: 'Through terminus' },
      calls: [namedCall(join, 'm1', join.tpl, 'DST', 'Destination from feed'), after, terminus],
      links: [
        feedPortion(movement, {
          rid: 'BRANCH',
          at: after,
          position: 'rear',
          destination: { tpl: 'BRANCH', crs: 'BRN', name: 'Branch terminus' },
          calls: [after, namedCall(join, 'b1', 'BRANCH', 'BRN', 'Branch terminus')],
        }),
        feedPortion(movement, {
          rid: 'BUS',
          category: 'LK',
          mode: 'bus',
          at: terminus,
          destination: { tpl: 'BEYOND', crs: 'BYD', name: 'Beyond' },
          calls: [terminus, namedCall(join, 'l1', 'BEYOND', 'BYD', 'Beyond')],
        }),
      ],
    }),
  ]
  const service = displayServices(reduceCIS(null, message)!, null, false, false).services[0]
  assert.deepEqual(
    service.passengerCallPoints.map(point => point.name),
    ['Junction from feed', 'Destination from feed', 'After the join', 'Through terminus', 'Beyond'],
  )
  assert.deepEqual(
    service.destinations.map(destination => destination.name),
    ['Beyond', 'Branch terminus'],
  )
  const [division] = service.passengerCallPoints[2].associations
  assert.equal(division.position, 'rear')
  assert.deepEqual(
    division.service!.passengerCallPoints.map(point => point.name),
    ['After the join', 'Branch terminus'],
  )
})

test('hiding terminating trains preserves departures, platform filters and warnings', () => {
  const initial = snapshot()
  const departure = initial.movements[0]
  const terminating = {
    ...departure,
    id: 'terminating',
    arrival: { ...departure.departure, actual: '2026-09-13T10:00:30Z' },
    departure: { planned: null, estimated: null, actual: null, unknown_delay: false },
    portions: [],
  }
  const cancelled = { ...terminating, id: 'cancelled-terminating', cancelled: true }
  initial.movements = [terminating, cancelled, departure]
  initial.ordering = initial.movements.map(movement => movement.id)
  const state = reduceCIS(null, initial)!
  const now = Date.parse(initial.window.from)
  assert.equal(displayServices(state, null, false, false, now).services.length, 3)
  assert.deepEqual(
    displayServices(state, null, false, false, now, true).services.map(service => service.id),
    [departure.id],
  )
  assert.deepEqual(displayServices(state, ['3'], false, true, now, true).services, [])

  const onlyTerminating = reduceCIS(null, { ...initial, ordering: [terminating.id, cancelled.id] })!
  assert.deepEqual(displayServices(onlyTerminating, null, false, false, now, true).services, [])
  assert.equal(nextDisplayBoundary(state, null, now), Date.parse(terminating.arrival.actual))
  assert.equal(nextDisplayBoundary(state, null, now, true), null)

  const moved = { ...terminating, platform: { ...terminating.platform, number: '3' } }
  const next = reduceCIS(state, update({ upserts: [moved] }))!
  assert.deepEqual(platformAlterations(state, next, ['2']), [terminating.id])
  assert.deepEqual(platformAlterations(state, next, ['2'], true), [])

  state.overrides.set('warning', {
    id: 'warning',
    kind: 'stand_clear',
    station: initial.station,
    platform: '2',
    movement_id: terminating.id,
    activates_at: initial.window.from,
    expires_at: initial.window.to,
    reason: 'TD',
    source: 'TD',
  })
  const warned = displayServices(state, ['2'], false, false, now, true)
  assert.equal(warned.overrides.length, 1)
  assert.deepEqual(warned.services, [])
})

test('a train crossing the platforms a board watches is an alteration, either way', () => {
  const initial = snapshot()
  const here = reduceCIS(null, initial)!
  const moved = { ...initial.movements[0], platform: { ...initial.movements[0].platform, number: '5' } }
  const away = reduceCIS(here, update({ upserts: [moved] }))!

  assert.deepEqual(platformAlterations(here, away, ['2']), [moved.id])
  assert.deepEqual(platformAlterations(away, here, ['2']), [moved.id], 'a train moving onto the platform alters it too')
  assert.deepEqual(platformAlterations(here, away, ['2', '5']), [], 'a move between watched platforms changes no row')
  assert.deepEqual(platformAlterations(here, away, null), [], 'a board watching the whole station loses no train to another')
  assert.deepEqual(platformAlterations(null, away, ['2']), [], 'a board that has just connected has nothing to compare')
})

test('a platform first published, withdrawn, or belonging to a train no board lists is not an alteration', () => {
  const initial = snapshot()
  const here = reduceCIS(null, initial)!
  const unplatformed = { ...initial.movements[0], platform: { ...initial.movements[0].platform, number: null } }
  const unknown = reduceCIS(null, { ...initial, movements: [unplatformed] })!

  assert.deepEqual(platformAlterations(unknown, here, ['2']), [])
  assert.deepEqual(platformAlterations(here, unknown, ['2']), [])

  const suppressed = { ...initial.movements[0], platform: { ...initial.movements[0].platform, number: '5' }, suppressed: true }
  assert.deepEqual(platformAlterations(here, reduceCIS(here, update({ upserts: [suppressed] }))!, ['2']), [])
})

test('warnings replace only their platform and expire using the client clock', () => {
  const initial = snapshot()
  const other = { ...initial.movements[0], id: 'other', platform: { ...initial.movements[0].platform, number: '3' } }
  initial.movements.push(other)
  initial.ordering.push(other.id)
  initial.overrides = [
    {
      id: 'warning',
      kind: 'stand_clear',
      station: initial.station,
      platform: '2',
      movement_id: null,
      activates_at: fixture.window.from,
      expires_at: '2026-09-13T10:01:00Z',
      reason: 'TD',
      source: 'TD',
    },
  ]
  const state = reduceCIS(null, initial)!
  const watched = ['2', '3']
  const starts = Date.parse(fixture.window.from)
  const expires = Date.parse('2026-09-13T10:01:00Z')
  assert.equal(nextDisplayBoundary(state, watched, starts - 1), starts)
  assert.equal(nextDisplayBoundary(state, watched, starts), expires)
  assert.equal(nextDisplayBoundary(state, watched, expires), null)
  assert.equal(nextDisplayBoundary(state, ['3'], starts - 1), null)
  const active = displayServices(state, watched, false, false, Date.parse(fixture.window.from))
  assert.deepEqual(
    active.services.map(service => service.id),
    ['other'],
  )
  assert.equal(active.overrides.length, 1)
  const expired = displayServices(state, watched, false, false, Date.parse('2026-09-13T10:01:00Z'))
  assert.equal(expired.services.length, 2)
  assert.equal(expired.overrides.length, 0)
  assert.equal(displayServices(state, ['3'], false, false, Date.parse(fixture.window.from)).overrides.length, 0)
})

test('warnings are not shown without a platform selected', () => {
  const initial = snapshot()
  const starts = Date.parse(initial.window.from)
  initial.overrides = [
    {
      id: 'warning',
      kind: 'stand_clear',
      station: initial.station,
      platform: '2',
      movement_id: null,
      activates_at: initial.window.from,
      expires_at: '2026-09-13T10:01:00Z',
      reason: 'TD',
      source: 'TD',
    },
  ]
  const state = reduceCIS(null, initial)!
  for (const platforms of [null, []]) {
    const view = displayServices(state, platforms, false, false, starts)
    assert.deepEqual(view.overrides, [])
    assert.deepEqual(
      view.services.map(service => service.id),
      initial.ordering,
      'the train at the platform with the warning is kept',
    )
    assert.equal(nextDisplayBoundary(state, platforms, starts - 1), null, "a warning that isn't shown schedules nothing")
    assert.equal(nextDisplayBoundary(state, platforms, starts), null)
  }
})

test('reported arrivals use the supplied display time and schedule a single boundary', () => {
  const initial = snapshot()
  const arrives = Date.parse(initial.window.from) + 5500
  initial.movements[0].arrival.actual = new Date(arrives).toISOString()
  const state = reduceCIS(null, initial)!
  assert.equal(nextDisplayBoundary(state, null, arrives - 1), arrives)
  assert.equal(displayServices(state, null, false, false, arrives - 1).services[0].hasArrived, false)
  assert.equal(displayServices(state, null, false, false, arrives).services[0].hasArrived, true)
  assert.equal(nextDisplayBoundary(state, null, arrives), null)
})

test('the initial snapshot displays five published platforms without waiting for confirmation updates', () => {
  const initial = snapshot()
  initial.movements = Array.from({ length: 5 }, (_, index) => ({
    ...structuredClone(initial.movements[0]),
    id: `service-${index}`,
    platform: { number: '2', confirmed: false, suppressed: false, source: null },
  }))
  initial.ordering = initial.movements.map(movement => movement.id)
  const state = reduceCIS(null, initial)!
  const services = displayServices(state, ['2'], false, false).services
  assert.deepEqual(
    services.map(service => service.id),
    initial.ordering,
  )
  assert.equal(displayServices(state, ['3'], false, true).services.length, 0)

  initial.movements[0].platform.suppressed = true
  initial.movements[1].platform.number = null
  const restricted = reduceCIS(null, initial)!
  assert.equal(displayServices(restricted, ['2'], false, false).services.length, 3)
  assert.equal(displayServices(restricted, ['2'], false, true).services.length, 5)
})

test('a board for part of a subdivided platform shows trains for the whole platform, and never the other part', () => {
  const subdivisions = { '4': ['4A', '4B'] }
  assert.deepEqual(expandPlatforms(['4a'], subdivisions), ['4', '4A'])
  assert.deepEqual(expandPlatforms(['4'], subdivisions), ['4', '4A', '4B'])
  assert.deepEqual(expandPlatforms(['4C'], subdivisions), ['4C'], 'a platform that is not a part stays apart')
  assert.equal(expandPlatforms(null, subdivisions), null, 'a board watching the whole station stays so')

  const initial = snapshot()
  initial.movements = ['4', '4A', '4B', '4C'].map(number => ({
    ...structuredClone(initial.movements[0]),
    id: `on-${number}`,
    platform: { number, confirmed: true, suppressed: false, source: null },
  }))
  initial.ordering = initial.movements.map(movement => movement.id)
  const state = reduceCIS(null, initial)!
  const shown = (platforms: string[]) =>
    displayServices(state, expandPlatforms(platforms, subdivisions), false, false).services.map(service => service.id)

  assert.deepEqual(shown(['4A']), ['on-4', 'on-4A'])
  assert.deepEqual(shown(['4B']), ['on-4', 'on-4B'])
  assert.deepEqual(shown(['4']), ['on-4', 'on-4A', 'on-4B'])

  const widened = { ...initial.movements[1], platform: { ...initial.movements[1].platform, number: '4' } }
  const next = reduceCIS(state, update({ upserts: [widened] }))!
  assert.deepEqual(platformAlterations(state, next, expandPlatforms(['4A'], subdivisions)), [], 'a train still at 4A leaves no 4A board')
  assert.deepEqual(platformAlterations(state, next, expandPlatforms(['4B'], subdivisions)), [widened.id], 'it arrives on the 4B board')
})

// The .pb files are frames darwin-browser's own encoder wrote, and the .json beside each is the
// message it encoded. Copy both from its docs/live/fixtures when the schema changes.
test('frames written by the service decode to the messages it encoded', () => {
  for (const [frame, message] of [
    [serviceSnapshotFrame, serviceSnapshot],
    [serviceStoppingSnapshotFrame, serviceStoppingSnapshot],
    [serviceLinkedSnapshotFrame, serviceLinkedSnapshot],
    [serviceUpdateFrame, serviceUpdate],
    [nrccSnapshotFrame, nrccSnapshot],
    [nrccUpdateFrame, nrccUpdate],
    [nrccClearFrame, nrccClear],
  ] as const) {
    assert.deepEqual(decodeServerMessage(frame), { nrcc_messages: [], ...message })
  }
})

test('station notices replace completely on snapshots and updates, including withdrawal', () => {
  const initial = reduceCIS(null, decodeServerMessage(nrccSnapshotFrame) as Snapshot)!
  assert.deepEqual(initial.nrcc_messages, nrccSnapshot.nrcc_messages)
  const changed = reduceCIS(initial, decodeServerMessage(nrccUpdateFrame) as Update)!
  assert.deepEqual(changed.nrcc_messages, nrccUpdate.nrcc_messages)
  assert.deepEqual(initial.nrcc_messages, nrccSnapshot.nrcc_messages, 'the previous state stays untouched')
  assert.deepEqual(reduceCIS(changed, decodeServerMessage(nrccClearFrame) as Update)!.nrcc_messages, [])
  assert.deepEqual(reduceCIS(changed, snapshot())!.nrcc_messages, [], 'an authoritative snapshot clears old notices too')

  const future = { ...snapshot(), nrcc_messages: [{ ...nrccSnapshot.nrcc_messages[0], category: 'Future', severity: '99' }] }
  assert.deepEqual(decodeServerMessage(new Uint8Array(encodeServerMessage(future))), future)
})

test('coach facilities preserve unknown, true and false through protobuf', () => {
  const sent = snapshot()
  sent.movements[0].coaches = [null, true, false].map((facility, i) => ({
    number: String(i),
    class: null,
    toilet_type: null,
    toilet_status: null,
    loading_percent: null,
    accessible: facility,
    cycle_spaces: facility,
    food: facility,
  }))
  assert.deepEqual(decodeServerMessage(new Uint8Array(encodeServerMessage(sent))), sent)
})

test('null, empty and zero survive the wire as themselves', () => {
  const movement = snapshot().movements[0]
  const unknown = {
    ...movement,
    coaches: null,
    coach_count: null,
    reverse_formation: null,
    platform: { ...movement.platform, suppressed: null },
  }
  const known = { ...movement, coaches: [], coach_count: 0, reverse_formation: false, platform: { ...movement.platform, suppressed: false } }
  const sent = { ...snapshot(), request_id: 'check-1', movements: [unknown, known] }
  assert.deepEqual(decodeServerMessage(new Uint8Array(encodeServerMessage(sent))), sent)
})

test('another protocol version is refused and an unknown message is ignored', context => {
  assert.throws(
    () => decodeServerMessage(new Uint8Array(encodeServerMessage({ ...snapshot(), version: 1 } as never))),
    /Unsupported stream version/,
  )
  assert.equal(decodeServerMessage(new Uint8Array([0x08, 0x02])), null, 'a payload a newer service added is not an error')

  withFakeSockets(context)
  const stop = connectCIS(
    new URL('ws://localhost/v1/cis/live?crs=TST'),
    () => {},
    () => {},
  )
  const socket = FakeSocket.sockets[0]
  assert.equal(socket.binaryType, 'arraybuffer')
  socket.onmessage?.({ data: JSON.stringify(snapshot()) })
  assert.equal(socket.readyState, 3, 'a text frame is a version 1 service, which closes the connection')
  stop()
})
