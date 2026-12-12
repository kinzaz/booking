import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';
import { Counter } from 'k6/metrics';

const base = __ENV.BASE_URL || 'http://localhost:8080';
const profile = __ENV.PROFILE || 'normal';
const bookingEventIds = (__ENV.EVENT_IDS || 'night-jazz').split(',');
const profiles = {
  normal: { executor: 'constant-vus', vus: 5, duration: '30s' },
  booking_ab: {
    executor: 'constant-arrival-rate',
    rate: Number(__ENV.RATE || 60),
    timeUnit: '1s',
    duration: __ENV.DURATION || '30s',
    preAllocatedVUs: 16,
    maxVUs: Number(__ENV.MAX_VUS || 48),
  },
  catalog_soak: {
    executor: 'constant-arrival-rate',
    rate: 50,
    timeUnit: '1s',
    duration: '10m',
    preAllocatedVUs: 5,
    maxVUs: 20,
  },
  catalog_steps: {
    executor: 'ramping-arrival-rate',
    startRate: 20,
    timeUnit: '1s',
    preAllocatedVUs: 5,
    maxVUs: 20,
    stages: [
      { duration: '1m', target: 20 },
      { duration: '30s', target: 50 },
      { duration: '1m', target: 50 },
    ],
  },
  spike: { executor: 'ramping-vus', startVUs: 0, stages: [
    { duration: '2s', target: 40 }, { duration: '10s', target: 40 }, { duration: '5s', target: 0 },
  ] },
  last: { executor: 'shared-iterations', vus: 20, iterations: 20, maxDuration: '15s' },
};
if (!profiles[profile]) throw new Error('PROFILE must be normal, spike or last');

const successfulBookings = new Counter('successful_bookings');
const overloadRejections = new Counter('overload_rejections');

export const options = {
  scenarios: { tickets: profiles[profile] },
  thresholds: {
    checks: ['rate==1'],
    http_req_duration: ['p(95)<300'],
    ...(profile === 'last' ? { successful_bookings: ['count==1'] } : {}),
    ...(profile === 'booking_ab' ? {
      'http_req_duration{name:create-booking,status:201}': ['p(95)<=300'],
      dropped_iterations: ['count==0'],
    } : {}),
  },
};

export function setup() {
  const catalog = http.get(base + '/api/events');
  if (catalog.status !== 200) throw new Error('Catalog unavailable');
  if (profile === 'booking_ab' || profile === 'spike') {
    const events = catalog.json();
    const now = Date.now();

    for (const id of bookingEventIds) {
      const event = events.find(item => item.id === id);
      if (!event) throw new Error(`Unknown event: ${id}`);
      if (Date.parse(event.starts_at) <= now) throw new Error(`Event already started: ${id}`);
      if (event.remaining < 1) throw new Error(`No seats available: ${id}`);
    }
  }
  if (profile === 'last' && !catalog.json().some(e => e.id === 'last-seat' && e.remaining === 1)) {
    throw new Error('The last-seat demo event must have one available seat');
  }
  return { run: Date.now() + '-' + Math.random() };
}

export default function ({ run }) {
  const catalog = http.get(base + '/api/events', { tags: { name: 'catalog' } });
  check(catalog, { 'catalog returned 200': response => response.status === 200 });
  if (profile === 'catalog_steps' || profile === 'catalog_soak') return;
  const iteration = exec.scenario.iterationInTest;
  if (profile === 'normal' && iteration % 5 !== 0) return;
  let eventId = profile === 'last' ? 'last-seat' : 'night-jazz';
  if (profile === 'booking_ab' || profile === 'spike') {
    eventId = bookingEventIds[iteration % bookingEventIds.length];
  }
  const expected = profile === 'last' ? [201, 409] :
    (profile === 'booking_ab' && __ENV.ALLOW_OVERLOAD === 'true' ? [201, 503] : [201]);
  const result = http.post(base + '/api/bookings',
      JSON.stringify({ event_id: eventId, quantity: 1 }),
    {
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': run + '-' + iteration },
      tags: { name: 'create-booking' },
      responseCallback: http.expectedStatuses(...expected),
    });
  check(result, { 'booking returned an expected status': response => expected.includes(response.status) });
  successfulBookings.add(result.status === 201 ? 1 : 0);
  overloadRejections.add(result.status === 503 ? 1 : 0);
  if (result.status === 201 && profile !== 'last') {
    const cancelled = http.del(base + '/api/bookings/' + result.json('id'), null, { tags: { name: 'cancel-booking' } });
    check(cancelled, { 'booking cancelled': response => response.status === 200 });
  }
}
