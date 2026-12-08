import React, { useState, useEffect } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, ApprovalPanel, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, rupiah, fmtDate, todayISO, num, normRole,
} from '../procurement/procShared';
import { FilterBar, matches } from './salesShared';

const REASON = { damaged: 'Barang rusak', wrong_item: 'Salah barang', quality: 'Kualitas tidak sesuai', not_ordered: 'Tidak dipesan', other: 'Lainnya' };
const R_STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui'], ['received', 'Barang diterima'], ['completed', 'Selesai'], ['rejected', 'Ditolak'], ['revision', 'Perlu revisi'], ['cancelled', 'Dibatalkan']];
const C_STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui'], ['issued', 'Diterbitkan'], ['rejected', 'Ditolak'], ['cancelled', 'Dibatalkan']];
const DISP = { sellable: 'Layak jual (masuk stok)', quarantine: 'Karantina (ditahan)', reject: 'Tolak (tanpa kredit)', none: 'Tidak diterima' };

// 4.6 Return & Sales Credit Note
export default function ReturnModule({ role }) {
  const [tab, setTab] = useState('returns');
  const [msg, setMsg] = useState(null);
  const [cnFromReturn, setCnFromReturn] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="return-module">
      <h2 style={{ marginTop: 0 }}>↩️ Return & Sales Credit Note</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Retur barang atau klaim nilai: dicek terhadap kebijakan periode klaim, disetujui, diperiksa gudang (layak jual / karantina / tolak), lalu Finance menerbitkan credit note yang menyesuaikan stok dan piutang.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['returns', 'Retur & Klaim'], ['cn', 'Credit Note']]} value={tab} onChange={setTab} />
      {tab === 'returns' && <Returns role={role} ok={ok} bad={bad} onCredit={(r) => { setCnFromReturn(r); setTab('cn'); }} />}
      {tab === 'cn' && <CreditNotes role={role} ok={ok} bad={bad} fromReturn={cnFromReturn} clearFromReturn={() => setCnFromReturn(null)} />}
    </div>
  );
}

function Returns({ role, ok, bad, onCredit }) {
  const { data: list, reload, loading } = useData('/sales-returns');
  const { data: sos } = useData('/sales-orders');
  const { data: invoices } = useData('/finance/ar/invoices', true);
  const { data: warehouses } = useData('/warehouses');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [recv, setRecv] = useState(null);
  const [resolve, setResolve] = useState(null);
  const [bins, setBins] = useState([]);
  const [busy, setBusy] = useState(false);
  const rows = list.filter((x) => (!st || x.status === st) && matches(x, q, ['returnNumber', 'soNumber', 'customerName']));
  const eligible = sos.filter((s) => ['', 'approved', 'in_delivery', 'delivered', 'closed'].includes(s.status || '') && (!s.status || Number(s.deliveredQty) > 0));
  const so = form && sos.find((s) => s.id === form.soId);
  const soInvoices = invoices.filter((i) => i.soId === form?.soId && !['draft', 'cancelled'].includes(i.status));

  useEffect(() => {
    if (recv?.warehouseId) api.get(`/bin-locations?warehouseId=${recv.warehouseId}`).then(setBins).catch(() => setBins([]));
    else setBins([]);
  }, [recv?.warehouseId]); // eslint-disable-line react-hooks/exhaustive-deps

  const open = (x) => {
    if (!x) { setForm({ soId: '', invoiceId: '', kind: 'goods', reasonCode: 'damaged', reasonNote: '', returnDate: todayISO(), qty: {} }); return; }
    const qty = {}; (x.items || []).forEach((it) => { qty[it.soLine] = it.qty; });
    setForm({ id: x.id, soId: x.soId, invoiceId: x.invoiceId || '', kind: x.kind, reasonCode: x.reasonCode, reasonNote: x.reasonNote, returnDate: x.returnDate, qty });
  };
  const save = async () => {
    const items = Object.entries(form.qty).filter(([, v]) => num(v) > 0).map(([k, v]) => ({ soLine: Number(k), qty: num(v) }));
    const body = { soId: form.soId, invoiceId: form.invoiceId, kind: form.kind, reasonCode: form.reasonCode, reasonNote: form.reasonNote, returnDate: form.returnDate, items };
    setBusy(true);
    try { if (form.id) await api.put(`/sales-returns/${form.id}`, body); else await api.post('/sales-returns', body); setForm(null); ok('Retur disimpan sebagai draft.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (x, path, text, withNote) => {
    let note; if (withNote) { note = window.prompt(withNote, ''); if (note === null) return; }
    setBusy(true);
    try { await api.post(`/sales-returns/${x.id}/${path}`, withNote ? { note } : {}); ok(text); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm(`Hapus ${x.returnNumber}?`)) return; try { await api.del(`/sales-returns/${x.id}`); ok('Retur dihapus.'); await reload(); } catch (e) { bad(e.message); } };
  const startRecv = (x) => setRecv({ doc: x, warehouseId: '', note: '', lines: Object.fromEntries((x.items || []).map((it) => [it.soLine, { receivedQty: it.qty, disposition: 'sellable', binId: '', lotNo: '', serials: '', note: '' }])) });
  const doRecv = async () => {
    setBusy(true);
    try {
      await api.post(`/sales-returns/${recv.doc.id}/receive`, {
        warehouseId: recv.warehouseId, note: recv.note,
        lines: recv.doc.items.map((it) => { const l = recv.lines[it.soLine]; return { soLine: it.soLine, receivedQty: num(l.receivedQty), disposition: num(l.receivedQty) > 0 ? l.disposition : '', binId: l.binId, lotNo: l.lotNo, serialNos: l.serials.split(/[\n,]/).map((s) => s.trim()).filter(Boolean), note: l.note }; }),
      });
      setRecv(null); ok('Penerimaan retur dicatat; stok layak jual bertambah.'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const doResolve = async () => {
    setBusy(true);
    try {
      await api.post(`/sales-returns/${resolve.doc.id}/resolve`, { soLine: resolve.soLine, decision: resolve.decision, binId: resolve.binId, lotNo: resolve.lotNo, serialNos: resolve.serials.split(/[\n,]/).map((s) => s.trim()).filter(Boolean), note: resolve.note });
      setResolve(null); ok('Keputusan barang karantina dicatat.'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const setL = (soLine, p) => setRecv({ ...recv, lines: { ...recv.lines, [soLine]: { ...recv.lines[soLine], ...p } } });
  const heldItems = (x) => (x.items || []).filter((it) => Number(it.heldQty) > 0);

  const Actions = ({ x }) => (
    <>
      {['draft', 'revision', 'rejected'].includes(x.status) && <button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button>}
      {['draft', 'revision', 'rejected'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'submit', 'Retur diajukan.')} style={btn('#28a745')} data-testid={`rt-submit-${x.returnNumber}`}>Ajukan</button>}
      {x.status === 'approved' && x.kind === 'goods' && <button onClick={() => startRecv(x)} style={btn('#17a2b8')} data-testid={`rt-receive-${x.returnNumber}`}>Terima barang</button>}
      {heldItems(x).length > 0 && x.status === 'received' && <button onClick={() => { const it = heldItems(x)[0]; setResolve({ doc: x, soLine: it.soLine, item: it, decision: 'sellable', binId: '', lotNo: '', serials: '', note: '' }); setRecv(null); }} style={btn('#6f42c1')} data-testid={`rt-resolve-${x.returnNumber}`}>Putuskan karantina</button>}
      {((x.kind === 'goods' && x.status === 'received' && heldItems(x).length === 0) || (x.kind === 'claim' && x.status === 'approved')) && <button onClick={() => onCredit(x)} style={btn('#fd7e14')} data-testid={`rt-credit-${x.returnNumber}`}>Buat credit note</button>}
      {['draft', 'revision', 'rejected', 'pending_approval', 'approved'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'cancel', 'Retur dibatalkan.', 'Alasan pembatalan (wajib):')} style={btn('#6c757d')}>Batalkan</button>}
      {['draft', 'cancelled'].includes(x.status) && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}
    </>
  );

  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-return">+ Retur / klaim baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={R_STATUS} placeholder="Cari no. retur / SO / customer…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. retur</th><th style={headCell}>Tanggal</th><th style={headCell}>SO / invoice</th><th style={headCell}>Customer</th><th style={headCell}>Jenis</th><th style={headCell}>Nilai</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id} data-testid={`rt-row-${x.returnNumber}`}>
                  <td style={cell}><b>{x.returnNumber}</b></td><td style={cell}>{fmtDate(x.returnDate)}</td><td style={cell}>{x.soNumber}{x.invoiceNumber ? ` / ${x.invoiceNumber}` : ''}</td><td style={cell}>{x.customerName}</td>
                  <td style={cell}>{x.kind === 'claim' ? 'Klaim nilai' : 'Retur barang'}<div style={{ fontSize: '11px', color: '#777' }}>{REASON[x.reasonCode]}</div></td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.totalValue)}</td><td style={cell}><PStatus status={x.status} />{x.policy?.outsideWindow && <div style={{ fontSize: '11px', color: '#a71d2a' }}>di luar periode klaim</div>}</td>
                  <td style={cell}><button onClick={() => setDetail(x)} style={btn('#17a2b8')} data-testid={`rt-open-${x.returnNumber}`}>Detail</button><Actions x={x} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada retur/klaim.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? 'Ubah retur / klaim' : 'Retur / klaim baru'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Sales Order *" basis="40%"><select value={form.soId} disabled={!!form.id} onChange={(e) => setForm({ ...form, soId: e.target.value, invoiceId: '', qty: {} })} style={inputStyle} data-testid="rt-so"><option value="">— pilih SO yang sudah dikirim —</option>{eligible.map((s) => <option key={s.id} value={s.id}>{s.soNumber} — {s.customerName}</option>)}</select></FormField>
            <FormField label="Invoice terkait" basis="30%"><select value={form.invoiceId} onChange={(e) => setForm({ ...form, invoiceId: e.target.value })} style={inputStyle} data-testid="rt-invoice"><option value="">— tidak dipilih —</option>{soInvoices.map((i) => <option key={i.id} value={i.id}>{i.invoiceNumber}</option>)}</select></FormField>
            <FormField label="Jenis" basis="22%"><select value={form.kind} onChange={(e) => setForm({ ...form, kind: e.target.value })} style={inputStyle} data-testid="rt-kind"><option value="goods">Retur barang</option><option value="claim">Klaim nilai (tanpa barang kembali)</option></select></FormField>
            <FormField label="Alasan" basis="30%"><select value={form.reasonCode} onChange={(e) => setForm({ ...form, reasonCode: e.target.value })} style={inputStyle} data-testid="rt-reason">{Object.entries(REASON).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Tanggal pengajuan" basis="20%"><input type="date" max={todayISO()} value={form.returnDate} onChange={(e) => setForm({ ...form, returnDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Keterangan *" basis="100%"><input value={form.reasonNote} onChange={(e) => setForm({ ...form, reasonNote: e.target.value })} style={inputStyle} data-testid="rt-note" /></FormField>
          </Grid>
          {so && (
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Terkirim</th><th style={headCell}>Sudah diretur</th><th style={headCell}>Harga</th><th style={headCell}>Qty retur</th></tr></thead>
              <tbody>
                {(so.items || []).map((it, i) => (
                  <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{so.status ? (it.delivered ?? 0) : it.qty}</td><td style={cell}>{it.returned ?? 0}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.price)}</td>
                    <td style={cell}><input type="number" min="0" step="1" value={form.qty[i] ?? 0} onChange={(e) => setForm({ ...form, qty: { ...form.qty, [i]: e.target.value } })} style={{ ...inputStyle, width: '90px' }} data-testid={`rt-qty-${i}`} /></td></tr>
                ))}
              </tbody>
            </table>
          )}
          <div style={{ marginTop: '12px' }}><button disabled={busy || !form.soId} onClick={save} style={btn('#28a745')} data-testid="save-return">Simpan draft</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const x = list.find((r) => r.id === detail.id) || detail;
        return (
          <Modal title={`Retur ${x.returnNumber}`} onClose={() => setDetail(null)}>
            <Grid>
              <KV label="Status"><PStatus status={x.status} /></KV><KV label="Jenis">{x.kind === 'claim' ? 'Klaim nilai' : 'Retur barang'}</KV><KV label="Customer">{x.customerName}</KV>
              <KV label="SO / invoice">{x.soNumber}{x.invoiceNumber ? ` / ${x.invoiceNumber}` : ''}</KV><KV label="Alasan">{REASON[x.reasonCode]} — {x.reasonNote}</KV><KV label="Nilai">{rupiah(x.totalValue)}</KV>
              <KV label="Periode klaim">{x.policy?.deadline ? `s.d. ${fmtDate(x.policy.deadline)} (${x.policy.windowDays} hari dari ${fmtDate(x.policy.basisDate)})` : '-'}{x.policy?.outsideWindow ? ' — DI LUAR PERIODE' : ''}</KV>
              <KV label="Gudang penerima">{x.warehouseName}</KV><KV label="Credit note">{x.creditNoteNumber}</KV>
            </Grid>
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Qty diretur</th><th style={headCell}>Diterima</th><th style={headCell}>Dikreditkan</th><th style={headCell}>Ditahan</th><th style={headCell}>Disposisi</th><th style={headCell}>Nilai</th></tr></thead>
              <tbody>
                {(x.items || []).map((it, i) => (
                  <tr key={i}><td style={cell}>{it.name}<div style={{ fontSize: '11px', color: '#777' }}>{it.reason}</div></td><td style={cell}>{it.qty}</td><td style={cell}>{it.receivedQty}</td><td style={cell}>{it.acceptedQty}</td><td style={cell}>{it.heldQty}</td><td style={cell}>{DISP[it.disposition] || '-'}{it.inspectNote ? <div style={{ fontSize: '11px' }}>{it.inspectNote}</div> : null}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.amount)}</td></tr>
                ))}
              </tbody>
            </table>
            <ApprovalPanel type="sreturn" doc={x} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
            <div style={{ margin: '10px 0' }}><Actions x={x} /></div>
            <HistoryTable history={x.history} />
          </Modal>
        );
      })()}

      {recv && (
        <Modal title={`Terima barang retur ${recv.doc.returnNumber}`} onClose={() => setRecv(null)} width={1100}>
          <Grid>
            <FormField label="Gudang penerima *" basis="40%"><select value={recv.warehouseId} onChange={(e) => setRecv({ ...recv, warehouseId: e.target.value })} style={inputStyle} data-testid="rv-warehouse"><option value="">— pilih —</option>{warehouses.filter((w) => w.active !== false).map((w) => <option key={w.id} value={w.id}>{w.code ? `${w.code} — ` : ''}{w.name}</option>)}</select></FormField>
            <FormField label="Catatan" basis="55%"><input value={recv.note} onChange={(e) => setRecv({ ...recv, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Diretur</th><th style={headCell}>Qty diterima</th><th style={headCell}>Disposisi</th><th style={headCell}>Bin</th><th style={headCell}>Batch / serial (bila produk dilacak)</th><th style={headCell}>Catatan inspeksi</th></tr></thead>
            <tbody>
              {recv.doc.items.map((it) => {
                const l = recv.lines[it.soLine];
                return (
                  <tr key={it.soLine}>
                    <td style={cell}>{it.name}</td><td style={cell}>{it.qty}</td>
                    <td style={cell}><input type="number" min="0" max={it.qty} step="1" value={l.receivedQty} onChange={(e) => setL(it.soLine, { receivedQty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`rv-qty-${it.soLine}`} /></td>
                    <td style={cell}><select value={l.disposition} onChange={(e) => setL(it.soLine, { disposition: e.target.value })} style={inputStyle} data-testid={`rv-disp-${it.soLine}`}><option value="sellable">{DISP.sellable}</option><option value="quarantine">{DISP.quarantine}</option><option value="reject">{DISP.reject}</option></select></td>
                    <td style={cell}><select value={l.binId} onChange={(e) => setL(it.soLine, { binId: e.target.value })} style={inputStyle}><option value="">— tanpa bin —</option>{bins.map((b) => <option key={b.id} value={b.id}>{[b.zone, b.rack, b.code].filter(Boolean).join('/')}</option>)}</select></td>
                    <td style={cell}><input placeholder="No. batch" value={l.lotNo} onChange={(e) => setL(it.soLine, { lotNo: e.target.value })} style={{ ...inputStyle, marginBottom: '4px' }} /><input placeholder="Serial (pisahkan koma)" value={l.serials} onChange={(e) => setL(it.soLine, { serials: e.target.value })} style={inputStyle} /></td>
                    <td style={cell}><input value={l.note} onChange={(e) => setL(it.soLine, { note: e.target.value })} style={inputStyle} /></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          <div style={{ marginTop: '12px' }}><button disabled={busy || !recv.warehouseId} onClick={doRecv} style={btn('#28a745')} data-testid="confirm-receive">Simpan penerimaan</button></div>
        </Modal>
      )}
      {resolve && (
        <Modal title={`Barang karantina — ${resolve.item.name} (${resolve.item.heldQty})`} onClose={() => setResolve(null)} width={640}>
          <Grid>
            <FormField label="Keputusan" basis="45%"><select value={resolve.decision} onChange={(e) => setResolve({ ...resolve, decision: e.target.value })} style={inputStyle} data-testid="rs-decision"><option value="sellable">Layak jual (masuk stok)</option><option value="reject">Tolak (kredit dibatalkan untuk barang ini)</option></select></FormField>
            {resolve.decision === 'sellable' && <FormField label="Batch" basis="45%"><input value={resolve.lotNo} onChange={(e) => setResolve({ ...resolve, lotNo: e.target.value })} style={inputStyle} /></FormField>}
            {resolve.decision === 'sellable' && <FormField label="Serial" basis="100%"><input value={resolve.serials} onChange={(e) => setResolve({ ...resolve, serials: e.target.value })} style={inputStyle} /></FormField>}
            <FormField label="Catatan inspeksi *" basis="100%"><input value={resolve.note} onChange={(e) => setResolve({ ...resolve, note: e.target.value })} style={inputStyle} data-testid="rs-note" /></FormField>
          </Grid>
          <button disabled={busy || !resolve.note.trim()} onClick={doResolve} style={btn('#28a745')} data-testid="confirm-resolve">Simpan keputusan</button>
        </Modal>
      )}
    </div>
  );
}

function CreditNotes({ role, ok, bad, fromReturn, clearFromReturn }) {
  const mgr = ['manager', 'admin', 'super_admin'].includes(normRole(role));
  const { data: list, reload, loading } = useData('/credit-notes');
  const { data: invoices } = useData('/finance/ar/invoices');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [busy, setBusy] = useState(false);
  const rows = list.filter((x) => (!st || x.status === st) && matches(x, q, ['cnNumber', 'invoiceNumber', 'customerName']));
  const usable = invoices.filter((i) => ['issued', 'partial', 'paid'].includes(i.status));

  useEffect(() => {
    if (fromReturn) {
      setForm({ type: 'return', returnId: fromReturn.id, returnNumber: fromReturn.returnNumber, invoiceId: fromReturn.invoiceId || '', date: todayISO(), reason: fromReturn.reasonNote || '', items: [] });
      clearFromReturn();
    }
  }, [fromReturn]); // eslint-disable-line react-hooks/exhaustive-deps

  const setF = (p) => setForm({ ...form, ...p });
  const setItem = (i, p) => setF({ items: form.items.map((it, idx) => (idx === i ? { ...it, ...p } : it)) });
  const open = (x) => setForm(x ? { id: x.id, type: x.type, returnId: x.returnId || '', returnNumber: x.returnNumber || '', invoiceId: x.invoiceId, date: x.date, reason: x.reason || '', items: x.returnId ? [] : (x.items || []).map((it) => ({ description: it.description, qty: it.qty, price: it.price })) } : { type: 'price_correction', returnId: '', invoiceId: '', date: todayISO(), reason: '', items: [{ description: '', qty: 1, price: '' }] });
  const save = async () => {
    setBusy(true);
    const body = { type: form.type, invoiceId: form.invoiceId, returnId: form.returnId, date: form.date, reason: form.reason, items: form.items.map((it) => ({ description: it.description, qty: num(it.qty), price: num(it.price) })) };
    try { if (form.id) await api.put(`/credit-notes/${form.id}`, body); else await api.post('/credit-notes', body); setForm(null); ok('Credit note disimpan sebagai draft.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (x, path, text, withNote) => {
    let note; if (withNote) { note = window.prompt(withNote, ''); if (note === null) return; }
    setBusy(true);
    try { const r = await api.post(`/credit-notes/${x.id}/${path}`, withNote ? { note } : {}); ok(r?.warning ? `${text} Peringatan: ${r.warning}` : text); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (x) => { if (!window.confirm(`Hapus ${x.cnNumber}?`)) return; try { await api.del(`/credit-notes/${x.id}`); ok('Credit note dihapus.'); await reload(); } catch (e) { bad(e.message); } };

  const Actions = ({ x }) => (
    <>
      {['draft', 'revision', 'rejected'].includes(x.status) && <button onClick={() => open(x)} style={btn('#ffc107', '#000')}>Ubah</button>}
      {['draft', 'revision', 'rejected'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'submit', 'Credit note diproses.')} style={btn('#28a745')} data-testid={`cn-submit-${x.cnNumber}`}>Ajukan</button>}
      {x.status === 'approved' && mgr && <button disabled={busy} onClick={() => { if (window.confirm(`Terbitkan ${x.cnNumber}? Piutang berkurang dan jurnal diposting.`)) act(x, 'issue', 'Credit note diterbitkan.'); }} style={btn('#fd7e14')} data-testid={`cn-issue-${x.cnNumber}`}>Terbitkan</button>}
      {['draft', 'revision', 'rejected', 'pending_approval', 'approved'].includes(x.status) && <button disabled={busy} onClick={() => act(x, 'cancel', 'Credit note dibatalkan.', 'Alasan pembatalan (wajib):')} style={btn('#6c757d')}>Batalkan</button>}
      {['draft', 'cancelled'].includes(x.status) && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}
    </>
  );

  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-cn">+ Credit note koreksi nilai</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={C_STATUS} placeholder="Cari no. CN / invoice / customer…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. CN</th><th style={headCell}>Tanggal</th><th style={headCell}>Invoice</th><th style={headCell}>Customer</th><th style={headCell}>Jenis</th><th style={headCell}>Total</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id} data-testid={`cn-row-${x.cnNumber}`}>
                  <td style={cell}><b>{x.cnNumber}</b></td><td style={cell}>{fmtDate(x.date)}</td><td style={cell}>{x.invoiceNumber}{x.returnNumber ? <div style={{ fontSize: '11px' }}>retur {x.returnNumber}</div> : null}</td><td style={cell}>{x.customerName}</td>
                  <td style={cell}>{{ return: 'Retur barang', price_correction: 'Koreksi harga', other: 'Lainnya' }[x.type]}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.total)}</td><td style={cell}><PStatus status={x.status} /></td>
                  <td style={cell}><button onClick={() => setDetail(x)} style={btn('#17a2b8')} data-testid={`cn-open-${x.cnNumber}`}>Detail</button><Actions x={x} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada credit note.</td></tr>}
            </tbody>
          </table>
        </div>
      )}
      {form && (
        <Modal title={form.id ? 'Ubah credit note' : 'Credit note baru'} onClose={() => setForm(null)} width={860}>
          <Grid>
            <FormField label="Invoice *" basis="40%"><select value={form.invoiceId} onChange={(e) => setF({ invoiceId: e.target.value })} style={inputStyle} data-testid="cn-invoice"><option value="">— pilih invoice terbit —</option>{usable.map((i) => <option key={i.id} value={i.id}>{i.invoiceNumber} — {i.customerName} ({rupiah(i.total)})</option>)}</select></FormField>
            <FormField label="Jenis" basis="20%"><select value={form.type} disabled={!!form.returnId} onChange={(e) => setF({ type: e.target.value })} style={inputStyle}><option value="price_correction">Koreksi harga</option><option value="other">Lainnya</option><option value="return">Retur barang</option></select></FormField>
            <FormField label="Tanggal" basis="16%"><input type="date" max={todayISO()} value={form.date} onChange={(e) => setF({ date: e.target.value })} style={inputStyle} /></FormField>
            {form.returnId && <FormField label="Retur"><input value={form.returnNumber} disabled style={inputStyle} /></FormField>}
            <FormField label="Alasan *" basis="100%"><input value={form.reason} onChange={(e) => setF({ reason: e.target.value })} style={inputStyle} data-testid="cn-reason" /></FormField>
          </Grid>
          {form.returnId ? <p style={{ fontSize: '13px', color: '#666' }}>Baris dan nilai diambil otomatis dari barang retur yang diterima/disetujui.</p> : (
            <>
              <table style={tableStyle}>
                <thead><tr><th style={headCell}>Uraian</th><th style={headCell}>Qty</th><th style={headCell}>Harga</th><th style={headCell}>Jumlah</th><th style={headCell} /></tr></thead>
                <tbody>
                  {form.items.map((it, i) => (
                    <tr key={i}>
                      <td style={cell}><input value={it.description} onChange={(e) => setItem(i, { description: e.target.value })} style={inputStyle} data-testid={`cn-desc-${i}`} /></td>
                      <td style={cell}><input type="number" min="1" step="1" value={it.qty} onChange={(e) => setItem(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`cn-qty-${i}`} /></td>
                      <td style={cell}><input type="number" min="0" value={it.price} onChange={(e) => setItem(i, { price: e.target.value })} style={{ ...inputStyle, width: '130px' }} data-testid={`cn-price-${i}`} /></td>
                      <td style={{ ...cell, textAlign: 'right' }}>{rupiah(num(it.qty) * num(it.price))}</td>
                      <td style={cell}><button onClick={() => setF({ items: form.items.filter((_, idx) => idx !== i) })} style={btn('#dc3545')}>Hapus</button></td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <button onClick={() => setF({ items: [...form.items, { description: '', qty: 1, price: '' }] })} style={{ ...btn('#17a2b8'), marginTop: '8px' }}>+ Baris</button>
            </>
          )}
          <p style={{ fontSize: '12px', color: '#777' }}>Pajak mengikuti invoice. Nilai credit note tidak boleh melebihi sisa nilai invoice yang dapat dikreditkan.</p>
          <div style={{ marginTop: '12px' }}><button disabled={busy || !form.invoiceId} onClick={save} style={btn('#28a745')} data-testid="save-cn">Simpan draft</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}
      {detail && (() => {
        const x = list.find((r) => r.id === detail.id) || detail;
        return (
          <Modal title={`Credit note ${x.cnNumber}`} onClose={() => setDetail(null)} width={860}>
            <Grid>
              <KV label="Status"><PStatus status={x.status} /></KV><KV label="Customer">{x.customerName}</KV><KV label="Invoice">{x.invoiceNumber}</KV><KV label="Retur">{x.returnNumber}</KV>
              <KV label="Tanggal">{fmtDate(x.date)}</KV><KV label="Alasan">{x.reason}</KV><KV label="Jurnal">{x.journalNumber}</KV>
              {x.status === 'issued' && <KV label="Penerapan">{`mengurangi piutang ${rupiah(x.appliedToInvoice)}${Number(x.customerCredit) > 0 ? `, saldo kredit pelanggan ${rupiah(x.customerCredit)}` : ''}`}</KV>}
            </Grid>
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Uraian</th><th style={headCell}>Qty</th><th style={headCell}>Harga</th><th style={headCell}>Jumlah</th></tr></thead>
              <tbody>
                {(x.items || []).map((it, i) => <tr key={i}><td style={cell}>{it.description}</td><td style={cell}>{it.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.price)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(it.amount)}</td></tr>)}
                <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Subtotal</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.subtotal)}</td></tr>
                <tr><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Pajak {x.taxPercent}%</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.taxAmount)}</td></tr>
                <tr style={{ fontWeight: 600 }}><td colSpan={3} style={{ ...cell, textAlign: 'right' }}>Total</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.total)}</td></tr>
              </tbody>
            </table>
            <ApprovalPanel type="creditnote" doc={x} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
            <div style={{ margin: '10px 0' }}><Actions x={x} /></div>
            <HistoryTable history={x.history} />
          </Modal>
        );
      })()}
    </div>
  );
}
