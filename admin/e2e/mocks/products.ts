import { EMPTY_SUMMARY } from '../../src/constants/dashboardDefaults';
import type { ProductOperationDashboard } from '../../src/services/dashboard';
import { ok, paged } from './envelope';
import { e2eProduct, e2eProductList, e2eProgress, E2E_PRODUCT_ID } from './product.fixture';

export function productsResponse(path: string) {
  // A valid empty dashboard still has a summary; the generic list envelope does not.
  if (path === '/api/v1/dashboard/product-operations') {
    return ok<ProductOperationDashboard>({
      summary: EMPTY_SUMMARY,
      metricIssues: {},
      todos: [],
      funnel: [],
      exceptions: [],
      charts: {},
      quickLinks: [],
      recent: {},
    });
  }
  if (path === '/api/v1/products') return ok(paged(e2eProductList));
  if (path === `/api/v1/products/${E2E_PRODUCT_ID}`) return ok(e2eProduct);
  if (path === `/api/v1/products/${E2E_PRODUCT_ID}/operation-progress`) return ok(e2eProgress);
  if (path === `/api/v1/products/${E2E_PRODUCT_ID}/ai/tasks`) return ok({ list: [] });
  return null;
}
