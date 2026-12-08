import React, { useState } from 'react';
import { api } from '../../api';
import {
  useData, Notice, Modal, PStatus, FormField, Grid, KV, HistoryTable, btn, inputStyle, cell, headCell, tableStyle, fmtDate, fmtTime, todayISO,
} from '../procurement/procShared';
import { FilterBar, matches } from './salesShared';

const STATUS = [['draft', 'Draft'], ['picking', 'Picking'], ['packed', 'Dikemas'], ['shipped', 'Dikirim'], ['delivered', 'Diterima pelanggan'], ['cancelled', 'Dibatalkan']];

// 4.4 Delivery Order: SO → DO → picking → packing → validasi → kirim → bukti serah terima
export default function DeliveryModule() {
  const { data: list, reload, loading } = useData('/delivery-orders');
  const { data: warehouses } = useData('/warehouses');
  const [deliverable, setDeliverable] = useState(null);
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [dlg, setDlg] = useState(null); // {kind: pack|ship|deliver, doc, ...}
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const rows = list.filter((x) => (!st || x.status === st) && matches(x, q, ['doNumber', 'soNumber', 'customerName']));
  const warehouse = (id) => warehouses.find((w) => w.id === id);

  const openNew = async () => {
    try { setDeliverable(await api.get('/delivery-orders/deliverable')); } catch (e) { bad(e.message); return; }
    setForm({ soId: '', warehouseId: '', plannedDate: todayISO(), shipTo: '', carrier: '', notes: '', qty: {} });
  };
  const so = form && deliverable?.find((s) => s.soId === form.soId);
  const pickSO = (soId) => {
    const s = deliverable.find((x) => x.soId === soId);
    const qty = {};
    (s?.lines || []).forEach((l) => { qty[l.soLine] = l.remaining; });
    setForm({ ...form, soId, shipTo: s?.shipTo || '', qty });
  };
  const create = async () => {
    const items = Object.entries(form.qty).filter(([, v]) => Number(v) > 0).map(([k, v]) => ({ soLine: Number(k), qty: Number(v) }));
    setBusy(true);
    try {
      await api.post('/delivery-orders', { soId: form.soId, warehouseId: form.warehouseId, plannedDate: form.plannedDate, shipTo: form.shipTo, carrier: form.carrier, notes: form.notes, items });
      setForm(null); ok('Delivery Order dibuat (draft). Lokasi pengambilan dialokasikan otomatis (FEFO/FIFO).'); await reload();
    } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const act = async (x, path, body, text) => {
    setBusy(true);
    try { await api.post(`/delivery-orders/${x.id}/${path}`, body || {}); ok(text); setDlg(null); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const cancel = (x) => { const note = window.prompt('Alasan pembatalan (wajib):', ''); if (note !== null) act(x, 'cancel', { note }, 'DO dibatalkan.'); };
  const del = async (x) => { if (!window.confirm(`Hapus ${x.doNumber}?`)) return; try { await api.del(`/delivery-orders/${x.id}`); ok('DO dihapus.'); await reload(); } catch (e) { bad(e.message); } };

  const Actions = ({ x }) => (
    <>
      {x.status === 'draft' && <button disabled={busy} onClick={() => act(x, 'pick', {}, 'Picking dimulai; stok diperiksa ulang.')} style={btn('#17a2b8')} data-testid={`do-pick-${x.doNumber}`}>Mulai picking</button>}
      {x.status === 'picking' && <button onClick={() => setDlg({ kind: 'pack', doc: x, packages: 1, weightKg: 0, note: '' })} style={btn('#6f42c1')} data-testid={`do-pack-${x.doNumber}`}>Kemas</button>}
      {x.status === 'packed' && <button onClick={() => setDlg({ kind: 'ship', doc: x, verified: false, carrier: x.carrier || '', trackingNo: '', vehicleNo: '', driverName: '', note: '', serials: {} })} style={btn('#28a745')} data-testid={`do-ship-${x.doNumber}`}>Validasi & kirim</button>}
      {x.status === 'shipped' && <button onClick={() => setDlg({ kind: 'deliver', doc: x, receiverName: '', receivedDate: todayISO(), proofRef: '', note: '' })} style={btn('#28a745')} data-testid={`do-deliver-${x.doNumber}`}>Konfirmasi diterima</button>}
      {['draft', 'picking', 'packed'].includes(x.status) && <button onClick={() => cancel(x)} style={btn('#6c757d')}>Batalkan</button>}
      {['draft', 'cancelled'].includes(x.status) && <button onClick={() => del(x)} style={btn('#dc3545')}>Hapus</button>}
    </>
  );

  return (
    <div data-testid="delivery-module">
      <h2 style={{ marginTop: 0 }}>🚚 Delivery Order</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Instruksi gudang untuk mengirim barang sesuai SO. Stok keluar diposting saat petugas memvalidasi dan mengirim; qty terkirim pada SO bertambah dan menjadi dasar penagihan.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={openNew} style={btn('#28a745')} data-testid="add-do">+ Delivery Order baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. DO / SO / customer…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. DO</th><th style={headCell}>SO</th><th style={headCell}>Customer</th><th style={headCell}>Gudang</th><th style={headCell}>Rencana kirim</th><th style={headCell}>Qty</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((x) => (
                <tr key={x.id} data-testid={`do-row-${x.doNumber}`}>
                  <td style={cell}><b>{x.doNumber}</b></td><td style={cell}>{x.soNumber}</td><td style={cell}>{x.customerName}</td><td style={cell}>{x.warehouseName}</td>
                  <td style={cell}>{fmtDate(x.plannedDate)}</td><td style={cell}>{x.totalQty}</td><td style={cell}><PStatus status={x.status} /></td>
                  <td style={cell}><button onClick={() => setDetail(x)} style={btn('#17a2b8')}>Detail</button><Actions x={x} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada Delivery Order.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title="Delivery Order baru" onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Sales Order *" basis="45%"><select value={form.soId} onChange={(e) => pickSO(e.target.value)} style={inputStyle} data-testid="do-so"><option value="">— pilih SO yang siap kirim —</option>{(deliverable || []).map((s) => <option key={s.soId} value={s.soId}>{s.soNumber} — {s.customerName}</option>)}</select></FormField>
            <FormField label="Gudang asal *"><select value={form.warehouseId} onChange={(e) => setForm({ ...form, warehouseId: e.target.value })} style={inputStyle} data-testid="do-warehouse"><option value="">— pilih —</option>{warehouses.filter((w) => w.active !== false).map((w) => <option key={w.id} value={w.id}>{w.code ? `${w.code} — ` : ''}{w.name}</option>)}</select></FormField>
            <FormField label="Rencana kirim"><input type="date" value={form.plannedDate} onChange={(e) => setForm({ ...form, plannedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Pengangkut"><input value={form.carrier} onChange={(e) => setForm({ ...form, carrier: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Alamat pengiriman" basis="100%"><input value={form.shipTo} onChange={(e) => setForm({ ...form, shipTo: e.target.value })} style={inputStyle} data-testid="do-shipto" /></FormField>
          </Grid>
          {so && (
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Pesanan</th><th style={headCell}>Terkirim</th><th style={headCell}>Dalam DO lain</th><th style={headCell}>Sisa</th><th style={headCell}>Stok total</th><th style={headCell}>Qty dikirim</th></tr></thead>
              <tbody>
                {so.lines.map((l) => (
                  <tr key={l.soLine}>
                    <td style={cell}>{l.name}</td><td style={cell}>{l.qty}</td><td style={cell}>{l.delivered}</td><td style={cell}>{l.planned}</td><td style={cell}>{l.remaining}</td><td style={cell}>{l.stock}</td>
                    <td style={cell}><input type="number" min="0" max={l.remaining} step="1" value={form.qty[l.soLine] ?? 0} onChange={(e) => setForm({ ...form, qty: { ...form.qty, [l.soLine]: e.target.value } })} style={{ ...inputStyle, width: '90px' }} data-testid={`do-qty-${l.soLine}`} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy || !form.soId || !form.warehouseId} onClick={create} style={btn('#28a745')} data-testid="save-do">Buat DO</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const x = list.find((r) => r.id === detail.id) || detail;
        return (
          <Modal title={`Delivery Order ${x.doNumber}`} onClose={() => setDetail(null)}>
            <Grid>
              <KV label="Status"><PStatus status={x.status} /></KV><KV label="SO">{x.soNumber}</KV><KV label="Customer">{x.customerName}</KV><KV label="Gudang">{x.warehouseName || warehouse(x.warehouseId)?.name}</KV>
              <KV label="Alamat kirim">{x.shipTo}</KV><KV label="Pengangkut">{[x.carrier, x.vehicleNo, x.driverName].filter(Boolean).join(' · ')}</KV><KV label="No. resi">{x.trackingNo}</KV>
              <KV label="Kemasan">{x.packages ? `${x.packages} kemasan, ${x.weightKg || 0} kg` : '-'}</KV><KV label="Dikirim">{x.shippedAt ? fmtTime(x.shippedAt) : '-'}</KV><KV label="Divalidasi oleh">{x.validatedByName}</KV>
              {x.cogsValue !== undefined && <KV label="Harga pokok keluar">{`Rp ${Number(x.cogsValue).toLocaleString('id-ID')}`}</KV>}
            </Grid>
            <table style={tableStyle}>
              <thead><tr><th style={headCell}>Produk</th><th style={headCell}>Qty</th><th style={headCell}>Lokasi pengambilan (bin / batch)</th><th style={headCell}>Serial</th></tr></thead>
              <tbody>
                {(x.items || []).map((it, i) => (
                  <tr key={i}><td style={cell}>{it.name}<div style={{ fontSize: '11px', color: '#777' }}>{it.sku}</div></td><td style={cell}>{it.qty}</td>
                    <td style={cell}>{(it.picks || []).map((p, k) => <div key={k}>{p.qty} × {p.binId || 'tanpa bin'}{p.lotNo ? ` / batch ${p.lotNo}` : ''}</div>)}</td>
                    <td style={cell}>{(it.serialNos || []).join(', ') || (it.tracking === 'serial' ? 'wajib saat kirim' : '-')}</td></tr>
                ))}
              </tbody>
            </table>
            {x.pod && <div style={{ border: '1px solid #28a745', background: '#f1fbf3', borderRadius: '6px', padding: '8px 12px', margin: '10px 0', fontSize: '13px' }}><b>Bukti serah terima:</b> diterima {x.pod.receiverName} pada {fmtDate(x.pod.receivedDate)}{x.pod.proofRef ? ` · ref ${x.pod.proofRef}` : ''}{x.pod.note ? ` · ${x.pod.note}` : ''}</div>}
            <div style={{ margin: '10px 0' }}><Actions x={x} /></div>
            <HistoryTable history={x.history} />
          </Modal>
        );
      })()}

      {dlg?.kind === 'pack' && (
        <Modal title={`Kemas ${dlg.doc.doNumber}`} onClose={() => setDlg(null)} width={520}>
          <Grid>
            <FormField label="Jumlah kemasan" basis="45%"><input type="number" min="1" step="1" value={dlg.packages} onChange={(e) => setDlg({ ...dlg, packages: e.target.value })} style={inputStyle} data-testid="pack-count" /></FormField>
            <FormField label="Berat total (kg)" basis="45%"><input type="number" min="0" value={dlg.weightKg} onChange={(e) => setDlg({ ...dlg, weightKg: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <FormField label="Catatan" basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={() => act(dlg.doc, 'pack', { packages: Number(dlg.packages), weightKg: Number(dlg.weightKg || 0), note: dlg.note }, 'DO dikemas.')} style={btn('#28a745')} data-testid="confirm-pack">Simpan</button></div>
        </Modal>
      )}
      {dlg?.kind === 'ship' && (
        <Modal title={`Validasi & kirim ${dlg.doc.doNumber}`} onClose={() => setDlg(null)} width={680}>
          <p style={{ fontSize: '13px' }}>Periksa fisik barang terhadap daftar di bawah. Setelah dikirim, stok keluar diposting dan tidak dapat dibatalkan (gunakan retur).</p>
          <ul style={{ fontSize: '13px' }}>{dlg.doc.items.map((it, i) => <li key={i}>{it.qty} × {it.name}</li>)}</ul>
          {dlg.doc.items.filter((it) => it.tracking === 'serial').map((it) => (
            <FormField key={it.soLine} label={`Nomor serial ${it.name} (${it.qty}, pisahkan dengan koma / baris baru)`} basis="100%">
              <textarea value={dlg.serials[it.soLine] || ''} onChange={(e) => setDlg({ ...dlg, serials: { ...dlg.serials, [it.soLine]: e.target.value } })} style={{ ...inputStyle, minHeight: '48px' }} />
            </FormField>
          ))}
          <Grid>
            <FormField label="Pengangkut" basis="45%"><input value={dlg.carrier} onChange={(e) => setDlg({ ...dlg, carrier: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="No. resi" basis="45%"><input value={dlg.trackingNo} onChange={(e) => setDlg({ ...dlg, trackingNo: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="No. kendaraan" basis="45%"><input value={dlg.vehicleNo} onChange={(e) => setDlg({ ...dlg, vehicleNo: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Pengemudi" basis="45%"><input value={dlg.driverName} onChange={(e) => setDlg({ ...dlg, driverName: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <label style={{ display: 'block', margin: '10px 0' }}><input type="checkbox" checked={dlg.verified} onChange={(e) => setDlg({ ...dlg, verified: e.target.checked })} data-testid="ship-verified" /> <b>Saya telah memvalidasi kesesuaian barang sebelum keluar</b></label>
          <button disabled={busy || !dlg.verified} data-testid="confirm-ship" style={btn('#28a745')} onClick={() => act(dlg.doc, 'ship', {
            verified: dlg.verified, carrier: dlg.carrier, trackingNo: dlg.trackingNo, vehicleNo: dlg.vehicleNo, driverName: dlg.driverName, note: dlg.note,
            lines: dlg.doc.items.filter((it) => it.tracking === 'serial').map((it) => ({ soLine: it.soLine, serialNos: (dlg.serials[it.soLine] || '').split(/[\n,]/).map((s) => s.trim()).filter(Boolean) })),
          }, 'Barang dikirim; stok keluar diposting dan qty terkirim SO diperbarui.')}>Kirim barang</button>
        </Modal>
      )}
      {dlg?.kind === 'deliver' && (
        <Modal title={`Bukti serah terima ${dlg.doc.doNumber}`} onClose={() => setDlg(null)} width={560}>
          <Grid>
            <FormField label="Nama penerima *" basis="45%"><input value={dlg.receiverName} onChange={(e) => setDlg({ ...dlg, receiverName: e.target.value })} style={inputStyle} data-testid="pod-receiver" /></FormField>
            <FormField label="Tanggal terima" basis="45%"><input type="date" value={dlg.receivedDate} onChange={(e) => setDlg({ ...dlg, receivedDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Referensi bukti (no. surat jalan / foto)" basis="100%"><input value={dlg.proofRef} onChange={(e) => setDlg({ ...dlg, proofRef: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="100%"><input value={dlg.note} onChange={(e) => setDlg({ ...dlg, note: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ marginTop: '12px' }}><button disabled={busy || !dlg.receiverName.trim()} onClick={() => act(dlg.doc, 'deliver', { receiverName: dlg.receiverName, receivedDate: dlg.receivedDate, proofRef: dlg.proofRef, note: dlg.note }, 'Penerimaan oleh pelanggan dicatat.')} style={btn('#28a745')} data-testid="confirm-deliver">Simpan</button></div>
        </Modal>
      )}
    </div>
  );
}
