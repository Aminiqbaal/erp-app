import { api } from '../../api';
import { useData } from '../procurement/procShared';

// Referensi bersama modul Inventory: gudang, bin, material, dan parameter material.
export function useInvRef() {
  const whs = useData('/warehouses');
  const bins = useData('/bin-locations');
  const products = useData('/products');
  const params = useData('/inventory/params');
  const trackOf = (pid) => params.data.find((p) => p.productId === pid)?.trackingType || 'none';
  const binsOf = (wh) => bins.data.filter((b) => b.warehouseId === wh && b.active !== false);
  const reload = () => Promise.all([whs.reload(), bins.reload(), products.reload(), params.reload()]);
  return { whs: whs.data.filter((w) => w.active !== false), allWhs: whs.data, bins: bins.data, binsOf, products: products.data, params: params.data, trackOf, reload };
}

// "A1, A2\nA3" -> ['A1','A2','A3']
export const parseList = (t) => String(t || '').split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean);

// Simpan parameter material dengan menggabungkan nilai yang sudah ada.
export const saveParam = (row, patch) => api.put(`/inventory/params/${row.productId}`, {
  trackingType: row.trackingType, reorderPoint: row.reorderPoint, safetyStock: row.safetyStock, leadTimeDays: row.leadTimeDays,
  avgDailyDemand: row.avgDailyDemand, maxStock: row.maxStock, minOrderQty: row.minOrderQty, preferredSupplierId: row.preferredSupplierId || '', ...patch,
});

export const TRACK_LABEL = { none: 'Tanpa pelacakan', batch: 'Batch/Lot', serial: 'Serial number' };
export const SERIAL_LABEL = { in_stock: 'Di stok', issued: 'Sudah keluar', in_transit: 'Dalam perjalanan', scrapped: 'Dihapuskan' };
