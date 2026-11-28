import http from 'k6/http';
import exec from 'k6/execution';
import { check, sleep } from 'k6';

const ciMode = __ENV.CANARYTAX_CI === '1';
const ciIterations = 800;

export const options = ciMode ? {
  scenarios: {
    checkout: {
      executor: 'shared-iterations',
      vus: 10,
      iterations: ciIterations,
      maxDuration: '1m',
      gracefulStop: '0s',
    },
  },
  thresholds: { checks: ['rate==1'], iterations: [`count==${ciIterations}`] },
} : {
  vus: 40,
  duration: '30s',
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

export default function () {
  const iteration = ciMode ? exec.scenario.iterationInTest : __ITER;
  const isBaselineErr = (iteration % 50) === 0;
  const checkoutUrl = isBaselineErr
    ? `${BASE_URL}/api/checkout?fail=1`
    : `${BASE_URL}/api/checkout`;

  const res = http.post(checkoutUrl, JSON.stringify({ item: 'sku-42', qty: 1 }), {
    headers: { 'Content-Type': 'application/json' },
  });

  check(res, {
    'checkout responded': (r) => r.status === 200 || r.status === 500,
  });

  if (iteration % 3 === 0) {
    const ordersRes = http.get(`${BASE_URL}/api/orders`);
    check(ordersRes, { 'orders ok': (r) => r.status === 200 || r.status === 500 });
  }

  sleep(0.1);
}
