import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, rupiah, fmtDate, fmtTime, cell, headCell,
  tableStyle, todayISO, normRole,
} from '../procurement/procShared';
import { useInvRef, parseList, TRACK_LABEL } from './invShared';

const blankLine = () => ({ productId: '', fromBinId: '', lotNo: '', toBinId: '', qty: '', serials: '', note: '' });

export default function TransferModule({ role }) {
  const [tab, setTab] = useState('trf');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🔁 Stock Transfer Antar-Gudang</h2>
      <p style={{ color: '#666' }}>Permintaan → approval → pengeluaran di gudang asal (stok in transit) → penerimaan & pemeriksaan di gudang tujuan → penyelesaian selisih/kerusakan.</p>
      <TabBar tabs={[['trf', 'Dokumen transfer'], ['transit', 'Stok dalam perjalanan']]} value={tab} onChange={setTab} />
      {tab === 'trf' ? <Transfers role={normRole(role)} /> : <Transit />}
    </div>
  );
}

function Transfers({ role }) {
  const ref = useInvRef();
  const trs = useData('/stock-transfers');
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState({ fromWarehouseId: '', toWarehouseId: '', neededDate: '', notes: '' });
  const [lines, setLines] = useState([blankLine()]);
  const [avail, setAvail] = useState({});
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const open = (t) => {
    if (t) {
      setEditing(t.id);
      setForm({ fromWarehouseId: t.fromWarehouseId, toWarehouseId: t.toWarehouseId, neededDate: t.neededDate || '', notes: t.notes || '' });
      setLines((t.items || []).map((it) => ({ productId: it.productId, fromBinId: it.fromBinId || '', lotNo: it.lotNo || '', toBinId: it.toBinId || '', qty: it.qty, serials: (it.serialNos || []).join(', '), note: it.note || '' })));
    } else { setEditing(null); setForm({ fromWarehouseId: '', toWarehouseId: '', neededDate: '', notes: '' }); setLines([blankLine()]); }
    setAvail({}); setShow(true); setDetail(null); setMsg(null);
  };
  const setLine = (i, patch) => setLines(lines.map((l, k) => (k === i ? { ...l, ...patch } : l)));
  const loadAvail = async (pid, wh) => {
    if (!pid || !wh) return;
    try { const rows = await api.get(`/inventory/availability?warehouseId=${wh}&productId=${pid}`); setAvail((a) => ({ ...a, [pid]: rows })); } catch { /* abaikan */ }
  };
  const save = async () => {
    try {
      const body = { ...form, items: lines.map((l) => ({ productId: l.productId, fromBinId: l.fromBinId, toBinId: l.toBinId, lotNo: l.lotNo, qty: Number(l.qty), serialNos: parseList(l.serials), note: l.note })) };
      const saved = editing ? await api.put(`/stock-transfers/${editing}`, body) : await api.post('/stock-transfers', body);
      await trs.reload(); setShow(false); setDetail(saved); ok(`Transfer ${saved.transferNumber} tersimpan sebagai draft.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await trs.reload();
    try { setDetail(await api.get(`/stock-transfers/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {trs.error && <Notice msg={{ type: 'err', text: trs.error }} onClose={() => {}} />}
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-transfer">+ Permintaan transfer</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah transfer' : 'Transfer baru'}</h3>
          <Grid>
            <FormField label="Gudang asal *" basis="24%"><select value={form.fromWarehouseId} onChange={(e) => { setForm({ ...form, fromWarehouseId: e.target.value }); lines.forEach((l) => loadAvail(l.productId, e.target.value)); }} style={inputStyle} data-testid="tr-from"><option value="">— pilih —</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
            <FormField label="Gudang tujuan *" basis="24%"><select value={form.toWarehouseId} onChange={(e) => setForm({ ...form, toWarehouseId: e.target.value })} style={inputStyle} data-testid="tr-to"><option value="">— pilih —</option>{ref.whs.filter((w) => w.id !== form.fromWarehouseId).map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
            <FormField label="Dibutuhkan tanggal" basis="16%"><input type="date" value={form.neededDate} onChange={(e) => setForm({ ...form, neededDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Catatan" basis="30%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ overflowX: 'auto' }}>
            <table style={tableStyle}>
              <thead><tr>{['Material', 'Stok asal (bin · batch)', 'Qty', 'Bin tujuan', 'Serial', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>
                {lines.map((l, i) => {
                  const trk = ref.trackOf(l.productId);
                  return (
                    <tr key={i}>
                      <td style={cell}><select value={l.productId} onChange={(e) => { setLine(i, { productId: e.target.value, fromBinId: '', lotNo: '' }); loadAvail(e.target.value, form.fromWarehouseId); }} style={inputStyle} data-testid={`tr-prod-${i}`}><option value="">— pilih —</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>{l.productId && <div style={{ fontSize: '11px', color: '#777' }}>{TRACK_LABEL[trk]}</div>}</td>
                      <td style={cell}>
                        <select value={`${l.fromBinId}|${l.lotNo}`} onChange={(e) => { const [b, lot] = e.target.value.split('|'); setLine(i, { fromBinId: b, lotNo: lot }); }} style={inputStyle} data-testid={`tr-avail-${i}`}>
                          <option value="|">— pilih —</option>
                          {(avail[l.productId] || []).filter((a) => a.available).map((a, k) => <option key={k} value={`${a.binId}|${a.lotNo}`}>{a.binCode || 'tanpa bin'} · {a.lotNo || '-'} · {a.qty}</option>)}
                        </select>
                      </td>
                      <td style={cell}><input type="number" min="1" value={l.qty} onChange={(e) => setLine(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`tr-qty-${i}`} /></td>
                      <td style={cell}><select value={l.toBinId} onChange={(e) => setLine(i, { toBinId: e.target.value })} style={inputStyle} data-testid={`tr-tobin-${i}`}><option value="">— pilih —</option>{ref.binsOf(form.toWarehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></td>
                      <td style={cell}>{trk === 'serial' ? <input value={l.serials} onChange={(e) => setLine(i, { serials: e.target.value })} placeholder="serial, pisah koma" style={{ ...inputStyle, width: '200px' }} data-testid={`tr-serials-${i}`} /> : '-'}</td>
                      <td style={cell}><button onClick={() => setLines(lines.filter((_, k) => k !== i))} style={btn('#dc3545')}>×</button></td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <button onClick={() => setLines([...lines, blankLine()])} style={{ ...btn('#17a2b8'), marginTop: '6px' }}>+ Baris</button>
          <div style={{ marginTop: '10px' }}><button onClick={save} style={btn('#007bff')} data-testid="tr-save">Simpan draft</button><button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button></div>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'Asal', 'Tujuan', 'Baris', 'Nilai', 'Status', 'Selisih', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {trs.data.map((t) => (
              <tr key={t.id} data-testid={`tr-row-${t.transferNumber}`}>
                <td style={cell}><b>{t.transferNumber}</b></td><td style={cell}>{t.fromWarehouseName}</td><td style={cell}>{t.toWarehouseName}</td><td style={cell}>{(t.items || []).length}</td>
                <td style={{ ...cell, textAlign: 'right' }}>{rupiah(t.totalValue ?? t.estimatedValue)}</td><td style={cell}><PStatus status={t.status} /></td>
                <td style={cell}>{t.discrepancyStatus === 'open' ? <span style={{ color: '#a71d2a' }}>⚠ terbuka</span> : t.discrepancyStatus === 'resolved' ? 'selesai' : '-'}</td>
                <td style={cell}><button onClick={() => reload(t.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {trs.data.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada transfer.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <TrDetail t={detail} role={role} ref2={ref} onClose={() => setDetail(null)} onEdit={() => open(detail)} onChanged={(x) => reload(detail.id, x)} onError={err} onDeleted={async () => { await trs.reload(); setDetail(null); ok('Transfer dihapus.'); }} />}
    </div>
  );
}

function TrDetail({ t, role, ref2, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [busy, setBusy] = useState(false);
  const [rc, setRc] = useState(() => (t.items || []).map((it) => ({ receivedQty: it.sentQty ?? it.qty, damagedQty: 0, toBinId: it.toBinId || '', serials: (it.serialNos || []).join(', '), note: '' })));
  const [res, setRes] = useState({ action: 'write_off', note: '', binId: '' });
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  const post = (path, body, text) => run(() => api.post(`/stock-transfers/${t.id}${path}`, body), text);
  const setR = (i, patch) => setRc(rc.map((x, k) => (k === i ? { ...x, ...patch } : x)));
  const editable = ['draft', 'revision'].includes(t.status);
  return (
    <Modal title={`Transfer ${t.transferNumber}`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={t.status} /></KV><KV label="Asal">{t.fromWarehouseName}</KV><KV label="Tujuan">{t.toWarehouseName}</KV>
        <KV label="Dibutuhkan">{t.neededDate ? fmtDate(t.neededDate) : '-'}</KV><KV label="Nilai">{rupiah(t.totalValue ?? t.estimatedValue)}</KV>
        {t.dispatchedAt && <KV label="Dikirim">{fmtTime(t.dispatchedAt)}</KV>}{t.receivedAt && <KV label="Diterima">{fmtTime(t.receivedAt)}</KV>}
      </Grid>
      <table style={tableStyle}>
        <thead><tr>{['Material', 'Bin asal', 'Bin tujuan', 'Batch', 'Diminta', 'Dikirim', 'Diterima', 'Rusak', 'Selisih'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {(t.items || []).map((it, i) => (
            <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{it.fromBinCode || '-'}</td><td style={cell}>{it.receiveBinId ? ref2.bins.find((b) => b.id === it.receiveBinId)?.code : it.toBinCode || '-'}</td><td style={cell}>{it.lotNo || '-'}</td>
              <td style={cell}>{it.qty}</td><td style={cell}>{it.sentQty ?? '-'}</td><td style={cell}>{it.receivedQty ?? '-'}</td><td style={cell}>{it.damagedQty ?? '-'}</td>
              <td style={{ ...cell, color: it.discrepancyQty > 0 ? '#a71d2a' : '#333' }}>{it.discrepancyQty ?? '-'}</td></tr>
          ))}
        </tbody>
      </table>

      {t.status === 'in_transit' && (
        <div style={{ background: '#f6fff6', padding: '12px', borderRadius: '6px', margin: '10px 0' }}>
          <b>Penerimaan di gudang tujuan</b>
          <table style={{ ...tableStyle, marginTop: '6px' }}>
            <thead><tr>{['Material', 'Dikirim', 'Diterima', 'Rusak', 'Bin tujuan', 'Serial diterima baik', 'Catatan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {(t.items || []).map((it, i) => (
                <tr key={i}>
                  <td style={cell}>{it.name}</td><td style={cell}>{it.sentQty}</td>
                  <td style={cell}><input type="number" min="0" value={rc[i].receivedQty} onChange={(e) => setR(i, { receivedQty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`rc-recv-${i}`} /></td>
                  <td style={cell}><input type="number" min="0" value={rc[i].damagedQty} onChange={(e) => setR(i, { damagedQty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`rc-dmg-${i}`} /></td>
                  <td style={cell}><select value={rc[i].toBinId} onChange={(e) => setR(i, { toBinId: e.target.value })} style={inputStyle} data-testid={`rc-bin-${i}`}><option value="">— sesuai rencana —</option>{ref2.binsOf(t.toWarehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></td>
                  <td style={cell}>{(it.serialNos || []).length > 0 ? <input value={rc[i].serials} onChange={(e) => setR(i, { serials: e.target.value })} style={{ ...inputStyle, width: '180px' }} /> : '-'}</td>
                  <td style={cell}><input value={rc[i].note} onChange={(e) => setR(i, { note: e.target.value })} style={inputStyle} /></td>
                </tr>
              ))}
            </tbody>
          </table>
          <button disabled={busy} onClick={() => post('/receive', { items: rc.map((x, i) => ({ index: i, receivedQty: Number(x.receivedQty), damagedQty: Number(x.damagedQty || 0), toBinId: x.toBinId, serialNos: parseList(x.serials), note: x.note })) }, 'Penerimaan dicatat; stok tujuan diperbarui sesuai jumlah baik yang diterima.')} style={{ ...btn('#28a745'), marginTop: '8px' }} data-testid="receive-btn">Konfirmasi penerimaan</button>
        </div>
      )}
      {t.status === 'received' && t.discrepancyStatus === 'open' && (
        <div style={{ background: '#fdf1f2', padding: '12px', borderRadius: '6px', margin: '10px 0', border: '1px solid #f1b0b7' }}>
          <b>Selisih / kerusakan perlu diselesaikan</b>
          <Grid>
            <FormField label="Tindakan" basis="28%"><select value={res.action} onChange={(e) => setRes({ ...res, action: e.target.value })} style={inputStyle} data-testid="res-action"><option value="write_off">Hapuskan (kehilangan/kerusakan, mengurangi persediaan)</option><option value="return_to_source">Kembalikan ke gudang asal</option></select></FormField>
            {res.action === 'return_to_source' && <FormField label="Bin gudang asal" basis="16%"><select value={res.binId} onChange={(e) => setRes({ ...res, binId: e.target.value })} style={inputStyle}><option value="">— bin semula —</option>{ref2.binsOf(t.fromWarehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></FormField>}
            <FormField label="Hasil investigasi *" basis="45%"><input value={res.note} onChange={(e) => setRes({ ...res, note: e.target.value })} style={inputStyle} data-testid="res-note" /></FormField>
          </Grid>
          <button disabled={busy || !res.note.trim()} onClick={() => post('/resolve', res, 'Selisih transfer diselesaikan.')} style={btn('#dc3545')} data-testid="resolve-btn">Selesaikan selisih</button>
        </div>
      )}
      {t.resolution && <p style={{ fontSize: '13px' }}>Penyelesaian: <b>{t.resolution.action === 'write_off' ? 'dihapuskan' : 'dikembalikan ke asal'}</b> ({rupiah(t.resolution.value)}) — {t.resolution.note}</p>}
      {(t.journal || []).length > 0 && <p style={{ fontSize: '12px', color: '#555' }}>Jurnal: {t.journal.map((j) => `${j.account} ${j.debit ? `Dr ${rupiah(j.debit)}` : `Cr ${rupiah(j.credit)}`}`).join(' / ')}</p>}

      <div style={{ margin: '10px 0' }}>
        {editable && <button disabled={busy} onClick={() => post('/submit', {}, 'Transfer diajukan (stok asal dicek; disetujui otomatis atau masuk approval).')} style={btn('#28a745')} data-testid="tr-submit">Ajukan</button>}
        {editable && <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>}
        {editable && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus transfer ini?')) { try { await api.del(`/stock-transfers/${t.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
        {t.status === 'approved' && <button disabled={busy} onClick={() => post('/dispatch', {}, 'Barang dikeluarkan dari gudang asal; stok berstatus dalam perjalanan.')} style={btn('#17a2b8')} data-testid="dispatch-btn">Kirim barang (keluarkan dari gudang asal)</button>}
        {['draft', 'revision', 'pending_approval', 'approved'].includes(t.status) && <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) post('/cancel', { note: n }, 'Transfer dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
      </div>
      <ApprovalPanel type="transfer" doc={t} role={role} onDone={onChanged} onError={onError} />
      <HistoryTable history={t.history} />
    </Modal>
  );
}

function Transit() {
  const tr = useData('/inventory/in-transit');
  return (
    <div style={{ overflowX: 'auto' }}>
      {tr.error && <Notice msg={{ type: 'err', text: tr.error }} onClose={() => {}} />}
      <table style={tableStyle}>
        <thead><tr>{['Transfer', 'Asal', 'Tujuan', 'Jenis', 'Qty', 'Nilai', 'Dikirim', 'Umur (hari)', 'Dibutuhkan'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {tr.data.map((x) => (
            <tr key={x.id} data-testid={`transit-${x.transferNumber}`}><td style={cell}><b>{x.transferNumber}</b></td><td style={cell}>{x.from}</td><td style={cell}>{x.to}</td>
              <td style={cell}>{x.discrepancyOpen ? <span style={{ color: '#a71d2a' }}>selisih belum selesai</span> : 'dalam perjalanan'}</td><td style={cell}>{x.qty}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(x.value)}</td>
              <td style={cell}>{x.dispatchedDate ? fmtDate(x.dispatchedDate) : '-'}</td><td style={{ ...cell, color: x.ageDays > 3 ? '#a71d2a' : '#333' }}>{x.ageDays}</td><td style={cell}>{x.neededDate ? fmtDate(x.neededDate) : '-'}</td></tr>
          ))}
          {tr.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Tidak ada stok dalam perjalanan.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
