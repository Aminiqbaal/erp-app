import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, todayISO, normRole,
} from '../procurement/procShared';

const DIM = { period: 'Periode (bulan)', product: 'Produk', customer: 'Pelanggan', region: 'Wilayah', sales: 'Sales' };
const METRIC = { order_value: 'Nilai pesanan (SO)', net_sales: 'Penjualan bersih (invoice − credit note)' };
const monthStart = () => `${todayISO().slice(0, 7)}-01`;
const pctTxt = (v) => (v === undefined || v === null ? '-' : `${Number(v).toLocaleString('id-ID', { maximumFractionDigits: 1 })}%`);

// 4.7 Sales Performance Reporting
export default function ReportModule({ role }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const [tab, setTab] = useState('report');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="report-module">
      <h2 style={{ marginTop: 0 }}>📈 Sales Performance Report</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Pencapaian penjualan dari SO, pengiriman, invoice, retur/credit note, dan pembayaran — dibandingkan target atau periode sebelumnya, dengan tindak lanjut penyimpangan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['report', 'Laporan'], ['targets', 'Target'], ['actions', 'Tindak Lanjut']]} value={tab} onChange={setTab} />
      {tab === 'report' && <Report bad={bad} />}
      {tab === 'targets' && <Targets mgr={mgr} ok={ok} bad={bad} />}
      {tab === 'actions' && <Actions mgr={mgr} ok={ok} bad={bad} />}
    </div>
  );
}

function Kpi({ label, value, sub, testid }) {
  return (
    <div style={{ flex: '1 1 170px', border: '1px solid #ddd', borderRadius: '8px', padding: '10px 14px', background: '#fff' }} data-testid={testid}>
      <div style={{ fontSize: '12px', color: '#777' }}>{label}</div>
      <div style={{ fontSize: '18px', fontWeight: 'bold' }}>{value}</div>
      {sub ? <div style={{ fontSize: '11px', color: '#777' }}>{sub}</div> : null}
    </div>
  );
}

function Report({ bad }) {
  const [f, setF] = useState({ from: monthStart(), to: todayISO(), groupBy: 'product', metric: 'order_value', compare: true });
  const [res, setRes] = useState(null);
  const [loading, setLoading] = useState(false);
  const run = useCallback(async () => {
    setLoading(true);
    try { setRes(await api.get(`/sales/reports/performance?${new URLSearchParams({ from: f.from, to: f.to, groupBy: f.groupBy, metric: f.metric, compare: f.compare ? '1' : '0' }).toString()}`)); } catch (e) { bad(e.message); setRes(null); } finally { setLoading(false); }
  }, [f, bad]);
  useEffect(() => { run(); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  const t = res?.totals;
  const max = Math.max(1, ...(res?.rows || []).map((r) => r.actual));
  const exportCsv = () => downloadCsv(`kinerja-penjualan-${f.from}_${f.to}.csv`, [
    [DIM[f.groupBy], 'Jumlah SO', 'Nilai pesanan', 'Nilai kirim', 'Nilai invoice', 'Retur/CN', 'Penjualan bersih', 'Diterima', 'Target', 'Pencapaian %', 'Periode lalu', 'Perubahan %'],
    ...(res?.rows || []).map((r) => [r.label, r.orderCount, r.orderValue, r.deliveredValue, r.invoicedValue, r.returnsValue, r.netSales, r.collected, r.target ?? '', r.achievementPct ?? '', r.previous ?? '', r.deltaPct ?? '']),
  ]);
  return (
    <div>
      <div style={{ background: '#f9f9f9', border: '1px solid #ddd', borderRadius: '8px', padding: '12px', marginBottom: '12px' }}>
        <Grid>
          <FormField label="Dari" basis="14%"><input type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} style={inputStyle} data-testid="rp-from" /></FormField>
          <FormField label="Sampai" basis="14%"><input type="date" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} style={inputStyle} data-testid="rp-to" /></FormField>
          <FormField label="Analisis per" basis="16%"><select value={f.groupBy} onChange={(e) => setF({ ...f, groupBy: e.target.value })} style={inputStyle} data-testid="rp-group">{Object.entries(DIM).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
          <FormField label="Ukuran pencapaian" basis="28%"><select value={f.metric} onChange={(e) => setF({ ...f, metric: e.target.value })} style={inputStyle} data-testid="rp-metric">{Object.entries(METRIC).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
          <FormField label="Bandingkan" basis="16%"><label><input type="checkbox" checked={f.compare} onChange={(e) => setF({ ...f, compare: e.target.checked })} /> periode sebelumnya</label></FormField>
        </Grid>
        <button onClick={run} disabled={loading} style={btn('#28a745')} data-testid="rp-run">{loading ? 'Memuat…' : 'Tampilkan'}</button>
        {res && <button onClick={exportCsv} style={btn('#17a2b8')}>Unduh CSV</button>}
      </div>
      {res && (
        <>
          <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', marginBottom: '12px' }}>
            <Kpi testid="kpi-orders" label="Nilai pesanan" value={rupiah(t.orderValue)} sub={`${t.orderCount} SO · ${t.orderQty} unit${t.avgOrderValue ? ` · rata-rata ${rupiah(t.avgOrderValue)}` : ''}`} />
            <Kpi testid="kpi-delivered" label="Nilai terkirim" value={rupiah(t.deliveredValue)} sub={`${t.deliveredQty} unit`} />
            <Kpi testid="kpi-invoiced" label="Ditagih (invoice)" value={rupiah(t.invoicedValue)} />
            <Kpi testid="kpi-returns" label="Retur / credit note" value={rupiah(t.returnsValue)} />
            <Kpi testid="kpi-net" label="Penjualan bersih" value={rupiah(t.netSales)} />
            <Kpi testid="kpi-collected" label="Pembayaran diterima" value={rupiah(t.collected)} />
            {t.margin !== undefined && <Kpi testid="kpi-margin" label="Margin (barang terkirim)" value={rupiah(t.margin)} sub={pctTxt(t.marginPct)} />}
            {t.target !== undefined && <Kpi testid="kpi-target" label="Pencapaian target" value={pctTxt(t.achievementPct)} sub={`${rupiah(t.actual)} dari ${rupiah(t.target)}`} />}
            {t.previous !== undefined && <Kpi testid="kpi-prev" label="Dibanding periode lalu" value={t.deltaPct === undefined ? '-' : pctTxt(t.deltaPct)} sub={`${res.previousFrom} – ${res.previousTo}: ${rupiah(t.previous)}`} />}
          </div>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle} data-testid="rp-table">
              <thead><tr>
                <th style={headCell}>{DIM[res.groupBy]}</th><th style={headCell}>SO</th><th style={headCell}>Nilai pesanan</th><th style={headCell}>Nilai kirim</th><th style={headCell}>Invoice</th><th style={headCell}>Retur/CN</th>
                <th style={headCell}>Penjualan bersih</th><th style={headCell}>Diterima</th><th style={headCell}>Margin</th><th style={headCell}>Target</th><th style={headCell}>Capaian</th>{res.compare && <th style={headCell}>vs periode lalu</th>}<th style={headCell} />
              </tr></thead>
              <tbody>
                {res.rows.map((r) => (
                  <tr key={r.key} style={{ background: r.achievementPct !== undefined && r.achievementPct < 80 ? '#fff4f4' : undefined }}>
                    <td style={cell}><b>{r.label}</b></td><td style={cell}>{r.orderCount}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.orderValue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.deliveredValue)}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.invoicedValue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.returnsValue)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.netSales)}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{res.groupBy === 'product' ? '-' : rupiah(r.collected)}</td><td style={cell}>{r.margin !== undefined ? `${rupiah(r.margin)} (${pctTxt(r.marginPct)})` : '-'}</td>
                    <td style={{ ...cell, textAlign: 'right' }}>{r.target !== undefined ? rupiah(r.target) : '-'}</td><td style={cell}>{pctTxt(r.achievementPct)}</td>
                    {res.compare && <td style={cell}>{r.deltaPct !== undefined ? pctTxt(r.deltaPct) : (r.previous === 0 ? 'baru' : '-')}</td>}
                    <td style={{ ...cell, minWidth: '120px' }}><div style={{ background: '#e9ecef', height: '10px', borderRadius: '5px' }}><div style={{ width: `${Math.max(0, (r.actual / max) * 100)}%`, background: '#d32f2f', height: '10px', borderRadius: '5px' }} /></div></td>
                  </tr>
                ))}
                {res.rows.length === 0 && <tr><td style={cell} colSpan={13}>Tidak ada data pada periode ini.</td></tr>}
              </tbody>
            </table>
          </div>
          <p style={{ fontSize: '12px', color: '#777' }}>Nilai tanpa pajak. Penerimaan pembayaran tidak dapat dipecah per produk. Baris dengan capaian &lt; 80% ditandai; catat tindak lanjutnya di tab Tindak Lanjut.</p>
        </>
      )}
    </div>
  );
}

function Targets({ mgr, ok, bad }) {
  const { data: targets, reload } = useData('/sales/targets');
  const { data: customers } = useData('/customers');
  const { data: products } = useData('/products');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const open = (x) => setForm(x ? { id: x.id, period: x.period, scope: x.scope, key: x.key, label: x.label || '', metric: x.metric, amount: x.amount } : { period: todayISO().slice(0, 7), scope: 'all', key: '', label: '', metric: 'order_value', amount: '' });
  const save = async () => {
    setBusy(true);
    let label = form.label;
    if (form.scope === 'product') label = products.find((p) => p.id === form.key)?.name || label;
    if (form.scope === 'customer') label = customers.find((c) => c.id === form.key)?.name || label;
    const body = { ...form, label, amount: Number(form.amount) };
    try { if (form.id) await api.put(`/sales/targets/${form.id}`, body); else await api.post('/sales/targets', body); setForm(null); ok('Target disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm('Hapus target?')) return; try { await api.del(`/sales/targets/${x.id}`); ok('Target dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div>
      {mgr && <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-target">+ Target baru</button>}
      <div style={{ overflowX: 'auto', marginTop: '10px' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Bulan</th><th style={headCell}>Cakupan</th><th style={headCell}>Objek</th><th style={headCell}>Ukuran</th><th style={headCell}>Target</th><th style={headCell}>Aksi</th></tr></thead>
          <tbody>
            {targets.map((x) => (
              <tr key={x.id}><td style={cell}>{x.period}</td><td style={cell}>{DIM[x.scope] || 'Keseluruhan'}</td><td style={cell}>{x.scope === 'all' ? 'Seluruh penjualan' : (x.label || x.key)}</td><td style={cell}>{METRIC[x.metric]}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.amount)}</td>
                <td style={cell}>{mgr && <><button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button><button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button></>}</td></tr>
            ))}
            {targets.length === 0 && <tr><td style={cell} colSpan={6}>Belum ada target.</td></tr>}
          </tbody>
        </table>
      </div>
      {form && (
        <Modal title={form.id ? 'Ubah target' : 'Target baru'} onClose={() => setForm(null)} width={680}>
          <Grid>
            <FormField label="Bulan *" basis="22%"><input type="month" value={form.period} onChange={(e) => setForm({ ...form, period: e.target.value })} style={inputStyle} data-testid="tg-period" /></FormField>
            <FormField label="Cakupan" basis="26%"><select value={form.scope} onChange={(e) => setForm({ ...form, scope: e.target.value, key: '' })} style={inputStyle} data-testid="tg-scope"><option value="all">Keseluruhan</option><option value="product">Produk</option><option value="customer">Pelanggan</option><option value="region">Wilayah</option><option value="sales">Sales</option></select></FormField>
            {form.scope === 'product' && <FormField label="Produk *" basis="40%"><select value={form.key} onChange={(e) => setForm({ ...form, key: e.target.value })} style={inputStyle}><option value="">— pilih —</option>{products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormField>}
            {form.scope === 'customer' && <FormField label="Pelanggan *" basis="40%"><select value={form.key} onChange={(e) => setForm({ ...form, key: e.target.value })} style={inputStyle}><option value="">— pilih —</option>{customers.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}</select></FormField>}
            {(form.scope === 'region' || form.scope === 'sales') && <FormField label={form.scope === 'region' ? 'Nama wilayah *' : 'Nama sales *'} basis="40%"><input value={form.key} onChange={(e) => setForm({ ...form, key: e.target.value, label: e.target.value })} style={inputStyle} /></FormField>}
            <FormField label="Ukuran" basis="45%"><select value={form.metric} onChange={(e) => setForm({ ...form, metric: e.target.value })} style={inputStyle}>{Object.entries(METRIC).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Target (Rp) *" basis="30%"><input type="number" min="0" value={form.amount} onChange={(e) => setForm({ ...form, amount: e.target.value })} style={inputStyle} data-testid="tg-amount" /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-target">Simpan</button>
        </Modal>
      )}
    </div>
  );
}

function Actions({ mgr, ok, bad }) {
  const { data: list, reload } = useData('/sales/actions');
  const [form, setForm] = useState(null);
  const [busy, setBusy] = useState(false);
  const open = (x) => setForm(x ? { id: x.id, title: x.title, detail: x.detail || '', scope: x.scope || '', period: x.period || '', ownerName: x.ownerName, dueDate: x.dueDate || '', status: x.status, resultNote: x.resultNote || '' } : { title: '', detail: '', scope: '', period: todayISO().slice(0, 7), ownerName: '', dueDate: '', status: 'open', resultNote: '' });
  const save = async () => {
    setBusy(true);
    try { if (form.id) await api.put(`/sales/actions/${form.id}`, form); else await api.post('/sales/actions', form); setForm(null); ok('Tindak lanjut disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm('Hapus tindak lanjut?')) return; try { await api.del(`/sales/actions/${x.id}`); ok('Dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-action">+ Tindak lanjut baru</button>
      <div style={{ overflowX: 'auto', marginTop: '10px' }}>
        <table style={tableStyle}>
          <thead><tr><th style={headCell}>Tindakan</th><th style={headCell}>Objek / periode</th><th style={headCell}>PIC</th><th style={headCell}>Tenggat</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
          <tbody>
            {list.map((x) => (
              <tr key={x.id} data-testid={`act-row-${x.title}`}><td style={cell}><b>{x.title}</b><div style={{ fontSize: '12px', color: '#666' }}>{x.detail}</div>{x.resultNote ? <div style={{ fontSize: '12px', color: '#155724' }}>Hasil: {x.resultNote}</div> : null}</td>
                <td style={cell}>{x.scope || '-'}<div style={{ fontSize: '11px', color: '#777' }}>{x.period}</div></td><td style={cell}>{x.ownerName}</td><td style={cell}>{x.dueDate ? fmtDate(x.dueDate) : '-'}</td><td style={cell}><PStatus status={x.status} /></td>
                <td style={cell}><button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button>{mgr && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}</td></tr>
            ))}
            {list.length === 0 && <tr><td style={cell} colSpan={6}>Belum ada tindak lanjut.</td></tr>}
          </tbody>
        </table>
      </div>
      {form && (
        <Modal title={form.id ? 'Ubah tindak lanjut' : 'Tindak lanjut baru'} onClose={() => setForm(null)} width={700}>
          <Grid>
            <FormField label="Tindakan perbaikan *" basis="100%"><input value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} style={inputStyle} data-testid="act-title" /></FormField>
            <FormField label="Penyimpangan / uraian" basis="100%"><textarea value={form.detail} onChange={(e) => setForm({ ...form, detail: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
            <FormField label="Objek (produk/wilayah/sales…)" basis="40%"><input value={form.scope} onChange={(e) => setForm({ ...form, scope: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Periode" basis="20%"><input value={form.period} onChange={(e) => setForm({ ...form, period: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Penanggung jawab *" basis="30%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} data-testid="act-owner" /></FormField>
            <FormField label="Tenggat" basis="25%"><input type="date" value={form.dueDate} onChange={(e) => setForm({ ...form, dueDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Status" basis="25%"><select value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })} style={inputStyle}><option value="open">Terbuka</option><option value="in_progress">Berjalan</option><option value="done">Selesai</option></select></FormField>
            <FormField label="Hasil / catatan" basis="45%"><input value={form.resultNote} onChange={(e) => setForm({ ...form, resultNote: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-action">Simpan</button>
        </Modal>
      )}
    </div>
  );
}
