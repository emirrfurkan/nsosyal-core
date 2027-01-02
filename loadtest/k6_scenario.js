import http from 'k6/http';
import { check, sleep } from 'k6';

const BASE_URL = __ENV.BASE_URL || 'http://api:8080';

export const options = {
  scenarios: {
    social_workload: {
      executor: 'ramping-vus',
      startVUs: 5,
      stages: [
        { duration: '10s', target: 20 },
        { duration: '20s', target: 20 },
        { duration: '5s', target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_duration: ['p(95)<200'],
    http_req_failed: ['rate<0.01'],
  },
};

const jsonHeaders = { 'Content-Type': 'application/json' };

export function setup() {
  const runId = Math.floor(Math.random() * 1000000);
  const users = [];

  // Register and login 5 seed users for the load test
  for (let i = 0; i < 5; i++) {
    const username = `k6_${runId}_${i}`;
    const email = `${username}@example.com`;
    const password = 'password123';

    const reg = http.post(
      `${BASE_URL}/api/v1/auth/register`,
      JSON.stringify({ username, email, password }),
      { headers: jsonHeaders }
    );
    check(reg, { 'setup register 201': (r) => r.status === 201 });
    const userId = reg.json('id');

    const log = http.post(
      `${BASE_URL}/api/v1/auth/login`,
      JSON.stringify({ email, password }),
      { headers: jsonHeaders }
    );
    check(log, { 'setup login 200': (r) => r.status === 200 });
    users.push({ id: userId, email, password, token: log.json('access_token') });
  }

  // Everyone follows user 0; user 0 creates 10 initial posts so feed & post reads hit real docs
  const postIds = [];
  for (let i = 1; i < users.length; i++) {
    http.post(`${BASE_URL}/api/v1/users/${users[0].id}/follow`, null, {
      headers: { Authorization: `Bearer ${users[i].token}` },
    });
  }
  for (let i = 0; i < 10; i++) {
    const p = http.post(
      `${BASE_URL}/api/v1/posts`,
      JSON.stringify({ text: `k6 seed post #${i} #k6 #loadtest #go` }),
      { headers: { ...jsonHeaders, Authorization: `Bearer ${users[0].token}` } }
    );
    if (p.status === 201) {
      postIds.push(p.json('id'));
    }
  }
  sleep(1); // allow worker to fan out seed posts

  return { users, hotUserId: users[0].id, hotPostId: postIds[0] };
}

export default function (data) {
  const user = data.users[__VU % data.users.length];
  const auth = { headers: { Authorization: `Bearer ${user.token}` } };

  // 1. Read personal feed (primary hot path)
  const feedRes = http.get(`${BASE_URL}/api/v1/feed?limit=20`, auth);
  check(feedRes, { 'feed 200': (r) => r.status === 200 });

  // 2. Read hot user profile (exercises Redis cache-aside + Postgres fallback)
  const userRes = http.get(`${BASE_URL}/api/v1/users/${data.hotUserId}`, auth);
  check(userRes, { 'user 200': (r) => r.status === 200 });

  // 3. Read hot post (exercises Redis cache-aside + Couchbase KV fallback + Redis like stats)
  if (data.hotPostId) {
    const postRes = http.get(`${BASE_URL}/api/v1/posts/${data.hotPostId}`, auth);
    check(postRes, { 'post 200': (r) => r.status === 200 });
  }

  // 4. Read trending hashtags (60s cached ZUNIONSTORE)
  const trendRes = http.get(`${BASE_URL}/api/v1/trending?window=24h`, auth);
  check(trendRes, { 'trending 200': (r) => r.status === 200 });

  // 5. Write path (~20% of iterations): publish new post -> Couchbase + Redis Streams XADD -> 201
  if (__ITER % 5 === 0) {
    const createRes = http.post(
      `${BASE_URL}/api/v1/posts`,
      JSON.stringify({ text: `k6 vu=${__VU} iter=${__ITER} #k6 #go` }),
      { headers: { ...jsonHeaders, Authorization: `Bearer ${user.token}` } }
    );
    check(createRes, { 'create post 201': (r) => r.status === 201 });
  }

  sleep(0.05);
}
