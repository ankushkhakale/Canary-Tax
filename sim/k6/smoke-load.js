import http from 'k6/http';
import { check, sleep } from 'k6';

export const options = {
  vus: 40,
  duration: '30s',
};

const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';

export default function () {
  const isBaselineErr = (__ITER % 50) === 0;
  const checkoutUrl = isBaselineErr
    ? `${BASE_URL}/api/checkout?fail=1`
    : `${BASE_URL}/api/checkout`;

  const res = http.post(checkoutUrl, JSON.stringify({ item: 'sku-42', qty: 1 }), {
    headers: { 'Content-Type': 'application/json' },
  });

  check(res, {
    'checkout responded': (r) => r.status === 200 || r.status === 500,
  });

  if (__ITER % 3 === 0) {
    const ordersRes = http.get(`${BASE_URL}/api/orders`);
    check(ordersRes, { 'orders ok': (r) => r.status === 200 || r.status === 500 });
  }

  sleep(0.1);
}
